package dashboard

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/features/admin_module"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

type healthCounts struct {
	mu    sync.Mutex
	byKey map[string]int
}

func (c *healthCounts) Check(_ context.Context, _ *discordgo.Session, guild string) feature.HealthReport {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := guild
	c.byKey[key]++
	return feature.HealthReport{State: "ok", Detail: "ready"}
}

func (c *healthCounts) count(guild string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.byKey[guild]
}

func TestSettingActionsInvalidateOnlyTargetGuildHealthCache(t *testing.T) {
	s, _ := testServer(t)
	store, err := storage.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	store.ConfigureGuilds([]string{guildA, guildB}, nil, nil)
	s.store = store
	t.Cleanup(func() { _ = store.Close() })
	partyCounts := &healthCounts{byKey: make(map[string]int)}
	funCounts := &healthCounts{byKey: make(map[string]int)}
	registry, err := feature.New(
		admin_module.New(feature.Dependencies{Store: s.store}),
		feature.Module{Name: "party_fixture", Group: "party", Health: partyCounts},
		feature.Module{Name: "fun_fixture", Group: "fun", Health: funCounts},
	)
	if err != nil {
		t.Fatal(err)
	}
	s.registry = registry
	for _, guild := range []string{guildA, guildB} {
		for _, group := range []string{"party", "fun"} {
			if err := s.store.SetModuleEnabled(t.Context(), guild, group, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	refresh := func(guild string) {
		t.Helper()
		if w := request(s, "GET", "/guild/"+guild+"/modules", nil, true); w.Code != http.StatusOK {
			t.Fatalf("modules %s: %d %s", guild, w.Code, w.Body)
		}
	}
	assertCounts := func(partyA, funA int) {
		t.Helper()
		if got := partyCounts.count(guildA); got != partyA {
			t.Fatalf("Guild A party health checks=%d want %d", got, partyA)
		}
		if got := funCounts.count(guildA); got != funA {
			t.Fatalf("Guild A fun health checks=%d want %d", got, funA)
		}
		if partyCounts.count(guildB) != 1 || funCounts.count(guildB) != 1 {
			t.Fatalf("Guild B cache was evicted: party=%d fun=%d", partyCounts.count(guildB), funCounts.count(guildB))
		}
	}
	refresh(guildA)
	refresh(guildB)
	assertCounts(1, 1)

	setWeb := func(group string, enabled bool) {
		t.Helper()
		_, version, err := s.store.GetGuildModuleVersion(t.Context(), guildA, group)
		if err != nil {
			t.Fatal(err)
		}
		values := url.Values{"csrf": {"csrf"}, "module": {group}, "enabled": {fmt.Sprint(enabled)}, "confirm": {"yes"}, "version": {fmt.Sprint(version)}}
		if w := request(s, "POST", "/guild/"+guildA+"/modules", values, true); w.Code != http.StatusSeeOther {
			t.Fatalf("dashboard single setting %s=%v: %d %s", group, enabled, w.Code, w.Body)
		}
	}
	setWeb("party", false)
	setWeb("party", true)
	refresh(guildA)
	assertCounts(2, 1)

	discord, err := discordgo.New("Bot fixture")
	if err != nil {
		t.Fatal(err)
	}
	var reply string
	discord.Client.Transport = roundTrip(func(r *http.Request) (int, string) {
		body, _ := io.ReadAll(r.Body)
		reply = string(body)
		return http.StatusNoContent, ""
	})
	member := &discordgo.Member{User: &discordgo.User{ID: userID}, Permissions: discordgo.PermissionAdministrator}
	click := func(id string, values ...string) {
		t.Helper()
		reply = ""
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "action", Token: "fixture", GuildID: guildA, Member: member, Type: discordgo.InteractionMessageComponent, Data: discordgo.MessageComponentInteractionData{CustomID: id, Values: values}}}
		if err := registry.ExecuteComponent(t.Context(), discord, i); err != nil {
			t.Fatalf("Discord control %q: %v", id, err)
		}
	}
	moduleConfirm := func() string {
		t.Helper()
		ctx, view := feature.ContextWithResponse(t.Context())
		command := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: guildA, Member: member, Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: "module"}}}
		if _, err := registry.Execute(ctx, discord, command); err != nil {
			t.Fatal(err)
		}
		selectID := ""
		for _, row := range view.Components {
			if actions, ok := row.(discordgo.ActionsRow); ok {
				for _, component := range actions.Components {
					if menu, ok := component.(discordgo.SelectMenu); ok {
						selectID = menu.CustomID
					}
				}
			}
		}
		if selectID == "" {
			t.Fatal("module panel has no rendered selection")
		}
		click(selectID, "party")
		id := regexp.MustCompile(`module_set:(?:on|off):[a-f0-9:]+`).FindString(reply)
		if id == "" {
			t.Fatalf("selection did not render a live confirmation: %s", reply)
		}
		return id
	}
	discordConfirm := moduleConfirm()
	click(discordConfirm)
	click(moduleConfirm())
	refresh(guildA)
	assertCounts(3, 1)

	bulkWeb := func(target bool) {
		t.Helper()
		preview := url.Values{"csrf": {"csrf"}, "bulk_action": {"preview"}, "target": {fmt.Sprint(target)}}
		if w := request(s, "POST", "/guild/"+guildA+"/modules", preview, true); w.Code != http.StatusOK {
			t.Fatalf("bulk preview: %d %s", w.Code, w.Body)
		}
		token := ""
		for id, binding := range s.bulk {
			if binding.guild == guildA {
				token = id
			}
		}
		if token == "" {
			t.Fatal("dashboard bulk preview token missing")
		}
		confirm := url.Values{"csrf": {"csrf"}, "bulk_action": {"confirm"}, "preview": {token}}
		if w := request(s, "POST", "/guild/"+guildA+"/modules", confirm, true); w.Code != http.StatusSeeOther {
			t.Fatalf("bulk apply: %d %s", w.Code, w.Body)
		}
	}
	bulkWeb(false)
	bulkWeb(true)
	refresh(guildA)
	assertCounts(4, 2)

	discordBulk := func(target string) {
		t.Helper()
		ctx, view := feature.ContextWithResponse(t.Context())
		command := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: guildA, Member: member, Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: "module"}}}
		if _, err := registry.Execute(ctx, discord, command); err != nil {
			t.Fatal(err)
		}
		startID := ""
		for _, row := range view.Components {
			if actions, ok := row.(discordgo.ActionsRow); ok {
				for _, component := range actions.Components {
					if button, ok := component.(discordgo.Button); ok && strings.HasPrefix(button.CustomID, "module_bulk_start:"+target) {
						startID = button.CustomID
					}
				}
			}
		}
		if startID == "" {
			t.Fatalf("module panel has no current bulk %s control", target)
		}
		click(startID)
		confirmID := regexp.MustCompile(`module_bulk_confirm:[a-f0-9]+`).FindString(reply)
		if confirmID == "" {
			t.Fatalf("bulk control did not render a live confirmation: %s", reply)
		}
		click(confirmID)
	}
	discordBulk("off")
	discordBulk("on")
	refresh(guildA)
	assertCounts(5, 3)
}
