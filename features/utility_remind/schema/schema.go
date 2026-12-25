package schema

const ID = "Utility_remind"

func Steps() []string {
	return []string{v1}
}

const v1 = `
CREATE TABLE utility_remind_jobs (
 id TEXT PRIMARY KEY, guild TEXT NOT NULL, user TEXT NOT NULL, message TEXT NOT NULL,
 due INTEGER NOT NULL, next_attempt INTEGER NOT NULL, attempts INTEGER NOT NULL DEFAULT 0,
 status TEXT NOT NULL DEFAULT 'pending', lease_until INTEGER NOT NULL DEFAULT 0);
 CREATE INDEX utility_remind_due ON utility_remind_jobs(guild,status,next_attempt);
 CREATE INDEX utility_remind_owner ON utility_remind_jobs(guild,user);`
