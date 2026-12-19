#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
[[ $(uname -s) == Linux ]] || { echo 'Run install.sh on Ubuntu.' >&2; exit 1; }
case "$(uname -m)" in x86_64) target_arch=amd64;; aarch64) target_arch=arm64;; *) echo 'Unsupported CPU' >&2;exit 1;; esac
binary="bin/discord-bot-linux-$target_arch"
[[ -f "$binary" ]] || { echo 'Build a Linux binary first.' >&2; exit 1; }
sudo -v
# Keep the same root-owned inode for both user installs and sudo rollbacks.
# Linux flock only needs a read descriptor on this local filesystem.
sudo touch /run/discord-bot-update.lock
sudo chmod 0644 /run/discord-bot-update.lock
exec 9</run/discord-bot-update.lock
flock -n 9 || { echo 'Another install or update is running.' >&2; exit 1; }
if sudo test -f /etc/systemd/system/discord-bot.service; then
 echo 'Service already installed. Use ./scripts/update.sh with a binary path.' >&2; exit 1
fi
[[ -f .env ]] || { echo 'Run the package binary with --data-dir . -setup first.' >&2; exit 1; }
if grep -E '^[[:space:]]*(export[[:space:]]+)?DB_PATH[[:space:]]*[:=]' .env | grep -Evq '=[[:space:]]*(\./)?data/bot\.db[[:space:]]*$'; then
 echo 'Custom DB_PATH detected. Stop the bot, copy a verified snapshot to data/bot.db and remove the override in the installation copy of .env.' >&2
 exit 1
fi
state=/var/lib/discord-bot
backup_as=()
if (( EUID == 0 )) && [[ -f data/bot.db ]] && ! sudo test -e "$state/bot.db"; then
 if [[ -z ${SUDO_USER:-} ]] || ! backup_uid=$(id -u -- "$SUDO_USER") || [[ ! "$backup_uid" =~ ^[1-9][0-9]*$ ]]; then
  echo 'Import the local database by running this installer from the account that owns the package and data.' >&2
  exit 1
 fi
 backup_as=(sudo -u "$SUDO_USER" --)
fi
# Stop a manually started bot with Ctrl+C before running this installer.
if ! id discord-bot >/dev/null 2>&1; then
 sudo useradd --system --home /opt/discord-bot --shell /usr/sbin/nologin discord-bot
fi
sudo install -d -m 755 /opt/discord-bot
sudo install -d -m 700 -o discord-bot -g discord-bot /var/lib/discord-bot
(
 check_dir=$(sudo mktemp -d /opt/discord-bot/.verify.XXXXXX)
 trap 'sudo rm -f "$check_dir/discord-bot" "$check_dir/config"; sudo rmdir "$check_dir"' EXIT
 sudo install -d -o root -g discord-bot -m 0710 "$check_dir"
 sudo install -o root -g root -m 755 "$binary" "$check_dir/discord-bot"
 if sudo test -e /etc/discord-bot.env; then
  sudo install -o root -g discord-bot -m 640 /etc/discord-bot.env "$check_dir/config"
 else
  sudo install -o root -g discord-bot -m 640 /dev/null "$check_dir/config"
  sudo tee "$check_dir/config" < .env >/dev/null
 fi
 sudo -u discord-bot -- "$check_dir/discord-bot" -check -env-file "$check_dir/config"
 sudo mv "$check_dir/discord-bot" /opt/discord-bot/discord-bot
)
if ! sudo test -e /etc/discord-bot.env; then
 env_temp=$(mktemp)
 trap 'rm -f "$env_temp"' EXIT
 # The service owns DB_PATH; retain all other user settings without evaluating them.
 awk '!/^[[:space:]]*(export[[:space:]]+)?DB_PATH[[:space:]]*=/' .env > "$env_temp"
 sudo install -m 600 "$env_temp" /etc/discord-bot.env
fi
if ! sudo test -e "$state/bot.db"; then
 for suffix in -wal -shm -journal; do
  if sudo test -e "$state/bot.db$suffix"; then
   echo "Existing SQLite sidecar $state/bot.db$suffix. Recover the database before installing." >&2
   exit 1
  fi
 done
 if [[ -f data/bot.db ]]; then
  # Copy a verified SQLite snapshot, never separate database/WAL files.
  (
   snapshot=$(sudo mktemp /opt/discord-bot/.snapshot.XXXXXX)
   staged=
   cleanup_snapshot() {
    sudo rm -f "$snapshot"
    if [[ -n "$staged" ]]; then sudo rm -f "$staged"; fi
   }
   trap cleanup_snapshot EXIT
   "${backup_as[@]}" bash -ceu '
    work=$(mktemp -d)
    trap '\''rm -f "$work/snapshot.db"; rmdir "$work"'\'' EXIT
    "$1" backup -db data/bot.db -out "$work/snapshot.db" >&2
    cat -- "$work/snapshot.db"
   ' _ "./$binary" | sudo tee "$snapshot" >/dev/null
   staged=$(sudo mktemp "$state/.install.XXXXXX")
   sudo install -m 600 -o discord-bot -g discord-bot "$snapshot" "$staged"
   sudo ln "$staged" "$state/bot.db"
  )
 fi
fi
sudo install -m 644 deploy/discord-bot.service /etc/systemd/system/discord-bot.service
sudo systemctl daemon-reload
if ! sudo systemctl enable --now discord-bot; then
 echo 'Startup failed. Check journalctl -u discord-bot, then retry installation.' >&2
 sudo systemctl disable --now discord-bot || true
 sudo rm -f /etc/systemd/system/discord-bot.service
 sudo systemctl daemon-reload
 exit 1
fi
if [[ -f scripts/get.sh && -f scripts/update.sh ]]; then
 sudo install -d -o root -g root -m 755 /opt/discord-bot/scripts
 sudo install -o root -g root -m 755 scripts/get.sh /opt/discord-bot/get.sh
 sudo install -o root -g root -m 755 scripts/update.sh /opt/discord-bot/scripts/update.sh
fi
if ! sudo test -e /usr/local/bin/discord-bot && ! sudo test -L /usr/local/bin/discord-bot; then
 sudo ln -s /opt/discord-bot/discord-bot /usr/local/bin/discord-bot
elif ! sudo test -L /usr/local/bin/discord-bot || [[ $(sudo readlink /usr/local/bin/discord-bot) != /opt/discord-bot/discord-bot ]]; then
 echo '/usr/local/bin/discord-bot already exists; leaving it untouched.' >&2
fi
sudo systemctl --no-pager status discord-bot
