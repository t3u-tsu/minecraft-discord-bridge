package bot

import (
	"fmt"

	"github.com/bwmarrin/discordgo"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/engine"
)

const dangerousRolePermissions = int64(discordgo.PermissionAdministrator |
	discordgo.PermissionManageGuild |
	discordgo.PermissionManageRoles |
	discordgo.PermissionBanMembers |
	discordgo.PermissionKickMembers |
	discordgo.PermissionManageChannels |
	discordgo.PermissionManageWebhooks)

func adminAuthorized(i *discordgo.InteractionCreate, adminGuildID string) bool {
	return adminGuildID != "" && i != nil && i.GuildID == adminGuildID &&
		i.Member != nil && (i.Member.Permissions&discordgo.PermissionAdministrator) != 0
}

func guildManagerAuthorized(i *discordgo.InteractionCreate) bool {
	return i != nil && i.GuildID != "" && i.Member != nil &&
		(i.Member.Permissions&(discordgo.PermissionAdministrator|discordgo.PermissionManageGuild)) != 0
}

func roleHasDangerousPermissions(permissions int64) bool {
	return permissions&dangerousRolePermissions != 0
}

func joinBlocked(link engine.Link) string {
	if link.JoinEnabled {
		return ""
	}
	return fmt.Sprintf("Joining is not open here. Ask an admin to grant you the <@&%s> role.", link.RoleID)
}

func whitelistBlocked(i *discordgo.InteractionCreate, link engine.Link) string {
	if i == nil {
		return "Unable to verify command permissions."
	}
	if link.ChannelID != "" && i.ChannelID != link.ChannelID {
		return fmt.Sprintf("This command can only be used in <#%s>.", link.ChannelID)
	}
	if link.RoleID == "" {
		return "No management role is configured for this server."
	}
	if !memberHasRole(i, link.RoleID) {
		return fmt.Sprintf("You need the <@&%s> role to use this command. Use `/join` to get it.", link.RoleID)
	}
	return ""
}
