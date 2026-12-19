#!/usr/bin/env bash
set -euo pipefail

# Ubuntu installer for the latest stable GitHub release. Invoke with:
#   curl --proto =https --proto-redir =https -fsSL https://raw.githubusercontent.com/BuKeMod/discord-bot-go/main/scripts/get.sh | bash

repo=BuKeMod/discord-bot-go
api=https://github.com/$repo
mode=install
require_provenance=false
while [[ $# -gt 0 ]]; do
  case "$1" in
    --update) mode=update ;;
    --require-provenance) require_provenance=true ;;
    *) echo 'Usage: get.sh [--update] [--require-provenance]' >&2; exit 2 ;;
  esac
  shift
done
if "$require_provenance"; then
  command -v gh >/dev/null || { echo 'GitHub CLI is required to verify release provenance.' >&2; exit 1; }
fi
command -v curl >/dev/null || { echo 'curl is required.' >&2; exit 1; }
command -v tar >/dev/null || { echo 'tar is required.' >&2; exit 1; }
command -v sha256sum >/dev/null || { echo 'sha256sum is required.' >&2; exit 1; }
[[ $(uname -s) == Linux ]] || { echo 'This installer supports Ubuntu Linux only.' >&2; exit 1; }
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) echo "Unsupported Linux CPU: $(uname -m)" >&2; exit 1 ;;
esac

# Resolve the moving latest URL once, then use its version tag for every asset.
latest_url=$(curl --proto =https --proto-redir =https -fsSL -o /dev/null -w '%{url_effective}' "$api/releases/latest")
tag=${latest_url##*/tag/}
[[ $latest_url == "$api/releases/tag/"* && $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || {
  echo "Could not resolve a stable release tag from: $latest_url" >&2; exit 1;
}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
archive="discord-bot-$tag-linux-$arch.tar.gz"
base="$api/releases/download/$tag"
curl --proto =https --proto-redir =https -fsSL "$base/$archive" -o "$work/$archive"
curl --proto =https --proto-redir =https -fsSL "$base/SHA256SUMS" -o "$work/SHA256SUMS"
mapfile -t checksum_lines < <(awk -v file="$archive" 'NF==2 && $2==file && $1~/^[0-9a-f]+$/ && length($1)==64 {print $1 "  " file}' "$work/SHA256SUMS")
[[ ${#checksum_lines[@]} == 1 ]] || { echo "SHA256SUMS must contain exactly one checksum for $archive." >&2; exit 1; }
(cd "$work" && printf '%s\n' "${checksum_lines[0]}" | sha256sum -c --status)
if "$require_provenance"; then
  commit=$(gh api --hostname github.com "repos/$repo/commits/refs/tags/$tag" --jq .sha)
  [[ $commit =~ ^[0-9a-f]{40}$ ]] || { echo 'Could not resolve the release tag commit.' >&2; exit 1; }
  gh attestation verify "$work/$archive" --hostname github.com --repo "$repo" \
    --signer-workflow "$repo/.github/workflows/ci.yml" \
    --source-ref "refs/tags/$tag" --source-digest "$commit" --deny-self-hosted-runners
fi

mkdir "$work/package"
tar -xzf "$work/$archive" -C "$work/package"
[[ -f "$work/package/scripts/get.sh" && -f "$work/package/scripts/update.sh" ]] || {
  echo 'The latest stable package does not support this installer yet.' >&2; exit 1;
}
binary="$work/package/bin/discord-bot-linux-$arch"
[[ -f $binary && -x $binary ]] || { echo 'Release archive lacks the expected Linux binary.' >&2; exit 1; }
version_output=$("$binary" -version)
[[ $version_output == "discord-bot $tag (linux/$arch,"* ]] || {
  echo "Release binary version mismatch. Expected $tag for linux/$arch; got: $version_output" >&2; exit 1;
}

if [[ $mode == update || -f /etc/systemd/system/discord-bot.service ]]; then
  # Existing installs use the rollback-capable updater and preserve their data/config.
  [[ -f /etc/systemd/system/discord-bot.service ]] || { echo 'Cannot update: Discord bot is not installed.' >&2; exit 1; }
  installed_version=$(/opt/discord-bot/discord-bot -version 2>/dev/null || true)
  installed_version=${installed_version#discord-bot }
  installed_version=${installed_version%% *}
  if [[ $installed_version == "$tag" ]]; then echo "Already running $tag."; exit 0; fi
  if [[ $installed_version =~ ^v([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
    installed_major=${BASH_REMATCH[1]}; installed_minor=${BASH_REMATCH[2]}; installed_patch=${BASH_REMATCH[3]}
    IFS=. read -r next_major next_minor next_patch <<< "${tag#v}"
    if (( installed_major > next_major || (installed_major == next_major && installed_minor > next_minor) ||
          (installed_major == next_major && installed_minor == next_minor && installed_patch > next_patch) )); then
      echo "Refusing to downgrade installed $installed_version to $tag." >&2; exit 1
    fi
  fi
  bash "$work/package/scripts/update.sh" --binary "$binary"
  exit 0
fi

# Configure the bot from the extracted package before handing off to the system installer.
(cd "$work/package" && "$binary" --data-dir . -setup </dev/tty)
(cd "$work/package" && bash scripts/install.sh)
