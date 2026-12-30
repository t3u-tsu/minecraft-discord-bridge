package bot

import (
	"fmt"
	"strings"
	"time"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/engine"
)

const maxDiscordMessageLength = 2000

func formatInvites(invites []engine.Invitation) string {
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
		fmt.Fprintf(&sb, "- `%s` | %s | %s | uses %s | expires %s\n", i.Token, i.Server, i.Name, uses, expires)
	}
	return sb.String()
}

func formatLinks(links []engine.Link) string {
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

func neutralizeTripleBackticks(s string) string {
	for strings.Contains(s, "```") {
		s = strings.ReplaceAll(s, "```", "`\u200b``")
	}
	return s
}

func truncateDiscordContent(content string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(content)
	if len(runes) <= max {
		return content
	}
	if max <= 1 {
		return string(runes[:max])
	}
	return string(runes[:max-1]) + "…"
}
