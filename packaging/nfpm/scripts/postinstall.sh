#!/bin/sh

# Capture needs CAP_NET_RAW; grant it on the installed binary so
# launches never need sudo. The capability does not survive replacing
# the binary, so this runs on every install/upgrade.
if command -v setcap >/dev/null 2>&1; then
  if ! setcap cap_net_raw+ep /usr/bin/albion-lens; then
    echo "Warning: failed to grant cap_net_raw+ep on /usr/bin/albion-lens; capture will require sudo (fix: sudo setcap cap_net_raw+ep /usr/bin/albion-lens)." >&2
  fi
else
  echo "Warning: setcap not found; capture will require sudo (fix: install libcap2-bin (Debian/Ubuntu) or libcap (Fedora/RHEL), then sudo setcap cap_net_raw+ep /usr/bin/albion-lens)." >&2
fi

exit 0
