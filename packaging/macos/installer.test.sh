#!/usr/bin/env bash
# Installs, upgrades and uninstalls the macOS package. Run it on a disposable
# Mac as a user with sudo: it changes /Applications and the capture permission.
# The programs of the two packages must differ, to tell an upgrade apart.
# Usage: installer.test.sh <pkg> <tui> <gui> <newer-pkg> <newer-tui> <newer-gui> <newer-version>
set -euo pipefail
[ "$#" -eq 7 ] || { sed -n 's/^# Usage: /usage: /p' "$0" >&2; exit 2; }
id=io.github.cantalupo555.albionlens
app=/Applications/AlbionLens.app
tui=/usr/local/bin/albion-lens
support="/Library/Application Support/AlbionLens"
daemon="/Library/LaunchDaemons/$id.bpf.plist"
tmp="$(mktemp -d)"
copy="$HOME/albion-lens-installer-test"
# Lets the program that holds /dev/bpf0 end before its folder goes away.
trap 'touch "$tmp/release"; wait || true; rm -rf "${tmp:?}" "${copy:?}"' EXIT
fail() { echo "FAIL $*" >&2; ls -l /dev/bpf* | head -5 >&2; exit 1; }
folders() { stat -f '%N %Su:%Sg %Lp' / /Applications /Library "/Library/Application Support" /Library/LaunchDaemons /usr/local /usr/local/bin; }
# What a Mac without Wireshark has after it starts.
reset_devices() { sudo chown root:wheel /dev/bpf*; sudo chmod 600 /dev/bpf*; }
can_open() { (exec 3<>"/dev/bpf$1") 2>/dev/null; }
wait_for_capture() { # <step> [first device to check]
  for _ in $(seq 60); do ! { can_open "${2:-0}" && can_open 98; } || return 0; sleep 1; done
  id >&2
  fail "$1: this user cannot open /dev/bpf*"
}
check_installed() { # <step> <tui> <gui>
  cmp "$2" "$tui" || fail "$1: not the expected TUI"
  cmp "$3" "$app/Contents/MacOS/albion-lens-gui" || fail "$1: not the expected GUI"
  for file in "$daemon" "$support/allow-capture.sh" "$tui" "$app/Contents/MacOS/albion-lens-gui"; do
    [ "$(stat -f '%Su:%Sg' "$file")" = root:wheel ] || fail "$1: $file is not owned by root"
  done
  for file in "$support" "$support/install-access-bpf.sh" "$support/uninstall.sh" "$support/allow-capture.sh" "$tui"; do
    [ "$(stat -f '%Su:%Sg %Lp' "$file")" = "root:wheel 755" ] || fail "$1: others could change $file: $(stat -f '%Su:%Sg %Lp' "$file")"
  done
  [ "$(defaults read "$app/Contents/Info" LSMinimumSystemVersion)" = "$oldest" ] || fail "$1: the app and the package accept different versions of macOS"
  [ "$(folders)" = "$before" ] || fail "$1: folder permissions changed: $(diff <(echo "$before") <(folders))"
}
check_removed() { # <step>
  for path in "$app" "$tui" "$support" "$daemon"; do [ ! -e "$path" ] || fail "$1: $path is still there"; done
  ! pkgutil --pkg-info "$id" >/dev/null 2>&1 || fail "$1: the package is still registered"
  ! sudo launchctl print "system/$id.bpf" >/dev/null 2>&1 || fail "$1: the service is still loaded"
  [ "$(folders)" = "$before" ] || fail "$1: folder permissions changed"
}

echo "Capture devices on this machine:"; ls -l /dev/bpf* | head -3
for path in "$app" "$tui" "$support" "$daemon" "$copy"; do [ ! -e "$path" ] || { echo "FAIL $path already exists" >&2; trap - EXIT; rm -rf "${tmp:?}"; exit 1; }; done
! cmp -s "$2" "$5" && ! cmp -s "$3" "$6" || fail "both packages have the same programs"
sudo mkdir -p /usr/local/bin
before="$(folders)"

pkgutil --expand "$1" "$tmp/expanded"
grep -q "hostArchitectures=\"$(uname -m)\"" "$tmp/expanded/Distribution" || fail "the package is not limited to $(uname -m)"
# Go decides the oldest macOS that the programs open on. The package must not
# be accepted by an older one.
oldest="$(xmllint --xpath 'string(//os-version/@min)' "$tmp/expanded/Distribution")"
for program in "$2" "$3"; do
  needs="$(vtool -show-build "$program" | awk '$1 == "minos" || $1 == "version" { print $2; exit }')"
  echo "$program needs macOS $needs, the package accepts $oldest"
  [ -n "$needs" ] && [ "$(printf '%s\n' "$needs" "$oldest" | sort -V | tail -1)" = "$oldest" ] || fail "$program does not open on macOS $oldest"
done
for domain in anywhere:false currentUserHome:false localSystem:true; do
  [ "$(xmllint --xpath "string(//domains/@enable_${domain%:*})" "$tmp/expanded/Distribution")" = "${domain#*:}" ] || fail "the package can be installed outside the system disk"
done
[ "$(xmllint --xpath 'string(//options/@customize)' "$tmp/expanded/Distribution")" = never ] || fail "the programs can be left out of the installation"
echo "ok (only for this architecture, macOS $oldest or later and the system disk)"
[ "$(xmllint --xpath 'count(//relocate/bundle)' "$tmp/expanded/component.pkg/PackageInfo")" = 0 ] || fail "macOS could update a copy of the app found elsewhere"
echo "ok (always installed in /Applications)"

reset_devices
! can_open 0 || fail "capture works before the installation, so this proves nothing"
sudo installer -pkg "$1" -target /
check_installed install "$2" "$3"
wait_for_capture install
echo "ok (install)"

reset_devices
sudo launchctl kickstart -k "system/$id.bpf"
wait_for_capture "next start"
echo "ok (permission given again at start)"

# Another program, such as Wireshark, may already hold the first device.
reset_devices
sudo bash -c 'exec 3<>/dev/bpf0; echo held; for _ in $(seq 120); do [ ! -e "$1" ] || exit 0; sleep 1; done' _ "$tmp/release" >"$tmp/held" & holder=$!
for _ in $(seq 20); do [ ! -s "$tmp/held" ] || break; sleep 0.5; done
[ -s "$tmp/held" ] || fail "could not hold /dev/bpf0"
sudo launchctl kickstart -k "system/$id.bpf"
wait_for_capture "bpf0 in use" 1
kill -0 "$holder" 2>/dev/null || fail "bpf0 was free again before the check ended"
touch "$tmp/release"
wait "$holder"
echo "ok (first device in use)"

# Neither a copy of the app elsewhere nor a higher version number may keep the
# new files out of /Applications.
mkdir "$copy"
cp -R "$app" "$copy/"
for info in "$app/Contents/Info.plist" "$copy/AlbionLens.app/Contents/Info.plist"; do
  sudo /usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString 9.9.9" -c "Set :CFBundleVersion 9.9.9" "$info"
done
/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "$copy/AlbionLens.app"
reset_devices
sudo installer -pkg "$4" -target /
cmp "$3" "$copy/AlbionLens.app/Contents/MacOS/albion-lens-gui" || fail "upgrade: the copy elsewhere was changed"
check_installed upgrade "$5" "$6"
[ "$(defaults read "$app/Contents/Info" CFBundleShortVersionString)" = "$7" ] || fail "upgrade: the app kept the old version"
pkgutil --pkg-info "$id" | grep -qx "version: $7" || fail "upgrade: $(pkgutil --pkg-info "$id")"
wait_for_capture upgrade
echo "ok (upgrade)"

person="$(stat -f %Su /dev/console)"
[ "$person" != root ] || fail "nobody is using the screen, so the next cases cannot run"
sudo dseditgroup -o edit -d "$person" -t user access_bpf
pkgutil --expand "$4" "$tmp/newer"
postinstall="$(find "$tmp/newer" -name postinstall)"

# The scripts run as root, so they must not take commands from the caller's PATH.
mkdir "$tmp/poison"
for command in stat id uname dirname dseditgroup sudo mkdir tee chown chmod rm launchctl pkgutil; do
  printf '#!/bin/sh\necho "$0" >> "%s"\nexit 1\n' "$tmp/poisoned" >"$tmp/poison/$command"
done
chmod +x "$tmp"/poison/*
check_path() { [ ! -e "$tmp/poisoned" ] || fail "$1: used commands from the caller's PATH: $(xargs <"$tmp/poisoned")"; }

# With sudo, the account that ran it counts, not the one using the screen.
sudo env PATH="$tmp/poison:$PATH" SUDO_USER=nobody "$postinstall"
check_path postinstall
dseditgroup -o checkmember -m nobody access_bpf || fail "sudo: the account did not get the permission"
! dseditgroup -o checkmember -m "$person" access_bpf || fail "sudo: $person got the permission instead"
sudo dseditgroup -o edit -d nobody -t user access_bpf
echo "ok (installed by another account)"

# From Finder there is no SUDO_USER, so the person using the screen counts.
sudo env -u SUDO_USER PATH="$tmp/poison:$PATH" "$postinstall"
check_path postinstall
dseditgroup -o checkmember -m "$person" access_bpf || fail "Finder: $person did not get the permission"
echo "ok (opened from Finder)"

# A failure to allow capture must not stop the installation, only warn. The
# setup refuses the root account.
sudo env SUDO_USER=root "$postinstall" 2>"$tmp/stderr" || fail "a failed setup stopped the installation: $(cat "$tmp/stderr")"
grep -q "refusing to modify access_bpf for root" "$tmp/stderr" || fail "the setup did not fail as planned: $(cat "$tmp/stderr")"
grep -q "warning: capture is not allowed yet" "$tmp/stderr" || fail "a failed setup gave no warning: $(cat "$tmp/stderr")"
echo "ok (a failed setup only warns)"

direct_status=0; direct="$("$app/Contents/MacOS/albion-lens-gui" -list 2>&1)" || direct_status=$?
through_status=0; through="$(cd / && albion-lens -gui -list 2>&1)" || through_status=$?
[ -n "$direct" ] && [ "$direct" = "$through" ] && [ "$direct_status" = "$through_status" ] ||
  fail "albion-lens -gui did not run the GUI ($direct_status, $through_status): $through"
echo "ok (both programs run)"

rc=0; "$support/uninstall.sh" 2>"$tmp/stderr" || rc=$?
[ "$rc" -eq 1 ] && grep -q "run it with sudo" "$tmp/stderr" || fail "uninstall without sudo: exit $rc, $(cat "$tmp/stderr")"
check_installed "uninstall without sudo" "$5" "$6"
echo "ok (uninstall asks for sudo)"

cp "$support/uninstall.sh" "$tmp/"
sudo rm "$support/install-access-bpf.sh"
sudo env PATH="$tmp/poison:$PATH" "$support/uninstall.sh"
check_path uninstall
check_removed uninstall
sudo "$tmp/uninstall.sh" || fail "uninstall: it failed with nothing left to remove"
check_removed "second uninstall"
echo "ok (uninstall)"
