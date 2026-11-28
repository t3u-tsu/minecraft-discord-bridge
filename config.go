package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Discord struct {
		Token        string `toml:"token"`
		AdminGuildID string `toml:"admin_guild_id"`
	} `toml:"discord"`

	Database struct {
		Path string `toml:"path"`
	} `toml:"database"`

	Bridge struct {
		SocketPath        string   `toml:"socket_path"`
		SocketAllowedUIDs []uint32 `toml:"socket_allowed_uids"`
	} `toml:"bridge"`

	Servers map[string]MCServerConfig `toml:"servers"`
}

type MCServerConfig struct {
	Network       string `toml:"network"` // "tcp" or "unix"
	Address       string `toml:"address"` // "127.0.0.1:25575" or "/run/minecraft/my-server.rcon"
	WhitelistPath string `toml:"whitelist_path"`
	Password      string `toml:"password"`

	// Prefix that Geyser/Floodgate prepends to Bedrock player names in the
	// whitelist (usually ".").
	BedrockPrefix string `toml:"bedrock_prefix"`
}

func LoadConfig(path string) (*Config, error) {
	var config Config
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if _, err := toml.Decode(string(data), &config); err != nil {
		return nil, err
	}

	// 環境変数による上書き (sops-nix 対応)
	if envToken := os.Getenv("DISCORD_TOKEN"); envToken != "" {
		config.Discord.Token = envToken
	}
	if envAdmin := os.Getenv("DISCORD_ADMIN_GUILD_ID"); envAdmin != "" {
		config.Discord.AdminGuildID = envAdmin
	}

	for name, srv := range config.Servers {
		if envPass := os.Getenv("RCON_PASS_" + name); envPass != "" {
			srv.Password = envPass
			config.Servers[name] = srv
		}
	}

	if err := config.validate(); err != nil {
		return nil, err
	}
	return &config, nil
}

func (c *Config) validate() error {
	for name, srv := range c.Servers {
		switch srv.Network {
		case "tcp", "unix":
		default:
			return &configError{server: name, msg: fmt.Sprintf("network must be %q or %q, got %q", "tcp", "unix", srv.Network)}
		}
		if srv.Address == "" {
			return &configError{server: name, msg: "address is required"}
		}
		if srv.BedrockPrefix == "" {
			srv.BedrockPrefix = "."
			c.Servers[name] = srv
		}
		if strings.ContainsAny(srv.BedrockPrefix, " \t") {
			return &configError{server: name, msg: "bedrock_prefix must not contain whitespace"}
		}
	}
	return nil
}

type configError struct {
	server string
	msg    string
}

func (e *configError) Error() string {
	return "server '" + e.server + "': " + e.msg
}
