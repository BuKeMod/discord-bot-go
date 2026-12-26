package storage

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBackupAndRestoreIncludeWALAndRequireNewDestination(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "bot.db")
	backup := filepath.Join(dir, "backup", "bot.db")
	restored := filepath.Join(dir, "restore", "bot.db")
	s, err := Open(source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SQL().Exec(`CREATE TABLE persisted(value TEXT); INSERT INTO persisted VALUES('committed in WAL');`); err != nil {
		t.Fatal(err)
	}
	if err := BackupDatabase(source, backup); err != nil {
		t.Fatal(err)
	}
	if err := RestoreDatabase(backup, restored); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := s.SQL().QueryRow("SELECT value FROM persisted").Scan(&got); err != nil || got != "committed in WAL" {
		t.Fatalf("source value = %q, %v", got, err)
	}
	restoredDB, err := sql.Open("sqlite", restored)
	if err != nil {
		t.Fatal(err)
	}
	defer restoredDB.Close()
	if err := restoredDB.QueryRow("SELECT value FROM persisted").Scan(&got); err != nil || got != "committed in WAL" {
		t.Fatalf("restored value = %q, %v", got, err)
	}
	if err := RestoreDatabase(backup, restored); err == nil {
		t.Fatal("restore overwrote an existing destination")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenSnapshotsBeforePendingMigration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "core #100%.db")
	db, err := OpenBaseline(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL().Exec("CREATE TABLE marker(value TEXT); INSERT INTO marker VALUES('before migration')"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	matches, err := filepath.Glob(path + ".pre-migration-*.bak")
	if err != nil || len(matches) != 1 {
		t.Fatalf("pre-migration snapshots = %v, %v", matches, err)
	}
	backup, err := OpenBaseline(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var got string
	if err := backup.SQL().QueryRow("SELECT value FROM marker").Scan(&got); err != nil || got != "before migration" {
		t.Fatalf("snapshot marker = %q, %v", got, err)
	}
}

func TestPrunePreMigrationSnapshots(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bot.db")
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 7; i++ {
		path := dbPath + ".pre-migration-" + now.Add(time.Duration(i)*time.Second).Format("20060102T150405.000000000Z") + ".bak"
		if err := os.WriteFile(path, []byte("snapshot"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now.Add(-31*24*time.Hour), now.Add(-31*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	keep := dbPath + ".pre-migration-" + now.Format("20060102T150405.000000000Z") + ".bak"
	if err := os.Chtimes(keep, now, now); err != nil {
		t.Fatal(err)
	}
	if err := PrunePreMigrationSnapshots(dbPath, now); err != nil {
		t.Fatal(err)
	}
	matches, err := filepath.Glob(dbPath + ".pre-migration-*.bak")
	if err != nil || len(matches) != 1 || matches[0] != keep {
		t.Fatalf("retained snapshots = %v, %v", matches, err)
	}
}

func TestRestoreRejectsDamagedAndOccupiedPaths(t *testing.T) {
	dir := t.TempDir()
	damaged := filepath.Join(dir, "damaged.db")
	if err := os.WriteFile(damaged, []byte("not a database"), 0600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "restored.db")
	if RestoreDatabase(damaged, dest) == nil {
		t.Fatal("restored corrupt input")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("published a broken copy")
	}
	dbPath := filepath.Join(dir, "source.db")
	db, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		path := dest + suffix + ".db"
		if err := os.WriteFile(path+suffix, []byte("stale"), 0600); err != nil {
			t.Fatal(err)
		}
		if RestoreDatabase(dbPath, path) == nil {
			t.Fatalf("overlooked stale %s", suffix)
		}
	}
}

func TestGeneralLogsRollbackOnFailure(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SetLogChannel(t.Context(), "g", "all", "old"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLogChannel(t.Context(), "g", "ticket", "old"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SQL().Exec("CREATE TRIGGER reject_member BEFORE INSERT ON log_channels WHEN NEW.log_type='member' BEGIN SELECT RAISE(ABORT,'fixture'); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGeneralLogChannel(t.Context(), "g", "new"); err == nil {
		t.Fatal("expected failure")
	}
	channels, err := s.AllLogChannels(t.Context(), "g")
	if err != nil || len(channels) != 5 {
		t.Fatal(channels, err)
	}
	for _, id := range channels {
		if id != "old" {
			t.Fatal("partially updated logs")
		}
	}
}

func TestBulkLogSettingPreservesDedicatedTicketDestination(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	if err := s.SetLogChannel(ctx, "g", "ticket", "private"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLogChannel(ctx, "g", "all", "general"); err != nil {
		t.Fatal(err)
	}
	channels, err := s.AllLogChannels(ctx, "g")
	if err != nil || channels["ticket"] != "private" || channels["mod"] != "general" || channels["message"] != "general" {
		t.Fatalf("dedicated destination changed: %v, %v", channels, err)
	}
}
