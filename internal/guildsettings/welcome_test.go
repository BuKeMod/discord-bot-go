package guildsettings

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/storage"
)

type transport func(*http.Request) (int, string)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body := f(r)
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func TestSetWelcomeValidatesChannelAndSeparatesGuilds(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	s, err := discordgo.New("Bot token")
	if err != nil {
		t.Fatal(err)
	}
	s.Client = &http.Client{Transport: transport(func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/api/v9/channels/a":
			return 200, `{"id":"a","guild_id":"guild-a","type":0}`
		case "/api/v9/channels/b":
			return 200, `{"id":"b","guild_id":"guild-b","type":0}`
		case "/api/v9/guilds/guild-a/members/bot", "/api/v9/guilds/guild-b/members/bot":
			return 200, `{"roles":[]}`
		case "/api/v9/guilds/guild-a/roles":
			return 200, `[{"id":"guild-a","permissions":"8"}]`
		case "/api/v9/guilds/guild-b/roles":
			return 200, `[{"id":"guild-b","permissions":"0"}]`
		default:
			return 404, `{}`
		}
	})}
	ctx := context.Background()
	if err := SetWelcome(ctx, store, s, "bot", "guild-a", "a", "hello"); err != nil {
		t.Fatal(err)
	}
	if err := SetWelcome(ctx, store, s, "bot", "guild-b", "a", "foreign"); !errors.Is(err, ErrWelcomeChannel) {
		t.Fatalf("cross-guild: %v", err)
	}
	if err := SetWelcome(ctx, store, s, "bot", "guild-b", "b", "no permissions"); !errors.Is(err, ErrWelcomePermissions) {
		t.Fatalf("permissions: %v", err)
	}
	a, err := store.Welcome(ctx, "guild-a")
	if err != nil || a.Channel != "a" || a.Message != "hello" {
		t.Fatalf("guild-a: %+v %v", a, err)
	}
	b, err := store.Welcome(ctx, "guild-b")
	if err != nil || b.Channel != "" || b.Message != "" {
		t.Fatalf("guild-b: %+v %v", b, err)
	}
}
