// Package mojang resolves Minecraft player profiles via the Mojang web API.
package mojang

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

var httpClient = &http.Client{Timeout: 10 * time.Second}

var playerIDRegex = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

type profile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ResolveUUID returns the (undashed) UUID for a Java Edition username.
func ResolveUUID(username string) (string, error) {
	apiURL := fmt.Sprintf("https://api.mojang.com/users/profiles/minecraft/%s", url.PathEscape(username))
	resp, err := httpClient.Get(apiURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotFound {
		return "", fmt.Errorf("player not found: %s", username)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("mojang api returned status: %d", resp.StatusCode)
	}

	var p profile
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&p); err != nil {
		return "", err
	}
	if !playerIDRegex.MatchString(p.ID) {
		return "", fmt.Errorf("mojang api returned invalid player id: %q", p.ID)
	}
	return p.ID, nil
}
