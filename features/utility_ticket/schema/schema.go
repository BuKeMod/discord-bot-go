package schema

const ID = "ticket"

func Steps() []string {
	return []string{v1}
}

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
