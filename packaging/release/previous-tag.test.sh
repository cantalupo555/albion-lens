#!/usr/bin/env bash
# Exercises previous-tag.sh in a throwaway repository.
set -euo pipefail

SCRIPT="$(cd "$(dirname "$0")" && pwd)/previous-tag.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
fail() { echo "FAIL $*" >&2; exit 1; }

cd "$TMP"
git init -q
release() { # <tag>: a new commit with that tag
  git -c user.name=test -c user.email=test@example.com -c commit.gpgsign=false \
    commit -q --allow-empty -m "test(release): $1"
  git -c tag.gpgsign=false tag "$1"
}
expect() { # <tag> <previous>
  got="$(bash "$SCRIPT" "$1")"
  [ "$got" = "$2" ] || fail "$1: got '$got', want '$2'"
}

release v0.1.0
release v0.2.0
release v0.3.0-rc.1
release v0.3.0-rc.2
release nightly
release v0.3.0
release v0.4.0-beta.1
git tag v0.4.0 # the pre-release commit published unchanged

expect v0.1.0 ""
expect v0.2.0 v0.1.0
expect v0.3.0-rc.1 v0.2.0
expect v0.3.0-rc.2 v0.2.0
expect v0.3.0 v0.2.0
expect v0.4.0 v0.3.0

for args in "" "v0.1.0 v0.2.0"; do
  rc=0
  # shellcheck disable=SC2086 # each word is one argument
  bash "$SCRIPT" $args >/dev/null 2>&1 || rc=$?
  [ "$rc" -eq 2 ] || fail "args ($args): exit $rc, want 2"
done
rc=0
bash "$SCRIPT" v9.9.9 >/dev/null 2>&1 || rc=$?
[ "$rc" -eq 1 ] || fail "unknown tag: exit $rc, want 1"
echo "ok (previous-tag)"
