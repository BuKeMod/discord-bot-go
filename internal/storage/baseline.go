package storage

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Migrations is an owner's append-only sequence of transactional SQL.
// Steps[0] is version 1. Module is the stable descriptor ID, independent of guild toggles.
type Migrations struct {
	Module string
	Steps  []string
}

const coreV1 = `
CREATE TABLE guild_modules (guild TEXT NOT NULL, module TEXT NOT NULL, enabled INTEGER NOT NULL, PRIMARY KEY(guild, module));
CREATE TABLE allowed_roles (guild TEXT NOT NULL, role TEXT NOT NULL, PRIMARY KEY(guild, role));
CREATE TABLE log_channels (guild TEXT NOT NULL, log_type TEXT NOT NULL, channel TEXT NOT NULL, PRIMARY KEY(guild, log_type));`

const coreV2 = `
CREATE TABLE guild_module_restrictions (guild TEXT NOT NULL, module TEXT NOT NULL, restricted INTEGER NOT NULL CHECK(restricted IN (0,1)), PRIMARY KEY(guild,module));
CREATE TABLE guild_module_restriction_audit (id INTEGER PRIMARY KEY AUTOINCREMENT, actor TEXT NOT NULL, changed_at TEXT NOT NULL, guild TEXT NOT NULL, module TEXT NOT NULL, was_restricted INTEGER NOT NULL CHECK(was_restricted IN (0,1)), is_restricted INTEGER NOT NULL CHECK(is_restricted IN (0,1)));`

const coreV3 = `
CREATE TABLE guild_module_versions (guild TEXT NOT NULL, module TEXT NOT NULL, version INTEGER NOT NULL CHECK(version >= 0), PRIMARY KEY(guild,module));`

const coreV4 = `
CREATE TABLE admin_log_config (guild TEXT PRIMARY KEY NOT NULL, channel TEXT NOT NULL, staff_role TEXT NOT NULL DEFAULT '');`

// InstalledDatabaseStatus checks exactly the migration versions used by Open.
func InstalledDatabaseStatus(path string) (string, error) {
	_, supported, err := migrationCatalog(installedMigrations())
	if err != nil {
		return "", err
	}
	return DatabaseStatus(path, supported)
}

func migrationCatalog(features []Migrations) ([]Migrations, map[string]int64, error) {
	owners := append([]Migrations{{Module: "core", Steps: []string{coreV1, coreV2, coreV3, coreV4}}}, features...)
	slices.SortFunc(owners[1:], func(a, b Migrations) int { return cmp.Compare(a.Module, b.Module) })

	supported := make(map[string]int64, len(owners))
	for _, owner := range owners {
		if strings.TrimSpace(owner.Module) == "" || len(owner.Steps) == 0 {
			return nil, nil, fmt.Errorf("invalid migration owner or empty sequence: %q", owner.Module)
		}
		if _, exists := supported[owner.Module]; exists {
			return nil, nil, fmt.Errorf("duplicate migration owner %q", owner.Module)
		}
		supported[owner.Module] = int64(len(owner.Steps))
	}
	return owners, supported, nil
}

// OpenBaseline installs or upgrades the supplied catalog before returning the store.
func OpenBaseline(path string, features ...Migrations) (*Store, error) {
	owners, supported, err := migrationCatalog(features)
	if err != nil {
		return nil, err
	}
	// Even closing a writable SQLite connection can checkpoint a legacy WAL.
	// Check existing files read-only first and recheck inside the migration transaction.
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		if _, err := DatabaseStatus(path, supported); err != nil {
			return nil, err
		}
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := openDatabaseFile(path, "rwc")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec("PRAGMA busy_timeout=5000")
	if err == nil {
		err = installBaseline(db, path, owners, supported)
	}
	if err == nil {
		_, err = db.Exec("PRAGMA journal_mode=WAL")
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	store := &Store{db: db}
	restrictions, err := store.GuildModuleRestrictions(context.Background())
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("load owner restrictions: %w", err)
	}
	store.ownerPolicy.Store(&restrictionSnapshot{groups: restrictions})
	return store, nil
}

func installBaseline(db *sql.DB, path string, owners []Migrations, supported map[string]int64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	history := make(map[string]int64)
	if _, err := databaseStatus(tx, supported, history); err != nil {
		return err
	}
	for _, module := range slices.Sorted(maps.Keys(history)) {
		if _, installed := supported[module]; !installed {
			slog.Warn("feature not installed; preserving tables, data and migration history", "module", module, "recorded", history[module])
		}
	}
	// Keep this read snapshot until commit. A concurrent writer invalidates our
	// upgrade instead of letting us apply migrations to a different state.
	if !slices.ContainsFunc(owners, func(owner Migrations) bool {
		return history[owner.Module] < supported[owner.Module]
	}) {
		return tx.Commit()
	}
	if err := SnapshotBeforeMigration(path); err != nil {
		return fmt.Errorf("pre-migration backup: %w", err)
	}
	if len(history) == 0 {
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version=%d;
		CREATE TABLE schema_migrations (module TEXT NOT NULL, version INTEGER NOT NULL, PRIMARY KEY(module, version));`, BaselineGeneration)); err != nil {
			return err
		}
	}
	for _, owner := range owners {
		for i := int(history[owner.Module]); i < len(owner.Steps); i++ {
			step := owner.Steps[i]
			if _, err := tx.Exec(step); err != nil {
				return fmt.Errorf("migrate %s version %d: %w", owner.Module, i+1, err)
			}
			if _, err := tx.Exec("INSERT INTO schema_migrations(module,version) VALUES(?,?)", owner.Module, i+1); err != nil {
				return fmt.Errorf("record %s version %d: %w", owner.Module, i+1, err)
			}
		}
	}
	return tx.Commit()
}
