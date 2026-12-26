package schema

const ID = "ticket"

func Steps() []string {
	return []string{v1, v2, v3}
}

// v3 stores one durable Admin Log incident for each ticket recovery lifecycle.
const v3 = `
CREATE TABLE ticket_recovery_incidents (
 channel_id TEXT PRIMARY KEY REFERENCES tickets(channel_id),
 guild TEXT NOT NULL,
 status TEXT NOT NULL CHECK(status IN ('review','recovering','resolved')),
 admin_channel_id TEXT NOT NULL DEFAULT '',
 message_id TEXT NOT NULL DEFAULT '',
 notification_pending INTEGER NOT NULL DEFAULT 1,
 notification_attempts INTEGER NOT NULL DEFAULT 0,
 create_uncertain INTEGER NOT NULL DEFAULT 0,
 created_at INTEGER NOT NULL,
 updated_at INTEGER NOT NULL
);
CREATE INDEX idx_ticket_recovery_pending ON ticket_recovery_incidents(notification_pending, updated_at);`

// v2 replaces the two legacy ticket mode toggles with a single stored choice.
// Retain all owner denials before removing those guild toggle rows.
const v2 = `
INSERT INTO guild_module_restrictions(guild,module,restricted)
 SELECT guild,'ticket_archive_channel',1 FROM guild_module_restrictions WHERE module='ticket_transcripts' AND restricted=1
 ON CONFLICT(guild,module) DO UPDATE SET restricted=1;
INSERT INTO guild_module_restrictions(guild,module,restricted)
 SELECT guild,'ticket_archive_dm',1 FROM guild_module_restrictions WHERE module='ticket_transcripts' AND restricted=1
 ON CONFLICT(guild,module) DO UPDATE SET restricted=1;
INSERT INTO guild_module_restrictions(guild,module,restricted)
 SELECT guild,'ticket_archive_no_archive',1 FROM guild_module_restrictions WHERE module='ticket_no_archive' AND restricted=1
 ON CONFLICT(guild,module) DO UPDATE SET restricted=1;
INSERT INTO guild_module_restriction_audit(actor,changed_at,guild,module,was_restricted,is_restricted)
 SELECT 'migration:ticket_archive_policy',strftime('%Y-%m-%dT%H:%M:%fZ','now'),r.guild,r.module,0,1
 FROM guild_module_restrictions r WHERE r.module IN ('ticket_archive_channel','ticket_archive_dm','ticket_archive_no_archive')
 AND r.restricted=1 AND COALESCE((SELECT is_restricted FROM guild_module_restriction_audit a
  WHERE a.guild=r.guild AND a.module=r.module ORDER BY a.id DESC LIMIT 1),0)<>1;
DELETE FROM guild_module_restrictions WHERE module IN ('ticket_transcripts','ticket_no_archive');
UPDATE ticket_config SET archive_policy=CASE
 WHEN archive_policy='no_archive'
  AND EXISTS (SELECT 1 FROM guild_modules WHERE guild=ticket_config.guild AND module='ticket_no_archive' AND enabled=1)
  AND NOT EXISTS (SELECT 1 FROM guild_modules WHERE guild=ticket_config.guild AND module='ticket_transcripts' AND enabled=1) THEN 'no_archive'
 WHEN archive_policy='dm'
  AND EXISTS (SELECT 1 FROM guild_modules WHERE guild=ticket_config.guild AND module='ticket_transcripts' AND enabled=1)
  AND NOT EXISTS (SELECT 1 FROM guild_modules WHERE guild=ticket_config.guild AND module='ticket_no_archive' AND enabled=1) THEN 'dm'
 WHEN transcript_channel_id<>'' AND archive_policy IN ('archive','channel','guild')
  AND EXISTS (SELECT 1 FROM guild_modules WHERE guild=ticket_config.guild AND module='ticket_transcripts' AND enabled=1)
  AND NOT EXISTS (SELECT 1 FROM guild_modules WHERE guild=ticket_config.guild AND module='ticket_no_archive' AND enabled=1) THEN 'channel'
 ELSE 'unconfigured' END;
DELETE FROM guild_modules WHERE module IN ('ticket_transcripts','ticket_no_archive');`

const v1 = `
CREATE TABLE ticket_config (guild TEXT PRIMARY KEY, category TEXT NOT NULL DEFAULT '', support_role TEXT NOT NULL DEFAULT '', ticket_counter INTEGER NOT NULL DEFAULT 0,
 panel_channel_id TEXT NOT NULL DEFAULT '', transcript_channel_id TEXT NOT NULL DEFAULT '',
 log_channel_id TEXT NOT NULL DEFAULT '', archive_policy TEXT NOT NULL DEFAULT '', send_owner_copy INTEGER NOT NULL DEFAULT 0);
 CREATE TABLE tickets (channel_id TEXT PRIMARY KEY, guild TEXT NOT NULL, owner_id TEXT NOT NULL, ticket_num INTEGER NOT NULL, status TEXT NOT NULL DEFAULT 'open', created_at INTEGER NOT NULL);
 CREATE INDEX idx_tickets_owner ON tickets(guild, owner_id, status);
CREATE TABLE ticket_archives (
 channel_id TEXT PRIMARY KEY REFERENCES tickets(channel_id),
 digest TEXT NOT NULL, latest_id TEXT NOT NULL, destination TEXT NOT NULL,
 closer TEXT NOT NULL, reason TEXT NOT NULL,
 sent INTEGER NOT NULL DEFAULT 0, parts INTEGER NOT NULL,
 archived INTEGER NOT NULL DEFAULT 0
 );
CREATE TABLE ticket_openings (
 guild TEXT NOT NULL, owner_id TEXT NOT NULL, ticket_num INTEGER NOT NULL, created_at INTEGER NOT NULL,
 attempted_at INTEGER NOT NULL DEFAULT 0, welcome_started INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(guild,owner_id)
 );
CREATE TABLE ticket_archive_deliveries (
 channel_id TEXT NOT NULL REFERENCES tickets(channel_id), delivery_key TEXT NOT NULL,
 started_at INTEGER NOT NULL, message_id TEXT NOT NULL DEFAULT '', PRIMARY KEY(channel_id,delivery_key)
 );
 CREATE TABLE ticket_delete_intents (channel_id TEXT PRIMARY KEY REFERENCES tickets(channel_id), guild TEXT NOT NULL);
 CREATE TRIGGER ticket_delete_intent_closed AFTER UPDATE OF status ON tickets WHEN NEW.status='closed' BEGIN
   DELETE FROM ticket_delete_intents WHERE channel_id=NEW.channel_id;
   DELETE FROM ticket_openings WHERE guild=NEW.guild AND owner_id=NEW.owner_id AND ticket_num=NEW.ticket_num;
 END;`
