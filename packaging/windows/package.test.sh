#!/usr/bin/env bash
# Exercises package.sh: argument guard, the files in the zip, an output zip
# that already exists, and a relative output path in a new folder, which is how
# the release calls it. A missing program or a failing 7z must not touch the
# output.
set -euo pipefail

SCRIPT="$(cd "$(dirname "$0")" && pwd)/package.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
fail() { echo "FAIL $*" >&2; exit 1; }

for args in "" "one" "one two" "one two three four"; do
  rc=0
  # shellcheck disable=SC2086 # each word is one argument
  bash "$SCRIPT" $args 2>"$TMP/stderr.txt" >/dev/null || rc=$?
  [ "$rc" -eq 2 ] || fail "args ($args): exit $rc, want 2"
  grep -q "usage:" "$TMP/stderr.txt" || fail "args ($args): usage missing on stderr"
done
echo "ok (arg guard 0/1/2/4)"

echo tui > "$TMP/tui"
echo gui > "$TMP/gui"
mkdir "$TMP/out" "$TMP/unzipped" "$TMP/work" "$TMP/tmpdir" "$TMP/fakebin"
echo old > "$TMP/stale.txt"
(cd "$TMP" && 7z a -tzip -bso0 out/lens.zip stale.txt)
bash "$SCRIPT" "$TMP/tui" "$TMP/gui" "$TMP/out/lens.zip" >/dev/null
(cd "$TMP/unzipped" && 7z x -y -bso0 ../out/lens.zip)
got="$(LC_ALL=C ls "$TMP/unzipped")"
[ "$got" = "$(printf 'albion-lens-gui.exe\nalbion-lens.exe')" ] || fail "files in the zip: $got"
cmp "$TMP/tui" "$TMP/unzipped/albion-lens.exe" || fail "the TUI is another file"
cmp "$TMP/gui" "$TMP/unzipped/albion-lens-gui.exe" || fail "the GUI is another file"
echo "ok (both programs, and an existing zip is replaced)"

(cd "$TMP/work" && TMPDIR="$TMP/tmpdir" bash "$SCRIPT" ../tui ../gui bin/lens.zip >/dev/null) || fail "relative output path"
[ -f "$TMP/work/bin/lens.zip" ] || fail "no zip at the relative path"
[ -z "$(ls -A "$TMP/tmpdir")" ] || fail "temporary files left behind"
echo "ok (relative path in a new folder, nothing left behind)"

echo previous > "$TMP/kept.zip"
for programs in "missing gui" "tui missing"; do
  read -r tui gui <<< "$programs"
  for zip in new.zip kept.zip; do
    if TMPDIR="$TMP/tmpdir" bash "$SCRIPT" "$TMP/$tui" "$TMP/$gui" "$TMP/$zip" >/dev/null 2>&1; then
      fail "($programs): succeeded without a program"
    fi
  done
  [ ! -e "$TMP/new.zip" ] || fail "($programs): a partial zip was written"
  [ "$(cat "$TMP/kept.zip")" = previous ] || fail "($programs): the previous zip was changed"
  [ -z "$(ls -A "$TMP/tmpdir")" ] || fail "($programs): temporary files left behind"
done
echo "ok (a missing program stops it and keeps the previous zip)"

printf '#!/bin/sh\necho partial > "$4"\nexit 1\n' > "$TMP/fakebin/7z" # $4 is the archive
chmod +x "$TMP/fakebin/7z"
if PATH="$TMP/fakebin:$PATH" bash "$SCRIPT" "$TMP/tui" "$TMP/gui" "$TMP/kept.zip" >/dev/null 2>&1; then
  fail "succeeded when 7z failed"
fi
[ "$(cat "$TMP/kept.zip")" = previous ] || fail "a failed 7z changed the previous zip"
echo "ok (a failed 7z keeps the previous zip)"
