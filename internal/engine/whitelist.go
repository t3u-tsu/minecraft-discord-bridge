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
	return e.rconExecute(server, srv, "whitelist list")
}

func (e *Engine) WhitelistAdd(server, username string, bedrock bool) (string, error) {
	srv, err := e.server(server)
	if err != nil {
		return "", err
	}

	command := ""
	if bedrock {
		if !validBedrockGamertag(username) {
			return "", errors.New("invalid Bedrock gamertag")
		}
		command = "whitelist add " + srv.BedrockPrefix + username
	} else {
		if !validJavaUsername(username) {
			return "", errors.New("invalid Minecraft username")
		}
		uuid, err := resolveUUID(username)
		if err != nil {
			return "", fmt.Errorf("UUID resolution failed: %w", err)
		}
		if !validMojangID(uuid) {
			return "", errors.New("UUID resolution failed: invalid UUID")
		}
		command = "whitelist add " + dashedUUID(uuid)
	}

	mu := e.whitelistMutex(server)
	mu.Lock()
	defer mu.Unlock()
	return e.rconExecute(server, srv, command)
}

func (e *Engine) WhitelistRemove(server, username string) (string, error) {
	if strings.TrimSpace(username) == "" {
		return "", errors.New("username is required")
	}
	srv, err := e.server(server)
	if err != nil {
		return "", err
	}
	if srv.WhitelistPath == "" {
		return "", errors.New("whitelist_path not configured")
	}

	mu := e.whitelistMutex(server)
	mu.Lock()
	defer mu.Unlock()

	entries, err := readWhitelistFile(srv.WhitelistPath)
	if err != nil {
		return "", err
	}

	kept := make([]WhitelistEntry, 0, len(entries))
	removed := false
	for _, entry := range entries {
		if whitelistNameMatches(entry.Name, username, srv.BedrockPrefix) {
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
	return e.rconExecute(server, srv, "whitelist reload")
}

func whitelistNameMatches(storedName, username, bedrockPrefix string) bool {
	if strings.EqualFold(storedName, username) {
		return true
	}
	return bedrockPrefix != "" && strings.EqualFold(storedName, bedrockPrefix+username)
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
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to overwrite non-regular whitelist path %s", path)
		}
		mode = info.Mode().Perm()
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".whitelist-*.tmp")
	if err != nil {
		return fmt.Errorf("writing whitelist: %w", err)
	}
	tmpPath := tmp.Name()

	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("writing whitelist: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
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
