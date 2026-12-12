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
printf 'DISCORD_TOKEN=fixture\nDISCORD_GUILD_ID=123456789012345678\n' > .env
"$bot" -check -env-file .env

# Retain the real binary for database operations during first install.
cp "$bot" "$work/real-bot"
mkdir data
python3 - <<'PY'
import sqlite3
with sqlite3.connect("data/bot.db") as db:
    db.execute("CREATE TABLE marker(value TEXT)")
    db.execute("INSERT INTO marker VALUES ('pre-install')")
PY

# Use the packaged installer and unit unchanged. Stand in for Discord login and READY.
cat > "$bot" <<'PY'
#!/usr/bin/python3
import os, signal, socket, sys
if sys.argv[1:2] == ["backup"]:
    os.execv("./real-bot", ["real-bot", *sys.argv[1:]])
if sys.argv[1:2] == ["-check"]:
    sys.exit(0 if sys.argv[2] == "-env-file" and os.path.isfile(sys.argv[3]) else 1)
if sys.argv[1:2] == ["-register"]:
    sys.exit(0 if os.environ["DISCORD_TOKEN"] == "fixture" else 1)
if os.getenv("FAIL_START"):
    sys.exit(1)
with socket.socket(socket.AF_UNIX, socket.SOCK_DGRAM) as s:
    s.sendto(b"READY=1", os.environ["NOTIFY_SOCKET"])
signal.pause()
PY
bash scripts/install.sh
sudo -u discord-bot /usr/bin/python3 - <<'PY'
import sqlite3
with sqlite3.connect("file:/var/lib/discord-bot/bot.db?mode=ro", uri=True) as db:
    assert db.execute("SELECT value FROM marker").fetchone() == ("pre-install",)
PY
sudo systemctl is-active --quiet discord-bot
printf '\n# second build\n' >> "$bot"
(
  flock -n 9
  if bash scripts/update.sh --binary "$bot" >lock.log 2>&1; then exit 1; fi
  grep -q 'Another install or update' lock.log
) 9>>/tmp/discord-bot-update.lock
bash scripts/update.sh --binary "$bot"
sudo cmp "$bot" /opt/discord-bot/discord-bot
cp "$bot" previous
cp deploy/discord-bot.service previous-unit
printf '\n# broken build\n' >> "$bot"
printf '\n# changed unit\n' >> deploy/discord-bot.service
cp .env broken.env
echo 'FAIL_START=1' >> broken.env
if bash scripts/update.sh --binary "$bot" --config broken.env > rollback.log 2>&1; then exit 1; fi
cat rollback.log
grep -q 'Restoring the prior binary' rollback.log
sudo cmp previous /opt/discord-bot/discord-bot
sudo cmp .env /etc/discord-bot.env
sudo cmp previous-unit /etc/systemd/system/discord-bot.service
sudo systemctl is-active --quiet discord-bot
sudo systemctl disable --now discord-bot
echo 'systemd install, lock, upgrade and rollback passed'
