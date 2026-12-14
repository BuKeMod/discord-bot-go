package utility_ticket

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

type ticketDiscord struct {
	newMessage, edited                      bool
	failRead, failSend, failDelete, blockDM bool
	sends, deletes                          atomic.Int32
	barrier                                 chan struct{}
}

func (d *ticketDiscord) RoundTrip(r *http.Request) (*http.Response, error) {
	response := func(code int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	}
	path := r.URL.Path
	switch {
	case r.Method == "DELETE" && strings.HasSuffix(path, "/channels/c"):
		d.deletes.Add(1)
		if d.failDelete {
			return response(403, "{}")
		}
		return response(200, `{"id":"c"}`)
	case strings.HasSuffix(path, "/channels/c"):
		return response(200, `{"id":"c","guild_id":"g"}`)
	case strings.HasSuffix(path, "/channels/log"):
		return response(200, `{"id":"log","guild_id":"g"}`)
	case strings.HasSuffix(path, "/members/bot"):
		return response(200, `{"roles":[]}`)
	case strings.HasSuffix(path, "/roles"):
		return response(200, `[{"id":"g","permissions":"8"}]`)
	case strings.HasSuffix(path, "/channels/c/messages"):
		if d.edited && d.sends.Load() > 0 {
			return response(200, `[{"id":"21","content":"changed"}]`)
		}
		if d.newMessage && r.URL.Query().Get("limit") == "1" {
			return response(200, `[{"id":"22","content":"one more"}]`)
		}
		if d.failRead {
			return response(403, "{}")
		}
		return response(200, `[{"id":"21","content":"hello"}]`)
	case strings.HasSuffix(path, "/@me/channels"):
		if d.blockDM {
			return response(403, "{}")
		}
		return response(200, `{"id":"dm"}`)
	case r.Method == "POST" && strings.HasSuffix(path, "/messages"):
		d.sends.Add(1)
		if d.barrier != nil {
			<-d.barrier
		}
		if d.failSend {
			return response(403, "{}")
		}
		return response(200, `{"id":"receipt"}`)
	default:
		return nil, fmt.Errorf("unexpected request %s %s", r.Method, path)
	}
}

func ticketFixture(t *testing.T, d *ticketDiscord) (*handler, *discordgo.Session, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bot.db")
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.CreateTicket(t.Context(), "c", "g", "owner", 1, 1); err != nil {
		t.Fatal(err)
	}
	s, err := discordgo.New("Bot test")
	if err != nil {
		t.Fatal(err)
	}
	s.Client = &http.Client{Transport: d}
	h := &handler{Dependencies: feature.Dependencies{Store: store, BotID: "bot", Config: config.Config{GuildID: "g", TicketTranscriptsEnabled: true}}, lifecycle: t.Context()}
	return h, s, path
}

func TestCloseKeepsChannelOnFailure(t *testing.T) {
	t.Run("message arrived during delivery", func(t *testing.T) {
		d := &ticketDiscord{newMessage: true}
		h, s, _ := ticketFixture(t, d)
		err := h.closeTicket(t.Context(), s, closeRequest{"g", "c", "u", "reason"}, false)
		if err == nil || d.deletes.Load() != 0 || d.sends.Load() != 1 {
			t.Fatalf("expected archive without delete: %v", err)
		}
	})
	for name, d := range map[string]*ticketDiscord{"read": {failRead: true}, "send": {failSend: true}, "DM unavailable": {blockDM: true}} {
		t.Run(name, func(t *testing.T) {
			h, s, _ := ticketFixture(t, d)
			if err := h.closeTicket(t.Context(), s, closeRequest{"g", "c", "u", "reason"}, false); err == nil {
				t.Fatal("expected failure")
			}
			ticket, err := h.Store.GetTicket(t.Context(), "c")
			if err != nil || ticket.Status != "open" || d.deletes.Load() != 0 {
				t.Fatalf("unsafe close: %+v %v", ticket, err)
			}
		})
	}
}

func TestRestartResumesAfterSuccessfulArchive(t *testing.T) {
	d := &ticketDiscord{failDelete: true, blockDM: true}
	h, s, path := ticketFixture(t, d)
	if err := h.Store.SetLogChannel(t.Context(), "g", "ticket", "log"); err != nil {
		t.Fatal(err)
	}
	if err := h.closeTicket(t.Context(), s, closeRequest{"g", "c", "u", "reason"}, false); err == nil || d.deletes.Load() != 1 {
		t.Fatalf("expected delete failure, got %v", err)
	}
	if err := h.Store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	h.Store = reopened
	d.failDelete = false
	m := New(h.Dependencies)
	if err := m.Start(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	m.Stop()
	ticket, err := reopened.GetTicket(t.Context(), "c")
	if err != nil || ticket.Status != "closed" || d.sends.Load() != 1 || d.deletes.Load() != 2 {
		t.Fatalf("recovery ticket=%+v err=%v sends=%d deletes=%d", ticket, err, d.sends.Load(), d.deletes.Load())
	}
}

func TestConcurrentCloseOnlyArchivesOnce(t *testing.T) {
	d := &ticketDiscord{barrier: make(chan struct{})}
	h, s, _ := ticketFixture(t, d)
	interaction := &discordgo.Interaction{}
	first := h.queueClose(s, closeRequest{"g", "c", "u", "reason"}, interaction)
	second := h.queueClose(s, closeRequest{"g", "c", "u", "reason"}, interaction)
	close(d.barrier)
	h.workers.Wait()
	if !first || second || d.sends.Load() != 1 || d.deletes.Load() != 1 {
		t.Fatal("duplicate or missing close")
	}
}

func TestEditDuringDeliveryBlocksDeleteAndRecovery(t *testing.T) {
	d := &ticketDiscord{edited: true}
	h, s, _ := ticketFixture(t, d)
	req := closeRequest{"g", "c", "u", "reason"}
	for _, recovery := range []bool{false, true} {
		err := h.closeTicket(t.Context(), s, req, recovery)
		if err == nil || d.deletes.Load() != 0 || d.sends.Load() != 1 {
			t.Fatalf("recovery=%v error=%v", recovery, err)
		}
	}
}

func TestManualRetryUsesCurrentCloserAndReason(t *testing.T) {
	d := &ticketDiscord{failDelete: true}
	h, s, _ := ticketFixture(t, d)
	if err := h.closeTicket(t.Context(), s, closeRequest{"g", "c", "u", "first"}, false); err == nil {
		t.Fatal("expected failed delete")
	}
	if err := h.closeTicket(t.Context(), s, closeRequest{"g", "c", "v", "second"}, false); err == nil {
		t.Fatal("expected failed delete")
	}
	var closer, reason string
	err := h.Store.SQL().QueryRowContext(t.Context(), "SELECT closer,reason FROM ticket_archives WHERE channel_id='c'").Scan(&closer, &reason)
	if err != nil || closer != "v" || reason != "second" || d.sends.Load() != 2 {
		t.Fatalf("closer=%s reason=%s err=%v", closer, reason, err)
	}
}

func TestCloseAccess(t *testing.T) {
	h, s, _ := ticketFixture(t, &ticketDiscord{})
	if err := h.Store.SetTicketConfig(t.Context(), "g", "", "support"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, role string
		perm     int64
		allowed  bool
	}{
		{"owner", "", 0, true}, {"agent", "support", 0, true}, {"admin", "", discordgo.PermissionAdministrator, true}, {"other", "unrelated", discordgo.PermissionViewChannel, false},
	} {
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", ChannelID: "c", Member: &discordgo.Member{User: &discordgo.User{ID: tc.id}, Roles: []string{tc.role}, Permissions: tc.perm}}}
		denial, err := h.checkCloser(t.Context(), i)
		if err != nil || (denial == "") != tc.allowed {
			t.Fatalf("%s: denial=%q err=%v", tc.id, denial, err)
		}
		if !tc.allowed {
			result, err := h.startTicketClose(t.Context(), s, i, "reason")
			h.workers.Wait()
			if err != nil || result != denial {
				t.Fatalf("confirmation bypass: %s %v", result, err)
			}
		}
	}
}

func TestLegacyCheckpointCannotAuthorizeDeletion(t *testing.T) {
	d := &ticketDiscord{failDelete: true}
	h, s, _ := ticketFixture(t, d)
	req := closeRequest{"g", "c", "u", "reason"}
	if err := h.closeTicket(t.Context(), s, req, false); err == nil {
		t.Fatal("expected failed delete")
	}
	if _, err := h.Store.SQL().ExecContext(t.Context(), "UPDATE ticket_archives SET digest='legacy'"); err != nil {
		t.Fatal(err)
	}
	d.failDelete = false
	if err := h.closeTicket(t.Context(), s, req, true); err == nil || d.deletes.Load() != 1 {
		t.Fatalf("unsafe recovery: %v", err)
	}
	if err := h.closeTicket(t.Context(), s, req, false); err != nil || d.sends.Load() != 2 {
		t.Fatalf("manual archive: %v", err)
	}
}

func TestNoArchiveRequiresOptInAndFreshConfirmation(t *testing.T) {
	d := &ticketDiscord{failRead: true}
	h, s, _ := ticketFixture(t, d)
	h.Config.TicketTranscriptsEnabled = false
	ctx := t.Context()
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", ChannelID: "c", Member: &discordgo.Member{User: &discordgo.User{ID: "owner"}}, Type: discordgo.InteractionMessageComponent}}
	if h.deleteWithoutArchive(ctx, s, i) == nil {
		t.Fatal("missing intent authorized deletion")
	}
	if err := h.Store.SetTicketPolicy(ctx, "g", false); err != nil {
		t.Fatal(err)
	}
	if msg, err := h.startTicketClose(ctx, s, i, "old confirmation"); err != nil || !strings.Contains(msg, "นโยบาย") {
		t.Fatal(msg, err)
	}
	if err := h.Store.SetTicketPolicy(ctx, "g", true); err != nil {
		t.Fatal(err)
	}
	if h.deleteWithoutArchive(ctx, s, i) == nil {
		t.Fatal("stale confirmation accepted")
	}
	if err := h.Store.SetTicketPolicy(ctx, "g", false); err != nil {
		t.Fatal(err)
	}
	i.Member.User.ID = "stranger"
	if h.deleteWithoutArchive(ctx, s, i) == nil {
		t.Fatal("stranger deleted ticket")
	}
	i.Member.User.ID = "owner"
	if err := h.deleteWithoutArchive(ctx, s, i); err != nil {
		t.Fatal(err)
	}
	ticket, err := h.Store.GetTicket(ctx, "c")
	if err != nil || ticket.Status != "closed" || d.deletes.Load() != 1 || d.sends.Load() != 0 {
		t.Fatal(ticket, err)
	}
}
