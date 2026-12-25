package admin_module

import (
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
func TestSelectAndBulkRequireConfirmation(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	reg, err := feature.New(New(feature.Dependencies{Store: st}))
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
