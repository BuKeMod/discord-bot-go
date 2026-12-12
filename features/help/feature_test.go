package help

import (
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
			for token, want := range map[string]bool{"/roll": enabled, "/restricted": enabled && permissions == admin, "channel:#ทั่วไป": enabled && permissions == admin, "/setup": permissions == admin, "/module": permissions == admin} {
				if strings.Contains(text, token) != want {
					t.Fatalf("permissions=%d enabled=%v token=%s %s", permissions, enabled, token, text)
				}
			}
		}
	}
}
