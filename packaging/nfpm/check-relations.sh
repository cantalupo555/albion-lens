#!/bin/bash
# Checks the dependencies and replacements declared by the built packages.
# Usage: check-relations.sh <deb> <rpm> <archlinux package>
set -euo pipefail
if [ "$#" -ne 3 ]; then
  echo "usage: $0 <deb> <rpm> <archlinux package>" >&2
  exit 2
fi
deb=$1 rpm=$2 arch=$3
status=0

# check <name> <expected> <actual>: compares two lists, ignoring order.
check() {
  local want got
  want=$(tr -s ' ,\n' '\n' <<<"$2" | sort)
  got=$(tr -s ' ,\n' '\n' <<<"$3" | sort)
  if [ "$want" = "$got" ]; then
    echo "ok ($1)"
  else
    echo "$1: want [$(xargs <<<"$want")], got [$(xargs <<<"$got")]" >&2
    status=1
  fi
}

check "deb depends" "libcap2-bin" "$(dpkg-deb -f "$deb" Depends)"
check "deb recommends" "libgtk-4-1 libwebkitgtk-6.0-4 desktop-file-utils" "$(dpkg-deb -f "$deb" Recommends)"
check "deb replaces" "albion-lens-gui" "$(dpkg-deb -f "$deb" Replaces)"
check "deb conflicts" "albion-lens-gui" "$(dpkg-deb -f "$deb" Conflicts)"

# rpm adds rpmlib(...) requirements of its own.
check "rpm requires" "/usr/sbin/setcap" "$(rpm -qp --requires "$rpm" | grep -v '^rpmlib(' || true)"
check "rpm recommends" "libgtk-4.so.1()(64bit) libwebkitgtk-6.0.so.4()(64bit) desktop-file-utils" "$(rpm -qp --recommends "$rpm")"
check "rpm obsoletes" "albion-lens-gui" "$(rpm -qp --obsoletes "$rpm")"
check "rpm conflicts" "albion-lens-gui" "$(rpm -qp --conflicts "$rpm")"

info=$(tar --zstd -xOf "$arch" .PKGINFO)
field() { sed -n "s/^$1 = //p" <<<"$info"; }
check "arch depends" "libcap gtk4 webkitgtk-6.0 desktop-file-utils" "$(field depend)"
check "arch optional" "" "$(field optdepend)"
check "arch replaces" "albion-lens-gui" "$(field replaces)"
check "arch conflicts" "albion-lens-gui" "$(field conflict)"

exit "$status"
