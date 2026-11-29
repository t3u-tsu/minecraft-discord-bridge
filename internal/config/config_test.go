package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadAppliesDefaults(t *testing.T) {
	path := writeConfig(t, `
[discord]
token = "t"
admin_guild_id = "g1"
[database]
path = "/tmp/db.sqlite"
[bridge]
socket_path = "/tmp/s.sock"
[servers.srv]
network = "tcp"
address = "127.0.0.1:25575"
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Discord.Token != "t" || cfg.Discord.AdminGuildID != "g1" {
		t.Errorf("discord = %+v", cfg.Discord)
	}
	if cfg.Servers["srv"].BedrockPrefix != "." {
		t.Errorf("bedrock_prefix default = %q, want '.'", cfg.Servers["srv"].BedrockPrefix)
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	path := writeConfig(t, `
[database]
path = "/tmp/db.sqlite"
[bridge]
socket_path = "/tmp/s.sock"
[servers.srv]
network = "unix"
address = "/run/x.rcon"
`)
	t.Setenv("DISCORD_TOKEN", "env-token")
	t.Setenv("DISCORD_ADMIN_GUILD_ID", "env-guild")
	t.Setenv("RCON_PASS_srv", "env-pass")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Discord.Token != "env-token" || cfg.Discord.AdminGuildID != "env-guild" {
		t.Errorf("discord env overrides not applied: %+v", cfg.Discord)
	}
	if cfg.Servers["srv"].Password != "env-pass" {
		t.Errorf("RCON_PASS_srv not applied: %q", cfg.Servers["srv"].Password)
	}
}

func TestLoadRejectsInvalidServers(t *testing.T) {
	cases := map[string]string{
		"network": `
[database]
path = "x"
[servers.srv]
network = "webrtc"
address = "a"
`,
		"address": `
[database]
path = "x"
[servers.srv]
network = "tcp"
`,
		"bedrock_prefix whitespace": `
[database]
path = "x"
[servers.srv]
network = "tcp"
address = "a"
bedrock_prefix = " "
`,
	}
	for name, content := range cases {
		if _, err := Load(writeConfig(t, content)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}
