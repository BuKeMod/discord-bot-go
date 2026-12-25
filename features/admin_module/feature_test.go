package admin_module

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestAdminModule(t *testing.T) {
	d := feature.Dependencies{}
	m := New(d)

	if m.Name != "Admin_module" {
		t.Fatalf("expected feature name Admin_module, got %s", m.Name)
	}

	if len(m.Commands) != 1 {
		t.Fatalf("expected 1 command, got %d", len(m.Commands))
	}

	cmd := m.Commands[0]
	if cmd.Definition.Name != "module" {
		t.Fatalf("expected command name module, got %s", cmd.Definition.Name)
	}

	expectedPerm := int64(discordgo.PermissionAdministrator)
	if cmd.Definition.DefaultMemberPermissions == nil || *cmd.Definition.DefaultMemberPermissions != expectedPerm {
		t.Fatalf("expected command to require Administrator permission")
	}

	if m.ComponentHandler == nil {
		t.Fatalf("expected ComponentHandler to be non-nil")
	}

	// Test buildControlPanel
	tmpDir := t.TempDir()
	store, err := storage.Open(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ctx := context.Background()
	embed, components, err := buildControlPanel(ctx, store, "guild_test", "Test Server", panelFilter{})
	if err != nil {
		t.Fatal(err)
	}

	if embed == nil || len(components) != 2 {
		t.Fatalf("expected embed and 2 component rows, got %v and %d rows", embed, len(components))
	}
}

func TestDynamicFeaturesAppearInModuleOptions(t *testing.T) {
	r, err := feature.New(feature.Module{Name: "Plugin", Descriptor: feature.Descriptor{ID: "plugin.example", Name: "Example plugin", Description: "Plugin description", Category: "Tools"}})
	if err != nil {
		t.Fatal(err)
	}
	items := moduleOptions(r)
	for _, item := range items {
		if item.Key == "plugin.example" {
			if item.Name != "Example plugin" {
				t.Fatalf("name=%q", item.Name)
			}
			return
		}
	}
	t.Fatal("dynamic descriptor missing from module options")
}

func TestModuleSearchKeepsRestrictedFilterOnNextPage(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	mods := []feature.Module{New(feature.Dependencies{Store: store}), {Name: "allowed", Descriptor: feature.Descriptor{ID: "allowed", Category: "Tools", Keywords: []string{"ค้นหา"}}}}
	var denied []string
	for n := 25; n >= 0; n-- {
		id := fmt.Sprintf("plugin.%02d", n)
		denied = append(denied, id)
		mods = append(mods, feature.Module{Name: id, Descriptor: feature.Descriptor{ID: id, Name: id, Category: "Tools", Keywords: []string{"ค้นหา"}, Description: strings.Repeat("x", 90)}})
	}
	store.ConfigureGuilds(nil, map[string][]string{"g": denied}, nil)
	reg, err := feature.New(mods...)
	if err != nil {
		t.Fatal(err)
	}
	ctx, res := feature.ContextWithResponse(t.Context())
	session, _ := discordgo.New("Bot test")
	var update struct {
		Data *struct{ Embeds []*discordgo.MessageEmbed }
	}
	session.Client = &http.Client{Transport: capture(func(r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
			t.Fatal(err)
		}
	})}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}, Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: "module", Options: []*discordgo.ApplicationCommandInteractionDataOption{
		{Name: "search", Value: "missing  ค้น"}, {Name: "category", Value: "tools"}, {Name: "status", Value: "restricted"},
	}}}}
	if msg, err := reg.Execute(ctx, session, i); err != nil || res.Embed == nil {
		t.Fatal(msg, err)
	}
	first := res.Embed.Description
	if !strings.Contains(first, "plugin.00") || !strings.Contains(first, "คีย์เวิร์ด ค้นหา") || strings.Contains(first, "allowed") || strings.Contains(first, "plugin.25") {
		t.Fatal(first)
	}
	var next string
	for _, row := range res.Components {
		for _, c := range row.(discordgo.ActionsRow).Components {
			if b, ok := c.(discordgo.Button); ok && b.Label == "ถัดไป" {
				next = b.CustomID
			}
			if _, ok := c.(discordgo.SelectMenu); ok {
				t.Fatal("restricted controls")
			}
		}
	}
	if next == "" {
		t.Fatal("no next page")
	}
	i.Type = discordgo.InteractionMessageComponent
	i.Data = discordgo.MessageComponentInteractionData{CustomID: next}
	if err := reg.ExecuteComponent(ctx, session, i); err != nil || update.Data == nil || len(update.Data.Embeds) != 1 {
		t.Fatal(err, update)
	}
	all := first + update.Data.Embeds[0].Description
	for n := 0; n < 26; n++ {
		id := fmt.Sprintf("plugin.%02d", n)
		_, rest, ok := strings.Cut(all, id)
		if !ok {
			t.Fatal(id, all)
		}
		all = rest
	}
	if !strings.Contains(update.Data.Embeds[0].Description, "คีย์เวิร์ด ค้นหา") {
		t.Fatal("search lost")
	}
}

func TestModulePanelCanReachLastDynamicToggle(t *testing.T) {
	mods := make([]feature.Module, 26)
	defaults := map[string]bool{}
	for n := range mods {
		id := fmt.Sprintf("plugin.%02d", n)
		mods[n] = feature.Module{Name: id, Descriptor: feature.Descriptor{ID: id, Name: id, DefaultEnabled: true}}
		defaults[id] = true
	}
	r, err := feature.New(mods...)
	if err != nil {
		t.Fatal(err)
	}
	s, err := storage.Open(filepath.Join(t.TempDir(), "pages.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.RegisterModules(defaults)
	_, components, err := buildControlPanel(context.Background(), s, "guild-page", "Page", panelFilter{Registry: r, Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range components {
		if ar, ok := row.(discordgo.ActionsRow); ok {
			for _, c := range ar.Components {
				if menu, ok := c.(discordgo.SelectMenu); ok {
					for _, opt := range menu.Options {
						if opt.Value == "plugin.25" {
							return
						}
					}
				}
			}
		}
	}
	t.Fatal("last dynamic module is unreachable from page two")
}
