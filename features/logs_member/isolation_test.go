package logs_member

import (
	"github.com/bwmarrin/discordgo"
	"io"
	"net/http"
	"path/filepath"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
	"strings"
	"testing"
)

func TestMemberCacheIsPerGuild(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "g.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.ConfigureGuilds(nil, map[string][]string{"blocked": {"member_logs"}}, map[string]bool{"member_logs": true})
	m := module{Dependencies: feature.Dependencies{Store: st}, snapshots: make(map[memberKey]memberSnapshot)}
	for _, g := range []string{"a", "b", "blocked"} {
		m.onMemberUpdate(nil, &discordgo.GuildMemberUpdate{Member: &discordgo.Member{GuildID: g, User: &discordgo.User{ID: "same"}, Nick: g}})
	}
	if len(m.snapshots) != 2 || m.snapshots[memberKey{"a", "same"}].nick != "a" || m.snapshots[memberKey{"b", "same"}].nick != "b" {
		t.Fatal("cross-guild cache")
	}
}

func TestFirstMemberUpdateUsesSameGuildGatewaySnapshot(t *testing.T) {
	for _, beforeGuild := range []string{"g", "different", ""} {
		t.Run(beforeGuild, func(t *testing.T) {
			st, err := storage.Open(filepath.Join(t.TempDir(), "members.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if err := st.SetModuleEnabled(t.Context(), "g", "member_logs", true); err != nil {
				t.Fatal(err)
			}
			if err := st.SetLogChannel(t.Context(), "g", "member", "log"); err != nil {
				t.Fatal(err)
			}
			s, _ := discordgo.New("Bot test")
			var sent string
			s.Client = &http.Client{Transport: memberLogTransport(func(r *http.Request) (*http.Response, error) {
				b, err := io.ReadAll(r.Body)
				sent = string(b)
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"id":"log"}`))}, err
			})}
			m := New(feature.Dependencies{Store: st, Config: config.Config{MemberLogsEnabled: true}})
			e := &discordgo.GuildMemberUpdate{Member: &discordgo.Member{GuildID: "g", User: &discordgo.User{ID: "user"}, Roles: []string{"new-role"}}}
			if beforeGuild != "" {
				e.BeforeUpdate = &discordgo.Member{GuildID: beforeGuild, User: e.User, Roles: []string{"old-role"}}
			}
			m.MemberUpdate(s, e)
			if beforeGuild == "g" {
				if !strings.Contains(sent, "new-role") || !strings.Contains(sent, "old-role") {
					t.Fatalf("missing change: %s", sent)
				}
			} else if sent != "" {
				t.Fatalf("baseline leaked across guilds: %s", sent)
			}
		})
	}
}

type memberLogTransport func(*http.Request) (*http.Response, error)

func (f memberLogTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
