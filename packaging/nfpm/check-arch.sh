#!/usr/bin/env bash
# Installs the Arch package, upgrades it and checks both programs each time.
# Run it as root in a disposable Arch container: it updates the whole system.
# The packages must be built from the programs in bin/ of this repository.
# Usage: check-arch.sh <package> <newer package>
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "usage: $0 <package> <newer package>" >&2
  exit 2
fi
BIN="$(cd "$(dirname "$0")/../.." && pwd)/bin"
fail() { echo "FAIL $*" >&2; exit 1; }

# A slow mirror is common; pacman keeps what it already downloaded.
retry() { "$@" || "$@" || "$@"; }

retry pacman -Syu --noconfirm --disable-download-timeout
for package in "$1" "$2"; do
  # -U alone would also downgrade or reinstall, which is not what users do.
  want="$(pacman -Qp "$package")"
  if installed="$(pacman -Q albion-lens 2>/dev/null)"; then
    [ "$(vercmp "${want#* }" "${installed#* }")" -gt 0 ] || fail "$want is not newer than $installed"
  fi
  retry pacman -U --noconfirm --disable-download-timeout "$package"
  [ "$(pacman -Q albion-lens)" = "$want" ] || fail "$want is not installed"

  # Each name must hold its own program: the TUI answers -list the same way.
  # The Arch image has no cmp.
  for name in albion-lens albion-lens-gui; do
    [ "$(sha256sum <"$BIN/$name")" = "$(sha256sum <"/usr/bin/$name")" ] || fail "$want: /usr/bin/$name is not bin/$name"
  done

  # Replacing a file drops its capability, so an upgrade must grant it again.
  for bin in /usr/bin/albion-lens /usr/bin/albion-lens-gui; do
    getcap "$bin" | grep -q "cap_net_raw=ep" || fail "$want: $bin has no capture capability"
  done
  for flags in "-list" "-gui -list"; do
    # shellcheck disable=SC2086 # each word is one flag
    devices="$(albion-lens $flags)" || fail "$want: albion-lens $flags did not run"
    grep -q "Available network devices:" <<<"$devices" || fail "$want: albion-lens $flags printed no devices"
  done
  echo "ok ($want)"
done
