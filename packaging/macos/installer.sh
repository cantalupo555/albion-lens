#!/usr/bin/env bash
# Builds the macOS installer with the TUI, the GUI app bundle and the
# permission setup. It needs macOS.
# Usage: installer.sh <tui-binary> <gui-binary> <version> <amd64|arm64> <output-pkg>
set -euo pipefail
# The modes of the staged folders go into the package.
umask 022
if [ "$#" -ne 5 ]; then
  echo "usage: $0 <tui-binary> <gui-binary> <version> <amd64|arm64> <output-pkg>" >&2
  exit 2
fi
case "$4" in
  amd64) arch=x86_64 ;;
  arm64) arch=arm64 ;;
  *) echo "error: unknown architecture '$4'" >&2; exit 2 ;;
esac
here="$(cd "$(dirname "$0")" && pwd)"
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
root="$stage/root"
support="$root/Library/Application Support/AlbionLens"
mkdir -p "$root/Applications" "$root/usr/local/bin" "$support" "$stage/scripts"

# albion-lens -gui looks for the app bundle in /Applications.
install -m 755 "$1" "$root/usr/local/bin/albion-lens"
bash "$here/bundle-app.sh" "$2" "$3" "$root/Applications"
install -m 755 "$here/install-access-bpf.sh" "$here/installer/uninstall.sh" "$support/"
install -m 755 "$here/installer/postinstall" "$stage/scripts/"

pkgbuild --quiet --root "$root" --component-plist "$here/installer/components.plist" \
  --scripts "$stage/scripts" --identifier io.github.cantalupo555.albionlens \
  --version "$3" --ownership recommended --install-location / "$stage/component.pkg"
sed "s/__ARCH__/$arch/" "$here/installer/distribution.xml" >"$stage/distribution.xml"
productbuild --quiet --distribution "$stage/distribution.xml" --package-path "$stage" "$stage/new.pkg"

mkdir -p "$(dirname "$5")"
# Finished before it replaces the output, so a failure keeps the previous one.
mv -f "$stage/new.pkg" "$5"
echo "Created $5"
