#!/usr/bin/env bash
# One-time macOS setup: grant the current user capture permission via
# the system-wide access_bpf group, so both frontends can open /dev/bpf
# without sudo. Run once; log out/in (or reboot) afterwards if needed.
#
# macOS gives /dev/bpf* back to root at every start, so this also installs a
# launch daemon that hands them to the group again. Wireshark uses the same
# group, so both can be installed.
#
# --remove takes the daemon away. The group stays, since others may use it.
set -euo pipefail

# Resolve tools from system dirs only: an inherited PATH with a
# writable early entry could fake id/uname/sudo/dseditgroup and steer
# the grant to a wrong account.
export PATH=/usr/bin:/bin:/usr/sbin:/sbin
# New files start closed to others, whatever the caller uses.
umask 022

if [ "$(uname -s)" != "Darwin" ]; then
  echo "error: this script is for macOS only" >&2
  exit 1
fi

label="io.github.cantalupo555.albionlens.bpf"
# These run as root at every start, so nothing in the environment moves them.
support="/Library/Application Support/AlbionLens"
daemon="/Library/LaunchDaemons/$label.plist"

if [ "${1:-}" = "--remove" ]; then
  sudo launchctl bootout "system/$label" 2>/dev/null || true
  sudo rm -f "$daemon" "$support/allow-capture.sh"
  echo "Removed. The permission ends at the next restart."
  exit 0
elif [ "$#" -ne 0 ]; then
  echo "usage: $0 [--remove]" >&2
  exit 2
fi

# Identity policy: only a root process (the sudo-invoked script) may
# trust SUDO_USER; a non-root shell derives the account from id -un so
# a stale/spoofed USER or SUDO_USER (tmux/IDE terminals, su, exported
# env) cannot grant access_bpf to the wrong account.
if [ "$(id -u)" -eq 0 ]; then
  ACCOUNT="${SUDO_USER:-}"
else
  ACCOUNT="$(id -un)"
fi
if [ -z "$ACCOUNT" ] || [ "$ACCOUNT" = "root" ]; then
  echo "error: could not determine your user account; refusing to modify access_bpf for root" >&2
  exit 1
fi

if ! dseditgroup -o read access_bpf >/dev/null 2>&1; then
  echo "Creating access_bpf group..."
  if ! sudo dseditgroup -o create access_bpf; then
    # A concurrent run may have created the group after our read;
    # proceed only when it exists now, otherwise surface the failure.
    if ! dseditgroup -o read access_bpf >/dev/null 2>&1; then
      echo "error: failed to create access_bpf group" >&2
      exit 1
    fi
  fi
fi

echo "Adding $ACCOUNT to access_bpf..."
sudo dseditgroup -o edit -a "$ACCOUNT" -t user access_bpf

echo "Installing the service that allows capture at every start..."
sudo mkdir -p "$support" "$(dirname "$daemon")"
# Root runs a file from this folder, so nobody else may change what is in it,
# even when it already existed. Files from before are replaced, not reused.
sudo chown root:wheel "$support"
sudo chmod 755 "$support"
sudo rm -f "$support/allow-capture.sh" "$daemon"
sudo tee "$support/allow-capture.sh" >/dev/null <<'EOF'
#!/bin/sh
# Lets the access_bpf group capture. Installed by Albion Lens and run by
# launchd at every start.
# macOS creates each device only when the one before it is opened, and Albion
# Lens uses one per network interface, up to /dev/bpf98.
allow() {
  i=0
  while [ "$i" -le 98 ]; do
    (: <"/dev/bpf$i") 2>/dev/null
    i=$((i + 1))
  done
  # One device that fails does not stop the others.
  failed=
  for device in /dev/bpf*; do
    { chgrp access_bpf "$device" && chmod g+rw "$device"; } || failed="$failed $device"
  done
  [ -z "$failed" ]
}
for wait in 5 10 20 0; do
  allow && exit 0
  sleep "$wait"
done
logger -t albion-lens "could not allow capture on:$failed"
exit 1
EOF
sudo tee "$daemon" >/dev/null <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>$label</string>
	<key>ProgramArguments</key>
	<array>
		<string>/bin/sh</string>
		<string>$support/allow-capture.sh</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
</dict>
</plist>
EOF
# launchd refuses files that others could change.
sudo chown root:wheel "$support/allow-capture.sh" "$daemon"
sudo chmod 755 "$support/allow-capture.sh"
sudo chmod 644 "$daemon"
sudo launchctl bootout "system/$label" 2>/dev/null || true
sudo launchctl bootstrap system "$daemon"

echo "Done. Log out and back in (or reboot) if capture still fails with permission errors."
