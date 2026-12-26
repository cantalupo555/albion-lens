#!/usr/bin/env bash
# Installs a package, upgrades it and checks both programs each time, on Arch,
# Fedora or openSUSE. Run it as root in a disposable container: on Arch it
# updates the whole system.
# The packages must be built from the programs in bin/ of this repository.
# Usage: check-install.sh <package> <newer package>
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "usage: $0 <package> <newer package>" >&2
  exit 2
fi
BIN="$(cd "$(dirname "$0")/../.." && pwd)/bin"
fail() { echo "FAIL $*" >&2; exit 1; }

# A slow mirror is common; the package managers keep what they downloaded.
retry() { "$@" || "$@" || "$@"; }

if command -v pacman >/dev/null; then
  refresh() { pacman -Syu --noconfirm --disable-download-timeout; }
  add() { pacman -U --noconfirm --disable-download-timeout "$1"; }
  name_of() { pacman -Qp "$1"; }
  installed() { pacman -Q albion-lens; }
elif command -v zypper >/dev/null; then
  refresh() { zypper -n --gpg-auto-import-keys refresh; }
  # The openSUSE images skip recommended packages; the desktop does not.
  add() { zypper -n install --recommends --allow-unsigned-rpm "$1"; }
  name_of() { rpm -qp "$1"; }
  installed() { rpm -q albion-lens; }
else
  refresh() { dnf makecache; }
  add() { dnf install -y "$1"; }
  name_of() { rpm -qp "$1"; }
  installed() { rpm -q albion-lens; }
fi

retry refresh
for package in "$1" "$2"; do
  want="$(name_of "$package")"
  if old="$(installed 2>/dev/null)"; then
    [ "$old" != "$want" ] || fail "$want is already installed, so this is no upgrade"
  fi
  retry add "$package"
  # Also fails when the package manager sees the second one as older.
  [ "$(installed)" = "$want" ] || fail "$want is not installed"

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
