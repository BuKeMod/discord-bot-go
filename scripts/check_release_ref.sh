#!/usr/bin/env bash
set -euo pipefail

tag=${1:?Supply a release tag}
branch=${2:?Supply the repository default branch}
if [[ ! $tag =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  echo 'Expected a stable release tag such as v1.2.3.' >&2
  exit 1
fi
git check-ref-format "refs/heads/$branch"
commit=$(git rev-parse --verify "refs/tags/$tag^{commit}")
default_tip=$(git rev-parse --verify "refs/remotes/origin/$branch^{commit}")
if [[ $commit != $(git rev-parse --verify 'HEAD^{commit}') ]]; then
  echo 'The release tag does not match the commit being built.' >&2
  exit 1
fi
if ! git merge-base --is-ancestor "$commit" "$default_tip"; then
  echo "Release tag $tag must point to a commit already on $branch." >&2
  exit 1
fi
printf '%s\n' "$commit"
