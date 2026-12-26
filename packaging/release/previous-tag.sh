#!/usr/bin/env bash
# Prints the last final release before <tag>, or nothing when there is none.
# The changelog starts there. Pre-releases (v1.2.3-rc.1) are skipped: starting
# at one would leave out everything it already had.
set -euo pipefail

if [ "$#" -ne 1 ]; then
  echo "usage: previous-tag.sh <tag>" >&2
  exit 2
fi
git rev-parse -q --verify "$1^{commit}" >/dev/null || { echo "unknown tag: $1" >&2; exit 1; }
git describe --tags --abbrev=0 --match 'v*' --exclude '*-*' "$1^" 2>/dev/null || true
