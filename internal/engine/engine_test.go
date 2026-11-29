package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/config"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/store"
)

// fakeConn records the commands the engine sends and answers them with
// replies, standing in for *rcon.Client via the dial hook.
type fakeConn struct {
	commands *[]string
	replies  map[string]string
}

func (c *fakeConn) Execute(command string) (string, error) {
	*c.commands = append(*c.commands, command)
	if reply, ok := c.replies[command]; ok {
		return reply, nil
	}
	return "OK", nil
}

func (c *fakeConn) Close() error { return nil }

func newTestEngine(t *testing.T) (*Engine, *[]string, *store.Store) {
	t.Helper()

	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	whitelistPath := filepath.Join(t.TempDir(), "whitelist.json")
	if err := os.WriteFile(whitelistPath, []byte(`[]`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Servers: map[string]config.Server{
			"srv": {Network: "tcp", Address: "127.0.0.1:1", WhitelistPath: whitelistPath, BedrockPrefix: "."},
		},
	}

	var commands []string
	oldDial := dial
	dial = func(config.Server) (rconConn, error) {
		return &fakeConn{commands: &commands}, nil
	}
	t.Cleanup(func() { dial = oldDial })

	return New(cfg, st), &commands, st
}

func TestWhitelistAddSendsUUIDAndBedrockPrefix(t *testing.T) {
	e, commands, _ := newTestEngine(t)

	oldResolve := resolveUUID
	resolveUUID = func(string) (string, error) { return "069a79f444e94726a5befca90e38aaf5", nil }
	t.Cleanup(func() { resolveUUID = oldResolve })

	if _, err := e.WhitelistAdd("srv", "Notch", false); err != nil {
		t.Fatalf("java add: %v", err)
	}
	if _, err := e.WhitelistAdd("srv", "Bedrock 12", true); err != nil {
		t.Fatalf("bedrock add: %v", err)
	}
	if _, err := e.WhitelistAdd("srv", "bad name!!", true); err == nil || err.Error() != "invalid Bedrock gamertag" {
		t.Errorf("bad gamertag err = %v", err)
	}
	if _, err := e.WhitelistAdd("srv", "bad!name", false); err == nil || err.Error() != "invalid Minecraft username" {
		t.Errorf("bad username err = %v", err)
	}
	if _, err := e.WhitelistAdd("missing", "Notch", false); err == nil || err.Error() != "server 'missing' not found" {
		t.Errorf("unknown server err = %v", err)
	}

	want := []string{
		"whitelist add 069a79f4-44e9-4726-a5be-fca90e38aaf5",
		"whitelist add .Bedrock 12",
	}
	if fmt.Sprint(*commands) != fmt.Sprint(want) {
		t.Errorf("commands sent = %q, want %q", *commands, want)
	}
}

func TestWhitelistRemoveEditsFileAndReloads(t *testing.T) {
	e, commands, _ := newTestEngine(t)
	whitelistPath := e.cfg.Servers["srv"].WhitelistPath
	entries := `[{"uuid":"069a79f4-44e9-4726-a5be-fca90e38aaf5","name":"Notch"},{"uuid":"g","name":".Bedrock 12"}]`
	if err := os.WriteFile(whitelistPath, []byte(entries), 0o644); err != nil {
		t.Fatal(err)
	}

	// Matches with and without the Bedrock prefix, case-insensitively.
	if _, err := e.WhitelistRemove("srv", "NOTCH"); err != nil {
		t.Fatalf("remove NOTCH: %v", err)
	}
	data, err := os.ReadFile(whitelistPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "Notch") || !strings.Contains(string(data), ".Bedrock 12") {
		t.Errorf("remove NOTCH left wrong entries: %s", data)
	}

	if _, err := e.WhitelistRemove("srv", ".Bedrock 12"); err != nil {
		t.Fatalf("remove .Bedrock 12: %v", err)
	}
	data, err = os.ReadFile(whitelistPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != "[]" {
		t.Errorf("remove .Bedrock 12 left entries: %s", data)
	}

	if _, err := e.WhitelistRemove("srv", "Nobody"); err == nil || err.Error() != "player not in whitelist file" {
		t.Errorf("remove missing player err = %v", err)
	}

	wantCommands := []string{"whitelist reload", "whitelist reload"}
	if fmt.Sprint(*commands) != fmt.Sprint(wantCommands) {
		t.Errorf("commands sent = %q, want %q", *commands, wantCommands)
	}
}

func TestWhitelistRemoveKeepsFileModeAndLeavesNoTempFiles(t *testing.T) {
	e, _, _ := newTestEngine(t)
	whitelistPath := e.cfg.Servers["srv"].WhitelistPath
	if err := os.WriteFile(whitelistPath, []byte(`[{"uuid":"u","name":"Notch"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.WhitelistRemove("srv", "Notch"); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(whitelistPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("whitelist mode changed to %v", info.Mode())
	}

	files, err := os.ReadDir(filepath.Dir(whitelistPath))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name() != "whitelist.json" {
		names := make([]string, len(files))
		for i, f := range files {
			names[i] = f.Name()
		}
		t.Errorf("leftover temp files: %v", names)
	}
}

func TestCreateInviteTokenShape(t *testing.T) {
	e, _, st := newTestEngine(t)

	token, err := e.CreateInvite("srv", "TeamA", 2, 7)
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(token) {
		t.Errorf("token not an opaque 128-bit hex string: %q", token)
	}
	invites, err := st.ListInvitations()
	if err != nil || len(invites) != 1 {
		t.Fatalf("ListInvitations: %v %v", invites, err)
	}
	if invites[0].Name != "TeamA" || invites[0].MaxUses != 2 || invites[0].ExpiresAt == nil {
		t.Errorf("invitation = %+v", invites[0])
	}

	if _, err := e.CreateInvite("missing", "x", 1, 0); err == nil || err.Error() != "server 'missing' not found" {
		t.Errorf("unknown server err = %v", err)
	}
}

func TestServerNames(t *testing.T) {
	e, _, _ := newTestEngine(t)
	names := e.ServerNames()
	if len(names) != 1 || names[0] != "srv" {
		t.Errorf("ServerNames = %v", names)
	}
}

func TestDashedUUID(t *testing.T) {
	cases := map[string]string{
		"069a79f444e94726a5befca90e38aaf5":     "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		"069a79f4-44e9-4726-a5be-fca90e38aaf5": "069a79f4-44e9-4726-a5be-fca90e38aaf5",
		"short":                                "short",
	}
	for in, want := range cases {
		if got := dashedUUID(in); got != want {
			t.Errorf("dashedUUID(%q) = %q, want %q", in, got, want)
		}
	}
}
