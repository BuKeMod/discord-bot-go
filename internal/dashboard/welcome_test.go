package dashboard

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"personal-discord-bot/features/welcome"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestWelcomeRequiresRegisteredSettingsProvider(t *testing.T) {
	s, _ := testServer(t)
	path := "/guild/" + guildA
	for _, mod := range []feature.Module{{Name: "welcome", Group: "welcome"}, welcome.New(feature.Dependencies{Store: s.store})} {
		reg, err := feature.New(mod)
		if err != nil {
			t.Fatal(err)
		}
		s.registry = reg
		w := request(s, "GET", path+"/modules", nil, true)
		if w.Code != 200 || strings.Contains(w.Body.String(), path+"/welcome") != (mod.Settings != nil) {
			t.Error("wrong welcome link visibility")
		}
		if !strings.Contains(w.Body.String(), "ตั้งค่าไว้: เปิด") || !strings.Contains(w.Body.String(), "Needs Setup") || !strings.Contains(w.Body.String(), "การทำงาน: หยุดอยู่") {
			t.Error("unconfigured welcome appears active")
		}
		if mod.Settings == nil {
			for _, method := range []string{"GET", "POST"} {
				if w := request(s, method, path+"/welcome", url.Values{"csrf": {"csrf"}}, true); w.Code != 403 {
					t.Errorf("%s reached missing provider: %d", method, w.Code)
				}
			}
		}
	}
}

func TestWelcomeSaveAndConflictWithDiscord(t *testing.T) {
	s, _ := testServer(t)
	reg, err := feature.New(welcome.New(feature.Dependencies{Store: s.store}))
	if err != nil {
		t.Fatal(err)
	}
	s.registry = reg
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
