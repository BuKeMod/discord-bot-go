package storage_test

import (
	"path/filepath"
	"testing"

	"personal-discord-bot/internal/storage"
)

func TestAdminLogConfigGuildScopedAndRestartable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin-log.db")
	open := func() *storage.Store {
		t.Helper()
		s, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	if got, err := s.GetAdminLogConfig(t.Context(), "g1"); err != nil || got != (storage.AdminLogConfig{}) {
		t.Fatalf("empty config = %#v, %v", got, err)
	}
	want := storage.AdminLogConfig{ChannelID: "channel-1", StaffRoleID: "role-1"}
	if err := s.SetAdminLogConfig(t.Context(), "g1", want); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAdminLogConfig(t.Context(), "g2", storage.AdminLogConfig{ChannelID: "channel-2"}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = open()
	defer s.Close()
	if got, err := s.GetAdminLogConfig(t.Context(), "g1"); err != nil || got != want {
		t.Fatalf("reopened config = %#v, %v", got, err)
	}
	if err := s.DeleteAdminLogConfig(t.Context(), "g1"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetAdminLogConfig(t.Context(), "g1"); err != nil || got != (storage.AdminLogConfig{}) {
		t.Fatalf("deleted config = %#v, %v", got, err)
	}
}

func TestAdminLogMigrationUpgradesCoreV3WithoutChangingGuildSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core-v3.db")
	s, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetModuleEnabled(t.Context(), "existing-guild", "tickets", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SQL().Exec(`DROP TABLE admin_log_config; DELETE FROM schema_migrations WHERE module='core' AND version=4`); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s, err = storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	enabled, err := s.ModuleEnabled(t.Context(), "existing-guild", "tickets")
	if err != nil || enabled {
		t.Fatalf("pre-upgrade guild setting changed: enabled=%v err=%v", enabled, err)
	}
	if _, err := s.GetAdminLogConfig(t.Context(), "existing-guild"); err != nil {
		t.Fatalf("new settings table unavailable: %v", err)
	}
}
