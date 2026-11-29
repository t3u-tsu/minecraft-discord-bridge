package engine

import (
	"regexp"
	"strings"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/mojang"
)

// Java Edition names per Mojang rules: letters, digits and underscores,
// up to 16 chars.
var javaUsernameRegex = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)

// Xbox gamertags are looser: 3-20 chars and may contain spaces.
var bedrockGamertagRegex = regexp.MustCompile(`^[A-Za-z0-9_ .]{3,20}$`)

func validJavaUsername(username string) bool {
	return javaUsernameRegex.MatchString(username)
}

func validBedrockGamertag(gamertag string) bool {
	return bedrockGamertagRegex.MatchString(gamertag)
}

// resolveUUID is a variable so tests can stub the Mojang API.
var resolveUUID = mojang.ResolveUUID

// dashedUUID turns Mojang's undashed form into the dashed one that
// Minecraft's whitelist command accepts.
func dashedUUID(id string) string {
	if strings.Contains(id, "-") || len(id) != 32 {
		return id
	}
	return id[0:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:32]
}
