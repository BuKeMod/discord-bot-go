#!/usr/bin/env bash
set -euo pipefail
checker=$(cd "$(dirname "$0")" && pwd)/check_release_ref.sh
fixture=$(mktemp -d)
trap 'rm -rf -- "$fixture"' EXIT
cd "$fixture"
git init -q
git config user.name 'Release fixture'
git config user.email 'fixture@example.test'
tree=$(git mktree </dev/null)
base=$(git commit-tree -m base "$tree")
reviewed=$(git commit-tree -m reviewed -p "$base" "$tree")
unreviewed=$(git commit-tree -m unreviewed -p "$base" "$tree")
git update-ref refs/remotes/origin/main "$reviewed"
git update-ref refs/heads/fixture "$reviewed"
git symbolic-ref HEAD refs/heads/fixture
git tag -a v1.2.3 "$reviewed" -m 'Annotated release fixture'
[[ $(bash "$checker" v1.2.3 main) == "$reviewed" ]]

git tag v1.2.4 "$unreviewed"
if bash "$checker" v1.2.4 main > error.log 2>&1; then exit 1; fi
grep -q 'does not match' error.log
git update-ref refs/heads/fixture "$unreviewed"
if bash "$checker" v1.2.4 main > error.log 2>&1; then exit 1; fi
grep -q 'must point to a commit already on main' error.log
if bash "$checker" v1.02.4 main; then exit 1; fi
echo 'Release tag verification passed'
