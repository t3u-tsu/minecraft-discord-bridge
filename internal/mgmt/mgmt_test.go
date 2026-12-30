package mgmt

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/config"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/engine"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/store"
)

// startTestServer boots a Server with a fresh database; RCON is unreachable
// (127.0.0.1:1), so whitelist operations come back as structured errors
// while their happy paths are covered by the engine tests.
func startTestServer(t *testing.T) string {
	t.Helper()

	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	cfg := &config.Config{
		Servers: map[string]config.Server{
			"srv": {Network: "tcp", Address: "127.0.0.1:1", WhitelistPath: filepath.Join(t.TempDir(), "whitelist.json"), BedrockPrefix: "."},
		},
	}

	socketPath := filepath.Join(t.TempDir(), "bridge.sock")
	server := &Server{
		SocketPath: socketPath,
		Engine:     engine.New(cfg, st),
	}
	go server.ListenAndServe()

	for i := 0; i < 50; i++ {
		if _, err := os.Stat(socketPath); err == nil {
			return socketPath
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("socket server did not come up")
	return ""
}

func dialTestSocket(t *testing.T, socketPath string) net.Conn {
	t.Helper()
	var conn net.Conn
	var err error
	for i := 0; i < 50; i++ {
		conn, err = net.Dial("unix", socketPath)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if conn == nil {
		t.Fatalf("could not connect: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func TestProtocol(t *testing.T) {
	conn := dialTestSocket(t, startTestServer(t))

	send := func(line string) map[string]any {
		t.Helper()
		if _, err := conn.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 1<<16)
		n, err := conn.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		var resp map[string]any
		if err := json.Unmarshal(buf[:n], &resp); err != nil {
			t.Fatalf("malformed response %q: %v", buf[:n], err)
		}
		if resp["v"] != float64(ProtocolVersion) {
			t.Errorf("response version = %v", resp["v"])
		}
		return resp
	}

	resp := send(`{"v":1,"op":"status"}`)
	if resp["ok"] != true {
		t.Fatalf("status resp = %v", resp)
	}
	data, _ := resp["data"].(map[string]any)
	if fmt.Sprint(data["servers"]) != "[srv]" {
		t.Errorf("status data = %v", resp["data"])
	}

	resp = send(`{"v":1,"op":"invite.create","server":"srv","name":"Team","max_uses":2,"ttl_days":7}`)
	if resp["ok"] != true {
		t.Fatalf("invite.create resp = %v", resp)
	}
	data, _ = resp["data"].(map[string]any)
	token, _ := data["token"].(string)
	if token == "" {
		t.Fatal("no token in response")
	}

	resp = send(`{"v":1,"op":"invite.list"}`)
	if resp["ok"] != true {
		t.Fatalf("invite.list resp = %v", resp)
	}
	data, _ = resp["data"].(map[string]any)
	invitations, _ := data["invitations"].([]any)
	if len(invitations) != 1 {
		t.Fatalf("invite.list invitations = %v", data)
	}
	first, _ := invitations[0].(map[string]any)
	if first["expires_at"] == "" || first["max_uses"] != float64(2) {
		t.Errorf("invitation entry = %v", first)
	}

	if resp = send(`{"v":1,"op":"invite.revoke","token":"` + token + `"}`); resp["ok"] != true {
		t.Errorf("invite.revoke resp = %v", resp)
	}
	if resp = send(`{"v":1,"op":"invite.revoke","token":"` + token + `"}`); resp["ok"] != false {
		t.Errorf("double revoke resp = %v", resp)
	}

	if resp = send(`{"v":2,"op":"status"}`); resp["ok"] != false || !strings.Contains(resp["error"].(string), "version") {
		t.Errorf("version negotiation resp = %v", resp)
	}
	if resp = send(`{"v":1,"op":"nope"}`); resp["ok"] != false {
		t.Errorf("unknown op resp = %v", resp)
	}
	if resp = send(`not json`); resp["ok"] != false || !strings.Contains(resp["error"].(string), "malformed") {
		t.Errorf("malformed line resp = %v", resp)
	}
	if resp = send(`{"v":1,"op":"links.set_join","guild_id":"g"}`); resp["ok"] != false {
		t.Errorf("set_join without flag resp = %v", resp)
	}
	if resp = send(`{"v":1,"op":"whitelist.list","server":"srv"}`); resp["ok"] != false {
		t.Errorf("whitelist.list with RCON down should fail structurally: %v", resp)
	}
	if resp = send(`{"v":1,"op":"whitelist.add","server":"nope","username":"x"}`); resp["ok"] != false {
		t.Errorf("whitelist.add unknown server resp = %v", resp)
	}
}

func TestUIDAllowed(t *testing.T) {
	cases := []struct {
		uid   uint32
		self  int
		extra []uint32
		want  bool
	}{
		{uid: 0, self: 1000, want: true},    // root
		{uid: 1000, self: 1000, want: true}, // the process itself
		{uid: 1001, self: 1000, extra: []uint32{1001}, want: true},
		{uid: 1001, self: 1000, extra: []uint32{1002}, want: false},
		{uid: 1001, self: 1000, want: false},
	}
	for _, tc := range cases {
		if got := uidAllowed(tc.uid, tc.self, tc.extra); got != tc.want {
			t.Errorf("uidAllowed(%d, %d, %v) = %v, want %v", tc.uid, tc.self, tc.extra, got, tc.want)
		}
	}
}

// A second connection gets its own request loop; also proves the same
// server handles concurrent clients.
func TestConcurrentClients(t *testing.T) {
	socketPath := startTestServer(t)
	connA := dialTestSocket(t, socketPath)
	connB := dialTestSocket(t, socketPath)

	for _, conn := range []net.Conn{connA, connB} {
		if _, err := conn.Write([]byte(`{"v":1,"op":"status"}` + "\n")); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 1<<16)
		n, err := conn.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		var resp map[string]any
		if err := json.Unmarshal(buf[:n], &resp); err != nil {
			t.Fatalf("malformed response %q: %v", buf[:n], err)
		}
		if resp["ok"] != true {
			t.Errorf("status resp = %v", resp)
		}
	}
}

func TestRemoveStaleSocket(t *testing.T) {
	dir := t.TempDir()

	missing := filepath.Join(dir, "missing.sock")
	if err := removeStaleSocket(missing); err != nil {
		t.Errorf("missing path: %v", err)
	}

	regular := filepath.Join(dir, "regular")
	if err := os.WriteFile(regular, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeStaleSocket(regular); err == nil {
		t.Error("regular file should not be removed")
	}
	if _, err := os.Lstat(regular); err != nil {
		t.Errorf("regular file was removed: %v", err)
	}

	subdir := filepath.Join(dir, "subdir")
	if err := os.Mkdir(subdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := removeStaleSocket(subdir); err == nil {
		t.Error("directory should not be removed")
	}
	if _, err := os.Lstat(subdir); err != nil {
		t.Errorf("directory was removed: %v", err)
	}

	socketPath := filepath.Join(dir, "stale.sock")
	addr := &net.UnixAddr{Name: socketPath, Net: "unix"}
	l, err := net.ListenUnix("unix", addr)
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	l.Close()
	if err := removeStaleSocket(socketPath); err != nil {
		t.Errorf("stale socket: %v", err)
	}
	if _, err := os.Lstat(socketPath); !os.IsNotExist(err) {
		t.Errorf("stale socket still exists: %v", err)
	}
}

func TestProtocolRejectsNegativeInviteLimits(t *testing.T) {
	conn := dialTestSocket(t, startTestServer(t))
	for _, line := range []string{
		`{"v":1,"op":"invite.create","server":"srv","name":"Bad","max_uses":-1}`,
		`{"v":1,"op":"invite.create","server":"srv","name":"Bad","ttl_days":-5}`,
	} {
		if _, err := conn.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 1<<16)
		n, err := conn.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		var resp map[string]any
		if err := json.Unmarshal(buf[:n], &resp); err != nil {
			t.Fatalf("malformed response %q: %v", buf[:n], err)
		}
		if resp["ok"] != false {
			t.Errorf("negative limit response = %v", resp)
		}
	}
}
