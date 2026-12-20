package help

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestHelpUsesCurrentCatalogAndGuildSettings(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "help.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	r, err := feature.New(New(feature.Dependencies{Store: store}), feature.Text("daily_quote", "utility", "Quote", "ok"))
	if err != nil {
		t.Fatal(err)
	}
	if err = store.SetModuleEnabled(t.Context(), "off", "utility", false); err != nil {
		t.Fatal(err)
	}
	for guild, want := range map[string]bool{"on": true, "off": false} {
		ctx, h := feature.ContextWithResponse(t.Context())
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Type: discordgo.InteractionApplicationCommand, GuildID: guild, Member: &discordgo.Member{User: &discordgo.User{}}, Data: discordgo.ApplicationCommandInteractionData{Name: "help"}}}
		if _, err := r.Execute(ctx, nil, i); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, field := range h.Embed.Fields {
			found = found || strings.Contains(field.Value, "/daily_quote")
		}
		if found != want {
			t.Fatalf("guild %s visible=%t", guild, found)
		}
	}
}

func TestHelpOnlyExamplesForVisibleCommands(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "access.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	admin := int64(discordgo.PermissionAdministrator)
	restricted := feature.Text("restricted", "fun", "admin command", "ok")
	restricted.Commands[0].Definition.DefaultMemberPermissions = &admin
	restricted.Commands[0].Definition.Options = []*discordgo.ApplicationCommandOption{{Name: "channel", Type: discordgo.ApplicationCommandOptionChannel, Required: true}}
	r, err := feature.New(New(feature.Dependencies{Store: store}), restricted, feature.Text("roll", "fun", "dice", "ok"))
	if err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{true, false} {
		if err := store.SetModuleEnabled(t.Context(), "g", "fun", enabled); err != nil {
			t.Fatal(err)
		}
		for _, permissions := range []int64{0, admin} {
			ctx, h := feature.ContextWithResponse(t.Context())
			interaction := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", Member: &discordgo.Member{Permissions: permissions}, Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: "help"}}}
			if _, err := r.Execute(ctx, nil, interaction); err != nil {
				t.Fatal(err)
			}
			text := h.Embed.Description
			for _, field := range h.Embed.Fields {
				text += "\n" + field.Value
			}
			for token, want := range map[string]bool{"/roll": enabled, "/restricted": enabled && permissions == admin, "channel:#ทั่วไป": enabled && permissions == admin, "/doctor": permissions == admin, "/module": permissions == admin} {
				if strings.Contains(text, token) != want {
					t.Fatalf("permissions=%d enabled=%v token=%s %s", permissions, enabled, token, text)
				}
			}
		}
	}
}

func TestHelpShowsDynamicCommandUnderCatalogCategory(t *testing.T) {
	dynamic := feature.Module{Name: "daily", Group: "daily", Descriptor: feature.Descriptor{ID: "daily", Name: "Daily", Category: "Community"}, Commands: []feature.Command{{Definition: &discordgo.ApplicationCommand{Name: "daily_quote", Description: "Quote"}, Execute: func(context.Context, *discordgo.Session, *discordgo.InteractionCreate) (string, error) {
		return "ok", nil
	}}}}
	r, err := feature.New(New(feature.Dependencies{}), dynamic)
	if err != nil {
		t.Fatal(err)
	}
	ctx, holder := feature.ContextWithResponse(t.Context())
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", Type: discordgo.InteractionApplicationCommand, Member: &discordgo.Member{}, Data: discordgo.ApplicationCommandInteractionData{Name: "help"}}}
	if _, err := r.Execute(ctx, nil, i); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, field := range holder.Embed.Fields {
		if field.Name == "Community / Daily" && strings.Contains(field.Value, "/daily_quote") {
			found = true
		}
	}
	if !found {
		t.Fatalf("dynamic command category missing: %#v", holder.Embed.Fields)
	}
}

func TestHelpPaginationAndOutOfRange(t *testing.T) {
	mods := []feature.Module{New(feature.Dependencies{})}
	for _, name := range []string{"fun", "party", "logs", "voice", "tickets", "utility"} {
		mods = append(mods, feature.Text(name, name, name, "ok"))
	}
	reg, err := feature.New(mods...)
	if err != nil {
		t.Fatal(err)
	}
	ctx, out := feature.ContextWithResponse(t.Context())
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: "help", Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: "page", Type: discordgo.ApplicationCommandOptionInteger, Value: float64(99)}}}}}
	if _, err := reg.Execute(ctx, nil, i); err != nil {
		t.Fatal(err)
	}
	if len(out.Components) == 0 || len(out.Embed.Fields) == 0 || !strings.Contains(out.Embed.Footer.Text, "2/2") {
		t.Fatal("missing navigation or invalid page")
	}
	row := out.Components[0].(discordgo.ActionsRow)
	if row.Components[0].(discordgo.Button).CustomID != "help:1" || !row.Components[1].(discordgo.Button).Disabled {
		t.Fatal("invalid last page controls")
	}
}
