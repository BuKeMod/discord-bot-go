package schema

const ID = "Utility_party"

func Steps() []string {
	return []string{v1}
}

const v1 = `
CREATE TABLE utility_parties (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    guild_id TEXT NOT NULL,
    channel_id TEXT NOT NULL,
    message_id TEXT NOT NULL DEFAULT '',
    host_id TEXT NOT NULL,
    game TEXT NOT NULL,
    max_players INTEGER NOT NULL DEFAULT 5,
    target_time TEXT NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    status TEXT NOT NULL DEFAULT 'open'
);
CREATE INDEX idx_utility_parties_msg ON utility_parties(message_id);
CREATE INDEX idx_utility_parties_status ON utility_parties(status, expires_at);

CREATE TABLE utility_party_members (
    party_id INTEGER NOT NULL,
    user_id TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'main',
    joined_at INTEGER NOT NULL,
    PRIMARY KEY (party_id, user_id)
);
CREATE INDEX idx_utility_party_members_party ON utility_party_members(party_id, role, joined_at);
CREATE TABLE utility_party_card_updates (party_id INTEGER PRIMARY KEY);
CREATE TRIGGER utility_party_queue_card AFTER UPDATE OF status,host_id ON utility_parties
WHEN NEW.message_id<>'' BEGIN
 INSERT OR IGNORE INTO utility_party_card_updates(party_id) VALUES (NEW.id);
END;`
