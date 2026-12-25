package utility_ticket

import (
	"database/sql"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

type phase8Transport struct {
	deletes   atomic.Int32
	archived  atomic.Bool
	premature atomic.Bool
}

func (d *phase8Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	body := "{}"
	status := http.StatusOK
	switch {
	case strings.HasSuffix(r.URL.Path, "/guilds/g/channels"):
		body = `{"id":"new-ticket","guild_id":"g"}`
	case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/channels/new-ticket"):
		if !d.archived.Load() {
			d.premature.Store(true)
		}
		d.deletes.Add(1)
		body = `{"id":"new-ticket"}`
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/channels/new-ticket/messages"):
		body = `[{"id":"message-1","content":"hello"}]`
	case strings.HasSuffix(r.URL.Path, "/channels/new-ticket"):
		body = `{"id":"new-ticket","guild_id":"g"}`
	case strings.HasSuffix(r.URL.Path, "/channels/legacy-category"):
		body = `{"id":"legacy-category","type":4,"guild_id":"g"}`
	case strings.HasSuffix(r.URL.Path, "/channels/panel-room"):
		body = `{"id":"panel-room","guild_id":"g","type":0}`
	case strings.HasSuffix(r.URL.Path, "/channels/log"):
		body = `{"id":"log","guild_id":"g","permission_overwrites":[{"id":"g","type":0,"deny":"1024"}]}`
	case strings.HasSuffix(r.URL.Path, "/members/bot"):
		body = `{"roles":[]}`
	case strings.HasSuffix(r.URL.Path, "/members/owner"):
		body = `{"user":{"id":"owner"},"roles":[]}`
	case strings.HasSuffix(r.URL.Path, "/roles"):
		body = `[{"id":"g","permissions":"8"},{"id":"legacy-role"}]`
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/messages"):
		if strings.HasSuffix(r.URL.Path, "/channels/log/messages") {
			data, err := io.ReadAll(r.Body)
			if err == nil && strings.Contains(string(data), ".html") && strings.Contains(string(data), "hello") {
				d.archived.Store(true)
			}
		}
		body = `{"id":"sent-message"}`
	case strings.HasSuffix(r.URL.Path, "/callback") || strings.Contains(r.URL.Path, "/webhooks/"):
		body = `{}`
	default:
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// Regresses the v1.0.0 database upgrade through the real panel, create, and close
// interactions. Reposting a panel must preserve existing configuration and ticket
// history; closing archives the conversation without deleting the channel.
func TestPhase8LegacyTicketPanelOpenClosePreservesPersistedState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	schema, err := os.ReadFile("testdata/v1.0.0.sql")
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.Exec(string(schema) + `
INSERT INTO ticket_config VALUES ('g','legacy-category','legacy-role',7);
INSERT INTO tickets VALUES ('old-ticket','g','old-owner',7,'open',123);
INSERT INTO guild_modules VALUES ('g','tickets',1);
INSERT INTO guild_modules VALUES ('g','ticket_transcripts',1);
INSERT INTO log_channels VALUES ('g','ticket','log');`)
	closeErr := legacy.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("seed legacy DB: %v (close %v)", err, closeErr)
	}
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	d := &phase8Transport{}
	s, err := discordgo.New("Bot fixture")
	if err != nil {
		t.Fatal(err)
	}
	s.Client = &http.Client{Transport: d}
	h := &handler{Dependencies: feature.Dependencies{Store: store, BotID: "bot", Config: config.Config{TicketTranscriptsEnabled: true}}, lifecycle: t.Context()}
	ctx := t.Context()
	panel := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", ChannelID: "panel-room", Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: "action", Type: discordgo.ApplicationCommandOptionString, Value: "panel"}}}}}
	if _, err := h.executeCommand(ctx, s, panel); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetTicketConfig(ctx, "g"); err != nil || got != (storage.TicketConfig{Category: "legacy-category", SupportRole: "legacy-role", CategoryID: "legacy-category", SupportRoleID: "legacy-role", PanelChannelID: "panel-room", TranscriptChannelID: "log", ArchivePolicy: "guild", SendOwnerCopy: true, TicketCounter: 7}) {
		t.Fatalf("panel reset config: %+v, %v", got, err)
	}
	if room, err := store.GetActiveTicket(ctx, "g", "old-owner"); err != nil || room != "old-ticket" {
		t.Fatalf("panel lost old ticket: %q, %v", room, err)
	}

	click := func(id, channel, user, custom string) *discordgo.InteractionCreate {
		return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: id, Token: "fixture", GuildID: "g", ChannelID: channel, Type: discordgo.InteractionMessageComponent, Member: &discordgo.Member{User: &discordgo.User{ID: user}}, Data: discordgo.MessageComponentInteractionData{CustomID: custom}}}
	}
	h.handleComponent(ctx, s, click("open", "panel-room", "owner", "ticket_create"))
	if room, err := store.GetActiveTicket(ctx, "g", "owner"); err != nil || room != "new-ticket" {
		t.Fatalf("ticket did not open: %q, %v", room, err)
	}
	if got, err := store.GetTicketConfig(ctx, "g"); err != nil || got != (storage.TicketConfig{Category: "legacy-category", SupportRole: "legacy-role", CategoryID: "legacy-category", SupportRoleID: "legacy-role", PanelChannelID: "panel-room", TranscriptChannelID: "log", ArchivePolicy: "guild", SendOwnerCopy: true, TicketCounter: 8}) {
		t.Fatalf("open reset legacy config/counter: %+v, %v", got, err)
	}
	if _, err := h.handleComponent(ctx, s, click("review", "new-ticket", "owner", "ticket_close")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.handleComponent(ctx, s, click("cancel", "new-ticket", "owner", "ticket_close_cancel")); err != nil {
		t.Fatal(err)
	}
	if room, err := store.GetActiveTicket(ctx, "g", "owner"); err != nil || room != "new-ticket" || d.archived.Load() || d.deletes.Load() != 0 {
		t.Fatal("cancel changed ticket", room, err)
	}
	if _, err := h.handleComponent(ctx, s, click("again", "new-ticket", "owner", "ticket_close")); err != nil {
		t.Fatal(err)
	}
	h.handleComponent(ctx, s, click("close", "new-ticket", "owner", "ticket_close_confirm"))
	h.workers.Wait()
	if d.deletes.Load() != 0 || !d.archived.Load() {
		t.Fatalf("close must archive and retain the room: deletes=%d archived=%t", d.deletes.Load(), d.archived.Load())
	}
	if room, err := store.GetActiveTicket(ctx, "g", "owner"); err != nil || room != "" {
		t.Fatalf("closed ticket still active: %q, %v", room, err)
	}
	if room, err := store.GetActiveTicket(ctx, "g", "old-owner"); err != nil || room != "old-ticket" {
		t.Fatalf("closing new ticket changed old ticket: %q, %v", room, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if got, err := reopened.GetTicket(ctx, "new-ticket"); err != nil || got == nil || got.Status != "closed" {
		t.Fatalf("persisted close state: %+v, %v", got, err)
	}
	if got, err := reopened.GetTicket(ctx, "old-ticket"); err != nil || got == nil || got.Status != "open" {
		t.Fatalf("legacy ticket changed: %+v, %v", got, err)
	}
	if cfg, err := reopened.GetTicketConfig(ctx, "g"); err != nil || cfg != (storage.TicketConfig{Category: "legacy-category", SupportRole: "legacy-role", CategoryID: "legacy-category", SupportRoleID: "legacy-role", PanelChannelID: "panel-room", TranscriptChannelID: "log", ArchivePolicy: "guild", SendOwnerCopy: true, TicketCounter: 8}) {
		t.Fatalf("persisted config: %+v, %v", cfg, err)
	}
}
