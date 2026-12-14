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
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

type creationTransport struct {
	calls   atomic.Int32
	started chan struct{}
	release chan struct{}
}

func TestRepostTicketPanelPreservesOmittedSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.db")
	schema, err := os.ReadFile("testdata/v1.0.0.sql")
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.Exec(string(schema) + `
		INSERT INTO ticket_config VALUES ('g','legacy-category','legacy-role',1);
		INSERT INTO tickets VALUES ('old-room','g','old-owner',1,'open',123);
		INSERT INTO guild_modules VALUES ('other','tickets',0);
		INSERT INTO log_channels VALUES ('g','ticket','private-log');`)
	closeErr := legacy.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("seed v1.0.0: %v, close: %v", err, closeErr)
	}
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ctx := t.Context()
	h := handler{Dependencies: feature.Dependencies{Store: store}}
	s, err := discordgo.New("Bot fixture")
	if err != nil {
		t.Fatal(err)
	}
	s.Client = &http.Client{Transport: &creationTransport{}}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		GuildID: "g", ChannelID: "panel-room", Type: discordgo.InteractionApplicationCommand,
	}}
	for _, tc := range []struct {
		options []*discordgo.ApplicationCommandInteractionDataOption
		want    storage.TicketConfig
	}{
		{nil, storage.TicketConfig{Category: "legacy-category", SupportRole: "legacy-role", TicketCounter: 1}},
		{[]*discordgo.ApplicationCommandInteractionDataOption{
			{Name: "category", Type: discordgo.ApplicationCommandOptionChannel, Value: "new-category"},
		}, storage.TicketConfig{Category: "new-category", SupportRole: "legacy-role", TicketCounter: 1}},
	} {
		i.Data = discordgo.ApplicationCommandInteractionData{Options: tc.options}
		if _, err := h.executeCommand(ctx, s, i); err != nil {
			t.Fatal(err)
		}
		if got, err := store.GetTicketConfig(ctx, "g"); err != nil || got != tc.want {
			t.Fatalf("config = %+v, err = %v, want %+v", got, err, tc.want)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if room, err := reopened.GetActiveTicket(ctx, "g", "old-owner"); err != nil || room != "old-room" {
		t.Fatalf("lost open ticket: %q, %v", room, err)
	}
	if log, err := reopened.LogChannel(ctx, "g", "ticket"); err != nil || log != "private-log" {
		t.Fatalf("lost log channel: %q, %v", log, err)
	}
	if enabled, err := reopened.ModuleEnabled(ctx, "other", "tickets"); err != nil || enabled {
		t.Fatalf("changed another guild: enabled=%v, %v", enabled, err)
	}
	if number, err := reopened.NextTicketNumber(ctx, "g"); err != nil || number != 2 {
		t.Fatalf("next ticket number=%d, %v", number, err)
	}
}

func (f *creationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body := "{}"
	if strings.HasSuffix(req.URL.Path, "/guilds/g/channels") {
		if f.calls.Add(1) == 1 {
			close(f.started)
			select {
			case <-f.release:
			case <-time.After(4 * time.Second):
			}
		}
		body = `{"id":"new","guild_id":"g"}`
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestTicketCreationGuard(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "tickets.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h := handler{Dependencies: feature.Dependencies{Store: store, BotID: "bot"}}
	session, _ := discordgo.New("Bot fixture")
	tr := &creationTransport{started: make(chan struct{}), release: make(chan struct{})}
	session.Client = &http.Client{Transport: tr}
	click := func(id string) {
		handled, err := h.handleComponent(t.Context(), session, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			ID: id, Token: "fixture", GuildID: "g", Member: &discordgo.Member{User: &discordgo.User{ID: "member"}},
			Type: discordgo.InteractionMessageComponent,
			Data: discordgo.MessageComponentInteractionData{CustomID: "ticket_create"},
		}})
		if err != nil || !handled {
			t.Errorf("existing ticket_create button handled=%t, err=%v", handled, err)
		}
	}
	if err := store.SetTicketConfig(t.Context(), "g", "", "g"); err != nil {
		t.Fatal(err)
	}
	click("invalid-role")
	if tr.calls.Load() != 0 {
		t.Fatal("created ticket visible to everyone")
	}
	if err := store.SetTicketConfig(t.Context(), "g", "", "support"); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); click("first") }()
	select {
	case <-tr.started:
	case <-time.After(3 * time.Second):
		t.Fatal("missing create request")
	}
	click("second")
	close(tr.release)
	<-done
	if tr.calls.Load() != 1 {
		t.Fatal("duplicate channel created")
	}
	if id, err := store.GetActiveTicket(t.Context(), "g", "member"); id != "new" || err != nil {
		t.Fatal(id, err)
	}
}
