#!/usr/bin/env bash
# Installs, upgrades and uninstalls the macOS package. Run it on a disposable
# Mac as a user with sudo: it changes /Applications and the capture permission.
# Usage: installer.test.sh <pkg> <newer-pkg> <newer-version> <tui-binary> <gui-binary>
set -euo pipefail
[ "$#" -eq 5 ] || { echo "usage: $0 <pkg> <newer-pkg> <newer-version> <tui-binary> <gui-binary>" >&2; exit 2; }
id=io.github.cantalupo555.albionlens
app=/Applications/AlbionLens.app
tui=/usr/local/bin/albion-lens
support="/Library/Application Support/AlbionLens"
daemon="/Library/LaunchDaemons/$id.bpf.plist"
fail() { echo "FAIL $*" >&2; ls -l /dev/bpf* | head -5 >&2; exit 1; }
folders() { stat -f '%N %Su:%Sg %Lp' / /Applications /Library "/Library/Application Support" /Library/LaunchDaemons /usr/local /usr/local/bin; }
# What a Mac without Wireshark has after it starts.
reset_devices() { sudo chown root:wheel /dev/bpf*; sudo chmod 600 /dev/bpf*; }
can_capture() { (exec 3<>/dev/bpf0) 2>/dev/null && (exec 3<>/dev/bpf98) 2>/dev/null; }
wait_for_capture() {
  for _ in $(seq 30); do ! can_capture || return 0; sleep 1; done
  id >&2
  fail "$1: this user cannot open /dev/bpf*"
}
check_installed() { # <step> <tui-binary> <gui-binary>
  cmp "$2" "$tui" || fail "$1: not the expected TUI"
  cmp "$3" "$app/Contents/MacOS/albion-lens-gui" || fail "$1: not the expected GUI"
  [ "$(stat -f '%Su:%Sg' "$daemon" "$support/allow-capture.sh" | sort -u)" = root:wheel ] || fail "$1: the service files are not owned by root"
  [ "$(folders)" = "$before" ] || fail "$1: folder permissions changed: $(diff <(echo "$before") <(folders))"
}

echo "Capture devices on this machine:"; ls -l /dev/bpf* | head -3
for path in "$app" "$tui" "$support" "$daemon"; do [ ! -e "$path" ] || fail "$path already exists"; done
sudo mkdir -p /usr/local/bin
before="$(folders)"
reset_devices
! can_capture || fail "capture works before the installation, so this proves nothing"

sudo installer -pkg "$1" -target /
check_installed install "$4" "$5"
wait_for_capture install
echo "ok (install)"

reset_devices
sudo launchctl kickstart -k "system/$id.bpf"
wait_for_capture "next start"
echo "ok (permission given again at start)"

sudo installer -pkg "$2" -target /
check_installed upgrade "$4" "$5"
[ "$(defaults read "$app/Contents/Info" CFBundleShortVersionString)" = "$3" ] || fail "upgrade: the app kept the old version"
pkgutil --pkg-info "$id" | grep -qx "version: $3" || fail "upgrade: $(pkgutil --pkg-info "$id")"
wait_for_capture upgrade
echo "ok (upgrade)"

direct="$("$app/Contents/MacOS/albion-lens-gui" -list 2>&1)" || true
through="$(cd / && albion-lens -gui -list 2>&1)" || true
[ -n "$direct" ] && [ "$direct" = "$through" ] || fail "albion-lens -gui did not run the GUI: $through"
echo "ok (both programs run)"

sudo "$support/uninstall.sh"
for path in "$app" "$tui" "$support" "$daemon"; do [ ! -e "$path" ] || fail "uninstall: $path is still there"; done
! pkgutil --pkg-info "$id" >/dev/null 2>&1 || fail "uninstall: the package is still registered"
! sudo launchctl print "system/$id.bpf" >/dev/null 2>&1 || fail "uninstall: the service is still loaded"
[ "$(folders)" = "$before" ] || fail "uninstall: folder permissions changed"
echo "ok (uninstall)"
