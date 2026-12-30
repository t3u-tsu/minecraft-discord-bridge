package engine

import (
	"regexp"
	"strings"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/mojang"
)

var javaUsernameRegex = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)

var bedrockGamertagRegex = regexp.MustCompile(`^[A-Za-z0-9_.]{3,20}$`)

var mojangIDRegex = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

func validJavaUsername(username string) bool {
	return javaUsernameRegex.MatchString(username)
}

func validBedrockGamertag(gamertag string) bool {
	return bedrockGamertagRegex.MatchString(gamertag)
}

func validMojangID(id string) bool {
	return mojangIDRegex.MatchString(id)
}

var resolveUUID = mojang.ResolveUUID

func dashedUUID(id string) string {
	if strings.Contains(id, "-") || len(id) != 32 {
		return id
	}
	return id[0:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:32]
}
