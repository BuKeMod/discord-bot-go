package utility_ticket

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

type ticketDiscord struct {
	newMessage, edited                      bool
	failRead, failSend, failDelete, blockDM bool
	loseArchiveResponse, failArchiveHistory bool
	sends, deletes                          atomic.Int32
	barrier                                 chan struct{}
	archiveACL, changedArchiveACL           string
	ageRestricted                           bool
	archiveChecks                           int
	uploadTargets                           []string
	archiveContent                          string
	archiveNonce                            string
	archiveTimestamp                        string
	roomMissingAfterDelete                  bool
	revokeSupportAfterRead                  bool
	supportRevoked                          bool
	adminRevoked                            bool
	lifecycleBody, lifecycleTarget          string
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
		if d.roomMissingAfterDelete && d.deletes.Load() > 0 {
			return response(404, `{"code":10003}`)
		}
		return response(200, fmt.Sprintf(`{"id":"c","guild_id":"g","nsfw":%t,"permission_overwrites":[{"id":"g","type":0,"deny":"1024"},{"id":"support","type":0,"allow":"66560"}]}`, d.ageRestricted))
	case strings.HasSuffix(path, "/channels/log"):
		acl := d.archiveACL
		if d.archiveChecks > 0 && d.changedArchiveACL != "" {
			acl = d.changedArchiveACL
		}
		d.archiveChecks++
		if acl == "" {
			acl = `[{"id":"g","type":0,"deny":"1024"}]`
		}
		return response(200, `{"id":"log","guild_id":"g","permission_overwrites":`+acl+`}`)
	case r.Method == "POST" && strings.HasSuffix(path, "/channels/log/messages") && !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/"):
		body, _ := io.ReadAll(r.Body)
		d.lifecycleBody, d.lifecycleTarget = string(body), path
		return response(200, `{"id":"lifecycle"}`)
	case strings.HasSuffix(path, "/members/bot"):
		return response(200, `{"roles":["admin-role"]}`)
	case strings.HasSuffix(path, "/members/owner"):
		return response(200, `{"user":{"id":"owner"},"roles":[]}`)
	case strings.HasSuffix(path, "/members/u"), strings.HasSuffix(path, "/members/v"), strings.HasSuffix(path, "/members/admin"):
		user := path[strings.LastIndex(path, "/")+1:]
		if user == "admin" && d.adminRevoked {
			return response(200, `{"user":{"id":"admin"},"roles":[]}`)
		}
		return response(200, fmt.Sprintf(`{"user":{"id":%q},"roles":["admin-role"]}`, user))
	case strings.HasSuffix(path, "/members/agent"):
		if d.supportRevoked {
			return response(200, `{"user":{"id":"agent"},"roles":[]}`)
		}
		return response(200, `{"user":{"id":"agent"},"roles":["support"]}`)
	case strings.HasSuffix(path, "/guilds/g"):
		return response(200, `{"id":"g","owner_id":"guild-owner"}`)
	case strings.HasSuffix(path, "/roles"):
		return response(200, `[{"id":"g","permissions":"0"},{"id":"admin-role","permissions":"8"},{"id":"support","permissions":"0"}]`)
	case strings.HasSuffix(path, "/channels/c/messages"):
		if d.revokeSupportAfterRead {
			d.supportRevoked = true
		}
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
	case tktArchiveHistory(r, path):
		if d.failArchiveHistory {
			return response(503, `{}`)
		}
		if d.archiveContent == "" {
			return response(200, `[]`)
		}
		timestamp := d.archiveTimestamp
		if timestamp == "" {
			timestamp = time.Now().UTC().Format(time.RFC3339)
		}
		return response(200, fmt.Sprintf(`[{"id":"receipt","content":%q,"timestamp":%q,"author":{"id":"bot"},"attachments":[{"filename":"ticket-0001-001.html"}]}]`, d.archiveContent, timestamp))
	case r.Method == "POST" && strings.HasSuffix(path, "/messages"):
		d.uploadTargets = append(d.uploadTargets, path)
		d.sends.Add(1)
		if d.barrier != nil {
			<-d.barrier
		}
		if d.failSend {
			return response(403, "{}")
		}
		_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err == nil && params["boundary"] != "" {
			p, err := multipart.NewReader(r.Body, params["boundary"]).NextPart()
			if err != nil {
				return nil, err
			}
			var data struct {
				Content string
				Nonce   string
				Enforce bool `json:"enforce_nonce"`
			}
			if err := json.NewDecoder(p).Decode(&data); err != nil || !data.Enforce {
				return nil, fmt.Errorf("missing archive nonce: %v", err)
			}
			d.archiveContent, d.archiveNonce = data.Content, data.Nonce
			if d.loseArchiveResponse {
				d.loseArchiveResponse = false
				return nil, errors.New("connection closed after Discord accepted message")
			}
		}
		return response(200, `{"id":"receipt"}`)
	default:
		return nil, fmt.Errorf("unexpected request %s %s", r.Method, path)
	}
}

func tktArchiveHistory(r *http.Request, path string) bool {
	return r.Method == http.MethodGet && strings.HasSuffix(path, "/channels/dm/messages")
}

func TestAgeRestrictedTicketIsNotExported(t *testing.T) {
	d := &ticketDiscord{ageRestricted: true}
	h, s, _ := ticketFixture(t, d)
	err := h.closeTicket(t.Context(), s, closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}, false)
	if err == nil || d.sends.Load() != 0 || d.deletes.Load() != 0 {
		t.Fatalf("expected age-restricted room retained without export: %v", err)
	}
}

func TestTranscriptDeliveryUsesOnlyAuthorizedAudience(t *testing.T) {
	const (
		restricted = `[{"id":"g","type":0,"deny":"1024"},{"id":"support","type":0,"allow":"1024"}]`
		otherRole  = `[{"id":"g","type":0,"deny":"1024"},{"id":"other","type":0,"allow":"1024"}]`
	)
	for _, tc := range []struct {
		name, kind, acl, changed string
		panelTarget              bool
		wantGuildLog, fail       bool
		blockDM                  bool
	}{
		{name: "dedicated support log", kind: "ticket", acl: restricted, wantGuildLog: true, blockDM: true},
		{name: "public ticket destination fails closed", kind: "ticket", acl: `[]`, fail: true},
		{name: "unrelated role destination fails closed", kind: "ticket", acl: otherRole, fail: true},
		{name: "moderation log is not a ticket destination", kind: "mod", acl: restricted},
		{name: "public log and blocked DM keep the room", kind: "ticket", acl: `[]`, fail: true, blockDM: true},
		{name: "audience widens after destination selection", kind: "ticket", acl: restricted, changed: `[]`, fail: true},
		{name: "panel channel cannot receive transcript", kind: "ticket", acl: restricted, panelTarget: true, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &ticketDiscord{archiveACL: tc.acl, changedArchiveACL: tc.changed, blockDM: tc.blockDM}
			h, s, _ := ticketFixture(t, d)
			if err := h.Store.SetTicketConfig(t.Context(), "g", "", "support"); err != nil {
				t.Fatal(err)
			}
			cfg, _ := h.Store.GetTicketConfig(t.Context(), "g")
			cfg.CategoryID, cfg.SupportRoleID = "", "support"
			cfg.ArchivePolicy = "dm"
			if tc.kind == "ticket" {
				cfg.TranscriptChannelID = "log"
				cfg.ArchivePolicy = "channel"
			}
			if tc.panelTarget {
				cfg.PanelChannelID = "log"
			}
			if err := h.Store.SaveTicketConfig(t.Context(), "g", cfg); err != nil {
				t.Fatal(err)
			}
			if err := h.Store.SetLogChannel(t.Context(), "g", tc.kind, "log"); err != nil {
				t.Fatal(err)
			}
			err := h.closeTicket(t.Context(), s, closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}, false)
			if tc.fail {
				if err == nil || d.deletes.Load() != 0 || len(d.uploadTargets) != 0 {
					t.Fatalf("expected retained room without transcript upload: %v, %v", err, d.uploadTargets)
				}
				return
			}
			want := "/channels/dm/messages"
			if tc.wantGuildLog {
				want = "/channels/log/messages"
			}
			if err != nil || len(d.uploadTargets) != 1 || !strings.HasSuffix(d.uploadTargets[0], want) {
				t.Fatalf("expected only %s: %v, %v", want, err, d.uploadTargets)
			}
		})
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
	for _, module := range []string{"tickets", "ticket_transcripts"} {
		if err := store.SetModuleEnabled(t.Context(), "g", module, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SaveTicketConfig(t.Context(), "g", storage.TicketConfig{ArchivePolicy: "dm"}); err != nil {
		t.Fatal(err)
	}
	s, err := discordgo.New("Bot test")
	if err != nil {
		t.Fatal(err)
	}
	s.Client = &http.Client{Transport: d}
	h := &handler{Dependencies: feature.Dependencies{Store: store, BotID: "bot", Config: config.Config{TicketTranscriptsEnabled: true}}, lifecycle: t.Context()}
	return h, s, path
}

func TestTicketLifecycleLogIsMetadataOnlyAndUsesConfiguredLogChannel(t *testing.T) {
	d := &ticketDiscord{}
	h, s, _ := ticketFixture(t, d)
	cfg, err := h.Store.GetTicketConfig(t.Context(), "g")
	if err != nil {
		t.Fatal(err)
	}
	cfg.LogChannelID = "log"
	cfg.TranscriptChannelID = "transcript"
	if err := h.Store.SaveTicketConfig(t.Context(), "g", cfg); err != nil {
		t.Fatal(err)
	}
	h.lifecycleLog(t.Context(), s, "g", "Ticket #0001 opened · channel c")
	if d.lifecycleTarget != "/api/v9/channels/log/messages" {
		t.Fatalf("target = %q", d.lifecycleTarget)
	}
	for _, forbidden := range []string{"transcript", "reason", "hello", "<@", "@everyone"} {
		if strings.Contains(d.lifecycleBody, forbidden) {
			t.Fatalf("lifecycle payload contains %q: %s", forbidden, d.lifecycleBody)
		}
	}
	if !strings.Contains(d.lifecycleBody, "Ticket #0001 opened") {
		t.Fatalf("missing event metadata: %s", d.lifecycleBody)
	}
}

func TestRequiredArchiveWithoutDestinationRetainsTicket(t *testing.T) {
	d := &ticketDiscord{}
	h, s, _ := ticketFixture(t, d)
	cfg := storage.TicketConfig{ArchivePolicy: "channel"}
	if err := h.Store.SaveTicketConfig(t.Context(), "g", cfg); err != nil {
		t.Fatal(err)
	}
	err := h.closeTicket(t.Context(), s, closeRequest{guild: "g", channel: "c", closer: "u", reason: "secret reason"}, false)
	ticket, readErr := h.Store.GetTicket(t.Context(), "c")
	if err == nil || readErr != nil || ticket.Status != "open" || d.deletes.Load() != 0 || len(d.uploadTargets) != 0 {
		t.Fatalf("ticket not retained: ticket=%+v close=%v read=%v", ticket, err, readErr)
	}
}

func TestGuildArchiveDoesNotCopyToOwnerByDefault(t *testing.T) {
	d := &ticketDiscord{archiveACL: `[{"id":"g","type":0,"deny":"1024"},{"id":"support","type":0,"allow":"1024"}]`}
	h, s, _ := ticketFixture(t, d)
	if err := h.Store.SetTicketConfig(t.Context(), "g", "", "support"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := h.Store.GetTicketConfig(t.Context(), "g")
	cfg.SupportRoleID, cfg.TranscriptChannelID, cfg.ArchivePolicy = "support", "log", "channel"
	if err := h.Store.SaveTicketConfig(t.Context(), "g", cfg); err != nil {
		t.Fatal(err)
	}
	if err := h.closeTicket(t.Context(), s, closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}, false); err != nil {
		t.Fatal(err)
	}
	if len(d.uploadTargets) != 1 || !strings.HasSuffix(d.uploadTargets[0], "/channels/log/messages") {
		t.Fatalf("unexpected copy delivery: %v", d.uploadTargets)
	}
}

func TestRestrictedOwnerCopyDoesNotBlockChannelArchive(t *testing.T) {
	d := &ticketDiscord{archiveACL: `[{"id":"g","type":0,"deny":"1024"},{"id":"support","type":0,"allow":"1024"}]`}
	h, s, _ := ticketFixture(t, d)
	if err := h.Store.SetTicketConfig(t.Context(), "g", "", "support"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := h.Store.GetTicketConfig(t.Context(), "g")
	cfg.SupportRoleID, cfg.TranscriptChannelID, cfg.ArchivePolicy, cfg.SendOwnerCopy = "support", "log", "channel", true
	if err := h.Store.SaveTicketConfig(t.Context(), "g", cfg); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.SetGuildModuleRestriction(t.Context(), "owner", "g", storage.TicketArchiveDMRestriction, true); err != nil {
		t.Fatal(err)
	}
	if err := h.closeTicket(t.Context(), s, closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}, false); err != nil {
		t.Fatal(err)
	}
	if len(d.uploadTargets) != 1 || !strings.HasSuffix(d.uploadTargets[0], "/channels/log/messages") {
		t.Fatalf("DM restriction blocked channel delivery or sent a copy: %v", d.uploadTargets)
	}
}

func TestCloseKeepsChannelOnFailure(t *testing.T) {
	t.Run("message arrived during delivery", func(t *testing.T) {
		d := &ticketDiscord{newMessage: true}
		h, s, _ := ticketFixture(t, d)
		err := h.closeTicket(t.Context(), s, closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}, false)
		if err == nil || d.deletes.Load() != 0 || d.sends.Load() != 1 {
			t.Fatalf("expected archive without delete: %v", err)
		}
	})
	for name, d := range map[string]*ticketDiscord{"read": {failRead: true}, "send": {failSend: true}, "DM unavailable": {blockDM: true}} {
		t.Run(name, func(t *testing.T) {
			h, s, _ := ticketFixture(t, d)
			if err := h.closeTicket(t.Context(), s, closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}, false); err == nil {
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
	d := &ticketDiscord{blockDM: true}
	h, s, path := ticketFixture(t, d)
	if err := h.Store.SetLogChannel(t.Context(), "g", "ticket", "log"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := h.Store.GetTicketConfig(t.Context(), "g")
	cfg.TranscriptChannelID, cfg.SupportRoleID, cfg.ArchivePolicy = "log", "support", "channel"
	if err := h.Store.SaveTicketConfig(t.Context(), "g", cfg); err != nil {
		t.Fatal(err)
	}
	blockClosedStatus(t, h)
	if err := h.closeTicket(t.Context(), s, closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}, false); err == nil || d.deletes.Load() != 0 {
		t.Fatalf("expected recording closure to fail with the room retained, got %v", err)
	}
	if _, err := h.Store.SQL().Exec("DROP TRIGGER block_closed_status"); err != nil {
		t.Fatal(err)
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
	m := New(h.Dependencies)
	if err := m.Start(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	m.Stop()
	ticket, err := reopened.GetTicket(t.Context(), "c")
	if err != nil || ticket.Status != "closed" || d.sends.Load() != 1 || d.deletes.Load() != 0 {
		t.Fatalf("recovery ticket=%+v err=%v sends=%d deletes=%d", ticket, err, d.sends.Load(), d.deletes.Load())
	}
}

func TestConcurrentCloseOnlyArchivesOnce(t *testing.T) {
	d := &ticketDiscord{barrier: make(chan struct{})}
	h, s, _ := ticketFixture(t, d)
	interaction := &discordgo.Interaction{}
	first := h.queueClose(s, closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}, interaction)
	second := h.queueClose(s, closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}, interaction)
	close(d.barrier)
	h.workers.Wait()
	if !first || second || d.sends.Load() != 1 || d.deletes.Load() != 0 {
		t.Fatal("duplicate or missing close")
	}
	ticket, err := h.Store.GetTicket(t.Context(), "c")
	if err != nil || ticket == nil || ticket.Status != "closed" {
		t.Fatalf("archived ticket must be closed with its room retained: %+v, %v", ticket, err)
	}
}

func TestEditDuringDeliveryBlocksDeleteAndRecovery(t *testing.T) {
	d := &ticketDiscord{edited: true}
	h, s, _ := ticketFixture(t, d)
	req := closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}
	for _, recovery := range []bool{false, true} {
		err := h.closeTicket(t.Context(), s, req, recovery)
		if err == nil || d.deletes.Load() != 0 || d.sends.Load() != 1 {
			t.Fatalf("recovery=%v error=%v", recovery, err)
		}
	}
}

func TestConflictingArchivePreservesRoomAndBlocksCloseRecoveryAndDelete(t *testing.T) {
	for _, tc := range []struct {
		name        string
		sent, parts int
	}{{"claimed complete after three of five parts", 3, 5}, {"claimed complete without any parts", 0, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			d := &ticketDiscord{}
			h, s, _ := ticketFixture(t, d)
			ctx := t.Context()
			req := closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}
			blockClosedStatus(t, h)
			if err := h.closeTicket(ctx, s, req, false); err == nil || d.sends.Load() != 1 {
				t.Fatalf("fixture should fail after delivering the transcript: %v, sends=%d", err, d.sends.Load())
			}
			if _, err := h.Store.SQL().Exec("DROP TRIGGER block_closed_status"); err != nil {
				t.Fatal(err)
			}
			if _, err := h.Store.SQL().Exec("UPDATE ticket_archives SET sent=?, parts=? WHERE channel_id='c'", tc.sent, tc.parts); err != nil {
				t.Fatal(err)
			}
			for _, recovery := range []bool{true, false} {
				if err := h.closeTicket(ctx, s, req, recovery); err == nil {
					t.Errorf("conflicting archive allowed closure, recovery=%t", recovery)
				}
			}
			stored, err := h.Store.GetTicket(ctx, "c")
			if err != nil || stored.Status != "open" || d.sends.Load() != 1 || d.deletes.Load() != 0 {
				t.Fatalf("conflict changed the ticket or sent more parts: %+v %v, sends=%d deletes=%d", stored, err, d.sends.Load(), d.deletes.Load())
			}
			if err := h.Store.CloseTicket(ctx, "c"); err != nil {
				t.Fatal(err)
			}
			i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", ChannelID: "c", Member: &discordgo.Member{User: &discordgo.User{ID: "admin"}, Permissions: discordgo.PermissionAdministrator}}}
			responseCtx, response := feature.ContextWithResponse(ctx)
			if _, err := h.prepareArchiveDeletion(responseCtx, i); err != nil || len(response.Components) != 0 {
				t.Fatalf("conflicting archive offered deletion: %v", err)
			}
		})
	}
}

func TestArchiveDestinationChangesBlockClosureAndDeletion(t *testing.T) {
	t.Run("during delivery", func(t *testing.T) {
		d := &ticketDiscord{}
		h, s, _ := ticketFixture(t, d)
		transport := s.Client.Transport
		var updated bool
		s.Client.Transport = ticketRT(func(r *http.Request) (int, string) {
			if d.sends.Load() == 1 && !updated {
				updated = true
				if err := h.Store.SetTicketArchivePolicy(t.Context(), "g", "no_archive"); err != nil {
					t.Fatal(err)
				}
			}
			res, err := transport.RoundTrip(r)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			return res.StatusCode, string(body)
		})
		if err := h.closeTicket(t.Context(), s, closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}, false); err == nil {
			t.Fatal("closure used a destination that changed after delivery")
		}
		stored, err := h.Store.GetTicket(t.Context(), "c")
		if err != nil || stored.Status != "open" || d.deletes.Load() != 0 {
			t.Fatalf("ticket was not retained: %+v %v", stored, err)
		}
	})
	t.Run("after separate delete confirmation was offered", func(t *testing.T) {
		d := &ticketDiscord{}
		h, s, _ := ticketFixture(t, d)
		ctx := t.Context()
		if err := h.closeTicket(ctx, s, closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}, false); err != nil {
			t.Fatal(err)
		}
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", ChannelID: "c", Member: &discordgo.Member{User: &discordgo.User{ID: "admin"}, Permissions: discordgo.PermissionAdministrator}}}
		responseCtx, response := feature.ContextWithResponse(ctx)
		if _, err := h.prepareArchiveDeletion(responseCtx, i); err != nil || len(response.Components) != 1 {
			t.Fatalf("missing administrator confirmation: %v", err)
		}
		button := response.Components[0].(discordgo.ActionsRow).Components[0].(discordgo.Button)
		digest := strings.TrimPrefix(button.CustomID, "ticket_delete_archived:")
		if err := h.Store.SetTicketArchivePolicy(ctx, "g", "no_archive"); err != nil {
			t.Fatal(err)
		}
		if err := h.deleteArchivedTicket(ctx, s, i, digest); err == nil || d.deletes.Load() != 0 {
			t.Fatalf("archive confirmation allowed deletion after the destination changed: %v", err)
		}
	})
}

func TestManualRetryUsesCurrentCloserAndReason(t *testing.T) {
	d := &ticketDiscord{}
	h, s, _ := ticketFixture(t, d)
	blockClosedStatus(t, h)
	if err := h.closeTicket(t.Context(), s, closeRequest{guild: "g", channel: "c", closer: "u", reason: "first"}, false); err == nil {
		t.Fatal("expected failure recording closure")
	}
	if err := h.closeTicket(t.Context(), s, closeRequest{guild: "g", channel: "c", closer: "v", reason: "second"}, false); err == nil {
		t.Fatal("expected failure recording closure")
	}
	var closer, reason string
	err := h.Store.SQL().QueryRowContext(t.Context(), "SELECT closer,reason FROM ticket_archives WHERE channel_id='c'").Scan(&closer, &reason)
	if err != nil || closer != "v" || reason != "second" || d.sends.Load() != 2 {
		t.Fatalf("closer=%s reason=%s err=%v", closer, reason, err)
	}
}

func TestRebuildConfirmationIsOneUseAndScoped(t *testing.T) {
	h, _, _ := ticketFixture(t, &ticketDiscord{})
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", ChannelID: "c", Member: &discordgo.Member{User: &discordgo.User{ID: "admin"}, Permissions: discordgo.PermissionAdministrator}}}
	token := h.issueRebuildConfirmation(i, archiveCheckpoint{}, "revision", "latest", "destination")
	wrongActor := *i
	wrongActor.Member = &discordgo.Member{User: &discordgo.User{ID: "other"}, Permissions: discordgo.PermissionAdministrator}
	if err := h.confirmArchiveRebuild(t.Context(), nil, &wrongActor, token); err == nil {
		t.Fatal("confirmation accepted another administrator")
	}
	if err := h.confirmArchiveRebuild(t.Context(), nil, i, token); err == nil {
		t.Fatal("confirmation was reusable after a rejected actor")
	}
	token = h.issueRebuildConfirmation(i, archiveCheckpoint{}, "revision", "latest", "destination")
	value, _ := h.rebuildConfirmations.Load(token)
	pending := value.(rebuildConfirmation)
	pending.expires = time.Now().Add(-time.Second)
	h.rebuildConfirmations.Store(token, pending)
	if err := h.confirmArchiveRebuild(t.Context(), nil, i, token); err == nil {
		t.Fatal("expired confirmation was accepted")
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
		denial, err := h.checkCloser(t.Context(), s, i)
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

func TestSupportNeedsLiveMembershipAndTicketChannelAccess(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		d := &ticketDiscord{revokeSupportAfterRead: revoke}
		h, s, _ := ticketFixture(t, d)
		ctx := t.Context()
		if err := h.Store.SetTicketConfig(ctx, "g", "", "rotated"); err != nil {
			t.Fatal(err)
		}
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", ChannelID: "c",
			Member: &discordgo.Member{User: &discordgo.User{ID: "agent"}, Roles: []string{"rotated"}}}}
		if denial, err := h.checkCloser(ctx, s, i); err != nil || denial == "" {
			t.Fatalf("configured role without access approved: %q, %v", denial, err)
		}
		if err := h.Store.SetTicketConfig(ctx, "g", "", "support"); err != nil {
			t.Fatal(err)
		}
		err := h.closeTicket(ctx, s, closeRequest{guild: "g", channel: "c", closer: "agent", reason: "reason"}, false)
		if revoke {
			if !errors.Is(err, errTicketCloserRevoked) || d.sends.Load() != 0 {
				t.Fatalf("revoked agent reached delivery: %v, %d", err, d.sends.Load())
			}
		} else if err != nil || d.sends.Load() != 1 {
			t.Fatalf("authorized agent could not close: %v, %d", err, d.sends.Load())
		}
	}
}

func TestArchiveConcurrencyHasABound(t *testing.T) {
	h := &handler{}
	first := h.acquireArchiveSlot(t.Context(), false)
	second := h.acquireArchiveSlot(t.Context(), false)
	if first == nil || second == nil || h.acquireArchiveSlot(t.Context(), false) != nil {
		t.Fatal("expected exactly two archive slots")
	}
	first()
	third := h.acquireArchiveSlot(t.Context(), false)
	if third == nil {
		t.Fatal("released slot was not reusable")
	}
	second()
	third()
}

func TestLegacyCheckpointCannotAuthorizeDeletion(t *testing.T) {
	d := &ticketDiscord{}
	h, s, _ := ticketFixture(t, d)
	req := closeRequest{guild: "g", channel: "c", closer: "u", reason: "reason"}
	blockClosedStatus(t, h)
	if err := h.closeTicket(t.Context(), s, req, false); err == nil {
		t.Fatal("expected failure recording closure")
	}
	if _, err := h.Store.SQL().ExecContext(t.Context(), "UPDATE ticket_archives SET digest='legacy'"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Store.SQL().Exec("DROP TRIGGER block_closed_status"); err != nil {
		t.Fatal(err)
	}
	if err := h.closeTicket(t.Context(), s, req, true); err == nil || d.deletes.Load() != 0 {
		t.Fatalf("unsafe recovery: %v", err)
	}
	if err := h.closeTicket(t.Context(), s, req, false); err != nil || d.sends.Load() != 1 {
		t.Fatalf("manual archive: %v", err)
	}
}

func TestLostArchiveReceiptIsRecoveredWithoutUploadingAgain(t *testing.T) {
	d := &ticketDiscord{}
	h, s, _ := ticketFixture(t, d)
	ctx := t.Context()
	if _, err := h.Store.SQL().Exec(`CREATE TRIGGER block_receipt BEFORE UPDATE ON ticket_archive_deliveries BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	req := closeRequest{guild: "g", channel: "c", closer: "owner", reason: "reason"}
	if err := h.closeTicket(ctx, s, req, false); err == nil || d.sends.Load() != 1 || d.archiveNonce == "" {
		t.Fatalf("expected lost upload receipt: %v", err)
	}
	if _, err := h.Store.SQL().Exec(`DROP TRIGGER block_receipt`); err != nil {
		t.Fatal(err)
	}
	if err := h.closeTicket(ctx, s, req, false); err != nil || d.sends.Load() != 1 {
		t.Fatalf("failed to reconcile accepted upload: sends=%d, %v", d.sends.Load(), err)
	}
}

func TestLostDiscordResponseIsReconciledFromDiscordHistory(t *testing.T) {
	d := &ticketDiscord{loseArchiveResponse: true}
	h, s, _ := ticketFixture(t, d)
	req := closeRequest{guild: "g", channel: "c", closer: "owner", reason: "reason"}
	if err := h.closeTicket(t.Context(), s, req, false); err == nil {
		t.Fatal("expected lost HTTP response")
	}
	if err := h.closeTicket(t.Context(), s, req, false); err != nil || d.sends.Load() != 1 {
		t.Fatalf("accepted upload was not reconciled: sends=%d err=%v", d.sends.Load(), err)
	}
}

func TestUnverifiableLostDiscordResponseStopsWithoutRetry(t *testing.T) {
	d := &ticketDiscord{loseArchiveResponse: true, failArchiveHistory: true}
	h, s, _ := ticketFixture(t, d)
	req := closeRequest{guild: "g", channel: "c", closer: "owner", reason: "reason"}
	if err := h.closeTicket(t.Context(), s, req, false); err == nil {
		t.Fatal("expected lost HTTP response")
	}
	if err := h.closeTicket(t.Context(), s, req, false); err == nil || d.sends.Load() != 1 {
		t.Fatalf("unverifiable upload should stop after one attempt: sends=%d err=%v", d.sends.Load(), err)
	}
}

func TestStaleArchiveHistoryDoesNotConfirmLostUpload(t *testing.T) {
	d := &ticketDiscord{loseArchiveResponse: true, archiveTimestamp: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)}
	h, s, _ := ticketFixture(t, d)
	req := closeRequest{guild: "g", channel: "c", closer: "owner", reason: "reason"}
	if err := h.closeTicket(t.Context(), s, req, false); err == nil {
		t.Fatal("expected lost HTTP response")
	}
	if err := h.closeTicket(t.Context(), s, req, false); err != nil || d.sends.Load() != 2 {
		t.Fatalf("stale history was treated as delivery evidence: sends=%d err=%v", d.sends.Load(), err)
	}
}

func TestArchiveCheckpointRequiresMatchingReceiptsForEveryDeliveredPart(t *testing.T) {
	d := &ticketDiscord{}
	h, _, _ := ticketFixture(t, d)
	ctx := t.Context()
	ticket := &storage.TicketInfo{ChannelID: "c"}
	parts := [][]byte{[]byte("part one"), []byte("part two")}
	revision := "v2:" + strings.Repeat("a", 64) + ":partial:" + strings.Repeat("b", 64)

	if ok, err := h.archivePartsReceipted(ctx, ticket, "log", revision, parts, 1); err != nil || ok {
		t.Fatalf("missing receipt accepted: ok=%t err=%v", ok, err)
	}
	key := archiveDeliveryKey(ticket.ChannelID, "log", revision, 0)
	if _, err := h.Store.SQL().ExecContext(ctx, `INSERT INTO ticket_archive_deliveries(channel_id,delivery_key,started_at,message_id) VALUES(?,?,?,?)`, ticket.ChannelID, key, 1, "message-1"); err != nil {
		t.Fatal(err)
	}
	if ok, err := h.archivePartsReceipted(ctx, ticket, "log", revision, parts, 1); err != nil || !ok {
		t.Fatalf("matching receipt rejected: ok=%t err=%v", ok, err)
	}
	if ok, err := h.archivePartsReceipted(ctx, ticket, "different-log", revision, parts, 1); err != nil || ok {
		t.Fatalf("receipt for another destination accepted: ok=%t err=%v", ok, err)
	}
}

func blockClosedStatus(t *testing.T, h *handler) {
	t.Helper()
	if _, err := h.Store.SQL().Exec(`CREATE TRIGGER block_closed_status BEFORE UPDATE ON tickets
		WHEN NEW.status='closed' BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
}

func TestArchivedTicketDeletionRequiresFreshAdminConfirmation(t *testing.T) {
	d := &ticketDiscord{}
	h, s, _ := ticketFixture(t, d)
	ctx := t.Context()
	if err := h.closeTicket(ctx, s, closeRequest{guild: "g", channel: "c", closer: "owner", reason: "reason"}, false); err != nil || d.deletes.Load() != 0 {
		t.Fatalf("close must retain the room: %v", err)
	}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", ChannelID: "c", Member: &discordgo.Member{User: &discordgo.User{ID: "admin"}, Permissions: discordgo.PermissionAdministrator}}}
	responseCtx, response := feature.ContextWithResponse(ctx)
	if _, err := h.prepareArchiveDeletion(responseCtx, i); err != nil || len(response.Components) != 1 {
		t.Fatalf("missing administrator confirmation: %v", err)
	}
	button := response.Components[0].(discordgo.ActionsRow).Components[0].(discordgo.Button)
	digest, ok := strings.CutPrefix(button.CustomID, "ticket_delete_archived:")
	if !ok {
		t.Fatalf("wrong confirmation: %s", button.CustomID)
	}
	i.Member.Permissions = discordgo.PermissionManageChannels
	if err := h.deleteArchivedTicket(ctx, s, i, digest); err == nil {
		t.Fatal("non-admin deleted archive")
	}
	i.Member.Permissions = discordgo.PermissionAdministrator
	i.GuildID = "different"
	if err := h.deleteArchivedTicket(ctx, s, i, digest); err == nil {
		t.Fatal("cross-guild confirmation accepted")
	}
	i.GuildID = "g"
	d.edited = true
	if err := h.deleteArchivedTicket(ctx, s, i, digest); err == nil || d.deletes.Load() != 0 {
		t.Fatalf("modified history must block deletion: %v", err)
	}
	d.edited = false
	if err := h.deleteArchivedTicket(ctx, s, i, "stale"); err == nil || d.deletes.Load() != 0 {
		t.Fatalf("stale confirmation must block deletion: %v", err)
	}
	d.adminRevoked = true
	if err := h.deleteArchivedTicket(ctx, s, i, digest); !errors.Is(err, errTicketCloserRevoked) || d.deletes.Load() != 0 {
		t.Fatalf("an administrator revoked after confirmation must not delete: %v", err)
	}
	d.adminRevoked = false
	if err := h.deleteArchivedTicket(ctx, s, i, digest); err != nil || d.deletes.Load() != 1 {
		t.Fatalf("expected one confirmed deletion: %v", err)
	}
}

func TestNoArchiveRequiresOptInAndFreshConfirmation(t *testing.T) {
	d := &ticketDiscord{failRead: true}
	h, s, _ := ticketFixture(t, d)
	h.Config.TicketTranscriptsEnabled = false
	ctx := t.Context()
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", ChannelID: "c", Member: &discordgo.Member{User: &discordgo.User{ID: "owner"}}, Type: discordgo.InteractionMessageComponent}}
	if h.deleteWithoutArchive(ctx, s, i, h.issueNoArchiveConfirmation(i)) == nil {
		t.Fatal("missing intent authorized deletion")
	}
	if err := h.Store.SetTicketPolicy(ctx, "g", false); err != nil {
		t.Fatal(err)
	}
	i.Type = discordgo.InteractionApplicationCommand
	if msg, err := h.startTicketClose(ctx, s, i, "old confirmation"); err != nil || !strings.Contains(msg, "ห้องนี้") {
		t.Fatal(msg, err)
	}
	stale := h.issueNoArchiveConfirmation(i)
	if err := h.Store.SetTicketPolicy(ctx, "g", true); err != nil {
		t.Fatal(err)
	}
	if h.deleteWithoutArchive(ctx, s, i, stale) == nil {
		t.Fatal("stale confirmation accepted")
	}
	if err := h.Store.SetTicketPolicy(ctx, "g", false); err != nil {
		t.Fatal(err)
	}
	i.Member.User.ID = "stranger"
	token := h.issueNoArchiveConfirmation(i)
	if h.deleteWithoutArchive(ctx, s, i, token) == nil {
		t.Fatal("stranger deleted ticket")
	}
	i.Member.User.ID = "owner"
	if err := h.deleteWithoutArchive(ctx, s, i, h.issueNoArchiveConfirmation(i)); err != nil {
		t.Fatal(err)
	}
	ticket, err := h.Store.GetTicket(ctx, "c")
	if err != nil || ticket.Status != "closed" || d.deletes.Load() != 1 || d.sends.Load() != 0 {
		t.Fatal(ticket, err)
	}
}

func TestStaticNoArchiveConfirmationCannotDelete(t *testing.T) {
	d := &ticketDiscord{}
	h, s, _ := ticketFixture(t, d)
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", ChannelID: "c", Member: &discordgo.Member{User: &discordgo.User{ID: "owner"}}, Type: discordgo.InteractionMessageComponent, Data: discordgo.MessageComponentInteractionData{CustomID: "ticket_close_no_archive"}}}
	handled, err := h.handleComponent(t.Context(), s, i)
	if err != nil || handled || d.deletes.Load() != 0 {
		t.Fatalf("static confirmation had an effect: handled=%t deleted=%d err=%v", handled, d.deletes.Load(), err)
	}
}

func TestNoArchiveDeletionRecoversSQLiteFailureAfterRestart(t *testing.T) {
	d := &ticketDiscord{roomMissingAfterDelete: true}
	h, s, path := ticketFixture(t, d)
	ctx := t.Context()
	if err := h.Store.SetTicketPolicy(ctx, "g", false); err != nil {
		t.Fatal(err)
	}
	blockClosedStatus(t, h)
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", ChannelID: "c", Member: &discordgo.Member{User: &discordgo.User{ID: "owner"}}}}
	if err := h.deleteWithoutArchive(ctx, s, i, h.issueNoArchiveConfirmation(i)); err == nil || d.deletes.Load() != 1 {
		t.Fatalf("expected Discord deletion before SQLite failure: %v", err)
	}
	if _, err := h.Store.SQL().Exec(`DROP TRIGGER block_closed_status`); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h.Store = st
	m := New(h.Dependencies)
	if err := m.Start(ctx, s); err != nil {
		t.Fatal(err)
	}
	m.Stop()
	row, err := st.GetTicket(ctx, "c")
	if err != nil || row.Status != "closed" || d.deletes.Load() != 1 {
		t.Fatalf("startup must reconcile without another DELETE: %+v %v", row, err)
	}
}
