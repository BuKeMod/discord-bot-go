package storage

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestUpgradeLegacyCopyAndRestart(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "old.db")
	db, err := sql.Open("sqlite", original)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE guild_modules(guild TEXT NOT NULL,module TEXT NOT NULL,enabled INTEGER NOT NULL, PRIMARY KEY(guild,module));
 INSERT INTO guild_modules VALUES ('a','tickets',0),('b','tickets',1);
 CREATE TABLE tickets(channel_id TEXT PRIMARY KEY,guild TEXT NOT NULL,owner_id TEXT NOT NULL,ticket_num INTEGER NOT NULL,status TEXT NOT NULL,created_at INTEGER NOT NULL);
 INSERT INTO tickets VALUES('ch','a','owner',5,'open',1);`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "copy.db")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		for guild, want := range map[string]bool{"a": false, "b": true} {
			got, err := s.ModuleEnabled(t.Context(), guild, "tickets")
			if err != nil || got != want {
				t.Fatalf("guild %s: %t %v", guild, got, err)
			}
		}
		ticket, err := s.GetTicket(t.Context(), "ch")
		if err != nil || ticket == nil || ticket.Guild != "a" || ticket.TicketNum != 5 {
			t.Fatalf("legacy ticket: %+v %v", ticket, err)
		}
		var version int
		if err := s.SQL().QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != len(migrations) {
			t.Fatalf("unexpected schema %d %v", version, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMigrationFailureRollsBackVersion(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE ticket_archives (legacy TEXT)"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err == nil {
		t.Fatal("schema conflict was ignored")
	}
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 0 {
		t.Fatalf("version after rollback: %d %v", version, err)
	}
	if _, err := db.Exec("PRAGMA user_version=9999"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err == nil {
		t.Fatal("newer schema accepted")
	}
}
