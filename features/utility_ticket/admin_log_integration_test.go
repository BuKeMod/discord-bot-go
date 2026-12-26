package utility_ticket

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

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
			if tc.allowed && (!bytes.Contains(notice, []byte("Ticket #1")) || bytes.Contains(notice, []byte(secret))) {
				t.Fatalf("expected metadata-only notice, got %q", notice)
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
