#!/usr/bin/env bash
# Exercises package.sh: argument guard, the files in the zip, a TUI without
# the executable bit, an output zip that already exists, and a relative output
# path in a new folder, which is how the release calls it.
set -euo pipefail

SCRIPT="$(cd "$(dirname "$0")" && pwd)/package.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
fail() { echo "FAIL $*" >&2; exit 1; }

for args in "" "one" "one two three" "one two three four five"; do
  rc=0
  # shellcheck disable=SC2086 # each word is one argument
  bash "$SCRIPT" $args 2>"$TMP/stderr.txt" >/dev/null || rc=$?
  [ "$rc" -eq 2 ] || fail "args ($args): exit $rc, want 2"
  grep -q "usage:" "$TMP/stderr.txt" || fail "args ($args): usage missing on stderr"
done
echo "ok (arg guard 0/1/3/5)"

printf '#!/bin/sh\necho tui\n' > "$TMP/tui"
printf '#!/bin/sh\necho gui\n' > "$TMP/gui"
chmod 0644 "$TMP/tui"
mkdir "$TMP/out"
echo old > "$TMP/stale.txt"
(cd "$TMP" && zip -q out/lens.zip stale.txt)

bash "$SCRIPT" "$TMP/tui" "$TMP/gui" 1.2.3 "$TMP/out/lens.zip" >/dev/null
mkdir "$TMP/unzipped"
unzip -q "$TMP/out/lens.zip" -d "$TMP/unzipped"
got="$(LC_ALL=C ls "$TMP/unzipped")"
[ "$got" = "$(printf 'AlbionLens.app\nalbion-lens\ninstall-access-bpf.sh')" ] || fail "files in the zip: $got"
echo "ok (an existing zip is replaced)"

[ "$("$TMP/unzipped/albion-lens")" = tui ] || fail "the TUI does not run"
[ "$("$TMP/unzipped/AlbionLens.app/Contents/MacOS/albion-lens-gui")" = gui ] || fail "the GUI does not run"
[ -x "$TMP/unzipped/install-access-bpf.sh" ] || fail "the permission setup is not executable"
echo "ok (programs are executable)"

mkdir "$TMP/work" "$TMP/tmpdir"
(cd "$TMP/work" && TMPDIR="$TMP/tmpdir" bash "$SCRIPT" ../tui ../gui 1.2.3 bin/lens.zip >/dev/null) || fail "relative output path"
[ -f "$TMP/work/bin/lens.zip" ] || fail "no zip at the relative path"
left="$(ls -A "$TMP/tmpdir")"
[ -z "$left" ] || fail "temporary files left behind: $left"
echo "ok (relative path in a new folder, nothing left behind)"
