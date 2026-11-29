package bot

import (
	"fmt"

	"github.com/bwmarrin/discordgo"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/engine"
)

// Authorization decisions, extracted from the handlers so they are testable
// without a Discord session. Each gate returns "" when allowed, otherwise a
// user-facing error message.

func joinBlocked(link engine.Link) string {
	if link.JoinEnabled {
		return ""
	}
	return fmt.Sprintf("Joining is not open here. Ask an admin to grant you the <@&%s> role.", link.RoleID)
}

func whitelistBlocked(i *discordgo.InteractionCreate, link engine.Link) string {
	if link.ChannelID != "" && i.ChannelID != link.ChannelID {
		return fmt.Sprintf("This command can only be used in <#%s>.", link.ChannelID)
	}
	if link.RoleID != "" && !memberHasRole(i, link.RoleID) {
		return fmt.Sprintf("You need the <@&%s> role to use this command. Use `/join` to get it.", link.RoleID)
	}
	return ""
}
