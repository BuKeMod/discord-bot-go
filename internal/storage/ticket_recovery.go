package storage

import (
	"context"
	"database/sql"
	"errors"
)

// TicketRecoveryIncident is the durable state behind a ticket Admin Log notice.
type TicketRecoveryIncident struct {
	ChannelID, Guild, Status  string
	AdminChannelID, MessageID string
	NotificationPending       bool
	NotificationAttempts      int
	CreateUncertain           bool
	CreatedAt, UpdatedAt      int64
}

func (s *Store) SaveTicketRecoveryIncident(ctx context.Context, incident TicketRecoveryIncident) error {
	if incident.ChannelID == "" || incident.Guild == "" || (incident.Status != "review" && incident.Status != "recovering" && incident.Status != "resolved") {
		return errors.New("invalid ticket recovery incident")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO ticket_recovery_incidents(channel_id,guild,status,admin_channel_id,message_id,notification_pending,notification_attempts,create_uncertain,created_at,updated_at)
	VALUES(?,?,?,?,?,?,?, ?,?,?) ON CONFLICT(channel_id) DO UPDATE SET status=excluded.status,
	 admin_channel_id=CASE WHEN excluded.admin_channel_id<>'' THEN excluded.admin_channel_id ELSE ticket_recovery_incidents.admin_channel_id END,
	 notification_pending=CASE WHEN ticket_recovery_incidents.create_uncertain=1 AND ticket_recovery_incidents.message_id='' THEN 0 ELSE 1 END,
	 notification_attempts=CASE WHEN ticket_recovery_incidents.create_uncertain=1 AND ticket_recovery_incidents.message_id='' THEN ticket_recovery_incidents.notification_attempts ELSE 0 END,
	 updated_at=excluded.updated_at`,
		incident.ChannelID, incident.Guild, incident.Status, incident.AdminChannelID, incident.MessageID, incident.NotificationPending, incident.NotificationAttempts, incident.CreateUncertain, incident.CreatedAt, incident.UpdatedAt)
	return err
}

func (s *Store) TicketRecoveryIncident(ctx context.Context, channel string) (*TicketRecoveryIncident, error) {
	var i TicketRecoveryIncident
	var pending int
	var uncertain int
	err := s.db.QueryRowContext(ctx, `SELECT channel_id,guild,status,admin_channel_id,message_id,notification_pending,notification_attempts,create_uncertain,created_at,updated_at
	FROM ticket_recovery_incidents WHERE channel_id=?`, channel).Scan(&i.ChannelID, &i.Guild, &i.Status, &i.AdminChannelID, &i.MessageID, &pending, &i.NotificationAttempts, &uncertain, &i.CreatedAt, &i.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	i.NotificationPending = pending != 0
	i.CreateUncertain = uncertain != 0
	return &i, err
}

func (s *Store) PendingTicketRecoveryIncidents(ctx context.Context, limit int) ([]TicketRecoveryIncident, error) {
	if limit < 1 || limit > 100 {
		limit = 25
	}
	rows, err := s.db.QueryContext(ctx, `SELECT channel_id,guild,status,admin_channel_id,message_id,notification_pending,notification_attempts,create_uncertain,created_at,updated_at
	FROM ticket_recovery_incidents WHERE notification_pending=1 ORDER BY updated_at,channel_id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var incidents []TicketRecoveryIncident
	for rows.Next() {
		var i TicketRecoveryIncident
		var pending int
		var uncertain int
		if err := rows.Scan(&i.ChannelID, &i.Guild, &i.Status, &i.AdminChannelID, &i.MessageID, &pending, &i.NotificationAttempts, &uncertain, &i.CreatedAt, &i.UpdatedAt); err != nil {
			return nil, err
		}
		i.NotificationPending = pending != 0
		i.CreateUncertain = uncertain != 0
		incidents = append(incidents, i)
	}
	return incidents, rows.Err()
}

// TicketRecoveryIncidentsForReconciliation includes pending notices and nonresolved incidents.
func (s *Store) TicketRecoveryIncidentsForReconciliation(ctx context.Context) ([]TicketRecoveryIncident, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT channel_id,guild,status,admin_channel_id,message_id,notification_pending,notification_attempts,create_uncertain,created_at,updated_at
	FROM ticket_recovery_incidents WHERE notification_pending=1 OR (status<>'resolved' AND EXISTS (SELECT 1 FROM tickets WHERE tickets.channel_id=ticket_recovery_incidents.channel_id AND tickets.status='closed'))
	ORDER BY created_at,channel_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var incidents []TicketRecoveryIncident
	for rows.Next() {
		var i TicketRecoveryIncident
		var pending, uncertain int
		if err := rows.Scan(&i.ChannelID, &i.Guild, &i.Status, &i.AdminChannelID, &i.MessageID, &pending, &i.NotificationAttempts, &uncertain, &i.CreatedAt, &i.UpdatedAt); err != nil {
			return nil, err
		}
		i.NotificationPending, i.CreateUncertain = pending != 0, uncertain != 0
		incidents = append(incidents, i)
	}
	return incidents, rows.Err()
}

// BeginTicketRecoveryNoticeCreate records an uncertain in-flight create before the Discord POST.
func (s *Store) BeginTicketRecoveryNoticeCreate(ctx context.Context, channel, adminChannel string, updatedAt int64) error {
	result, err := s.db.ExecContext(ctx, `UPDATE ticket_recovery_incidents SET admin_channel_id=?,message_id='',create_uncertain=1,notification_pending=0,updated_at=? WHERE channel_id=?`, adminChannel, updatedAt, channel)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return errors.New("ticket recovery incident missing")
	}
	return err
}

// MarkTicketRecoveryCreateUncertain fails closed after a notice create whose outcome is unknown.
func (s *Store) MarkTicketRecoveryCreateUncertain(ctx context.Context, channel string, updatedAt int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE ticket_recovery_incidents SET create_uncertain=1,notification_pending=0,notification_attempts=notification_attempts+1,updated_at=? WHERE channel_id=?`, updatedAt, channel)
	return err
}

func (s *Store) UpdateTicketRecoveryNotice(ctx context.Context, channel, adminChannel, message string, pending bool, attempts int, updatedAt int64) error {
	result, err := s.db.ExecContext(ctx, `UPDATE ticket_recovery_incidents SET admin_channel_id=?,message_id=?,notification_pending=?,notification_attempts=?,create_uncertain=0,updated_at=? WHERE channel_id=?`, adminChannel, message, pending, attempts, updatedAt, channel)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return errors.New("ticket recovery incident missing")
	}
	return err
}
