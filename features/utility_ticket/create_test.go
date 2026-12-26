package utility_ticket

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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
	seed, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = seed.SQL().Exec(`
		INSERT INTO ticket_config(guild,category,support_role,ticket_counter,transcript_channel_id,archive_policy,send_owner_copy)
 VALUES ('g','legacy-category','legacy-role',1,'private-log','guild',1);
		INSERT INTO tickets VALUES ('old-room','g','old-owner',1,'open',123);
		INSERT INTO guild_modules VALUES ('other','tickets',0);
		INSERT INTO log_channels VALUES ('g','ticket','private-log');`)
	closeErr := seed.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("seed baseline: %v, close: %v", err, closeErr)
	}
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ctx := t.Context()
	if err := store.SetModuleEnabled(ctx, "g", "ticket_transcripts", true); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTicketArchivePolicy(ctx, "g", "channel"); err != nil {
		t.Fatal(err)
	}
	h := handler{Dependencies: feature.Dependencies{Store: store, BotID: "bot"}}
	h.Config.TicketTranscriptsEnabled = true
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
		{nil, storage.TicketConfig{Category: "legacy-category", SupportRole: "legacy-role", CategoryID: "legacy-category", SupportRoleID: "legacy-role", PanelChannelID: "panel-room", TranscriptChannelID: "private-log", ArchivePolicy: "channel", SendOwnerCopy: true, TicketCounter: 1}},
		{[]*discordgo.ApplicationCommandInteractionDataOption{
			{Name: "category", Type: discordgo.ApplicationCommandOptionChannel, Value: "new-category"},
		}, storage.TicketConfig{Category: "new-category", SupportRole: "legacy-role", CategoryID: "new-category", SupportRoleID: "legacy-role", PanelChannelID: "panel-room", TranscriptChannelID: "private-log", ArchivePolicy: "channel", SendOwnerCopy: true, TicketCounter: 1}},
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
	if strings.HasSuffix(req.URL.Path, "/channels/private-log") {
		body = `{"id":"private-log","guild_id":"g","permission_overwrites":[{"id":"g","type":0,"deny":"1024"}]}`
	}
	if strings.HasSuffix(req.URL.Path, "/roles") {
		body = `[{"id":"g","permissions":"8"},{"id":"support"},{"id":"legacy-role"}]`
	}
	if strings.HasSuffix(req.URL.Path, "-category") {
		body = `{"id":"` + req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:] + `","guild_id":"g","type":4}`
	}
	if strings.HasSuffix(req.URL.Path, "/channels/panel-room") {
		body = `{"id":"panel-room","guild_id":"g","type":0}`
	}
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
	if err := store.UpdateTicketConfigField(t.Context(), "g", "panel_channel_id", "panel-room"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTicketPolicy(t.Context(), "g", false); err != nil {
		t.Fatal(err)
	}
	h := handler{Dependencies: feature.Dependencies{Store: store, BotID: "bot"}}
	session, _ := discordgo.New("Bot fixture")
	tr := &creationTransport{started: make(chan struct{}), release: make(chan struct{})}
	session.Client = &http.Client{Transport: tr}
	click := func(id string) {
		handled, err := h.handleComponent(t.Context(), session, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			ID: id, Token: "fixture", GuildID: "g", ChannelID: "panel-room", Member: &discordgo.Member{User: &discordgo.User{ID: "member"}},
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

func TestTicketReusesRoomAfterDBAndWelcomeFailures(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "ticket.db")
	st, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { st.Close() }()
	if _, err := st.SQL().Exec(`CREATE TRIGGER stop_ticket_record BEFORE INSERT ON tickets BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	s, _ := discordgo.New("Bot test")
	var topic string
	var creates, welcomes int
	s.Client = &http.Client{Transport: ticketOpenTransport(func(r *http.Request) (*http.Response, error) {
		status, body := 200, `{}`
		switch {
		case strings.HasSuffix(r.URL.Path, "/guilds/g/channels") && r.Method == http.MethodPost:
			creates++
			var data discordgo.GuildChannelCreateData
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
				return nil, err
			}
			topic = data.Topic
			body = `{"id":"room","guild_id":"g","type":0}`
		case strings.HasSuffix(r.URL.Path, "/guilds/g/channels") && r.Method == http.MethodGet:
			body = fmt.Sprintf(`[{"id":"room","guild_id":"g","type":0,"topic":%q}]`, topic)
		case strings.HasSuffix(r.URL.Path, "/channels/panel-room"):
			body = `{"id":"panel-room","guild_id":"g","type":0}`
		case strings.HasSuffix(r.URL.Path, "/channels/room"):
			body = `{"id":"room","guild_id":"g","type":0}`
		case strings.HasSuffix(r.URL.Path, "/channels/room/messages") && r.Method == http.MethodPost:
			welcomes++
			if welcomes == 1 {
				status = http.StatusForbidden
			} else {
				body = `{"id":"welcome"}`
			}
		case strings.HasSuffix(r.URL.Path, "/channels/room/messages"):
			body = `[]`
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	press := func() {
		if err := st.UpdateTicketConfigField(t.Context(), "g", "panel_channel_id", "panel-room"); err != nil {
			t.Fatal(err)
		}
		if err := st.SetTicketPolicy(t.Context(), "g", false); err != nil {
			t.Fatal(err)
		}
		h := handler{Dependencies: feature.Dependencies{Store: st, BotID: "bot"}}
		h.createTicket(ctx, s, ticketOpenClick())
	}
	press()
	if creates != 1 || welcomes != 0 {
		t.Fatalf("unexpected initial work: %d/%d", creates, welcomes)
	}
	if _, err := st.SQL().Exec(`DROP TRIGGER stop_ticket_record`); err != nil {
		t.Fatal(err)
	}
	st.Close()
	st, err = storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	press()
	press()
	press()
	id, err := st.GetActiveTicket(ctx, "g", "member")
	if err != nil || id != "room" || creates != 1 || welcomes != 2 {
		t.Fatalf("room=%q creates=%d welcomes=%d: %v", id, creates, welcomes, err)
	}
}

func TestOpenReconcilesOnlyConfirmedLostRooms(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			ctx := t.Context()
			st, err := storage.Open(filepath.Join(t.TempDir(), "ticket.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if err := st.CreateTicket(ctx, "missing", "g", "member", 77, 100); err != nil {
				t.Fatal(err)
			}
			s, _ := discordgo.New("Bot test")
			creates := 0
			s.Client = &http.Client{Transport: ticketOpenTransport(func(r *http.Request) (*http.Response, error) {
				code, body := 200, `{"id":"done"}`
				switch {
				case strings.HasSuffix(r.URL.Path, "/channels/missing"):
					code, body = status, `{"code":10003}`
				case strings.HasSuffix(r.URL.Path, "/guilds/g/channels"):
					creates++
					body = `{"id":"replacement","guild_id":"g","type":0}`
				}
				return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			if err := st.UpdateTicketConfigField(t.Context(), "g", "panel_channel_id", "panel-room"); err != nil {
				t.Fatal(err)
			}
			if err := st.SetTicketPolicy(t.Context(), "g", false); err != nil {
				t.Fatal(err)
			}
			h := handler{Dependencies: feature.Dependencies{Store: st, BotID: "bot"}}
			h.createTicket(ctx, s, ticketOpenClick())
			old, err := st.GetTicket(ctx, "missing")
			if err != nil || (old.Status == "closed") != (status == http.StatusNotFound) || (creates == 1) != (status == http.StatusNotFound) {
				t.Fatalf("old ticket=%+v creates=%d %v", old, creates, err)
			}
		})
	}
}

func TestClosingTicketReleasesUnfinishedWelcomeRecovery(t *testing.T) {
	ctx := t.Context()
	st, err := storage.Open(filepath.Join(t.TempDir(), "opening.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h := handler{Dependencies: feature.Dependencies{Store: st}}
	opening, err := h.reserveTicketOpening(ctx, "g", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTicket(ctx, "room", "g", "owner", opening.number, opening.created); err != nil {
		t.Fatal(err)
	}
	if err := h.markClosed(ctx, "room"); err != nil {
		t.Fatal(err)
	}
	next, err := h.reserveTicketOpening(ctx, "g", "owner")
	if err != nil || next.number <= opening.number {
		t.Fatalf("closed room blocked next ticket opening: %+v %v", next, err)
	}
}

func ticketOpenClick() *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "open", Token: "fixture", GuildID: "g", ChannelID: "panel-room", Type: discordgo.InteractionMessageComponent, Member: &discordgo.Member{User: &discordgo.User{ID: "member"}}}}
}

type ticketOpenTransport func(*http.Request) (*http.Response, error)

func (f ticketOpenTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(r.URL.Path, "/roles") {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`[{"id":"g","permissions":"8"}]`))}, nil
	}
	return f(r)
}
