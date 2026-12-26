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
	"regexp"
	"strings"
	"testing"
)

type capture func(*http.Request)

func (f capture) RoundTrip(r *http.Request) (*http.Response, error) {
	f(r)
	return &http.Response{StatusCode: 204, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
}

func TestConfirmReturnsToFilteredModulePage(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "filtered.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	reg, err := feature.New(New(feature.Dependencies{Store: store}),
		feature.Module{Name: "ticket", Group: "tickets"},
		feature.Module{Name: "party", Group: "party"})
	if err != nil {
		t.Fatal(err)
	}
	session, _ := discordgo.New("Bot test")
	member := &discordgo.Member{Permissions: discordgo.PermissionAdministrator}
	ctx, response := feature.ContextWithResponse(t.Context())
	command := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", Member: member,
		Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: "module", Options: []*discordgo.ApplicationCommandInteractionDataOption{
			{Name: "search", Type: discordgo.ApplicationCommandOptionString, Value: "tickets " + strings.Repeat("absent ", 20)},
		}}}}
	if _, err := reg.Execute(ctx, session, command); err != nil {
		t.Fatal(err)
	}
	selection := response.Components[0].(discordgo.ActionsRow).Components[0].(discordgo.SelectMenu)
	var reply string
	session.Client = &http.Client{Transport: capture(func(r *http.Request) { b, _ := io.ReadAll(r.Body); reply = string(b) })}
	click := func(id string) {
		t.Helper()
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", Token: "t", GuildID: "g", Member: member,
			Type: discordgo.InteractionMessageComponent, Data: discordgo.MessageComponentInteractionData{CustomID: id, Values: []string{"tickets"}}}}
		if err := reg.ExecuteComponent(t.Context(), session, i); err != nil {
			t.Fatal(err)
		}
	}
	click(selection.CustomID)
	confirm := regexp.MustCompile(`module_set:off:[^" ]+`).FindString(reply)
	if confirm == "" || len(confirm) > 100 {
		t.Fatalf("invalid confirmation ID: %q", confirm)
	}
	click(confirm)
	if !strings.Contains(reply, `"value":"tickets"`) || strings.Contains(reply, `"value":"party"`) {
		t.Fatal("confirmation did not return to the original filtered selection")
	}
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
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", Token: "t", GuildID: "g", Type: discordgo.InteractionMessageComponent, Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator, User: &discordgo.User{ID: "admin"}}, Data: discordgo.MessageComponentInteractionData{CustomID: id, Values: []string{"tickets"}}}}
		if err := reg.ExecuteComponent(t.Context(), s, i); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ id, marker string }{{"module_toggle_select", "ยืนยัน"}, {"module_bulk_start:off", "ตรงเงื่อนไข 1"}} {
		click(tc.id)
		if !st.IsModuleEnabled(t.Context(), "g", "tickets") || !strings.Contains(reply, tc.marker) {
			t.Fatalf("changed without confirmation %s", reply)
		}
		click("module_action_refresh")
	}
	click(moduleSetID("g", "tickets", false, 0))
	click(moduleSetID("g", "tickets", false, 0))
	if st.IsModuleEnabled(t.Context(), "g", "tickets") {
		t.Fatal("replay toggled tickets back on")
	}
	click("module_bulk_start:on")
	if st.IsModuleEnabled(t.Context(), "g", "tickets") {
		t.Fatal("enabled without confirmation")
	}
	confirmBulk := regexp.MustCompile(`module_bulk_confirm:[^" ]+`).FindString(reply)
	if confirmBulk == "" || len(confirmBulk) > 100 {
		t.Fatalf("invalid bulk confirmation ID: %q", confirmBulk)
	}
	click(confirmBulk)
	if !st.IsModuleEnabled(t.Context(), "g", "tickets") {
		t.Fatal("bulk change lost")
	}
}

func TestBulkConfirmationUsesAdminGuildAndActorContext(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "context.db"))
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
	actor := &discordgo.Member{Permissions: discordgo.PermissionAdministrator, User: &discordgo.User{ID: "admin-a"}}
	click := func(guild, id string, member *discordgo.Member) {
		t.Helper()
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", Token: "t", GuildID: guild, Type: discordgo.InteractionMessageComponent, Member: member, Data: discordgo.MessageComponentInteractionData{CustomID: id}}}
		if err := reg.ExecuteComponent(t.Context(), s, i); err != nil {
			t.Fatal(err)
		}
	}
	click("guild-a", "module_bulk_start:on", actor)
	confirm := regexp.MustCompile(`module_bulk_confirm:[^" ]+`).FindString(reply)
	if confirm == "" || len(confirm) > 100 {
		t.Fatalf("invalid bulk confirmation: %q", confirm)
	}
	click("guild-b", confirm, actor)
	click("guild-a", confirm, &discordgo.Member{Permissions: discordgo.PermissionAdministrator, User: &discordgo.User{ID: "admin-b"}})
	if !st.IsModuleEnabled(t.Context(), "guild-a", "tickets") {
		t.Fatal("foreign context changed guild settings")
	}
	click("guild-a", confirm, &discordgo.Member{User: &discordgo.User{ID: "admin-a"}})
	if !st.IsModuleEnabled(t.Context(), "guild-a", "tickets") {
		t.Fatal("non-admin confirmation changed guild settings")
	}
	click("guild-a", confirm, actor)
	if !st.IsModuleEnabled(t.Context(), "guild-a", "tickets") {
		t.Fatal("authorized administrator confirmation did not apply")
	}
}

func TestFilteredBulkPreviewKeepsTheFullSearchScope(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "filtered-bulk.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	reg, err := feature.New(New(feature.Dependencies{Store: st}), feature.Module{Name: "ticket", Group: "tickets"}, feature.Module{Name: "party", Group: "party"})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := discordgo.New("Bot test")
	member := &discordgo.Member{Permissions: discordgo.PermissionAdministrator, User: &discordgo.User{ID: "admin"}}
	ctx, response := feature.ContextWithResponse(t.Context())
	command := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", Member: member, Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: "module", Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: "search", Type: discordgo.ApplicationCommandOptionString, Value: "tickets " + strings.Repeat("absent ", 20)}}}}}
	if _, err := reg.Execute(ctx, s, command); err != nil {
		t.Fatal(err)
	}
	var startID string
	for _, row := range response.Components {
		if actions, ok := row.(discordgo.ActionsRow); ok {
			for _, component := range actions.Components {
				if button, ok := component.(discordgo.Button); ok && strings.HasPrefix(button.CustomID, "module_bulk_start:off:") {
					startID = button.CustomID
				}
			}
		}
	}
	if startID == "" || len(startID) > 100 {
		t.Fatalf("filtered bulk control unavailable: %q components=%#v", startID, response.Components)
	}
	var reply string
	s.Client = &http.Client{Transport: capture(func(r *http.Request) { b, _ := io.ReadAll(r.Body); reply = string(b) })}
	click := func(id string) {
		t.Helper()
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", Token: "t", GuildID: "g", Member: member, Type: discordgo.InteractionMessageComponent, Data: discordgo.MessageComponentInteractionData{CustomID: id}}}
		if err := reg.ExecuteComponent(t.Context(), s, i); err != nil {
			t.Fatal(err)
		}
	}
	click(startID)
	if !strings.Contains(reply, "ตรงเงื่อนไข 1") || !strings.Contains(reply, "tickets") || strings.Contains(reply, "party [party]") {
		t.Fatalf("preview did not keep filter scope: %s", reply)
	}
	confirm := regexp.MustCompile(`module_bulk_confirm:[^" ]+`).FindString(reply)
	click(confirm)
	if st.IsModuleEnabled(t.Context(), "g", "tickets") || !st.IsModuleEnabled(t.Context(), "g", "party") {
		t.Fatal("filtered bulk transition changed the wrong groups")
	}
}

func TestStaleModuleConfirmationDoesNotOverwriteNewerState(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "stale.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	reg, err := feature.New(New(feature.Dependencies{Store: st}), feature.Module{Name: "ticket", Group: "tickets"})
	if err != nil {
		t.Fatal(err)
	}
	if changed, _, err := st.SetModuleEnabledAtVersion(t.Context(), "g", "tickets", false, 0); err != nil || !changed {
		t.Fatalf("first transition: %v %v", changed, err)
	}
	if changed, _, err := st.SetModuleEnabledAtVersion(t.Context(), "g", "tickets", true, 1); err != nil || !changed {
		t.Fatalf("second transition: %v %v", changed, err)
	}
	s, _ := discordgo.New("Bot test")
	var reply string
	s.Client = &http.Client{Transport: capture(func(r *http.Request) { b, _ := io.ReadAll(r.Body); reply = string(b) })}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", Token: "t", GuildID: "g", Type: discordgo.InteractionMessageComponent, Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}, Data: discordgo.MessageComponentInteractionData{CustomID: moduleSetID("g", "tickets", false, 0)}}}
	if err := reg.ExecuteComponent(t.Context(), s, i); err != nil {
		t.Fatal(err)
	}
	on, version, err := st.GetGuildModuleVersion(t.Context(), "g", "tickets")
	if err != nil || !on || version != 2 {
		t.Fatalf("stale confirmation changed state: %v/%d %v", on, version, err)
	}
	if !strings.Contains(reply, "changed since you opened the confirmation") || !strings.Contains(reply, "module_action_refresh") {
		t.Fatalf("missing stale refresh response: %s", reply)
	}
}

func TestModuleSetControlIsGuildBoundAndFitsDiscordLimit(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "guild-bound.db"))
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
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", Token: "t", GuildID: "other-guild", Type: discordgo.InteractionMessageComponent, Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}, Data: discordgo.MessageComponentInteractionData{CustomID: moduleSetID("source-guild", "tickets", false, 0)}}}
	if err := reg.ExecuteComponent(t.Context(), s, i); err != nil {
		t.Fatal(err)
	}
	on, version, err := st.GetGuildModuleVersion(t.Context(), "other-guild", "tickets")
	if err != nil || !on || version != 0 {
		t.Fatalf("cross-guild control changed state: %v/%d %v", on, version, err)
	}
	if reply == "" {
		t.Fatal("expected rejected control response")
	}
	i.Data = discordgo.MessageComponentInteractionData{CustomID: "module_set:off:tickets"}
	if err := reg.ExecuteComponent(t.Context(), s, i); err != nil {
		t.Fatal(err)
	}
	on, version, err = st.GetGuildModuleVersion(t.Context(), "other-guild", "tickets")
	if err != nil || !on || version != 0 {
		t.Fatalf("unversioned control changed state: %v/%d %v", on, version, err)
	}
	if id := moduleSetID("guild", strings.Repeat("x", 80), true, int64(^uint64(0)>>1)); len(id) > 100 {
		t.Fatalf("control ID exceeds Discord's limit: %d", len(id))
	}
}
