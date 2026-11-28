package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func testConfig(t *testing.T) *Config {
	t.Helper()
	cfg := &Config{
		Servers: map[string]MCServerConfig{
			"srv": {Network: "tcp", Address: "127.0.0.1:1", WhitelistPath: filepath.Join(t.TempDir(), "whitelist.json"), BedrockPrefix: "."},
		},
	}
	if err := cfg.validate(); err != nil {
		t.Fatalf("config validate: %v", err)
	}
	return cfg
}

func testDB(t *testing.T) *Database {
	t.Helper()
	db, err := InitDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// socketReply renders a command result exactly as the legacy text protocol puts it on the wire.
func socketReply(input string, db *Database, cfg *Config) string {
	res, err := ProcessCommand(input, db, cfg)
	if err != nil {
		return "Error: " + err.Error()
	}
	return res
}

func TestProcessCommandSocketWireFormat(t *testing.T) {
	db := testDB(t)
	cfg := testConfig(t)

	cases := []struct {
		input string
		want  string
	}{
		{"", ""},
		{"status", "Bridge is running. Registered Servers: srv"},
		{"invite-create srv TeamA", "Token Created: "},
		{"invite-create nope x", "Error: server 'nope' not found"},
		{"invite-create srv", "Usage: invite-create <server_name> <invitation_name> [max_uses] [ttl_days]"},
		{"invite-create srv TeamA abc", "Error: invalid max_uses 'abc'"},
		{"invite-revoke missing", "Error: invitation token not found"},
		{"invite-revoke", "Usage: invite-revoke <token>"},
		{"unlink 42", "Error: guild link not found"},
		{"badcmd", "Unknown command"},
		{"whitelist srv", "Usage: whitelist <server> <add|remove|list> [user]"},
		{"whitelist srv add", "Error: Username required"},
		{"whitelist srv add bad!name", "Error: invalid Minecraft username"},
		{"whitelist srv add .bad!name", "Error: invalid Bedrock gamertag"},
		{"whitelist nope list", "Error: server 'nope' not found"},
	}

	for _, tc := range cases {
		if res := socketReply(tc.input, db, cfg); tc.want != "" && !strings.HasPrefix(res, tc.want) {
			t.Errorf("socketReply(%q) = %q, want prefix %q", tc.input, res, tc.want)
		}
	}
}

func TestInviteCreateOpaqueToken(t *testing.T) {
	db := testDB(t)
	cfg := testConfig(t)

	res, err := ProcessCommand("invite-create srv TeamA", db, cfg)
	if err != nil {
		t.Fatalf("invite-create: %v", err)
	}
	token := strings.TrimPrefix(res, "Token Created: ")
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(token) {
		t.Errorf("token not an opaque 128-bit hex string: %q", token)
	}

	list, err := db.ListInvitations()
	if err != nil || len(list) != 1 {
		t.Fatalf("ListInvitations: %v %v", list, err)
	}
	if list[0].Name != "TeamA" || list[0].MaxUses != 1 {
		t.Errorf("invitation = %+v, want name TeamA, max_uses 1", list[0])
	}
}

func TestTokenUsageLimit(t *testing.T) {
	db := testDB(t)
	cfg := testConfig(t)

	mustInvite := func(maxUses string) string {
		t.Helper()
		res, err := ProcessCommand("invite-create srv A "+maxUses, db, cfg)
		if err != nil {
			t.Fatalf("invite-create: %v", err)
		}
		return strings.TrimPrefix(res, "Token Created: ")
	}

	single := mustInvite("1")
	if _, err := db.LinkGuild("g1", single, "r", "", true); err != nil {
		t.Fatalf("first link: %v", err)
	}
	_, err := db.LinkGuild("g2", single, "r", "", true)
	if err == nil || err.Error() != "token has no uses left" {
		t.Errorf("second link err = %v", err)
	}

	unlimited := mustInvite("0")
	if _, err := db.LinkGuild("g3", unlimited, "r", "", true); err != nil {
		t.Fatalf("unlimited link 1: %v", err)
	}
	if _, err := db.LinkGuild("g4", unlimited, "r", "", true); err != nil {
		t.Fatalf("unlimited link 2: %v", err)
	}

	if _, err := db.LinkGuild("g5", "ffffffffffffffffffffffffffffffff", "r", "", true); err == nil || err.Error() != "invalid token" {
		t.Errorf("unknown token err = %v", err)
	}
}

func TestTokenExpiry(t *testing.T) {
	db := testDB(t)
	cfg := testConfig(t)

	res, err := ProcessCommand("invite-create srv A 0 1", db, cfg)
	if err != nil {
		t.Fatalf("invite-create: %v", err)
	}
	token := strings.TrimPrefix(res, "Token Created: ")

	list, _ := db.ListInvitations()
	if list[0].ExpiresAt == "" {
		t.Fatal("expected expires_at to be set")
	}

	if _, err := db.LinkGuild("g1", token, "r", "", true); err != nil {
		t.Fatalf("unexpired link: %v", err)
	}

	// Rewind the expiry: unlimited uses would otherwise let the link through.
	past := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	if _, err := db.db.Exec("UPDATE invitations SET expires_at = ? WHERE token = ?", past, token); err != nil {
		t.Fatal(err)
	}
	if _, err := db.LinkGuild("g2", token, "r", "", true); err == nil || err.Error() != "token expired" {
		t.Errorf("expired link err = %v", err)
	}
}

func TestLinkGuildUpsertAndJoinFlag(t *testing.T) {
	db := testDB(t)
	cfg := testConfig(t)

	res, _ := ProcessCommand("invite-create srv A 0", db, cfg)
	token := strings.TrimPrefix(res, "Token Created: ")

	if _, err := db.LinkGuild("g1", token, "r1", "c1", true); err != nil {
		t.Fatalf("LinkGuild: %v", err)
	}
	var linkedAt string
	if err := db.db.QueryRow("SELECT linked_at FROM links WHERE guild_id = 'g1'").Scan(&linkedAt); err != nil {
		t.Fatal(err)
	}

	if _, err := db.LinkGuild("g1", token, "r2", "", false); err != nil {
		t.Fatalf("LinkGuild re-link: %v", err)
	}
	var linkedAt2 string
	if err := db.db.QueryRow("SELECT linked_at FROM links WHERE guild_id = 'g1'").Scan(&linkedAt2); err != nil {
		t.Fatal(err)
	}
	if linkedAt != linkedAt2 {
		t.Errorf("re-link changed linked_at: %q -> %q", linkedAt, linkedAt2)
	}

	link, err := db.GetLinkInfo("g1")
	if err != nil || link.TargetServer != "srv" || link.RoleID != "r2" || link.ChannelID != "" {
		t.Errorf("GetLinkInfo = %+v, %v", link, err)
	}
	if link.JoinEnabled {
		t.Error("join should be disabled after re-link with joinEnabled=false")
	}

	if err := db.SetJoinEnabled("g1", true); err != nil {
		t.Fatalf("SetJoinEnabled: %v", err)
	}
	link, _ = db.GetLinkInfo("g1")
	if !link.JoinEnabled {
		t.Error("SetJoinEnabled(true) had no effect")
	}
	if err := db.SetJoinEnabled("missing", true); err == nil || err.Error() != "guild link not found" {
		t.Errorf("SetJoinEnabled on missing guild err = %v", err)
	}
}

func TestWhitelistRemove(t *testing.T) {
	cfg := testConfig(t)
	entries := `[{"uuid":"069a79f4-44e9-4726-a5be-fca90e38aaf5","name":"Notch"},{"uuid":"d faker","name":".Bedrock 124"}]`
	if err := os.WriteFile(cfg.Servers["srv"].WhitelistPath, []byte(entries), 0o644); err != nil {
		t.Fatal(err)
	}

	// RCON is unreachable here; only the file-rewriting half is exercised.
	if _, err := WhitelistRemove(cfg, "srv", "Steve"); err == nil || err.Error() != "player not in whitelist file" {
		t.Fatalf("remove missing player err = %v", err)
	}

	// Case-insensitive removal that keeps the Bedrock entry and file mode.
	// RCON dial fails on 127.0.0.1:1 afterwards; the file is already
	// rewritten at that point.
	if _, err := WhitelistRemove(cfg, "srv", "NOTCH"); err == nil {
		t.Fatal("expected RCON dial failure")
	}
	data, err := os.ReadFile(cfg.Servers["srv"].WhitelistPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "Notch") || !strings.Contains(string(data), ".Bedrock 124") {
		t.Errorf("whitelist after removal: %s", data)
	}
	info, _ := os.Stat(cfg.Servers["srv"].WhitelistPath)
	if info.Mode().Perm() != 0o644 {
		t.Errorf("whitelist mode changed to %v", info.Mode())
	}
}

func TestWhitelistRemoveBedrockWithAndWithoutPrefix(t *testing.T) {
	for _, typed := range []string{"Bedrock 124", ".Bedrock 124"} {
		cfg := testConfig(t)
		entries := `[{"uuid":"u1","name":".Bedrock 124"},{"uuid":"u2","name":"Notch"}]`
		if err := os.WriteFile(cfg.Servers["srv"].WhitelistPath, []byte(entries), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := WhitelistRemove(cfg, "srv", typed); err == nil {
			t.Fatalf("remove %q: expected RCON dial failure after rewrite", typed)
		}
		data, _ := os.ReadFile(cfg.Servers["srv"].WhitelistPath)
		if strings.Contains(string(data), "Bedrock") || !strings.Contains(string(data), "Notch") {
			t.Errorf("remove %q left wrong entries: %s", typed, data)
		}
	}
}

// fakeRCONServer answers auth and every command via handle; responses longer
// than one packet are fragmented like a real server would.
func fakeRCONServer(t *testing.T, handle func(cmd string) string) MCServerConfig {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })

	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				for {
					packetType, id, payload, err := readPacketConn(conn)
					if err != nil {
						return
					}
					switch packetType {
					case rconPacketAuth:
						writePacketConn(conn, id, rconPacketAuth, "")
					case rconPacketCommand:
						writeResponseFragments(conn, id, handle(payload))
					}
				}
			}()
		}
	}()

	return MCServerConfig{
		Network:       "tcp",
		Address:       l.Addr().String(),
		Password:      "pw",
		BedrockPrefix: ".",
	}
}

func TestRCONAuthAndFragmentedResponse(t *testing.T) {
	long := strings.Repeat("player", 1000) // ~6KB, spans two packets
	srv := fakeRCONServer(t, func(cmd string) string {
		if cmd == "whitelist list" {
			return long
		}
		return ""
	})

	client, err := DialRCON(srv.Network, srv.Address, srv.Password)
	if err != nil {
		t.Fatalf("DialRCON: %v", err)
	}
	defer client.Close()

	res, err := client.Execute("whitelist list")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res != long {
		t.Errorf("fragmented response reassembled wrongly: got %d bytes, want %d", len(res), len(long))
	}
}

func TestWhitelistAddSendsUUIDAndBedrockPrefix(t *testing.T) {
	var commands []string
	srv := fakeRCONServer(t, func(cmd string) string {
		if cmd != rconEndOfResponseProbe {
			commands = append(commands, cmd)
		}
		return "Added"
	})

	oldResolve := resolveUUID
	resolveUUID = func(string) (string, error) { return "069a79f444e94726a5befca90e38aaf5", nil }
	t.Cleanup(func() { resolveUUID = oldResolve })

	cfg := &Config{Servers: map[string]MCServerConfig{"srv": srv}}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}

	if _, err := WhitelistAdd(cfg, "srv", "Notch", false); err != nil {
		t.Fatalf("java add: %v", err)
	}
	if _, err := WhitelistAdd(cfg, "srv", "Bedrock 12", true); err != nil {
		t.Fatalf("bedrock add: %v", err)
	}
	if _, err := WhitelistAdd(cfg, "srv", "bad name!!", true); err == nil || err.Error() != "invalid Bedrock gamertag" {
		t.Errorf("bad gamertag err = %v", err)
	}

	want := []string{
		"whitelist add 069a79f4-44e9-4726-a5be-fca90e38aaf5",
		"whitelist add .Bedrock 12",
	}
	if fmt.Sprint(commands) != fmt.Sprint(want) {
		t.Errorf("commands sent = %q, want %q", commands, want)
	}
}

func TestSocketJSONProtocol(t *testing.T) {
	db := testDB(t)
	cfg := testConfig(t)
	sockPath := filepath.Join(t.TempDir(), "bridge.sock")
	go StartSocketServer(sockPath, db, cfg)

	var conn net.Conn
	for i := 0; i < 50; i++ {
		var err error
		conn, err = net.Dial("unix", sockPath)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if conn == nil {
		t.Fatal("socket server did not come up")
	}
	defer conn.Close()

	send := func(line string) map[string]any {
		t.Helper()
		if _, err := conn.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 65536)
		n, err := conn.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		var resp map[string]any
		if err := json.Unmarshal(buf[:n], &resp); err != nil {
			t.Fatalf("malformed response %q: %v", buf[:n], err)
		}
		return resp
	}

	resp := send(`{"v":1,"op":"invite.create","server":"srv","name":"Team","max_uses":2,"ttl_days":7}`)
	if resp["ok"] != true {
		t.Fatalf("invite.create resp = %v", resp)
	}
	data, _ := resp["data"].(map[string]any)
	token, _ := data["token"].(string)
	if token == "" {
		t.Fatal("no token in response")
	}

	if resp := send(`{"v":1,"op":"invite.list"}`); resp["ok"] != true {
		t.Fatalf("invite.list resp = %v", resp)
	}
	if resp := send(`{"v":2,"op":"status"}`); resp["ok"] != false || !strings.Contains(resp["error"].(string), "version") {
		t.Errorf("version negotiation resp = %v", resp)
	}
	if resp := send(`{"v":1,"op":"nope"}`); resp["ok"] != false {
		t.Errorf("unknown op resp = %v", resp)
	}
	// RCON at 127.0.0.1:1 is down; the failure must come back structured.
	if resp := send(`{"v":1,"op":"whitelist.list","server":"srv"}`); resp["ok"] != false {
		t.Errorf("whitelist.list resp = %v", resp)
	}

	// Legacy text requests on the same connection keep working.
	if _, err := conn.Write([]byte("status\n")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 65536)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(buf[:n]), "Bridge is running") {
		t.Errorf("legacy line on same connection = %q", buf[:n])
	}
}

// Packet wire helpers for the fake RCON server.

func readPacketConn(conn net.Conn) (packetType, id int32, payload string, err error) {
	sizeBuf := make([]byte, 4)
	if _, err = io.ReadFull(conn, sizeBuf); err != nil {
		return
	}
	var size int32
	if err = binary.Read(bytes.NewReader(sizeBuf), binary.LittleEndian, &size); err != nil {
		return
	}
	body := make([]byte, size)
	if _, err = io.ReadFull(conn, body); err != nil {
		return
	}
	if err = binary.Read(bytes.NewReader(body[:4]), binary.LittleEndian, &id); err != nil {
		return
	}
	packetType = int32(binary.LittleEndian.Uint32(body[4:8]))
	payload = string(body[8:])
	if nullIdx := strings.IndexByte(payload, 0); nullIdx != -1 {
		payload = payload[:nullIdx]
	}
	return
}

func writePacketConn(conn net.Conn, id, packetType int32, payload string) {
	payloadBytes := []byte(payload)
	buf := binary.LittleEndian.AppendUint32(nil, uint32(len(payloadBytes)+10))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(id))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(packetType))
	buf = append(buf, payloadBytes...)
	buf = append(buf, 0, 0)
	conn.Write(buf)
}

func writeResponseFragments(conn net.Conn, id int32, payload string) {
	for {
		chunk := payload
		if len(chunk) > 4080 {
			chunk = payload[:4080]
		}
		writePacketConn(conn, id, rconPacketCommand, chunk)
		if len(chunk) == len(payload) {
			return
		}
		payload = payload[len(chunk):]
	}
}

// End-to-end flow over the real management socket with a stubbed Mojang API
// and a fake RCON server: token issuance, whitelist add/remove/list, and the
// JSON/legacy protocol switch on one connection.
func TestEndToEndThroughSocket(t *testing.T) {
	var commands []string
	srv := fakeRCONServer(t, func(cmd string) string {
		if cmd != rconEndOfResponseProbe {
			commands = append(commands, cmd)
		}
		switch {
		case cmd == "whitelist list":
			return "There are 2 whitelisted players: Notch, .Bedrock 12"
		case cmd == "whitelist reload":
			return "Whitelist reloaded"
		default:
			return "Added"
		}
	})

	oldResolve := resolveUUID
	resolveUUID = func(string) (string, error) { return "069a79f444e94726a5befca90e38aaf5", nil }
	t.Cleanup(func() { resolveUUID = oldResolve })

	whitelistPath := filepath.Join(t.TempDir(), "whitelist.json")
	entries := `[{"uuid":"069a79f4-44e9-4726-a5be-fca90e38aaf5","name":"Notch"},{"uuid":"g","name":".Bedrock 12"}]`
	if err := os.WriteFile(whitelistPath, []byte(entries), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &Config{Servers: map[string]MCServerConfig{
		"srv": {
			Network:       srv.Network,
			Address:       srv.Address,
			Password:      srv.Password,
			BedrockPrefix: ".",
			WhitelistPath: whitelistPath,
		},
	}}
	db := testDB(t)
	sockPath := filepath.Join(t.TempDir(), "bridge.sock")
	go StartSocketServer(sockPath, db, cfg)

	var conn net.Conn
	for i := 0; i < 50; i++ {
		var err error
		conn, err = net.Dial("unix", sockPath)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if conn == nil {
		t.Fatal("socket server did not come up")
	}
	defer conn.Close()

	jsonOp := func(line string) map[string]any {
		t.Helper()
		if _, err := conn.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 65536)
		n, err := conn.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		var resp map[string]any
		if err := json.Unmarshal(buf[:n], &resp); err != nil {
			t.Fatalf("malformed response %q: %v", buf[:n], err)
		}
		return resp
	}

	resp := jsonOp(`{"v":1,"op":"invite.create","server":"srv","name":"team","max_uses":1}`)
	if resp["ok"] != true {
		t.Fatalf("invite.create resp = %v", resp)
	}
	data, _ := resp["data"].(map[string]any)
	token, _ := data["token"].(string)

	// Consume the token as /bridge-link would, then verify it cannot be reused.
	if _, err := db.LinkGuild("guild-1", token, "role-1", "chan-1", true); err != nil {
		t.Fatalf("LinkGuild: %v", err)
	}
	if _, err := db.LinkGuild("guild-2", token, "role-1", "", true); err == nil || err.Error() != "token has no uses left" {
		t.Errorf("reused single-use token err = %v", err)
	}

	resp = jsonOp(`{"v":1,"op":"whitelist.add","server":"srv","username":"Notch"}`)
	if resp["ok"] != true || resp["result"] != "Added" {
		t.Fatalf("whitelist.add resp = %v", resp)
	}
	resp = jsonOp(`{"v":1,"op":"whitelist.add","server":"srv","username":"Bedrock 12","bedrock":true}`)
	if resp["ok"] != true {
		t.Fatalf("bedrock whitelist.add resp = %v", resp)
	}
	resp = jsonOp(`{"v":1,"op":"whitelist.list","server":"srv"}`)
	if resp["ok"] != true || !strings.Contains(resp["result"].(string), ".Bedrock 12") {
		t.Fatalf("whitelist.list resp = %v", resp)
	}

	// Removal must edit the file and reload the server.
	resp = jsonOp(`{"v":1,"op":"whitelist.remove","server":"srv","username":"Notch"}`)
	if resp["ok"] != true {
		t.Fatalf("whitelist.remove resp = %v", resp)
	}
	fileData, err := os.ReadFile(whitelistPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(fileData), "Notch") || !strings.Contains(string(fileData), ".Bedrock 12") {
		t.Errorf("whitelist file after removal: %s", fileData)
	}

	wantCommands := []string{
		"whitelist add 069a79f4-44e9-4726-a5be-fca90e38aaf5",
		"whitelist add .Bedrock 12",
		"whitelist list",
		"whitelist reload",
	}
	if fmt.Sprint(commands) != fmt.Sprint(wantCommands) {
		t.Errorf("RCON commands sent = %q, want %q", commands, wantCommands)
	}

	// Legacy text still works on the same connection.
	if _, err := conn.Write([]byte("status\n")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 65536)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(buf[:n]), "Bridge is running") {
		t.Errorf("legacy status line = %q", buf[:n])
	}
}

func TestConfigValidate(t *testing.T) {
	cfg := &Config{Servers: map[string]MCServerConfig{
		"a": {Network: "tcp", Address: "x"},
		"b": {Network: "webrtc", Address: "x"},
	}}
	if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "webrtc") {
		t.Errorf("validate err = %v, want network error", err)
	}

	cfg = &Config{Servers: map[string]MCServerConfig{
		"a": {Network: "unix", Address: "/run/x", BedrockPrefix: ""},
	}}
	if err := cfg.validate(); err != nil {
		t.Errorf("validate err = %v", err)
	}
	if cfg.Servers["a"].BedrockPrefix != "." {
		t.Errorf("bedrock_prefix default = %q, want '.'", cfg.Servers["a"].BedrockPrefix)
	}
}

func TestDashedUUID(t *testing.T) {
	cases := map[string]string{
		"069a79f444e94726a5befca90e38aaf5":     "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		"069a79f4-44e9-4726-a5be-fca90e38aaf5": "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		"short":                                "short",
	}
	for in, want := range cases {
		if got := DashedUUID(in); got != want {
			t.Errorf("DashedUUID(%q) = %q, want %q", in, got, want)
		}
	}
}
