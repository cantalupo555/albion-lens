#!/usr/bin/env bash
# Executes the nfpm postinstall script against stubbed setcap and
# update-desktop-database binaries. Whatever the tools do, it must exit 0,
# keep warnings on stderr, and try to grant exactly cap_net_raw+ep on each
# of the two installed binaries.
set -euo pipefail

SCRIPT="$(cd "$(dirname "$0")" && pwd)/postinstall.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

BINARIES="/usr/bin/albion-lens /usr/bin/albion-lens-gui"
GRANTS="$(printf '2|cap_net_raw+ep|%s\n' $BINARIES)"

# stub <dir> <tool> <exit status>: records its arguments and prints a marker,
# so a script that hides a tool's own stderr is caught.
stub() {
  printf '#!/bin/sh\necho "$#|$1|$2" >> "%s/%s.calls"\necho "%s-marker" >&2\nexit %s\n' "$1" "$2" "$2" "$3" > "$1/$2"
  chmod +x "$1/$2"
}

fail() {
  echo "FAIL ($CASE): $1; stdout: $(cat "$DIR/stdout"); stderr: $(cat "$DIR/stderr")" >&2
  exit 1
}

# run <case> <setcap: 0|1|absent> <desktop tool: 0|1|absent>
run() {
  CASE="$1" DIR="$TMP/$1"
  mkdir "$DIR"
  [ "$2" = absent ] || stub "$DIR" setcap "$2"
  [ "$3" = absent ] || stub "$DIR" update-desktop-database "$3"
  PATH="$DIR" /bin/sh "$SCRIPT" > "$DIR/stdout" 2> "$DIR/stderr" || fail "non-zero exit"
  [ ! -s "$DIR/stdout" ] || fail "unexpected stdout"

  if [ "$2" = absent ]; then
    for bin in $BINARIES; do
      grep -Fq "Warning: setcap not found; capture will require sudo (fix: install libcap2-bin (Debian/Ubuntu), libcap (Fedora/RHEL/Arch) or libcap-progs (openSUSE), then sudo setcap cap_net_raw+ep $bin)." "$DIR/stderr" || fail "no setcap-missing warning for $bin"
    done
  else
    [ "$(cat "$DIR/setcap.calls")" = "$GRANTS" ] || fail "grants were: $(cat "$DIR/setcap.calls")"
    grep -q setcap-marker "$DIR/stderr" || fail "setcap stderr was hidden"
  fi
  if [ "$2" != absent ]; then
    ! grep -q "setcap not found" "$DIR/stderr" || fail "setcap reported missing but it was there"
  fi
  if [ "$2" != 1 ]; then
    ! grep -q "failed to grant" "$DIR/stderr" || fail "grant reported as failed but it did not run or worked"
  fi
  # Only the tools themselves know the stub path; the checks must not print it.
  ! grep -Fq "$DIR" "$DIR/stderr" || fail "a tool path leaked into the messages"
  if [ "$2" = 1 ]; then
    for bin in $BINARIES; do
      grep -Fq "Warning: failed to grant cap_net_raw+ep on $bin; capture will require sudo (fix: sudo setcap cap_net_raw+ep $bin)." "$DIR/stderr" || fail "no grant-failure warning for $bin"
    done
  fi

  if [ "$3" != absent ]; then
    [ "$(cat "$DIR/update-desktop-database.calls")" = "2|-q|/usr/share/applications" ] || fail "wrong desktop database call"
    grep -q update-desktop-database-marker "$DIR/stderr" || fail "desktop tool stderr was hidden"
  fi
  if [ "$3" = 1 ]; then
    grep -q "Warning: update-desktop-database failed" "$DIR/stderr" || fail "no desktop database warning"
  fi
  if [ "$2" = 0 ] && [ "$3" != 1 ]; then
    ! grep -q "Warning:" "$DIR/stderr" || fail "unexpected warning"
  fi
  echo "ok ($CASE)"
}

run all-working 0 0
run setcap-missing absent 0
run setcap-failing 1 0
run desktop-tool-failing 0 1
run no-desktop 0 absent
echo "postinstall.test.sh: all cases pass"
