package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func openRaw(path string) (*sql.DB, error) { return sql.Open("sqlite3", path) }

func testStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// TestOpenMigratesLegacySchema simulates a database created by the first
// release (no name/role/channel columns) and checks that Open migrates it
// while keeping legacy tokens unlimited.
func TestOpenMigratesLegacySchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := openRaw(path)
	if err != nil {
		t.Fatal(err)
	}
	legacySchema := `
	CREATE TABLE invitations (token TEXT PRIMARY KEY, target_mc_server TEXT NOT NULL, created_at DATETIME DEFAULT CURRENT_TIMESTAMP);
	CREATE TABLE links (guild_id TEXT PRIMARY KEY, target_mc_server TEXT NOT NULL, linked_at DATETIME DEFAULT CURRENT_TIMESTAMP);
	`
	if _, err := raw.Exec(legacySchema); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("INSERT INTO invitations (token, target_mc_server) VALUES ('legacy-token', 'srv')"); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("INSERT INTO links (guild_id, target_mc_server) VALUES ('g1', 'srv')"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open with legacy schema: %v", err)
	}
	defer st.Close()

	invites, err := st.ListInvitations()
	if err != nil || len(invites) != 1 {
		t.Fatalf("ListInvitations after migration: %v %v", invites, err)
	}
	if invites[0].MaxUses != 0 {
		t.Errorf("legacy token max_uses = %d, want 0 (unlimited)", invites[0].MaxUses)
	}

	link, err := st.GetLink("g1")
	if err != nil || link.TargetServer != "srv" {
		t.Errorf("GetLink after migration = %+v, %v", link, err)
	}
	if !link.JoinEnabled {
		t.Error("legacy link should default to join_enabled=true")
	}
}

func TestTokenUseLimits(t *testing.T) {
	st := testStore(t)

	if err := st.CreateInvitation("single", "srv", "A", 1, nil); err != nil {
		t.Fatalf("CreateInvitation: %v", err)
	}
	if _, err := st.ConsumeAndLink("g1", "single", "r", "", true); err != nil {
		t.Fatalf("first link: %v", err)
	}
	if _, err := st.ConsumeAndLink("g2", "single", "r", "", true); err == nil || err.Error() != "token has no uses left" {
		t.Fatalf("second link err = %v", err)
	}

	if err := st.CreateInvitation("unlimited", "srv", "A", 0, nil); err != nil {
		t.Fatalf("CreateInvitation: %v", err)
	}
	for _, guild := range []string{"g3", "g4"} {
		if _, err := st.ConsumeAndLink(guild, "unlimited", "r", "", true); err != nil {
			t.Fatalf("unlimited link %s: %v", guild, err)
		}
	}

	if _, err := st.ConsumeAndLink("g5", "ffffffffffffffffffffffffffffffff", "r", "", true); err == nil || err.Error() != "invalid token" {
		t.Errorf("unknown token err = %v", err)
	}
}

func TestTokenExpiry(t *testing.T) {
	st := testStore(t)

	expired := time.Now().UTC().Add(-time.Hour)
	if err := st.CreateInvitation("expired", "srv", "A", 0, &expired); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ConsumeAndLink("g1", "expired", "r", "", true); err == nil || err.Error() != "token expired" {
		t.Errorf("expired link err = %v", err)
	}

	// An expired-but-unused token must still be listed with its expiry.
	invites, err := st.ListInvitations()
	if err != nil || len(invites) != 1 || invites[0].ExpiresAt == nil {
		t.Fatalf("ListInvitations: %v %v", invites, err)
	}
	if invites[0].ExpiresAt.After(time.Now()) {
		t.Errorf("expiry = %v, want past", invites[0].ExpiresAt)
	}

	future := time.Now().UTC().Add(24 * time.Hour)
	if err := st.CreateInvitation("valid", "srv", "A", 0, &future); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ConsumeAndLink("g2", "valid", "r", "", true); err != nil {
		t.Errorf("unexpired link: %v", err)
	}
}

func TestLinkUpsertPreservesLinkedAt(t *testing.T) {
	st := testStore(t)

	if err := st.CreateInvitation("tok", "srv", "A", 0, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ConsumeAndLink("g1", "tok", "r1", "c1", true); err != nil {
		t.Fatal(err)
	}
	var linkedAt string
	if err := st.db.QueryRow("SELECT linked_at FROM links WHERE guild_id = 'g1'").Scan(&linkedAt); err != nil {
		t.Fatal(err)
	}

	// Re-link with the same (unlimited) token updates settings without
	// resetting linked_at — the reason the upsert avoids INSERT OR REPLACE.
	if _, err := st.ConsumeAndLink("g1", "tok", "r2", "", false); err != nil {
		t.Fatal(err)
	}
	var linkedAt2 string
	if err := st.db.QueryRow("SELECT linked_at FROM links WHERE guild_id = 'g1'").Scan(&linkedAt2); err != nil {
		t.Fatal(err)
	}
	if linkedAt != linkedAt2 {
		t.Errorf("re-link reset linked_at: %q -> %q", linkedAt, linkedAt2)
	}

	link, err := st.GetLink("g1")
	if err != nil || link.RoleID != "r2" || link.ChannelID != "" || link.JoinEnabled {
		t.Errorf("GetLink after re-link = %+v, %v", link, err)
	}

	links, err := st.ListLinks()
	if err != nil || len(links) != 1 {
		t.Errorf("ListLinks = %v, %v", links, err)
	}

	if err := st.SetJoinEnabled("g1", true); err != nil {
		t.Fatalf("SetJoinEnabled: %v", err)
	}
	if link, _ = st.GetLink("g1"); !link.JoinEnabled {
		t.Error("SetJoinEnabled(true) had no effect")
	}
	if err := st.SetJoinEnabled("missing", true); err == nil || err.Error() != "guild link not found" {
		t.Errorf("SetJoinEnabled on missing guild err = %v", err)
	}

	if err := st.UnlinkGuild("g1"); err != nil {
		t.Fatalf("UnlinkGuild: %v", err)
	}
	if err := st.UnlinkGuild("g1"); err == nil || err.Error() != "guild link not found" {
		t.Errorf("double unlink err = %v", err)
	}
}

func TestRevokeInvitation(t *testing.T) {
	st := testStore(t)
	if err := st.CreateInvitation("tok", "srv", "A", 1, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.RevokeInvitation("tok"); err != nil {
		t.Fatalf("RevokeInvitation: %v", err)
	}
	if err := st.RevokeInvitation("tok"); err == nil || err.Error() != "invitation token not found" {
		t.Errorf("double revoke err = %v", err)
	}
}

func TestOpenConfiguresWALBusyTimeoutAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secure.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	var journalMode string
	if err := st.db.QueryRow("PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatal(err)
	}
	if journalMode != "wal" {
		t.Errorf("journal_mode = %q, want wal", journalMode)
	}

	var busyTimeout int
	if err := st.db.QueryRow("PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatal(err)
	}
	if busyTimeout != 5000 {
		t.Errorf("busy_timeout = %d, want 5000", busyTimeout)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("database mode = %o, want 600", info.Mode().Perm())
	}
}

func TestOpenTightensLegacyDatabasePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := openRaw(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("CREATE TABLE INV_TMP (x TEXT)"); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("DROP TABLE INV_TMP"); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("legacy database mode = %o, want 600", info.Mode().Perm())
	}
}

func TestConsumeAndLinkConcurrentSingleUseToken(t *testing.T) {
	st := testStore(t)
	if err := st.CreateInvitation("single", "srv", "A", 1, nil); err != nil {
		t.Fatal(err)
	}

	const attempts = 20
	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := range attempts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			guildID := fmt.Sprintf("g%d", i)
			if _, err := st.ConsumeAndLink(guildID, "single", "r", "", true); err == nil {
				successes.Add(1)
			}
		}(i)
	}
	wg.Wait()

	if successes.Load() != 1 {
		t.Errorf("successful consumes = %d, want 1", successes.Load())
	}
	invites, err := st.ListInvitations()
	if err != nil || len(invites) != 1 {
		t.Fatalf("ListInvitations: %v %v", invites, err)
	}
	if invites[0].Uses != 1 {
		t.Errorf("uses = %d, want 1", invites[0].Uses)
	}
}

func TestOpenSecuresWALSidecars(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secure.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	if err := st.CreateInvitation("tok", "srv", "A", 0, nil); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		info, err := os.Stat(p)
		if errors.Is(err, os.ErrNotExist) && p != path {
			continue
		}
		if err != nil {
			t.Fatalf("stat %s: %v", p, err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s mode = %o, want 600", filepath.Base(p), info.Mode().Perm())
		}
	}
}
