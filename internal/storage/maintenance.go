package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	maxPreMigrationSnapshots = 5
	preMigrationSnapshotAge  = 30 * 24 * time.Hour
)

// BackupDatabase creates a consistent SQLite snapshot at outPath. VACUUM INTO
// reads through SQLite, so committed pages in the WAL are included.
func BackupDatabase(dbPath, outPath string) error {
	if err := validateBackupPaths(dbPath, outPath); err != nil {
		return err
	}
	db, err := openDatabaseFile(dbPath, "rw")
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	if _, err := db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		return err
	}
	return snapshot(db, outPath)
}

func snapshot(db *sql.DB, outPath string) error {
	if err := requireUnusedDatabasePath(outPath); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0700); err != nil {
		return err
	}
	stage, err := os.CreateTemp(filepath.Dir(outPath), ".sqlite-backup-*")
	if err != nil {
		return err
	}
	stagePath := stage.Name()
	if err := stage.Close(); err != nil {
		_ = os.Remove(stagePath)
		return err
	}
	defer os.Remove(stagePath)

	if err := integrityCheck(db); err != nil {
		return fmt.Errorf("source database integrity check: %w", err)
	}
	if _, err := db.Exec("VACUUM INTO ?", stagePath); err != nil {
		return fmt.Errorf("create SQLite snapshot: %w", err)
	}
	check, err := openReadOnly(stagePath)
	if err != nil {
		return err
	}
	checkErr := integrityCheck(check)
	closeErr := check.Close()
	if checkErr != nil {
		return fmt.Errorf("backup integrity check: %w", checkErr)
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Chmod(stagePath, 0600); err != nil {
		return err
	}
	if err := os.Link(stagePath, outPath); err != nil {
		return err
	}
	return nil
}

// RestoreDatabase validates a backup and writes it to a previously unused path.
// It never replaces an existing database.
func RestoreDatabase(fromPath, outPath string) error {
	// Snapshotting already validates both ends and refuses occupied paths.
	return BackupDatabase(fromPath, outPath)
}

// SnapshotBeforeMigration preserves an existing database before its schema is
// upgraded. No snapshot is needed for a new or current-schema database.
func SnapshotBeforeMigration(dbPath string) error {
	info, err := os.Stat(dbPath)
	if errors.Is(err, os.ErrNotExist) || (err == nil && info.Size() == 0) {
		return nil
	}
	if err != nil {
		return err
	}
	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	out := dbPath + ".pre-migration-" + stamp + ".bak"
	if err := BackupDatabase(dbPath, out); err != nil {
		return err
	}
	return PrunePreMigrationSnapshots(dbPath, time.Now().UTC())
}

// PrunePreMigrationSnapshots keeps at most five matching snapshots and removes
// matching snapshots older than 30 days. Other files in the directory are untouched.
func PrunePreMigrationSnapshots(dbPath string, now time.Time) error {
	dir := filepath.Dir(dbPath)
	base := filepath.Base(dbPath) + ".pre-migration-"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	matches := make([]string, 0)
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, base) || !strings.HasSuffix(name, ".bak") {
			continue
		}
		stamp := strings.TrimSuffix(strings.TrimPrefix(name, base), ".bak")
		if _, err := time.Parse("20060102T150405.000000000Z", stamp); err == nil && entry.Type().IsRegular() {
			matches = append(matches, filepath.Join(dir, name))
		}
	}
	sort.Strings(matches)
	cutoff := now.Add(-preMigrationSnapshotAge)
	kept := make([]string, 0, maxPreMigrationSnapshots)
	for i := len(matches) - 1; i >= 0; i-- {
		path := matches[i]
		info, err := os.Stat(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
		if info.ModTime().Before(cutoff) || len(kept) >= maxPreMigrationSnapshots {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}
		kept = append(kept, path)
	}
	return nil
}

func validateBackupPaths(source, destination string) error {
	if strings.TrimSpace(source) == "" || strings.TrimSpace(destination) == "" {
		return errors.New("source and destination paths are required")
	}
	info, err := os.Stat(source)
	if err != nil {
		return fmt.Errorf("open database for backup: %w", err)
	}
	if info.Size() == 0 {
		return errors.New("source database is empty")
	}
	sourceAbs, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	destinationAbs, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	if strings.EqualFold(filepath.Clean(sourceAbs), filepath.Clean(destinationAbs)) {
		return errors.New("source and destination must be different paths")
	}
	// SQLite may discard these files on checkpoint or close. Reserve the
	// suffixes even through directory aliases and Windows path normalization.
	name := strings.ToLower(strings.TrimRight(filepath.Base(destinationAbs), " ."))
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		if strings.HasSuffix(name, suffix) {
			return errors.New("SQLite sidecar cannot be a backup or restore destination")
		}
	}
	return nil
}

func requireUnusedDatabasePath(path string) error {
	for _, candidate := range []string{path, path + "-wal", path + "-shm", path + "-journal"} {
		if _, err := os.Lstat(candidate); err == nil {
			return fmt.Errorf("database destination already exists: %s", candidate)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func openReadOnly(path string) (*sql.DB, error) {
	return openDatabaseFile(path, "ro")
}

func openDatabaseFile(path, mode string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// A lexical clean of link/../file can select a different database on Unix.
	if strings.Contains(filepath.ToSlash(path), "../") && filepath.Clean(path) != path {
		parent, _ := filepath.Split(path)
		original, err := os.Stat(parent)
		if err != nil {
			return nil, err
		}
		target, err := os.Stat(filepath.Dir(abs))
		if err != nil || !os.SameFile(original, target) {
			return nil, fmt.Errorf("ambiguous database path %q", path)
		}
	}
	dsn := "file:" + url.PathEscape(filepath.ToSlash(abs)) + "?mode=" + mode
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func integrityCheck(db *sql.DB) error {
	rows, err := db.Query("PRAGMA integrity_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	var result string
	count := 0
	for rows.Next() {
		if err := rows.Scan(&result); err != nil {
			return err
		}
		count++
		if result != "ok" {
			return fmt.Errorf("SQLite reported %q", result)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("expected one integrity result, got %d", count)
	}
	return nil
}

// CheckDatabase inspects existing data without migrations. Do not expose
// integrity_check details, which may contain private application data.
func CheckDatabase(path string) error {
	db, err := openReadOnly(path)
	if err != nil {
		return errors.New("SQLite could not be opened read-only")
	}
	defer db.Close()
	if integrityCheck(db) != nil {
		return errors.New("SQLite integrity check failed")
	}
	var found int
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM guild_modules)").Scan(&found); err != nil {
		return errors.New("SQLite guild_modules is unavailable")
	}
	return nil
}
