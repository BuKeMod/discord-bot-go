package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/storage"
	"personal-discord-bot/internal/upgrade"
)

func desktopUpgrade(ctx context.Context, args []string, dir, exe string) error {
	if os.Getenv("DB_PATH") != "" || os.Getenv("DISCORD_TOKEN") != "" {
		return errors.New("desktop update requires file settings without DB_PATH or DISCORD_TOKEN environment overrides")
	}
	lock, err := lockDirectory(dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	env := filepath.Join(dir, ".env")
	cfg, err := config.LoadFile(env)
	if err != nil {
		return fmt.Errorf("check --data-dir and .env: %w", err)
	}
	db := cfg.DBPath
	if !filepath.IsAbs(db) {
		db = filepath.Join(dir, db)
	}
	if info, e := os.Stat(db); e != nil || info.Size() == 0 || !info.Mode().IsRegular() {
		return fmt.Errorf("missing or empty database: %s", db)
	}
	if exe == db || db == env {
		return errors.New("invalid database location")
	}
	layout := upgrade.Layout{Binary: exe, Config: env, DB: db, Root: filepath.Join(dir, "backups", "versions")}
	if args[0] == "rollback" {
		prev, err := layout.Previous()
		if err != nil {
			return fmt.Errorf("no previous version: %w", err)
		}
		undo, err := layout.Snapshot()
		if err != nil {
			return err
		}
		if err = layout.Apply("", prev, undo); err != nil {
			return err
		}
		fmt.Println("ย้อนรุ่นแล้ว เปิดบอทใหม่ได้ สำเนาก่อนย้อนรุ่นอยู่ที่", undo)
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	stage, err := os.MkdirTemp(filepath.Dir(exe), ".upgrade-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	var candidate string
	switch {
	case len(args) == 1:
		candidate, err = upgrade.Fetch(ctx, &http.Client{Timeout: 2 * time.Minute}, upgrade.OfficialReleaseURL, releaseVersion, stage)
	case len(args) == 2 && args[1] == "--require-provenance":
		candidate, err = upgrade.FetchWithProvenance(ctx, &http.Client{Timeout: 2 * time.Minute}, releaseVersion, stage)
	case len(args) == 3:
		candidate, err = upgrade.Verify(ctx, args[1], args[2], releaseVersion, stage)
	default:
		return errors.New("usage: update [--require-provenance | BINARY SHA256SUMS]")
	}
	if err != nil {
		return err
	}
	// Check migrations against a consistent copy. The live DB is never opened by
	// the new version before preflight succeeds.
	probe := filepath.Join(stage, "probe.db")
	if err = storage.BackupDatabase(db, probe); err != nil {
		return err
	}
	mode := "-doctor"
	if len(args) == 3 {
		mode = "-check"
	}
	check := exec.CommandContext(ctx, candidate, mode, "-env-file", env, "-probe-db", probe)
	check.Stdout = os.Stdout
	check.Stderr = os.Stderr
	if err = check.Run(); err != nil {
		return fmt.Errorf("update preflight failed, original retained: %w", err)
	}
	undo, err := layout.Snapshot()
	if err != nil {
		return err
	}
	if err = layout.Apply(candidate, "", undo); err != nil {
		return err
	}
	fmt.Println("อัปเดตแล้ว เปิดบอทใหม่ได้ สำเนารุ่นเดิมอยู่ที่", undo)
	return nil
}
