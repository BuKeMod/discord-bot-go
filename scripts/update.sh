#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
[[ $(uname -s) == Linux ]] || { echo 'Run update.sh on the Ubuntu server.' >&2; exit 1; }
case "$(uname -m)" in x86_64) target_arch=amd64;; aarch64) target_arch=arm64;; *) echo 'Unsupported CPU' >&2; exit 1;; esac

app_dir=/opt/discord-bot
live_binary=$app_dir/discord-bot
live_config=/etc/discord-bot.env
live_unit=/etc/systemd/system/discord-bot.service
binary=
config=
build=false
while [[ $# -gt 0 ]]; do
  case "$1" in
    --source) build=true; shift;;
    --binary) binary="${2:?Supply a path after --binary}"; shift 2;;
    --config) config="${2:?Supply a path after --config}"; shift 2;;
    -*) echo "Unknown argument: $1" >&2; exit 2;;
    *) binary="$1"; shift;;
  esac
done
if "$build" && [[ -n "$binary" ]]; then
  echo 'Choose either --source or --binary.' >&2
  exit 2
fi
if "$build" || [[ -z "$binary" && -z "$config" ]]; then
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
exec 9>>/tmp/discord-bot-update.lock
flock -n 9 || { echo 'Another install or update is running.' >&2; exit 1; }
sudo test -f "$live_binary" || { echo 'Run scripts/install.sh first.' >&2; exit 1; }
sudo test -f "$live_config"
sudo test -f "$live_unit"

backup=$(sudo mktemp -d "$app_dir/.update.XXXXXX")
swapping=false
was_active=false
cleanup() {
  status=$?
  trap - EXIT
  set +e
  if "$swapping"; then
    echo 'Update failed. Restoring the prior binary, systemd unit and config.' >&2
    sudo systemctl stop discord-bot
    if ! { sudo cp -p "$backup/binary" "$live_binary" &&
      sudo cp -p "$backup/unit" "$live_unit" &&
      sudo cp -p "$backup/config" "$live_config" &&
      sudo systemctl daemon-reload &&
      { ! "$was_active" || sudo systemctl start discord-bot; }; }; then
      echo "Automatic recovery failed. Previous files are in $backup." >&2
      exit 1
    fi
  fi
  sudo rm -f "$backup/binary" "$backup/unit" "$backup/config" "$backup/next-binary" "$backup/next-config"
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
sudo "$verifier" -check -env-file "$verify_config"

if sudo systemctl is-active --quiet discord-bot; then
  was_active=true
fi
swapping=true
sudo systemctl stop discord-bot
if [[ -n "$binary" ]]; then
  sudo mv "$backup/next-binary" "$live_binary"
  sudo install -m 644 deploy/discord-bot.service "$live_unit"
fi
if [[ -n "$config" ]]; then
  sudo install -m 600 "$backup/next-config" "$live_config"
fi
sudo systemctl daemon-reload
sudo systemctl start discord-bot
sudo systemctl is-active --quiet discord-bot
swapping=false
echo 'Discord bot is active.'
