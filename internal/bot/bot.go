// Package bot implements the Discord slash-command surface of the bridge.
package bot

import (
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/bwmarrin/discordgo"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/engine"
)

type Bot struct {
	Engine       *engine.Engine
	AdminGuildID string
}

func ptr[T any](v T) *T {
	return &v
}

// RegisterCommands registers the global and admin-guild application
// commands. Call once per process after the Ready event, when State.User is
// populated.
func (b *Bot) RegisterCommands(s *discordgo.Session) {
	appID := ""
	if s.State.User != nil {
		appID = s.State.User.ID
	}
	if appID == "" {
		log.Printf("[bot] State.User.ID is empty, fetching from API...")
		u, err := s.User("@me")
		if err != nil {
			log.Printf("[bot] error fetching self info: %v", err)
			return
		}
		appID = u.ID
	}
	log.Printf("[bot] registering commands for AppID: %s", appID)

	globalCommands := []*discordgo.ApplicationCommand{
		{
			Name:        "help",
			Description: "Show usage instructions for Minecraft Discord Bridge",
		},
		{
			Name:         "join",
			Description:  "Join the Minecraft server and get the member role",
			DMPermission: ptr(false),
		},
		{
			Name:                     "bridge-link",
			Description:              "Link this Discord server to a Minecraft server",
			DefaultMemberPermissions: ptr(int64(discordgo.PermissionManageGuild)),
			DMPermission:             ptr(false),
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "token",
					Description: "Invitation token",
					Required:    true,
				},
				{
					Type:        discordgo.ApplicationCommandOptionRole,
					Name:        "role",
					Description: "The role required to manage the Minecraft server via this bot",
					Required:    true,
				},
				{
					Type:        discordgo.ApplicationCommandOptionChannel,
					Name:        "channel",
					Description: "Restrict commands to this specific channel",
					Required:    false,
				},
				{
					Type:        discordgo.ApplicationCommandOptionBoolean,
					Name:        "join",
					Description: "Allow /join to grant the management role (default: no)",
					Required:    false,
				},
			},
		},
		{
			Name:         "whitelist",
			Description:  "Manage Minecraft whitelist",
			DMPermission: ptr(false),
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "add",
					Description: "Add a player to the whitelist",
					Options: []*discordgo.ApplicationCommandOption{
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "username",
							Description: "Minecraft username (or Xbox gamertag for Bedrock)",
							Required:    true,
						},
						{
							Type:        discordgo.ApplicationCommandOptionBoolean,
							Name:        "bedrock",
							Description: "The name is a Bedrock (Xbox) gamertag",
							Required:    false,
						},
					},
				},
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "remove",
					Description: "Remove a player from the whitelist",
					Options: []*discordgo.ApplicationCommandOption{
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "username",
							Description: "Minecraft username (or Xbox gamertag for Bedrock)",
							Required:    true,
						},
					},
				},
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "list",
					Description: "List all whitelisted players",
				},
			},
		},
	}

	adminCommands := []*discordgo.ApplicationCommand{
		{
			Name:                     "token",
			Description:              "Manage invitation tokens",
			DefaultMemberPermissions: ptr(int64(discordgo.PermissionAdministrator)),
			DMPermission:             ptr(false),
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "create",
					Description: "Generate a new invitation token",
					Options: []*discordgo.ApplicationCommandOption{
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "server",
							Description: "Minecraft server name",
							Required:    true,
						},
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "name",
							Description: "Name for this invitation",
							Required:    true,
						},
						{
							Type:        discordgo.ApplicationCommandOptionInteger,
							Name:        "max_uses",
							Description: "How many guilds may use the token (0 = unlimited; default 1)",
							Required:    false,
							MinValue:    ptr(0.0),
						},
						{
							Type:        discordgo.ApplicationCommandOptionInteger,
							Name:        "ttl_days",
							Description: "Days until the token expires (0 = never)",
							Required:    false,
							MinValue:    ptr(0.0),
						},
					},
				},
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "list",
					Description: "List all active invitation tokens",
				},
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "revoke",
					Description: "Revoke an invitation token",
					Options: []*discordgo.ApplicationCommandOption{
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "token",
							Description: "Token to revoke",
							Required:    true,
						},
					},
				},
			},
		},
		{
			Name:                     "links",
			Description:              "Manage linked Discord servers",
			DefaultMemberPermissions: ptr(int64(discordgo.PermissionAdministrator)),
			DMPermission:             ptr(false),
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "list",
					Description: "List all linked Discord servers",
				},
				{
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Name:        "unlink",
					Description: "Unlink a Discord server",
					Options: []*discordgo.ApplicationCommandOption{
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "guild_id",
							Description: "Guild ID to unlink",
							Required:    true,
						},
					},
				},
			},
		},
	}

	if _, err := s.ApplicationCommandBulkOverwrite(appID, "", globalCommands); err != nil {
		log.Printf("[bot] error overwriting global commands: %v", err)
	}
	if b.AdminGuildID != "" {
		if _, err := s.ApplicationCommandBulkOverwrite(appID, b.AdminGuildID, adminCommands); err != nil {
			log.Printf("[bot] error overwriting admin commands: %v", err)
		}
	}
}

// AddHandlers registers the interaction handler for all commands.
func (b *Bot) AddHandlers(s *discordgo.Session) {
	s.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		if i == nil || i.Interaction == nil || i.Type != discordgo.InteractionApplicationCommand {
			return
		}

		data := i.ApplicationCommandData()
		log.Printf("[bot] received command '%s' from guild '%s'", data.Name, i.GuildID)

		switch data.Name {
		case "help":
			b.handleHelp(s, i)
		case "join":
			b.handleJoin(s, i)
		case "bridge-link":
			b.handleLink(s, i)
		case "whitelist":
			b.handleWhitelist(s, i)
		case "token":
			b.handleTokenCommands(s, i)
		case "links":
			b.handleLinksCommands(s, i)
		}
	})
}

func (b *Bot) handleHelp(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i == nil || i.Interaction == nil {
		return
	}
	embed := &discordgo.MessageEmbed{
		Title:       "Minecraft Discord Bridge Help",
		Description: "A multi-tenant Minecraft management tool for Discord.",
		Color:       0x00ff00,
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:  "For Users",
				Value: "`/join`: Get the required role to manage the server (if the server allows it).",
			},
			{
				Name:  "For Server Admins",
				Value: "`/bridge-link <token> <role> [channel]`: Link this server to a Minecraft server.\n`/whitelist <add|remove|list>`: Manage players (requires management role).",
			},
			{
				Name:  "GitHub Repository",
				Value: "[t3u-tsu/minecraft-discord-bridge](https://github.com/t3u-tsu/minecraft-discord-bridge)",
			},
		},
		Footer: &discordgo.MessageEmbedFooter{
			Text: "Powered by NixOS & Go",
		},
	}

	respondWithEmbed(s, i, embed)
}

func (b *Bot) handleJoin(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i == nil || i.Interaction == nil || i.GuildID == "" || i.Member == nil || i.Member.User == nil || i.Member.User.ID == "" {
		respondWithError(s, i, "Unable to determine your guild membership.")
		return
	}
	if s == nil {
		respondWithError(s, i, "Unable to verify your guild membership.")
		return
	}

	link, err := b.Engine.GetLink(i.GuildID)
	if err != nil || link.RoleID == "" {
		respondWithError(s, i, "This server is not properly linked or no management role is configured.")
		return
	}
	if link.RoleID == i.GuildID {
		respondWithError(s, i, "The @everyone role cannot be used as the management role.")
		return
	}

	if !link.JoinEnabled {
		respondWithError(s, i, joinBlocked(link))
		return
	}

	role, err := findGuildRole(s, i.GuildID, link.RoleID)
	if err != nil {
		log.Printf("[bot] failed to inspect role %s in guild %s: %v", link.RoleID, i.GuildID, err)
		respondWithError(s, i, "Could not verify the management role permissions. Ask an admin to check the role.")
		return
	}
	if roleHasDangerousPermissions(role.Permissions) {
		respondWithError(s, i, "That role has dangerous permissions and cannot be granted via /join.")
		return
	}

	if memberHasRole(i, link.RoleID) {
		respondWithSuccess(s, i, fmt.Sprintf("ℹ️ You already have the <@&%s> role.", link.RoleID))
		return
	}

	if err := s.GuildMemberRoleAdd(i.GuildID, i.Member.User.ID, link.RoleID); err != nil {
		log.Printf("[bot] failed to assign role %s to %s: %v", link.RoleID, i.Member.User.ID, err)
		respondWithError(s, i, "Failed to assign role.")
		return
	}

	respondWithSuccess(s, i, fmt.Sprintf("✅ Welcome! You have been granted the <@&%s> role.", link.RoleID))
}

func findGuildRole(s *discordgo.Session, guildID, roleID string) (*discordgo.Role, error) {
	if s == nil {
		return nil, errors.New("discord session unavailable")
	}
	if s.State != nil {
		if role, err := s.State.Role(guildID, roleID); err == nil && role != nil {
			return role, nil
		}
	}
	roles, err := s.GuildRoles(guildID)
	if err != nil {
		return nil, err
	}
	for _, role := range roles {
		if role != nil && role.ID == roleID {
			return role, nil
		}
	}
	return nil, errors.New("role not found")
}

func (b *Bot) handleLink(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i == nil || i.Interaction == nil {
		return
	}
	if !guildManagerAuthorized(i) {
		respondWithError(s, i, "You need the Manage Server permission to use this command.")
		return
	}

	token := optionValue(i, "token")
	roleID := optionValue(i, "role")
	channelID := optionValue(i, "channel")
	joinEnabled := optionBool(i, "join", false)

	if roleID == "" || roleID == i.GuildID {
		respondWithError(s, i, "The @everyone role cannot be used as the management role.")
		return
	}

	if joinEnabled {
		role, err := findGuildRole(s, i.GuildID, roleID)
		if err != nil {
			log.Printf("[bot] failed to inspect role %s in guild %s: %v", roleID, i.GuildID, err)
			respondWithError(s, i, "Could not verify the management role permissions. Try again or disable /join.")
			return
		}
		if roleHasDangerousPermissions(role.Permissions) {
			respondWithError(s, i, "That role has dangerous permissions and cannot be granted via /join.")
			return
		}
	}

	targetServer, err := b.Engine.LinkGuild(i.GuildID, token, roleID, channelID, joinEnabled)
	if err != nil {
		respondWithEngineError(s, i, "link guild", err)
		return
	}

	msg := fmt.Sprintf("✅ Linked to **%s**. Management role: <@&%s>.", targetServer, roleID)
	if channelID != "" {
		msg += fmt.Sprintf(" Commands are restricted to <#%s>.", channelID)
	}
	if !joinEnabled {
		msg += " /join is disabled for this server."
	}
	respondWithSuccess(s, i, msg)
}

func (b *Bot) handleWhitelist(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i == nil || i.Interaction == nil {
		return
	}
	if i.GuildID == "" {
		respondWithError(s, i, "Unable to determine your guild.")
		return
	}
	data := i.ApplicationCommandData()
	if len(data.Options) == 0 || data.Options[0] == nil {
		respondWithError(s, i, "Missing whitelist action.")
		return
	}
	sub := data.Options[0]

	link, err := b.Engine.GetLink(i.GuildID)
	if err != nil {
		respondWithError(s, i, "This Discord server is not linked to any Minecraft server. Use `/bridge-link` first.")
		return
	}

	if msg := whitelistBlocked(i, link); msg != "" {
		respondWithError(s, i, msg)
		return
	}
	if sub.Name != "list" && sub.Name != "add" && sub.Name != "remove" {
		respondWithError(s, i, "Unknown whitelist action.")
		return
	}

	username := subOptionValue(sub, "username")
	deferResponse(s, i)

	var resp string
	switch sub.Name {
	case "list":
		resp, err = b.Engine.WhitelistList(link.TargetServer)
	case "add":
		resp, err = b.Engine.WhitelistAdd(link.TargetServer, username, subOptionBool(sub, "bedrock", false))
	case "remove":
		resp, err = b.Engine.WhitelistRemove(link.TargetServer, username)
	}
	if err != nil {
		log.Printf("[bot] whitelist %s failed: %v", sub.Name, err)
		editResponse(s, i, errorContent(publicErrorMessage(err)))
		return
	}

	editResponse(s, i, fmt.Sprintf("🎮 **Minecraft Response:**\n```\n%s\n```", neutralizeTripleBackticks(resp)))
}

func (b *Bot) handleTokenCommands(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i == nil || i.Interaction == nil {
		return
	}
	if !adminAuthorized(i, b.AdminGuildID) {
		respondWithError(s, i, "This command can only be used by an administrator in the admin server.")
		return
	}
	data := i.ApplicationCommandData()
	if len(data.Options) == 0 || data.Options[0] == nil {
		respondWithError(s, i, "Missing token action.")
		return
	}
	sub := data.Options[0]
	log.Printf("[bot] handling '/token %s' command", sub.Name)

	switch sub.Name {
	case "create":
		maxUses := int(subOptionInt(sub, "max_uses", 1))
		ttlDays := int(subOptionInt(sub, "ttl_days", 0))
		token, err := b.Engine.CreateInvite(subOptionValue(sub, "server"), subOptionValue(sub, "name"), maxUses, ttlDays)
		if err != nil {
			respondWithEngineError(s, i, "create invite", err)
			return
		}
		respondWithSuccessEphemeral(s, i, "Token Created: "+token)
	case "list":
		invites, err := b.Engine.ListInvites()
		if err != nil {
			respondWithEngineError(s, i, "list invites", err)
			return
		}
		respondWithSuccessEphemeral(s, i, formatInvites(invites))
	case "revoke":
		if err := b.Engine.RevokeInvite(subOptionValue(sub, "token")); err != nil {
			respondWithEngineError(s, i, "revoke invite", err)
			return
		}
		respondWithSuccess(s, i, "Token revoked.")
	default:
		respondWithError(s, i, "Unknown token action.")
	}
}

func (b *Bot) handleLinksCommands(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i == nil || i.Interaction == nil {
		return
	}
	if !adminAuthorized(i, b.AdminGuildID) {
		respondWithError(s, i, "This command can only be used by an administrator in the admin server.")
		return
	}
	data := i.ApplicationCommandData()
	if len(data.Options) == 0 || data.Options[0] == nil {
		respondWithError(s, i, "Missing links action.")
		return
	}
	sub := data.Options[0]

	switch sub.Name {
	case "list":
		links, err := b.Engine.ListLinks()
		if err != nil {
			respondWithEngineError(s, i, "list links", err)
			return
		}
		respondWithSuccessEphemeral(s, i, formatLinks(links))
	case "unlink":
		if err := b.Engine.UnlinkGuild(subOptionValue(sub, "guild_id")); err != nil {
			respondWithEngineError(s, i, "unlink guild", err)
			return
		}
		respondWithSuccess(s, i, "Guild unlinked.")
	default:
		respondWithError(s, i, "Unknown links action.")
	}
}

func memberHasRole(i *discordgo.InteractionCreate, roleID string) bool {
	if i == nil || i.Member == nil {
		return false
	}
	for _, r := range i.Member.Roles {
		if r == roleID {
			return true
		}
	}
	return false
}

func optionValue(i *discordgo.InteractionCreate, name string) string {
	if i == nil {
		return ""
	}
	for _, opt := range i.ApplicationCommandData().Options {
		if opt != nil && opt.Name == name {
			return opt.StringValue()
		}
	}
	return ""
}

func optionBool(i *discordgo.InteractionCreate, name string, fallback bool) bool {
	if i == nil {
		return fallback
	}
	for _, opt := range i.ApplicationCommandData().Options {
		if opt != nil && opt.Name == name {
			return opt.BoolValue()
		}
	}
	return fallback
}

func subOptionValue(sub *discordgo.ApplicationCommandInteractionDataOption, name string) string {
	if sub == nil {
		return ""
	}
	for _, opt := range sub.Options {
		if opt != nil && opt.Name == name {
			return opt.StringValue()
		}
	}
	return ""
}

func subOptionBool(sub *discordgo.ApplicationCommandInteractionDataOption, name string, fallback bool) bool {
	if sub == nil {
		return fallback
	}
	for _, opt := range sub.Options {
		if opt != nil && opt.Name == name {
			return opt.BoolValue()
		}
	}
	return fallback
}

func subOptionInt(sub *discordgo.ApplicationCommandInteractionDataOption, name string, fallback int64) int64 {
	if sub == nil {
		return fallback
	}
	for _, opt := range sub.Options {
		if opt != nil && opt.Name == name {
			return opt.IntValue()
		}
	}
	return fallback
}

func publicErrorMessage(err error) string {
	if err == nil {
		return "An internal error occurred."
	}
	msg := err.Error()
	for _, safe := range []string{
		"invalid token",
		"token has no uses left",
		"token expired",
		"player not in whitelist file",
		"invalid Bedrock gamertag",
		"invalid Minecraft username",
		"username is required",
		"this guild is not linked to any Minecraft server",
		"invitation token not found",
		"guild link not found",
		"max_uses must not be negative",
		"ttl_days must not be negative",
	} {
		if msg == safe {
			return msg
		}
	}
	if strings.HasPrefix(msg, "server '") && strings.HasSuffix(msg, "' not found") {
		return msg
	}
	if strings.HasPrefix(msg, "UUID resolution failed") {
		return "Could not resolve Minecraft username."
	}
	return "An internal error occurred."
}

func respondWithEngineError(s *discordgo.Session, i *discordgo.InteractionCreate, action string, err error) {
	log.Printf("[bot] %s failed: %v", action, err)
	respondWithError(s, i, publicErrorMessage(err))
}

func errorContent(msg string) string {
	return truncateDiscordContent(fmt.Sprintf("❌ **Error:** %s", msg), maxDiscordMessageLength)
}

func respondWithError(s *discordgo.Session, i *discordgo.InteractionCreate, msg string) {
	respond(s, i, &discordgo.InteractionResponseData{
		Content:         errorContent(msg),
		Flags:           discordgo.MessageFlagsEphemeral,
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	})
}

func respondWithSuccess(s *discordgo.Session, i *discordgo.InteractionCreate, msg string) {
	respond(s, i, &discordgo.InteractionResponseData{
		Content:         truncateDiscordContent(msg, maxDiscordMessageLength),
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	})
}

func respondWithSuccessEphemeral(s *discordgo.Session, i *discordgo.InteractionCreate, msg string) {
	respond(s, i, &discordgo.InteractionResponseData{
		Content:         truncateDiscordContent(msg, maxDiscordMessageLength),
		Flags:           discordgo.MessageFlagsEphemeral,
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	})
}

func respondWithEmbed(s *discordgo.Session, i *discordgo.InteractionCreate, embed *discordgo.MessageEmbed) {
	respond(s, i, &discordgo.InteractionResponseData{
		Embeds:          []*discordgo.MessageEmbed{embed},
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	})
}

func respond(s *discordgo.Session, i *discordgo.InteractionCreate, data *discordgo.InteractionResponseData) {
	if s == nil || i == nil || i.Interaction == nil {
		return
	}
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: data,
	})
	if err != nil {
		log.Printf("[bot] error responding to interaction: %v", err)
	}
}

func deferResponse(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if s == nil || i == nil || i.Interaction == nil {
		return
	}
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	})
	if err != nil {
		log.Printf("[bot] error deferring interaction: %v", err)
	}
}

func editResponse(s *discordgo.Session, i *discordgo.InteractionCreate, content string) {
	if s == nil || i == nil || i.Interaction == nil {
		return
	}
	_, err := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Content:         ptr(truncateDiscordContent(content, maxDiscordMessageLength)),
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	})
	if err != nil {
		log.Printf("[bot] error editing interaction response: %v", err)
	}
}
