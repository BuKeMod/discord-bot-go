"""Reject legacy databases and verify a fresh baseline using the native package."""
import hashlib
import json
import os
from contextlib import closing
from pathlib import Path
import shutil
import sqlite3
import subprocess
import sys
import tarfile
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


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def rehearse(candidate, root):
    root.mkdir()
    bot = root / candidate.name
    shutil.copy2(candidate, bot)
    config = root / ".env"
    config.write_bytes(b"DISCORD_TOKEN=fixture\n")
    db = root / "data/bot.db"
    probe = [bot, "-check", "-env-file", config, "-probe-db", db]
    run(*probe, cwd=root)
    with closing(sqlite3.connect(db)) as conn, conn:
        for i, guild in enumerate(("a", "b"), 1):
            conn.execute("INSERT INTO tickets VALUES(?,?,?,?,?,?)",
                         ("room"+guild, guild, "owner", i, "open", 100))
            conn.execute("INSERT INTO utility_parties(id,guild_id,channel_id,host_id,game,created_at,expires_at) "
                         "VALUES(?,?,?,?,?,?,?)", (i, guild, "room"+guild, "owner", "game", 100, 200))
            conn.execute("INSERT INTO utility_party_members VALUES(?,?,?,?)", (i, "player"+guild, "main", i))
            conn.execute("INSERT INTO voice_activity VALUES(?,?,?,?)", (guild, "owner", i * 45, 100))
        # Owner restrictions and their evidence must survive restart, upgrade and rollback
        # even though the verification config below has no BOT_OWNER_ID.
        conn.execute("INSERT INTO guild_module_restrictions VALUES(?,?,?)", ("123456789012345678", "party", 1))
        conn.execute("INSERT INTO guild_module_restriction_audit(actor,changed_at,guild,module,was_restricted,is_restricted) VALUES(?,?,?,?,?,?)",
                     ("223456789012345678", "2026-01-01T00:00:00Z", "123456789012345678", "party", 0, 1))

    def records():
        with closing(sqlite3.connect(db)) as conn:
            return [conn.execute(sql).fetchall() for sql in (
                "SELECT guild,channel_id,owner_id,status FROM tickets ORDER BY guild",
                "SELECT guild_id,user_id FROM utility_parties JOIN utility_party_members ON id=party_id ORDER BY guild_id",
                "SELECT guild,user,total_seconds FROM voice_activity ORDER BY guild",
                "SELECT guild,module,restricted FROM guild_module_restrictions ORDER BY guild,module",
                "SELECT actor,changed_at,guild,module,was_restricted,is_restricted FROM guild_module_restriction_audit ORDER BY id",
                "SELECT module,version FROM schema_migrations ORDER BY module,version")]

    before = records()
    require(all(len(rows) == 2 for rows in before[:3]), "missing guild fixtures")
    require(before[3] == [("123456789012345678", "party", 1)] and before[4][0][0] == "223456789012345678",
            "missing owner restriction fixture or audit evidence")
    # Build a disposable successor. Only this test build carries the next migration.
    successor = root / "next" / candidate.name
    successor.parent.mkdir()
    source = ROOT / "features/voice_activity/schema/schema.go"
    fixture = root / "schema.go"
    original_schema = source.read_text(encoding="utf8").replace("func Steps()", "func existingSteps()")
    fixture.write_text(original_schema + """
func Steps() []string {
    return append(existingSteps(),
        `ALTER TABLE voice_activity ADD COLUMN rehearsal INTEGER DEFAULT 0;
         UPDATE voice_activity SET total_seconds=0 WHERE EXISTS
            (SELECT 1 FROM sqlite_schema WHERE name='rehearsal_marker');`,
        `CREATE TABLE rehearsal_marker (id INTEGER PRIMARY KEY);`)
}
""", encoding="utf8")
    overlay = root / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(source): str(fixture)}}), encoding="utf8")
    run("go", "build", f"-overlay={overlay}", "-ldflags=-X main.releaseVersion=v9999.0.0",
        "-o", successor, ".")
    sums = root / "SHA256SUMS"
    sums.write_text(f"{digest(successor)}  {candidate.name}\n", encoding="ascii")
    update = [bot, "--data-dir", root, "update", successor, sums]
    original = [digest(p) for p in (bot, config, db)]
    run(*update, cwd=root)
    require(digest(bot) == digest(successor), "successor not installed")
    run(*probe, cwd=root)
    after = records()
    require(after[:5] == before[:5], "guild data, restrictions or owner audit changed during migration")
    version = max(v for owner, v in before[5] if owner == "Voice_activity")
    expected = before[5] + [("Voice_activity", version + n) for n in (1, 2)]
    require(after[5] == sorted(expected), "missing next migrations")

    # The packaged executable can set and list policy offline without BOT_OWNER_ID.
    run(bot, "--data-dir", root, "policy", "set", "-db", db,
        "-actor", "223456789012345678", "-guild", "123456789012345678",
        "-group", "party", "-restricted", "false", cwd=root)
    policy_state = records()
    require(policy_state[3] == [("123456789012345678", "party", 0)] and len(policy_state[4]) == 2,
            "packaged offline policy command failed to record new state and audit evidence")
    listed = run(bot, "--data-dir", root, "policy", "list", "-db", db, cwd=root)
    require(b"party" in listed and b"new=false" in listed, "packaged policy list omitted active state or evidence")
    config.write_bytes(b"DISCORD_TOKEN=fixture\nBOT_STATUS=changed\n")
    with closing(sqlite3.connect(db)) as conn, conn:
        conn.execute("UPDATE voice_activity SET total_seconds=999")
    run(bot, "--data-dir", root, "rollback", "--yes", cwd=root)
    require([digest(p) for p in (bot, config, db)] == original, "rollback did not restore the original set")
    run(*probe, cwd=root)
    require(records() == before, "rollback lost data, restriction policy, audit evidence or migration history")
    print("two-guild upgrade and binary/config/database rollback OK")

    # Conflict in the final step, after a schema, data and history write.
    with closing(sqlite3.connect(db)) as conn, conn:
        conn.execute("CREATE TABLE rehearsal_marker (conflict TEXT)")
    failed = subprocess.run([successor, *probe[1:]], cwd=root, stdout=subprocess.PIPE,
                            stderr=subprocess.STDOUT, timeout=60)
    require(failed.returncode != 0 and b"rehearsal_marker" in failed.stdout,
            f"expected migration failure: {failed.stdout!r}")
    require(records() == before, "failed migration left data or history changes")
    with closing(sqlite3.connect(db)) as conn:
        columns = {r[1] for r in conn.execute("PRAGMA table_info(voice_activity)")}
        require("rehearsal" not in columns, "failed migration left schema changes")
    print("failed batch rolled back data, schema and migration history")


def verify(candidate, temp):
    old = temp / "source"
    archive = temp / "base.zip"
    run("git", "-c", f"safe.directory={ROOT.as_posix()}", "archive", "--format=zip",
        "-o", archive, BASE)
    with zipfile.ZipFile(archive) as source:
        source.extractall(old)
    bot = temp / candidate.name
    shutil.copy2(candidate, bot)
    db = temp / "data/bot.db"
    db.parent.mkdir()
    config = temp / ".env"
    config.write_bytes(b"DISCORD_TOKEN=fixture\n")
    (old / "fixture.go").write_bytes((ROOT / "scripts/testdata/legacy.go").read_bytes())
    run("go", "run", "fixture.go", db, cwd=old)

    def probe(path):
        return [bot, "-check", "-env-file", config, "-probe-db", path]

    def rejected(path, reason=b"legacy"):
        previous = path.read_bytes()
        result = subprocess.run(probe(path), cwd=temp, stdout=subprocess.PIPE,
                                stderr=subprocess.STDOUT, timeout=60)
        require(path.read_bytes() == previous, f"modified incompatible database {path.name}")
        require(result.returncode != 0 and reason in result.stdout.lower(),
                f"expected {reason!r} rejection for {path.name}: {result.stdout!r}")

    rejected(db)
    collision = temp / "collision.db"
    with sqlite3.connect(collision) as conn:
        conn.executescript("PRAGMA user_version=1; CREATE TABLE legacy(id INTEGER);")
    conn.close()
    rejected(collision)

    fresh = temp / "fresh.db"
    run(*probe(fresh), cwd=temp)
    state = run(bot, "status", "-db", fresh, cwd=temp)
    require(b"supported" in state and b"core" in state, "missing baseline")
    run(*probe(fresh), cwd=temp)
    require(run(bot, "status", "-db", fresh, cwd=temp) == state, "restart changed history")
    with sqlite3.connect(fresh) as conn:
        conn.execute("INSERT INTO schema_migrations(module,version) VALUES('core',9999)")
    conn.close()
    rejected(fresh, b"newer")
    print("v1.0.0, colliding version and newer Core rejected unchanged, baseline restart OK")
    rehearse(candidate, temp / "rehearsal")


if __name__ == "__main__":
    source = Path(sys.argv[1]).resolve(strict=True)
    with tempfile.TemporaryDirectory() as directory:
        temp = Path(directory).resolve()
        if source.name.endswith(".tar.gz"):
            archive_type = "tar"
            member_name = "bin/discord-bot-linux-amd64"
            binary_name = "discord-bot-linux-amd64"
            with tarfile.open(source, "r:gz") as archive:
                member = archive.getmember(member_name)
                require(member.isfile(), "package has no regular Linux amd64 executable")
                data = archive.extractfile(member).read()
                mode = member.mode
        elif source.suffix == ".zip":
            archive_type = "zip"
            member_name = "discord-bot-windows-amd64.exe"
            binary_name = member_name
            with zipfile.ZipFile(source) as archive:
                require(member_name in archive.namelist(), "package has no Windows amd64 executable")
                data = archive.read(member_name)
            mode = 0o755
        else:
            # Preserve direct executable invocation for local and older workflows.
            verification = temp / "verification"
            verification.mkdir()
            verify(source, verification)
            raise SystemExit(0)

        candidate = temp / "package-binary" / binary_name
        candidate.parent.mkdir()
        candidate.write_bytes(data)
        candidate.chmod(mode)
        manifest = (source.parent / "SHA256SUMS").read_text(encoding="ascii").splitlines()
        expected = f"{digest(candidate)}  {binary_name}"
        require(expected in manifest, f"packaged executable does not match release checksum manifest ({archive_type})")
        verification = temp / "verification"
        verification.mkdir()
        verify(candidate, verification)
