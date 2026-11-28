package main

import (
	"fmt"
	"strings"
	"time"
)

// Core operations return errors whose messages are shown to the end user as-is;
// the socket layer adds the "Error: " prefix on the wire.

// InviteCreate issues a token for server. maxUses 0 means unlimited;
// ttlDays 0 means no expiry. Both default to the secure choice (1 use) at
// the command front-ends when omitted.
func InviteCreate(db *Database, cfg *Config, server, name string, maxUses, ttlDays int) (string, error) {
	if _, err := lookupServer(cfg, server); err != nil {
		return "", err
	}

	token, err := GenerateToken()
	if err != nil {
		return "", fmt.Errorf("token generation failed: %w", err)
	}

	expiresAt := ""
	if ttlDays > 0 {
		expiresAt = time.Now().UTC().AddDate(0, 0, ttlDays).Format(time.RFC3339)
	}

	if err := db.CreateInvitation(token, server, name, maxUses, expiresAt); err != nil {
		return "", err
	}
	return token, nil
}

func lookupServer(cfg *Config, server string) (MCServerConfig, error) {
	srv, ok := cfg.Servers[server]
	if !ok {
		return MCServerConfig{}, fmt.Errorf("server '%s' not found", server)
	}
	return srv, nil
}

func rconExecute(srv MCServerConfig, command string) (string, error) {
	client, err := DialRCON(srv.Network, srv.Address, srv.Password)
	if err != nil {
		return "", err
	}
	defer client.Close()
	return client.Execute(command)
}

func formatInvitations(list []Invitation) string {
	var sb strings.Builder
	for _, i := range list {
		uses := "unlimited"
		if i.MaxUses > 0 {
			uses = fmt.Sprintf("%d/%d", i.Uses, i.MaxUses)
		}
		expires := "never"
		if i.ExpiresAt != "" {
			expires = i.ExpiresAt
		}
		fmt.Fprintf(&sb, "- %s | %s | %s | uses %s | expires %s\n", i.Token, i.TargetServer, i.Name, uses, expires)
	}
	return sb.String()
}

func formatLinks(list []LinkInfo) string {
	var sb strings.Builder
	for _, l := range list {
		join := "off"
		if l.JoinEnabled {
			join = "on"
		}
		fmt.Fprintf(&sb, "- Guild: %s | Server: %s | Role: %s | Channel: %s | Join: %s\n", l.GuildID, l.TargetServer, l.RoleID, l.ChannelID, join)
	}
	return sb.String()
}

func serverNames(cfg *Config) []string {
	names := make([]string, 0, len(cfg.Servers))
	for name := range cfg.Servers {
		names = append(names, name)
	}
	return names
}
