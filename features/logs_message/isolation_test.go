package logs_message

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestMessageContentIntentAloneDoesNotCacheMessages(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "g.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.ConfigureGuilds(nil, map[string][]string{"blocked": {"logs"}}, map[string]bool{"message_logs": false, "ticket_transcripts": true})
	if err := st.SetModuleEnabled(t.Context(), "allowed", "message_logs", true); err != nil {
		t.Fatal(err)
	}
	m := module{Dependencies: feature.Dependencies{Store: st}, cache: newCache(8)}
	s, err := discordgo.New("Bot test")
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range []string{"allowed", "ordinary", "blocked", ""} {
		if g != "" {
			addMessageLogSource(t, s, g, "source-"+g, discordgo.ChannelTypeGuildText, nil)
		}
		m.onMessageCreate(s, &discordgo.MessageCreate{Message: &discordgo.Message{ID: g, GuildID: g, ChannelID: "source-" + g, Author: &discordgo.User{ID: "user"}, Content: "message"}})
		if _, ok := m.cache.Get(g); ok != (g == "allowed") {
			t.Fatalf("unexpected cache for %q", g)
		}
	}
}

func TestMessageLogChecksSourceAudience(t *testing.T) {
	const view = discordgo.PermissionViewChannel
	for _, tc := range []struct {
		name                string
		kind                discordgo.ChannelType
		atCreate, atSend    []*discordgo.PermissionOverwrite
		ticket, unavailable bool
		missingACL          bool
		ageRestricted       bool
		wantLogs            bool
		wantMetadata        bool
	}{
		{name: "public text", wantLogs: true},
		{name: "explicit public channel", atCreate: []*discordgo.PermissionOverwrite{{ID: "g", Allow: view}}, atSend: []*discordgo.PermissionOverwrite{{ID: "g", Allow: view}}, wantLogs: true},
		{name: "private channel", atCreate: []*discordgo.PermissionOverwrite{{ID: "g", Deny: view}}, atSend: []*discordgo.PermissionOverwrite{{ID: "g", Deny: view}}},
		{name: "channel becomes private", atSend: []*discordgo.PermissionOverwrite{{ID: "role", Deny: view}}},
		{name: "private content created before channel becomes public", atCreate: []*discordgo.PermissionOverwrite{{ID: "g", Deny: view}}, wantMetadata: true},
		{name: "private thread", kind: discordgo.ChannelTypeGuildPrivateThread},
		{name: "ticket excluded even if ACL is open", ticket: true},
		{name: "source lookup unavailable", unavailable: true},
		{name: "source response omits ACL", missingACL: true},
		{name: "source is age restricted", ageRestricted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, err := storage.Open(filepath.Join(t.TempDir(), "logs.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if err := st.SetModuleEnabled(t.Context(), "g", "message_logs", true); err != nil {
				t.Fatal(err)
			}
			if err := st.SetLogChannel(t.Context(), "g", "message", "log"); err != nil {
				t.Fatal(err)
			}
			if tc.ticket {
				if err := st.CreateTicket(t.Context(), "source", "g", "author", 1, 1); err != nil {
					t.Fatal(err)
				}
			}
			s, err := discordgo.New("Bot test")
			if err != nil {
				t.Fatal(err)
			}
			addMessageLogSource(t, s, "g", "source", tc.kind, tc.atCreate)
			var payloads []string
			s.Client = &http.Client{Transport: messageLogTransport(func(r *http.Request) (*http.Response, error) {
				var body string
				status := http.StatusOK
				switch {
				case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/channels/log/messages"):
					data, err := io.ReadAll(r.Body)
					if err != nil {
						return nil, err
					}
					payloads = append(payloads, string(data))
					body = `{"id":"log-message"}`
				case strings.HasSuffix(r.URL.Path, "/channels/source"):
					if tc.unavailable {
						status = http.StatusForbidden
						body = `{}`
						break
					}
					overwrites := tc.atSend
					if overwrites == nil && !tc.missingACL {
						overwrites = []*discordgo.PermissionOverwrite{}
					}
					body = messageLogJSON(t, &discordgo.Channel{ID: "source", GuildID: "g", Type: tc.kind, NSFW: tc.ageRestricted, PermissionOverwrites: overwrites})
				case strings.HasSuffix(r.URL.Path, "/channels/log"):
					body = `{"id":"log","guild_id":"g","type":0}`
				case strings.HasSuffix(r.URL.Path, "/roles"):
					body = messageLogJSON(t, []*discordgo.Role{{ID: "g", Permissions: publicMessagePermissions}})
				case strings.HasSuffix(r.URL.Path, "/audit-logs"):
					body = `{}`
				default:
					return nil, fmt.Errorf("unexpected REST request: %s %s", r.Method, r.URL.Path)
				}
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			m := New(feature.Dependencies{Store: st, Config: config.Config{MessageLogsEnabled: true}})
			m.MessageCreate(s, &discordgo.MessageCreate{Message: &discordgo.Message{ID: "msg", GuildID: "g", ChannelID: "source", Author: &discordgo.User{ID: "author"}, Content: "original", Attachments: []*discordgo.MessageAttachment{{Filename: "attachment.txt"}}}})
			m.MessageUpdate(s, &discordgo.MessageUpdate{Message: &discordgo.Message{ID: "msg", GuildID: "g", ChannelID: "source", Content: "edited"}})
			m.MessageDelete(s, &discordgo.MessageDelete{Message: &discordgo.Message{ID: "msg", GuildID: "g", ChannelID: "source"}})
			if tc.wantLogs {
				if len(payloads) != 2 || !strings.Contains(payloads[0], "original") || !strings.Contains(payloads[0], "edited") || !strings.Contains(payloads[1], "attachment.txt") {
					t.Fatalf("expected edit and delete logs, got %v", payloads)
				}
			} else if tc.wantMetadata {
				if len(payloads) != 1 || !strings.Contains(payloads[0], "รหัสข้อความ") || strings.Contains(payloads[0], "original") || strings.Contains(payloads[0], "edited") || strings.Contains(payloads[0], "attachment.txt") {
					t.Fatalf("expected only deletion metadata, got %v", payloads)
				}
			} else if len(payloads) != 0 {
				t.Fatalf("unexpected message log: %v", payloads)
			}
		})
	}
}

const publicMessagePermissions = discordgo.PermissionViewChannel | discordgo.PermissionReadMessageHistory

func addMessageLogSource(t *testing.T, s *discordgo.Session, guild, channel string, kind discordgo.ChannelType, overwrites []*discordgo.PermissionOverwrite) {
	t.Helper()
	if overwrites == nil {
		overwrites = []*discordgo.PermissionOverwrite{}
	}
	if err := s.State.GuildAdd(&discordgo.Guild{ID: guild, Roles: []*discordgo.Role{{ID: guild, Permissions: publicMessagePermissions}}, Channels: []*discordgo.Channel{{ID: channel, GuildID: guild, Type: kind, PermissionOverwrites: overwrites}}}); err != nil {
		t.Fatal(err)
	}
}

type messageLogTransport func(*http.Request) (*http.Response, error)

func (f messageLogTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func messageLogJSON(t *testing.T, value any) string {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
