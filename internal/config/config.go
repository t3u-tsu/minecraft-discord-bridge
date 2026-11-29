// Package config loads and validates the bridge's TOML configuration.
package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
)

type Discord struct {
	Token        string `toml:"token"`
	AdminGuildID string `toml:"admin_guild_id"`
}

type Database struct {
	Path string `toml:"path"`
}

type Bridge struct {
	SocketPath        string   `toml:"socket_path"`
	SocketAllowedUIDs []uint32 `toml:"socket_allowed_uids"`
}

type Server struct {
	Network       string `toml:"network"` // "tcp" or "unix"
	Address       string `toml:"address"` // "127.0.0.1:25575" or "/run/minecraft/x.rcon"
	WhitelistPath string `toml:"whitelist_path"`
	Password      string `toml:"password"`

	// Prefix that Geyser/Floodgate prepends to Bedrock player names in the
	// whitelist (usually ".").
	BedrockPrefix string `toml:"bedrock_prefix"`
}

type Config struct {
	Discord  Discord           `toml:"discord"`
	Database Database          `toml:"database"`
	Bridge   Bridge            `toml:"bridge"`
	Servers  map[string]Server `toml:"servers"`
}

// Load reads the TOML file at path and applies environment overrides
// (DISCORD_TOKEN, DISCORD_ADMIN_GUILD_ID, RCON_PASS_<server>), which exist so
// secrets can be injected by systemd/sops-nix instead of the world-readable
// store.
func Load(path string) (*Config, error) {
	var c Config
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if _, err := toml.Decode(string(data), &c); err != nil {
		return nil, err
	}

	if v := os.Getenv("DISCORD_TOKEN"); v != "" {
		c.Discord.Token = v
	}
	if v := os.Getenv("DISCORD_ADMIN_GUILD_ID"); v != "" {
		c.Discord.AdminGuildID = v
	}
	for name, srv := range c.Servers {
		if v := os.Getenv("RCON_PASS_" + name); v != "" {
			srv.Password = v
			c.Servers[name] = srv
		}
	}

	if err := c.normalize(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) normalize() error {
	for name, srv := range c.Servers {
		switch srv.Network {
		case "tcp", "unix":
		default:
			return fmt.Errorf("server %q: network must be %q or %q, got %q", name, "tcp", "unix", srv.Network)
		}
		if srv.Address == "" {
			return fmt.Errorf("server %q: address is required", name)
		}
		if srv.BedrockPrefix == "" {
			srv.BedrockPrefix = "."
			c.Servers[name] = srv
		}
		if strings.ContainsAny(srv.BedrockPrefix, " \t") {
			return fmt.Errorf("server %q: bedrock_prefix must not contain whitespace", name)
		}
	}
	return nil
}
