package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Java Edition names per Mojang rules: letters, digits and underscores, up to 16 chars.
var javaUsernameRegex = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)

// Xbox gamertags are looser: 3-20 chars and may contain spaces.
var bedrockGamertagRegex = regexp.MustCompile(`^[A-Za-z0-9_ .]{3,20}$`)

func ValidateJavaUsername(username string) bool {
	return javaUsernameRegex.MatchString(username)
}

func ValidateBedrockGamertag(gamertag string) bool {
	return bedrockGamertagRegex.MatchString(gamertag)
}

var mojangClient = &http.Client{Timeout: 10 * time.Second}

type MojangProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// resolveUUID is a variable so tests can stub the Mojang API.
var resolveUUID = ResolveUUID

func ResolveUUID(username string) (string, error) {
	apiURL := fmt.Sprintf("https://api.mojang.com/users/profiles/minecraft/%s", url.PathEscape(username))
	resp, err := mojangClient.Get(apiURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNoContent {
		return "", fmt.Errorf("player not found: %s", username)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("mojang api returned status: %d", resp.StatusCode)
	}

	var profile MojangProfile
	if err := json.NewDecoder(resp.Body).Decode(&profile); err != nil {
		return "", err
	}
	return profile.ID, nil
}

// Mojang answers with the undashed form, but Minecraft's whitelist command
// only accepts dashed UUIDs.
func DashedUUID(id string) string {
	if strings.Contains(id, "-") {
		return id
	}
	if len(id) != 32 {
		return id
	}
	return id[0:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:32]
}
