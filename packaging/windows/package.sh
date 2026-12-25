#!/usr/bin/env bash
# Puts the TUI and the GUI in one zip.
# Usage: package.sh <tui-exe> <gui-exe> <output-zip>
set -euo pipefail
if [ "$#" -ne 3 ]; then
  echo "usage: $0 <tui-exe> <gui-exe> <output-zip>" >&2
  exit 2
fi
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT

# albion-lens -gui looks for the GUI next to itself under this exact name.
cp "$1" "$stage/albion-lens.exe"
cp "$2" "$stage/albion-lens-gui.exe"

mkdir -p "$(dirname "$3")"
out="$(cd "$(dirname "$3")" && pwd)/$(basename "$3")"
rm -f "$out" # 7z would add to an existing archive
(cd "$stage" && 7z a -tzip -bso0 "$out" albion-lens.exe albion-lens-gui.exe)
echo "Created $out"
