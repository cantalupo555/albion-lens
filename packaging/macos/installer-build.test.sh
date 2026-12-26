#!/usr/bin/env bash
# Exercises installer.sh with stand-ins for Apple's tools, so it runs anywhere:
# the arguments, what goes in the package, a failure that must keep the
# previous package, and temporary files. installer.test.sh installs a real one.
set -euo pipefail

SCRIPT="$(cd "$(dirname "$0")" && pwd)/installer.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "${TMP:?}"' EXIT
fail() { echo "FAIL $*" >&2; exit 1; }
mkdir "$TMP/fakebin" "$TMP/tmpdir" "$TMP/seen"
export TMPDIR="$TMP/tmpdir" SEEN="$TMP/seen" PATH="$TMP/fakebin:$PATH"

# Each one writes its last argument, the output, and keeps what it was given.
cat > "$TMP/fakebin/pkgbuild" <<'EOF'
#!/usr/bin/env bash
echo "$*" > "$SEEN/pkgbuild"
while [ "$#" -gt 1 ]; do
  case "$1" in
    --root) cp -R "$2" "$SEEN/root" ;;
    --scripts) cp -R "$2" "$SEEN/scripts" ;;
    --component-plist) cp "$2" "$SEEN/components.plist" ;;
  esac
  shift
done
echo partial > "$1"
[ -z "${FAIL_PKGBUILD:-}" ] || exit 1
echo component > "$1"
EOF
cat > "$TMP/fakebin/productbuild" <<'EOF'
#!/usr/bin/env bash
while [ "$#" -gt 1 ]; do
  case "$1" in
    --distribution) cp "$2" "$SEEN/distribution.xml" ;;
    --package-path) [ -f "$2/component.pkg" ] || exit 1; touch "$SEEN/component-found" ;;
  esac
  shift
done
echo partial > "$1"
[ -z "${FAIL_PRODUCTBUILD:-}" ] || exit 1
echo package > "$1"
EOF
chmod +x "$TMP"/fakebin/*
printf 'tui\n' > "$TMP/tui"; printf 'gui\n' > "$TMP/gui"

for args in "" "a b c arm64" "a b c arm64 e f"; do
  rc=0
  # shellcheck disable=SC2086 # each word is one argument
  bash "$SCRIPT" $args >/dev/null 2>"$TMP/stderr" || rc=$?
  [ "$rc" -eq 2 ] && grep -q "usage:" "$TMP/stderr" || fail "args ($args): exit $rc"
done
rc=0; bash "$SCRIPT" "$TMP/tui" "$TMP/gui" 1.2.3 ppc "$TMP/x.pkg" >/dev/null 2>"$TMP/stderr" || rc=$?
[ "$rc" -eq 2 ] && grep -q "unknown architecture 'ppc'" "$TMP/stderr" || fail "unknown architecture: exit $rc"
[ ! -e "$TMP/x.pkg" ] || fail "unknown architecture: a package was written"
echo "ok (arguments)"

for pair in amd64:x86_64 arm64:arm64; do
  rm -rf "${SEEN:?}"/*
  out="$TMP/new folder/${pair%:*}.pkg"
  [ ! -d "$TMP/new folder" ] || echo previous > "$out"
  (umask 000 && bash "$SCRIPT" "$TMP/tui" "$TMP/gui" 1.2.3 "${pair%:*}" "$out" >/dev/null) || fail "$pair: exit $?"
  [ "$(cat "$out")" = package ] || fail "$pair: wrong output"
  grep -q "hostArchitectures=\"${pair#*:}\"" "$SEEN/distribution.xml" || fail "$pair: wrong architecture"
done
echo "ok (both architectures, output in a new folder or replaced)"

cmp "$TMP/tui" "$SEEN/root/usr/local/bin/albion-lens" || fail "the TUI is not in the package"
cmp "$TMP/gui" "$SEEN/root/Applications/AlbionLens.app/Contents/MacOS/albion-lens-gui" || fail "the GUI is not in the package"
info="$SEEN/root/Applications/AlbionLens.app/Contents/Info.plist"
for key in CFBundleShortVersionString CFBundleVersion; do
  grep -A1 "<key>$key</key>" "$info" | grep -q "<string>1.2.3</string>" || fail "the app has the wrong $key"
done
here="$(dirname "$SCRIPT")"
support="$SEEN/root/Library/Application Support/AlbionLens"
cmp "$here/installer/postinstall" "$SEEN/scripts/postinstall" || fail "wrong postinstall"
cmp "$here/install-access-bpf.sh" "$support/install-access-bpf.sh" || fail "wrong install-access-bpf.sh"
cmp "$here/installer/uninstall.sh" "$support/uninstall.sh" || fail "wrong uninstall.sh"
for file in "$SEEN/root/usr/local/bin/albion-lens" "$SEEN/scripts/postinstall" "$support"/*; do
  [ "$(ls -l "$file" | cut -c1-10)" = -rwxr-xr-x ] || fail "wrong mode: $(ls -l "$file")"
done
loose="$(find "$SEEN/root" -perm -020 -o -perm -002)"
[ -z "$loose" ] || fail "others could change: $loose"
for option in "--ownership recommended" "--install-location /"; do
  grep -qF -- " $option " "$SEEN/pkgbuild" || fail "pkgbuild did not get '$option': $(cat "$SEEN/pkgbuild")"
done
[ -e "$SEEN/component-found" ] || fail "productbuild was not told where component.pkg is"
id="$(sed -n 's/.*--identifier \([^ ]*\) .*/\1/p' "$SEEN/pkgbuild")"
[ "$(grep -c "<pkg-ref id=\"$id\"" "$SEEN/distribution.xml")" -eq 2 ] || fail "the distribution does not refer to the package '$id'"
grep -q -- "--version 1.2.3 " "$SEEN/pkgbuild" || fail "wrong version: $(cat "$SEEN/pkgbuild")"
cmp "$here/installer/components.plist" "$SEEN/components.plist" || fail "the component settings were not used"
echo "ok (content)"

echo previous > "$TMP/kept.pkg"
for tool in pkgbuild productbuild; do
  rm -rf "${SEEN:?}"/*
  ! env "FAIL_$(echo "$tool" | tr '[:lower:]' '[:upper:]')=1" bash "$SCRIPT" "$TMP/tui" "$TMP/gui" 1.2.3 arm64 "$TMP/kept.pkg" >/dev/null 2>&1 || fail "a failed $tool was ignored"
  [ "$(cat "$TMP/kept.pkg")" = previous ] || fail "a failed $tool changed the previous package"
  [ -z "$(ls -A "$TMPDIR")" ] || fail "$tool: temporary files left behind: $(ls -A "$TMPDIR")"
done
echo "ok (a failure keeps the previous package, nothing left behind)"
