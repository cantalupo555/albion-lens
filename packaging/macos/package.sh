#!/usr/bin/env bash
# Puts the TUI, the GUI app bundle and the permission setup in one zip.
# Usage: package.sh <tui-binary> <gui-binary> <version> <output-zip>
set -euo pipefail
if [ "$#" -ne 4 ]; then
  echo "usage: $0 <tui-binary> <gui-binary> <version> <output-zip>" >&2
  exit 2
fi
here="$(cd "$(dirname "$0")" && pwd)"
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT

# albion-lens -gui looks for the app bundle next to itself.
cp "$1" "$stage/albion-lens"
chmod +x "$stage/albion-lens"
bash "$here/bundle-app.sh" "$2" "$3" "$stage"
cp "$here/install-access-bpf.sh" "$stage/"

mkdir -p "$(dirname "$4")"
out="$(cd "$(dirname "$4")" && pwd)/$(basename "$4")"
rm -f "$out" # zip would add to an existing archive
(cd "$stage" && zip -qr "$out" albion-lens AlbionLens.app install-access-bpf.sh)
echo "Created $out"
