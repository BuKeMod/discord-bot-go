package storage

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
)

const BaselineGeneration = 1

// DatabaseStatus checks baseline compatibility in one read-only snapshot.
// supported includes core and installed feature IDs, regardless of guild toggles.
func DatabaseStatus(path string, supported map[string]int64) (string, error) {
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	db, err := openReadOnly(path)
	if err != nil {
		return "", err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	return databaseStatus(tx, supported, nil)
}

// When provided, history receives the latest recorded version of each owner.
func databaseStatus(tx *sql.Tx, supported, history map[string]int64) (string, error) {
	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return "", err
	}
	var objects int
	var hasHistory bool
	if err := tx.QueryRow(`SELECT count(*), count(*) FILTER (WHERE type='table' AND name='schema_migrations') > 0 FROM sqlite_schema`).Scan(&objects, &hasHistory); err != nil {
		return "", err
	}
	if version == 0 && objects == 0 {
		return "empty", nil
	}
	const recovery = "upgrade the bot or restore a compatible bot and verified snapshot together"
	if !hasHistory || version < BaselineGeneration {
		return "", fmt.Errorf("legacy or incompatible database (user_version=%d, supported=%d): use backup -db PATH -out NEW_PATH and verify the copy before starting with a new database", version, BaselineGeneration)
	}
	future := version > BaselineGeneration
	rows, err := tx.Query(`SELECT module,min(version),max(version),count(DISTINCT version) FROM schema_migrations GROUP BY module ORDER BY module`)
	if err != nil {
		if future {
			return "", fmt.Errorf("newer baseline (user_version=%d, supported=%d): %s: %w", version, BaselineGeneration, recovery, err)
		}
		return "", fmt.Errorf("invalid migration history; verify a backup: %w", err)
	}
	defer rows.Close()
	var details strings.Builder
	var core, newer, incomplete bool
	for rows.Next() {
		var owner string
		var first, recorded, count int64
		if err := rows.Scan(&owner, &first, &recorded, &count); err != nil {
			return "", fmt.Errorf("invalid migration history; verify a backup: %w", err)
		}
		if owner == "" || first <= 0 {
			return "", fmt.Errorf("invalid migration history for %q recorded=%d; verify a backup", owner, first)
		}
		if owner == "core" {
			core = true
		}
		if history != nil {
			history[owner] = recorded
		}
		fmt.Fprintf(&details, "\n%q recorded=%d", owner, recorded)
		limit, installed := supported[owner]
		if !installed {
			details.WriteString(" (warning: not installed)")
			continue
		}
		fmt.Fprintf(&details, " supported=%d", limit)
		if count != recorded {
			incomplete = true
			details.WriteString(" (incomplete migration history; verify a backup)")
		}
		if recorded > limit {
			newer = true
			details.WriteString(" (newer)")
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if future {
		return "", fmt.Errorf("newer baseline (user_version=%d, supported=%d): %s%s", version, BaselineGeneration, recovery, details.String())
	}
	if !core {
		return "", fmt.Errorf("missing core history; verify a backup before proceeding%s", details.String())
	}
	if newer {
		return "", fmt.Errorf("newer database (user_version=%d): %s%s", version, recovery, details.String())
	}
	if incomplete {
		return "", fmt.Errorf("invalid migration history%s", details.String())
	}
	return fmt.Sprintf("supported (user_version=%d)%s", version, details.String()), nil
}
