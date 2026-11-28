package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// Each socket line is either a legacy text command or a v1 JSON request.
// The JSON form is the stable interface going forward; the text form is kept
// for existing operator scripts.

const socketProtocolVersion = 1

type SocketRequest struct {
	Version     int    `json:"v"`
	Op          string `json:"op"`
	Server      string `json:"server"`
	Name        string `json:"name"`
	Token       string `json:"token"`
	GuildID     string `json:"guild_id"`
	Username    string `json:"username"`
	Bedrock     bool   `json:"bedrock"`
	MaxUses     int    `json:"max_uses"`
	TTLDays     int    `json:"ttl_days"`
	JoinEnabled *bool  `json:"join_enabled"`
}

type SocketResponse struct {
	Version int    `json:"v"`
	OK      bool   `json:"ok"`
	Result  string `json:"result,omitempty"`
	Data    any    `json:"data,omitempty"`
	Error   string `json:"error,omitempty"`
}

type invitationJSON struct {
	Token     string `json:"token"`
	Server    string `json:"server"`
	Name      string `json:"name"`
	Uses      int    `json:"uses"`
	MaxUses   int    `json:"max_uses"`
	ExpiresAt string `json:"expires_at"`
}

type linkJSON struct {
	GuildID     string `json:"guild_id"`
	Server      string `json:"server"`
	RoleID      string `json:"role_id"`
	ChannelID   string `json:"channel_id"`
	JoinEnabled bool   `json:"join_enabled"`
}

// ProcessCommand is the legacy text front-end. Its command names and output
// strings are depended on by operator scripts; keep them stable.
func ProcessCommand(input string, db *Database, cfg *Config) (string, error) {
	args := strings.Fields(input)
	if len(args) == 0 {
		return "", nil
	}

	command := args[0]
	log.Printf("[CORE] Processing command: %s", input)

	switch command {
	case "invite-create":
		if len(args) < 3 {
			return "Usage: invite-create <server_name> <invitation_name> [max_uses] [ttl_days]", nil
		}
		maxUses, err := parseCountArg(args, 3, "max_uses", 1)
		if err != nil {
			return "", err
		}
		ttlDays, err := parseCountArg(args, 4, "ttl_days", 0)
		if err != nil {
			return "", err
		}
		token, err := InviteCreate(db, cfg, args[1], args[2], maxUses, ttlDays)
		if err != nil {
			return "", err
		}
		return "Token Created: " + token, nil

	case "invite-list":
		list, err := db.ListInvitations()
		if err != nil {
			return "", err
		}
		return formatInvitations(list), nil

	case "invite-revoke":
		if len(args) < 2 {
			return "Usage: invite-revoke <token>", nil
		}
		if err := db.RevokeInvitation(args[1]); err != nil {
			return "", err
		}
		return "Token revoked.", nil

	case "unlink":
		if len(args) < 2 {
			return "Usage: unlink <guild_id>", nil
		}
		if err := db.UnlinkGuild(args[1]); err != nil {
			return "", err
		}
		return "Guild unlinked.", nil

	case "links":
		list, err := db.ListLinks()
		if err != nil {
			return "", err
		}
		return formatLinks(list), nil

	case "whitelist":
		return processWhitelistCommand(args, cfg)

	case "status":
		return fmt.Sprintf("Bridge is running. Registered Servers: %s", strings.Join(serverNames(cfg), ", ")), nil
	}
	return "Unknown command", nil
}

func parseCountArg(args []string, index int, name string, fallback int) (int, error) {
	if len(args) <= index {
		return fallback, nil
	}
	v, err := strconv.Atoi(args[index])
	if err != nil || v < 0 {
		return 0, fmt.Errorf("invalid %s '%s'", name, args[index])
	}
	return v, nil
}

func processWhitelistCommand(args []string, cfg *Config) (string, error) {
	if len(args) < 3 {
		return "Usage: whitelist <server> <add|remove|list> [user]", nil
	}
	server, action, username := args[1], args[2], ""
	if len(args) >= 4 {
		username = args[3]
	}

	switch action {
	case "list":
		return WhitelistList(cfg, server)
	case "add":
		if username == "" {
			return "Error: Username required", nil
		}
		// Legacy convention: a prefixed name means a Bedrock player.
		return whitelistAddLegacy(cfg, server, username)
	case "remove":
		if username == "" {
			return "Error: Username required", nil
		}
		return WhitelistRemove(cfg, server, username)
	}
	return "Unknown command", nil
}

func whitelistAddLegacy(cfg *Config, server, username string) (string, error) {
	srv, err := lookupServer(cfg, server)
	if err != nil {
		return "", err
	}
	bedrock := strings.HasPrefix(username, srv.BedrockPrefix)
	if bedrock {
		username = strings.TrimPrefix(username, srv.BedrockPrefix)
	}
	return WhitelistAdd(cfg, server, username, bedrock)
}

// processJSONRequest dispatches one v1 protocol request.
func processJSONRequest(req SocketRequest, db *Database, cfg *Config) SocketResponse {
	if req.Version != socketProtocolVersion {
		return errorResponse(fmt.Sprintf("unsupported protocol version %d (expected %d)", req.Version, socketProtocolVersion))
	}

	switch req.Op {
	case "status":
		return dataResponse(map[string]any{"servers": serverNames(cfg)})
	case "invite.create":
		token, err := InviteCreate(db, cfg, req.Server, req.Name, req.MaxUses, req.TTLDays)
		if err != nil {
			return errorResponse(err.Error())
		}
		return dataResponse(map[string]any{"token": token})
	case "invite.list":
		list, err := db.ListInvitations()
		if err != nil {
			return errorResponse(err.Error())
		}
		out := make([]invitationJSON, 0, len(list))
		for _, i := range list {
			out = append(out, invitationJSON{i.Token, i.TargetServer, i.Name, i.Uses, i.MaxUses, i.ExpiresAt})
		}
		return dataResponse(map[string]any{"invitations": out})
	case "invite.revoke":
		if err := db.RevokeInvitation(req.Token); err != nil {
			return errorResponse(err.Error())
		}
		return SocketResponse{Version: socketProtocolVersion, OK: true}
	case "links.list":
		list, err := db.ListLinks()
		if err != nil {
			return errorResponse(err.Error())
		}
		out := make([]linkJSON, 0, len(list))
		for _, l := range list {
			out = append(out, linkJSON{l.GuildID, l.TargetServer, l.RoleID, l.ChannelID, l.JoinEnabled})
		}
		return dataResponse(map[string]any{"links": out})
	case "links.unlink":
		if err := db.UnlinkGuild(req.GuildID); err != nil {
			return errorResponse(err.Error())
		}
		return SocketResponse{Version: socketProtocolVersion, OK: true}
	case "links.set_join":
		if req.JoinEnabled == nil {
			return errorResponse("join_enabled is required")
		}
		if err := db.SetJoinEnabled(req.GuildID, *req.JoinEnabled); err != nil {
			return errorResponse(err.Error())
		}
		return SocketResponse{Version: socketProtocolVersion, OK: true}
	case "whitelist.list":
		res, err := WhitelistList(cfg, req.Server)
		if err != nil {
			return errorResponse(err.Error())
		}
		return resultResponse(res)
	case "whitelist.add":
		res, err := WhitelistAdd(cfg, req.Server, req.Username, req.Bedrock)
		if err != nil {
			return errorResponse(err.Error())
		}
		return resultResponse(res)
	case "whitelist.remove":
		res, err := WhitelistRemove(cfg, req.Server, req.Username)
		if err != nil {
			return errorResponse(err.Error())
		}
		return resultResponse(res)
	}
	return errorResponse("unknown op '" + req.Op + "'")
}

func dataResponse(data any) SocketResponse {
	return SocketResponse{Version: socketProtocolVersion, OK: true, Data: data}
}

func resultResponse(result string) SocketResponse {
	return SocketResponse{Version: socketProtocolVersion, OK: true, Result: result}
}

func errorResponse(msg string) SocketResponse {
	return SocketResponse{Version: socketProtocolVersion, OK: false, Error: msg}
}

func StartSocketServer(path string, db *Database, cfg *Config) {
	os.RemoveAll(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		log.Fatal(err)
	}
	defer l.Close()
	os.Chmod(path, 0660)
	log.Printf("[SOCKET] Listening on %s", path)
	for {
		conn, err := l.Accept()
		if err != nil {
			log.Printf("[SOCKET] Accept error: %v", err)
			continue
		}
		if !socketConnAllowed(conn, cfg) {
			conn.Close()
			continue
		}
		go handleSocketConnection(conn, db, cfg)
	}
}

// Beyond filesystem permissions, the peer's UID must be the process itself,
// root, or one of socket_allowed_uids.
func socketConnAllowed(conn net.Conn, cfg *Config) bool {
	uid, err := peerUID(conn)
	if err != nil {
		log.Printf("[SOCKET] Could not read peer credentials, rejecting: %v", err)
		return false
	}
	if uid == 0 || int(uid) == os.Getuid() {
		return true
	}
	for _, allowed := range cfg.Bridge.SocketAllowedUIDs {
		if uid == allowed {
			return true
		}
	}
	log.Printf("[SOCKET] Rejecting connection from uid %d", uid)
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

func handleSocketConnection(c net.Conn, db *Database, cfg *Config) {
	defer c.Close()
	scanner := bufio.NewScanner(c)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(strings.TrimSpace(line), "{") {
			writeJSONLine(c, processJSONLine(line, db, cfg))
		} else {
			writeLegacyLine(c, line, db, cfg)
		}
	}
	// Scan also stops on oversized lines (>64KB) and I/O errors; log those
	// so a dropped client is distinguishable from a clean close.
	if err := scanner.Err(); err != nil {
		log.Printf("[SOCKET] Connection ended with error: %v", err)
	}
}

func processJSONLine(line string, db *Database, cfg *Config) SocketResponse {
	var req SocketRequest
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		return errorResponse("malformed JSON request: " + err.Error())
	}
	log.Printf("[SOCKET] JSON op '%s'", req.Op)
	return processJSONRequest(req, db, cfg)
}

func writeJSONLine(c net.Conn, resp SocketResponse) {
	encoded, err := json.Marshal(resp)
	if err != nil {
		log.Printf("[SOCKET] Error encoding response: %v", err)
		return
	}
	fmt.Fprintln(c, string(encoded))
}

func writeLegacyLine(c net.Conn, line string, db *Database, cfg *Config) {
	res, err := ProcessCommand(line, db, cfg)
	if err != nil {
		res = "Error: " + err.Error()
	}
	fmt.Fprintln(c, res)
}
