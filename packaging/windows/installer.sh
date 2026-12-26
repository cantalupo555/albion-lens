#!/usr/bin/env bash
# Builds the Windows installer with the TUI and the GUI. Run it from Git Bash;
# it needs Inno Setup 6.3 or newer.
# Usage: installer.sh <tui-exe> <gui-exe> <version> <output-exe>
set -euo pipefail
if [ "$#" -ne 4 ]; then
  echo "usage: $0 <tui-exe> <gui-exe> <version> <output-exe>" >&2
  exit 2
fi
iscc="${ISCC:-/c/Program Files (x86)/Inno Setup 6/ISCC.exe}"
here="$(cd "$(dirname "$0")" && pwd)"
IFS=. read -r a b c d <<<"${3%%-*}"
numeric="${a:-0}.${b:-0}.${c:-0}.${d:-0}"

mkdir -p "$(dirname "$4")"
# Beside the output, since only a rename in one disk replaces it at once.
stage="$(cd "$(dirname "$4")" && mktemp -d "$PWD/.installer-XXXXXX")"
trap 'rm -rf "$stage"' EXIT
cp "$1" "$stage/albion-lens.exe"
cp "$2" "$stage/albion-lens-gui.exe"

# Git Bash would turn the /D options into paths.
MSYS2_ARG_CONV_EXCL='*' "$iscc" /Qp "/DVersion=$3" "/DNumericVersion=$numeric" \
  "/DSourceDir=$(cygpath -w "$stage")" "/DOutputDir=$(cygpath -w "$stage")" /DOutputName=setup \
  "$(cygpath -w "$here/installer.iss")"
mv -f "$stage/setup.exe" "$4"
echo "Created $4"
