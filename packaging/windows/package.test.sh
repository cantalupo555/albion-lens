#!/usr/bin/env bash
# Exercises package.sh: argument guard, the files in the zip, an output zip
# that already exists, and a relative output path in a new folder, which is how
# the release calls it. A missing program or a failing 7z must not touch the
# output. One case runs the script directly, as BUILD.md does, with spaces in
# the paths.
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
mkdir "$TMP/out" "$TMP/unzipped" "$TMP/work" "$TMP/fakebin" "$TMP/kept" "$TMP/with space"
echo old > "$TMP/stale.txt"
(cd "$TMP" && 7z a -tzip -bso0 out/lens.zip stale.txt)
bash "$SCRIPT" "$TMP/tui" "$TMP/gui" "$TMP/out/lens.zip" >/dev/null
[ "$(head -c 4 "$TMP/out/lens.zip" | od -An -tx1 | tr -d ' \n')" = 504b0304 ] || fail "the output is not in the zip format"
(cd "$TMP/unzipped" && 7z x -y -bso0 ../out/lens.zip)
got="$(LC_ALL=C ls "$TMP/unzipped")"
[ "$got" = "$(printf 'albion-lens-gui.exe\nalbion-lens.exe')" ] || fail "files in the zip: $got"
cmp "$TMP/tui" "$TMP/unzipped/albion-lens.exe" || fail "the TUI is another file"
cmp "$TMP/gui" "$TMP/unzipped/albion-lens-gui.exe" || fail "the GUI is another file"
echo "ok (both programs, and an existing zip is replaced)"

(cd "$TMP/work" && bash "$SCRIPT" ../tui ../gui bin/lens.zip >/dev/null) || fail "relative output path"
[ "$(ls -A "$TMP/work/bin")" = lens.zip ] || fail "not just the zip at the relative path: $(ls -A "$TMP/work/bin")"
echo "ok (relative path in a new folder, nothing left behind)"

cp "$TMP/tui" "$TMP/with space/the tui"
cp "$TMP/gui" "$TMP/with space/the gui"
"$SCRIPT" "$TMP/with space/the tui" "$TMP/with space/the gui" "$TMP/with space/new dir/the lens.zip" >/dev/null || fail "run directly, with spaces"
[ -f "$TMP/with space/new dir/the lens.zip" ] || fail "no zip at the path with spaces"
echo "ok (run directly, with spaces in the paths)"

echo previous > "$TMP/kept/kept.zip"
for programs in "missing gui" "tui missing"; do
  read -r tui gui <<< "$programs"
  for zip in new.zip kept.zip; do
    if bash "$SCRIPT" "$TMP/$tui" "$TMP/$gui" "$TMP/kept/$zip" >/dev/null 2>&1; then
      fail "($programs): succeeded without a program"
    fi
  done
  [ "$(cat "$TMP/kept/kept.zip")" = previous ] || fail "($programs): the previous zip was changed"
  [ "$(ls -A "$TMP/kept")" = kept.zip ] || fail "($programs): files left behind: $(ls -A "$TMP/kept")"
done
echo "ok (a missing program stops it and keeps the previous zip)"

printf '#!/bin/sh\npwd > "$STAGE_LOG"\necho partial > "$4"\nexit 1\n' > "$TMP/fakebin/7z" # $4 is the archive
chmod +x "$TMP/fakebin/7z"
if STAGE_LOG="$TMP/stage.txt" PATH="$TMP/fakebin:$PATH" bash "$SCRIPT" "$TMP/tui" "$TMP/gui" "$TMP/kept/kept.zip" >/dev/null 2>&1; then
  fail "succeeded when 7z failed"
fi
[ "$(cat "$TMP/kept/kept.zip")" = previous ] || fail "a failed 7z changed the previous zip"
[ "$(ls -A "$TMP/kept")" = kept.zip ] || fail "a failed 7z left files behind"
[ "$(dirname "$(cat "$TMP/stage.txt")")" -ef "$TMP/kept" ] || fail "the zip was made in $(cat "$TMP/stage.txt"), not beside the output"
echo "ok (a failed 7z keeps the previous zip)"
