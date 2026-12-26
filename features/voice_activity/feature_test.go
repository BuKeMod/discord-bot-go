package voice_activity

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestVoiceTotalsSurviveOpeningExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.db")
	initial, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := initial.SQL().Exec("INSERT INTO voice_activity VALUES ('g','u',120,123)"); err != nil {
		t.Fatal(err)
	}
	if err := initial.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	upgraded := &module{Dependencies: structDependencies(reopened), pending: make(map[string]pendingDuration)}
	if err := upgraded.saveDuration("g", "u", 30, 456); err != nil {
		t.Fatal(err)
	}
	if got := storedSeconds(t, reopened, "g", "u"); got != 150 {
		t.Fatalf("voice totals after restart = %d, want 150", got)
	}
}

func voiceModule(t *testing.T) (*module, *storage.Store) {
	t.Helper()
	s, err := storage.Open(filepath.Join(t.TempDir(), "voice.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	m := &module{Dependencies: structDependencies(s), active: make(map[string]activeUser), pending: make(map[string]pendingDuration)}
	return m, s
}

// Keep test construction explicit without depending on the production New()'s
// command registrations.
func structDependencies(s *storage.Store) feature.Dependencies {
	return feature.Dependencies{Store: s}
}

func storedSeconds(t *testing.T, s *storage.Store, guild, user string) int64 {
	t.Helper()
	var seconds int64
	if err := s.SQL().QueryRow("SELECT total_seconds FROM voice_activity WHERE guild=? AND user=?", guild, user).Scan(&seconds); err != nil {
		t.Fatal(err)
	}
	return seconds
}

func TestFailedWriteRetriesAndPersistsDurationOnce(t *testing.T) {
	m, s := voiceModule(t)
	if _, err := s.SQL().Exec(`CREATE TRIGGER reject_voice BEFORE INSERT ON voice_activity BEGIN SELECT RAISE(ABORT, 'temporary failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := m.saveDuration("g", "u", 17, 100); err == nil {
		t.Fatal("expected failed write")
	}
	if got := len(m.pending); got != 1 {
		t.Fatalf("pending durations = %d, want 1", got)
	}
	if _, err := s.SQL().Exec(`DROP TRIGGER reject_voice`); err != nil {
		t.Fatal(err)
	}
	m.retryPending()
	m.retryPending()
	if got := storedSeconds(t, s, "g", "u"); got != 17 {
		t.Fatalf("stored seconds = %d, want 17", got)
	}
	if got := len(m.pending); got != 0 {
		t.Fatalf("pending durations after retry = %d, want 0", got)
	}
}

func TestVoiceMoveSavesPreviousChannelInterval(t *testing.T) {
	m, _ := voiceModule(t)
	joined := time.Now().Add(-8 * time.Second)
	m.active["g:u"] = activeUser{guildID: "g", userID: "u", joinedAt: joined}
	event := &discordgo.VoiceStateUpdate{VoiceState: &discordgo.VoiceState{GuildID: "g", UserID: "u", ChannelID: "channel-2"}}
	event.GuildID = "g"
	event.UserID = "u"
	m.onVoiceStateUpdate(nil, event)
	if got := storedSeconds(t, m.Store, "g", "u"); got < 7 {
		t.Fatalf("stored seconds after move = %d, want at least 7", got)
	}
	if current := m.active["g:u"]; current.joinedAt.Before(joined) || current.joinedAt.Equal(joined) {
		t.Fatal("move did not start a new active interval")
	}
}

func TestDisabledModuleFlushesAndClearsGuildSession(t *testing.T) {
	m, s := voiceModule(t)
	if err := s.SetModuleEnabled(context.Background(), "g", "voice", false); err != nil {
		t.Fatal(err)
	}
	m.active["g:u"] = activeUser{guildID: "g", userID: "u", joinedAt: time.Now().Add(-4 * time.Second)}
	event := &discordgo.VoiceStateUpdate{VoiceState: &discordgo.VoiceState{GuildID: "g"}}
	event.GuildID = "g"
	event.UserID = "u"
	m.onVoiceStateUpdate(nil, event)
	m.retryPending()
	if got := storedSeconds(t, s, "g", "u"); got < 3 {
		t.Fatalf("stored seconds after disable = %d, want at least 3", got)
	}
	if _, ok := m.active["g:u"]; ok {
		t.Fatal("disabled guild session remained active")
	}
}

func TestDisableDetachesBeforeBlockedWriteAndDoesNotFlushReopenedSession(t *testing.T) {
	m, s := voiceModule(t)
	if err := s.SetModuleEnabled(context.Background(), "g", "voice", true); err != nil {
		t.Fatal(err)
	}
	s.SQL().SetMaxOpenConns(1)
	blocker, err := s.SQL().Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	start := time.Now().Add(-20 * time.Second)
	m.active["g:u"] = activeUser{guildID: "g", userID: "u", channelID: "old", joinedAt: start}

	disabled := make(chan struct{})
	go func() {
		m.flushGuild("g")
		close(disabled)
	}()
	select {
	case <-disabled:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("disable waited for the database write")
	}
	if _, ok := m.active["g:u"]; ok {
		t.Fatal("disable did not detach the old session synchronously")
	}

	if err := blocker.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := s.SetModuleEnabled(context.Background(), "g", "voice", true); err != nil {
		t.Fatal(err)
	}
	m.onVoiceStateUpdate(nil, &discordgo.VoiceStateUpdate{VoiceState: &discordgo.VoiceState{
		GuildID: "g", UserID: "u", ChannelID: "new",
	}})
	newSession := m.active["g:u"]
	if newSession.channelID != "new" || !newSession.joinedAt.After(start) {
		t.Fatalf("reopened session was not admitted: %+v", newSession)
	}
	m.retryPending()
	if got := storedSeconds(t, s, "g", "u"); got < 19 || got > 21 {
		t.Fatalf("old session duration persisted as %d seconds, want 20 once", got)
	}
	persisted := storedSeconds(t, s, "g", "u")
	m.retryPending()
	if got := storedSeconds(t, s, "g", "u"); got != persisted {
		t.Fatalf("retry changed old session total from %d to %d", persisted, got)
	}
	if got := m.active["g:u"]; got.channelID != "new" {
		t.Fatalf("retry detached reopened session: %+v", got)
	}
}

func TestShutdownFlushesActiveSessions(t *testing.T) {
	m, s := voiceModule(t)
	m.active["g:u"] = activeUser{guildID: "g", userID: "u", joinedAt: time.Now().Add(-5 * time.Second)}
	m.flushAll()
	if got := storedSeconds(t, s, "g", "u"); got < 4 {
		t.Fatalf("stored seconds after shutdown flush = %d, want at least 4", got)
	}
	if len(m.active) != 0 {
		t.Fatal("successfully flushed session remained active")
	}
}

func TestCheckpointSurvivesRestartAndDoesNotDoubleCountAfterFailedWrite(t *testing.T) {
	m, s := voiceModule(t)
	start := time.Now()
	m.active["g:u"] = activeUser{guildID: "g", userID: "u", channelID: "room", joinedAt: start}
	m.checkpointActive(start.Add(15 * time.Second))
	if got := storedSeconds(t, s, "g", "u"); got != 15 {
		t.Fatal(got)
	}
	if _, err := s.SQL().Exec(`CREATE TRIGGER fail_checkpoint BEFORE UPDATE ON voice_activity BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	m.checkpointActive(start.Add(30 * time.Second))
	if _, err := s.SQL().Exec(`DROP TRIGGER fail_checkpoint`); err != nil {
		t.Fatal(err)
	}
	m.checkpointActive(start.Add(45 * time.Second))
	m.retryPending()
	if got := storedSeconds(t, s, "g", "u"); got != 45 {
		t.Fatalf("checkpoint was lost or counted twice: %d", got)
	}
	// The process stops without calling flush; a fresh module resumes from a live observation only.
	restarted := &module{Dependencies: structDependencies(s), active: map[string]activeUser{}, pending: map[string]pendingDuration{}}
	session, _ := discordgo.New("Bot test")
	session.DataReady = true
	if err := session.State.GuildAdd(&discordgo.Guild{ID: "g", VoiceStates: []*discordgo.VoiceState{{GuildID: "g", UserID: "u", ChannelID: "room"}}}); err != nil {
		t.Fatal(err)
	}
	restarted.syncVoiceState(t.Context(), session, start.Add(100*time.Second))
	restarted.checkpointActive(start.Add(115 * time.Second))
	if got := storedSeconds(t, s, "g", "u"); got != 60 {
		t.Fatalf("recovery counted time while offline: %d", got)
	}
}

func TestReadFailureEndsKnownIntervalWithoutStartingAnother(t *testing.T) {
	for _, next := range []string{"", "other"} {
		t.Run("channel="+next, func(t *testing.T) {
			m, s := voiceModule(t)
			update := func(channel string) {
				m.onVoiceStateUpdate(nil, &discordgo.VoiceStateUpdate{VoiceState: &discordgo.VoiceState{
					GuildID: "g", UserID: "u", ChannelID: channel,
				}})
			}
			joined := time.Now().Add(-12 * time.Second)
			m.active["g:u"] = activeUser{guildID: "g", userID: "u", channelID: "first", joinedAt: joined}
			if _, err := s.SQL().Exec(`ALTER TABLE guild_modules RENAME TO unavailable;
				ALTER TABLE voice_activity RENAME TO unavailable_activity;`); err != nil {
				t.Fatal(err)
			}
			update("first")
			if m.active["g:u"].joinedAt != joined {
				t.Fatal("duplicate state reset the interval")
			}
			update(next)
			update("first")
			if len(m.active) != 0 {
				t.Fatal("session survived or started while module status was unknown")
			}
			if _, err := s.SQL().Exec(`ALTER TABLE unavailable RENAME TO guild_modules;
				ALTER TABLE unavailable_activity RENAME TO voice_activity;`); err != nil {
				t.Fatal(err)
			}
			m.retryPending()
			first := storedSeconds(t, s, "g", "u")
			if first < 12 || first > 13 {
				t.Fatalf("first interval = %d, want about 12s", first)
			}
			update("first")
			current := m.active["g:u"]
			if current.channelID != "first" || !current.joinedAt.After(joined) {
				t.Fatal("rejoin after recovery did not start a fresh interval")
			}
			current.joinedAt = time.Now().Add(-5 * time.Second)
			m.active["g:u"] = current
			update("first")
			update("")
			update("")
			m.flushAll()
			if got := storedSeconds(t, s, "g", "u") - first; got < 5 || got > 6 {
				t.Fatalf("rejoined interval = %d, want about 5s", got)
			}
		})
	}
}
