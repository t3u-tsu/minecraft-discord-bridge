// Package store persists invitations and guild links in SQLite.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS invitations (
	token TEXT PRIMARY KEY,
	target_mc_server TEXT NOT NULL,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	max_uses INTEGER NOT NULL DEFAULT 0,
	uses INTEGER NOT NULL DEFAULT 0,
	expires_at TEXT
);
CREATE TABLE IF NOT EXISTS links (
	guild_id TEXT PRIMARY KEY,
	target_mc_server TEXT NOT NULL,
	linked_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	join_enabled INTEGER NOT NULL DEFAULT 1
);
`

var migrations = []struct {
	table  string
	column string
	ddl    string
}{
	{"invitations", "name", "ALTER TABLE invitations ADD COLUMN name TEXT DEFAULT ''"},
	{"links", "management_role_id", "ALTER TABLE links ADD COLUMN management_role_id TEXT DEFAULT ''"},
	{"links", "allowed_channel_id", "ALTER TABLE links ADD COLUMN allowed_channel_id TEXT DEFAULT ''"},
	// max_uses defaults to 0 so pre-existing tokens keep their legacy
	// unlimited semantics; new tokens always pass an explicit value.
	{"invitations", "max_uses", "ALTER TABLE invitations ADD COLUMN max_uses INTEGER NOT NULL DEFAULT 0"},
	{"invitations", "uses", "ALTER TABLE invitations ADD COLUMN uses INTEGER NOT NULL DEFAULT 0"},
	{"invitations", "expires_at", "ALTER TABLE invitations ADD COLUMN expires_at TEXT"},
	{"links", "join_enabled", "ALTER TABLE links ADD COLUMN join_enabled INTEGER NOT NULL DEFAULT 1"},
}

const sqliteDSNParams = "_busy_timeout=5000&_journal_mode=WAL&_txlock=immediate"

func sqliteDSN(path string) string {
	if path == "" {
		return path
	}
	return path + "?" + sqliteDSNParams
}

func prepareDatabaseFile(path string) error {
	if path == ":memory:" || path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

func tightenDatabasePermissions(path string) error {
	if path == ":memory:" || path == "" {
		return nil
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(p, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Open connects to the SQLite database at path and applies pending schema
// migrations in place.
func Open(path string) (*Store, error) {
	if err := prepareDatabaseFile(path); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", sqliteDSN(path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}

	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}

	// Rows written before a migration may hold NULL where the app expects "".
	for _, q := range []string{
		"UPDATE invitations SET name = '' WHERE name IS NULL",
		"UPDATE links SET management_role_id = '' WHERE management_role_id IS NULL",
		"UPDATE links SET allowed_channel_id = '' WHERE allowed_channel_id IS NULL",
	} {
		if _, err := db.Exec(q); err != nil {
			log.Printf("[store] cleanup failed (%q): %v", q, err)
		}
	}

	if err := tightenDatabasePermissions(path); err != nil {
		db.Close()
		return nil, err
	}

	return &Store{db: db}, nil
}

func migrate(db *sql.DB) error {
	for _, m := range migrations {
		// m.table and m.column are compile-time constants, not user input.
		q := fmt.Sprintf("SELECT count(*) FROM pragma_table_info('%s') WHERE name = '%s'", m.table, m.column)
		var count int
		if err := db.QueryRow(q).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		log.Printf("[store] migrating: adding column '%s' to %s", m.column, m.table)
		if _, err := db.Exec(m.ddl); err != nil {
			return fmt.Errorf("adding column '%s': %w", m.column, err)
		}
	}
	return nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

type Invitation struct {
	Token        string
	TargetServer string
	Name         string
	CreatedAt    string
	MaxUses      int
	Uses         int
	ExpiresAt    *time.Time
}

func (s *Store) CreateInvitation(token, targetServer, name string, maxUses int, expiresAt *time.Time) error {
	var expires any
	if expiresAt != nil {
		expires = expiresAt.UTC().Format(time.RFC3339)
	}
	_, err := s.db.Exec(
		"INSERT INTO invitations (token, target_mc_server, name, max_uses, uses, expires_at) VALUES (?, ?, ?, ?, 0, ?)",
		token, targetServer, name, maxUses, expires)
	return err
}

func scanInvitations(rows *sql.Rows) ([]Invitation, error) {
	defer rows.Close()
	var list []Invitation
	for rows.Next() {
		var i Invitation
		var expires sql.NullString
		if err := rows.Scan(&i.Token, &i.TargetServer, &i.Name, &i.CreatedAt, &i.MaxUses, &i.Uses, &expires); err != nil {
			return nil, err
		}
		if expires.Valid {
			t, err := time.Parse(time.RFC3339, expires.String)
			if err != nil {
				return nil, fmt.Errorf("token %s has invalid expiry %q: %w", i.Token, expires.String, err)
			}
			i.ExpiresAt = &t
		}
		list = append(list, i)
	}
	return list, rows.Err()
}

func (s *Store) ListInvitations() ([]Invitation, error) {
	rows, err := s.db.Query("SELECT token, target_mc_server, name, created_at, max_uses, uses, expires_at FROM invitations")
	if err != nil {
		return nil, err
	}
	return scanInvitations(rows)
}

func (s *Store) RevokeInvitation(token string) error {
	res, err := s.db.Exec("DELETE FROM invitations WHERE token = ?", token)
	if err != nil {
		return err
	}
	count, _ := res.RowsAffected()
	if count == 0 {
		return errors.New("invitation token not found")
	}
	return nil
}

// ConsumeAndLink spends one use of the token and upserts the guild link, both
// inside one transaction so concurrent links cannot exceed max_uses.
func (s *Store) ConsumeAndLink(guildID, token, roleID, channelID string, joinEnabled bool) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	var targetServer string
	var expires sql.NullString
	err = tx.QueryRow(
		"SELECT target_mc_server, expires_at FROM invitations WHERE token = ?",
		token).Scan(&targetServer, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("invalid token")
	}
	if err != nil {
		return "", err
	}
	if expires.Valid {
		expiry, err := time.Parse(time.RFC3339, expires.String)
		if err != nil {
			return "", fmt.Errorf("token has invalid expiry: %w", err)
		}
		if time.Now().UTC().After(expiry) {
			return "", errors.New("token expired")
		}
	}

	res, err := tx.Exec(
		"UPDATE invitations SET uses = uses + 1 WHERE token = ? AND (max_uses = 0 OR uses < max_uses)",
		token)
	if err != nil {
		return "", err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return "", err
	}
	if affected != 1 {
		return "", errors.New("token has no uses left")
	}

	// The upsert (not INSERT OR REPLACE) keeps linked_at across re-links.
	_, err = tx.Exec(`
		INSERT INTO links (guild_id, target_mc_server, management_role_id, allowed_channel_id, join_enabled)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(guild_id) DO UPDATE SET
			target_mc_server = excluded.target_mc_server,
			management_role_id = excluded.management_role_id,
			allowed_channel_id = excluded.allowed_channel_id,
			join_enabled = excluded.join_enabled`,
		guildID, targetServer, roleID, channelID, joinEnabled)
	if err != nil {
		return "", err
	}

	return targetServer, tx.Commit()
}

type Link struct {
	GuildID      string
	TargetServer string
	RoleID       string
	ChannelID    string
	JoinEnabled  bool
}

func (s *Store) GetLink(guildID string) (Link, error) {
	var l Link
	err := s.db.QueryRow(
		"SELECT guild_id, target_mc_server, management_role_id, allowed_channel_id, join_enabled FROM links WHERE guild_id = ?",
		guildID).Scan(&l.GuildID, &l.TargetServer, &l.RoleID, &l.ChannelID, &l.JoinEnabled)
	if errors.Is(err, sql.ErrNoRows) {
		return Link{}, errors.New("this guild is not linked to any Minecraft server")
	}
	if err != nil {
		return Link{}, err
	}
	return l, nil
}

func (s *Store) ListLinks() ([]Link, error) {
	rows, err := s.db.Query("SELECT guild_id, target_mc_server, management_role_id, allowed_channel_id, join_enabled FROM links")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Link
	for rows.Next() {
		var l Link
		if err := rows.Scan(&l.GuildID, &l.TargetServer, &l.RoleID, &l.ChannelID, &l.JoinEnabled); err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	return list, rows.Err()
}

func (s *Store) UnlinkGuild(guildID string) error {
	res, err := s.db.Exec("DELETE FROM links WHERE guild_id = ?", guildID)
	if err != nil {
		return err
	}
	count, _ := res.RowsAffected()
	if count == 0 {
		return errors.New("guild link not found")
	}
	return nil
}

func (s *Store) SetJoinEnabled(guildID string, enabled bool) error {
	res, err := s.db.Exec("UPDATE links SET join_enabled = ? WHERE guild_id = ?", enabled, guildID)
	if err != nil {
		return err
	}
	count, _ := res.RowsAffected()
	if count == 0 {
		return errors.New("guild link not found")
	}
	return nil
}
