package main

import (
	"path/filepath"
	"strings"
	"testing"

	"personal-discord-bot/internal/storage"
)

func TestDatabaseMaintenanceBackupRestorePreservesFeatureData(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "live.db")
	backup := filepath.Join(dir, "backups", "live.db")
	restored := filepath.Join(dir, "restore", "live.db")
	s, err := storage.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`INSERT INTO welcome(guild,channel,message) VALUES('g1','c1','hello')`,
		`INSERT INTO ticket_config(guild,category,support_role,ticket_counter) VALUES('g1','cat','role',7)`,
		`INSERT INTO tickets(channel_id,guild,owner_id,ticket_num,status,created_at) VALUES('ticket1','g1','owner',7,'open',123)`,
		`CREATE TABLE voice_activity(guild TEXT NOT NULL,user TEXT NOT NULL,total_seconds INTEGER NOT NULL,last_active INTEGER NOT NULL,PRIMARY KEY(guild,user))`,
		`INSERT INTO voice_activity VALUES('g1','member',3600,456)`,
		`CREATE TABLE utility_remind_jobs(id TEXT PRIMARY KEY,guild TEXT NOT NULL,user TEXT NOT NULL,message TEXT NOT NULL,due INTEGER NOT NULL,next_attempt INTEGER NOT NULL,attempts INTEGER NOT NULL DEFAULT 0,status TEXT NOT NULL DEFAULT 'pending',lease_until INTEGER NOT NULL DEFAULT 0)`,
		`INSERT INTO utility_remind_jobs(id,guild,user,message,due,next_attempt) VALUES('rem1','g1','member','remind me',789,789)`,
	}
	for _, statement := range statements {
		if _, err := s.SQL().Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := databaseMaintenance([]string{"backup", "-db", source, "-out", backup}); err != nil {
		t.Fatal(err)
	}
	if err := databaseMaintenance([]string{"restore", "-from", backup, "-out", restored}); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(restored)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	db := reopened.SQL()
	checks := []struct {
		query string
		want  string
	}{
		{"SELECT channel || ':' || message FROM welcome WHERE guild='g1'", "c1:hello"},
		{"SELECT category || ':' || support_role || ':' || ticket_counter FROM ticket_config WHERE guild='g1'", "cat:role:7"},
		{"SELECT guild || ':' || owner_id || ':' || ticket_num || ':' || status FROM tickets WHERE channel_id='ticket1'", "g1:owner:7:open"},
		{"SELECT total_seconds || ':' || last_active FROM voice_activity WHERE guild='g1' AND user='member'", "3600:456"},
		{"SELECT message || ':' || due || ':' || status FROM utility_remind_jobs WHERE id='rem1'", "remind me:789:pending"},
	}
	for _, check := range checks {
		var got string
		if err := db.QueryRow(check.query).Scan(&got); err != nil || got != check.want {
			t.Fatalf("query %q = %q, %v; want %q", check.query, got, err, check.want)
		}
	}
}

func TestDatabaseMaintenanceUsageDoesNotExposeArguments(t *testing.T) {
	secret := "very-secret-token"
	err := databaseMaintenance([]string{"backup", "-token", secret})
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("unexpected usage error: %v", err)
	}
}
