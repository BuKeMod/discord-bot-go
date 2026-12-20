package storage

import (
	"database/sql"
	"fmt"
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

func TestLegacyNoArchiveWithoutTicketsOrLogSurvivesMigration(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for index, migration := range migrations[:len(migrations)-2] {
		if _, err := db.Exec(migration); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version=%d", index+1)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO guild_modules VALUES ('old-guild','ticket_no_archive',1)"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	var policy string
	if err := db.QueryRow("SELECT archive_policy FROM ticket_config WHERE guild='old-guild'").Scan(&policy); err != nil || policy != "no_archive" {
		t.Fatalf("policy=%q err=%v", policy, err)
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
