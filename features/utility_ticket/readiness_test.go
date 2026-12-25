package utility_ticket

import (
	"github.com/bwmarrin/discordgo"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestMissingPolicyBlocksConfirmationAndNewRequests(t *testing.T) {
	h, s, _ := ticketFixture(t, &ticketDiscord{})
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
