#!/usr/bin/env bash
# Exercises install-access-bpf.sh branches with argument-asserting,
# stateful stubs: platform guard (stubbed uname, portable to any
# host), group-create fallback, group-exists skip, account resolution
# derivation (root trusts SUDO_USER only; non-root derives from id -un and ignores env tiers), empty/root refusal BEFORE any
# dseditgroup mutation, sudo presence on privileged calls, and
# failure propagation (no "Done" on failed edit).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
# The script reads no test setting from the environment, since it runs as root.
# The cases use copies instead: PINNED writes under $TMP/root, and SCRIPT also
# finds the stand-ins below. Copying first keeps the permissions of the file.
PINNED="$TMP/pinned.sh"
SCRIPT="$TMP/install-access-bpf.sh"
cp "$SCRIPT_DIR/install-access-bpf.sh" "$PINNED"
cp "$SCRIPT_DIR/install-access-bpf.sh" "$SCRIPT"
sed "s|^support=\"/Library/|support=\"$TMP/root/Library/|; s|^daemon=\"/Library/|daemon=\"$TMP/root/Library/|" "$SCRIPT_DIR/install-access-bpf.sh" > "$PINNED"
sed "s|^export PATH=/usr/bin:/bin:/usr/sbin:/sbin\$|export PATH=\"$TMP/fakebin:$PATH\"|" "$PINNED" > "$SCRIPT"
[ "$(grep -cE "^(support|daemon)=\"$TMP/root/Library/" "$PINNED")" -eq 2 ] || { echo "FAIL: the script no longer has both fixed folders" >&2; exit 1; }
! cmp -s "$PINNED" "$SCRIPT" || { echo "FAIL: the script no longer has a fixed PATH" >&2; exit 1; }
mkdir -p "$TMP/fakebin"

# Stub sudo: log the invocation, then execute the wrapped command.
printf '#!/bin/sh\necho "sudo $@" >> "%s/sudo.log"\nexec "$@"\n' "$TMP" > "$TMP/fakebin/sudo"
# Stub uname: assert -s, answer from FAKE_UNAME.
cat > "$TMP/fakebin/uname" <<'STUB'
#!/bin/sh
[ "$#" -eq 1 ] && [ "$1" = "-s" ] || { echo "uname stub: unexpected args: $*" >&2; exit 9; }
echo "${FAKE_UNAME:-Linux}"
STUB
# Stub id: assert -un, answer from FAKE_ID (plain '-' form keeps empty empty).
cat > "$TMP/fakebin/id" <<'STUB'
#!/bin/sh
[ "$#" -eq 1 ] || { echo "id stub: unexpected argv count: $*" >&2; exit 9; }
case "$1" in
  -u) echo "${FAKE_UID:-1000}" ;;
  -un) echo "${FAKE_ID-alice}" ;;
  *) echo "id stub: unexpected args: $*" >&2; exit 9 ;;
esac
STUB
# Stateful dseditgroup stub: exact read form required; create records
# group state; edit fails when the group was never created/read-ok.
cat > "$TMP/fakebin/dseditgroup" <<STUB
#!/bin/sh
echo "\$@" >> "$TMP/dseditgroup.log"
if [ "\$#" -eq 3 ] && [ "\$1" = "-o" ] && [ "\$2" = "read" ] && [ "\$3" = "access_bpf" ]; then
  echo "READ-MARKER-OUT"
  echo "READ-MARKER-ERR" >&2
  [ -f "$TMP/group_exists" ]
elif [ "\$#" -eq 3 ] && [ "\$1" = "-o" ] && [ "\$2" = "create" ] && [ "\$3" = "access_bpf" ]; then
  if [ "\${FAKE_RACE_CREATE:-0}" = "1" ]; then touch "$TMP/group_exists"; exit 9; fi
  if [ "\${FAKE_FAIL_CREATE:-0}" = "1" ]; then exit 9; fi
  touch "$TMP/group_exists"
elif [ "\$#" -eq 7 ] && [ "\$1" = "-o" ] && [ "\$2" = "edit" ] && [ "\$3" = "-a" ] && [ "\$5" = "-t" ] && [ "\$6" = "user" ] && [ "\$7" = "access_bpf" ]; then
  if [ "\${FAKE_FAIL_EDIT:-0}" = "1" ]; then exit 9; fi
  [ -f "$TMP/group_exists" ] || exit 9
else
  echo "dseditgroup stub: unexpected args: \$*" >&2; exit 9
fi
STUB
# Only root may chown, and only macOS has launchctl.
# It also notes the modes that the files had when they were created.
printf '#!/bin/sh\necho "chown $*" >> "%s/service.log"\nshift\nls -ld "$@" >> "%s/created.log"\n' "$TMP" "$TMP" > "$TMP/fakebin/chown"
cat > "$TMP/fakebin/launchctl" <<STUB
#!/bin/sh
echo "launchctl \$*" >> "$TMP/service.log"
[ "\$1" != bootout ] || exit 3
[ "\${FAKE_FAIL_BOOTSTRAP:-0}" != 1 ] || exit 5
STUB
chmod +x "$TMP/fakebin/chown" "$TMP/fakebin/launchctl"
SUPPORT="$TMP/root/Library/Application Support/AlbionLens"
DAEMON="$TMP/root/Library/LaunchDaemons/io.github.cantalupo555.albionlens.bpf.plist"
chmod +x "$TMP/fakebin/sudo" "$TMP/fakebin/uname" "$TMP/fakebin/id" "$TMP/fakebin/dseditgroup"

# Case 1: stubbed non-Darwin uname -> guard exits 1 with guidance,
# before any dseditgroup/sudo invocation.
: > "$TMP/dseditgroup.log"; : > "$TMP/sudo.log"
out="$(FAKE_UNAME=Linux bash "$SCRIPT" 2>"$TMP/stderr.txt")" && { echo "FAIL guard: expected exit 1" >&2; exit 1; } || rc=$?
[ "$rc" -eq 1 ] || { echo "FAIL guard: exit $rc, want 1" >&2; exit 1; }
grep -q "macOS only" "$TMP/stderr.txt" || { echo "FAIL guard: guidance missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "macOS only" && { echo "FAIL guard: guidance leaked to stdout" >&2; exit 1; } || true
echo "ok (non-Darwin guard, stubbed uname)"
[ ! -s "$TMP/dseditgroup.log" ] || { echo "FAIL guard: dseditgroup invoked before platform guard" >&2; exit 1; }
[ ! -s "$TMP/sudo.log" ] || { echo "FAIL guard: sudo invoked before platform guard" >&2; exit 1; }

# Case 1b: another non-Darwin (AIX) also refuses on the same guard.
: > "$TMP/dseditgroup.log"; : > "$TMP/sudo.log"
out="$(FAKE_UNAME=AIX bash "$SCRIPT" 2>"$TMP/stderr.txt")" && { echo "FAIL guard-AIX: expected exit 1" >&2; exit 1; } || rc=$?
[ "$rc" -eq 1 ] || { echo "FAIL guard-AIX: exit $rc, want 1" >&2; exit 1; }
grep -q "macOS only" "$TMP/stderr.txt" || { echo "FAIL guard-AIX: guidance missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "macOS only" && { echo "FAIL guard-AIX: guidance leaked to stdout" >&2; exit 1; } || true
[ ! -s "$TMP/dseditgroup.log" ] || { echo "FAIL guard-AIX: dseditgroup invoked before platform guard" >&2; exit 1; }
[ ! -s "$TMP/sudo.log" ] || { echo "FAIL guard-AIX: sudo invoked before platform guard" >&2; exit 1; }
echo "ok (non-Darwin AIX guard)"

export FAKE_UNAME=Darwin

# Case 2: group absent -> sudo create, then sudo edit with id -un account.
rm -f "$TMP/group_exists"; : > "$TMP/dseditgroup.log"; : > "$TMP/sudo.log"
out="$(env -u SUDO_USER -u USER bash "$SCRIPT" 2>&1)"
grep -q -- "-o create access_bpf" "$TMP/dseditgroup.log" || { echo "FAIL: group-create branch not taken" >&2; exit 1; }
grep -q -- "-o edit -a alice -t user access_bpf" "$TMP/dseditgroup.log" || { echo "FAIL: edit did not target id -un account" >&2; exit 1; }
grep -q "sudo dseditgroup -o create access_bpf" "$TMP/sudo.log" || { echo "FAIL: create not run via sudo" >&2; exit 1; }
grep -q "sudo dseditgroup -o edit -a alice" "$TMP/sudo.log" || { echo "FAIL: edit not run via sudo" >&2; exit 1; }
grep -q -- "-o read" "$TMP/sudo.log" && { echo "FAIL: dseditgroup read must not run via sudo" >&2; exit 1; } || true
echo "$out" | grep -q "READ-MARKER" && { echo "FAIL: dseditgroup read output leaked (redirect removed): $out" >&2; exit 1; } || true
echo "$out" | grep -q "Done\." || { echo "FAIL: success output missing Done confirmation: $out" >&2; exit 1; }
echo "$out" | grep -q "Creating access_bpf group..." || { echo "FAIL: progress line 'Creating access_bpf group...' missing: $out" >&2; exit 1; }
echo "$out" | grep -q "Adding alice to access_bpf..." || { echo "FAIL: progress line 'Adding alice to access_bpf...' missing: $out" >&2; exit 1; }
echo "ok (group create + sudo + id -un account + Done)"

# Case 3: group exists -> no create, still edit (id -un; USER ignored non-root).
touch "$TMP/group_exists"; : > "$TMP/dseditgroup.log"; : > "$TMP/sudo.log"
out="$(env -u SUDO_USER USER=bob bash "$SCRIPT" 2>&1)"
echo "$out" | grep -q "READ-MARKER" && { echo "FAIL: dseditgroup read output leaked (redirect removed): $out" >&2; exit 1; } || true
if grep -q -- "-o create access_bpf" "$TMP/dseditgroup.log"; then
  echo "FAIL: create attempted when group already exists" >&2; exit 1
fi
grep -q -- "-o edit -a alice -t user access_bpf" "$TMP/dseditgroup.log" || { echo "FAIL: non-root must derive account from id -un, not USER" >&2; exit 1; }
grep -q -- "-o read" "$TMP/sudo.log" && { echo "FAIL: dseditgroup read must not run via sudo" >&2; exit 1; } || true
echo "ok (group-exists skip + id -un derivation, USER ignored)"

# Case 4: root process trusts SUDO_USER (the sudo-invoked script).
: > "$TMP/dseditgroup.log"
FAKE_ID=root FAKE_UID=0 SUDO_USER=carol USER=bob bash "$SCRIPT" >/dev/null
grep -q -- "-o edit -a carol -t user access_bpf" "$TMP/dseditgroup.log" || { echo "FAIL: root tier must use SUDO_USER" >&2; exit 1; }
echo "ok (root derives account from SUDO_USER)"

# Case 5: empty env tiers -> id -un (non-root derivation).
: > "$TMP/dseditgroup.log"
env -u SUDO_USER USER="" bash "$SCRIPT" >/dev/null
grep -q -- "-o edit -a alice -t user access_bpf" "$TMP/dseditgroup.log" || { echo "FAIL: empty env tiers not derived from id" >&2; exit 1; }
echo "ok (empty env tiers derive from id -un)"

# Case 6: root via SUDO_USER -> refusal BEFORE any dseditgroup mutation.
rm -f "$TMP/group_exists"; : > "$TMP/dseditgroup.log"; : > "$TMP/sudo.log"
out="$(FAKE_UID=0 SUDO_USER=root USER=alice bash "$SCRIPT" 2>"$TMP/stderr.txt")" && { echo "FAIL root: expected refusal" >&2; exit 1; } || rc=$?
[ "$rc" -eq 1 ] || { echo "FAIL root: exit $rc, want 1" >&2; exit 1; }
[ ! -s "$TMP/dseditgroup.log" ] || { echo "FAIL root: dseditgroup invoked before refusal" >&2; exit 1; }
[ ! -s "$TMP/sudo.log" ] || { echo "FAIL root: sudo invoked before refusal" >&2; exit 1; }
grep -q "could not determine" "$TMP/stderr.txt" || { echo "FAIL refusal message missing on stderr (silent exit or stdout)" >&2; exit 1; }
echo "$out" | grep -q "could not determine" && { echo "FAIL refusal message leaked to stdout" >&2; exit 1; } || true
echo "ok (root refusal before any mutation)"

# Case 7: root without SUDO_USER -> refusal before any mutation (USER untrusted).
: > "$TMP/dseditgroup.log"
out="$(FAKE_UID=0 env -u SUDO_USER USER=bob bash "$SCRIPT" 2>"$TMP/stderr.txt")" && { echo "FAIL root-no-sudo-user: expected refusal" >&2; exit 1; } || rc=$?
[ "$rc" -eq 1 ] || { echo "FAIL root-no-sudo-user: exit $rc, want 1" >&2; exit 1; }
[ ! -s "$TMP/dseditgroup.log" ] || { echo "FAIL root-no-sudo-user: dseditgroup invoked before refusal" >&2; exit 1; }
grep -q "could not determine" "$TMP/stderr.txt" || { echo "FAIL refusal message missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "could not determine" && { echo "FAIL refusal message leaked to stdout" >&2; exit 1; } || true
echo "ok (root without SUDO_USER refusal)"

# Case 8: empty id -un refuses even with usable env tiers (no env fallback).
: > "$TMP/dseditgroup.log"
out="$(FAKE_ID= SUDO_USER=mallory USER=mallory bash "$SCRIPT" 2>"$TMP/stderr.txt")" && { echo "FAIL empty: expected refusal" >&2; exit 1; } || rc=$?
[ "$rc" -eq 1 ] || { echo "FAIL empty: exit $rc, want 1" >&2; exit 1; }
[ ! -s "$TMP/dseditgroup.log" ] || { echo "FAIL empty: dseditgroup invoked before refusal" >&2; exit 1; }
[ ! -s "$TMP/sudo.log" ] || { echo "FAIL empty: sudo invoked before refusal" >&2; exit 1; }
grep -q "could not determine" "$TMP/stderr.txt" || { echo "FAIL refusal message missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "could not determine" && { echo "FAIL refusal message leaked to stdout" >&2; exit 1; } || true
echo "ok (empty account refusal)"

# Case 9: failing edit propagates (nonzero exit, no Done).
out="$(FAKE_FAIL_EDIT=1 env -u SUDO_USER USER=alice bash "$SCRIPT" 2>&1)" && { echo "FAIL edit-fail: expected nonzero exit" >&2; exit 1; } || rc=$?
[ "$rc" -ne 0 ] || { echo "FAIL edit-fail: exit $rc" >&2; exit 1; }
echo "$out" | grep -q "Done\." && { echo "FAIL edit-fail: printed Done despite failed edit" >&2; exit 1; } || true
echo "ok (edit failure propagates)"

# Case 10: non-root spoofed env tiers ignored (stale SUDO_USER/USER).
: > "$TMP/dseditgroup.log"
FAKE_ID=alice SUDO_USER=dave USER=bob bash "$SCRIPT" >/dev/null
grep -q -- "-o edit -a alice -t user access_bpf" "$TMP/dseditgroup.log" || { echo "FAIL: non-root env tiers must be ignored" >&2; exit 1; }
echo "ok (non-root env tiers ignored)"

# Case 11: root via id -un refuses even with usable env tiers (no env fallback) before any mutation.
: > "$TMP/dseditgroup.log"; : > "$TMP/sudo.log"
out="$(FAKE_ID=root SUDO_USER=mallory USER=mallory bash "$SCRIPT" 2>"$TMP/stderr.txt")" && { echo "FAIL root-via-id: expected refusal" >&2; exit 1; } || rc=$?
[ "$rc" -eq 1 ] || { echo "FAIL root-via-id: exit $rc, want 1" >&2; exit 1; }
[ ! -s "$TMP/dseditgroup.log" ] || { echo "FAIL root-via-id: dseditgroup invoked before refusal" >&2; exit 1; }
grep -q "could not determine" "$TMP/stderr.txt" || { echo "FAIL refusal message missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "could not determine" && { echo "FAIL refusal message leaked to stdout" >&2; exit 1; } || true
echo "ok (root via id -un refusal)"

# Case 12: failing group-create propagates (exit 1, message on stderr
# only, no edit, no Done).
rm -f "$TMP/group_exists"; : > "$TMP/dseditgroup.log"
out="$(FAKE_FAIL_CREATE=1 env -u SUDO_USER USER=alice bash "$SCRIPT" 2>"$TMP/stderr.txt")" && { echo "FAIL create-fail: expected exit 1" >&2; exit 1; } || rc=$?
[ "$rc" -eq 1 ] || { echo "FAIL create-fail: exit $rc, want 1" >&2; exit 1; }
grep -q "failed to create access_bpf group" "$TMP/stderr.txt" || { echo "FAIL create-fail: message missing on stderr" >&2; exit 1; }
echo "$out" | grep -q "failed to create access_bpf group" && { echo "FAIL create-fail: message leaked to stdout" >&2; exit 1; } || true
grep -q -- "-o edit" "$TMP/dseditgroup.log" && { echo "FAIL create-fail: edit attempted after failed create" >&2; exit 1; } || true
echo "$out" | grep -q "Done\." && { echo "FAIL create-fail: printed Done despite failed create" >&2; exit 1; } || true
echo "ok (create failure propagates)"

# Case 13: direct execution (shebang + exec bit) happy path.
head -n 1 "$SCRIPT" | grep -qx '#!/usr/bin/env bash' || { echo "FAIL direct-exec: shebang missing or wrong on line 1 of $SCRIPT" >&2; exit 1; }
: > "$TMP/dseditgroup.log"; : > "$TMP/sudo.log"; touch "$TMP/group_exists"
out="$(env -u SUDO_USER USER=alice "$SCRIPT" 2>&1)" || { echo "FAIL direct-exec: exit $?; output: $out" >&2; exit 1; }
echo "$out" | grep -q "Done\." || { echo "FAIL direct-exec: missing Done: $out" >&2; exit 1; }
echo "ok (direct execution via shebang)"

# Case 14: concurrent-creation race — initial read misses, create fails
# because another run created the group, recheck finds it and the edit
# still proceeds instead of aborting ungranted.
rm -f "$TMP/group_exists"; : > "$TMP/dseditgroup.log"; : > "$TMP/sudo.log"
out="$(FAKE_RACE_CREATE=1 env -u SUDO_USER USER=alice bash "$SCRIPT" 2>&1)" || { echo "FAIL race-create: exit $?; output: $out" >&2; exit 1; }
echo "$out" | grep -q "Done\." || { echo "FAIL race-create: missing Done: $out" >&2; exit 1; }
grep -q -- "-o edit -a alice -t user access_bpf" "$TMP/dseditgroup.log" || { echo "FAIL race-create: edit not attempted after recheck" >&2; exit 1; }
echo "$out" | grep -q "READ-MARKER" && { echo "FAIL race-create: READ-MARKER leaked (recheck redirect missing?)" >&2; exit 1; } || true
grep -q -- "-o read" "$TMP/sudo.log" && { echo "FAIL race-create: recheck read ran via sudo" >&2; exit 1; } || true
echo "ok (create race recheck proceeds to edit)"

# Case 15: PATH pin — with fakebin first in the inherited PATH, the script
# must ignore the stubs entirely (system tools only), so neither stub log
# may be written.
: > "$TMP/dseditgroup.log"; : > "$TMP/sudo.log"; rm -f "$TMP/group_exists"
env -u SUDO_USER PATH="$TMP/fakebin:$PATH" bash "$PINNED" >/dev/null 2>&1 || true
[ ! -s "$TMP/dseditgroup.log" ] || { echo "FAIL pin: fake dseditgroup invoked despite PATH pin" >&2; exit 1; }
[ ! -s "$TMP/sudo.log" ] || { echo "FAIL pin: fake sudo invoked despite PATH pin" >&2; exit 1; }
echo "ok (PATH pin ignores inherited fakebin)"

# Case 16: the service is installed for the system, even when it was not loaded.
# A folder and a file that others can change were left there before.
rm -rf "${TMP:?}/root"; : > "$TMP/service.log"; : > "$TMP/sudo.log"
mkdir -p "$SUPPORT"; chmod 777 "$SUPPORT"
echo other > "$TMP/other"; ln -s "$TMP/other" "$SUPPORT/allow-capture.sh"
: > "$TMP/created.log"
(umask 000 && env -u SUDO_USER bash "$SCRIPT" >/dev/null 2>&1) || { echo "FAIL service: exit $?" >&2; exit 1; }
[ "$(grep -c '^-rw-r--r--' "$TMP/created.log")" -eq 2 ] || { echo "FAIL service: others could write to a new file: $(cat "$TMP/created.log")" >&2; exit 1; }
[ "$(ls -ld "$SUPPORT" | cut -c1-10)" = drwxr-xr-x ] || { echo "FAIL service: others can change the folder" >&2; exit 1; }
[ ! -L "$SUPPORT/allow-capture.sh" ] && [ "$(cat "$TMP/other")" = other ] || { echo "FAIL service: the file from before was reused" >&2; exit 1; }
first="$(grep -n "chmod 755 $SUPPORT\$" "$TMP/sudo.log" | cut -d: -f1)"
[ "${first:-999}" -lt "$(grep -n "tee $SUPPORT/" "$TMP/sudo.log" | cut -d: -f1)" ] || { echo "FAIL service: the folder was not closed before writing" >&2; exit 1; }
want="launchctl bootout system/io.github.cantalupo555.albionlens.bpf
launchctl bootstrap system $DAEMON"
[ "$(grep launchctl "$TMP/service.log")" = "$want" ] || { echo "FAIL service: not loaded: $(cat "$TMP/service.log")" >&2; exit 1; }
while IFS= read -r call; do
  grep -qxF "sudo $call" "$TMP/sudo.log" || { echo "FAIL service: not run via sudo: $call" >&2; exit 1; }
done <<CALLS
mkdir -p $SUPPORT $(dirname "$DAEMON")
chown root:wheel $SUPPORT
chmod 755 $SUPPORT
rm -f $SUPPORT/allow-capture.sh $DAEMON
tee $SUPPORT/allow-capture.sh
tee $DAEMON
chown root:wheel $SUPPORT/allow-capture.sh $DAEMON
chmod 755 $SUPPORT/allow-capture.sh
chmod 644 $DAEMON
$want
CALLS
[ "$(ls -l "$SUPPORT/allow-capture.sh" | cut -c1-10)" = -rwxr-xr-x ] || { echo "FAIL service: wrong mode on allow-capture.sh" >&2; exit 1; }
[ "$(ls -l "$DAEMON" | cut -c1-10)" = -rw-r--r-- ] || { echo "FAIL service: wrong mode on the daemon" >&2; exit 1; }
python3 - "$DAEMON" "$SUPPORT/allow-capture.sh" <<'PY'
import plistlib, sys
with open(sys.argv[1], "rb") as f:
    got = plistlib.load(f)
want = {
    "Label": "io.github.cantalupo555.albionlens.bpf",
    "ProgramArguments": ["/bin/sh", sys.argv[2]],
    "RunAtLoad": True,
}
if got != want:
    sys.exit(f"FAIL service: daemon is {got}")
PY
echo "ok (service installed and loaded)"

# Case 16b: the service opens bpf0 to bpf98 and gives every device to the
# group. One that fails is reported without stopping the others.
mkdir -p "$TMP/dev" "$TMP/devbin"
for i in $(seq 0 98); do echo x > "$TMP/dev/bpf$i"; done
sed "s|/dev/bpf|$TMP/dev/bpf|g" "$SUPPORT/allow-capture.sh" > "$TMP/allow.sh"
printf '#!/bin/sh\necho "$*" >> "%s/chgrp.log"\ncase " $FAIL_DEVICES " in *" ${2##*/} "*) exit 1 ;; esac\n' "$TMP" > "$TMP/devbin/chgrp"
printf '#!/bin/sh\necho "$*" >> "%s/sleep.log"\n' "$TMP" > "$TMP/devbin/sleep"
printf '#!/bin/sh\necho "$*" >> "%s/logger.log"\n' "$TMP" > "$TMP/devbin/logger"
chmod +x "$TMP"/devbin/*
chmod 600 "$TMP"/dev/*; : > "$TMP/chgrp.log"
PATH="$TMP/devbin:$PATH" sh "$TMP/allow.sh" || { echo "FAIL allow-capture: exit $?" >&2; exit 1; }
[ ! -e "$TMP/sleep.log" ] || { echo "FAIL allow-capture: tried again after it worked" >&2; exit 1; }
[ "$(grep -c "^access_bpf $TMP/dev/bpf" "$TMP/chgrp.log")" -eq 99 ] || { echo "FAIL allow-capture: not every device got the group" >&2; exit 1; }
[ "$(ls -l "$TMP/dev" | grep -c '^-rw-rw----')" -eq 99 ] || { echo "FAIL allow-capture: not every device is open to the group" >&2; exit 1; }
chmod 600 "$TMP"/dev/*; rc=0
FAIL_DEVICES="bpf0 bpf7" PATH="$TMP/devbin:$PATH" sh "$TMP/allow.sh" || rc=$?
[ "$rc" -eq 1 ] || { echo "FAIL allow-capture: exit $rc with a failed device" >&2; exit 1; }
[ "$(cat "$TMP/logger.log")" = "-t albion-lens could not allow capture on: $TMP/dev/bpf0 $TMP/dev/bpf7" ] || { echo "FAIL allow-capture: the failed devices were not logged once" >&2; exit 1; }
[ "$(xargs < "$TMP/sleep.log")" = "5 10 20 0" ] || { echo "FAIL allow-capture: waited $(xargs < "$TMP/sleep.log")" >&2; exit 1; }
[ "$(ls -l "$TMP/dev" | grep -c '^-rw-rw----')" -eq 97 ] || { echo "FAIL allow-capture: one failure stopped the others" >&2; exit 1; }
echo "ok (devices given to the group)"

# Case 16c: macOS creates a device only when the one before it is opened, so
# they are opened in order and get the group afterwards. Opening is replaced by
# a function that does what macOS does.
mkdir "$TMP/lazy"
(umask 077 && : > "$TMP/lazy/bpf0")
{
  echo 'open_device() { [ -e "$LAZY/bpf$1" ] && : > "$LAZY/bpf$(($1 + 1))"; }'
  sed -e 's|(: <"/dev/bpf$i")|open_device "$i"|' -e "s|/dev/bpf|$TMP/lazy/bpf|g" "$SUPPORT/allow-capture.sh"
} > "$TMP/allow-lazy.sh"
(umask 077 && LAZY="$TMP/lazy" PATH="$TMP/devbin:$PATH" sh "$TMP/allow-lazy.sh") || { echo "FAIL allow-capture: exit $? with devices created on demand" >&2; exit 1; }
ready="$(ls -l "$TMP/lazy" | grep -c '^-rw-rw----')" || true
[ "$ready" -eq 100 ] || { echo "FAIL allow-capture: $ready devices ready, want bpf0 to bpf98 and the one macOS adds" >&2; exit 1; }
echo "ok (devices opened in order, then given to the group)"

# Case 17: a service that does not load is an error.
out="$(FAKE_FAIL_BOOTSTRAP=1 env -u SUDO_USER bash "$SCRIPT" 2>&1)" && { echo "FAIL bootstrap: expected nonzero exit" >&2; exit 1; }
echo "$out" | grep -q "Done\." && { echo "FAIL bootstrap: printed Done" >&2; exit 1; } || true
echo "ok (service failure propagates)"

# Case 18: --remove works as root without an account and leaves the group alone.
: > "$TMP/dseditgroup.log"; : > "$TMP/service.log"; : > "$TMP/sudo.log"
FAKE_UID=0 env -u SUDO_USER bash "$SCRIPT" --remove >/dev/null || { echo "FAIL remove: exit $?" >&2; exit 1; }
[ ! -e "$DAEMON" ] && [ ! -e "$SUPPORT/allow-capture.sh" ] || { echo "FAIL remove: files left behind" >&2; exit 1; }
for call in "launchctl bootout system/io.github.cantalupo555.albionlens.bpf" "rm -f $DAEMON $SUPPORT/allow-capture.sh"; do
  grep -qxF "sudo $call" "$TMP/sudo.log" || { echo "FAIL remove: not run via sudo: $call" >&2; exit 1; }
done
[ ! -s "$TMP/dseditgroup.log" ] || { echo "FAIL remove: the group was touched" >&2; exit 1; }
echo "ok (remove)"

# Case 19: an unknown option changes nothing.
rc=0; bash "$SCRIPT" --unknown >/dev/null 2>&1 || rc=$?
[ "$rc" -eq 2 ] && [ ! -e "$DAEMON" ] || { echo "FAIL unknown option: exit $rc" >&2; exit 1; }
echo "ok (unknown option)"

echo "install-access-bpf.test.sh: all cases pass"
