#!/usr/bin/env bash
# Puts the TUI and the GUI in one zip.
# Usage: package.sh <tui-exe> <gui-exe> <output-zip>
set -euo pipefail
if [ "$#" -ne 3 ]; then
  echo "usage: $0 <tui-exe> <gui-exe> <output-zip>" >&2
  exit 2
fi
mkdir -p "$(dirname "$3")"
# Beside the output, since only a rename in one disk replaces it at once.
stage="$(cd "$(dirname "$3")" && mktemp -d "$PWD/.package-XXXXXX")"
trap 'rm -rf "$stage"' EXIT

# albion-lens -gui looks for the GUI next to itself under this exact name.
cp "$1" "$stage/albion-lens.exe"
cp "$2" "$stage/albion-lens-gui.exe"

# Finished before it replaces the output, so a failure keeps the previous zip.
(cd "$stage" && 7z a -tzip -bso0 new.zip albion-lens.exe albion-lens-gui.exe)
mv -f "$stage/new.zip" "$3"
echo "Created $3"
