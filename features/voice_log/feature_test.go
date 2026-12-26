package voice_log_test

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/features/voice_log"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestVoiceLogUsesOnlyCurrentGuildSession(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "voice.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, guild := range []string{"a", "b"} {
		if err := store.SetLogChannel(t.Context(), guild, "voice", "log-"+guild); err != nil {
			t.Fatal(err)
		}
	}
	s, err := discordgo.New("Bot test")
	if err != nil {
		t.Fatal(err)
	}
	var path, payload string
	s.Client = &http.Client{Transport: voiceTransport(func(r *http.Request) (*http.Response, error) {
		data, err := io.ReadAll(r.Body)
		path, payload = r.URL.Path, string(data)
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"id":"msg"}`))}, err
	})}
	m := voice_log.New(feature.Dependencies{Store: store})
	update := func(guild, channel string, before *discordgo.VoiceState, want, forbidden string) {
		t.Helper()
		path, payload = "", ""
		m.VoiceStateUpdate(s, &discordgo.VoiceStateUpdate{VoiceState: &discordgo.VoiceState{GuildID: guild, UserID: "user", ChannelID: channel}, BeforeUpdate: before})
		if !strings.HasSuffix(path, fmt.Sprintf("/channels/log-%s/messages", guild)) || !strings.Contains(payload, want) || strings.Contains(payload, forbidden) {
			t.Fatalf("guild %s: path = %q, payload = %s", guild, path, payload)
		}
	}
	update("a", "room-a", nil, "room-a", "room-b")
	update("b", "room-b", &discordgo.VoiceState{GuildID: "a", UserID: "user", ChannelID: "room-a"}, "room-b", "room-a")
	update("a", "", nil, "room-a", "room-b")
	update("b", "", nil, "room-b", "room-a")
	update("a", "previous-a", nil, "previous-a", "room-b")
	if m.GroupDisabled == nil {
		t.Fatal("logs disable must clear tracked sessions")
	}
	m.GroupDisabled("a")
	update("a", "current-a", nil, "current-a", "previous-a")
	update("a", "", nil, "current-a", "previous-a")
	update("b", "", &discordgo.VoiceState{GuildID: "b", UserID: "user", ChannelID: "gateway-b"}, "gateway-b", "current-a")
}

type voiceTransport func(*http.Request) (*http.Response, error)

func (f voiceTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
