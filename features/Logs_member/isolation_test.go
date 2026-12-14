package logs_member

import (
	"github.com/bwmarrin/discordgo"
	"path/filepath"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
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
