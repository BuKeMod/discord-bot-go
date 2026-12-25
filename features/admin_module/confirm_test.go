package admin_module

import (
	"encoding/json"
	"fmt"
	"github.com/bwmarrin/discordgo"
	"io"
	"net/http"
	"path/filepath"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
	"strings"
	"testing"
)

type capture func(*http.Request)

func (f capture) RoundTrip(r *http.Request) (*http.Response, error) {
	f(r)
	return &http.Response{StatusCode: 204, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
}
func TestRefreshDisplaysGroupMembersRestrictionsAndOptIns(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.ConfigureGuilds([]string{"g"}, map[string][]string{"g": {"party"}}, map[string]bool{"logs": false, "member_logs": true})
	reg, err := feature.New(New(feature.Dependencies{Store: st}), feature.Module{Name: "welcome", Group: "welcome"}, feature.Module{Name: "roll", Group: "fun"}, feature.Module{Name: "party", Group: "party"}, feature.Module{Name: "Alpha", Group: "logs"}, feature.Module{Name: "Beta", Group: "logs"}, feature.Module{Name: "AlwaysOn", Group: "logs", AlwaysEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := discordgo.New("Bot test")
	var reply string
	s.Client = &http.Client{Transport: capture(func(r *http.Request) { b, _ := io.ReadAll(r.Body); reply = string(b) })}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", Token: "t", GuildID: "g", Type: discordgo.InteractionMessageComponent, Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}, Data: discordgo.MessageComponentInteractionData{CustomID: "module_action_refresh"}}}
	if err := reg.ExecuteComponent(t.Context(), s, i); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Alpha", "Beta", "Suspended", "การทำงาน: หยุดอยู่ · Needs Setup", "การทำงาน: ไม่ทราบ · Unknown", "จำกัดโดยเจ้าของบอท", "สร้างนัดเล่นเกมพร้อมปุ่มเข้าร่วม", `"value":"logs"`, `"value":"member_logs"`, `"value":"message_logs"`} {
		if strings.Count(reply, want) != 1 {
			t.Errorf("missing or repeated %q", want)
		}
	}
	if strings.Count(reply, "Disabled") != 2 {
		t.Fatal("expected disabled logs and message opt-in")
	}
	if strings.Contains(reply, "AlwaysOn") || strings.Contains(reply, `"value":"party"`) {
		t.Fatal("unexpected controls")
	}
}

func TestRefreshBoundsLongCatalogEntries(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "long.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	mods := []feature.Module{New(feature.Dependencies{Store: st})}
	st.ConfigureGuilds([]string{"g"}, map[string][]string{"g": {"fun"}}, nil)
	for n := range 50 {
		mods = append(mods, feature.Module{Name: fmt.Sprintf("entertainment-%02d", n), Group: "fun"})
	}
	for n := range 23 {
		id := fmt.Sprintf("plugin.%02d", n)
		mods = append(mods, feature.Module{Name: id, Descriptor: feature.Descriptor{ID: id, Name: id, Description: strings.Repeat("ยาว", 100)}})
	}
	reg, err := feature.New(mods...)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := discordgo.New("Bot test")
	var reply struct {
		Data struct{ Embeds []discordgo.MessageEmbed }
	}
	s.Client = &http.Client{Transport: capture(func(r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&reply); err != nil {
			t.Fatal(err)
		}
	})}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", Token: "t", GuildID: "g", Type: discordgo.InteractionMessageComponent, Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}, Data: discordgo.MessageComponentInteractionData{CustomID: "module_action_refresh"}}}
	if err := reg.ExecuteComponent(t.Context(), s, i); err != nil {
		t.Fatal(err)
	}
	if len(reply.Data.Embeds) != 1 {
		t.Fatal("missing panel")
	}
	text := reply.Data.Embeds[0].Description
	if len([]rune(text)) > 4096 || !strings.Contains(text, "จำกัดโดยเจ้าของบอท") || !strings.Contains(text, "entertainment-49") || !strings.Contains(text, "/coinflip") {
		t.Error("restricted group details were truncated")
	}
	for page := 2; page <= 6 && !strings.Contains(text, "plugin.22"); page++ {
		ctx, response := feature.ContextWithResponse(t.Context())
		i.Type = discordgo.InteractionApplicationCommand
		i.Data = discordgo.ApplicationCommandInteractionData{Name: "module", Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: "page", Value: float64(page)}}}
		if _, err := reg.Execute(ctx, s, i); err != nil {
			t.Fatal(err)
		}
		text = response.Embed.Description
		if len([]rune(text)) > 4096 {
			t.Fatal("oversized embed")
		}
	}
	if !strings.Contains(text, "plugin.22") {
		t.Fatal("last group missing")
	}
}

func TestSelectAndBulkRequireConfirmation(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	reg, err := feature.New(New(feature.Dependencies{Store: st}), feature.Module{Name: "ticket", Group: "tickets"})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := discordgo.New("Bot test")
	var reply string
	s.Client = &http.Client{Transport: capture(func(r *http.Request) { b, _ := io.ReadAll(r.Body); reply = string(b) })}
	click := func(id string) {
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", Token: "t", GuildID: "g", Type: discordgo.InteractionMessageComponent, Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}, Data: discordgo.MessageComponentInteractionData{CustomID: id, Values: []string{"tickets"}}}}
		if err := reg.ExecuteComponent(t.Context(), s, i); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"module_toggle_select", "module_action_disable_all"} {
		click(id)
		if !st.IsModuleEnabled(t.Context(), "g", "tickets") || !strings.Contains(reply, "ยืนยัน") {
			t.Fatalf("changed without confirmation %s", reply)
		}
		click("module_action_refresh")
	}
	click("module_set:off:tickets")
	click("module_set:off:tickets")
	if st.IsModuleEnabled(t.Context(), "g", "tickets") {
		t.Fatal("replay toggled tickets back on")
	}
	click("module_action_enable_all")
	if st.IsModuleEnabled(t.Context(), "g", "tickets") {
		t.Fatal("enabled without confirmation")
	}
	click("module_confirm_enable_all")
	if !st.IsModuleEnabled(t.Context(), "g", "tickets") {
		t.Fatal("bulk change lost")
	}
}
