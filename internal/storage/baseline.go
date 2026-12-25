package storage

import (
	"cmp"
	"database/sql"
	"fmt"
	"log/slog"
	"maps"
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

// OpenBaseline installs a fresh database or reopens a current one.
// Existing databases needing migrations must wait for the verified backup path.
func OpenBaseline(path string, features ...Migrations) (*Store, error) {
	owners := append([]Migrations{{Module: "core", Steps: []string{coreV1}}}, features...)
	slices.SortFunc(owners[1:], func(a, b Migrations) int { return cmp.Compare(a.Module, b.Module) })

	db, err := openDatabaseFile(path, "rwc")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := installBaseline(db, owners); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func installBaseline(db *sql.DB, owners []Migrations) error {
	supported := make(map[string]int64, len(owners))
	for _, owner := range owners {
		if strings.TrimSpace(owner.Module) == "" || len(owner.Steps) == 0 {
			return fmt.Errorf("invalid migration owner or empty sequence: %q", owner.Module)
		}
		if _, exists := supported[owner.Module]; exists {
			return fmt.Errorf("duplicate migration owner %q", owner.Module)
		}
		supported[owner.Module] = int64(len(owner.Steps))
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	history := make(map[string]int64)
	if _, err := databaseStatus(tx, supported, history); err != nil {
		return err
	}
	if len(history) != 0 {
		for _, module := range slices.Sorted(maps.Keys(history)) {
			if _, installed := supported[module]; !installed {
				slog.Warn("feature not installed; preserving tables, data and migration history", "module", module, "recorded", history[module])
			}
		}
		for _, owner := range owners {
			if history[owner.Module] != supported[owner.Module] {
				return fmt.Errorf("%s requires migration; a verified backup is required", owner.Module)
			}
		}
		return tx.Commit()
	}

	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version=%d;
		CREATE TABLE schema_migrations (module TEXT NOT NULL, version INTEGER NOT NULL, PRIMARY KEY(module, version));`, BaselineGeneration)); err != nil {
		return err
	}
	for _, owner := range owners {
		for i, step := range owner.Steps {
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
