#!/usr/bin/env bash
# Run without root or systemd. The scripts operate on an isolated copy of the paths.
set -euo pipefail
cd "$(dirname "$0")/.."
sandbox=$(mktemp -d)
trap 'rm -rf -- "$sandbox"' EXIT
export DEPLOY_TEST_ROOT="$sandbox"
mkdir -p "$sandbox"/{mock,scripts,deploy,bin,etc/systemd/system,data}
touch "$sandbox/existing-command"
for script in install update; do
  sed -e 's|/opt/discord-bot|$DEPLOY_TEST_ROOT/opt/discord-bot|g' \
    -e 's|/usr/local/bin/discord-bot|$DEPLOY_TEST_ROOT/existing-command|g' \
    -e 's|/var/lib/discord-bot|$DEPLOY_TEST_ROOT/var/lib/discord-bot|g' \
    -e 's|/etc/discord-bot.env|$DEPLOY_TEST_ROOT/etc/discord-bot.env|g' \
    -e 's|/etc/systemd/system|$DEPLOY_TEST_ROOT/etc/systemd/system|g' \
    -e 's|/run/discord-bot-update.lock|"$DEPLOY_TEST_ROOT/lock"|g' \
    "scripts/$script.sh" > "$sandbox/scripts/$script.sh"
done
cat > "$sandbox/mock/sudo" <<'MOCK'
#!/usr/bin/env bash
export DEPLOY_TEST_UID=root
case "$1" in
  -v) exit 0;;
  -u)
    export DEPLOY_TEST_UID="$2"
    shift 2
    if [[ "$1" == -- ]]; then shift; fi
    exec "$@";;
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
  cp)
    if [[ ${FAIL_SNAPSHOT:-0} == 1 && "$3" == */bot.db ]]; then exit 28; fi
    exec "$@";;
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
  'stop discord-bot'|'disable --now discord-bot')
    touch stopped
    rm -f active
    if [[ ${LOSE_DB_ON_STOP:-0} == 1 ]]; then
      mv var/lib/discord-bot/bot.db displaced.db
    fi;;
  'start discord-bot'|'enable --now discord-bot')
    if [[ ${FAIL_RESTORED_START:-0} == 1 ]] && grep -q '^initial-unit' etc/systemd/system/discord-bot.service; then
      exit 1
    fi
    if grep -q '^FAIL_HEALTH=1$' etc/discord-bot.env; then
      printf 'modified during failed start\n' > var/lib/discord-bot/bot.db
      touch var/lib/discord-bot/bot.db-wal
    fi
    if grep -q '^START_FAIL=1$' etc/discord-bot.env; then exit 1; fi
    touch active
    ;;
  'status discord-bot'|'--no-pager status discord-bot') test -f active;;
  *) echo "Unexpected systemctl call: $*" >&2; exit 2;;
esac
MOCK
cat > "$sandbox/bin/discord-bot-linux-amd64" <<'BOT'
#!/usr/bin/env bash
printf '%s %s\n' "$1" "${DEPLOY_TEST_UID:-caller}" >> "$DEPLOY_TEST_ROOT/bot-invocations"
if [[ ${DEPLOY_TEST_UID:-caller} == root ]]; then
  printf 'Bot ran as root for %s\n' "$1" >&2
  exit 91
fi
if [[ "$1" == -health ]]; then
  ! grep -q '^FAIL_HEALTH=1$' "$DEPLOY_TEST_ROOT/etc/discord-bot.env"
  exit $?
fi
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
sed -e '/^START_FAIL=/d' -e '/^DB_PATH=/d' .env > etc/discord-bot.env
bash scripts/install.sh
cmp data/bot.db var/lib/discord-bot/bot.db
cp opt/discord-bot/discord-bot old-binary
cp etc/discord-bot.env old-config
cp etc/systemd/system/discord-bot.service old-unit

printf '# replacement binary\n' >> bin/discord-bot-linux-amd64
printf 'replacement-unit\nExecStart=/fixture -serve-health\n' > deploy/discord-bot.service
printf 'DISCORD_TOKEN=fixture-new\nDB_PATH=custom.db\nFAIL_HEALTH=1\n' > new.env
if LOCK_FAIL=1 bash scripts/update.sh --binary bin/discord-bot-linux-amd64 --config new.env; then
  echo 'Expected rejected lock' >&2
  exit 1
fi
cmp old-config etc/discord-bot.env

db=var/lib/discord-bot/bot.db
rm -f stopped
mv "$db" saved.db
for state in missing empty directory; do
  case "$state" in
    empty) touch "$db";;
    directory) rm "$db"; mkdir "$db";;
  esac
  if bash scripts/update.sh --binary bin/discord-bot-linux-amd64 >failure.log 2>&1; then
    echo "Accepted $state database" >&2
    exit 1
  fi
  grep -q 'Live database' failure.log
  [[ -f active && ! -e stopped ]]
  cmp old-binary opt/discord-bot/discord-bot
done
rmdir "$db"
mv saved.db "$db"
if LOSE_DB_ON_STOP=1 bash scripts/update.sh --binary bin/discord-bot-linux-amd64 >failure.log 2>&1; then
  echo 'Accepted database loss during shutdown' >&2
  exit 1
fi
grep -q 'Live database' failure.log
[[ ! -e active && ! -e "$db" ]]
cmp old-config etc/discord-bot.env
cmp old-unit etc/systemd/system/discord-bot.service
cmp old-binary opt/discord-bot/discord-bot
mv displaced.db "$db"
systemctl start discord-bot
rm -f stopped
if FAIL_SNAPSHOT=1 bash scripts/update.sh --binary bin/discord-bot-linux-amd64; then
  echo 'Expected database snapshot failure' >&2
  exit 1
else
  [[ $? == 28 ]]
fi
[[ -f stopped && -f active ]]
cmp old-binary opt/discord-bot/discord-bot
cmp data/bot.db "$db"

if bash scripts/update.sh --binary bin/discord-bot-linux-amd64 --config new.env; then
  echo 'Expected startup failure' >&2
  exit 1
fi
cmp old-config etc/discord-bot.env
cmp old-unit etc/systemd/system/discord-bot.service
cmp old-binary opt/discord-bot/discord-bot
cmp data/bot.db var/lib/discord-bot/bot.db
[[ ! -e var/lib/discord-bot/bot.db-wal ]]
[[ -f active ]]

sed -i '/^FAIL_HEALTH=/d' new.env
printf 'before update\n' > "$db-wal"
bash scripts/update.sh --binary bin/discord-bot-linux-amd64 --config new.env
cmp bin/discord-bot-linux-amd64 opt/discord-bot/discord-bot
cmp deploy/discord-bot.service etc/systemd/system/discord-bot.service
grep -qx 'DISCORD_TOKEN=fixture-new' etc/discord-bot.env
! grep -q '^DB_PATH=' etc/discord-bot.env
[[ -f active ]]
printf 'after update\n' > "$db"
rm "$db-wal"
touch "$db-shm"
if bash scripts/update.sh --rollback; then exit 1; fi
grep -qx 'after update' "$db"
cp opt/discord-bot/rollback/db intact
printf 'corruption\n' >> opt/discord-bot/rollback/db
if bash scripts/update.sh --rollback --yes; then exit 1; fi
grep -qx 'after update' "$db"
cp intact opt/discord-bot/rollback/db
if FAIL_RESTORED_START=1 bash scripts/update.sh --rollback --yes >rollback-failure.log 2>&1; then exit 1; fi
grep -q 'Undo snapshot retained' rollback-failure.log
cmp intact opt/discord-bot/rollback/db
grep -qx 'after update' "$db"
cmp bin/discord-bot-linux-amd64 opt/discord-bot/discord-bot
[[ -f active ]]
bash scripts/update.sh --rollback --yes
cmp old-config etc/discord-bot.env
cmp old-unit etc/systemd/system/discord-bot.service
cmp old-binary opt/discord-bot/discord-bot
cmp data/bot.db "$db"
grep -qx 'before update' "$db-wal"
[[ ! -e "$db-shm" && -f active ]]
grep -qx 'after update' opt/discord-bot/rollback/db

grep -qx -- '-check discord-bot' bot-invocations
grep -qx -- '-health discord-bot' bot-invocations
if grep -q ' root$' bot-invocations; then exit 1; fi

if bash scripts/update.sh --source; then
  echo 'Expected source build failure even with a prebuilt binary present' >&2
  exit 1
else
  [[ $? == 17 ]]
fi
echo 'Deployment smoke tests passed'
