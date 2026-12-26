package schema

const ID = "Mod_actions"

func Steps() []string {
	return []string{v1}
}

const v1 = `
CREATE TABLE warns (id TEXT PRIMARY KEY, guild TEXT NOT NULL, user TEXT NOT NULL, moderator TEXT NOT NULL, reason TEXT NOT NULL, created_at INTEGER NOT NULL);
 CREATE INDEX idx_warns_user ON warns(guild, user);`
