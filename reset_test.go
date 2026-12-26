package main

import (
	"bytes"
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func legacyResetFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA user_version=1;
 CREATE TABLE old(id INTEGER PRIMARY KEY AUTOINCREMENT,message TEXT);
 INSERT INTO old(message) VALUES('remember me')`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path, filepath.Join(dir, "snapshot.db")
}

func requireLegacyMessage(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(filepath.ToSlash(path))+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var message string
	if err := db.QueryRow("SELECT message FROM old WHERE id=1").Scan(&message); err != nil || message != "remember me" {
		t.Fatalf("legacy message = %q, err = %v", message, err)
	}
}

func TestResetRejectsAmbiguousSource(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows normalizes .. before resolving directory links")
	}
	first, backup := legacyResetFixture(t)
	second, _ := legacyResetFixture(t)
	child := filepath.Join(filepath.Dir(second), "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(filepath.Dir(first), "link")
	if err := os.Symlink(child, link); err != nil {
		t.Fatal(err)
	}
	path := link + "/../legacy.db"
	if err := launch(t.Context(), []string{"reset", "-db", path, "-backup", backup, "-confirm", "RESET"}); err == nil {
		t.Error("reset accepted an ambiguous source")
	}
	requireLegacyMessage(t, first)
	requireLegacyMessage(t, second)
}

func TestResetVerifiedRecovery(t *testing.T) {
	path, backup := legacyResetFixture(t)
	if runtime.GOOS != "windows" {
		backup = path + "?before"
	}
	if err := launch(t.Context(), []string{"status", "-db", path}); err == nil || !strings.Contains(err.Error(), "legacy") {
		t.Fatalf("expected legacy status, got %v", err)
	}
	if err := launch(t.Context(), []string{"reset", "-db", path, "-backup", backup, "-confirm", "RESET"}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := databaseStatus([]string{"-db", path}, &out); err != nil || out.String() != "empty\n" {
		t.Fatalf("status = %s, %v", out.String(), err)
	}
	requireLegacyMessage(t, backup)
	restored := filepath.Join(t.TempDir(), "restored.db")
	if err := launch(t.Context(), []string{"restore", "-from", backup, "-out", restored}); err != nil {
		t.Fatal(err)
	}
	requireLegacyMessage(t, restored)
}

func TestResetRejectsSidecarBackup(t *testing.T) {
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		t.Run(suffix, func(t *testing.T) {
			path, _ := legacyResetFixture(t)
			if err := launch(t.Context(), []string{"reset", "-db", path, "-backup", path + suffix, "-confirm", "RESET"}); err == nil {
				t.Error("accepted SQLite sidecar as backup")
			}
			requireLegacyMessage(t, path)
		})
	}
}

func TestResetCancellation(t *testing.T) {
	path, backup := legacyResetFixture(t)
	args := []string{"reset", "-db", path, "-backup", backup}
	for _, confirmation := range [][]string{nil, {"-confirm", "no"}, {"-confirm", "no", "-confirm", "RESET"}} {
		if err := launch(t.Context(), append(args, confirmation...)); err == nil {
			t.Fatal("reset without unambiguous confirmation")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := launch(ctx, append(args, "-confirm", "RESET")); err == nil {
		t.Fatal("canceled reset succeeded")
	}
	requireLegacyMessage(t, path)
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatalf("backup after cancellation: %v", err)
	}
}

func TestResetCannotReuseDamagedOrStaleSnapshot(t *testing.T) {
	for _, kind := range []string{"damaged", "stale"} {
		t.Run(kind, func(t *testing.T) {
			path, backup := legacyResetFixture(t)
			if err := launch(t.Context(), []string{"backup", "-db", path, "-out", backup}); err != nil {
				t.Fatal(err)
			}
			requireLegacyMessage(t, backup)
			if kind == "damaged" {
				if err := os.WriteFile(backup, []byte("corrupt"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := launch(t.Context(), []string{"restore", "-from", backup, "-out", filepath.Join(t.TempDir(), "restored.db")}); err == nil {
					t.Fatal("restored a damaged snapshot")
				}
			}
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec("INSERT INTO old(message) VALUES('newer')"); err != nil {
				db.Close()
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(backup)
			if err != nil {
				t.Fatal(err)
			}
			if err := launch(t.Context(), []string{"reset", "-db", path, "-backup", backup, "-confirm", "RESET"}); err == nil {
				t.Fatal("accepted preexisting backup")
			}
			after, err := os.ReadFile(backup)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("overwrote backup: %v", err)
			}
			db, err = sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var message string
			if err := db.QueryRow("SELECT message FROM old WHERE id=2").Scan(&message); err != nil || message != "newer" {
				t.Fatalf("lost latest write: %q, %v", message, err)
			}
		})
	}
}

func TestResetRequiresNonemptySource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.db")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := launch(t.Context(), []string{"reset", "-db", path, "-backup", path + ".bak", "-confirm", "RESET"}); err == nil {
		t.Fatal("accepted empty source")
	}
}

func TestResetRefusesActiveWriter(t *testing.T) {
	path, backup := legacyResetFixture(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("INSERT INTO old(message) VALUES('pending')"); err != nil {
		t.Fatal(err)
	}
	if err := launch(t.Context(), []string{"reset", "-db", path, "-backup", backup, "-confirm", "RESET"}); err == nil {
		t.Fatal("reset with active writer")
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	requireLegacyMessage(t, path)
}
