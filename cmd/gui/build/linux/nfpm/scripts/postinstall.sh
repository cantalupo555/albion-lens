#!/bin/sh

# Update desktop database for .desktop file changes
# This makes the application appear in application menus and registers its capabilities.
if command -v update-desktop-database >/dev/null 2>&1; then
  echo "Updating desktop database..."
  if ! update-desktop-database -q /usr/share/applications; then
    echo "Warning: update-desktop-database failed; the app may not appear in menus until the next package trigger." >&2
  fi
else
  echo "Warning: update-desktop-database command not found. Desktop file may not be immediately recognized." >&2
fi

# Capture needs CAP_NET_RAW; grant it on the installed binary so desktop
# launches never need sudo. The capability does not survive replacing the
# binary, so this runs on every install/upgrade.
if command -v setcap >/dev/null 2>&1; then
  if ! setcap cap_net_raw+ep /usr/bin/albion-lens-gui; then
    echo "Warning: failed to grant cap_net_raw+ep on /usr/bin/albion-lens-gui; capture will require sudo (fix: sudo setcap cap_net_raw+ep /usr/bin/albion-lens-gui)." >&2
  fi
else
  echo "Warning: setcap not found; capture will require sudo (fix: install libcap2-bin (Debian/Ubuntu) or libcap (Fedora/RHEL), then sudo setcap cap_net_raw+ep /usr/bin/albion-lens-gui)." >&2
fi

exit 0
