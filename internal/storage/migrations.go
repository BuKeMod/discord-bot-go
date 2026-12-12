package storage

import (
	"database/sql"
	"fmt"
)

// Append migrations in order. Version zero includes pre-versioned installations.
var migrations = []string{
	` CREATE TABLE IF NOT EXISTS welcome (guild TEXT PRIMARY KEY, channel TEXT NOT NULL, message TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS allowed_roles (guild TEXT NOT NULL, role TEXT NOT NULL, PRIMARY KEY(guild, role));
 CREATE TABLE IF NOT EXISTS log_channels (guild TEXT NOT NULL, log_type TEXT NOT NULL, channel TEXT NOT NULL, PRIMARY KEY(guild, log_type));
 CREATE TABLE IF NOT EXISTS warns (id TEXT PRIMARY KEY, guild TEXT NOT NULL, user TEXT NOT NULL, moderator TEXT NOT NULL, reason TEXT NOT NULL, created_at INTEGER NOT NULL);
 CREATE INDEX IF NOT EXISTS idx_warns_user ON warns(guild, user);
 CREATE TABLE IF NOT EXISTS ticket_config (guild TEXT PRIMARY KEY, category TEXT NOT NULL DEFAULT '', support_role TEXT NOT NULL DEFAULT '', ticket_counter INTEGER NOT NULL DEFAULT 0);
 CREATE TABLE IF NOT EXISTS tickets (channel_id TEXT PRIMARY KEY, guild TEXT NOT NULL, owner_id TEXT NOT NULL, ticket_num INTEGER NOT NULL, status TEXT NOT NULL DEFAULT 'open', created_at INTEGER NOT NULL);
 CREATE INDEX IF NOT EXISTS idx_tickets_owner ON tickets(guild, owner_id, status);
 CREATE TABLE IF NOT EXISTS guild_modules (guild TEXT NOT NULL, module TEXT NOT NULL, enabled INTEGER NOT NULL, PRIMARY KEY(guild, module));`,
	`CREATE TABLE ticket_archives (
 channel_id TEXT PRIMARY KEY REFERENCES tickets(channel_id),
 digest TEXT NOT NULL, latest_id TEXT NOT NULL, destination TEXT NOT NULL,
 closer TEXT NOT NULL, reason TEXT NOT NULL,
 sent INTEGER NOT NULL DEFAULT 0, parts INTEGER NOT NULL,
 archived INTEGER NOT NULL DEFAULT 0
 );`,
}

func migrate(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 0 || version > len(migrations) {
		return fmt.Errorf("unsupported database version %d", version)
	}
	for version < len(migrations) {
		if _, err := tx.Exec(migrations[version]); err != nil {
			return fmt.Errorf("migration %d: %w", version+1, err)
		}
		version++
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", version)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
