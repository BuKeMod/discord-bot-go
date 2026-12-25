package voice_activity

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/storage"
)

func TestPhase8ReopenedVoiceTotalsContinueThroughEventsWithoutDuplicationOrGuildLeak(t *testing.T) {
	path := filepath.Join(t.TempDir(), "voice-v1.db")
	oldStore, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	oldModule := &module{Dependencies: structDependencies(oldStore)}
	if err := oldModule.migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Seed the schema and totals written by v1.0.0 before reopening as the new version.
	for _, row := range []struct {
		guild string
		user  string
		total int64
	}{
		{guild: "guild-a", user: "shared-user", total: 120},
		{guild: "guild-b", user: "shared-user", total: 900},
	} {
		if _, err := oldStore.SQL().Exec(`INSERT INTO voice_activity (guild,user,total_seconds,last_active) VALUES (?,?,?,?)`, row.guild, row.user, row.total, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := oldStore.Close(); err != nil {
		t.Fatal(err)
	}

	newStore, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer newStore.Close()
	upgraded := &module{
		Dependencies: structDependencies(newStore),
		active:       make(map[string]activeUser),
		pending:      make(map[string]pendingDuration),
	}
	if err := upgraded.migrate(t.Context()); err != nil {
		t.Fatal(err)
	}

	// Rejoin after process restart, then leave through the actual event handler.
	join := &discordgo.VoiceStateUpdate{VoiceState: &discordgo.VoiceState{GuildID: "guild-a", UserID: "shared-user", ChannelID: "voice"}}
	upgraded.onVoiceStateUpdate(nil, join)
	active := upgraded.active["guild-a:shared-user"]
	if active.joinedAt.IsZero() {
		t.Fatal("join event did not start a voice interval")
	}
	active.joinedAt = time.Now().Add(-12 * time.Second)
	upgraded.active["guild-a:shared-user"] = active

	leave := &discordgo.VoiceStateUpdate{VoiceState: &discordgo.VoiceState{GuildID: "guild-a", UserID: "shared-user"}}
	upgraded.onVoiceStateUpdate(nil, leave)
	afterLeave := storedSeconds(t, newStore, "guild-a", "shared-user")
	if afterLeave < 132 || afterLeave > 134 {
		t.Fatalf("guild-a total after resumed interval = %d, want 132–134", afterLeave)
	}
	if got := storedSeconds(t, newStore, "guild-b", "shared-user"); got != 900 {
		t.Fatalf("guild-b total changed after guild-a event = %d, want 900", got)
	}

	// A duplicate leave event must not add the already closed interval again.
	upgraded.onVoiceStateUpdate(nil, leave)
	if got := storedSeconds(t, newStore, "guild-a", "shared-user"); got != afterLeave {
		t.Fatalf("guild-a total after duplicate leave = %d, want unchanged at %d", got, afterLeave)
	}
	if got := storedSeconds(t, newStore, "guild-b", "shared-user"); got != 900 {
		t.Fatalf("guild-b total after duplicate leave = %d, want 900", got)
	}
}
