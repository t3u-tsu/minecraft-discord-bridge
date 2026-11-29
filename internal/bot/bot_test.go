package bot

import (
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/engine"
)

func interactionWith(channelID string, roles ...string) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ChannelID: channelID,
		Member:    &discordgo.Member{Roles: roles},
	}}
}

func TestJoinBlocked(t *testing.T) {
	link := engine.Link{RoleID: "r1", JoinEnabled: true}
	if msg := joinBlocked(link); msg != "" {
		t.Errorf("join should be allowed, got %q", msg)
	}
	link.JoinEnabled = false
	if msg := joinBlocked(link); msg == "" || !strings.Contains(msg, "r1") {
		t.Errorf("joinBlocked = %q, want message mentioning the role", msg)
	}
}

func interactionWithNoMember(channelID string) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ChannelID: channelID}}
}

func TestWhitelistBlocked(t *testing.T) {
	link := engine.Link{RoleID: "r1", ChannelID: "c1"}

	cases := []struct {
		name string
		i    *discordgo.InteractionCreate
		want string // "" = allowed
	}{{"member with role in right channel", interactionWith("c1", "r1"), ""},
		{"member with role in wrong channel", interactionWith("c2", "r1"), "channel"},
		{"member without role", interactionWith("c1", "other"), "role"},
		{"nil member without role", interactionWithNoMember("c1"), "role"},
	}
	for _, tc := range cases {
		msg := whitelistBlocked(tc.i, link)
		if tc.want == "" && msg != "" {
			t.Errorf("%s: expected allowed, got %q", tc.name, msg)
		}
		if tc.want != "" && msg == "" {
			t.Errorf("%s: expected %q message, got allowed", tc.name, tc.want)
		}
	}

	// No channel restriction: any channel goes, but the role still gates.
	link.ChannelID = ""
	if msg := whitelistBlocked(interactionWith("anywhere", "r1"), link); msg != "" {
		t.Errorf("unrestricted channel should be allowed, got %q", msg)
	}

	// No role configured: everything is open (linking misconfiguration is
	// the operator's choice).
	link.RoleID = ""
	if msg := whitelistBlocked(interactionWith("anywhere"), link); msg != "" {
		t.Errorf("no-role link should be allowed, got %q", msg)
	}
}
