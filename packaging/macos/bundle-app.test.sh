#!/usr/bin/env bash
# Exercises bundle-app.sh: argument guard (0/1/2/4 args), version
# validation boundaries (including no partial bundle on rejection),
# and the happy-path bundle structure (executable contents, chmod
# contract, CFBundleExecutable pairing, plist validity + versions).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
SCRIPT="$SCRIPT_DIR/bundle-app.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

check_bad_args() {
  local desc="$1"; shift
  out="$(bash "$SCRIPT" ${@+"$@"} 2>"$TMP/stderr.txt")" && { echo "FAIL args ($desc): expected exit 2" >&2; exit 1; } || rc=$?
  [ "$rc" -eq 2 ] || { echo "FAIL args ($desc): exit $rc, want 2" >&2; exit 1; }
  grep -q "usage:" "$TMP/stderr.txt" || { echo "FAIL args ($desc): usage missing on stderr" >&2; exit 1; }
  echo "$out" | grep -q "usage:" && { echo "FAIL args ($desc): usage leaked to stdout" >&2; exit 1; } || true
}
check_bad_args "0 args"
check_bad_args "1 arg" one
check_bad_args "2 args" one two
check_bad_args "4 args" one two three four
echo "ok (arg guard 0/1/2/4)"

printf '#!/bin/sh\necho stub-gui\n' > "$TMP/stub-gui"
chmod +x "$TMP/stub-gui"
out="$(bash "$SCRIPT" "" 1.2.3 "$TMP/outempty1" 2>"$TMP/stderr.txt")" && { echo "FAIL empty-binary: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL empty-binary: exit $rc, want 2" >&2; exit 1; }
grep -q "must be non-empty" "$TMP/stderr.txt" || { echo "FAIL empty-binary: diagnostic missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "must be non-empty" && { echo "FAIL empty-binary: diagnostic leaked to stdout" >&2; exit 1; } || true
out="$(bash "$SCRIPT" "$TMP/stub-gui" 1.2.3 "" 2>"$TMP/stderr.txt")" && { echo "FAIL empty-outdir: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL empty-outdir: exit $rc, want 2" >&2; exit 1; }
grep -q "must be non-empty" "$TMP/stderr.txt" || { echo "FAIL empty-outdir: diagnostic missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "must be non-empty" && { echo "FAIL empty-outdir: diagnostic leaked to stdout" >&2; exit 1; } || true
echo "ok (empty binary/out-dir rejected, no bundle)"
[ ! -e "$TMP/outempty1/AlbionLens.app" ] || { echo "FAIL empty-binary: bundle skeleton created despite rejection" >&2; exit 1; }
[ ! -e "$TMP/outempty1" ] || { echo "FAIL empty-binary: OUT_DIR created despite preflight rejection" >&2; exit 1; }

# Missing binary: preflight must fail the script (exit 2, no Created).
out="$(bash "$SCRIPT" "$TMP/does-not-exist" 1.2.3 "$TMP/outmissing" 2>"$TMP/stderr.txt")" && { echo "FAIL missing-binary: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL missing-binary: exit $rc, want 2" >&2; exit 1; }
grep -q "binary not found" "$TMP/stderr.txt" || { echo "FAIL missing-binary: diagnostic missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "binary not found" && { echo "FAIL missing-binary: diagnostic leaked to stdout" >&2; exit 1; } || true
echo "$out" | grep -q "Created" && { echo "FAIL missing-binary: printed Created despite failed copy" >&2; exit 1; } || true
echo "ok (missing binary fails)"
[ ! -e "$TMP/outmissing/AlbionLens.app" ] || { echo "FAIL missing-binary: bundle skeleton created despite preflight rejection" >&2; exit 1; }
[ ! -e "$TMP/outmissing" ] || { echo "FAIL missing-binary: OUT_DIR created despite preflight rejection" >&2; exit 1; }

# Directory as binary: preflight regular-file check must reject (exit 2).
mkdir -p "$TMP/dirbinary"
out="$(bash "$SCRIPT" "$TMP/dirbinary" 1.2.3 "$TMP/outdirbin" 2>"$TMP/stderr.txt")" && { echo "FAIL directory-binary: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL directory-binary: exit $rc, want 2" >&2; exit 1; }
grep -q "binary not found" "$TMP/stderr.txt" || { echo "FAIL directory-binary: diagnostic missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "binary not found" && { echo "FAIL directory-binary: diagnostic leaked to stdout" >&2; exit 1; } || true
[ ! -e "$TMP/outdirbin/AlbionLens.app" ] || { echo "FAIL directory-binary: bundle skeleton created despite preflight rejection" >&2; exit 1; }
[ ! -e "$TMP/outdirbin" ] || { echo "FAIL directory-binary: OUT_DIR created despite preflight rejection" >&2; exit 1; }
echo "ok (directory binary rejected by preflight)"

# Post-preflight failure: OUT_DIR is a regular file, so mkdir/cp/sed must
# fail the script (set -e) instead of printing Created and exiting 0.
printf 'not a directory\n' > "$TMP/outfile"
out="$(bash "$SCRIPT" "$TMP/stub-gui" 1.2.3 "$TMP/outfile" 2>&1)" && { echo "FAIL post-preflight: expected nonzero exit" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL post-preflight: exit $rc, want nonzero" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL post-preflight: printed Created despite failed mkdir/cp/sed" >&2; exit 1; } || true
echo "ok (post-preflight failure propagates, no Created)"

# Missing Info.plist next to the script copy: preflight must reject the script.
mkdir -p "$TMP/noplist"
cp "$SCRIPT" "$TMP/noplist/bundle-app.sh"
cp "$SCRIPT_DIR/icons.icns" "$TMP/noplist/icons.icns"
printf '#!/bin/sh\necho stub\n' > "$TMP/stub2"
out="$(bash "$TMP/noplist/bundle-app.sh" "$TMP/stub2" 1.2.3 "$TMP/outnoplist" 2>"$TMP/stderr.txt")" && { echo "FAIL missing-plist: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL missing-plist: exit $rc, want 2" >&2; exit 1; }
grep -q "Info.plist not found" "$TMP/stderr.txt" || { echo "FAIL missing-plist: diagnostic missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "Info.plist not found" && { echo "FAIL missing-plist: diagnostic leaked to stdout" >&2; exit 1; } || true
echo "$out" | grep -q "Created" && { echo "FAIL missing-plist: printed Created despite failed preflight" >&2; exit 1; } || true
echo "ok (missing plist fails)"
[ ! -e "$TMP/outnoplist/AlbionLens.app" ] || { echo "FAIL missing-plist: bundle skeleton created despite preflight rejection" >&2; exit 1; }
[ ! -e "$TMP/outnoplist" ] || { echo "FAIL missing-plist: OUT_DIR created despite preflight rejection" >&2; exit 1; }

# Missing icons.icns next to the script copy (plist present): preflight must fail.
mkdir -p "$TMP/noicon"
cp "$SCRIPT" "$TMP/noicon/bundle-app.sh"
cp "$SCRIPT_DIR/Info.plist" "$TMP/noicon/Info.plist"
out="$(bash "$TMP/noicon/bundle-app.sh" "$TMP/stub2" 1.2.3 "$TMP/outnoicon" 2>"$TMP/stderr.txt")" && { echo "FAIL missing-icon: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL missing-icon: exit $rc, want 2" >&2; exit 1; }
grep -q "icons.icns not found" "$TMP/stderr.txt" || { echo "FAIL missing-icon: diagnostic missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "icons.icns not found" && { echo "FAIL missing-icon: diagnostic leaked to stdout" >&2; exit 1; } || true
echo "$out" | grep -q "Created" && { echo "FAIL missing-icon: printed Created despite failed preflight" >&2; exit 1; } || true
echo "ok (missing icon fails)"
[ ! -e "$TMP/outnoicon/AlbionLens.app" ] || { echo "FAIL missing-icon: bundle skeleton created despite preflight rejection" >&2; exit 1; }
[ ! -e "$TMP/outnoicon" ] || { echo "FAIL missing-icon: OUT_DIR created despite preflight rejection" >&2; exit 1; }

# Directory as Info.plist: preflight regular-file check must reject (exit 2).
mkdir -p "$TMP/noplistdir/Info.plist"
cp "$SCRIPT" "$TMP/noplistdir/bundle-app.sh"
cp "$SCRIPT_DIR/icons.icns" "$TMP/noplistdir/icons.icns"
out="$(bash "$TMP/noplistdir/bundle-app.sh" "$TMP/stub2" 1.2.3 "$TMP/outnoplistdir" 2>"$TMP/stderr.txt")" && { echo "FAIL dir-plist: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL dir-plist: exit $rc, want 2" >&2; exit 1; }
grep -q "Info.plist not found" "$TMP/stderr.txt" || { echo "FAIL dir-plist: diagnostic missing on stderr" >&2; exit 1; }
[ ! -e "$TMP/outnoplistdir/AlbionLens.app" ] || { echo "FAIL dir-plist: bundle skeleton created despite preflight rejection" >&2; exit 1; }
[ ! -e "$TMP/outnoplistdir" ] || { echo "FAIL dir-plist: OUT_DIR created despite preflight rejection" >&2; exit 1; }
echo "ok (directory Info.plist rejected by preflight)"

# Directory as icons.icns: preflight regular-file check must reject (exit 2).
mkdir -p "$TMP/noicondir/icons.icns"
cp "$SCRIPT" "$TMP/noicondir/bundle-app.sh"
cp "$SCRIPT_DIR/Info.plist" "$TMP/noicondir/Info.plist"
out="$(bash "$TMP/noicondir/bundle-app.sh" "$TMP/stub2" 1.2.3 "$TMP/outnoicondir" 2>"$TMP/stderr.txt")" && { echo "FAIL dir-icon: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL dir-icon: exit $rc, want 2" >&2; exit 1; }
grep -q "icons.icns not found" "$TMP/stderr.txt" || { echo "FAIL dir-icon: diagnostic missing on stderr" >&2; exit 1; }
[ ! -e "$TMP/outnoicondir/AlbionLens.app" ] || { echo "FAIL dir-icon: bundle skeleton created despite preflight rejection" >&2; exit 1; }
[ ! -e "$TMP/outnoicondir" ] || { echo "FAIL dir-icon: OUT_DIR created despite preflight rejection" >&2; exit 1; }
echo "ok (directory icons.icns rejected by preflight)"

# Empty (0-byte) sources: -s preflight must reject all three inputs.
: > "$TMP/stub-empty"
out="$(bash "$SCRIPT" "$TMP/stub-empty" 1.2.3 "$TMP/outemptybin2" 2>"$TMP/stderr.txt")" && { echo "FAIL empty-binary: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL empty-binary: exit $rc, want 2" >&2; exit 1; }
grep -q "binary not found or unreadable" "$TMP/stderr.txt" || { echo "FAIL empty-binary: diagnostic missing on stderr" >&2; exit 1; }
[ ! -e "$TMP/outemptybin2" ] || { echo "FAIL empty-binary: OUT_DIR created despite preflight rejection" >&2; exit 1; }
echo "ok (empty binary rejected by preflight)"

mkdir -p "$TMP/emptyplist"
cp "$SCRIPT" "$TMP/emptyplist/bundle-app.sh"
cp "$SCRIPT_DIR/icons.icns" "$TMP/emptyplist/icons.icns"
: > "$TMP/emptyplist/Info.plist"
out="$(bash "$TMP/emptyplist/bundle-app.sh" "$TMP/stub2" 1.2.3 "$TMP/outemptyplist" 2>"$TMP/stderr.txt")" && { echo "FAIL empty-plist: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL empty-plist: exit $rc, want 2" >&2; exit 1; }
grep -q "Info.plist not found or unreadable" "$TMP/stderr.txt" || { echo "FAIL empty-plist: diagnostic missing on stderr" >&2; exit 1; }
[ ! -e "$TMP/outemptyplist" ] || { echo "FAIL empty-plist: OUT_DIR created despite preflight rejection" >&2; exit 1; }
echo "ok (empty Info.plist rejected by preflight)"

mkdir -p "$TMP/emptyicon"
cp "$SCRIPT" "$TMP/emptyicon/bundle-app.sh"
cp "$SCRIPT_DIR/Info.plist" "$TMP/emptyicon/Info.plist"
: > "$TMP/emptyicon/icons.icns"
out="$(bash "$TMP/emptyicon/bundle-app.sh" "$TMP/stub2" 1.2.3 "$TMP/outemptyicon" 2>"$TMP/stderr.txt")" && { echo "FAIL empty-icon: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL empty-icon: exit $rc, want 2" >&2; exit 1; }
grep -q "icons.icns not found or unreadable" "$TMP/stderr.txt" || { echo "FAIL empty-icon: diagnostic missing on stderr" >&2; exit 1; }
[ ! -e "$TMP/outemptyicon" ] || { echo "FAIL empty-icon: OUT_DIR created despite preflight rejection" >&2; exit 1; }
echo "ok (empty icons.icns rejected by preflight)"

# Info.plist without the __VERSION__ placeholder: preflight must reject
# instead of silently shipping the template version.
mkdir -p "$TMP/noplaceholder"
cp "$SCRIPT" "$TMP/noplaceholder/bundle-app.sh"
cp "$SCRIPT_DIR/icons.icns" "$TMP/noplaceholder/icons.icns"
sed 's/__VERSION__/1.2.3/g' "$SCRIPT_DIR/Info.plist" > "$TMP/noplaceholder/Info.plist"
out="$(bash "$TMP/noplaceholder/bundle-app.sh" "$TMP/stub2" 1.2.3 "$TMP/outnoplaceholder" 2>"$TMP/stderr.txt")" && { echo "FAIL no-placeholder: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL no-placeholder: exit $rc, want 2" >&2; exit 1; }
grep -q "missing __VERSION__ placeholder" "$TMP/stderr.txt" || { echo "FAIL no-placeholder: diagnostic missing on stderr" >&2; exit 1; }
[ ! -e "$TMP/outnoplaceholder" ] || { echo "FAIL no-placeholder: OUT_DIR created despite preflight rejection" >&2; exit 1; }
echo "ok (missing __VERSION__ placeholder rejected by preflight)"

# Spaced paths in negative cases: preflight quoting must survive spaces.
out="$(bash "$SCRIPT" "$TMP/no such binary" 1.2.3 "$TMP/outspacedmissing" 2>"$TMP/stderr.txt")" && { echo "FAIL spaced-missing-binary: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL spaced-missing-binary: exit $rc, want 2" >&2; exit 1; }
grep -q "binary not found" "$TMP/stderr.txt" || { echo "FAIL spaced-missing-binary: diagnostic missing on stderr" >&2; exit 1; }
[ ! -e "$TMP/outspacedmissing/AlbionLens.app" ] || { echo "FAIL spaced-missing-binary: bundle skeleton created" >&2; exit 1; }
[ ! -e "$TMP/outspacedmissing" ] || { echo "FAIL spaced-missing-binary: OUT_DIR created despite preflight rejection" >&2; exit 1; }
echo "ok (spaced missing binary rejected)"

mkdir -p "$TMP/script dir missingplist"
cp "$SCRIPT" "$TMP/script dir missingplist/bundle-app.sh"
cp "$SCRIPT_DIR/icons.icns" "$TMP/script dir missingplist/icons.icns"
out="$(bash "$TMP/script dir missingplist/bundle-app.sh" "$TMP/stub2" 1.2.3 "$TMP/outspacednoplist" 2>"$TMP/stderr.txt")" && { echo "FAIL spaced-missing-plist: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL spaced-missing-plist: exit $rc, want 2" >&2; exit 1; }
grep -q "Info.plist not found" "$TMP/stderr.txt" || { echo "FAIL spaced-missing-plist: diagnostic missing on stderr" >&2; exit 1; }
[ ! -e "$TMP/outspacednoplist/AlbionLens.app" ] || { echo "FAIL spaced-missing-plist: bundle skeleton created" >&2; exit 1; }
[ ! -e "$TMP/outspacednoplist" ] || { echo "FAIL spaced-missing-plist: OUT_DIR created despite preflight rejection" >&2; exit 1; }
echo "ok (spaced script dir missing plist rejected)"

mkdir -p "$TMP/script dir missingicon"
cp "$SCRIPT" "$TMP/script dir missingicon/bundle-app.sh"
cp "$SCRIPT_DIR/Info.plist" "$TMP/script dir missingicon/Info.plist"
out="$(bash "$TMP/script dir missingicon/bundle-app.sh" "$TMP/stub2" 1.2.3 "$TMP/outspacednoicon" 2>"$TMP/stderr.txt")" && { echo "FAIL spaced-missing-icon: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL spaced-missing-icon: exit $rc, want 2" >&2; exit 1; }
grep -q "icons.icns not found" "$TMP/stderr.txt" || { echo "FAIL spaced-missing-icon: diagnostic missing on stderr" >&2; exit 1; }
[ ! -e "$TMP/outspacednoicon/AlbionLens.app" ] || { echo "FAIL spaced-missing-icon: bundle skeleton created" >&2; exit 1; }
[ ! -e "$TMP/outspacednoicon" ] || { echo "FAIL spaced-missing-icon: OUT_DIR created despite preflight rejection" >&2; exit 1; }
echo "ok (spaced script dir missing icon rejected)"

# Unreadable icons.icns source: preflight readability check must reject the script.
# (Skipped under uid 0, where chmod 000 does not block reads.)
if [ "$(id -u)" -ne 0 ]; then
mkdir -p "$TMP/noiconread"
cp "$SCRIPT" "$TMP/noiconread/bundle-app.sh"
cp "$SCRIPT_DIR/Info.plist" "$TMP/noiconread/Info.plist"
cp "$SCRIPT_DIR/icons.icns" "$TMP/noiconread/icons.icns"
chmod 000 "$TMP/noiconread/icons.icns"
out="$(bash "$TMP/noiconread/bundle-app.sh" "$TMP/stub2" 1.2.3 "$TMP/outnoiconread" 2>"$TMP/stderr.txt")" && { echo "FAIL unreadable-icon: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL unreadable-icon: exit $rc, want 2" >&2; exit 1; }
grep -q "icons.icns not found or unreadable" "$TMP/stderr.txt" || { echo "FAIL unreadable-icon: diagnostic missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL unreadable-icon: printed Created despite failed preflight" >&2; exit 1; } || true
echo "ok (unreadable icon rejected by preflight)"

# Unreadable Info.plist source: preflight readability check must reject the script.
mkdir -p "$TMP/noplistread"
cp "$SCRIPT" "$TMP/noplistread/bundle-app.sh"
cp "$SCRIPT_DIR/icons.icns" "$TMP/noplistread/icons.icns"
cp "$SCRIPT_DIR/Info.plist" "$TMP/noplistread/Info.plist"
chmod 000 "$TMP/noplistread/Info.plist"
out="$(bash "$TMP/noplistread/bundle-app.sh" "$TMP/stub2" 1.2.3 "$TMP/outnoplistread" 2>"$TMP/stderr.txt")" && { echo "FAIL unreadable-plist: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL unreadable-plist: exit $rc, want 2" >&2; exit 1; }
grep -q "Info.plist not found or unreadable" "$TMP/stderr.txt" || { echo "FAIL unreadable-plist: diagnostic missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL unreadable-plist: printed Created despite failed preflight" >&2; exit 1; } || true
echo "ok (unreadable plist rejected by preflight)"

# Unreadable binary source: preflight readability check must reject (exit 2).
cp "$TMP/stub2" "$TMP/stub-unreadable"
chmod 000 "$TMP/stub-unreadable"
out="$(bash "$SCRIPT" "$TMP/stub-unreadable" 1.2.3 "$TMP/outunreadablebin" 2>"$TMP/stderr.txt")" && { echo "FAIL unreadable-binary: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL unreadable-binary: exit $rc, want 2" >&2; exit 1; }
grep -q "binary not found or unreadable" "$TMP/stderr.txt" || { echo "FAIL unreadable-binary: diagnostic missing on stderr" >&2; exit 1; }
[ ! -e "$TMP/outunreadablebin/AlbionLens.app" ] || { echo "FAIL unreadable-binary: bundle skeleton created" >&2; exit 1; }
[ ! -e "$TMP/outunreadablebin" ] || { echo "FAIL unreadable-binary: OUT_DIR created despite preflight rejection" >&2; exit 1; }
echo "ok (unreadable binary rejected by preflight)"
else
echo "ok (unreadable-source cases skipped under uid 0)"
fi

# Read-only (0444) sources: preflight -r checks must ACCEPT readable
# sources (a -w swap mutant would wrongly reject them).
mkdir -p "$TMP/readonlysrc"
cp "$SCRIPT" "$TMP/readonlysrc/bundle-app.sh"
cp "$SCRIPT_DIR/Info.plist" "$TMP/readonlysrc/Info.plist"
cp "$SCRIPT_DIR/icons.icns" "$TMP/readonlysrc/icons.icns"
printf '#!/bin/sh\necho stub-binary-output\n' > "$TMP/readonlysrc/stubbin"
chmod 444 "$TMP/readonlysrc/Info.plist" "$TMP/readonlysrc/icons.icns" "$TMP/readonlysrc/stubbin"
bash "$TMP/readonlysrc/bundle-app.sh" "$TMP/readonlysrc/stubbin" 1.2.3 "$TMP/outreadonly" >/dev/null
[ -x "$TMP/outreadonly/AlbionLens.app/Contents/MacOS/albion-lens-gui" ] || { echo "FAIL readonly-sources: bundled executable missing/not executable" >&2; exit 1; }
echo "ok (read-only 0444 sources accepted)"

# Stub starts NON-executable: the -x assert below then proves the
# script's own chmod, not cp mode preservation.
printf '#!/bin/sh\necho stub-binary-output\n' > "$TMP/stub gui"
chmod 644 "$TMP/stub gui"
out="$(bash "$SCRIPT" "$TMP/stub gui" 1.2.3 "$TMP/out" 2>"$TMP/stderr.txt")"
printf '%s\n' "$out" | grep -qx "Created $TMP/out/AlbionLens.app" || { echo "FAIL: happy path did not print exact Created line on stdout: $out" >&2; exit 1; }
# Rerun into the same OUT_DIR: a ">>" plist append would corrupt the XML.
out="$(bash "$SCRIPT" "$TMP/stub gui" 1.2.3 "$TMP/out" 2>"$TMP/stderr.txt")"
printf '%s\n' "$out" | grep -qx "Created $TMP/out/AlbionLens.app" || { echo "FAIL: rerun did not print exact Created line on stdout: $out" >&2; exit 1; }
BUNDLED="$TMP/out/AlbionLens.app/Contents/MacOS/albion-lens-gui"
[ -x "$BUNDLED" ] || { echo "FAIL: bundled executable missing/not executable (chmod contract)" >&2; exit 1; }
cmp "$TMP/stub gui" "$BUNDLED" || { echo "FAIL: bundled executable contents differ from input binary" >&2; exit 1; }
[ "$("$BUNDLED")" = "stub-binary-output" ] || { echo "FAIL: bundled executable does not run" >&2; exit 1; }
[ -f "$TMP/out/AlbionLens.app/Contents/Resources/icons.icns" ] || { echo "FAIL: bundled icon missing" >&2; exit 1; }
cmp "$SCRIPT_DIR/icons.icns" "$TMP/out/AlbionLens.app/Contents/Resources/icons.icns" || { echo "FAIL: bundled icon contents differ" >&2; exit 1; }
grep -q "__VERSION__" "$TMP/out/AlbionLens.app/Contents/Info.plist" && { echo "FAIL: placeholder leaked" >&2; exit 1; } || true
# Plist validity and launch pairing are required checks (python3 in CI/local).
command -v python3 >/dev/null 2>&1 || { echo "FAIL: python3 required for plist assertions" >&2; exit 1; }
python3 - "$TMP/out/AlbionLens.app/Contents/Info.plist" <<'PYEOF'
import plistlib, sys
with open(sys.argv[1], "rb") as f:
    plist = plistlib.load(f)
assert plist["CFBundleExecutable"] == "albion-lens-gui", plist.get("CFBundleExecutable")
assert plist["CFBundleShortVersionString"] == "1.2.3"
assert plist["CFBundleVersion"] == "1.2.3", plist.get("CFBundleVersion")
assert plist["CFBundleIdentifier"] == "io.github.cantalupo555.albionlens", plist.get("CFBundleIdentifier")
assert plist["CFBundlePackageType"] == "APPL", plist.get("CFBundlePackageType")
assert plist["LSMinimumSystemVersion"] == "11.0", plist.get("LSMinimumSystemVersion")
assert plist["NSHighResolutionCapable"] is True, plist.get("NSHighResolutionCapable")
assert plist["CFBundleName"] == "Albion Lens", plist.get("CFBundleName")
assert plist["CFBundleDisplayName"] == "Albion Lens", plist.get("CFBundleDisplayName")
PYEOF
echo "ok (bundle structure + launch pairing + plist validity + versions)"
# Exact Contents tree: no swapped/junk directories beyond the contract.
(cd "$TMP/out/AlbionLens.app" && find . | sort) > "$TMP/tree-got.txt"
printf '%s\n' "." "./Contents" "./Contents/Info.plist" "./Contents/MacOS" "./Contents/MacOS/albion-lens-gui" "./Contents/Resources" "./Contents/Resources/icons.icns" > "$TMP/tree-want.txt"
diff "$TMP/tree-want.txt" "$TMP/tree-got.txt" || { echo "FAIL exact-tree: Contents tree differs from contract" >&2; exit 1; }
echo "ok (exact Contents tree)"

bash "$SCRIPT" "$TMP/stub gui" 1.2.3 "$TMP/out dir" >/dev/null
[ -x "$TMP/out dir/AlbionLens.app/Contents/MacOS/albion-lens-gui" ] || { echo "FAIL spaced-outdir: bundled executable missing" >&2; exit 1; }
cmp "$TMP/stub gui" "$TMP/out dir/AlbionLens.app/Contents/MacOS/albion-lens-gui" || { echo "FAIL spaced-outdir: contents differ" >&2; exit 1; }
echo "ok (spaced out-dir happy path)"

# Rerun into the spaced OUT_DIR: swap-aside path must handle spaces.
bash "$SCRIPT" "$TMP/stub gui" 2.0.0 "$TMP/out dir" >/dev/null
grep -q "<string>2.0.0</string>" "$TMP/out dir/AlbionLens.app/Contents/Info.plist" || { echo "FAIL spaced-rerun: plist version not updated" >&2; exit 1; }
cmp "$TMP/stub gui" "$TMP/out dir/AlbionLens.app/Contents/MacOS/albion-lens-gui" || { echo "FAIL spaced-rerun: executable not replaced" >&2; exit 1; }
[ -z "$(ls -a "$TMP/out dir" | grep '^\.albionlens-' || true)" ] || { echo "FAIL spaced-rerun: staging/old leftovers" >&2; exit 1; }
echo "ok (spaced out-dir rerun replaces without leftovers)"


# Dangling symlink at APP_DIR: swap-aside must treat -L as existing.
mkdir -p "$TMP/outlink"
ln -s "$TMP/no-such-target" "$TMP/outlink/AlbionLens.app"
bash "$SCRIPT" "$TMP/stub gui" 1.2.3 "$TMP/outlink" >/dev/null
[ -d "$TMP/outlink/AlbionLens.app" ] && [ ! -L "$TMP/outlink/AlbionLens.app" ] || { echo "FAIL dangling-symlink: bundle not a real directory" >&2; exit 1; }
[ -z "$(ls -a "$TMP/outlink" | grep '^\.albionlens-' || true)" ] || { echo "FAIL dangling-symlink: leftovers" >&2; exit 1; }
echo "ok (dangling symlink APP_DIR replaced)"

# Nested missing OUT_DIR: mkdir -p must create intermediate directories.
bash "$SCRIPT" "$TMP/stub gui" 1.2.3 "$TMP/nested/deeper/out" >/dev/null
[ -f "$TMP/nested/deeper/out/AlbionLens.app/Contents/MacOS/albion-lens-gui" ] || { echo "FAIL nested-outdir: bundled executable missing" >&2; exit 1; }
echo "ok (nested missing OUT_DIR created)"

# Regular file at APP_DIR: swap-aside must treat it as existing.
mkdir -p "$TMP/outfileapp"
printf 'not a bundle\n' > "$TMP/outfileapp/AlbionLens.app"
bash "$SCRIPT" "$TMP/stub gui" 1.2.3 "$TMP/outfileapp" >/dev/null
[ -d "$TMP/outfileapp/AlbionLens.app" ] && [ ! -L "$TMP/outfileapp/AlbionLens.app" ] || { echo "FAIL regular-file-app: bundle not a real directory" >&2; exit 1; }
[ -f "$TMP/outfileapp/AlbionLens.app/Contents/MacOS/albion-lens-gui" ] || { echo "FAIL regular-file-app: bundled executable missing" >&2; exit 1; }
[ -z "$(ls -a "$TMP/outfileapp" | grep '^\.albionlens-' || true)" ] || { echo "FAIL regular-file-app: leftovers" >&2; exit 1; }
echo "ok (regular-file APP_DIR replaced)"

# Empty regular file at APP_DIR: -e must treat a zero-size occupant as
# existing (a -s mutant would skip swap-aside and fail the install mv).
mkdir -p "$TMP/outemptyapp"
: > "$TMP/outemptyapp/AlbionLens.app"
bash "$SCRIPT" "$TMP/stub gui" 1.2.3 "$TMP/outemptyapp" >/dev/null
[ -d "$TMP/outemptyapp/AlbionLens.app" ] && [ ! -L "$TMP/outemptyapp/AlbionLens.app" ] || { echo "FAIL empty-file-app: bundle not a real directory" >&2; exit 1; }
[ -f "$TMP/outemptyapp/AlbionLens.app/Contents/MacOS/albion-lens-gui" ] || { echo "FAIL empty-file-app: bundled executable missing" >&2; exit 1; }
[ -z "$(ls -a "$TMP/outemptyapp" | grep '^\.albionlens-' || true)" ] || { echo "FAIL empty-file-app: leftovers" >&2; exit 1; }
echo "ok (empty regular-file APP_DIR replaced)"

for bad in 'bad/version' 'v1.2.3' '1.2/3' 'a1.2' '1&2' '1\\2' '1<2' '.1.2' '+1.2' '1.2 3' ''; do
  rm -rf "$TMP/out2"
  out="$(bash "$SCRIPT" "$TMP/stub-gui" "$bad" "$TMP/out2" 2>"$TMP/stderr.txt")" && { echo "FAIL version '$bad': expected exit 2" >&2; exit 1; } || rc=$?
  [ "$rc" -eq 2 ] || { echo "FAIL version '$bad': exit $rc, want 2" >&2; exit 1; }
  grep -q "invalid version" "$TMP/stderr.txt" || { echo "FAIL version '$bad': diagnostic missing on stderr" >&2; exit 1; }
  echo "$out" | grep -q "invalid version" && { echo "FAIL version '$bad': diagnostic leaked to stdout" >&2; exit 1; } || true
  [ ! -e "$TMP/out2/AlbionLens.app" ] || { echo "FAIL version '$bad': partial bundle created despite rejection" >&2; exit 1; }
  [ ! -e "$TMP/out2" ] || { echo "FAIL version '$bad': OUT_DIR created despite preflight rejection" >&2; exit 1; }
done
echo "ok (version validation boundaries, no partial bundle)"

nl_version="$(printf '1.2.3\nx')"
rm -rf "$TMP/out2"
out="$(bash "$SCRIPT" "$TMP/stub gui" "$nl_version" "$TMP/out2" 2>&1)" && { echo "FAIL version newline: expected exit 2" >&2; exit 1; } || rc=$?
[ "$rc" -eq 2 ] || { echo "FAIL version newline: exit $rc, want 2" >&2; exit 1; }
[ ! -e "$TMP/out2/AlbionLens.app" ] || { echo "FAIL version newline: partial bundle created" >&2; exit 1; }
[ ! -e "$TMP/out2" ] || { echo "FAIL version newline: OUT_DIR created despite preflight rejection" >&2; exit 1; }
echo "ok (newline version rejected, no partial bundle)"

check_version() {
  local ver="$1" outdir="$2"
  bash "$SCRIPT" "$TMP/stub gui" "$ver" "$outdir" >/dev/null
  python3 - "$outdir/AlbionLens.app/Contents/Info.plist" "$ver" <<'PYEOF'
import plistlib, sys
with open(sys.argv[1], "rb") as f:
    plist = plistlib.load(f)
assert plist["CFBundleShortVersionString"] == sys.argv[2], plist.get("CFBundleShortVersionString")
assert plist["CFBundleVersion"] == sys.argv[2], plist.get("CFBundleVersion")
assert plist["CFBundleIconFile"] == "icons.icns", plist.get("CFBundleIconFile")
PYEOF
}
check_version '0.2.3' "$TMP/out4"
check_version '1' "$TMP/out5"
echo "ok (leading-zero and single-component versions accepted, both keys substituted)"

check_version '1.2.3-RC_1+build' "$TMP/out3"
check_version '1.2.3-rc1' "$TMP/out6"
check_version '9.9.9-AaZz' "$TMP/out7"
echo "ok (uppercase/prerelease version accepted, both keys substituted)"

# Relative-path happy case from a scratch cwd (production callers pass
# relative binary/out paths, e.g. release.yml's albion-lens-gui/dist-macos).
mkdir -p "$TMP/relwork"
cp "$TMP/stub gui" "$TMP/relwork/albion-lens-gui"
(cd "$TMP/relwork" && bash "$SCRIPT" albion-lens-gui 1.2.3 dist-macos >/dev/null)
[ -f "$TMP/relwork/dist-macos/AlbionLens.app/Contents/Info.plist" ] || { echo "FAIL relative-path: bundle not created under scratch cwd" >&2; exit 1; }
[ -x "$TMP/relwork/dist-macos/AlbionLens.app/Contents/MacOS/albion-lens-gui" ] || { echo "FAIL relative-path: bundled executable missing/not executable" >&2; exit 1; }
echo "ok (relative-path happy case)"

# Spaced script directory: quoting of SCRIPT_DIR resolution and the
# Info.plist/icons.icns sources must survive spaces in the path.
mkdir -p "$TMP/script dir"
cp "$SCRIPT" "$TMP/script dir/bundle-app.sh"
cp "$SCRIPT_DIR/Info.plist" "$SCRIPT_DIR/icons.icns" "$TMP/script dir/"
bash "$TMP/script dir/bundle-app.sh" "$TMP/stub gui" 1.2.3 "$TMP/outspacedir" >/dev/null
[ -f "$TMP/outspacedir/AlbionLens.app/Contents/Info.plist" ] || { echo "FAIL spaced-script-dir: plist missing" >&2; exit 1; }
[ -f "$TMP/outspacedir/AlbionLens.app/Contents/Resources/icons.icns" ] || { echo "FAIL spaced-script-dir: icon missing" >&2; exit 1; }
grep -q "Albion Lens" "$TMP/outspacedir/AlbionLens.app/Contents/Info.plist" || { echo "FAIL spaced-script-dir: plist content wrong" >&2; exit 1; }
echo "ok (spaced script dir happy path)"

# Staging regression on rerun: different binary+version replaces the
# canonical bundle (no nesting); a failed rerun preserves the good one.
printf '#!/bin/sh\necho stub-v2\n' > "$TMP/stub gui v2"
bash "$SCRIPT" "$TMP/stub gui v2" 2.0.0 "$TMP/out" >/dev/null
cmp "$TMP/stub gui v2" "$TMP/out/AlbionLens.app/Contents/MacOS/albion-lens-gui" || { echo "FAIL rerun-replace: executable not updated" >&2; exit 1; }
grep -q "<string>2.0.0</string>" "$TMP/out/AlbionLens.app/Contents/Info.plist" || { echo "FAIL rerun-replace: plist version not updated" >&2; exit 1; }
[ ! -e "$TMP/out/AlbionLens.app/AlbionLens.app" ] || { echo "FAIL rerun-replace: nested bundle" >&2; exit 1; }
printf 'sentinel-keep\n' > "$TMP/out/AlbionLens.app/Contents/sentinel.txt"
if [ "$(id -u)" -ne 0 ]; then
  chmod 500 "$TMP/out"
  out="$(bash "$SCRIPT" "$TMP/stub gui" 3.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL staging-failure: expected nonzero exit" >&2; exit 1; } || rc=$?
  chmod 755 "$TMP/out"
  [ "$rc" -ne 0 ] || { echo "FAIL staging-failure: exit $rc, want nonzero" >&2; exit 1; }
  echo "$out" | grep -q "Created" && { echo "FAIL staging-failure: printed Created despite failed staging" >&2; exit 1; } || true
  [ -f "$TMP/out/AlbionLens.app/Contents/sentinel.txt" ] || { echo "FAIL staging-failure: existing bundle damaged" >&2; exit 1; }
  grep -q "<string>2.0.0</string>" "$TMP/out/AlbionLens.app/Contents/Info.plist" || { echo "FAIL staging-failure: existing plist changed" >&2; exit 1; }
  [ -z "$(ls -a "$TMP/out" | grep '^\.albionlens-' || true)" ] || { echo "FAIL staging-failure: staging leftovers in OUT_DIR" >&2; exit 1; }
  echo "ok (staging failure preserves existing bundle)"
fi
echo "ok (rerun replaces canonical bundle without nesting)"

# PATH-shim failures at mktemp/cp/mv: seeded good bundle must survive
# every injected staging failure with no Created and no leftovers.
printf 'sentinel-keep\n' > "$TMP/out/AlbionLens.app/Contents/sentinel.txt"
REAL_CP=$(command -v cp); REAL_MV=$(command -v mv)
mkdir -p "$TMP/fakebin-shimfail"
printf '#!/bin/sh\nexit 1\n' > "$TMP/fakebin-shimfail/mktemp"
printf '#!/bin/sh\ncase "$*" in *stage*) exit 1;; esac\nexec %s "$@"\n' "$REAL_CP" > "$TMP/fakebin-shimfail/cp"
printf '#!/bin/sh\ncase "$*" in *".albionlens-stage"*) exit 1;; esac\nexec %s "$@"\n' "$REAL_MV" > "$TMP/fakebin-shimfail/mv"
chmod +x "$TMP/fakebin-shimfail/mktemp" "$TMP/fakebin-shimfail/cp" "$TMP/fakebin-shimfail/mv"
out="$(PATH="$TMP/fakebin-shimfail:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-mktemp: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-mktemp: exit $rc" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL shim-mktemp: printed Created" >&2; exit 1; } || true
[ -f "$TMP/out/AlbionLens.app/Contents/sentinel.txt" ] || { echo "FAIL shim-mktemp: bundle damaged" >&2; exit 1; }
rm -f "$TMP/fakebin-shimfail/mktemp"
out="$(PATH="$TMP/fakebin-shimfail:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-cp: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-cp: exit $rc" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL shim-cp: printed Created" >&2; exit 1; } || true
[ -f "$TMP/out/AlbionLens.app/Contents/sentinel.txt" ] || { echo "FAIL shim-cp: bundle damaged" >&2; exit 1; }
rm -f "$TMP/fakebin-shimfail/cp"
out="$(PATH="$TMP/fakebin-shimfail:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-mv: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-mv: exit $rc, want nonzero" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL shim-mv: printed Created" >&2; exit 1; } || true
[ -f "$TMP/out/AlbionLens.app/Contents/sentinel.txt" ] || { echo "FAIL shim-mv: bundle damaged (restore failed)" >&2; exit 1; }
grep -q "<string>2.0.0</string>" "$TMP/out/AlbionLens.app/Contents/Info.plist" || { echo "FAIL shim-mv: existing plist changed" >&2; exit 1; }
[ -z "$(ls -a "$TMP/out" | grep '^\.albionlens-' || true)" ] || { echo "FAIL shim-mv: staging/old leftovers" >&2; exit 1; }
echo "ok (PATH-shim mktemp/cp/mv failures preserve existing bundle)"

# Isolated mktemp-only shim: with no cp/mv shims shadowing it, a stage
# mktemp failure alone must abort (a fixed-name mkdir mutant would
# proceed to a successful install and print Created).
mkdir -p "$TMP/fakebin-mktemponly"
printf '#!/bin/sh\nexit 1\n' > "$TMP/fakebin-mktemponly/mktemp"
chmod +x "$TMP/fakebin-mktemponly/mktemp"
out="$(PATH="$TMP/fakebin-mktemponly:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-mktemponly: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-mktemponly: exit $rc" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL shim-mktemponly: printed Created" >&2; exit 1; } || true
[ -f "$TMP/out/AlbionLens.app/Contents/sentinel.txt" ] || { echo "FAIL shim-mktemponly: bundle damaged" >&2; exit 1; }
[ -z "$(ls -a "$TMP/out" | grep '^\.albionlens-' || true)" ] || { echo "FAIL shim-mktemponly: leftovers" >&2; exit 1; }
echo "ok (isolated mktemp-only failure preserves existing bundle)"

# Fail-second-mktemp shim: stage mktemp succeeds, old-container mktemp
# fails; a fixed-name mkdir mutant for the container would proceed.
REAL_MKTEMP=$(command -v mktemp)
mkdir -p "$TMP/fakebin-mktempsecond"
printf '#!/bin/sh\nc="%s/mktemp-count"\nn=$(cat "$c" 2>/dev/null || echo 0)\nn=$((n+1))\necho "$n" > "$c"\n[ "$n" -eq 2 ] && exit 1\nexec %s "$@"\n' "$TMP" "$REAL_MKTEMP" > "$TMP/fakebin-mktempsecond/mktemp"
chmod +x "$TMP/fakebin-mktempsecond/mktemp"
rm -f "$TMP/mktemp-count"
out="$(PATH="$TMP/fakebin-mktempsecond:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-mktempsecond: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-mktempsecond: exit $rc" >&2; exit 1; }
[ "$(cat "$TMP/mktemp-count")" = "2" ] || { echo "FAIL shim-mktempsecond: mktemp call count $(cat "$TMP/mktemp-count"), want 2" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL shim-mktempsecond: printed Created" >&2; exit 1; } || true
[ -f "$TMP/out/AlbionLens.app/Contents/sentinel.txt" ] || { echo "FAIL shim-mktempsecond: bundle damaged" >&2; exit 1; }
[ -z "$(ls -a "$TMP/out" | grep '^\.albionlens-' || true)" ] || { echo "FAIL shim-mktempsecond: leftovers" >&2; exit 1; }
echo "ok (second mktemp failure preserves existing bundle)"

# More injected staging failures: sed, aside-mv, and chmod shims must
# each abort before install (set -e), preserving the seeded bundle.
REAL_SED=$(command -v sed); REAL_CHMOD=$(command -v chmod)
mkdir -p "$TMP/fakebin-sedonly" "$TMP/fakebin-shimfail2"
printf '#!/bin/sh\ncase "$*" in *Info.plist*) exit 1;; esac\nexec %s "$@"\n' "$REAL_SED" > "$TMP/fakebin-sedonly/sed"
printf '#!/bin/sh\ncase "$*" in *stage*) exit 1;; esac\nexec %s "$@"\n' "$REAL_CHMOD" > "$TMP/fakebin-shimfail2/chmod"
printf '#!/bin/sh\ncase "$1 -- $2" in *"AlbionLens.app -- "*"old"*) exit 1;; esac\nexec %s "$@"\n' "$REAL_MV" > "$TMP/fakebin-shimfail2/mv"
chmod +x "$TMP/fakebin-sedonly/sed" "$TMP/fakebin-shimfail2/chmod" "$TMP/fakebin-shimfail2/mv"
out="$(PATH="$TMP/fakebin-sedonly:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-sed: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-sed: exit $rc" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL shim-sed: printed Created" >&2; exit 1; } || true
[ -f "$TMP/out/AlbionLens.app/Contents/sentinel.txt" ] || { echo "FAIL shim-sed: bundle damaged" >&2; exit 1; }
rm -f "$TMP/fakebin-sedonly/sed"
out="$(PATH="$TMP/fakebin-shimfail2:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-chmod: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-chmod: exit $rc" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL shim-chmod: printed Created" >&2; exit 1; } || true
[ -f "$TMP/out/AlbionLens.app/Contents/sentinel.txt" ] || { echo "FAIL shim-chmod: bundle damaged" >&2; exit 1; }
rm -f "$TMP/fakebin-shimfail2/chmod"
out="$(PATH="$TMP/fakebin-shimfail2:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-aside: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-aside: exit $rc" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL shim-aside: printed Created" >&2; exit 1; } || true
[ -f "$TMP/out/AlbionLens.app/Contents/sentinel.txt" ] || { echo "FAIL shim-aside: bundle damaged" >&2; exit 1; }
grep -q "<string>2.0.0</string>" "$TMP/out/AlbionLens.app/Contents/Info.plist" || { echo "FAIL shim-aside: existing plist changed" >&2; exit 1; }
[ -z "$(ls -a "$TMP/out" | grep '^\.albionlens-' || true)" ] || { echo "FAIL shim-aside: staging/old leftovers" >&2; exit 1; }
echo "ok (PATH-shim sed/chmod/aside-mv failures preserve existing bundle)"

# Double mv failure: aside succeeds but install and trap-restore mvs both
# fail. The trap must keep the container holding the only preserved bundle
# and still clean the stage dir.
mkdir -p "$TMP/fakebin-mvfailboth"
printf '#!/bin/sh\ncase "$1" in *albionlens-stage*|*albionlens-old*) exit 1;; esac\nexec %s "$@"\n' "$REAL_MV" > "$TMP/fakebin-mvfailboth/mv"
chmod +x "$TMP/fakebin-mvfailboth/mv"
out="$(PATH="$TMP/fakebin-mvfailboth:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-mvboth: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-mvboth: exit $rc" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL shim-mvboth: printed Created" >&2; exit 1; } || true
[ -f "$TMP"/out/.albionlens-old.*/AlbionLens.app/Contents/sentinel.txt ] || { echo "FAIL shim-mvboth: preserved bundle lost with container" >&2; exit 1; }
[ -z "$(ls -a "$TMP/out" | grep '^\.albionlens-stage' || true)" ] || { echo "FAIL shim-mvboth: stage leftover" >&2; exit 1; }
# Restore the seeded bundle for the cases below (normal runs expect it at APP_DIR).
for oldapp in "$TMP"/out/.albionlens-old.*/AlbionLens.app; do mv "$oldapp" "$TMP/out/AlbionLens.app"; done
rm -rf "$TMP"/out/.albionlens-old.*
echo "ok (double mv failure preserves bundle in old container, stage cleaned)"

# Icon-cp-only failure: cp shim matching only the icons.icns dest.
mkdir -p "$TMP/fakebin-iconcp"
printf '#!/bin/sh\ncase "$*" in *icons.icns*) exit 1;; esac\nexec %s "$@"\n' "$REAL_CP" > "$TMP/fakebin-iconcp/cp"
chmod +x "$TMP/fakebin-iconcp/cp"
out="$(PATH="$TMP/fakebin-iconcp:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-iconcp: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-iconcp: exit $rc" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL shim-iconcp: printed Created" >&2; exit 1; } || true
[ -f "$TMP/out/AlbionLens.app/Contents/sentinel.txt" ] || { echo "FAIL shim-iconcp: bundle damaged" >&2; exit 1; }
grep -q "<string>2.0.0</string>" "$TMP/out/AlbionLens.app/Contents/Info.plist" || { echo "FAIL shim-iconcp: existing plist changed" >&2; exit 1; }
[ -z "$(ls -a "$TMP/out" | grep '^\.albionlens-' || true)" ] || { echo "FAIL shim-iconcp: staging leftovers" >&2; exit 1; }
echo "ok (icon-cp shim failure preserves existing bundle)"

# Spaced OUT_DIR install failure: restore mv must handle spaces.
printf 'sentinel-spaced\n' > "$TMP/out dir/AlbionLens.app/Contents/sentinel.txt"
out="$(PATH="$TMP/fakebin-shimfail:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/out dir" 2>"$TMP/stderr.txt")" && { echo "FAIL spaced-shim-mv: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL spaced-shim-mv: exit $rc" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL spaced-shim-mv: printed Created" >&2; exit 1; } || true
[ -f "$TMP/out dir/AlbionLens.app/Contents/sentinel.txt" ] || { echo "FAIL spaced-shim-mv: bundle damaged (restore failed)" >&2; exit 1; }
grep -q "<string>2.0.0</string>" "$TMP/out dir/AlbionLens.app/Contents/Info.plist" || { echo "FAIL spaced-shim-mv: existing plist changed" >&2; exit 1; }
[ -z "$(ls -a "$TMP/out dir" | grep '^\.albionlens-' || true)" ] || { echo "FAIL spaced-shim-mv: staging/old leftovers" >&2; exit 1; }
echo "ok (spaced OUT_DIR install failure preserves existing bundle)"

# rm failure on the post-install old-bundle removal: install already
# succeeded, so the trap must NOT restore/nest the old bundle into the
# new one, and the container keeps the only old copy.
mkdir -p "$TMP/fakebin-rmold"
printf '#!/bin/sh\ncase "$*" in *albionlens-old*/AlbionLens.app) exit 1;; esac\nexec %s "$@"\n' "$(command -v rm)" > "$TMP/fakebin-rmold/rm"
chmod +x "$TMP/fakebin-rmold/rm"
out="$(PATH="$TMP/fakebin-rmold:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-rmold: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-rmold: exit $rc" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL shim-rmold: printed Created" >&2; exit 1; } || true
[ -f "$TMP/out/AlbionLens.app/Contents/MacOS/albion-lens-gui" ] || { echo "FAIL shim-rmold: installed bundle missing" >&2; exit 1; }
[ ! -e "$TMP/out/AlbionLens.app/AlbionLens.app" ] || { echo "FAIL shim-rmold: old bundle nested into installed bundle" >&2; exit 1; }
[ -f "$TMP"/out/.albionlens-old.*/AlbionLens.app/Contents/sentinel.txt ] || { echo "FAIL shim-rmold: old bundle not retained in container" >&2; exit 1; }
# Restore the seeded bundle.
rm -rf "$TMP/out/AlbionLens.app"
for oldapp in "$TMP"/out/.albionlens-old.*/AlbionLens.app; do mv "$oldapp" "$TMP/out/AlbionLens.app"; done
rm -rf "$TMP"/out/.albionlens-old.*
echo "ok (rm-old failure after install: no nesting, old bundle retained)"

# Stage dir must live under OUT_DIR (same-filesystem atomic rename):
# record cp destinations into the stage area via a logging cp shim.
mkdir -p "$TMP/fakebin-cpstage"
printf '#!/bin/sh\ncase "$2" in *albionlens-stage*) echo "$2" >> "%s/stage-dests";; esac\nexec %s "$@"\n' "$TMP" "$(command -v cp)" > "$TMP/fakebin-cpstage/cp"
chmod +x "$TMP/fakebin-cpstage/cp"
: > "$TMP/stage-dests"
PATH="$TMP/fakebin-cpstage:$PATH" bash "$SCRIPT" "$TMP/stub gui" 1.2.3 "$TMP/outstagepath" >/dev/null
grep -q "^$TMP/outstagepath/.albionlens-stage\." "$TMP/stage-dests" || { echo "FAIL stage-under-outdir: no cp destination under OUT_DIR stage: $(cat "$TMP/stage-dests")" >&2; exit 1; }
echo "ok (stage dir under OUT_DIR)"

# Partial-copy cp failure: shim creates the dest then exits 1. The
# failure must abort before install (a tolerated cp would install the
# corrupt partial binary over the seeded bundle).
mkdir -p "$TMP/fakebin-cppartial"
printf '#!/bin/sh\ncase "$2" in *MacOS/albion-lens-gui) printf partial > "$2"; exit 1;; esac\nexec %s "$@"\n' "$REAL_CP" > "$TMP/fakebin-cppartial/cp"
chmod +x "$TMP/fakebin-cppartial/cp"
out="$(PATH="$TMP/fakebin-cppartial:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-cppartial: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-cppartial: exit $rc" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL shim-cppartial: printed Created" >&2; exit 1; } || true
[ -f "$TMP/out/AlbionLens.app/Contents/sentinel.txt" ] || { echo "FAIL shim-cppartial: bundle damaged" >&2; exit 1; }
echo "ok (partial-copy cp failure preserves existing bundle)"

# Fresh OUT_DIR cp failure: no empty .app skeleton may remain.
mkdir -p "$TMP/fakebin-cponly"
printf '#!/bin/sh\nexit 1\n' > "$TMP/fakebin-cponly/cp"
chmod +x "$TMP/fakebin-cponly/cp"
out="$(PATH="$TMP/fakebin-cponly:$PATH" bash "$SCRIPT" "$TMP/stub gui" 4.0.0 "$TMP/outfreshcp" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-cponly-fresh: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-cponly-fresh: exit $rc" >&2; exit 1; }
echo "$out" | grep -q "Created" && { echo "FAIL shim-cponly-fresh: printed Created" >&2; exit 1; } || true
[ ! -e "$TMP/outfreshcp/AlbionLens.app" ] || { echo "FAIL shim-cponly-fresh: empty skeleton left in fresh OUT_DIR" >&2; exit 1; }
echo "ok (fresh OUT_DIR cp failure leaves no skeleton)"

# In-place binary: the source binary lives inside the existing bundle.
# The aside swap must happen only after staging copies succeed, so at
# binary-cp time the source must still exist at its in-place path; the
# icon cp then fails and the seeded bundle must stay intact.
mkdir -p "$TMP/fakebin-cpinplace"
printf '#!/bin/sh\ncase "$2" in *MacOS/albion-lens-gui) if [ -f "$1" ]; then echo src-exists >> "%s/cpinplace.log"; else echo src-missing >> "%s/cpinplace.log"; fi;; *Resources/icons.icns) exit 1;; esac\nexec %s "$@"\n' "$TMP" "$TMP" "$REAL_CP" > "$TMP/fakebin-cpinplace/cp"
chmod +x "$TMP/fakebin-cpinplace/cp"
: > "$TMP/cpinplace.log"
cmp "$TMP/out/AlbionLens.app/Contents/MacOS/albion-lens-gui" "$TMP/out/AlbionLens.app/Contents/MacOS/albion-lens-gui" >/dev/null
printf 'seeded-binary\n' > "$TMP/inplace-before.txt"
cp "$TMP/out/AlbionLens.app/Contents/MacOS/albion-lens-gui" "$TMP/inplace-before.txt"
out="$(PATH="$TMP/fakebin-cpinplace:$PATH" bash "$SCRIPT" "$TMP/out/AlbionLens.app/Contents/MacOS/albion-lens-gui" 4.0.0 "$TMP/out" 2>"$TMP/stderr.txt")" && { echo "FAIL shim-cpinplace: expected nonzero" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL shim-cpinplace: exit $rc" >&2; exit 1; }
grep -qx "src-exists" "$TMP/cpinplace.log" || { echo "FAIL shim-cpinplace: source binary missing at cp time (aside ran before staging): $(cat "$TMP/cpinplace.log")" >&2; exit 1; }
[ -f "$TMP/out/AlbionLens.app/Contents/sentinel.txt" ] || { echo "FAIL shim-cpinplace: bundle damaged" >&2; exit 1; }
cmp "$TMP/inplace-before.txt" "$TMP/out/AlbionLens.app/Contents/MacOS/albion-lens-gui" || { echo "FAIL shim-cpinplace: in-place binary changed" >&2; exit 1; }
echo "ok (in-place binary staged before aside swap)"

echo "bundle-app.test.sh: all cases pass"
