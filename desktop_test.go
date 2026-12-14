package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"personal-discord-bot/internal/storage"
	"testing"
)

func TestPortableMigrationKeepsOriginalAndTicket(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "stable")
	old := filepath.Join(root, "old")
	other := filepath.Join(root, "new")
	path := filepath.Join(old, "custom", "existing.db")
	st, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetTicketConfig(t.Context(), "guild", "category", "support"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	cfg := "DISCORD_TOKEN=fixture\nDB_PATH=custom/existing.db\n"
	if err := os.WriteFile(filepath.Join(old, ".env"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := chooseDataDir(home, old, other, func() (string, error) { return "", context.Canceled }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatal("cancel changed destination")
	}
	answers := []string{"1", "y"}
	got, err := chooseDataDir(home, old, other, func() (string, error) { a := answers[0]; answers = answers[1:]; return a, nil })
	if err != nil || got != home {
		t.Fatal(got, err)
	}
	if _, err := chooseDataDir(home, old, other, nil); err == nil {
		t.Fatal("silently picked one of two databases")
	}
	if got, err := chooseDataDir(home, other, other, nil); err != nil || got != home {
		t.Fatal(got, err)
	}
	for _, dir := range []string{home, old} {
		if b, err := os.ReadFile(filepath.Join(dir, ".env")); err != nil || string(b) != cfg {
			t.Fatal("config changed")
		}
		st, err := storage.Open(filepath.Join(dir, "custom", "existing.db"))
		if err != nil {
			t.Fatal(err)
		}
		ticket, err := st.GetTicketConfig(t.Context(), "guild")
		st.Close()
		if err != nil || ticket.Category != "category" || ticket.SupportRole != "support" {
			t.Fatal(ticket, err)
		}
	}
	if err := importLegacy(old, home); err == nil {
		t.Fatal("overwrote existing data")
	}
}
func TestExclusiveDataLock(t *testing.T) {
	dir := t.TempDir()
	lock, err := lockDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := lockDirectory(dir); err == nil {
		other.Close()
		t.Fatal("concurrent update")
	}
	lock.Close()
	again, err := lockDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
}

func TestReadOnlyLockStopsUpdateBeforeDownload(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DB_PATH", "")
	t.Setenv("DISCORD_TOKEN", "")
	path := filepath.Join(dir, ".discord-bot.lock")
	if err := os.WriteFile(path, []byte("original"), 0400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0600)
	if file, err := os.OpenFile(path, os.O_RDWR, 0); err == nil {
		file.Close()
		t.Skip("account can override read-only permissions")
	}
	if err := desktopUpgrade(t.Context(), []string{"update"}, dir, filepath.Join(dir, "bot")); !os.IsPermission(err) {
		t.Fatalf("expected update to stop at the lock: %v", err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "original" {
		t.Fatal("lock file modified")
	}
}
func TestBrokenLegacyDatabaseNeverPublished(t *testing.T) {
	old := t.TempDir()
	dest := filepath.Join(t.TempDir(), "app")
	if err := os.WriteFile(filepath.Join(old, ".env"), []byte("DISCORD_TOKEN=fixture\nDB_PATH=bad.db"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "bad.db"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := importLegacy(old, dest); err == nil {
		t.Fatal("accepted corrupt data")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("partial migration")
	}
}
