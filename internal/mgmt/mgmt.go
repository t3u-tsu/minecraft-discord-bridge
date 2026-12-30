// Package mgmt exposes the bridge's management socket: a line-oriented
// versioned JSON protocol over a Unix domain socket, with connections
// filtered by peer UID.
package mgmt

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"syscall"
	"time"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/engine"
	"golang.org/x/sys/unix"
)

// ProtocolVersion is the wire version of the management protocol.
const ProtocolVersion = 1

const (
	maxConcurrentConnections = 16
	requestReadTimeout       = 30 * time.Second
	requestWriteTimeout      = 10 * time.Second
)

// Request is one JSON object per line. Field names are the wire contract.
type Request struct {
	Version    int    `json:"v"`
	Op         string `json:"op"`
	Server     string `json:"server"`
	Name       string `json:"name"`
	Token      string `json:"token"`
	GuildID    string `json:"guild_id"`
	Username   string `json:"username"`
	Bedrock    bool   `json:"bedrock"`
	MaxUses    int    `json:"max_uses"`
	TTLDays    int    `json:"ttl_days"`
	JoinEnable *bool  `json:"join_enabled"`
}

// Response is one JSON object per line. Whitelist operations carry the
// Minecraft server's reply in Result; everything else uses Data.
type Response struct {
	Version int    `json:"v"`
	OK      bool   `json:"ok"`
	Result  string `json:"result,omitempty"`
	Data    any    `json:"data,omitempty"`
	Error   string `json:"error,omitempty"`
}

type invitationWire struct {
	Token     string `json:"token"`
	Server    string `json:"server"`
	Name      string `json:"name"`
	Uses      int    `json:"uses"`
	MaxUses   int    `json:"max_uses"`
	ExpiresAt string `json:"expires_at"` // "" = never
}

type linkWire struct {
	GuildID     string `json:"guild_id"`
	Server      string `json:"server"`
	RoleID      string `json:"role_id"`
	ChannelID   string `json:"channel_id"`
	JoinEnabled bool   `json:"join_enabled"`
}

type Server struct {
	SocketPath  string
	AllowedUIDs []uint32
	Engine      *engine.Engine
}

// ListenAndServe accepts connections until the listener fails, then
// returns the error; systemd restarts the service. The socket is
// group-writable (0660) but connections are additionally filtered by peer
// UID in peerAllowed.
func removeStaleSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("refusing to remove non-socket path %s", path)
	}
	return os.Remove(path)
}

func (s *Server) ListenAndServe() error {
	if err := removeStaleSocket(s.SocketPath); err != nil {
		return err
	}
	l, err := net.Listen("unix", s.SocketPath)
	if err != nil {
		return err
	}
	defer l.Close()
	if err := os.Chmod(s.SocketPath, 0o660); err != nil {
		return err
	}
	log.Printf("[mgmt] listening on %s", s.SocketPath)
	sem := make(chan struct{}, maxConcurrentConnections)
	for {
		conn, err := l.Accept()
		if err != nil {
			return err
		}
		if !s.peerAllowed(conn) {
			conn.Close()
			continue
		}
		sem <- struct{}{}
		go func() {
			defer func() { <-sem }()
			s.handleConnection(conn)
		}()
	}
}

// Beyond filesystem permissions, the peer's UID must be the process itself,
// root, or one of AllowedUIDs.
func (s *Server) peerAllowed(conn net.Conn) bool {
	uid, err := peerUID(conn)
	if err != nil {
		log.Printf("[mgmt] could not read peer credentials, rejecting: %v", err)
		return false
	}
	if !uidAllowed(uid, os.Getuid(), s.AllowedUIDs) {
		log.Printf("[mgmt] rejecting connection from uid %d", uid)
		return false
	}
	return true
}

func uidAllowed(uid uint32, processUID int, extraAllowed []uint32) bool {
	if uid == 0 || int(uid) == processUID {
		return true
	}
	for _, allowed := range extraAllowed {
		if uid == allowed {
			return true
		}
	}
	return false
}

func peerUID(conn net.Conn) (uint32, error) {
	sysConn, ok := conn.(syscall.Conn)
	if !ok {
		return 0, errors.New("connection does not support peer credentials")
	}
	raw, err := sysConn.SyscallConn()
	if err != nil {
		return 0, err
	}

	var uid uint32
	var credErr error
	err = raw.Control(func(fd uintptr) {
		cred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		if err != nil {
			credErr = err
			return
		}
		uid = cred.Uid
	})
	if err != nil {
		return 0, err
	}
	return uid, credErr
}

func (s *Server) handleConnection(conn net.Conn) {
	defer conn.Close()
	scanner := bufio.NewScanner(conn)
	for {
		if err := conn.SetReadDeadline(time.Now().Add(requestReadTimeout)); err != nil {
			log.Printf("[mgmt] setting read deadline failed: %v", err)
			return
		}
		if !scanner.Scan() {
			break
		}
		resp := s.dispatchLine(scanner.Text())
		if err := conn.SetWriteDeadline(time.Now().Add(requestWriteTimeout)); err != nil {
			log.Printf("[mgmt] setting write deadline failed: %v", err)
			return
		}
		if err := writeLine(conn, resp); err != nil {
			log.Printf("[mgmt] write failed: %v", err)
			return
		}
	}
	if err := scanner.Err(); err != nil {
		log.Printf("[mgmt] connection ended with error: %v", err)
	}
}

func (s *Server) dispatchLine(line string) Response {
	var req Request
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		return errorResponse("malformed JSON request: " + err.Error())
	}
	return s.dispatch(req)
}

func (s *Server) dispatch(req Request) Response {
	if req.Version != ProtocolVersion {
		return errorResponse(fmt.Sprintf("unsupported protocol version %d (expected %d)", req.Version, ProtocolVersion))
	}

	log.Printf("[mgmt] op %q", req.Op)

	switch req.Op {
	case "status":
		return dataResponse(map[string]any{"servers": s.Engine.ServerNames()})
	case "invite.create":
		token, err := s.Engine.CreateInvite(req.Server, req.Name, req.MaxUses, req.TTLDays)
		if err != nil {
			return errorResponse(err.Error())
		}
		return dataResponse(map[string]any{"token": token})
	case "invite.list":
		invites, err := s.Engine.ListInvites()
		if err != nil {
			return errorResponse(err.Error())
		}
		out := make([]invitationWire, 0, len(invites))
		for _, i := range invites {
			expires := ""
			if i.ExpiresAt != nil {
				expires = i.ExpiresAt.UTC().Format(time.RFC3339)
			}
			out = append(out, invitationWire{
				Token: i.Token, Server: i.Server, Name: i.Name,
				Uses: i.Uses, MaxUses: i.MaxUses, ExpiresAt: expires,
			})
		}
		return dataResponse(map[string]any{"invitations": out})
	case "invite.revoke":
		if err := s.Engine.RevokeInvite(req.Token); err != nil {
			return errorResponse(err.Error())
		}
		return okResponse()
	case "links.list":
		links, err := s.Engine.ListLinks()
		if err != nil {
			return errorResponse(err.Error())
		}
		out := make([]linkWire, 0, len(links))
		for _, l := range links {
			out = append(out, linkWire{
				GuildID: l.GuildID, Server: l.TargetServer, RoleID: l.RoleID,
				ChannelID: l.ChannelID, JoinEnabled: l.JoinEnabled,
			})
		}
		return dataResponse(map[string]any{"links": out})
	case "links.unlink":
		if err := s.Engine.UnlinkGuild(req.GuildID); err != nil {
			return errorResponse(err.Error())
		}
		return okResponse()
	case "links.set_join":
		if req.JoinEnable == nil {
			return errorResponse("join_enabled is required")
		}
		if err := s.Engine.SetJoinEnabled(req.GuildID, *req.JoinEnable); err != nil {
			return errorResponse(err.Error())
		}
		return okResponse()
	case "whitelist.list":
		res, err := s.Engine.WhitelistList(req.Server)
		if err != nil {
			return errorResponse(err.Error())
		}
		return resultResponse(res)
	case "whitelist.add":
		res, err := s.Engine.WhitelistAdd(req.Server, req.Username, req.Bedrock)
		if err != nil {
			return errorResponse(err.Error())
		}
		return resultResponse(res)
	case "whitelist.remove":
		res, err := s.Engine.WhitelistRemove(req.Server, req.Username)
		if err != nil {
			return errorResponse(err.Error())
		}
		return resultResponse(res)
	}
	return errorResponse("unknown op '" + req.Op + "'")
}

func okResponse() Response {
	return Response{Version: ProtocolVersion, OK: true}
}

func dataResponse(data any) Response {
	return Response{Version: ProtocolVersion, OK: true, Data: data}
}

func resultResponse(result string) Response {
	return Response{Version: ProtocolVersion, OK: true, Result: result}
}

func errorResponse(msg string) Response {
	return Response{Version: ProtocolVersion, OK: false, Error: msg}
}

func writeLine(conn net.Conn, resp Response) error {
	encoded, err := json.Marshal(resp)
	if err != nil {
		log.Printf("[mgmt] error encoding response: %v", err)
		return err
	}
	if _, err := fmt.Fprintln(conn, string(encoded)); err != nil {
		return err
	}
	return nil
}
