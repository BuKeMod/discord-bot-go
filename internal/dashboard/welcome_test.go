package dashboard

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"personal-discord-bot/internal/storage"
)

func TestWelcomeSaveAndConflictWithDiscord(t *testing.T) {
	s, _ := testServer(t)
	s.cfg.BotID = "bot"
	const channel = "423456789012345678"
	s.discord.Client = &http.Client{Transport: roundTrip(func(r *http.Request) (int, string) {
		p := r.URL.Path
		switch {
		case strings.HasSuffix(p, "/guilds/"+guildA):
			return 200, fmt.Sprintf(`{"id":%q,"owner_id":"other"}`, guildA)
		case strings.HasSuffix(p, "/members/"+userID):
			return 200, `{"roles":["admin"]}`
		case strings.HasSuffix(p, "/members/bot"):
			return 200, `{"roles":["admin"]}`
		case strings.HasSuffix(p, "/roles"):
			return 200, `[{"id":"admin","permissions":"8"}]`
		case strings.HasSuffix(p, "/guilds/"+guildA+"/channels"):
			return 200, fmt.Sprintf(`[{"id":%q,"guild_id":%q,"name":"general","type":0}]`, channel, guildA)
		case strings.HasSuffix(p, "/channels/"+channel):
			return 200, fmt.Sprintf(`{"id":%q,"guild_id":%q,"type":0}`, channel, guildA)
		default:
			return 404, `{}`
		}
	})}
	form := url.Values{"csrf": {"csrf"}, "channel": {channel}, "message": {"hello"}, "old_channel": {""}, "old_message": {""}}
	path := "/guild/" + guildA + "/welcome"
	if w := request(s, "GET", path, nil, true); w.Code != 200 || !strings.Contains(w.Body.String(), "general") {
		t.Fatalf("welcome page %d %s", w.Code, w.Body)
	}
	if w := request(s, "POST", path, form, true); w.Code != 303 {
		t.Fatalf("save %d %s", w.Code, w.Body)
	}
	got, err := s.store.Welcome(context.Background(), guildA)
	if err != nil || got.Message != "hello" {
		t.Fatalf("got %+v %v", got, err)
	}
	if err := s.store.SetWelcome(context.Background(), guildA, storage.Welcome{Channel: channel, Message: "discord change"}); err != nil {
		t.Fatal(err)
	}
	form.Set("old_channel", channel)
	form.Set("old_message", "hello")
	form.Set("message", "stale")
	if w := request(s, "POST", path, form, true); w.Code != 409 {
		t.Fatalf("conflict %d %s", w.Code, w.Body)
	}
	got, _ = s.store.Welcome(context.Background(), guildA)
	if got.Message != "discord change" {
		t.Fatalf("overwrote: %+v", got)
	}
}
func TestDiscordFailureDeniesGuild(t *testing.T) {
	s, _ := testServer(t)
	s.discord.Client = &http.Client{Transport: roundTrip(func(*http.Request) (int, string) { return 503, `{}` })}
	if w := request(s, "GET", "/guild/"+guildA+"/modules", nil, true); w.Code != 403 {
		t.Fatalf("failure granted access: %d", w.Code)
	}
}
