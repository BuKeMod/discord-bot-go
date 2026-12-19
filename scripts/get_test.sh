#!/usr/bin/env bash
# No network, sudo or real service paths. Only the verified fixture can write the marker.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$(mktemp -d)
trap 'rm -rf -- "$root"' EXIT
export FIXTURE="$root"
mkdir -p "$root"/{mock,package/bin,package/scripts}
sed -e 's|/etc/systemd/system/discord-bot.service|$FIXTURE/service|g' \
    -e 's|/opt/discord-bot/discord-bot|$FIXTURE/installed|g' \
    -e 's|</dev/tty|</dev/null|g' scripts/get.sh > "$root/get.sh"
cd "$root"
cat >mock/uname <<'EOF'
#!/usr/bin/env bash
if [[ "$1" == -s ]]; then echo Linux; else echo aarch64; fi
EOF
cat >mock/curl <<'EOF'
#!/usr/bin/env bash
set -eu
base=https://github.com/BuKeMod/discord-bot-go/releases
for arg in "$@"; do
  case "$arg" in
    "$base/latest") echo "$base/tag/v1.1.0"; exit 0;;
    "$base/download/v1.1.0/"*) from="$FIXTURE/${arg##*/}";;
  esac
done
cp "$from" "${!#}"
EOF
cat >mock/gh <<'EOF'
#!/usr/bin/env bash
set -eu
commit=0123456789abcdef0123456789abcdef01234567
if [[ $1 == api ]]; then
  [[ "$*" == 'api --hostname github.com repos/BuKeMod/discord-bot-go/commits/refs/tags/v1.1.0 --jq .sha' ]]
  if [[ ${PROVENANCE:-valid} == invalid-tag-commit ]]; then echo invalid; else echo "$commit"; fi
  exit 0
fi
[[ $1 == attestation && $2 == verify && -f $3 ]]
shift 3
[[ "$*" == "--hostname github.com --repo BuKeMod/discord-bot-go --signer-workflow BuKeMod/discord-bot-go/.github/workflows/ci.yml --source-ref refs/tags/v1.1.0 --source-digest $commit --deny-self-hosted-runners" ]]
[[ ${PROVENANCE:-valid} == valid ]]
EOF
cat >package/bin/discord-bot-linux-arm64 <<'EOF'
#!/usr/bin/env bash
if [[ "$1" == -version ]]; then
  touch "$FIXTURE/candidate-executed"
  echo "discord-bot ${TAG:-v1.1.0} (linux/arm64, go1.26)"
elif [[ "$*" == '--data-dir . -setup' ]]; then
  touch .env
else
  exit 1
fi
EOF
chmod +x mock/* package/bin/*
touch package/scripts/get.sh
echo 'test -f .env && touch "$FIXTURE/installed-ok"' > package/scripts/install.sh
echo 'test "$1" = --binary && test -x "$2" && touch "$FIXTURE/updated-ok"' > package/scripts/update.sh
export PATH="$FIXTURE/mock:$PATH"
archive=discord-bot-v1.1.0-linux-arm64.tar.gz
tar -czf "$archive" -C package .
sha256sum "$archive" | sed 's/ \*/  /' >SHA256SUMS
if TAG=v1.0.1 bash get.sh; then exit 1; fi
[[ ! -f installed-ok ]]
rm candidate-executed
if PROVENANCE=wrong-signer bash get.sh --require-provenance; then exit 1; fi
[[ ! -f candidate-executed && ! -f installed-ok ]]
if PROVENANCE=invalid-tag-commit bash get.sh --require-provenance; then exit 1; fi
[[ ! -f candidate-executed && ! -f installed-ok ]]
bash get.sh --require-provenance
[[ -f installed-ok ]]
bash get.sh
[[ -f installed-ok ]]
touch service
bash get.sh --update
[[ -f updated-ok ]]
rm updated-ok
printf damaged >> "$archive"
if bash get.sh --update; then exit 1; fi
[[ ! -f updated-ok ]]
echo 'Bootstrap tests passed'
