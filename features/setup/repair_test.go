package setup

import (
	"encoding/json"
	"github.com/bwmarrin/discordgo"
	"io"
	"net/http"
	"path/filepath"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
	"strings"
	"testing"
)

func TestRepairFromMissingLogToConfirmedReplacement(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "repair.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, response := feature.ContextWithResponse(t.Context())
	const g = "101"
	const admin = discordgo.PermissionAdministrator
	if err := db.SetLogChannel(ctx, g, "ticket", "legacy-ticket"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveTicketConfig(ctx, g, storage.TicketConfig{SupportRoleID: "301", PanelChannelID: "201"}); err != nil {
		t.Fatal(err)
	}
	h := &handler{feature.Dependencies{Store: db}}
	channels := "[]"
	replacement := `{"id":"202","guild_id":"101","type":0}`
	var reply string
	s := mockSession(func(r *http.Request) (int, string) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/guilds/101/channels"):
			return 200, channels
		case strings.HasSuffix(r.URL.Path, "/guilds/101/roles"):
			return 200, `[{"id":"101"},{"id":"302","managed":true},{"id":"303"}]`
		case strings.HasSuffix(r.URL.Path, "/channels/202"):
			return 200, replacement
		case strings.HasSuffix(r.URL.Path, "/callback"):
			b, _ := io.ReadAll(r.Body)
			reply = string(b)
			if (!strings.Contains(reply, `"flags":64`) && !strings.Contains(reply, `"type":7`)) || strings.Contains(reply, "test-token") {
				t.Fatal("non-private reply")
			}
			return 204, ""
		default:
			t.Fatal("unexpected Discord request", r.Method, r.URL.Path)
			return 500, ""
		}
	})
	msg, err := h.executeRepair(ctx, s, componentInteraction("", g, "user", admin, nil))
	if err != nil || msg != "" || len(response.Components) != 1 {
		t.Fatal(msg, err)
	}
	preview, _ := json.Marshal(response)
	if !strings.Contains(string(preview), "c:ticket_panel_channel:201") || !strings.Contains(string(preview), "r:ticket_support_role:301") || strings.Contains(string(preview), "test-token") {
		t.Fatal("invalid preview")
	}
	click := func(id string, perm int64, values ...string) {
		reply = ""
		ok, err := h.handleComponent(ctx, s, componentInteraction(id, g, "user", perm, values))
		if !ok || err != nil || reply == "" {
			t.Fatal(id, err)
		}
	}
	check := func(log, role string) {
		got, e := db.LogChannel(ctx, g, "ticket")
		cfg, e2 := db.GetTicketConfig(ctx, g)
		if e != nil || e2 != nil || got != "legacy-ticket" || cfg.SupportRoleID != role {
			t.Fatal(got, cfg, e, e2)
		}
	}
	click("setup_repair_target", admin, "c:ticket_panel_channel:201")
	const selector = "setup_repair_channel:ticket_panel_channel:201"
	if !strings.Contains(reply, selector) {
		t.Fatal(reply)
	}
	click(selector, admin, "202")
	const confirm = "setup_repair_confirm:ticket_panel_channel:201:202"
	if !strings.Contains(reply, confirm) {
		t.Fatal(reply)
	}
	check("legacy-ticket", "301")
	click("setup_repair_cancel", admin)
	check("legacy-ticket", "301")
	click(confirm, discordgo.PermissionManageGuild)
	check("legacy-ticket", "301")
	channels = `[{"id":"201","guild_id":"101","type":0}]`
	click(confirm, admin)
	check("legacy-ticket", "301")
	channels = `[{"id":"201","guild_id":"101","type":5}]`
	click(confirm, admin)
	check("legacy-ticket", "301")
	channels = "[]"
	original := replacement
	for _, bad := range []string{`{"id":"202","guild_id":"999","type":0}`, `{"id":"202","guild_id":"101","type":2}`} {
		replacement = bad
		click(confirm, admin)
		check("legacy-ticket", "301")
	}
	replacement = original
	click(confirm, admin)
	check("legacy-ticket", "301")
	for _, bad := range []string{"101", "302", "999"} {
		click("setup_repair_confirm:ticket_support_role:301:"+bad, admin)
		check("legacy-ticket", "301")
	}
	click("setup_repair_role:ticket_support_role:301", admin, "303")
	const roleConfirm = "setup_repair_confirm:ticket_support_role:301:303"
	if !strings.Contains(reply, roleConfirm) {
		t.Fatal(reply)
	}
	click(roleConfirm, admin)
	check("legacy-ticket", "303")
}
