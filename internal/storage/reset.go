package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	"modernc.org/sqlite"
)

// ResetDatabase keeps the same SQLite connection exclusively locked from
// snapshot through reset so no committed write can outlive its backup.
func ResetDatabase(ctx context.Context, path, backup, confirmation string) error {
	if confirmation != "RESET" {
		return errors.New("ยกเลิกการล้างข้อมูลทั้งหมด หากยืนยันให้หยุดบอทแล้วระบุ -confirm RESET")
	}
	if err := validateBackupPaths(path, backup); err != nil {
		return err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(filepath.ToSlash(abs))+"?mode=rw")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, "PRAGMA locking_mode=EXCLUSIVE; BEGIN EXCLUSIVE; COMMIT"); err != nil {
		return fmt.Errorf("stop the bot and close other database connections before reset: %w", err)
	}
	if err := snapshot(db, backup); err != nil {
		return fmt.Errorf("reset backup: %w", err)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	// Restore a fresh database atomically through SQLite, including WAL handling.
	return conn.Raw(func(driver any) error {
		restore, err := driver.(interface {
			NewRestore(string) (*sqlite.Backup, error)
		}).NewRestore(":memory:")
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return errors.Join(ctx.Err(), restore.Finish())
		}
		_, err = restore.Step(-1)
		return errors.Join(err, restore.Finish())
	})
}
