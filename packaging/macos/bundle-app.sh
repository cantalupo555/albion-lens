#!/usr/bin/env bash
# Assemble AlbionLens.app from a built GUI binary.
# Usage: bundle-app.sh <binary> <version> <output-dir>
set -euo pipefail

if [ "$#" -ne 3 ]; then
  echo "usage: $0 <binary> <version> <output-dir>" >&2
  exit 2
fi

BINARY="$1"
VERSION="$2"
if ! [[ "$VERSION" =~ ^[0-9][0-9A-Za-z.+_-]*$ ]]; then
  echo "error: invalid version '$VERSION'" >&2
  exit 2
fi
OUT_DIR="$3"
if [ -z "$BINARY" ] || [ -z "$OUT_DIR" ]; then
  echo "error: binary and output-dir must be non-empty" >&2
  exit 2
fi
APP_DIR="$OUT_DIR/AlbionLens.app"
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"

# Preflight before creating anything: a missing/unreadable input must
# leave no partial bundle behind.
if [ ! -f "$BINARY" ] || [ ! -r "$BINARY" ] || [ ! -s "$BINARY" ]; then
  echo "error: binary not found or unreadable: $BINARY" >&2
  exit 2
fi
if [ ! -f "$SCRIPT_DIR/Info.plist" ] || [ ! -r "$SCRIPT_DIR/Info.plist" ] || [ ! -s "$SCRIPT_DIR/Info.plist" ]; then
  echo "error: Info.plist not found or unreadable next to bundle-app.sh ($SCRIPT_DIR)" >&2
  exit 2
fi
if [ ! -f "$SCRIPT_DIR/icons.icns" ] || [ ! -r "$SCRIPT_DIR/icons.icns" ] || [ ! -s "$SCRIPT_DIR/icons.icns" ]; then
  echo "error: icons.icns not found or unreadable next to bundle-app.sh ($SCRIPT_DIR)" >&2
  exit 2
fi
if ! grep -q '__VERSION__' "$SCRIPT_DIR/Info.plist"; then
  echo "error: Info.plist missing __VERSION__ placeholder: $SCRIPT_DIR/Info.plist" >&2
  exit 2
fi

# Assemble in a staging dir under OUT_DIR (same filesystem) and swap
# it into place only on success, so a failed cp/sed never truncates
# an existing good bundle and the rename is atomic.
mkdir -p "$OUT_DIR"
STAGE_DIR="$(mktemp -d "$OUT_DIR/.albionlens-stage.XXXXXX")"
OLD_APP=""
OLD_CONTAINER=""
path_present() { [ -e "$1" ] || [ -L "$1" ]; }
app_present() { path_present "$APP_DIR"; }
cleanup_stage() {
  if [ -n "${OLD_APP:-}" ] && ! app_present && path_present "$OLD_APP"; then
    mv "$OLD_APP" "$APP_DIR" || true
  fi
  rm -rf "$STAGE_DIR"
  if [ -n "${OLD_CONTAINER:-}" ] && { [ -z "${OLD_APP:-}" ] || ! path_present "$OLD_APP"; }; then
    rm -rf "$OLD_CONTAINER"
  fi
}
trap cleanup_stage EXIT
STAGED_APP="$STAGE_DIR/AlbionLens.app"
mkdir -p "$STAGED_APP/Contents/MacOS" "$STAGED_APP/Contents/Resources"
cp "$BINARY" "$STAGED_APP/Contents/MacOS/albion-lens-gui"
chmod +x "$STAGED_APP/Contents/MacOS/albion-lens-gui"
cp "$SCRIPT_DIR/icons.icns" "$STAGED_APP/Contents/Resources/icons.icns"
sed "s/__VERSION__/$VERSION/g" "$SCRIPT_DIR/Info.plist" > "$STAGED_APP/Contents/Info.plist"
if app_present; then
  OLD_CONTAINER="$(mktemp -d "$OUT_DIR/.albionlens-old.XXXXXX")"
  OLD_APP="$OLD_CONTAINER/AlbionLens.app"
  mv "$APP_DIR" "$OLD_APP"
fi
if ! mv "$STAGED_APP" "$APP_DIR"; then
  exit 1
fi
if [ -n "$OLD_APP" ]; then
  rm -rf "$OLD_APP"
  OLD_APP=""
fi

echo "Created $APP_DIR"
