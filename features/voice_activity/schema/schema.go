package schema

const ID = "Voice_activity"

func Steps() []string {
	return []string{v1}
}

const v1 = `
CREATE TABLE voice_activity (
    guild TEXT NOT NULL,
    user TEXT NOT NULL,
    total_seconds INTEGER NOT NULL DEFAULT 0,
    last_active INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(guild, user)
);
CREATE INDEX idx_voice_activity_top ON voice_activity(guild, total_seconds DESC);`
