package bot

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"

	"github.com/t3u-tsu/minecraft-discord-bridge/internal/config"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/engine"
	"github.com/t3u-tsu/minecraft-discord-bridge/internal/store"
)

type recordedRequest struct {
	Method string
	Path   string
	Body   []byte
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func newTestBot(t *testing.T) (*Bot, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	cfg := &config.Config{Servers: map[string]config.Server{
		"srv": {
			Network:       "tcp",
			Address:       "127.0.0.1:1",
			WhitelistPath: filepath.Join(t.TempDir(), "whitelist.json"),
			BedrockPrefix: ".",
		},
	}}
	return &Bot{Engine: engine.New(cfg, st)}, st
}

func newRecordingSession(t *testing.T) (*discordgo.Session, *[]recordedRequest) {
	t.Helper()
	s, err := discordgo.New("Bot test")
	if err != nil {
		t.Fatalf("discordgo.New: %v", err)
	}
	var requests []recordedRequest
	s.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("reading request body: %v", err)
		}
		requests = append(requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Body: body})
		respBody := "{}"
		if strings.HasSuffix(r.URL.Path, "/roles") {
			respBody = "[]"
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader(respBody)),
			Request:    r,
		}, nil
	})}
	return s, &requests
}

func stringOption(name, value string) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{
		Type:  discordgo.ApplicationCommandOptionString,
		Name:  name,
		Value: value,
	}
}

func boolOption(name string, value bool) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{
		Type:  discordgo.ApplicationCommandOptionBoolean,
		Name:  name,
		Value: value,
	}
}

func subCommand(name string, options ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{
		Type:    discordgo.ApplicationCommandOptionSubCommand,
		Name:    name,
		Options: options,
	}
}

func commandInteraction(guildID, userID, commandName string, roles []string, options ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID:        "i1",
		AppID:     "app1",
		Token:     "tok",
		Type:      discordgo.InteractionApplicationCommand,
		GuildID:   guildID,
		ChannelID: "c1",
		Member: &discordgo.Member{
			User:        &discordgo.User{ID: userID},
			Permissions: discordgo.PermissionManageGuild,
			Roles:       roles,
		},
		Data: discordgo.ApplicationCommandInteractionData{
			Name:    commandName,
			Options: options,
		},
	}}
}

func linkForTest(t *testing.T, st *store.Store, guildID, roleID string, joinEnabled bool) {
	t.Helper()
	if err := st.CreateInvitation("tok-"+guildID, "srv", "test", 0, nil); err != nil {
		t.Fatalf("CreateInvitation: %v", err)
	}
	if _, err := st.ConsumeAndLink(guildID, "tok-"+guildID, roleID, "", joinEnabled); err != nil {
		t.Fatalf("ConsumeAndLink: %v", err)
	}
}

func responseContent(t *testing.T, body []byte) string {
	t.Helper()
	var payload struct {
		Data struct {
			Content string `json:"content"`
		} `json:"data"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decoding response body %s: %v", body, err)
	}
	if payload.Data.Content != "" {
		return payload.Data.Content
	}
	return payload.Content
}

func roleAddRequests(requests []recordedRequest) int {
	count := 0
	for _, r := range requests {
		if r.Method == http.MethodPut && strings.Contains(r.Path, "/roles/") {
			count++
		}
	}
	return count
}

func TestHandleLinkWithNilSessionFailsClosed(t *testing.T) {
	b, st := newTestBot(t)
	token, err := b.Engine.CreateInvite("srv", "test", 1, 0)
	if err != nil {
		t.Fatal(err)
	}

	i := commandInteraction("g1", "u1", "bridge-link", nil,
		stringOption("token", token),
		stringOption("role", "r1"),
		boolOption("join", true),
	)
	b.handleLink(nil, i)

	if _, err := st.GetLink("g1"); err == nil {
		t.Fatal("link was created despite nil session and join enabled")
	}
	invites, err := st.ListInvitations()
	if err != nil {
		t.Fatal(err)
	}
	if len(invites) != 1 || invites[0].Uses != 0 {
		t.Fatalf("invite was consumed despite nil session: %+v", invites)
	}
}

func TestHandleJoinRejectsUnsafeLinks(t *testing.T) {
	t.Run("nil session", func(t *testing.T) {
		b, st := newTestBot(t)
		linkForTest(t, st, "g1", "r1", true)
		i := commandInteraction("g1", "u1", "join", nil)
		b.handleJoin(nil, i)
	})

	t.Run("everyone role", func(t *testing.T) {
		b, st := newTestBot(t)
		linkForTest(t, st, "g1", "g1", true)
		s, requests := newRecordingSession(t)
		i := commandInteraction("g1", "u1", "join", nil)
		b.handleJoin(s, i)

		if roleAddRequests(*requests) != 0 {
			t.Fatal("role add attempted for @everyone role")
		}
		if len(*requests) == 0 || !strings.Contains(responseContent(t, (*requests)[0].Body), "@everyone") {
			t.Fatalf("expected @everyone rejection, requests = %+v", *requests)
		}
	})

	t.Run("dangerous role", func(t *testing.T) {
		b, st := newTestBot(t)
		linkForTest(t, st, "g1", "r1", true)
		s, requests := newRecordingSession(t)
		if err := s.State.GuildAdd(&discordgo.Guild{
			ID:    "g1",
			Roles: []*discordgo.Role{{ID: "r1", Permissions: discordgo.PermissionAdministrator}},
		}); err != nil {
			t.Fatal(err)
		}
		i := commandInteraction("g1", "u1", "join", nil)
		b.handleJoin(s, i)

		if roleAddRequests(*requests) != 0 {
			t.Fatal("role add attempted for dangerous role")
		}
		if len(*requests) == 0 || !strings.Contains(responseContent(t, (*requests)[0].Body), "dangerous") {
			t.Fatalf("expected dangerous role rejection, requests = %+v", *requests)
		}
	})

	t.Run("role not found", func(t *testing.T) {
		b, st := newTestBot(t)
		linkForTest(t, st, "g1", "r1", true)
		s, requests := newRecordingSession(t)
		i := commandInteraction("g1", "u1", "join", nil)
		b.handleJoin(s, i)

		if roleAddRequests(*requests) != 0 {
			t.Fatal("role add attempted for missing role")
		}
		for _, r := range *requests {
			if r.Method == http.MethodPost && strings.Contains(responseContent(t, r.Body), "Could not verify") {
				return
			}
		}
		t.Fatalf("expected role verification failure, requests = %+v", *requests)
	})

	t.Run("safe role granted", func(t *testing.T) {
		b, st := newTestBot(t)
		linkForTest(t, st, "g1", "r1", true)
		s, requests := newRecordingSession(t)
		if err := s.State.GuildAdd(&discordgo.Guild{
			ID:    "g1",
			Roles: []*discordgo.Role{{ID: "r1", Permissions: discordgo.PermissionSendMessages}},
		}); err != nil {
			t.Fatal(err)
		}
		i := commandInteraction("g1", "u1", "join", nil)
		b.handleJoin(s, i)

		if roleAddRequests(*requests) != 1 {
			t.Fatalf("expected exactly one role add request, requests = %+v", *requests)
		}
	})
}

func TestHandleWhitelistDefersAndEditsResponse(t *testing.T) {
	b, st := newTestBot(t)
	linkForTest(t, st, "g1", "r1", true)
	s, requests := newRecordingSession(t)
	i := commandInteraction("g1", "u1", "whitelist", []string{"r1"}, subCommand("list"))
	b.handleWhitelist(s, i)

	if len(*requests) < 2 {
		t.Fatalf("expected defer and edit requests, got %+v", *requests)
	}
	var deferral struct {
		Type int `json:"type"`
	}
	if err := json.Unmarshal((*requests)[0].Body, &deferral); err != nil {
		t.Fatal(err)
	}
	if deferral.Type != int(discordgo.InteractionResponseDeferredChannelMessageWithSource) {
		t.Fatalf("first response type = %d, want deferred", deferral.Type)
	}

	edit := (*requests)[1]
	if edit.Method != http.MethodPatch || !strings.Contains(edit.Path, "/messages/@original") {
		t.Fatalf("expected edit request, got %+v", edit)
	}
	var payload struct {
		Content         string `json:"content"`
		AllowedMentions struct {
			Parse []string `json:"parse"`
		} `json:"allowed_mentions"`
	}
	if err := json.Unmarshal(edit.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload.Content, "Error") {
		t.Fatalf("edit content = %q, want error", payload.Content)
	}
	if len(payload.AllowedMentions.Parse) != 0 {
		t.Fatalf("allowed mentions = %v, want empty", payload.AllowedMentions.Parse)
	}
	if len([]rune(payload.Content)) > maxDiscordMessageLength {
		t.Fatalf("edit content length = %d", len([]rune(payload.Content)))
	}
}

func TestHandleWhitelistRejectsEmptyGuild(t *testing.T) {
	b, _ := newTestBot(t)
	s, requests := newRecordingSession(t)
	i := commandInteraction("", "u1", "whitelist", nil, subCommand("list"))
	b.handleWhitelist(s, i)

	if len(*requests) != 1 {
		t.Fatalf("expected one rejection response, got %+v", *requests)
	}
	if !strings.Contains(responseContent(t, (*requests)[0].Body), "guild") {
		t.Fatalf("response = %s", (*requests)[0].Body)
	}
}
