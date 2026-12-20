package utility_ticket

import (
	"encoding/json"
	"github.com/bwmarrin/discordgo"
	"io"
	"net/http"
	"personal-discord-bot/features/settings"
	"personal-discord-bot/internal/feature"
	"strings"
	"testing"
)

func TestWizardFromPreviewThroughRetry(t *testing.T) {
	for _, mode := range []string{"auto", "existing", "restricted", "collision", "failed", "denied", "intent", "hidden", "older", "untrusted", "race", "fresh", "withLog", "manual", "long", "lostPanel", "limited", "revoked", "publicArchive"} {
		t.Run(mode, func(t *testing.T) {
			h, s, _ := ticketFixture(t, &ticketDiscord{})
			ctx := t.Context()
			if err := h.Store.UpdateTicketConfigField(ctx, "g", "panel_channel_id", ""); err != nil {
				t.Fatal(err)
			}
			if err := h.Store.SetTicketPolicy(ctx, "g", true); err != nil {
				t.Fatal(err)
			}
			if mode == "fresh" {
				if err := h.Store.SetModuleEnabled(ctx, "g", "ticket_transcripts", false); err != nil {
					t.Fatal(err)
				}
				if err := h.Store.SetModuleEnabled(ctx, "g", "tickets", false); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "intent" {
				h.Config.TicketTranscriptsEnabled = false
			}
			if mode == "restricted" {
				h.Store.ConfigureGuilds(nil, map[string][]string{"g": {"ticket_transcripts"}}, nil)
			}
			reg, err := feature.New(New(h.Dependencies), settings.New(h.Dependencies))
			if err != nil {
				t.Fatal(err)
			}
			channels := map[string]*discordgo.Channel{"42": {ID: "42", GuildID: "g", Name: "chat"}}
			if mode == "collision" {
				channels["42"].Name = "ขอความช่วยเหลือ"
			}
			if mode == "hidden" {
				channels["42"].PermissionOverwrites = []*discordgo.PermissionOverwrite{{ID: "g", Deny: discordgo.PermissionViewChannel}}
			}
			var reply string
			if mode == "untrusted" {
				channels["42"].GuildID = "other"
			}
			created, posted := 0, 0
			failed := false
			encode := func(v any) string { b, _ := json.Marshal(v); return string(b) }
			s.Client = &http.Client{Transport: ticketRT(func(r *http.Request) (int, string) {
				p := r.URL.Path
				switch {
				case strings.HasSuffix(p, "/callback") || strings.Contains(p, "/webhooks/"):
					b, _ := io.ReadAll(r.Body)
					reply = string(b)
					return 200, "{}"
				case strings.HasSuffix(p, "/roles"):
					if mode == "limited" {
						perms := int64(discordgo.PermissionManageChannels | discordgo.PermissionManageRoles | discordgo.PermissionViewChannel | discordgo.PermissionReadMessageHistory | discordgo.PermissionSendMessages | discordgo.PermissionAttachFiles | discordgo.PermissionEmbedLinks)
						return 200, encode([]*discordgo.Role{{ID: "g", Permissions: 66560}, {ID: "admin", Permissions: perms}})
					}
					if mode == "denied" {
						return 200, `[{"id":"g","permissions":"1024"}]`
					}
					return 200, `[{"id":"g","permissions":"66560"},{"id":"admin","permissions":"8"}]`
				case strings.HasSuffix(p, "/members/bot"):
					return 200, `{"roles":["admin"]}`
				case strings.HasSuffix(p, "/guilds/g/channels"):
					if r.Method == "GET" {
						var all []*discordgo.Channel
						for _, c := range channels {
							all = append(all, c)
						}
						return 200, encode(all)
					}
					var d discordgo.GuildChannelCreateData
					if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
						t.Fatal(err)
					}
					if mode == "failed" && created == 1 && !failed {
						failed = true
						return 403, "{}"
					}
					created++
					id := []string{"11", "12", "13", "14"}[created-1]
					ch := &discordgo.Channel{ID: id, GuildID: "g", Name: d.Name, Type: d.Type, ParentID: d.ParentID, PermissionOverwrites: d.PermissionOverwrites}
					channels[id] = ch
					return 200, encode(ch)
				case strings.HasSuffix(p, "/messages"):
					if r.Method == "GET" {
						if mode == "long" {
							return 200, "[" + strings.Repeat(`{"id":"99"},`, 99) + `{"id":"90"}]`
						}
						if mode == "older" && r.URL.Query().Get("before") == "" {
							return 200, "[" + strings.Repeat(`{"id":"99"},`, 99) + `{"id":"90"}]`
						}
						if mode == "lostPanel" && posted > 0 {
							return 200, "[]"
						}
						if posted > 0 || mode == "older" {
							return 200, `[{"id":"80","author":{"id":"bot"},"components":[{"type":1,"components":[{"type":2,"custom_id":"ticket_create","style":1}]}]}]`
						}
						return 200, "[]"
					}
					posted++
					return 200, `{"id":"80"}`
				case strings.Contains(p, "/channels/"):
					id := p[strings.LastIndex(p, "/")+1:]
					if ch := channels[id]; ch != nil {
						return 200, encode(ch)
					}
				}
				t.Errorf("unexpected %s %s", r.Method, p)
				return 400, "{}"
			})}
			click := func(action string, v ...string) {
				reply = ""
				i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Type: discordgo.InteractionMessageComponent, ID: "i", Token: "t", AppID: "a", GuildID: "g", Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator, User: &discordgo.User{ID: "admin"}}, Data: discordgo.MessageComponentInteractionData{CustomID: "settings:ticket:" + action, Values: v}}}
				if err := reg.ExecuteComponent(ctx, s, i); err != nil {
					t.Fatal(err)
				}
			}
			click("start")
			if !strings.Contains(reply, "settings:ticket:auto") {
				t.Fatal(reply)
			}
			action := "apply_new"
			if mode == "existing" || mode == "untrusted" || mode == "older" || mode == "hidden" {
				click("pick", "42")
				action = "apply_42"
			} else {
				click("auto")
			}
			if created != 0 || posted != 0 || !strings.Contains(reply, "ยืนยัน") {
				t.Fatal("preview", reply)
			}
			if mode == "withLog" {
				if !strings.Contains(reply, "settings:ticket:logplan_new") {
					t.Fatal("missing optional log choice")
				}
				click("logplan_new")
				action = "applylog_new"
				if !strings.Contains(reply, "settings:ticket:"+action) || created != 0 {
					t.Fatal(reply)
				}
			}
			if mode == "race" {
				if err := h.Store.SetTicketPolicy(ctx, "g", false); err != nil {
					t.Fatal(err)
				}
			}
			click(action)
			switch mode {
			case "long":
				if posted != 0 {
					t.Fatal("inconclusive scan must not post")
				}
				return
			case "lostPanel":
				if h.Check(ctx, s, "g").State == "ok" {
					t.Fatal("missing panel reported healthy")
				}
				return
			case "untrusted", "race", "hidden", "denied", "intent", "collision", "restricted":
				if created != 0 || posted != 0 || reply == "" {
					t.Fatalf("unsafe side effects %d/%d %s", created, posted, reply)
				}
				return
			case "failed":
				if created != 1 || posted != 0 {
					t.Fatal("expected partial setup", reply)
				}
				click(action)
			}
			click(action)
			cfg, err := h.Store.GetTicketConfig(ctx, "g")
			want := 3
			if mode == "withLog" {
				want = 4
				if cfg.LogChannelID == "" || cfg.LogChannelID == cfg.TranscriptChannelID {
					t.Fatal("missing separate log room")
				}
			}
			wantPosts := 1
			if mode == "older" {
				wantPosts = 0
			}
			if mode == "existing" || mode == "older" {
				want = 2
				if cfg.PanelChannelID != "42" {
					t.Fatal("existing channel ignored")
				}
			}
			if err != nil || created != want || posted != wantPosts || cfg.CategoryID == "" || cfg.TranscriptChannelID == "" || cfg.PanelChannelID == "" {
				t.Fatalf("created=%d posted=%d cfg=%+v %v %s", created, posted, cfg, err, reply)
			}
			if mode == "manual" {
				click("home")
				if !strings.Contains(reply, "settings:ticket:review") {
					t.Fatal("missing manual publish")
				}
				click("review")
				if !strings.Contains(reply, "settings:ticket:publish_") {
					t.Fatal(reply)
				}
				click("publish_" + cfg.PanelChannelID)
				if posted != 1 || !strings.Contains(reply, "เปิดรับเรื่องแล้ว") {
					t.Fatal(reply)
				}
			}
			if mode == "publicArchive" {
				channels[cfg.TranscriptChannelID].PermissionOverwrites = nil
				if h.Check(ctx, s, "g").State == "ok" {
					t.Fatal("public transcript room reported ready")
				}
				return
			}
			if mode == "revoked" {
				channels[cfg.PanelChannelID].PermissionOverwrites = []*discordgo.PermissionOverwrite{{ID: "g", Deny: discordgo.PermissionViewChannel}}
				if h.Check(ctx, s, "g").State == "ok" {
					t.Fatal("hidden panel reported ready")
				}
				return
			}
			if h.Check(ctx, s, "g").State != "ok" {
				t.Fatal("not ready after setup")
			}
		})
	}
}
