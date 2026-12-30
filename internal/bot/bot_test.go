package bot

import (
	"errors"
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
		want string
	}{
		{"member with role in right channel", interactionWith("c1", "r1"), ""},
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

	link.ChannelID = ""
	if msg := whitelistBlocked(interactionWith("anywhere", "r1"), link); msg != "" {
		t.Errorf("unrestricted channel should be allowed, got %q", msg)
	}

	link.RoleID = ""
	if msg := whitelistBlocked(interactionWith("anywhere"), link); msg == "" {
		t.Errorf("no-role link must fail closed, got allowed")
	}
}

func TestAdminAuthorized(t *testing.T) {
	adminInteraction := func(guildID, adminGuildID string, perms int64, member bool) *discordgo.InteractionCreate {
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: guildID}}
		if member {
			i.Member = &discordgo.Member{Permissions: perms}
		}
		return i
	}

	cases := []struct {
		name         string
		i            *discordgo.InteractionCreate
		adminGuildID string
		want         bool
	}{
		{"admin in admin guild", adminInteraction("g1", "g1", discordgo.PermissionAdministrator, true), "g1", true},
		{"admin in other guild", adminInteraction("g2", "g1", discordgo.PermissionAdministrator, true), "g1", false},
		{"non-admin in admin guild", adminInteraction("g1", "g1", discordgo.PermissionManageGuild, true), "g1", false},
		{"nil member", adminInteraction("g1", "g1", 0, false), "g1", false},
		{"empty admin guild", adminInteraction("g1", "", discordgo.PermissionAdministrator, true), "", false},
		{"nil interaction", nil, "g1", false},
	}
	for _, tc := range cases {
		if got := adminAuthorized(tc.i, tc.adminGuildID); got != tc.want {
			t.Errorf("%s: adminAuthorized = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestGuildManagerAuthorized(t *testing.T) {
	makeInteraction := func(guildID string, perms int64, member bool) *discordgo.InteractionCreate {
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: guildID}}
		if member {
			i.Member = &discordgo.Member{Permissions: perms}
		}
		return i
	}
	cases := []struct {
		name string
		i    *discordgo.InteractionCreate
		want bool
	}{
		{"administrator", makeInteraction("g1", discordgo.PermissionAdministrator, true), true},
		{"manage guild", makeInteraction("g1", discordgo.PermissionManageGuild, true), true},
		{"ordinary member", makeInteraction("g1", discordgo.PermissionSendMessages, true), false},
		{"empty guild", makeInteraction("", discordgo.PermissionManageGuild, true), false},
		{"nil member", makeInteraction("g1", 0, false), false},
		{"nil interaction", nil, false},
	}
	for _, tc := range cases {
		if got := guildManagerAuthorized(tc.i); got != tc.want {
			t.Errorf("%s: guildManagerAuthorized = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRoleHasDangerousPermissions(t *testing.T) {
	dangerous := []int64{
		discordgo.PermissionAdministrator,
		discordgo.PermissionManageGuild,
		discordgo.PermissionManageRoles,
		discordgo.PermissionBanMembers,
		discordgo.PermissionKickMembers,
		discordgo.PermissionManageChannels,
		discordgo.PermissionManageWebhooks,
	}
	for _, perm := range dangerous {
		if !roleHasDangerousPermissions(perm) {
			t.Errorf("permission %d should be dangerous", perm)
		}
	}
	if roleHasDangerousPermissions(discordgo.PermissionSendMessages | discordgo.PermissionViewChannel) {
		t.Error("safe permissions flagged dangerous")
	}
	if roleHasDangerousPermissions(0) {
		t.Error("zero permissions flagged dangerous")
	}
}

func TestFindGuildRole(t *testing.T) {
	state := discordgo.NewState()
	guild := &discordgo.Guild{
		ID:    "g1",
		Roles: []*discordgo.Role{{ID: "r1", Permissions: discordgo.PermissionAdministrator}},
	}
	if err := state.GuildAdd(guild); err != nil {
		t.Fatalf("GuildAdd: %v", err)
	}
	s := &discordgo.Session{State: state}
	role, err := findGuildRole(s, "g1", "r1")
	if err != nil || role == nil || role.ID != "r1" {
		t.Fatalf("findGuildRole = %+v, %v", role, err)
	}
	if _, err := findGuildRole(nil, "g1", "r1"); err == nil {
		t.Error("nil session should fail role lookup")
	}
}

func TestNeutralizeTripleBackticks(t *testing.T) {
	for _, input := range []string{
		"line1\n```json\n{\"a\":1}\n```\nline2",
		"prefix ```` suffix",
		"`````",
	} {
		got := neutralizeTripleBackticks(input)
		if strings.Contains(got, "```") {
			t.Errorf("output still contains triple backticks: %q", got)
		}
	}
	if got := neutralizeTripleBackticks("line1\n```\nline2"); !strings.Contains(got, "line1") || !strings.Contains(got, "line2") {
		t.Errorf("content removed: %q", got)
	}
}

func TestTruncateDiscordContent(t *testing.T) {
	short := "hello"
	if got := truncateDiscordContent(short, 2000); got != short {
		t.Errorf("short content changed: %q", got)
	}
	long := strings.Repeat("a", 2500)
	got := truncateDiscordContent(long, maxDiscordMessageLength)
	if len([]rune(got)) > maxDiscordMessageLength {
		t.Errorf("truncated length = %d, want <= %d", len([]rune(got)), maxDiscordMessageLength)
	}
	unicodeLong := strings.Repeat("あ", 2100)
	if got := truncateDiscordContent(unicodeLong, maxDiscordMessageLength); len([]rune(got)) > maxDiscordMessageLength {
		t.Errorf("unicode truncated length = %d", len([]rune(got)))
	}
	for _, max := range []int{0, -1} {
		if got := truncateDiscordContent(short, max); got != "" {
			t.Errorf("truncateDiscordContent(_, %d) = %q, want empty", max, got)
		}
	}
}

func TestPublicErrorMessageDoesNotLeakInternalDetails(t *testing.T) {
	safe := []string{
		"invalid token",
		"token has no uses left",
		"player not in whitelist file",
		"server 'srv' not found",
	}
	for _, msg := range safe {
		if got := publicErrorMessage(errors.New(msg)); got != msg {
			t.Errorf("publicErrorMessage(%q) = %q", msg, got)
		}
	}
	internal := []string{
		"reading whitelist: open /secret/path/whitelist.json: permission denied",
		"sql: database is locked",
		"writing whitelist: rename /tmp/x: disk full",
		"parsing whitelist: invalid character 'x'",
	}
	for _, msg := range internal {
		got := publicErrorMessage(errors.New(msg))
		if got != "An internal error occurred." {
			t.Errorf("internal error leaked as %q", got)
		}
	}
}
