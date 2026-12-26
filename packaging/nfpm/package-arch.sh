#!/usr/bin/env bash
# Builds the Arch package (x86_64) from bin/. Run it from the repository root.
# Usage: package-arch.sh <version> <output>
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "usage: package-arch.sh <version> <output>" >&2
  exit 2
fi
# nfpm drops "-rc.1" from Arch versions, so a candidate would look like the
# final release. Without the hyphen it stays, and pacman sorts it as older.
APP_VERSION="${1//-/}" GOARCH=x86_64 nfpm package -p archlinux -f packaging/nfpm/albion-lens.yaml -t "$2"
