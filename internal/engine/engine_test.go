package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/config"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/store"
)

// fakeConn records the commands the engine sends and answers them with
// replies, standing in for *rcon.Client via the dial hook.
type fakeConn struct {
	mu       *sync.Mutex
	commands *[]string
	replies  map[string]string
}

func (c *fakeConn) Execute(command string) (string, error) {
	if c.mu != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
	}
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
	var mu sync.Mutex
	oldDial := dial
	dial = func(config.Server) (rconConn, error) {
		return &fakeConn{commands: &commands, mu: &mu}, nil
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
	if _, err := e.WhitelistAdd("srv", "Bedrock12", true); err != nil {
		t.Fatalf("bedrock add: %v", err)
	}
	if _, err := e.WhitelistAdd("srv", "Bedrock 12", true); err == nil || err.Error() != "invalid Bedrock gamertag" {
		t.Errorf("whitespace gamertag err = %v", err)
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
		"whitelist add .Bedrock12",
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

func TestWhitelistAddRejectsInvalidResolvedUUID(t *testing.T) {
	e, _, _ := newTestEngine(t)
	oldResolve := resolveUUID
	resolveUUID = func(string) (string, error) { return "not-a-uuid", nil }
	t.Cleanup(func() { resolveUUID = oldResolve })

	if _, err := e.WhitelistAdd("srv", "Notch", false); err == nil {
		t.Fatal("expected invalid resolved UUID to be rejected")
	}
}

func TestWhitelistRemoveRejectsEmptyAndDoesNotStripEntryPrefix(t *testing.T) {
	e, _, _ := newTestEngine(t)
	whitelistPath := e.cfg.Servers["srv"].WhitelistPath
	entries := `[{"uuid":"u1","name":"Notch"},{"uuid":"u2","name":".Notch"}]`
	if err := os.WriteFile(whitelistPath, []byte(entries), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, empty := range []string{"", "   "} {
		if _, err := e.WhitelistRemove("srv", empty); err == nil || err.Error() != "username is required" {
			t.Errorf("remove %q err = %v", empty, err)
		}
	}

	if _, err := e.WhitelistRemove("srv", ".Notch"); err != nil {
		t.Fatalf("remove .Notch: %v", err)
	}
	data, err := os.ReadFile(whitelistPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"Notch"`) || strings.Contains(string(data), `".Notch"`) {
		t.Errorf("prefix stripping removed wrong entries: %s", data)
	}
}

func TestWhitelistRemoveUnprefixedBedrockInput(t *testing.T) {
	e, _, _ := newTestEngine(t)
	whitelistPath := e.cfg.Servers["srv"].WhitelistPath
	if err := os.WriteFile(whitelistPath, []byte(`[{"uuid":"g","name":".Bedrock12"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.WhitelistRemove("srv", "Bedrock12"); err != nil {
		t.Fatalf("remove unprefixed bedrock: %v", err)
	}
	data, err := os.ReadFile(whitelistPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != "[]" {
		t.Errorf("entry not removed: %s", data)
	}
}

func TestWhitelistRemoveSerializesConcurrentEdits(t *testing.T) {
	e, _, _ := newTestEngine(t)
	whitelistPath := e.cfg.Servers["srv"].WhitelistPath
	entries := `[{"uuid":"u1","name":"One"},{"uuid":"u2","name":"Two"}]`
	if err := os.WriteFile(whitelistPath, []byte(entries), 0o644); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, name := range []string{"One", "Two"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			_, err := e.WhitelistRemove("srv", name)
			errs <- err
		}(name)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent remove failed: %v", err)
		}
	}
	data, err := os.ReadFile(whitelistPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != "[]" {
		t.Errorf("concurrent removals lost an edit: %s", data)
	}
}

func TestRCONConcurrencyPerServerIsLimited(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	cfg := &config.Config{Servers: map[string]config.Server{
		"srv": {Network: "tcp", Address: "127.0.0.1:1"},
	}}
	e := New(cfg, st)

	var current, peak atomic.Int32
	oldDial := dial
	dial = func(config.Server) (rconConn, error) {
		return &concurrencyConn{current: &current, peak: &peak}, nil
	}
	t.Cleanup(func() { dial = oldDial })

	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.WhitelistList("srv"); err != nil {
				t.Errorf("WhitelistList: %v", err)
			}
		}()
	}
	wg.Wait()

	if peak.Load() > maxConcurrentRCONPerServer {
		t.Errorf("peak concurrent RCON ops = %d, want <= %d", peak.Load(), maxConcurrentRCONPerServer)
	}
	if peak.Load() < 1 {
		t.Error("expected at least one RCON op")
	}
}

type concurrencyConn struct {
	current *atomic.Int32
	peak    *atomic.Int32
}

func (c *concurrencyConn) Execute(string) (string, error) {
	n := c.current.Add(1)
	for {
		peak := c.peak.Load()
		if n <= peak || c.peak.CompareAndSwap(peak, n) {
			break
		}
	}
	time.Sleep(10 * time.Millisecond)
	c.current.Add(-1)
	return "OK", nil
}

func (c *concurrencyConn) Close() error { return nil }

func TestCreateInviteRejectsNegativeLimits(t *testing.T) {
	e, _, st := newTestEngine(t)
	if _, err := e.CreateInvite("srv", "x", -1, 0); err == nil || err.Error() != "max_uses must not be negative" {
		t.Errorf("negative max_uses err = %v", err)
	}
	if _, err := e.CreateInvite("srv", "x", 1, -1); err == nil || err.Error() != "ttl_days must not be negative" {
		t.Errorf("negative ttl_days err = %v", err)
	}
	invites, err := st.ListInvitations()
	if err != nil || len(invites) != 0 {
		t.Errorf("negative invite persisted: %v %v", invites, err)
	}
}

func TestWriteWhitelistFileRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.json")
	original := `[{"uuid":"u","name":"Notch"}]`
	if err := os.WriteFile(target, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "whitelist.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	if err := writeWhitelistFile(link, []WhitelistEntry{{UUID: "x", Name: "Other"}}); err == nil {
		t.Fatal("expected symlink overwrite to be rejected")
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink was replaced")
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != original {
		t.Errorf("target modified: %s", data)
	}

	subdir := filepath.Join(dir, "not-regular")
	if err := os.Mkdir(subdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeWhitelistFile(subdir, nil); err == nil {
		t.Fatal("expected non-regular overwrite to be rejected")
	}
}
