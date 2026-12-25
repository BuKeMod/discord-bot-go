package voice_activity

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/storage"
)

const moduleID = "Voice_activity"

type activeUser struct {
	guildID   string
	userID    string
	channelID string
	joinedAt  time.Time
	countedAt time.Time
}

func (u activeUser) uncounted(now time.Time) int64 {
	from := u.countedAt
	if from.IsZero() {
		from = u.joinedAt
	}
	return int64(now.Sub(from) / time.Second)
}

type module struct {
	feature.Dependencies
	mu      sync.Mutex
	writeMu sync.Mutex
	done    chan struct{}
	active  map[string]activeUser // "guildID:userID" -> activeUser
	pending map[string]pendingDuration
}

type pendingDuration struct {
	guildID, userID  string
	seconds, nowUnix int64
}

func New(d feature.Dependencies) feature.Module {
	m := &module{
		Dependencies: d,
		active:       make(map[string]activeUser),
		pending:      make(map[string]pendingDuration),
	}

	return feature.Module{
		Name: moduleID, Group: "voice",
		Intents: discordgo.IntentsGuildVoiceStates,
		Start: func(ctx context.Context, s *discordgo.Session) error {
			if m.Store != nil {
				if err := m.migrate(ctx); err != nil {
					return err
				}
				m.done = make(chan struct{})
				go func() {
					defer close(m.done)
					ticker := time.NewTicker(15 * time.Second)
					defer ticker.Stop()
					for {
						select {
						case <-ctx.Done():
							return
						case now := <-ticker.C:
							m.syncVoiceState(ctx, s, now)
							m.checkpointActive(now)
							m.retryPending()
						}
					}
				}()
			}
			return nil
		},
		Stop: func() {
			if m.done != nil {
				<-m.done
			}
			m.flushAll()
		},
		GroupDisabled:    m.flushGuild,
		VoiceStateUpdate: m.onVoiceStateUpdate,
		Commands: []feature.Command{
			{
				Definition: &discordgo.ApplicationCommand{
					Name:        "voiceactivity",
					Description: "ดูสถิติเวลาที่อยู่ในห้องเสียงของตัวเองหรือสมาชิกคนอื่น",
					Options: []*discordgo.ApplicationCommandOption{
						{
							Type:        discordgo.ApplicationCommandOptionUser,
							Name:        "user",
							Description: "เลือกสมาชิกที่ต้องการดูสถิติ (ค่าเริ่มต้น: ตัวเอง)",
							Required:    false,
						},
					},
				},
				Execute: func(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
					return m.showActivity(ctx, s, i)
				},
			},
			{
				Definition: &discordgo.ApplicationCommand{
					Name:        "voicetop",
					Description: "แสดง 10 อันดับสมาชิกที่อยู่ในห้องเสียงนานที่สุดในเซิร์ฟเวอร์",
				},
				Execute: func(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
					return m.showLeaderboard(ctx, i.GuildID)
				},
			},
		},
	}
}

const schemaV1 = `
CREATE TABLE IF NOT EXISTS voice_activity (
    guild TEXT NOT NULL,
    user TEXT NOT NULL,
    total_seconds INTEGER NOT NULL DEFAULT 0,
    last_active INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(guild, user)
);
CREATE INDEX IF NOT EXISTS idx_voice_activity_top ON voice_activity(guild, total_seconds DESC);`

func Migrations() storage.Migrations {
	return storage.Migrations{Module: moduleID, Steps: []string{schemaV1}}
}

func (m *module) migrate(ctx context.Context) error {
	_, err := m.Store.SQL().ExecContext(ctx, schemaV1)
	return err
}

func (m *module) onVoiceStateUpdate(s *discordgo.Session, e *discordgo.VoiceStateUpdate) {
	if e == nil || e.VoiceState == nil || m.Store == nil {
		return
	}
	guildID := e.GuildID
	if guildID == "" {
		guildID = m.Config.GuildID
	}
	now := time.Now()
	enabled, err := m.Store.ModuleEnabled(context.Background(), guildID, "voice")
	if err == nil && !enabled {
		m.flushGuild(guildID)
		return
	}
	userID := e.UserID
	newChannelID := e.ChannelID

	key := guildID + ":" + userID

	m.mu.Lock()
	defer m.mu.Unlock()
	old, hadOld := m.active[key]
	if hadOld && old.channelID == newChannelID {
		return
	}
	// A move or disconnect ends the known interval even when SQLite cannot
	// confirm the group status. Only start a new interval after a successful check.
	if err == nil && enabled && newChannelID != "" {
		m.active[key] = activeUser{guildID: guildID, userID: userID, channelID: newChannelID, joinedAt: now}
	} else {
		delete(m.active, key)
	}
	if hadOld {
		_ = m.saveDuration(guildID, userID, old.uncounted(now), now.Unix())
	}
}

func (m *module) checkpointActive(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, session := range m.active {
		seconds := session.uncounted(now)
		if seconds <= 0 {
			continue
		}
		if session.countedAt.IsZero() {
			session.countedAt = session.joinedAt
		}
		session.countedAt = session.countedAt.Add(time.Duration(seconds) * time.Second)
		// saveDuration holds unsuccessful deltas in pending. Move the boundary
		// even on a write failure so retry or disconnect never counts it twice.
		_ = m.saveDuration(session.guildID, session.userID, seconds, now.Unix())
		m.active[key] = session
	}
}

func (m *module) syncVoiceState(ctx context.Context, s *discordgo.Session, now time.Time) {
	if s == nil || s.State == nil {
		return
	}
	s.RLock()
	ready := s.DataReady
	s.RUnlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if !ready {
		// Rejoin from a newly observed state after a gateway outage. The last
		// durable checkpoint still represents time we had already observed.
		clear(m.active)
		return
	}
	s.State.RLock()
	var observations []activeUser
	observedGuilds := make(map[string]bool, len(s.State.Guilds))
	for _, guild := range s.State.Guilds {
		if guild == nil || guild.Unavailable {
			continue
		}
		observedGuilds[guild.ID] = true
		for _, state := range guild.VoiceStates {
			if state != nil && state.UserID != "" && state.ChannelID != "" && (state.GuildID == "" || state.GuildID == guild.ID) {
				observations = append(observations, activeUser{guildID: guild.ID, userID: state.UserID, channelID: state.ChannelID, joinedAt: now})
			}
		}
	}
	s.State.RUnlock()
	unknownPolicy := make(map[string]bool)
	for guild := range observedGuilds {
		enabled, err := m.Store.ModuleEnabled(ctx, guild, "voice")
		observedGuilds[guild] = enabled
		unknownPolicy[guild] = err != nil
	}
	seen := make(map[string]activeUser, len(observations))
	for _, session := range observations {
		if observedGuilds[session.guildID] {
			seen[session.guildID+":"+session.userID] = session
		}
	}
	for key, old := range m.active {
		if current, ok := seen[key]; (!ok || current.channelID != old.channelID) && !unknownPolicy[old.guildID] {
			delete(m.active, key)
		}
	}
	for key, current := range seen {
		if _, ok := m.active[key]; !ok {
			m.active[key] = current
		}
	}
}

func (m *module) saveDuration(guildID, userID string, seconds, nowUnix int64) error {
	if m.Store == nil || seconds <= 0 {
		return nil
	}
	key := guildID + ":" + userID
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	if prior, ok := m.pending[key]; ok {
		seconds += prior.seconds
		if prior.nowUnix > nowUnix {
			nowUnix = prior.nowUnix
		}
	}
	pending := pendingDuration{guildID: guildID, userID: userID, seconds: seconds, nowUnix: nowUnix}
	m.pending[key] = pending
	var err error
	// One immediate retry handles transient SQLite lock contention. Keep the
	// duration in memory if both attempts fail; the next event or shutdown
	// flush will retry the same accumulated amount.
	for attempt := 0; attempt < 2; attempt++ {
		err = m.persistDuration(pending)
		if err == nil {
			delete(m.pending, key)
			return nil
		}
	}
	slog.Warn("voice duration queued for retry", "guild", guildID, "job", key)
	return err
}

func (m *module) persistDuration(p pendingDuration) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := m.Store.SQL().ExecContext(ctx, `
INSERT INTO voice_activity (guild, user, total_seconds, last_active)
VALUES (?, ?, ?, ?)
ON CONFLICT(guild, user) DO UPDATE SET
    total_seconds = total_seconds + excluded.total_seconds,
    last_active = excluded.last_active;`, p.guildID, p.userID, p.seconds, p.nowUnix)
	return err
}

func (m *module) flushAll() {
	m.flushGuild("")
	m.retryPending()
}

func (m *module) flushGuild(guild string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for key, session := range m.active {
		if guild == "" || session.guildID == guild {
			delete(m.active, key)
			_ = m.saveDuration(session.guildID, session.userID, session.uncounted(now), now.Unix())
		}
	}
}

func (m *module) retryPending() {
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	for key, p := range m.pending {
		if m.persistDuration(p) == nil {
			delete(m.pending, key)
		} else {
			slog.Warn("voice duration pending", "guild", p.guildID, "job", key)
		}
	}
}

func (m *module) showActivity(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	targetID := featureutil.UserID(i)
	guildID := i.GuildID

	dbSeconds, lastActive, currentSessionDuration, isCurrentlyInVoice, err := m.activityTotals(ctx, guildID, targetID)
	if err != nil {
		return "", err
	}

	totalText := formatSeconds(dbSeconds)

	statusText := ""
	if isCurrentlyInVoice {
		statusText = fmt.Sprintf("🟢 **กำลังอยู่ในห้องเสียง** (อยู่มาแล้ว %s)", formatSeconds(int64(currentSessionDuration.Seconds())))
	} else if lastActive > 0 {
		statusText = fmt.Sprintf("⚪ **ไม่ได้อยู่ในห้องเสียง** (ออนไลน์ล่าสุด <t:%d:R>)", lastActive)
	} else {
		statusText = "⚪ **ยังไม่เคยมีบันทึกการเข้าห้องเสียง**"
	}

	embed := &discordgo.MessageEmbed{
		Title: "🎙️ สถิติการใช้งานห้องเสียง (Voice Activity)",
		Color: 0x2ECC71,
		Fields: []*discordgo.MessageEmbedField{
			{Name: "👤 สมาชิก", Value: fmt.Sprintf("<@%s>", targetID), Inline: true},
			{Name: "⏱️ เวลาสะสมทั้งหมด", Value: totalText, Inline: true},
			{Name: "📶 สถานะปัจจุบัน", Value: statusText, Inline: false},
		},
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("User ID: %s", targetID),
		},
		Timestamp: time.Now().Format(time.RFC3339),
	}

	targetUser, err := s.User(targetID, discordgo.WithContext(ctx))
	if err == nil && targetUser != nil {
		embed.Thumbnail = &discordgo.MessageEmbedThumbnail{
			URL: targetUser.AvatarURL("256"),
		}
	}

	feature.SetEmbed(ctx, embed)
	return "", nil
}

func (m *module) activityTotals(ctx context.Context, guild, user string) (total, lastActive int64, duration time.Duration, active bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	err = m.Store.SQL().QueryRowContext(ctx, "SELECT total_seconds,last_active FROM voice_activity WHERE guild=? AND user=?", guild, user).Scan(&total, &lastActive)
	if err != nil && err != sql.ErrNoRows {
		return 0, 0, 0, false, err
	}
	key := guild + ":" + user
	total += m.pending[key].seconds
	if session, ok := m.active[key]; ok {
		now := time.Now()
		total += max(0, session.uncounted(now))
		duration, active = now.Sub(session.joinedAt), true
	}
	return total, lastActive, duration, active, nil
}

func (m *module) showLeaderboard(ctx context.Context, guildID string) (string, error) {
	rows, err := m.Store.SQL().QueryContext(ctx, "SELECT user, total_seconds FROM voice_activity WHERE guild=? ORDER BY total_seconds DESC LIMIT 10", guildID)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	type entry struct {
		user    string
		seconds int64
	}
	var entries []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.user, &e.seconds); err != nil {
			return "", err
		}
		entries = append(entries, e)
	}

	if len(entries) == 0 {
		return "📊 ยังไม่มีข้อมูลการใช้งานห้องเสียงในเซิร์ฟเวอร์นี้", nil
	}

	medals := []string{"🥇", "🥈", "🥉"}
	result := ""
	for idx, e := range entries {
		badge := fmt.Sprintf("`#%d`", idx+1)
		if idx < len(medals) {
			badge = medals[idx]
		}
		result += fmt.Sprintf("%s <@%s> — **%s**\n", badge, e.user, formatSeconds(e.seconds))
	}

	embed := &discordgo.MessageEmbed{
		Title:       "🏆 10 อันดับสมาชิกที่อยู่ในห้องเสียงนานที่สุด",
		Description: result,
		Color:       0xF1C40F,
		Timestamp:   time.Now().Format(time.RFC3339),
		Footer: &discordgo.MessageEmbedFooter{
			Text: "Voice Leaderboard",
		},
	}
	feature.SetEmbed(ctx, embed)
	return "", nil
}

func formatSeconds(seconds int64) string {
	if seconds <= 0 {
		return "0 วินาที"
	}
	days := seconds / 86400
	hours := (seconds % 86400) / 3600
	minutes := (seconds % 3600) / 60
	secs := seconds % 60

	res := ""
	if days > 0 {
		res += fmt.Sprintf("%d วัน ", days)
	}
	if hours > 0 || days > 0 {
		res += fmt.Sprintf("%d ชั่วโมง ", hours)
	}
	if minutes > 0 || hours > 0 || days > 0 {
		res += fmt.Sprintf("%d นาที ", minutes)
	}
	res += fmt.Sprintf("%d วินาที", secs)
	return res
}
