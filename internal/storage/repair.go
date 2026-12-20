package storage

import (
	"context"
	"errors"
	"strings"
)

// RepairAllowed is shared by the preview, confirmation and write paths.
// A Ticket archive channel is separate from general log destinations.
func (s *Store) RepairAllowed(guild, key string) bool {
	group := ""
	switch key {
	case "welcome_channel":
		group = "welcome"
	case "ticket_category", "ticket_support_role", "ticket_panel_channel", "ticket_transcript_channel", "ticket_log_channel":
		group = "tickets"
	case "log:message":
		group = "message_logs"
	case "log:member":
		group = "member_logs"
	case "log:voice", "log:mod", "log:all":
		group = "logs"
	default:
		return false
	}
	return s.GroupAllowed(guild, group)
}

// RepairSetting compares the ID shown in the preview within the UPDATE itself.
// Never upsert a removed setting or replace other rows sharing the same channel.
func (s *Store) RepairSetting(ctx context.Context, guild, key, oldID, newID string) error {
	if oldID == "" || newID == "" || oldID == newID || newID == guild || !s.RepairAllowed(guild, key) {
		return errors.New("invalid or restricted repair")
	}
	args := []any{newID, guild, oldID}
	var query string
	switch key {
	case "welcome_channel":
		query = "UPDATE welcome SET channel=? WHERE guild=? AND channel=?"
	case "ticket_category":
		query = "UPDATE ticket_config SET category=? WHERE guild=? AND category=?"
	case "ticket_support_role":
		query = "UPDATE ticket_config SET support_role=? WHERE guild=? AND support_role=?"
	case "ticket_panel_channel":
		query = "UPDATE ticket_config SET panel_channel_id=? WHERE guild=? AND panel_channel_id=?"
	case "ticket_transcript_channel":
		query = "UPDATE ticket_config SET transcript_channel_id=? WHERE guild=? AND transcript_channel_id=?"
	case "ticket_log_channel":
		query = "UPDATE ticket_config SET log_channel_id=? WHERE guild=? AND log_channel_id=?"
	default:
		query = "UPDATE log_channels SET channel=? WHERE guild=? AND channel=? AND log_type=?"
		args = append(args, strings.TrimPrefix(key, "log:"))
	}
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("setting changed since repair preview")
	}
	return nil
}
