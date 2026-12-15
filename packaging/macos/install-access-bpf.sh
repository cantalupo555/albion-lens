#!/usr/bin/env bash
# One-time macOS setup: grant the current user capture permission via
# the system-wide access_bpf group, so both frontends can open /dev/bpf
# without sudo. Run once; log out/in (or reboot) afterwards if needed.
set -euo pipefail

# Resolve tools from system dirs only: an inherited PATH with a
# writable early entry could fake id/uname/sudo/dseditgroup and steer
# the grant to a wrong account. ACCESS_BPF_PATH exists solely so the
# committed test harness can inject stubs; sudo's env_reset strips it
# for the privileged run, and a direct run only affects the caller.
export PATH="${ACCESS_BPF_PATH:-/usr/bin:/bin:/usr/sbin:/sbin}"

if [ "$(uname -s)" != "Darwin" ]; then
  echo "error: this script is for macOS only" >&2
  exit 1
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

echo "Done. Log out and back in (or reboot) if capture still fails with permission errors."
