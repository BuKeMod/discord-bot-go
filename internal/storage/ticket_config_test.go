package storage

import (
	"path/filepath"
	"testing"
)

func TestTicketConfigPersistsDeliverySettingsAndCounter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ticket.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := TicketConfig{PanelChannelID: "panel", Category: "category", SupportRole: "support", CategoryID: "category", SupportRoleID: "support", TranscriptChannelID: "transcript", LogChannelID: "legacy", ArchivePolicy: "guild", SendOwnerCopy: true, TicketCounter: 7}
	if err := s.SaveTicketConfig(t.Context(), "guild", cfg); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.GetTicketConfig(t.Context(), "guild")
	if err != nil {
		t.Fatal(err)
	}
	if got != cfg {
		t.Fatalf("config after restart = %+v, want %+v", got, cfg)
	}
}

func TestTicketFieldUpdatePreservesConcurrentPolicy(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "fields.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.ConfigureGuilds([]string{"g"}, nil, nil)
	if err := s.SetTicketPolicy(t.Context(), "g", false); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateTicketConfigField(t.Context(), "g", "panel_channel_id", "panel"); err != nil {
		t.Fatal(err)
	}
	cfg, err := s.GetTicketConfig(t.Context(), "g")
	if err != nil || cfg.ArchivePolicy != "no_archive" || cfg.PanelChannelID != "panel" {
		t.Fatalf("config=%+v err=%v", cfg, err)
	}
}

func TestNewTicketConfigDefaultsToRequiredArchive(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "default.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.NextTicketNumber(t.Context(), "new-guild"); err != nil {
		t.Fatal(err)
	}
	cfg, err := s.GetTicketConfig(t.Context(), "new-guild")
	if err != nil || cfg.ArchivePolicy != "archive" {
		t.Fatalf("config=%+v err=%v", cfg, err)
	}
}
