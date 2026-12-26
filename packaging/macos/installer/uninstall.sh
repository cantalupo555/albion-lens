#!/bin/bash
# Removes what the Albion Lens .pkg installed. Your saved data stays. It also
# finishes a removal that was started by hand, so nothing here has to exist.
set -euo pipefail
# It deletes as root, so it uses only the system's own commands.
export PATH=/usr/bin:/bin:/usr/sbin:/sbin
if [ "$(id -u)" -ne 0 ]; then
  echo "error: run it with sudo" >&2
  exit 1
fi
id=io.github.cantalupo555.albionlens
launchctl bootout "system/$id.bpf" 2>/dev/null || true
rm -f "/Library/LaunchDaemons/io.github.cantalupo555.albionlens.bpf.plist" /usr/local/bin/albion-lens
rm -rf "/Applications/AlbionLens.app" "/Library/Application Support/AlbionLens"
if pkgutil --pkg-info "$id" >/dev/null 2>&1; then
  pkgutil --forget "$id"
fi
echo "Albion Lens was removed. The capture permission ends at the next restart."
