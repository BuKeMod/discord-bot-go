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
	`CREATE TABLE ticket_openings (
 guild TEXT NOT NULL, owner_id TEXT NOT NULL, ticket_num INTEGER NOT NULL, created_at INTEGER NOT NULL,
 attempted_at INTEGER NOT NULL DEFAULT 0, welcome_started INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(guild,owner_id)
 );`,
	`CREATE TABLE ticket_archive_deliveries (
 channel_id TEXT NOT NULL REFERENCES tickets(channel_id), delivery_key TEXT NOT NULL,
 started_at INTEGER NOT NULL, message_id TEXT NOT NULL DEFAULT '', PRIMARY KEY(channel_id,delivery_key)
 );
 CREATE TABLE ticket_delete_intents (channel_id TEXT PRIMARY KEY REFERENCES tickets(channel_id), guild TEXT NOT NULL);
 CREATE TRIGGER ticket_delete_intent_closed AFTER UPDATE OF status ON tickets WHEN NEW.status='closed' BEGIN
   DELETE FROM ticket_delete_intents WHERE channel_id=NEW.channel_id;
   DELETE FROM ticket_openings WHERE guild=NEW.guild AND owner_id=NEW.owner_id AND ticket_num=NEW.ticket_num;
 END;`,
	`ALTER TABLE ticket_config ADD COLUMN panel_channel_id TEXT NOT NULL DEFAULT '';
 ALTER TABLE ticket_config ADD COLUMN transcript_channel_id TEXT NOT NULL DEFAULT '';
 ALTER TABLE ticket_config ADD COLUMN log_channel_id TEXT NOT NULL DEFAULT '';
 ALTER TABLE ticket_config ADD COLUMN archive_policy TEXT NOT NULL DEFAULT '';
 ALTER TABLE ticket_config ADD COLUMN send_owner_copy INTEGER NOT NULL DEFAULT 0;`,
	`INSERT OR IGNORE INTO ticket_config(guild,archive_policy)
	 SELECT guild,'no_archive' FROM guild_modules WHERE module='ticket_no_archive' AND enabled=1;
	INSERT OR IGNORE INTO ticket_config(guild,category,support_role,ticket_counter)
 SELECT guild,'','',0 FROM log_channels WHERE log_type='ticket';
 UPDATE ticket_config SET transcript_channel_id=COALESCE((SELECT channel FROM log_channels WHERE guild=ticket_config.guild AND log_type='ticket'),''),
 archive_policy=CASE WHEN EXISTS(SELECT 1 FROM guild_modules WHERE guild=ticket_config.guild AND module='ticket_no_archive' AND enabled=1) THEN 'no_archive'
 WHEN EXISTS(SELECT 1 FROM log_channels WHERE guild=ticket_config.guild AND log_type='ticket') THEN 'guild'
 WHEN EXISTS(SELECT 1 FROM guild_modules WHERE guild=ticket_config.guild AND module='tickets' AND enabled=1) THEN 'legacy_dm' ELSE archive_policy END,
 send_owner_copy=1
 WHERE EXISTS(SELECT 1 FROM guild_modules WHERE guild=ticket_config.guild AND module='tickets' AND enabled=1)
	 OR EXISTS(SELECT 1 FROM log_channels WHERE guild=ticket_config.guild AND log_type='ticket');
	UPDATE ticket_config SET archive_policy='no_archive' WHERE guild IN (SELECT guild FROM guild_modules WHERE module='ticket_no_archive' AND enabled=1);`,
	`UPDATE ticket_config SET archive_policy='archive' WHERE archive_policy='';`,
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
