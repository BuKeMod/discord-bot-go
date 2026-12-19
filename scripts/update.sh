#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
[[ $(uname -s) == Linux ]] || { echo 'Run update.sh on the Ubuntu server.' >&2; exit 1; }
case "$(uname -m)" in x86_64) target_arch=amd64;; aarch64) target_arch=arm64;; *) echo 'Unsupported CPU' >&2; exit 1;; esac

app_dir=/opt/discord-bot
live_binary=$app_dir/discord-bot
live_config=/etc/discord-bot.env
live_unit=/etc/systemd/system/discord-bot.service
live_db=/var/lib/discord-bot/bot.db
db_suffixes=('' -wal -shm -journal)
rollback_dir=$app_dir/rollback
binary=
config=
build=false
rollback=false
yes=false
while [[ $# -gt 0 ]]; do
  case "$1" in
    --rollback) rollback=true; shift;;
    --yes) yes=true; shift;;
    --source) build=true; shift;;
    --binary) binary="${2:?Supply a path after --binary}"; shift 2;;
    --config) config="${2:?Supply a path after --config}"; shift 2;;
    -*) echo "Unknown argument: $1" >&2; exit 2;;
    *) binary="$1"; shift;;
  esac
done
if "$rollback"; then
  [[ "$yes" == true && -z "$binary" && -z "$config" && "$build" == false ]] || { echo 'Rollback requires --rollback --yes only.' >&2; exit 2; }
else
  "$yes" && { echo '--yes is only valid with --rollback.' >&2; exit 2; }
fi
if "$build" && [[ -n "$binary" ]]; then
  echo 'Choose either --source or --binary.' >&2
  exit 2
fi
if ! "$rollback" && { "$build" || [[ -z "$binary" && -z "$config" ]]; }; then
  if [[ ! -f scripts/build.sh ]]; then
    echo 'Source build requires a repository checkout. For a package, use --binary bin/discord-bot-linux-'"$target_arch"'.' >&2
    exit 1
  fi
  GOOS=linux GOARCH="$target_arch" bash scripts/build.sh
  binary="bin/discord-bot-linux-$target_arch"
fi
if [[ -n "$binary" && ! -f "$binary" ]]; then
  echo "Binary not found: $binary" >&2
  exit 1
fi
if [[ -n "$config" && ! -f "$config" ]]; then
  echo "Config not found: $config" >&2
  exit 1
fi

sudo -v
# Hold the lock across snapshots, live changes and recovery.
# Keep the same root-owned inode for both user installs and sudo rollbacks.
# Linux flock only needs a read descriptor on this local filesystem.
sudo touch /run/discord-bot-update.lock
sudo chmod 0644 /run/discord-bot-update.lock
exec 9</run/discord-bot-update.lock
flock -n 9 || { echo 'Another install or update is running.' >&2; exit 1; }
if "$rollback"; then
  echo 'Restoring the previous version replaces configuration and all newer database changes.' >&2
  sudo test -s "$rollback_dir/COMPLETE" || { echo 'No complete rollback snapshot is available.' >&2; exit 1; }
  sudo bash -c 'cd "$1" && sha256sum --check --status COMPLETE' _ "$rollback_dir" || { echo 'Damaged rollback snapshot.' >&2; exit 1; }
  for required in binary config unit db; do
    sudo test -s "$rollback_dir/$required" || exit 1
  done
fi
sudo test -f "$live_binary" || { echo 'Run scripts/install.sh first.' >&2; exit 1; }
sudo test -f "$live_config"
sudo test -f "$live_unit"
check_live_database() {
  if ! sudo bash -c '[[ -f "$1" && ! -L "$1" && -s "$1" ]]' _ "$live_db"; then
    echo "Live database is missing, empty, or not a regular file: $live_db. Restore a valid database at that path before updating." >&2
    return 1
  fi
}
check_live_database || exit 1
if sudo grep -Eq '^[[:space:]]*(export[[:space:]]+)?DB_PATH[[:space:]]*[:=]' "$live_config"; then
  echo 'Installed config overrides DB_PATH. Back up that database and move it to the service data path before updating.' >&2
  exit 1
fi

backup=$(sudo mktemp -d "$app_dir/.update.XXXXXX")
swapping=false
stopped=false
was_active=false
db_snapshot=false

# Snapshot the stopped service's complete SQLite file set. Keep the copy until
# the replacement reports readiness, including across a failed startup.
restore_database() {
  local suffix
  "$db_snapshot" || return 0
  for suffix in "${db_suffixes[@]}"; do
    if sudo test -f "$backup/db$suffix"; then
      sudo cp -p "$backup/db$suffix" "$live_db$suffix" || return 1
    else
      sudo rm -f "$live_db$suffix" || return 1
    fi
  done
}

replace_binary() {
  # The CLI invoking rollback can still be running from this inode.
  sudo install -o root -g root -m 755 "$1" "$backup/next-binary" && sudo mv "$backup/next-binary" "$live_binary"
}

check_readiness() {
  sudo systemctl is-active --quiet discord-bot || return 1
  # A config-only upgrade may still run the v1.0.0 service.
  if sudo grep -q '^ExecStart=.* -serve-health$' "$live_unit"; then
    sudo -u discord-bot -- "$live_binary" -health
  fi
}

check_candidate() (
  # Keep the backup directory private and expose only this preflight copy.
  local check_dir
  check_dir=$(sudo mktemp -d "$app_dir/.verify.XXXXXX")
  trap 'sudo rm -f "$check_dir/discord-bot" "$check_dir/config"; sudo rmdir "$check_dir"' EXIT
  sudo install -d -o root -g discord-bot -m 0710 "$check_dir"
  sudo install -o root -g root -m 755 "$1" "$check_dir/discord-bot"
  sudo install -o root -g discord-bot -m 640 "$2" "$check_dir/config"
  sudo -u discord-bot -- "$check_dir/discord-bot" -check -env-file "$check_dir/config"
)

cleanup() {
  status=$?
  trap - EXIT
  set +e
  if "$swapping"; then
    echo 'Update failed. Restoring the prior binary, systemd unit, config and database.' >&2
    if ! { sudo systemctl stop discord-bot &&
      restore_database &&
      replace_binary "$backup/binary" &&
      sudo cp -p "$backup/unit" "$live_unit" &&
      sudo cp -p "$backup/config" "$live_config" &&
      sudo systemctl daemon-reload &&
      { ! "$was_active" || { sudo systemctl start discord-bot && check_readiness; }; }; }; then
      echo "Automatic recovery failed. Previous files are in $backup." >&2
      exit 1
    fi
  elif "$stopped" && "$was_active"; then
    # A failed snapshot has not changed the installation. Never let SQLite
    # create a replacement database if the original disappeared during stop.
    if ! check_live_database; then
      echo 'Service left stopped to protect the original database.' >&2
    elif ! sudo systemctl start discord-bot || ! check_readiness; then
      echo 'Failed to restart the unchanged installation. Check journalctl -u discord-bot.' >&2
    fi
  fi
  if "$rollback" && "$swapping"; then
    echo "Rollback failed. Undo snapshot retained at $backup." >&2
    exit 1
  fi
  sudo rm -f "$backup/COMPLETE" "$backup/binary" "$backup/unit" "$backup/config" "$backup/next-binary" "$backup/next-config"
  local suffix
  for suffix in "${db_suffixes[@]}"; do
    sudo rm -f "$backup/db$suffix"
  done
  sudo rmdir "$backup"
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

sudo cp -p "$live_binary" "$backup/binary"
sudo cp -p "$live_unit" "$backup/unit"
sudo cp -p "$live_config" "$backup/config"
if [[ -n "$binary" ]]; then
  sudo install -m 755 "$binary" "$backup/next-binary"
fi
verify_config="$live_config"
if [[ -n "$config" ]]; then
  # systemd owns the database path. Never place the uploaded token in a public temp file.
  awk '!/^[[:space:]]*(export[[:space:]]+)?DB_PATH[[:space:]]*=/' "$config" | sudo tee "$backup/next-config" >/dev/null
  sudo chmod 600 "$backup/next-config"
  verify_config="$backup/next-config"
fi
verifier="$live_binary"
if [[ -n "$binary" ]]; then
  verifier="$backup/next-binary"
fi
if "$rollback"; then
  check_candidate "$rollback_dir/binary" "$rollback_dir/config"
else
  check_candidate "$verifier" "$verify_config"
fi

if sudo systemctl is-active --quiet discord-bot; then
  was_active=true
fi
sudo systemctl stop discord-bot
stopped=true
# The database may have been removed or replaced while the service was stopping.
# Do not snapshot or install anything if that happened.
check_live_database
for suffix in "${db_suffixes[@]}"; do
  if sudo test -e "$live_db$suffix"; then
    sudo test -f "$live_db$suffix" && sudo test ! -L "$live_db$suffix" || exit 1
    sudo cp -p "$live_db$suffix" "$backup/db$suffix"
  fi
done
db_snapshot=true
sudo bash -c 'cd "$1" && sha256sum binary config unit db* > COMPLETE' _ "$backup"
swapping=true
if "$rollback"; then
  for suffix in "${db_suffixes[@]}"; do
    if sudo test -f "$rollback_dir/db$suffix"; then
      sudo cp -p "$rollback_dir/db$suffix" "$live_db$suffix"
    else
      sudo rm -f "$live_db$suffix"
    fi
  done
  replace_binary "$rollback_dir/binary"
  sudo cp -p "$rollback_dir/unit" "$live_unit"
  sudo cp -p "$rollback_dir/config" "$live_config"
elif [[ -n "$binary" ]]; then
  sudo mv "$backup/next-binary" "$live_binary"
  sudo install -m 644 deploy/discord-bot.service "$live_unit"
fi
if [[ -n "$config" ]]; then
  sudo install -m 600 "$backup/next-config" "$live_config"
fi
sudo systemctl daemon-reload
sudo systemctl start discord-bot
check_readiness
# Keep a complete stopped snapshot after success, including the undo set
# when rolling back. Publish on the same filesystem as the staging area.
sudo rm -f "$backup/next-config"
old=
if sudo test -d "$rollback_dir"; then
  old=$(sudo mktemp -d "$app_dir/.previous.XXXXXX")
  sudo mv "$rollback_dir" "$old/snapshot"
fi
if ! sudo mv "$backup" "$rollback_dir"; then
  if [[ -n "$old" ]]; then sudo mv "$old/snapshot" "$rollback_dir"; fi
  exit 1
fi
trap - EXIT INT TERM
if [[ -n "$old" ]]; then sudo rm -rf -- "$old"; fi
if ! "$rollback" && [[ -n "$binary" && -f scripts/get.sh ]]; then
  sudo install -d -o root -g root -m 755 "$app_dir/scripts"
  sudo install -o root -g root -m 755 scripts/update.sh "$app_dir/scripts/update.sh"
  sudo install -o root -g root -m 755 scripts/get.sh "$app_dir/get.sh"
  if ! sudo test -e /usr/local/bin/discord-bot && ! sudo test -L /usr/local/bin/discord-bot; then
    sudo ln -s "$live_binary" /usr/local/bin/discord-bot
  fi
fi
echo 'Discord bot is active. Previous files retained for rollback.'
