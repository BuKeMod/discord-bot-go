"""Rehearse v1.0.0 migration and rollback in isolation with a native package."""
import hashlib
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile
import zipfile

BASE = "2b8527ede740f7dffd086cbbf7c7a3e14a58c0c2"
ROOT = Path(__file__).resolve().parents[1]


def run(*args, cwd=ROOT):
    env = {k: v for k, v in os.environ.items() if k not in ("DISCORD_TOKEN", "DB_PATH")}
    return subprocess.check_output(args, cwd=cwd, env=env, timeout=180)


def require(ok, msg):
    if not ok:
        raise ValueError(msg)


def verify(candidate, temp):
    old = temp / "source"
    archive = temp / "base.zip"
    run("git", "-c", f"safe.directory={ROOT.as_posix()}", "archive", "--format=zip",
        "-o", archive, BASE)
    with zipfile.ZipFile(archive) as source:
        source.extractall(old)
    bot = temp / candidate.name
    db = temp / "data/bot.db"
    db.parent.mkdir()
    config = temp / ".env"
    config.write_bytes(b"DISCORD_TOKEN=fixture\nDISCORD_GUILD_ID=123456789012345678\n")
    run("go", "build", "-buildvcs=false", "-ldflags=-X main.releaseVersion=v1.0.0",
        "-o", bot, ".", cwd=old)
    (old / "fixture.go").write_bytes((ROOT / "scripts/testdata/legacy.go").read_bytes())
    run("go", "run", "fixture.go", db, cwd=old)

    def snapshot():
        return [hashlib.sha256(p.read_bytes()).digest() for p in (bot, config, db)]

    original = snapshot()
    run("go", "run", "./scripts/testdata/upgrade.go", bot, candidate)
    require(bot.read_bytes() == candidate.read_bytes(), "new binary missing")
    run(bot, "--data-dir", temp, "-check", cwd=temp)
    conn = sqlite3.connect(db)
    try:
        def rows(query):
            return conn.execute(query).fetchall()
        require(
            rows(
                "SELECT guild, category, support_role, ticket_counter, panel_channel_id, "
                "transcript_channel_id, log_channel_id, archive_policy, send_owner_copy "
                "FROM ticket_config"
            ) == [("g", "category", "support", 1, "", "archive", "", "guild", 1)],
            "ticket settings and migrated transcript policy",
        )
        require(rows("SELECT channel_id,status FROM tickets") == [("room", "open")], "ticket state")
        require(rows("SELECT channel FROM log_channels WHERE log_type='ticket'") == [("archive",)], "log")
        require(rows("SELECT message_id,user_id FROM utility_parties p JOIN utility_party_members m "
                     "ON p.id=m.party_id") == [("card", "owner")], "party membership")
        require(rows("SELECT guild,total_seconds FROM voice_activity ORDER BY guild") ==
                [("g", 120), ("other", 45)], "voice totals")
        conn.execute("UPDATE voice_activity SET total_seconds=999 WHERE guild='g'")
        conn.commit()
    finally:
        conn.close()
    config.write_bytes(config.read_bytes() + b"BOT_STATUS=changed\n")
    run(bot, "--data-dir", temp, "rollback", "--yes", cwd=temp)
    require(snapshot() == original, "rollback changed binary, config or DB")
    require(b"v1.0.0" in run(bot, "-version", cwd=temp), "restored executable unusable")
    run(bot, "-check", "-env-file", config, cwd=temp)
    print("v1.0.0 data, migration, binary/config/database rollback OK")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as directory:
        verify(Path(sys.argv[1]).resolve(strict=True), Path(directory).resolve())
