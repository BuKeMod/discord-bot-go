package mod_actions

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestWarnListPaginatesByGuildAndStableOrder(t *testing.T) {
	s, err := storage.Open(filepath.Join(t.TempDir(), "warn.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for n := range 7 {
		if err := s.AddWarn(t.Context(), fmt.Sprintf("warn-%d", n), "g", "target", "moderator", strings.Repeat("🙂", 500), 100); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddWarn(t.Context(), "other-guild", "other", "target", "moderator", "other", 100); err != nil {
		t.Fatal(err)
	}
	h := handler{feature.Dependencies{Store: s}}
	listing := func(page float64) string {
		i := warnInteraction("list", &discordgo.ApplicationCommandInteractionDataOption{Name: "page", Type: discordgo.ApplicationCommandOptionInteger, Value: page})
		msg, err := h.warn(t.Context(), nil, i)
		if err != nil || len(utf16.Encode([]rune(msg))) > 4096 || strings.Contains(msg, "other-guild") {
			t.Fatalf("invalid warn response: %d, %v", len(msg), err)
		}
		return msg
	}
	first, second := listing(1), listing(2)
	if !strings.Contains(first, "warn-6") || strings.Contains(first, "warn-0") || !strings.Contains(second, "warn-3") || strings.Contains(second, "warn-6") {
		t.Fatal("warnings did not paginate in stable order")
	}
}

func TestWarnPersistsWithModerationLogsDisabled(t *testing.T) {
	for _, state := range []string{"on", "disabled", "owner denied"} {
		t.Run(state, func(t *testing.T) {
			s, err := storage.Open(filepath.Join(t.TempDir(), "warn.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if state == "owner denied" {
				s.ConfigureGuilds(nil, map[string][]string{"g": {"logs"}}, nil)
			}
			if state == "disabled" {
				if err := s.SetModuleEnabled(t.Context(), "g", "logs", false); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.SetLogChannel(t.Context(), "g", "mod", "log"); err != nil {
				t.Fatal(err)
			}
			session, _ := discordgo.New("Bot test")
			posts := 0
			session.Client = &http.Client{Transport: moderationLogTransport(func(r *http.Request) (*http.Response, error) {
				posts++
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"id":"message"}`))}, nil
			})}
			h := handler{feature.Dependencies{Store: s}}
			if _, err := h.warn(t.Context(), session, warnInteraction("add")); err != nil {
				t.Fatal(err)
			}
			var n int
			if err := s.SQL().QueryRow(`SELECT COUNT(*) FROM warns WHERE guild='g'`).Scan(&n); err != nil || n != 1 {
				t.Fatal(n, err)
			}
			if (posts == 1) != (state == "on") {
				t.Fatalf("unexpected moderation log posts: %d", posts)
			}
		})
	}
}

func warnInteraction(action string, options ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Type: discordgo.InteractionApplicationCommand, GuildID: "g", Member: &discordgo.Member{User: &discordgo.User{ID: "moderator"}}, Data: discordgo.ApplicationCommandInteractionData{Name: "warn", Options: append([]*discordgo.ApplicationCommandInteractionDataOption{
		{Name: "action", Type: discordgo.ApplicationCommandOptionString, Value: action},
		{Name: "user", Type: discordgo.ApplicationCommandOptionUser, Value: "target"},
	}, options...)}}}
}

type moderationLogTransport func(*http.Request) (*http.Response, error)

func (f moderationLogTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
