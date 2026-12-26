#!/bin/bash
# Removes what the Albion Lens .pkg installed. Your saved data stays.
set -euo pipefail
if [ "$(id -u)" -ne 0 ]; then
  echo "error: run it with sudo" >&2
  exit 1
fi
support="/Library/Application Support/AlbionLens"
"$support/install-access-bpf.sh" --remove
rm -rf /Applications/AlbionLens.app /usr/local/bin/albion-lens "$support"
pkgutil --forget io.github.cantalupo555.albionlens
