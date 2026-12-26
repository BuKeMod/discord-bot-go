package utility_ticket

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/storage"
)

func TestArchiveConflictNotifiesOnlyVerifiedAdminLog(t *testing.T) {
	for _, tc := range []struct {
		name, overwrites string
		allowed          bool
	}{
		{"verified", `[{"id":"g","type":0,"deny":"1024"}]`, true},
		{"public", `[]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, s, _ := ticketFixture(t, &ticketDiscord{})
			ctx := t.Context()
			if err := h.Store.SetAdminLogConfig(ctx, "g", storage.AdminLogConfig{ChannelID: "admin-log"}); err != nil {
				t.Fatal(err)
			}
			const secret = "fixture-private-reason"
			if _, err := h.Store.SQL().Exec(`INSERT INTO ticket_archives(channel_id,digest,latest_id,destination,closer,reason,sent,parts,archived)
				VALUES ('c',?,'21','dm','u',?,3,5,1)`, "v2:"+strings.Repeat("a", 64), secret); err != nil {
				t.Fatal(err)
			}
			var notice []byte
			transport := s.Client.Transport
			s.Client.Transport = ticketRT(func(r *http.Request) (int, string) {
				switch {
				case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/channels/admin-log"):
					return http.StatusOK, `{"id":"admin-log","guild_id":"g","type":0,"permission_overwrites":` + tc.overwrites + `}`
				case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/channels/admin-log/messages"):
					notice, _ = io.ReadAll(r.Body)
					return http.StatusOK, `{"id":"notice"}`
				}
				res, err := transport.RoundTrip(r)
				if err != nil {
					return http.StatusInternalServerError, `{}`
				}
				defer res.Body.Close()
				body, _ := io.ReadAll(res.Body)
				return res.StatusCode, string(body)
			})
			if !h.queueClose(s, closeRequest{guild: "g", channel: "c", closer: "u", reason: secret}, nil) {
				t.Fatal("could not queue archive recovery")
			}
			h.workers.Wait()
			incident, incidentErr := h.Store.TicketRecoveryIncident(ctx, "c")
			if tc.allowed && (!bytes.Contains(notice, []byte("Ticket #1")) || bytes.Contains(notice, []byte(secret))) {
				t.Fatalf("expected metadata-only notice, got %q", notice)
			}
			if tc.allowed && (incidentErr != nil || incident == nil || incident.MessageID != "notice" || incident.Status != "review" || incident.NotificationPending) {
				t.Fatalf("notice was not durably tracked: %+v, %v", incident, incidentErr)
			}
			if !tc.allowed && len(notice) != 0 {
				t.Fatalf("notice sent to an unverified channel: %q", notice)
			}
			ticket, err := h.Store.GetTicket(ctx, "c")
			if err != nil || ticket.Status != "open" {
				t.Fatalf("conflicted ticket changed state: %+v, %v", ticket, err)
			}
		})
	}
}

func TestOnlyUnknownMessageAllowsVerifiedNoticeReplacement(t *testing.T) {
	for _, tc := range []struct {
		name        string
		code        int
		wantCreates int
	}{{"unknown message", 10008, 1}, {"unknown channel", 10003, 0}, {"forbidden", 50013, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			d := &ticketDiscord{}
			h, s, _ := ticketFixture(t, d)
			ctx := t.Context()
			if err := h.Store.SetAdminLogConfig(ctx, "g", storage.AdminLogConfig{ChannelID: "admin-log"}); err != nil {
				t.Fatal(err)
			}
			if err := h.Store.SaveTicketRecoveryIncident(ctx, storage.TicketRecoveryIncident{ChannelID: "c", Guild: "g", Status: "review", AdminChannelID: "admin-log", MessageID: "notice-old", CreatedAt: 1, UpdatedAt: 1}); err != nil {
				t.Fatal(err)
			}
			creates := 0
			original := s.Client.Transport
			s.Client.Transport = ticketRT(func(r *http.Request) (int, string) {
				if strings.HasSuffix(r.URL.Path, "/channels/admin-log") {
					return 200, `{"id":"admin-log","guild_id":"g","type":0,"permission_overwrites":[{"id":"g","type":0,"deny":"1024"}]}`
				}
				if r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/channels/admin-log/messages/notice-old") {
					return 404, `{"code":` + fmt.Sprint(tc.code) + `}`
				}
				if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/channels/admin-log/messages") {
					creates++
					return 200, `{"id":"notice-new"}`
				}
				res, err := original.RoundTrip(r)
				if err != nil {
					return 500, `{}`
				}
				defer res.Body.Close()
				body, _ := io.ReadAll(res.Body)
				return res.StatusCode, string(body)
			})
			h.adminLog(ctx, s, "g", "c", adminLogRecoveryNeedsReview)
			incident, err := h.Store.TicketRecoveryIncident(ctx, "c")
			if err != nil || incident == nil || creates != tc.wantCreates {
				t.Fatalf("creates=%d incident=%+v err=%v", creates, incident, err)
			}
			if tc.wantCreates == 1 && incident.MessageID != "notice-new" {
				t.Fatalf("replacement message id not saved: %+v", incident)
			}
			if tc.wantCreates == 0 && incident.MessageID != "notice-old" {
				t.Fatalf("unconfirmed deletion changed the tracked message: %+v", incident)
			}
		})
	}
}

func TestStaleAndUnauthorizedRecoveryButtonsCannotOpenReview(t *testing.T) {
	for _, tc := range []struct {
		name, messageID string
		permissions     int64
	}{{"stale message", "old-message", discordgo.PermissionAdministrator}, {"non administrator", "notice", 0}} {
		t.Run(tc.name, func(t *testing.T) {
			h, s, _ := ticketFixture(t, &ticketDiscord{})
			ctx := t.Context()
			if err := h.Store.SetAdminLogConfig(ctx, "g", storage.AdminLogConfig{ChannelID: "admin-log"}); err != nil {
				t.Fatal(err)
			}
			if err := h.Store.SaveTicketRecoveryIncident(ctx, storage.TicketRecoveryIncident{ChannelID: "c", Guild: "g", Status: "review", AdminChannelID: "admin-log", MessageID: "notice", CreatedAt: 1, UpdatedAt: 1}); err != nil {
				t.Fatal(err)
			}
			var responseBody []byte
			s.Client.Transport = ticketRT(func(r *http.Request) (int, string) {
				responseBody, _ = io.ReadAll(r.Body)
				return http.StatusNoContent, ""
			})
			i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "interaction", AppID: "bot", Token: "token", Type: discordgo.InteractionMessageComponent, GuildID: "g", ChannelID: "admin-log", Message: &discordgo.Message{ID: tc.messageID}, Member: &discordgo.Member{User: &discordgo.User{ID: "actor"}, Permissions: tc.permissions}, Data: discordgo.MessageComponentInteractionData{CustomID: "ticket_recovery_review:c"}}}
			handled, err := h.handleComponent(ctx, s, i)
			if err != nil || !handled || !bytes.Contains(responseBody, []byte("Ticket review unavailable")) || bytes.Contains(responseBody, []byte("needs administrator review")) {
				t.Fatalf("review opened for invalid click: handled=%v body=%s err=%v", handled, responseBody, err)
			}
		})
	}
}

func TestStartupKeepsIncompleteClosedRebuildReviewable(t *testing.T) {
	d := &ticketDiscord{}
	h, s, _ := ticketFixture(t, d)
	ctx := t.Context()
	if err := h.Store.SetAdminLogConfig(ctx, "g", storage.AdminLogConfig{ChannelID: "admin-log"}); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.CloseTicket(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.SaveTicketRecoveryIncident(ctx, storage.TicketRecoveryIncident{ChannelID: "c", Guild: "g", Status: "recovering", AdminChannelID: "admin-log", MessageID: "notice", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	updates := 0
	original := s.Client.Transport
	s.Client.Transport = ticketRT(func(r *http.Request) (int, string) {
		if strings.HasSuffix(r.URL.Path, "/channels/admin-log") {
			return 200, `{"id":"admin-log","guild_id":"g","type":0,"permission_overwrites":[{"id":"g","type":0,"deny":"1024"}]}`
		}
		if r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/channels/admin-log/messages/notice") {
			updates++
			return 200, `{"id":"notice"}`
		}
		res, err := original.RoundTrip(r)
		if err != nil {
			return 500, `{}`
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	})
	m := New(h.Dependencies)
	if err := m.Start(ctx, s); err != nil {
		t.Fatal(err)
	}
	m.Stop()
	incident, err := h.Store.TicketRecoveryIncident(ctx, "c")
	if err != nil || incident == nil || incident.Status != "recovering" || incident.NotificationPending || updates != 0 {
		t.Fatalf("incomplete closed rebuild was incorrectly resolved: incident=%+v updates=%d err=%v", incident, updates, err)
	}
}

func TestUnconfiguredIncidentStillWritesSafeSystemLog(t *testing.T) {
	h, s, _ := ticketFixture(t, &ticketDiscord{})
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	h.adminLog(t.Context(), s, "g", "c", adminLogRecoveryNeedsReview)
	if !strings.Contains(output.String(), "ticket_number=1") || !strings.Contains(output.String(), "operation=\"needs administrator review\"") {
		t.Fatalf("missing safe incident system log: %s", output.String())
	}
}

func TestStartupReconcilesAdminLogBeyondFirstUnconfiguredBatch(t *testing.T) {
	d := &ticketDiscord{}
	h, s, _ := ticketFixture(t, d)
	ctx := t.Context()
	for n := 0; n < 27; n++ {
		channel, guild := fmt.Sprintf("old-%02d", n), fmt.Sprintf("unconfigured-%02d", n)
		if err := h.Store.CreateTicket(ctx, channel, guild, "owner", n+2, int64(n+2)); err != nil {
			t.Fatal(err)
		}
		if err := h.Store.SaveTicketRecoveryIncident(ctx, storage.TicketRecoveryIncident{ChannelID: channel, Guild: guild, Status: "review", NotificationPending: true, CreatedAt: int64(n + 1), UpdatedAt: int64(n + 1)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.Store.SetAdminLogConfig(ctx, "g", storage.AdminLogConfig{ChannelID: "admin-log"}); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.SaveTicketRecoveryIncident(ctx, storage.TicketRecoveryIncident{ChannelID: "c", Guild: "g", Status: "review", NotificationPending: true, CreatedAt: 100, UpdatedAt: 100}); err != nil {
		t.Fatal(err)
	}
	var notice []byte
	original := s.Client.Transport
	s.Client.Transport = ticketRT(func(r *http.Request) (int, string) {
		if strings.HasSuffix(r.URL.Path, "/channels/admin-log") {
			return 200, `{"id":"admin-log","guild_id":"g","type":0,"permission_overwrites":[{"id":"g","type":0,"deny":"1024"}]}`
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/channels/admin-log/messages") {
			notice, _ = io.ReadAll(r.Body)
			return 200, `{"id":"notice"}`
		}
		res, err := original.RoundTrip(r)
		if err != nil {
			return 500, `{}`
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	})
	m := New(h.Dependencies)
	if err := m.Start(ctx, s); err != nil {
		t.Fatal(err)
	}
	m.Stop()
	incident, err := h.Store.TicketRecoveryIncident(ctx, "c")
	if err != nil || incident == nil || incident.MessageID != "notice" || incident.NotificationPending || !bytes.Contains(notice, []byte("Ticket #1")) {
		t.Fatalf("later valid notice was starved by earlier unconfigured incidents: incident=%+v notice=%s err=%v", incident, notice, err)
	}
}

func TestUnknownAdminLogCreateOutcomeIsNeverRetried(t *testing.T) {
	d := &ticketDiscord{}
	h, s, _ := ticketFixture(t, d)
	ctx := t.Context()
	if err := h.Store.SetAdminLogConfig(ctx, "g", storage.AdminLogConfig{ChannelID: "admin-log"}); err != nil {
		t.Fatal(err)
	}
	creates := 0
	original := s.Client.Transport
	s.Client.Transport = ticketRT(func(r *http.Request) (int, string) {
		if strings.HasSuffix(r.URL.Path, "/channels/admin-log") {
			return 200, `{"id":"admin-log","guild_id":"g","type":0,"permission_overwrites":[{"id":"g","type":0,"deny":"1024"}]}`
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/channels/admin-log/messages") {
			creates++
			return 503, `{}`
		}
		res, err := original.RoundTrip(r)
		if err != nil {
			return 500, `{}`
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	})
	h.adminLog(ctx, s, "g", "c", adminLogRecoveryNeedsReview)
	m := New(h.Dependencies)
	if err := m.Start(ctx, s); err != nil {
		t.Fatal(err)
	}
	m.Stop()
	h.adminLog(ctx, s, "g", "c", adminLogRecoveryStarted)
	incident, err := h.Store.TicketRecoveryIncident(ctx, "c")
	if err != nil || incident == nil || !incident.CreateUncertain || incident.MessageID != "" || incident.NotificationPending || creates != 1 {
		t.Fatalf("unknown create outcome retried or not persisted: incident=%+v creates=%d err=%v", incident, creates, err)
	}
}

func TestUnknownReplacementOutcomeIsNeverRetried(t *testing.T) {
	h, s, _ := ticketFixture(t, &ticketDiscord{})
	ctx := t.Context()
	if err := h.Store.SetAdminLogConfig(ctx, "g", storage.AdminLogConfig{ChannelID: "admin-log"}); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.SaveTicketRecoveryIncident(ctx, storage.TicketRecoveryIncident{ChannelID: "c", Guild: "g", Status: "review", AdminChannelID: "admin-log", MessageID: "notice-old", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	creates := 0
	original := s.Client.Transport
	s.Client.Transport = ticketRT(func(r *http.Request) (int, string) {
		if strings.HasSuffix(r.URL.Path, "/channels/admin-log") {
			return 200, `{"id":"admin-log","guild_id":"g","type":0,"permission_overwrites":[{"id":"g","type":0,"deny":"1024"}]}`
		}
		if r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/channels/admin-log/messages/notice-old") {
			return 404, `{"code":10008}`
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/channels/admin-log/messages") {
			creates++
			return 503, `{}`
		}
		res, err := original.RoundTrip(r)
		if err != nil {
			return 500, `{}`
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	})
	h.adminLog(ctx, s, "g", "c", adminLogRecoveryNeedsReview)
	h.adminLog(ctx, s, "g", "c", adminLogRecoveryStarted)
	incident, err := h.Store.TicketRecoveryIncident(ctx, "c")
	if err != nil || incident == nil || creates != 1 || incident.MessageID != "" || !incident.CreateUncertain || incident.NotificationPending {
		t.Fatalf("uncertain replacement was retried or not persisted: incident=%+v creates=%d err=%v", incident, creates, err)
	}
}

func TestAdminLogUpdateFailureDoesNotUndoSuccessfulCloseOrRepeatArchive(t *testing.T) {
	d := &ticketDiscord{}
	h, s, _ := ticketFixture(t, d)
	ctx := t.Context()
	if err := h.Store.SetAdminLogConfig(ctx, "g", storage.AdminLogConfig{ChannelID: "admin-log"}); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.SaveTicketRecoveryIncident(ctx, storage.TicketRecoveryIncident{ChannelID: "c", Guild: "g", Status: "review", AdminChannelID: "admin-log", MessageID: "notice", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	original := s.Client.Transport
	s.Client.Transport = ticketRT(func(r *http.Request) (int, string) {
		if strings.HasSuffix(r.URL.Path, "/channels/admin-log") {
			return 200, `{"id":"admin-log","guild_id":"g","type":0,"permission_overwrites":[{"id":"g","type":0,"deny":"1024"}]}`
		}
		if r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/channels/admin-log/messages/notice") {
			return 503, `{}`
		}
		res, err := original.RoundTrip(r)
		if err != nil {
			return 500, `{}`
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	})
	if err := h.closeTicket(ctx, s, closeRequest{guild: "g", channel: "c", closer: "owner", reason: "fixture"}, false); err != nil {
		t.Fatalf("archive/close failed: %v", err)
	}
	ticket, err := h.Store.GetTicket(ctx, "c")
	incident, incidentErr := h.Store.TicketRecoveryIncident(ctx, "c")
	if err != nil || ticket == nil || ticket.Status != "closed" || incidentErr != nil || incident == nil || incident.Status != "resolved" || !incident.NotificationPending || incident.NotificationAttempts != 1 || d.sends.Load() != 1 {
		t.Fatalf("close or pending notice state is wrong: ticket=%+v incident=%+v archive sends=%d err=%v/%v", ticket, incident, d.sends.Load(), err, incidentErr)
	}
	m := New(h.Dependencies)
	if err := m.Start(ctx, s); err != nil {
		t.Fatal(err)
	}
	m.Stop()
	incident, incidentErr = h.Store.TicketRecoveryIncident(ctx, "c")
	if incidentErr != nil || incident.NotificationAttempts != maxAdminLogAttempts || incident.NotificationPending || d.sends.Load() != 1 {
		t.Fatalf("notice retry reran archive work: incident=%+v archive sends=%d err=%v", incident, d.sends.Load(), incidentErr)
	}
	for range 10 {
		m := New(h.Dependencies)
		if err := m.Start(ctx, s); err != nil {
			t.Fatal(err)
		}
		m.Stop()
	}
	incident, incidentErr = h.Store.TicketRecoveryIncident(ctx, "c")
	if incidentErr != nil || incident.NotificationAttempts != maxAdminLogAttempts || incident.NotificationPending || d.sends.Load() != 1 {
		t.Fatalf("notification retry budget was not bounded: incident=%+v archive sends=%d err=%v", incident, d.sends.Load(), incidentErr)
	}
}
