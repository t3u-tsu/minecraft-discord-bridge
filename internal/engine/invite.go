package engine

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Invitation and Link are the engine's domain views of the persisted rows;
// consumers never see the store types.

type Invitation struct {
	Token     string
	Server    string
	Name      string
	Uses      int
	MaxUses   int
	ExpiresAt *time.Time
}

type Link struct {
	GuildID      string
	TargetServer string
	RoleID       string
	ChannelID    string
	JoinEnabled  bool
}

// generateToken returns an opaque 128-bit hex token; it carries no server
// name or other guessable structure.
func generateToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// CreateInvite issues a token for server. maxUses 0 means unlimited;
// ttlDays 0 means no expiry. The command front-ends default both to the
// safe choice (1 use) when omitted.
func (e *Engine) CreateInvite(server, name string, maxUses, ttlDays int) (string, error) {
	if maxUses < 0 {
		return "", errors.New("max_uses must not be negative")
	}
	if ttlDays < 0 {
		return "", errors.New("ttl_days must not be negative")
	}
	if _, err := e.server(server); err != nil {
		return "", err
	}

	token, err := generateToken()
	if err != nil {
		return "", fmt.Errorf("token generation failed: %w", err)
	}

	var expiresAt *time.Time
	if ttlDays > 0 {
		t := time.Now().UTC().AddDate(0, 0, ttlDays)
		expiresAt = &t
	}

	if err := e.store.CreateInvitation(token, server, name, maxUses, expiresAt); err != nil {
		return "", err
	}
	return token, nil
}

func (e *Engine) ListInvites() ([]Invitation, error) {
	rows, err := e.store.ListInvitations()
	if err != nil {
		return nil, err
	}
	invites := make([]Invitation, 0, len(rows))
	for _, r := range rows {
		invites = append(invites, Invitation{
			Token: r.Token, Server: r.TargetServer, Name: r.Name,
			Uses: r.Uses, MaxUses: r.MaxUses, ExpiresAt: r.ExpiresAt,
		})
	}
	return invites, nil
}

func (e *Engine) RevokeInvite(token string) error {
	return e.store.RevokeInvitation(token)
}

// LinkGuild consumes one use of the token and links the guild.
func (e *Engine) LinkGuild(guildID, token, roleID, channelID string, joinEnabled bool) (string, error) {
	return e.store.ConsumeAndLink(guildID, token, roleID, channelID, joinEnabled)
}

func (e *Engine) GetLink(guildID string) (Link, error) {
	l, err := e.store.GetLink(guildID)
	if err != nil {
		return Link{}, err
	}
	return Link{
		GuildID: l.GuildID, TargetServer: l.TargetServer, RoleID: l.RoleID,
		ChannelID: l.ChannelID, JoinEnabled: l.JoinEnabled,
	}, nil
}

func (e *Engine) ListLinks() ([]Link, error) {
	rows, err := e.store.ListLinks()
	if err != nil {
		return nil, err
	}
	links := make([]Link, 0, len(rows))
	for _, l := range rows {
		links = append(links, Link{
			GuildID: l.GuildID, TargetServer: l.TargetServer, RoleID: l.RoleID,
			ChannelID: l.ChannelID, JoinEnabled: l.JoinEnabled,
		})
	}
	return links, nil
}

func (e *Engine) UnlinkGuild(guildID string) error {
	return e.store.UnlinkGuild(guildID)
}

func (e *Engine) SetJoinEnabled(guildID string, enabled bool) error {
	return e.store.SetJoinEnabled(guildID, enabled)
}
