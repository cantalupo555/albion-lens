#!/usr/bin/env bash
# Executes both nfpm postinstall scripts (TUI + GUI) against stubbed
# setcap/update-desktop-database binaries and asserts the
# warn-and-exit-0 contract with exact grant invocations: missing
# setcap warns with the distro-neutral remediation, failing setcap
# warns with the fix command for the package's own binary, and a
# working setcap must be invoked with exactly
# "cap_net_raw+ep <own binary>" (no extra grants) and no warnings.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

run_case() {
  local script="$1" binary="$2" mode="$3"
  local fakebin="$TMP/fakebin-$mode"
  mkdir -p "$fakebin"
  : > "$TMP/calls-$mode"
  : > "$TMP/desktop-calls"
  # Stub the desktop-database tool so its warning never masks setcap ones.
  printf '#!/bin/sh\necho "$#|$1|$2" >> "%s/desktop-calls"\necho desktop-marker >&2\nexit 0\n' "$TMP" > "$fakebin/update-desktop-database"
  case "$mode" in
    missing) ;;
    failing)
      printf '#!/bin/sh\necho "$#|$1|$2" >> "%s/calls-failing"\nexit 1\n' "$TMP" > "$fakebin/setcap"
      ;;
    working)
      printf '#!/bin/sh\necho "$#|$1|$2" >> "%s/calls-working"\necho stub-marker >&2\n' "$TMP" > "$fakebin/setcap"
      ;;
    desktop-failing)
      : > "$TMP/calls-working"
      printf '#!/bin/sh\necho "$#|$1|$2" >> "%s/calls-working"\n' "$TMP" > "$fakebin/setcap"
      printf '#!/bin/sh\necho "$#|$1|$2" >> "%s/desktop-calls"\necho desktop-marker >&2\nexit 1\n' "$TMP" > "$fakebin/update-desktop-database"
      ;;
    desktop-absent)
      : > "$TMP/calls-working"
      printf '#!/bin/sh\necho "$#|$1|$2" >> "%s/calls-working"\n' "$TMP" > "$fakebin/setcap"
      rm -f "$fakebin/update-desktop-database"
      ;;
  esac
  chmod +x "$fakebin/update-desktop-database" "$fakebin/setcap" 2>/dev/null || true
  local out rc=0
  out="$(PATH="$fakebin" /bin/sh "$script" 2>"$TMP/stderr.txt")" || rc=$?
  if [ "$rc" -ne 0 ]; then
    echo "FAIL ($mode, $binary): exit $rc, want 0; stdout: $out; stderr: $(cat "$TMP/stderr.txt")" >&2
    return 1
  fi
  case "$mode" in
    working)
      [ "$(cat "$TMP/calls-working")" = "2|cap_net_raw+ep|$binary" ] || {
        echo "FAIL (working, $binary): expected exactly one two-operand grant 'cap_net_raw+ep $binary', calls: $(cat "$TMP/calls-working")" >&2
        return 1
      }
      echo "$out" | grep -q "$fakebin" && { echo "FAIL (working, $binary): command -v guard leaked setcap path: $out" >&2; return 1; } || true
      echo "$out" | grep -q "Warning:" && {
        echo "FAIL (working, $binary): unexpected warning on stdout: $out" >&2
        return 1
      } || true
      grep -q "Warning:" "$TMP/stderr.txt" && { echo "FAIL (working, $binary): unexpected warning on stderr" >&2; return 1; } || true
      grep -q "stub-marker" "$TMP/stderr.txt" || { echo "FAIL (working, $binary): setcap stub marker missing on stderr (tool stderr suppressed?)" >&2; return 1; }
      case "$binary" in
        *gui) grep -q "desktop-marker" "$TMP/stderr.txt" || { echo "FAIL (working, $binary): desktop stub marker missing on stderr (tool stderr suppressed?)" >&2; return 1; } ;;
      esac
      grep -q "$fakebin" "$TMP/stderr.txt" && { echo "FAIL (working, $binary): command-v guard leaked setcap path to stderr" >&2; return 1; } || true
      ;;
    missing)
      grep -q "Warning: setcap not found" "$TMP/stderr.txt" || {
        echo "FAIL (missing, $binary): expected setcap-missing warning on stderr" >&2
        return 1
      }
      echo "$out" | grep -q "Warning: setcap not found" && { echo "FAIL (missing, $binary): warning leaked to stdout" >&2; return 1; } || true
      grep -q "failed to grant" "$TMP/stderr.txt" && { echo "FAIL (missing, $binary): other-branch failed-grant warning present on stderr" >&2; return 1; } || true
      grep -q "libcap2-bin (Debian/Ubuntu) or libcap (Fedora/RHEL)" "$TMP/stderr.txt" || {
        echo "FAIL (missing, $binary): distro-neutral remediation missing on stderr" >&2
        return 1
      }
      grep -E "sudo setcap cap_net_raw\+ep $binary([^A-Za-z0-9_-]|$)" "$TMP/stderr.txt" >/dev/null || {
        echo "FAIL (missing, $binary): remediation command for own binary missing on stderr" >&2
        return 1
      }
      ;;
    failing)
      [ "$(cat "$TMP/calls-failing")" = "2|cap_net_raw+ep|$binary" ] || {
        echo "FAIL (failing, $binary): expected exactly one two-operand grant attempt, calls: $(cat "$TMP/calls-failing")" >&2
        return 1
      }
      echo "$out" | grep -q "$fakebin" && { echo "FAIL (failing, $binary): command -v guard leaked setcap path: $out" >&2; return 1; } || true
      grep -Fq "Warning: failed to grant cap_net_raw+ep on $binary;" "$TMP/stderr.txt" || {
        echo "FAIL (failing, $binary): expected grant-failure warning on stderr" >&2
        return 1
      }
      echo "$out" | grep -q "Warning: failed to grant" && { echo "FAIL (failing, $binary): warning leaked to stdout" >&2; return 1; } || true
      grep -q "setcap not found" "$TMP/stderr.txt" && { echo "FAIL (failing, $binary): other-branch setcap-missing warning present on stderr" >&2; return 1; } || true
      grep -E "sudo setcap cap_net_raw\+ep $binary([^A-Za-z0-9_-]|$)" "$TMP/stderr.txt" >/dev/null || {
        echo "FAIL (failing, $binary): remediation command for own binary missing on stderr" >&2
        return 1
      }
      ;;
    desktop-failing)
      [ "$(cat "$TMP/calls-working")" = "2|cap_net_raw+ep|$binary" ] || { echo "FAIL (desktop-failing, $binary): grant not attempted after desktop failure" >&2; return 1; }
      [ "$(cat "$TMP/desktop-calls")" = "2|-q|/usr/share/applications" ] || { echo "FAIL (desktop-failing, $binary): desktop-db argv mismatch: $(cat "$TMP/desktop-calls")" >&2; return 1; }
      grep -q "Warning: update-desktop-database failed" "$TMP/stderr.txt" || { echo "FAIL (desktop-failing, $binary): desktop warning missing on stderr" >&2; return 1; }
      grep -q "desktop-marker" "$TMP/stderr.txt" || { echo "FAIL (desktop-failing, $binary): desktop marker missing on stderr (tool stderr suppressed?)" >&2; return 1; }
      ;;
    desktop-absent)
      [ "$(cat "$TMP/calls-working")" = "2|cap_net_raw+ep|$binary" ] || { echo "FAIL (desktop-absent, $binary): grant not attempted" >&2; return 1; }
      grep -q "Warning: update-desktop-database command not found" "$TMP/stderr.txt" || { echo "FAIL (desktop-absent, $binary): missing-tool warning missing on stderr" >&2; return 1; }
      ;;
  esac
  case "$binary" in
    *gui) ;;
    *) [ ! -s "$TMP/desktop-calls" ] || { echo "FAIL ($mode, $binary): unexpected desktop-db call from TUI postinstall" >&2; return 1; } ;;
  esac
  echo "ok ($mode, $binary)"
}

for mode in missing failing working; do
  run_case "$REPO_ROOT/packaging/nfpm/scripts/postinstall.sh" "/usr/bin/albion-lens" "$mode"
  run_case "$REPO_ROOT/cmd/gui/build/linux/nfpm/scripts/postinstall.sh" "/usr/bin/albion-lens-gui" "$mode"
done
run_case "$REPO_ROOT/cmd/gui/build/linux/nfpm/scripts/postinstall.sh" "/usr/bin/albion-lens-gui" desktop-failing
run_case "$REPO_ROOT/cmd/gui/build/linux/nfpm/scripts/postinstall.sh" "/usr/bin/albion-lens-gui" desktop-absent
echo "postinstall.test.sh: all cases pass"
