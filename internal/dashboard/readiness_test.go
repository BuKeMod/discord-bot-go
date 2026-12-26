package dashboard

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/features/admin_module"
	"personal-discord-bot/features/settings"
	"personal-discord-bot/features/welcome"
	"personal-discord-bot/internal/feature"
)

type healthProbe struct{ calls atomic.Int32 }

func (p *healthProbe) Check(context.Context, *discordgo.Session, string) feature.HealthReport {
	p.calls.Add(1)
	return feature.HealthReport{State: "Missing Permissions", Detail: "grant Send Messages"}
}

func TestModuleReadinessChecksOnlyCurrentPageAndRefreshes(t *testing.T) {
	s, admin := testServer(t)
	var hidden, visible healthProbe
	var mods []feature.Module
	defaults := map[string]bool{}
	for n := range 11 {
		id := fmt.Sprintf("plugin.%02d", n)
		defaults[id] = true
		p := &hidden
		if n == 10 {
			p = &visible
		}
		mods = append(mods, feature.Module{Name: id, Descriptor: feature.Descriptor{ID: id}, Health: p})
	}
	s.store.RegisterModules(defaults)
	reg, err := feature.New(mods...)
	if err != nil {
		t.Fatal(err)
	}
	s.registry = reg
	path := "/guild/" + guildA + "/modules"
	check := func(query string, want int32) {
		w := request(s, "GET", path+"?page=2"+query, nil, true)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "Missing Permissions 0/1") || !strings.Contains(body, "grant Send Messages") || hidden.calls.Load() != 0 || visible.calls.Load() != want {
			t.Fatalf("status %d hidden %d visible %d want %d", w.Code, hidden.calls.Load(), visible.calls.Load(), want)
		}
	}
	check("", 1)
	check("", 1)
	check("&refresh=1", 2)
	for version, v := range []string{"false", "true"} {
		w := request(s, "POST", path, url.Values{"module": {"plugin.10"}, "enabled": {v}, "version": {fmt.Sprint(version)}, "confirm": {"yes"}, "csrf": {"csrf"}}, true)
		if w.Code != 303 {
			t.Fatal(w.Code)
		}
	}
	check("", 3)
	*admin = false
	if w := request(s, "GET", path+"?page=2&refresh=1", nil, true); w.Code != 403 || visible.calls.Load() != 3 {
		t.Fatal("cached result bypassed authorization")
	}
}
func TestDiscordAndDashboardShareReadinessAndRefreshCurrentPage(t *testing.T) {
	s, _ := testServer(t)
	var probe, other healthProbe
	reg, err := feature.New(admin_module.New(feature.Dependencies{Store: s.store}), feature.Module{Name: "first", Group: "fun", Health: &other}, feature.Module{Name: "target", Group: "party", Health: &probe})
	if err != nil {
		t.Fatal(err)
	}
	s.registry = reg
	path := "/guild/" + guildA + "/modules?search=target"
	if w := request(s, "GET", path, nil, true); w.Code != 200 || probe.calls.Load() != 1 {
		t.Fatal(w.Code, probe.calls.Load())
	}
	ctx, res := feature.ContextWithResponse(t.Context())
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: guildA, Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}, Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: "module", Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: "search", Value: "target"}}}}}
	if _, err := reg.Execute(ctx, s.discord, i); err != nil || res.Embed == nil {
		t.Fatal(err)
	}
	var refresh string
	for _, row := range res.Components {
		for _, c := range row.(discordgo.ActionsRow).Components {
			if b, ok := c.(discordgo.Button); ok && b.Label == "โหลดใหม่" {
				refresh = b.CustomID
			}
		}
	}
	if probe.calls.Load() != 1 || refresh == "" {
		t.Fatal(probe.calls.Load(), refresh)
	}
	var body string
	s.discord.Client = &http.Client{Transport: roundTrip(func(r *http.Request) (int, string) {
		data, _ := io.ReadAll(r.Body)
		body = string(data)
		return 204, ""
	})}
	i.Type = discordgo.InteractionMessageComponent
	i.Data = discordgo.MessageComponentInteractionData{CustomID: refresh}
	if err := reg.ExecuteComponent(ctx, s.discord, i); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "Missing Permissions 0/1") || !strings.Contains(body, "grant Send Messages") || probe.calls.Load() != 2 || other.calls.Load() != 0 {
		t.Fatal(body, probe.calls.Load(), other.calls.Load())
	}
	i.Type = discordgo.InteractionApplicationCommand
	i.Data = discordgo.ApplicationCommandInteractionData{Name: "module", Options: []*discordgo.ApplicationCommandInteractionDataOption{
		{Name: "search", Value: "target " + strings.Repeat("x", 110)},
		{Name: "refresh", Value: true},
	}}
	if _, err := reg.Execute(ctx, s.discord, i); err != nil || probe.calls.Load() != 3 || other.calls.Load() != 0 {
		t.Fatalf("long filter refresh: %v calls %d", err, probe.calls.Load())
	}
}
func TestOverviewAndDoctorReuseCurrentGuildReadiness(t *testing.T) {
	s, _ := testServer(t)
	var probe healthProbe
	reg, err := feature.New(settings.New(feature.Dependencies{Store: s.store}), feature.Module{Name: "target", Group: "party", Health: &probe})
	if err != nil {
		t.Fatal(err)
	}
	s.registry = reg
	for _, view := range []string{"modules", "overview"} {
		w := request(s, "GET", "/guild/"+guildA+"/"+view, nil, true)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "grant Send Messages") {
			t.Fatal(w.Code)
		}
	}
	ctx, res := feature.ContextWithResponse(t.Context())
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: guildA, Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}, Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: "doctor"}}}
	if _, err := reg.Execute(ctx, s.discord, i); err != nil || res.Embed == nil || !strings.Contains(res.Embed.Description, "grant Send Messages") {
		t.Fatal(err)
	}
	if probe.calls.Load() != 1 {
		t.Fatal(probe.calls.Load())
	}
	button := res.Components[0].(discordgo.ActionsRow).Components[0].(discordgo.Button)
	i.Type = discordgo.InteractionMessageComponent
	i.Data = discordgo.MessageComponentInteractionData{CustomID: button.CustomID}
	s.discord.Client = &http.Client{Transport: roundTrip(func(*http.Request) (int, string) { return 204, "" })}
	if err := reg.ExecuteComponent(ctx, s.discord, i); err != nil || probe.calls.Load() != 2 {
		t.Fatalf("doctor refresh calls %d, error %v", probe.calls.Load(), err)
	}
}
func TestMissingWelcomeIntentIsPermissionBlocker(t *testing.T) {
	s, _ := testServer(t)
	reg, err := feature.New(welcome.New(feature.Dependencies{Store: s.store}))
	if err != nil {
		t.Fatal(err)
	}
	s.registry = reg
	w := request(s, "GET", "/guild/"+guildA+"/modules", nil, true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Missing Permissions 0/1") || !strings.Contains(w.Body.String(), "Server Members Intent") {
		t.Fatalf("missing intent should be actionable: %d", w.Code)
	}
}
