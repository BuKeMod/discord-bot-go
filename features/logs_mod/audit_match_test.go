package logs_mod

import (
	"strconv"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestAuditAttributionRejectsStaleAmbiguousOrUnrelatedChanges(t *testing.T) {
	now := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	until := now.Add(time.Hour)
	timeoutKey := discordgo.AuditLogChangeKeyCommunicationDisabledUntil
	nickKey := discordgo.AuditLogChangeKey("nick")
	action := discordgo.AuditLogActionMemberUpdate
	entry := func(at time.Time, key *discordgo.AuditLogChangeKey, value string) *discordgo.AuditLogEntry {
		return &discordgo.AuditLogEntry{ID: strconv.FormatInt((at.UnixMilli()-1420070400000)<<22, 10), TargetID: "target", UserID: "mod", ActionType: &action, Changes: []*discordgo.AuditLogChange{{Key: key, NewValue: value}}}
	}
	check := func(e *discordgo.AuditLogEntry) bool { return auditTimeoutMatches(e, until) }
	stale := entry(now.Add(-time.Minute), &timeoutKey, until.Format(time.RFC3339))
	nickname := entry(now, &nickKey, until.Format(time.RFC3339))
	match := entry(now, &timeoutKey, until.Format(time.RFC3339))
	other := entry(now.Add(time.Second), &timeoutKey, until.Format(time.RFC3339))
	if got, _ := matchRecentAuditEntry([]*discordgo.AuditLogEntry{nickname, stale, match}, "target", action, now, check); got != match {
		t.Fatalf("incorrect attribution: %+v", got)
	}
	if got, _ := matchRecentAuditEntry([]*discordgo.AuditLogEntry{nickname, stale}, "target", action, now, check); got != nil {
		t.Fatalf("accepted stale/nickname entry: %+v", got)
	}
	if got, ambiguous := matchRecentAuditEntry([]*discordgo.AuditLogEntry{match, other}, "target", action, now, check); got != nil || !ambiguous {
		t.Fatalf("ambiguous attribution: %+v %v", got, ambiguous)
	}
}
