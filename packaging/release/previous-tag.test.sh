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
  got="$(bash "$SCRIPT" "$1" 2>stderr.txt)" || fail "$1: non-zero exit"
  [ "$got" = "$2" ] || fail "$1: got '$got', want '$2'"
  [ ! -s stderr.txt ] || fail "$1: unexpected stderr: $(cat stderr.txt)"
}

release v0.1.0
release v0.2.0
release v0.3.0-rc.1
release v0.3.0-rc.2
release nightly
release v0.3.0
release v0.4.0-beta.1
git tag v0.4.0 # the pre-release commit published unchanged
release v0.5.0-alpha.1
release v0.5.0-beta.1
release v0.5.0

expect v0.1.0 ""
expect v0.2.0 v0.1.0
expect v0.3.0-rc.1 v0.2.0
expect v0.3.0-rc.2 v0.2.0
expect v0.3.0 v0.2.0
expect v0.4.0 v0.3.0
expect v0.5.0-beta.1 v0.4.0
expect v0.5.0 v0.4.0

refuse() { # <exit status> <stderr> [argument...]
  want="$1" message="$2" rc=0
  shift 2
  bash "$SCRIPT" "$@" >stdout.txt 2>stderr.txt || rc=$?
  [ "$rc" -eq "$want" ] || fail "args ($*): exit $rc, want $want"
  [ "$(cat stderr.txt)" = "$message" ] || fail "args ($*): stderr was: $(cat stderr.txt)"
  [ ! -s stdout.txt ] || fail "args ($*): unexpected stdout"
}
refuse 2 "usage: previous-tag.sh <tag>"
refuse 2 "usage: previous-tag.sh <tag>" v0.1.0 v0.2.0
refuse 1 "unknown tag: v9.9.9" v9.9.9
echo "ok (previous-tag)"
