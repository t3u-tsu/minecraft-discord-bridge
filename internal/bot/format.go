package bot

import (
	"fmt"
	"strings"
	"time"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/store"
)

// Discord-facing plain-text listings of the store rows.

func formatInvites(invites []store.Invitation) string {
	if len(invites) == 0 {
		return "No active invitation tokens."
	}
	var sb strings.Builder
	for _, i := range invites {
		uses := "unlimited"
		if i.MaxUses > 0 {
			uses = fmt.Sprintf("%d/%d", i.Uses, i.MaxUses)
		}
		expires := "never"
		if i.ExpiresAt != nil {
			expires = i.ExpiresAt.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(&sb, "- `%s` | %s | %s | uses %s | expires %s\n", i.Token, i.TargetServer, i.Name, uses, expires)
	}
	return sb.String()
}

func formatLinks(links []store.Link) string {
	if len(links) == 0 {
		return "No linked Discord servers."
	}
	var sb strings.Builder
	for _, l := range links {
		join := "off"
		if l.JoinEnabled {
			join = "on"
		}
		fmt.Fprintf(&sb, "- Guild: `%s` | Server: %s | Role: <@&%s> | Channel: <#%s> | Join: %s\n",
			l.GuildID, l.TargetServer, l.RoleID, l.ChannelID, join)
	}
	return sb.String()
}
