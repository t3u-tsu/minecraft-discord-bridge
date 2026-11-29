package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type WhitelistEntry struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

func (e *Engine) WhitelistList(server string) (string, error) {
	srv, err := e.server(server)
	if err != nil {
		return "", err
	}
	return e.rconExecute(srv, "whitelist list")
}

// WhitelistAdd adds username (a plain gamertag when bedrock is set) after
// validating it. Java players are added by UUID: the name could be renamed
// between the profile lookup and the add. Bedrock players have no Mojang
// profile and are added by their prefixed name.
func (e *Engine) WhitelistAdd(server, username string, bedrock bool) (string, error) {
	srv, err := e.server(server)
	if err != nil {
		return "", err
	}

	if bedrock {
		if !validBedrockGamertag(username) {
			return "", errors.New("invalid Bedrock gamertag")
		}
		return e.rconExecute(srv, "whitelist add "+srv.BedrockPrefix+username)
	}

	if !validJavaUsername(username) {
		return "", errors.New("invalid Minecraft username")
	}
	uuid, err := resolveUUID(username)
	if err != nil {
		return "", fmt.Errorf("UUID resolution failed: %w", err)
	}
	return e.rconExecute(srv, "whitelist add "+dashedUUID(uuid))
}

// WhitelistRemove edits whitelist.json directly instead of using the RCON
// "whitelist remove" command: the file is keyed by UUID, so renamed or
// Bedrock players — which the RCON command cannot resolve — can only be
// removed this way. The username matches with or without the Bedrock prefix.
func (e *Engine) WhitelistRemove(server, username string) (string, error) {
	srv, err := e.server(server)
	if err != nil {
		return "", err
	}
	if srv.WhitelistPath == "" {
		return "", errors.New("whitelist_path not configured")
	}

	entries, err := readWhitelistFile(srv.WhitelistPath)
	if err != nil {
		return "", err
	}

	want := strings.TrimPrefix(username, srv.BedrockPrefix)
	kept := make([]WhitelistEntry, 0, len(entries))
	removed := false
	for _, entry := range entries {
		stored := strings.TrimPrefix(entry.Name, srv.BedrockPrefix)
		if strings.EqualFold(stored, want) {
			removed = true
			continue
		}
		kept = append(kept, entry)
	}
	if !removed {
		return "", errors.New("player not in whitelist file")
	}

	if err := writeWhitelistFile(srv.WhitelistPath, kept); err != nil {
		return "", err
	}
	return e.rconExecute(srv, "whitelist reload")
}

func readWhitelistFile(path string) ([]WhitelistEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading whitelist: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return []WhitelistEntry{}, nil
	}

	var entries []WhitelistEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("parsing whitelist: %w", err)
	}
	return entries, nil
}

// writeWhitelistFile writes via temp file + rename so the server never
// observes a half-written whitelist.json.
func writeWhitelistFile(path string, entries []WhitelistEntry) error {
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding whitelist: %w", err)
	}

	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".whitelist-*.tmp")
	if err != nil {
		return fmt.Errorf("writing whitelist: %w", err)
	}
	tmpPath := tmp.Name()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("writing whitelist: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("writing whitelist: %w", err)
	}
	if err := os.Chmod(tmpPath, mode); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("writing whitelist: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("writing whitelist: %w", err)
	}
	return nil
}
