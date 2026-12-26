package storage_test

import (
	"path/filepath"
	"testing"

	"personal-discord-bot/internal/storage"
)

func TestTicketRecoveryIncidentPersistsAcrossRestartAndKeepsOneMessage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ticket-recovery.db")
	open := func() *storage.Store {
		t.Helper()
		s, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	if err := s.CreateTicket(t.Context(), "ticket", "guild", "owner", 7, 10); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTicketRecoveryIncident(t.Context(), storage.TicketRecoveryIncident{ChannelID: "ticket", Guild: "guild", Status: "review", AdminChannelID: "admin-log", NotificationPending: true, CreatedAt: 11, UpdatedAt: 11}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateTicketRecoveryNotice(t.Context(), "ticket", "admin-log", "notice-1", false, 0, 12); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s = open()
	defer s.Close()
	got, err := s.TicketRecoveryIncident(t.Context(), "ticket")
	if err != nil || got == nil || got.MessageID != "notice-1" || got.Status != "review" || got.NotificationPending {
		t.Fatalf("reopened incident = %#v, %v", got, err)
	}
	if err := s.SaveTicketRecoveryIncident(t.Context(), storage.TicketRecoveryIncident{ChannelID: "ticket", Guild: "guild", Status: "recovering", UpdatedAt: 13}); err != nil {
		t.Fatal(err)
	}
	got, err = s.TicketRecoveryIncident(t.Context(), "ticket")
	if err != nil || got == nil || got.MessageID != "notice-1" || got.Status != "recovering" || !got.NotificationPending {
		t.Fatalf("updated incident = %#v, %v", got, err)
	}
	if _, err := s.SQL().Exec(`UPDATE ticket_recovery_incidents SET notification_attempts=3 WHERE channel_id='ticket'`); err != nil {
		t.Fatal(err)
	}
	pending, err := s.PendingTicketRecoveryIncidents(t.Context(), 10)
	if err != nil || len(pending) != 1 || pending[0].NotificationAttempts != 3 {
		t.Fatalf("pending incidents = %#v, %v", pending, err)
	}
	if err := s.UpdateTicketRecoveryNotice(t.Context(), "ticket", "", "", true, 0, 14); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkTicketRecoveryCreateUncertain(t.Context(), "ticket", 14); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTicketRecoveryIncident(t.Context(), storage.TicketRecoveryIncident{ChannelID: "ticket", Guild: "guild", Status: "resolved", UpdatedAt: 15}); err != nil {
		t.Fatal(err)
	}
	got, err = s.TicketRecoveryIncident(t.Context(), "ticket")
	if err != nil || got == nil || !got.CreateUncertain || got.NotificationPending {
		t.Fatalf("uncertain create state = %#v, %v", got, err)
	}
}
