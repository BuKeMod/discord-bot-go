package utility_ticket

import (
	"github.com/bwmarrin/discordgo"
	"io"
	"net/http"
	"personal-discord-bot/internal/storage"
	"strings"
	"testing"
)

func TestArchiveReadinessDistinguishesUnknownSetupAndPermissions(t *testing.T) {
	h, s, _ := ticketFixture(t, &ticketDiscord{})
	ctx := t.Context()
	if err := h.Store.SetTicketPolicy(ctx, "g", true); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ mode, want string }{
		{"missing", "warning"}, {"offline", "Unknown"}, {"channel error", "Unknown"}, {"roles error", "Unknown"}, {"missing attach", "Missing Permissions"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			id := "archive"
			if tc.mode == "missing" {
				id = ""
			}
			if err := h.Store.SaveTicketConfig(ctx, "g", storage.TicketConfig{ArchivePolicy: "channel", TranscriptChannelID: id}); err != nil {
				t.Fatal(err)
			}
			session := s
			if tc.mode == "offline" {
				session = nil
			}
			s.Client = &http.Client{Transport: ticketRT(func(r *http.Request) (int, string) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/channels/archive") && tc.mode != "channel error":
					return 200, `{"id":"archive","guild_id":"g","type":0,"permission_overwrites":[{"id":"g","type":0,"deny":"1024"},{"id":"bot","type":1,"allow":"3072"}]}`
				case strings.HasSuffix(r.URL.Path, "/members/bot"):
					return 200, `{"roles":[]}`
				case strings.HasSuffix(r.URL.Path, "/roles") && tc.mode != "roles error":
					return 200, `[{"id":"g","permissions":"0"}]`
				default:
					return 403, "{}"
				}
			})}
			report := h.Check(ctx, session, "g")
			if report.State != tc.want || report.Detail == "" {
				t.Fatalf("got %+v want %s", report, tc.want)
			}
		})
	}
}

func TestArchiveReadinessReportsOwnerRestrictedMode(t *testing.T) {
	h, _, _ := ticketFixture(t, &ticketDiscord{})
	ctx := t.Context()
	if err := h.Store.SetTicketArchivePolicy(ctx, "g", "dm"); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.SetGuildModuleRestriction(ctx, "owner", "g", storage.TicketArchiveDMRestriction, true); err != nil {
		t.Fatal(err)
	}
	if report := h.Check(ctx, nil, "g"); report.State != "Restricted" || report.Detail == "" {
		t.Fatalf("expected the saved DM policy to be Restricted, got %+v", report)
	}
	if cfg, err := h.Store.GetTicketConfig(ctx, "g"); err != nil || cfg.ArchivePolicy != "dm" {
		t.Fatalf("owner restriction changed the configured policy: %+v, %v", cfg, err)
	}
}

func TestMissingPolicyBlocksConfirmationAndNewRequests(t *testing.T) {
	h, s, _ := ticketFixture(t, &ticketDiscord{})
	if _, err := h.Store.SQL().Exec("UPDATE ticket_config SET archive_policy='unconfigured' WHERE guild='g'"); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.SetModuleEnabled(t.Context(), "g", "ticket_transcripts", false); err != nil {
		t.Fatal(err)
	}
	var reply string
	s.Client = &http.Client{Transport: ticketRT(func(r *http.Request) (int, string) {
		if strings.Contains(r.URL.Path, "/webhooks/") || strings.HasSuffix(r.URL.Path, "/callback") {
			b, _ := io.ReadAll(r.Body)
			reply = string(b)
			return 204, ""
		}
		t.Errorf("unexpected discord action %s", r.URL.Path)
		return 400, "{}"
	})}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "1", Token: "token", GuildID: "g", ChannelID: "c", Type: discordgo.InteractionMessageComponent, Member: &discordgo.Member{User: &discordgo.User{ID: "owner"}}, Data: discordgo.MessageComponentInteractionData{CustomID: "ticket_close"}}}
	h.handleComponent(t.Context(), s, i)
	if strings.Contains(reply, "ticket_close_confirm") || strings.Contains(reply, "/settings") || !strings.Contains(reply, "ผู้ดูแล") {
		t.Errorf("member saw %s", reply)
	}
	i.Member.Permissions = discordgo.PermissionAdministrator
	h.handleComponent(t.Context(), s, i)
	if !strings.Contains(reply, "settings:ticket:start") {
		t.Errorf("missing admin shortcut: %s", reply)
	}
	i.Member.User.ID = "other"
	i.Member.Permissions = 0
	i.Data = discordgo.MessageComponentInteractionData{CustomID: "ticket_create"}
	h.handleComponent(t.Context(), s, i)
	if !strings.Contains(reply, "ยังเปิด") {
		t.Errorf("not blocked: %s", reply)
	}
}

func TestAdminCannotPostBeforeChoosingPolicy(t *testing.T) {
	h, s, _ := ticketFixture(t, &ticketDiscord{})
	if _, err := h.Store.SQL().Exec("UPDATE ticket_config SET archive_policy='unconfigured' WHERE guild='g'"); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.SetModuleEnabled(t.Context(), "g", "ticket_transcripts", false); err != nil {
		t.Fatal(err)
	}
	s.Client = &http.Client{Transport: ticketRT(func(r *http.Request) (int, string) {
		if r.Method != "GET" {
			t.Fatalf("unexpected publish %s", r.URL.Path)
		}
		return 200, `{"id":"p","guild_id":"g","type":0}`
	})}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", ChannelID: "p", Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}, Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: "ticket"}}}
	out, err := h.executeCommand(t.Context(), s, i)
	if err != nil || !strings.Contains(out, "เลือกวิธี") {
		t.Fatal(out, err)
	}
}

func TestClearingPanelDisablesOldButton(t *testing.T) {
	h, s, _ := ticketFixture(t, &ticketDiscord{})
	if err := h.Store.SetTicketPolicy(t.Context(), "g", false); err != nil {
		t.Fatal(err)
	}
	var reply string
	s.Client = &http.Client{Transport: ticketRT(func(r *http.Request) (int, string) {
		if strings.Contains(r.URL.Path, "/webhooks/") || strings.HasSuffix(r.URL.Path, "/callback") {
			b, _ := io.ReadAll(r.Body)
			reply = string(b)
			return 200, "{}"
		}
		t.Errorf("old button still active %s", r.URL.Path)
		return 403, "{}"
	})}
	i := ticketOpenClick()
	i.ChannelID = "old-panel"
	i.Data = discordgo.MessageComponentInteractionData{CustomID: "ticket_create"}
	h.handleComponent(t.Context(), s, i)
	if !strings.Contains(reply, "จุดรับเรื่อง") {
		t.Fatal(reply)
	}
}
