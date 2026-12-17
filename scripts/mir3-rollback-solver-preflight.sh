#!/bin/sh
# Read-only, normal-trust rollback solver preflight for the archived MIR3 baseline.
# This script NEVER installs, upgrades, downgrades, removes, refreshes feeds or edits router state.
set -eu
umask 077

WORK=""
fail() {
    echo "ERROR: $*" >&2
    if [ -n "$WORK" ] && [ -d "$WORK" ]; then
        echo "Evidence retained at: $WORK" >&2
    fi
    exit 1
}

[ "$(id -u)" -eq 0 ] || fail "Run as root so APK reads the live package database and keyring."
command -v apk >/dev/null 2>&1 || fail "apk command is not available."
command -v sha256sum >/dev/null 2>&1 || fail "sha256sum is required."
command -v awk >/dev/null 2>&1 || fail "awk is required."
command -v grep >/dev/null 2>&1 || fail "grep is required."
: "${ROLLBACK_DIR:?Set ROLLBACK_DIR to the extracted, signed r23/r28/r4 package bundle}"
case "$ROLLBACK_DIR" in
    /*) ;;
    *) fail "ROLLBACK_DIR must be an absolute path." ;;
esac
[ -d "$ROLLBACK_DIR/packages" ] || fail "ROLLBACK_DIR/packages is missing."
[ -s "$ROLLBACK_DIR/SHA256SUMS" ] || fail "ROLLBACK_DIR/SHA256SUMS is missing."

APK_VERSION="$(apk --version 2>&1)" || fail "Could not read APK version."
case "$APK_VERSION" in
    *3.0.5*) ;;
    *) fail "Expected router APK 3.0.5 family; got: $APK_VERSION" ;;
esac

if [ -r /lib/apk/db/installed ]; then
    INSTALLED_DB=/lib/apk/db/installed
    DB_LAYOUT=standard
elif [ -r /etc/apk/db/installed ]; then
    INSTALLED_DB=/etc/apk/db/installed
    DB_LAYOUT=nonstandard-etc-fallback
else
    fail "Neither /lib/apk/db/installed nor /etc/apk/db/installed is readable."
fi
[ -r /etc/apk/world ] || fail "/etc/apk/world is missing or unreadable."

PACKAGES="
openlink-portal-1.0-r23.apk
luci-app-openlink-1.0-r28.apk
luci-app-openlink-captive-portal-1.0-r4.apk
"
for name in $PACKAGES; do
    [ -s "$ROLLBACK_DIR/packages/$name" ] || fail "Missing exact rollback APK: $name"
done

# Pin the complete retry-output set recorded by the PVE audit. This rejects
# the incomplete first-pass set and any mixture of two signing attempts.
verify_expected_hash() {
    expected="$1"
    package_file="$2"
    actual="$(sha256sum "$ROLLBACK_DIR/packages/$package_file" | awk '{print $1}')"
    [ "$actual" = "$expected" ] || fail "Unexpected signed rollback APK hash for $package_file: $actual"
}
verify_expected_hash 408b56b247f11e29921cdfeb3d6e3838af5ec21e9cfec48a070a556f8adb48a5 openlink-portal-1.0-r23.apk
verify_expected_hash 5e7b58593d76b1afcbd78a4516cce22fc2f2015abb4c435b938debd7af77168a luci-app-openlink-1.0-r28.apk
verify_expected_hash 6e1baee1c8da4ed21cca49705a8d9d339aa320a890fa7f4065dac1d899daeca8 luci-app-openlink-captive-portal-1.0-r4.apk

# The archive must contain exactly the three intended APK package files.
actual_count="$(find "$ROLLBACK_DIR/packages" -maxdepth 1 -type f -name '*.apk' | wc -l | tr -d ' ')"
[ "$actual_count" = "3" ] || fail "Expected exactly three rollback APKs; found $actual_count."

(
    cd "$ROLLBACK_DIR"
    sha256sum -c SHA256SUMS
) || fail "Rollback bundle SHA-256 manifest failed."

metadata_check() {
    package_file="$1"
    expected_name="$2"
    expected_version="$3"
    expected_arch="$4"
    dump_file="$WORK/$package_file.adbdump.txt"

    apk adbdump "$ROLLBACK_DIR/packages/$package_file" > "$dump_file" 2>&1 ||
        fail "Could not inspect metadata for $package_file."
    grep -Fq "  name: $expected_name" "$dump_file" ||
        fail "Unexpected package name in $package_file."
    grep -Fq "  version: $expected_version" "$dump_file" ||
        fail "Unexpected package version in $package_file."
    grep -Fq "  arch: $expected_arch" "$dump_file" ||
        fail "Unexpected package architecture in $package_file."
    grep -Fq "  hashes:" "$dump_file" ||
        fail "Missing package identity metadata in $package_file."
    if grep -Eq '^[[:space:]]*- kmod-|^[[:space:]]*- kernel([<=>[:space:]]|$)' "$dump_file"; then
        fail "Rollback package unexpectedly declares a kernel/module dependency: $package_file"
    fi
}

# Create private diagnostic output only after locating the live package database.
WORK="$(mktemp -d /tmp/openlink-rollback-solver-preflight.XXXXXX)" ||
    fail "Could not create private temporary work directory."
chmod 700 "$WORK"

metadata_check openlink-portal-1.0-r23.apk openlink-portal 1.0-r23 mipsel_24kc
metadata_check luci-app-openlink-1.0-r28.apk luci-app-openlink 1.0-r28 mipsel_24kc
metadata_check luci-app-openlink-captive-portal-1.0-r4.apk luci-app-openlink-captive-portal 1.0-r4 noarch

# Verify every file against the router's normal trust store. No override is allowed.
for name in $PACKAGES; do
    apk verify "$ROLLBACK_DIR/packages/$name" ||
        fail "Normal-trust signature verification failed: $name"
done

APK_PRINT_ARCH="$(apk --print-arch 2>&1)" || fail "apk --print-arch failed."
CONFIG_ARCH=""
if [ -r /etc/apk/arch ]; then
    CONFIG_ARCH="$(sed -n '/^[[:space:]]*#/d; /^[[:space:]]*$/d; p' /etc/apk/arch | tr '\n' ' ')"
fi
OPENNDS_VERSION="$(apk info -v opennds 2>&1 || true)"
OVERLAY_FREE="$(df -k /overlay 2>&1 || true)"
TMP_FREE="$(df -k /tmp 2>&1 || true)"
MEMORY="$(awk '/^(MemTotal|MemAvailable|SwapTotal|SwapFree):/ {print}' /proc/meminfo 2>/dev/null || true)"

DB_BEFORE="$(sha256sum "$INSTALLED_DB" | awk '{print $1}')"
WORLD_BEFORE="$(sha256sum /etc/apk/world | awk '{print $1}')"

{
    echo "OpenLink archived-baseline rollback solver preflight"
    echo "Collected: $(date -Iseconds 2>/dev/null || date)"
    echo "APK: $APK_VERSION"
    echo "apk --print-arch: $APK_PRINT_ARCH"
    echo "/etc/apk/arch: ${CONFIG_ARCH:-NOT PRESENT}"
    echo "Installed database: $INSTALLED_DB ($DB_LAYOUT)"
    echo "Installed database SHA-256 before: $DB_BEFORE"
    echo "/etc/apk/world SHA-256 before: $WORLD_BEFORE"
    echo "OpenNDS: $OPENNDS_VERSION"
    echo
    echo "=== Current resource snapshot ==="
    echo "$OVERLAY_FREE"
    echo "$TMP_FREE"
    echo "$MEMORY"
    echo
    echo "=== Target package metadata ==="
    for file in "$WORK"/*.adbdump.txt; do
        echo "--- $(basename "$file") ---"
        grep -E '^  (name|version|arch|installed-size|depends):|^[[:space:]]+- ' "$file" || true
    done
    echo
    echo "=== Signature verification ==="
    echo "All three signed APKs passed normal-trust apk verify."
} > "$WORK/ROLLBACK-PREFLIGHT-REPORT.txt"

# This only asks APK's read-only solver to plan the exact local files.
# No repository, network, cache, logfile or transaction is allowed.
set +e
apk --no-network --no-cache --no-logfile --simulate --repositories-file /dev/null \
    add "$ROLLBACK_DIR/packages/openlink-portal-1.0-r23.apk" \
        "$ROLLBACK_DIR/packages/luci-app-openlink-1.0-r28.apk" \
        "$ROLLBACK_DIR/packages/luci-app-openlink-captive-portal-1.0-r4.apk" \
    > "$WORK/ROLLBACK-SOLVER-PLAN.txt" 2>&1
solver_status=$?
set -e
cat "$WORK/ROLLBACK-SOLVER-PLAN.txt"

DB_AFTER="$(sha256sum "$INSTALLED_DB" | awk '{print $1}')"
WORLD_AFTER="$(sha256sum /etc/apk/world | awk '{print $1}')"
{
    echo
    echo "=== Solver result ==="
    if [ "$solver_status" -eq 0 ]; then
        echo "ROLLBACK_SIMULATION=PASS"
    else
        echo "ROLLBACK_SIMULATION=FAIL"
        echo "APK returned exit status $solver_status"
    fi
    echo "Installed database SHA-256 after: $DB_AFTER"
    echo "/etc/apk/world SHA-256 after: $WORLD_AFTER"
    [ "$DB_BEFORE" = "$DB_AFTER" ] && echo "Installed database unchanged: yes" || echo "Installed database unchanged: NO"
    [ "$WORLD_BEFORE" = "$WORLD_AFTER" ] && echo "World file unchanged: yes" || echo "World file unchanged: NO"
} >> "$WORK/ROLLBACK-PREFLIGHT-REPORT.txt"

[ "$DB_BEFORE" = "$DB_AFTER" ] || fail "Installed APK database changed during simulation; investigate."
[ "$WORLD_BEFORE" = "$WORLD_AFTER" ] || fail "APK world file changed during simulation; investigate."
[ "$solver_status" -eq 0 ] || fail "Rollback solver simulation failed; do not downgrade."

echo
echo "READ-ONLY ROLLBACK PREFLIGHT PASSED."
echo "Reports retained at: $WORK"
echo "No package transaction was applied. No package database or world file was changed."
echo "This does not authorize a downgrade; inspect the plan and current firmware/backup state separately."
