package engine

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/store"
)

// GenerateToken returns an opaque 128-bit hex token; it carries no server
// name or other guessable structure.
func GenerateToken() (string, error) {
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
	if _, err := e.server(server); err != nil {
		return "", err
	}

	token, err := GenerateToken()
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

func (e *Engine) ListInvites() ([]store.Invitation, error) {
	return e.store.ListInvitations()
}

func (e *Engine) RevokeInvite(token string) error {
	return e.store.RevokeInvitation(token)
}

// LinkGuild consumes one use of the token and links the guild.
func (e *Engine) LinkGuild(guildID, token, roleID, channelID string, joinEnabled bool) (string, error) {
	return e.store.ConsumeAndLink(guildID, token, roleID, channelID, joinEnabled)
}

func (e *Engine) GetLink(guildID string) (store.Link, error) {
	return e.store.GetLink(guildID)
}

func (e *Engine) ListLinks() ([]store.Link, error) {
	return e.store.ListLinks()
}

func (e *Engine) UnlinkGuild(guildID string) error {
	return e.store.UnlinkGuild(guildID)
}

func (e *Engine) SetJoinEnabled(guildID string, enabled bool) error {
	return e.store.SetJoinEnabled(guildID, enabled)
}
