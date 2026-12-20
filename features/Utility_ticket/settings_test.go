package utility_ticket

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestTicketSettingsHealthReportsMissingRequiredSetup(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h := &handler{Dependencies: feature.Dependencies{Store: st}}
	report := h.Check(context.Background(), nil, "guild")
	if report.State != "warning" || report.Detail == "" {
		t.Fatalf("health report=%#v; want missing setup warning", report)
	}
}

type ticketRT func(*http.Request) (int, string)

func (f ticketRT) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body := f(r)
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}
func TestTicketSettingsRenderWithinDiscordRowLimit(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "render.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var body string
	s, _ := discordgo.New("Bot token")
	s.Client = &http.Client{Transport: ticketRT(func(r *http.Request) (int, string) {
		payload, _ := io.ReadAll(r.Body)
		body = string(payload)
		return http.StatusNoContent, ""
	})}
	h := &handler{Dependencies: feature.Dependencies{Store: st}}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", AppID: "a", Token: "t", GuildID: "g", Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}}}
	if err := h.Render(context.Background(), s, i); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "unset") || strings.Contains(body, "Archive archive") || !strings.Contains(body, "ยังไม่ได้เลือกวิธีปิด") || !strings.Contains(body, "setup_home") {
		t.Fatalf("ambiguous defaults: %s", body)
	}
	if strings.Count(body, "custom_id") < 5 {
		t.Fatalf("expected setup selectors in response: %s", body)
	}
	if strings.Contains(body, "settings:ticket:role") {
		t.Fatalf("role selector must be on separate policy page: %s", body)
	}
}
