#!/bin/sh

# Show the GUI launcher in application menus right away. Without this tool
# there is usually no desktop to update, so its absence is not worth a warning.
if command -v update-desktop-database >/dev/null 2>&1; then
  if ! update-desktop-database -q /usr/share/applications; then
    echo "Warning: update-desktop-database failed; the app may not appear in menus until the next package trigger." >&2
  fi
fi

# Capture needs CAP_NET_RAW; grant it on the installed binaries so
# launches never need sudo. The capability does not survive replacing
# a binary, so this runs on every install/upgrade.
for bin in /usr/bin/albion-lens /usr/bin/albion-lens-gui; do
  if command -v setcap >/dev/null 2>&1; then
    if ! setcap cap_net_raw+ep "$bin"; then
      echo "Warning: failed to grant cap_net_raw+ep on $bin; capture will require sudo (fix: sudo setcap cap_net_raw+ep $bin)." >&2
    fi
  else
    echo "Warning: setcap not found; capture will require sudo (fix: install libcap2-bin (Debian/Ubuntu), libcap (Fedora/RHEL/Arch) or libcap-progs (openSUSE), then sudo setcap cap_net_raw+ep $bin)." >&2
  fi
done

exit 0
