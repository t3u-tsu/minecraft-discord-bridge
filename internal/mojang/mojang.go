// Package mojang resolves Minecraft player profiles via the Mojang web API.
package mojang

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

var httpClient = &http.Client{Timeout: 10 * time.Second}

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

	if resp.StatusCode == http.StatusNoContent {
		return "", fmt.Errorf("player not found: %s", username)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("mojang api returned status: %d", resp.StatusCode)
	}

	var p profile
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		return "", err
	}
	return p.ID, nil
}
