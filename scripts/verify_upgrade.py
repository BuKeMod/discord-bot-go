"""Reject legacy databases and verify a fresh baseline using the native package."""
import os
from pathlib import Path
import shutil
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


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as directory:
        verify(Path(sys.argv[1]).resolve(strict=True), Path(directory).resolve())
