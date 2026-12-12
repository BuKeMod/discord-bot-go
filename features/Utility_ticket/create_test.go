package utility_ticket

import (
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
		h.createTicket(t.Context(), session, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			ID: id, Token: "fixture", GuildID: "g", Member: &discordgo.Member{User: &discordgo.User{ID: "member"}},
		}})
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
