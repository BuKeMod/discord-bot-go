#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

arch="${1:-}"
case "$arch" in amd64|arm64) ;; *) echo 'Usage: bash scripts/package.sh amd64|arm64' >&2; exit 2;; esac
binary="bin/discord-bot-linux-$arch"
[[ -f "$binary" ]] || { echo "Build $binary first (go run ./cmd/botdev build -os linux -arch $arch)." >&2; exit 1; }
archive="bin/discord-bot-linux-$arch.tar.gz"
# Explicit archive modes also work when the build machine uses Windows ACLs.
tar_command=tar
if command -v gtar >/dev/null; then
  tar_command=gtar
fi
if [[ $("$tar_command" --version) != *'GNU tar'* ]]; then
  echo 'Packaging requires GNU tar (tar or gtar).' >&2
  exit 1
fi
stage=$(mktemp "bin/.package.XXXXXX")
trap 'rm -f "$stage" "$stage.gz"' EXIT
"$tar_command" --mode=0755 -cf "$stage" "$binary" scripts/install.sh scripts/update.sh
"$tar_command" --mode=0644 -rf "$stage" .env.example README.md setup-preview.svg LICENSE deploy/discord-bot.service
gzip -c "$stage" > "$stage.gz"
mv "$stage.gz" "$archive"
echo "Packaged $archive"
