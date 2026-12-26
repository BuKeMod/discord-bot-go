#!/usr/bin/env bash
# Run only on an ephemeral GitHub-hosted Ubuntu VM. No Discord credentials.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true && ${HOST_TYPE:-} == github-hosted ]]
[[ $(ps -p 1 -o comm=) == systemd && $(uname -m) == x86_64 ]]
for path in /opt/discord-bot /etc/discord-bot.env /etc/systemd/system/discord-bot.service /var/lib/discord-bot; do
  if sudo test -e "$path"; then echo "Refusing existing installation" >&2; exit 1; fi
done
work=$(mktemp -d)
tar -xzf "$1" -C "$work"
cd "$work"
bot=bin/discord-bot-linux-amd64
printf 'DISCORD_TOKEN=fixture\n' > .env
"$bot" -check -env-file .env

# Retain the real binary for database operations during first install.
cp "$bot" "$work/real-bot"
mkdir data
"$bot" -check -env-file .env -probe-db "$work/data/bot.db"
"$bot" status -db "$work/data/bot.db"
python3 - <<'PY'
import sqlite3
with sqlite3.connect("data/bot.db") as db:
    db.execute("CREATE TABLE marker(value TEXT)")
    db.execute("INSERT INTO marker VALUES ('pre-install')")
PY

# Use the packaged installer and unit unchanged. Stand in for Discord login and READY.
cat > "$bot" <<'PY'
#!/usr/bin/python3
import os, signal, socket, sqlite3, sys
assert os.geteuid() != 0, f"bot invoked as root: {sys.argv[1:]}"
if sys.argv[1:2] == ["backup"]:
    os.execv("./real-bot", ["real-bot", *sys.argv[1:]])
if sys.argv[1:2] == ["-check"]:
    assert sys.argv[2] == "-env-file"
    with open(sys.argv[3]) as config:
        sys.exit(0 if "DISCORD_TOKEN=fixture" in config.read().splitlines() else 1)
if sys.argv[1:2] == ["-register"]:
    sys.exit(0 if os.environ["DISCORD_TOKEN"] == "fixture" else 1)
if sys.argv[1:2] == ["-health"]:
    with sqlite3.connect(os.environ.get("DB_PATH", "/var/lib/discord-bot/bot.db")) as db:
        sys.exit(0 if db.execute("SELECT value FROM marker").fetchone() == ("pre-install",) else 1)
if os.getenv("FAIL_HEALTH"):
    with sqlite3.connect(os.environ["DB_PATH"]) as db:
        db.execute("UPDATE marker SET value='broken upgrade'")
with socket.socket(socket.AF_UNIX, socket.SOCK_DGRAM) as s:
    s.sendto(b"READY=1", os.environ["NOTIFY_SOCKET"])
signal.pause()
PY
cp deploy/discord-bot.service candidate-unit
sed -i -e 's/ -serve-health$//' -e '/^ExecStartPost=/d' deploy/discord-bot.service
bash scripts/install.sh
cp candidate-unit deploy/discord-bot.service
sudo -u discord-bot /usr/bin/python3 - <<'PY'
import sqlite3
with sqlite3.connect("file:/var/lib/discord-bot/bot.db?mode=ro", uri=True) as db:
    assert db.execute("SELECT value FROM marker").fetchone() == ("pre-install",)
PY
sudo systemctl is-active --quiet discord-bot
printf '\n# second build\n' >> "$bot"
[[ $(stat -c '%u:%a' /run/discord-bot-update.lock) == 0:644 ]]
(
  flock -n 9
  if bash scripts/update.sh --binary "$bot" >lock.log 2>&1; then exit 1; fi
  grep -q 'Another install or update' lock.log
  if sudo bash /opt/discord-bot/scripts/update.sh --rollback --yes >root-lock.log 2>&1; then exit 1; fi
  grep -q 'Another install or update' root-lock.log
) 9</run/discord-bot-update.lock
bash scripts/update.sh --binary "$bot"
sudo cmp "$bot" /opt/discord-bot/discord-bot
cp "$bot" previous
cp deploy/discord-bot.service previous-unit
printf '\n# broken build\n' >> "$bot"
printf '\n# changed unit\n' >> deploy/discord-bot.service
cp .env broken.env
echo 'FAIL_HEALTH=1' >> broken.env
if bash scripts/update.sh --binary "$bot" --config broken.env > rollback.log 2>&1; then exit 1; fi
cat rollback.log
grep -q 'Restoring the prior binary' rollback.log
sudo cmp previous /opt/discord-bot/discord-bot
sudo cmp .env /etc/discord-bot.env
sudo cmp previous-unit /etc/systemd/system/discord-bot.service
sudo -u discord-bot -- /opt/discord-bot/discord-bot -health
sudo systemctl is-active --quiet discord-bot
sudo bash /opt/discord-bot/scripts/update.sh --rollback --yes
sudo cmp .env /etc/discord-bot.env
sudo -u discord-bot -- /opt/discord-bot/discord-bot -health
sudo systemctl is-active --quiet discord-bot
if sudo grep -q -- '-serve-health' /etc/systemd/system/discord-bot.service; then exit 1; fi
sudo systemctl disable --now discord-bot
echo 'systemd install, lock, upgrade and rollback passed'
