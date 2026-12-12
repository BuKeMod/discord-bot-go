#!/usr/bin/env bash
# Run without root or systemd. The scripts operate on an isolated copy of the paths.
set -euo pipefail
cd "$(dirname "$0")/.."
sandbox=$(mktemp -d)
trap 'rm -rf -- "$sandbox"' EXIT
export DEPLOY_TEST_ROOT="$sandbox"
mkdir -p "$sandbox"/{mock,scripts,deploy,bin,etc/systemd/system,data}
for script in install update; do
  sed -e 's|/opt/discord-bot|$DEPLOY_TEST_ROOT/opt/discord-bot|g' \
    -e 's|/var/lib/discord-bot|$DEPLOY_TEST_ROOT/var/lib/discord-bot|g' \
    -e 's|/etc/discord-bot.env|$DEPLOY_TEST_ROOT/etc/discord-bot.env|g' \
    -e 's|/etc/systemd/system|$DEPLOY_TEST_ROOT/etc/systemd/system|g' \
    -e 's|/tmp/discord-bot-update.lock|"$DEPLOY_TEST_ROOT/lock"|g' \
    "scripts/$script.sh" > "$sandbox/scripts/$script.sh"
done
cat > "$sandbox/mock/sudo" <<'MOCK'
#!/usr/bin/env bash
case "$1" in
  -v) exit 0;;
  install)
    shift
    args=()
    directory=false
    while [[ $# -gt 0 ]]; do
      case "$1" in
        -o|-g) shift 2;;
        -d) directory=true; args+=("$1"); shift;;
        *) args+=("$1"); shift;;
      esac
    done
    if "$directory" && [[ "${OS:-}" == Windows_NT ]]; then
      # Git Bash cannot set Unix directory permissions on every Windows volume.
      exec mkdir -p "${args[-1]}"
    fi
    exec install "${args[@]}"
    ;;
  useradd) exit 99;;
  *) exec "$@";;
esac
MOCK
cat > "$sandbox/mock/flock" <<'MOCK'
#!/usr/bin/env bash
exit "${LOCK_FAIL:-0}"
MOCK
cat > "$sandbox/mock/id" <<'MOCK'
#!/usr/bin/env bash
exit 0
MOCK
cat > "$sandbox/mock/uname" <<'MOCK'
#!/usr/bin/env bash
case "$1" in -s) echo Linux;; -m) echo x86_64;; *) exit 2;; esac
MOCK
cat > "$sandbox/mock/systemctl" <<'MOCK'
#!/usr/bin/env bash
set -e
cd "$DEPLOY_TEST_ROOT"
case "$*" in
  'daemon-reload') ;;
  'is-active --quiet discord-bot') test -f active;;
  'stop discord-bot'|'disable --now discord-bot') rm -f active;;
  'start discord-bot'|'enable --now discord-bot')
    if grep -q '^START_FAIL=1$' etc/discord-bot.env; then exit 1; fi
    touch active
    ;;
  'status discord-bot'|'--no-pager status discord-bot') test -f active;;
  *) echo "Unexpected systemctl call: $*" >&2; exit 2;;
esac
MOCK
cat > "$sandbox/bin/discord-bot-linux-amd64" <<'BOT'
#!/usr/bin/env bash
if [[ "$1" == backup && "$2" == -db && "$4" == -out ]]; then
  [[ ${FAIL_BACKUP:-0} == 0 ]] || exit 19
  cp "$3" "$5"
  exit $?
fi
[[ "$1" == -check && "$2" == -env-file ]] && grep -q '^DISCORD_TOKEN=fixture' "$3"
BOT
cat > "$sandbox/scripts/build.sh" <<'BUILD'
#!/usr/bin/env bash
echo 'Source build requested' >&2
exit 17
BUILD
chmod +x "$sandbox"/mock/* "$sandbox"/bin/* "$sandbox"/scripts/build.sh
export PATH="$sandbox/mock:$PATH"

cd "$sandbox"
printf 'initial-unit\n' > deploy/discord-bot.service
printf 'initial-data\n' > data/bot.db
printf 'DISCORD_TOKEN=fixture-old\nDB_PATH=data/bot.db\nSTART_FAIL=1\n' > .env
if FAIL_BACKUP=1 bash scripts/install.sh; then
 echo 'Expected failed database snapshot to block install' >&2
 exit 1
else
 [[ $? == 19 ]]
fi
[[ ! -e var/lib/discord-bot/bot.db && ! -e etc/systemd/system/discord-bot.service ]]
touch var/lib/discord-bot/bot.db-wal
if bash scripts/install.sh; then
 echo 'Expected stale WAL to block install' >&2
 exit 1
fi
[[ ! -e var/lib/discord-bot/bot.db ]]
rm var/lib/discord-bot/bot.db-wal
if bash scripts/install.sh; then
  echo 'Expected install failure' >&2
  exit 1
fi
[[ ! -f etc/systemd/system/discord-bot.service && ! -f active ]]
# Correct the captured systemd configuration, then retry the partial install.
sed '/^START_FAIL=/d' .env > etc/discord-bot.env
bash scripts/install.sh
cmp data/bot.db var/lib/discord-bot/bot.db
cp opt/discord-bot/discord-bot old-binary
cp etc/discord-bot.env old-config
cp etc/systemd/system/discord-bot.service old-unit

printf '# replacement binary\n' >> bin/discord-bot-linux-amd64
printf 'replacement-unit\n' > deploy/discord-bot.service
printf 'DISCORD_TOKEN=fixture-new\nDB_PATH=custom.db\nSTART_FAIL=1\n' > new.env
if LOCK_FAIL=1 bash scripts/update.sh --binary bin/discord-bot-linux-amd64 --config new.env; then
  echo 'Expected rejected lock' >&2
  exit 1
fi
cmp old-config etc/discord-bot.env

if bash scripts/update.sh --binary bin/discord-bot-linux-amd64 --config new.env; then
  echo 'Expected startup failure' >&2
  exit 1
fi
cmp old-config etc/discord-bot.env
cmp old-unit etc/systemd/system/discord-bot.service
cmp old-binary opt/discord-bot/discord-bot
[[ -f active ]]

sed -i '/^START_FAIL=/d' new.env
bash scripts/update.sh --binary bin/discord-bot-linux-amd64 --config new.env
cmp bin/discord-bot-linux-amd64 opt/discord-bot/discord-bot
cmp deploy/discord-bot.service etc/systemd/system/discord-bot.service
grep -qx 'DISCORD_TOKEN=fixture-new' etc/discord-bot.env
! grep -q '^DB_PATH=' etc/discord-bot.env
[[ -f active ]]

if bash scripts/update.sh --source; then
  echo 'Expected source build failure even with a prebuilt binary present' >&2
  exit 1
else
  [[ $? == 17 ]]
fi
echo 'Deployment smoke tests passed'
