package logs_mod

import (
	"context"
	"time"

	"github.com/bwmarrin/discordgo"
)

func recentAuditEntry(ctx context.Context, s *discordgo.Session, guild, target string, action discordgo.AuditLogAction, observed time.Time, check func(*discordgo.AuditLogEntry) bool) *discordgo.AuditLogEntry {
	for attempt := 0; attempt < 2; attempt++ {
		logs, err := s.GuildAuditLog(guild, "", "", int(action), 10, discordgo.WithContext(ctx))
		if err != nil {
			return nil
		}
		if logs != nil {
			match, ambiguous := matchRecentAuditEntry(logs.AuditLogEntries, target, action, observed, check)
			if match != nil || ambiguous {
				return match
			}
		}
		if attempt == 0 {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(500 * time.Millisecond):
			}
		}
	}
	return nil
}

func matchRecentAuditEntry(entries []*discordgo.AuditLogEntry, target string, action discordgo.AuditLogAction, observed time.Time, check func(*discordgo.AuditLogEntry) bool) (*discordgo.AuditLogEntry, bool) {
	var match *discordgo.AuditLogEntry
	for _, entry := range entries {
		if entry == nil || entry.ActionType == nil || *entry.ActionType != action || entry.TargetID != target || entry.UserID == "" {
			continue
		}
		created, err := discordgo.SnowflakeTimestamp(entry.ID)
		if err != nil || created.Before(observed.Add(-3*time.Second)) || created.After(observed.Add(2*time.Second)) || !check(entry) {
			continue
		}
		if match != nil {
			return nil, true
		}
		match = entry
	}
	return match, false
}

func auditTimeoutMatches(entry *discordgo.AuditLogEntry, until time.Time) bool {
	for _, change := range entry.Changes {
		if change == nil || change.Key == nil || *change.Key != discordgo.AuditLogChangeKeyCommunicationDisabledUntil {
			continue
		}
		value, ok := change.NewValue.(string)
		if !ok {
			return false
		}
		end, err := time.Parse(time.RFC3339Nano, value)
		return err == nil && end.UnixMilli() == until.UnixMilli()
	}
	return false
}
