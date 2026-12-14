package logs_message

import (
	"github.com/bwmarrin/discordgo"
	"path/filepath"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
	"testing"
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
	for _, g := range []string{"allowed", "ordinary", "blocked", ""} {
		m.onMessageCreate(nil, &discordgo.MessageCreate{Message: &discordgo.Message{ID: g, GuildID: g, Author: &discordgo.User{ID: "user"}, Content: "private"}})
		if _, ok := m.cache.Get(g); ok != (g == "allowed") {
			t.Fatalf("unexpected cache for %q", g)
		}
	}
}
