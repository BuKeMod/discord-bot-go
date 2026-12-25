package setup_test

import (
	"encoding/json"
	"github.com/bwmarrin/discordgo"
	"io"
	"net/http"
	"path/filepath"
	modules "personal-discord-bot/features/admin_module"
	choose "personal-discord-bot/features/fun_choose"
	roll "personal-discord-bot/features/fun_roll"
	"personal-discord-bot/features/help"
	logs "personal-discord-bot/features/logs_config"
	"personal-discord-bot/features/settings"
	"personal-discord-bot/features/setup"
	ticket "personal-discord-bot/features/utility_ticket"
	"personal-discord-bot/features/welcome"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
	"strings"
	"testing"
)

type api func(*http.Request) string

func (f api) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(f(r))), Header: http.Header{}}, nil
}
func TestAdminSetupJourney(t *testing.T) {
	ctx := t.Context()
	st, err := storage.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d := feature.Dependencies{Store: st, BotID: "bot"}
	d.Config.WelcomeEnabled = true
	reg, err := feature.New(setup.New(d), settings.New(d), welcome.New(d), logs.New(d), ticket.New(d), modules.New(d), help.New(d), choose.New(d), roll.New(d))
	if err != nil {
		t.Fatal(err)
	}
	s, _ := discordgo.New("Bot test")
	var reply string
	s.Client = &http.Client{Transport: api(func(r *http.Request) string {
		switch {
		case strings.HasSuffix(r.URL.Path, "/channels/42"):
			return `{"id":"42","guild_id":"g","type":0}`
		case strings.HasSuffix(r.URL.Path, "/members/bot"):
			return `{"roles":[]}`
		case strings.HasSuffix(r.URL.Path, "/roles"):
			return `[{"id":"g","permissions":"8"}]`
		case strings.HasSuffix(r.URL.Path, "/channels"):
			return "[]"
		}
		b, _ := io.ReadAll(r.Body)
		reply = strings.NewReplacer("\\u003c", "<", "\\u003e", ">").Replace(string(b))
		return "{}"
	})}
	admin := int64(discordgo.PermissionAdministrator)
	click := func(id, want string, vals ...string) {
		t.Helper()
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Type: discordgo.InteractionMessageComponent, ID: "i", Token: "t", GuildID: "g", AppID: "a", Message: &discordgo.Message{Flags: discordgo.MessageFlagsEphemeral}, Member: &discordgo.Member{Permissions: admin, User: &discordgo.User{ID: "u"}}, Data: discordgo.MessageComponentInteractionData{CustomID: id, Values: vals}}}
		reply = ""
		if err := reg.ExecuteComponent(ctx, s, i); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(reply, want) || !json.Valid([]byte(reply)) {
			t.Fatalf("%s missing %s in %.500s", id, want, reply)
		}
		var response struct {
			Data struct {
				Components []json.RawMessage `json:"components"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(reply), &response); err != nil {
			t.Fatal(err)
		}
		if count := len(response.Data.Components); count > 5 {
			t.Fatalf("%s sent %d action rows, Discord accepts at most 5", id, count)
		}
	}
	click("setup_home", "settings:welcome:home")
	click("setup_settings", "settings:pick")
	click("settings:pick", "setup_home", "welcome")
	click("settings:welcome:channel", "<#42>", "42")
	click("settings:welcome:clear", "ยืนยัน")
	click("settings:welcome:reset", "ยังไม่ได้เลือก")
	click("settings:logs:home", "settings:logs:all")
	click("settings:logs:more", "settings:logs:voice")
	click("settings:logs:home", "settings:logs:all")
	click("settings:logs:all", "ยืนยัน", "42")
	if c, _ := st.LogChannel(ctx, "g", "voice"); c != "" {
		t.Fatal("changed before confirm")
	}
	click("settings:logs:confirm_42", "<#42>")
	click("settings:logs:clear", "ยืนยัน")
	click("settings:logs:reset", "ยังไม่ได้เลือก")
	click("settings:ticket:home", "settings:ticket:policy_page")
	click("settings:ticket:panel", "<#42>", "42")
	click("settings:ticket:clear", "settings:ticket:clear_pick")
	click("settings:ticket:clear_pick", "ยืนยัน", "panel_channel_id")
	click("settings:ticket:clear_panel_channel_id", "ยังไม่ได้เลือก")
	if c, _ := st.GetTicketConfig(ctx, "g"); c.PanelChannelID != "" {
		t.Fatal("not cleared")
	}
	click("settings:ticket:policy_page", "settings:ticket:copy_on")
	click("settings:ticket:copy_on", "ส่งสำเนาให้ผู้เปิดคำขอ")
	click("settings:ticket:copy_on", "ส่งสำเนาให้ผู้เปิดคำขอ")
	if c, _ := st.GetTicketConfig(ctx, "g"); !c.SendOwnerCopy {
		t.Fatal("double click disabled copies")
	}
	click("settings:ticket:copy_off", "ไม่ส่งสำเนา")
	click("settings:ticket:policy_page", "settings:ticket:home")
	click("settings:ticket:no_archive", "ยืนยัน")
	if c, err := st.GetTicketConfig(ctx, "g"); err != nil || c.ArchivePolicy != "unconfigured" {
		t.Fatal("unsafe default")
	}
	click("settings:ticket:confirm_delete_policy", "ลบห้องโดยไม่เก็บประวัติ")
	click("settings:ticket:policy_channel", "เก็บประวัติในห้องส่วนตัว")
	click("setup_doctor", "settings:ticket:start")
	click("setup_module", "module_toggle_select")
	click("setup_repair", "setup_home")
	click("help:2", "help:1")
	if err := st.SetModuleEnabled(ctx, "g", "welcome", false); err != nil {
		t.Fatal(err)
	}
	click("setup_doctor", "ปิดอยู่")
	if strings.Contains(reply, "เลือกห้องต้อนรับ") {
		t.Fatal("disabled warning")
	}
	admin = 0
	click("settings:ticket:confirm_delete_policy", "Administrator")
	if c, err := st.GetTicketConfig(ctx, "g"); err != nil || c.ArchivePolicy != "channel" {
		t.Fatal("revoked privileges ignored")
	}
}

func TestInvalidFunInputsExplainCorrection(t *testing.T) {
	d := feature.Dependencies{}
	r, err := feature.New(choose.New(d), roll.New(d))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, key, value string }{{"choose", "choices", "one"}, {"roll", "dice", "0d6"}} {
		ctx, out := feature.ContextWithResponse(t.Context())
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: tc.name, Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: tc.key, Value: tc.value, Type: discordgo.ApplicationCommandOptionString}}}}}
		if _, err := r.Execute(ctx, nil, i); err != nil || out.Embed == nil || !strings.Contains(out.Embed.Title, "ข้อมูลไม่ถูกต้อง") || !strings.Contains(out.Embed.Description, "/"+tc.name) {
			t.Errorf("%s missing correction", tc.name)
		}
	}
}

func TestThaiActionNamesRetainWireValues(t *testing.T) {
	action := feature.Action("panel", "close", "delete_archived")
	for k, v := range []string{"panel", "close", "delete_archived"} {
		if action.Choices[k].Value != v || action.Choices[k].Name == v {
			t.Fatalf("missing Thai choice or changed value %v", action.Choices[k])
		}
	}
}
