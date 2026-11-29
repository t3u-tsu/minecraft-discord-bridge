// Package bot implements the Discord slash-command surface of the bridge.
package bot

import (
	"fmt"
	"log"

	"github.com/bwmarrin/discordgo"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/engine"
)

type Bot struct {
	Engine       *engine.Engine
	AdminGuildID string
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
			Name:        "join",
			Description: "Join the Minecraft server and get the member role",
		},
		{
			Name:        "bridge-link",
			Description: "Link this Discord server to a Minecraft server",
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
					Description: "Allow /join to grant the management role (default: yes)",
					Required:    false,
				},
			},
		},
		{
			Name:        "whitelist",
			Description: "Manage Minecraft whitelist",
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
			Name:        "token",
			Description: "Manage invitation tokens",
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
						},
						{
							Type:        discordgo.ApplicationCommandOptionInteger,
							Name:        "ttl_days",
							Description: "Days until the token expires (0 = never)",
							Required:    false,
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
			Name:        "links",
			Description: "Manage linked Discord servers",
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
		if i.Type != discordgo.InteractionApplicationCommand {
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
	link, err := b.Engine.GetLink(i.GuildID)
	if err != nil || link.RoleID == "" {
		respondWithError(s, i, "This server is not properly linked or no management role is configured.")
		return
	}

	if !link.JoinEnabled {
		respondWithError(s, i, fmt.Sprintf("Joining is not open here. Ask an admin to grant you the <@&%s> role.", link.RoleID))
		return
	}

	if memberHasRole(i, link.RoleID) {
		respondWithSuccess(s, i, fmt.Sprintf("ℹ️ You already have the <@&%s> role.", link.RoleID))
		return
	}

	if err := s.GuildMemberRoleAdd(i.GuildID, i.Member.User.ID, link.RoleID); err != nil {
		respondWithError(s, i, fmt.Sprintf("Failed to assign role: %v", err))
		return
	}

	respondWithSuccess(s, i, fmt.Sprintf("✅ Welcome! You have been granted the <@&%s> role.", link.RoleID))
}

func (b *Bot) handleLink(s *discordgo.Session, i *discordgo.InteractionCreate) {
	// Role/channel options always carry the raw snowflake ID in Value, while
	// the resolved objects depend on gateway cache state — read the raw IDs.
	token := optionValue(i, "token")
	roleID := optionValue(i, "role")
	channelID := optionValue(i, "channel")
	joinEnabled := optionBool(i, "join", true)

	targetServer, err := b.Engine.LinkGuild(i.GuildID, token, roleID, channelID, joinEnabled)
	if err != nil {
		respondWithError(s, i, err.Error())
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
	link, err := b.Engine.GetLink(i.GuildID)
	if err != nil {
		respondWithError(s, i, "This Discord server is not linked to any Minecraft server. Use `/bridge-link` first.")
		return
	}

	if link.ChannelID != "" && i.ChannelID != link.ChannelID {
		respondWithError(s, i, fmt.Sprintf("This command can only be used in <#%s>.", link.ChannelID))
		return
	}

	if link.RoleID != "" && !memberHasRole(i, link.RoleID) {
		respondWithError(s, i, fmt.Sprintf("You need the <@&%s> role to use this command. Use `/join` to get it.", link.RoleID))
		return
	}

	sub := i.ApplicationCommandData().Options[0]
	username := ""
	if len(sub.Options) > 0 {
		username = sub.Options[0].StringValue()
	}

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
		respondWithError(s, i, err.Error())
		return
	}

	respondWithSuccess(s, i, fmt.Sprintf("🎮 **Minecraft Response:**\n```\n%s\n```", resp))
}

func (b *Bot) handleTokenCommands(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.GuildID != b.AdminGuildID {
		respondWithError(s, i, "This command can only be used in the admin server.")
		return
	}

	sub := i.ApplicationCommandData().Options[0]
	log.Printf("[bot] handling '/token %s' command", sub.Name)

	switch sub.Name {
	case "create":
		maxUses := int(subOptionInt(sub, "max_uses", 1))
		ttlDays := int(subOptionInt(sub, "ttl_days", 0))
		token, err := b.Engine.CreateInvite(subOptionValue(sub, "server"), subOptionValue(sub, "name"), maxUses, ttlDays)
		if err != nil {
			respondWithError(s, i, err.Error())
			return
		}
		respondWithSuccess(s, i, "Token Created: "+token)
	case "list":
		invites, err := b.Engine.ListInvites()
		if err != nil {
			respondWithError(s, i, err.Error())
			return
		}
		respondWithSuccess(s, i, formatInvites(invites))
	case "revoke":
		if err := b.Engine.RevokeInvite(subOptionValue(sub, "token")); err != nil {
			respondWithError(s, i, err.Error())
			return
		}
		respondWithSuccess(s, i, "Token revoked.")
	}
}

func (b *Bot) handleLinksCommands(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.GuildID != b.AdminGuildID {
		respondWithError(s, i, "This command can only be used in the admin server.")
		return
	}

	sub := i.ApplicationCommandData().Options[0]

	switch sub.Name {
	case "list":
		links, err := b.Engine.ListLinks()
		if err != nil {
			respondWithError(s, i, err.Error())
			return
		}
		respondWithSuccess(s, i, formatLinks(links))
	case "unlink":
		if err := b.Engine.UnlinkGuild(subOptionValue(sub, "guild_id")); err != nil {
			respondWithError(s, i, err.Error())
			return
		}
		respondWithSuccess(s, i, "Guild unlinked.")
	}
}

func memberHasRole(i *discordgo.InteractionCreate, roleID string) bool {
	if i.Member == nil {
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
	for _, opt := range i.ApplicationCommandData().Options {
		if opt.Name == name {
			return opt.StringValue()
		}
	}
	return ""
}

func optionBool(i *discordgo.InteractionCreate, name string, fallback bool) bool {
	for _, opt := range i.ApplicationCommandData().Options {
		if opt.Name == name {
			return opt.BoolValue()
		}
	}
	return fallback
}

func subOptionValue(sub *discordgo.ApplicationCommandInteractionDataOption, name string) string {
	for _, opt := range sub.Options {
		if opt.Name == name {
			return opt.StringValue()
		}
	}
	return ""
}

func subOptionBool(sub *discordgo.ApplicationCommandInteractionDataOption, name string, fallback bool) bool {
	for _, opt := range sub.Options {
		if opt.Name == name {
			return opt.BoolValue()
		}
	}
	return fallback
}

func subOptionInt(sub *discordgo.ApplicationCommandInteractionDataOption, name string, fallback int64) int64 {
	for _, opt := range sub.Options {
		if opt.Name == name {
			return opt.IntValue()
		}
	}
	return fallback
}

func respondWithError(s *discordgo.Session, i *discordgo.InteractionCreate, msg string) {
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: fmt.Sprintf("❌ **Error:** %s", msg),
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		log.Printf("[bot] error responding to interaction: %v", err)
	}
}

func respondWithSuccess(s *discordgo.Session, i *discordgo.InteractionCreate, msg string) {
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: msg,
		},
	})
	if err != nil {
		log.Printf("[bot] error responding to interaction: %v", err)
	}
}

func respondWithEmbed(s *discordgo.Session, i *discordgo.InteractionCreate, embed *discordgo.MessageEmbed) {
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
		},
	})
	if err != nil {
		log.Printf("[bot] error responding to interaction: %v", err)
	}
}
