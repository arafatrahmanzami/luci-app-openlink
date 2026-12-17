#!/bin/sh
# Read-only, normal-trust, no-network APK solver preflight for OpenLink r100/r96/r76.
# This script NEVER installs, upgrades, removes, refreshes feeds or edits router state.
set -e
umask 077

WORK=""
fail() {
    echo "ERROR: $*" >&2
    if [ -n "$WORK" ] && [ -d "$WORK" ]; then
        echo "Diagnostic evidence retained at: $WORK" >&2
    fi
    exit 1
}

[ "$(id -u)" -eq 0 ] || fail "Run as root so APK reads the live package database and keyring."
command -v apk >/dev/null 2>&1 || fail "apk command is not available."
command -v sha256sum >/dev/null 2>&1 || fail "sha256sum is required."
command -v awk >/dev/null 2>&1 || fail "awk is required."
command -v grep >/dev/null 2>&1 || fail "grep is required."

if [ -z "$SIGNED_DIR" ]; then
    fail "Set SIGNED_DIR to the directory created by scripts/sign-openlink-apks.sh."
fi
case "$SIGNED_DIR" in
    /*) ;;
    *) fail "SIGNED_DIR must be an absolute path." ;;
esac
[ -d "$SIGNED_DIR/packages" ] || fail "SIGNED_DIR/packages is missing."
[ -s "$SIGNED_DIR/SHA256SUMS" ] || fail "SIGNED_DIR/SHA256SUMS is missing."

APK_VERSION="$(apk --version 2>&1)" || fail "Could not read APK version."
case "$APK_VERSION" in
    *3.0.5*) ;;
    *) fail "Expected router APK 3.0.5 family; got: $APK_VERSION" ;;
esac

# APKv3 records installed packages in /lib/apk/db/installed.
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
openlink-portal-1.0-r100.apk
luci-app-openlink-1.0-r96.apk
luci-app-openlink-captive-portal-1.0-r76.apk
"
for name in $PACKAGES; do
    [ -s "$SIGNED_DIR/packages/$name" ] || fail "Missing signed package: $SIGNED_DIR/packages/$name"
done

(
    cd "$SIGNED_DIR"
    sha256sum -c SHA256SUMS
) || fail "Signed bundle SHA-256 manifest failed."

# Normal trust only; use APK's default /etc/apk/keys then /lib/apk/keys.
for name in $PACKAGES; do
    apk verify "$SIGNED_DIR/packages/$name" || fail "Router normal-trust verification failed: $name"
done

WORK="$(mktemp -d /tmp/openlink-apk-solver-preflight.XXXXXX)" ||
    fail "Could not create private temporary work directory."
chmod 700 "$WORK"

metadata_check() {
    package_file="$1"
    expected_name="$2"
    expected_version="$3"
    expected_arch="$4"
    dump_file="$WORK/$package_file.adbdump.txt"

    apk adbdump "$SIGNED_DIR/packages/$package_file" > "$dump_file" 2>&1 ||
        fail "Could not inspect metadata for $package_file."
    grep -Fq "  name: $expected_name" "$dump_file" ||
        fail "Unexpected package name in $package_file."
    grep -Fq "  version: $expected_version" "$dump_file" ||
        fail "Unexpected package version in $package_file."
    grep -Fq "  arch: $expected_arch" "$dump_file" ||
        fail "Unexpected package architecture in $package_file."
}

metadata_check openlink-portal-1.0-r100.apk openlink-portal 1.0-r100 mipsel_24kc
metadata_check luci-app-openlink-1.0-r96.apk luci-app-openlink 1.0-r96 mipsel_24kc
metadata_check luci-app-openlink-captive-portal-1.0-r76.apk luci-app-openlink-captive-portal 1.0-r76 noarch

APK_PRINT_ARCH="$(apk --print-arch 2>&1)" || fail "apk --print-arch failed."
APK_PACKAGE_VERSION="$(apk info -v apk-openssl 2>&1 || true)"
CONFIG_ARCH=""
if [ -r /etc/apk/arch ]; then
    CONFIG_ARCH="$(sed -n '/^[[:space:]]*#/d; /^[[:space:]]*$/d; p' /etc/apk/arch | tr '\n' ' ')"
fi
OPENNDS_VERSION="$(apk info -a opennds 2>&1 || true)"
OVERLAY_FREE="$(df -k /overlay 2>&1 || true)"
TMP_FREE="$(df -k /tmp 2>&1 || true)"
MEMORY="$(awk '/^(MemTotal|MemAvailable|SwapTotal|SwapFree):/ {print}' /proc/meminfo 2>/dev/null || true)"

DB_BEFORE="$(sha256sum "$INSTALLED_DB" | awk '{print $1}')"
WORLD_BEFORE="$(sha256sum /etc/apk/world | awk '{print $1}')"

{
    echo "OpenLink APK normal-trust offline solver preflight"
    echo "Collected: $(date -Iseconds 2>/dev/null || date)"
    echo "APK: $APK_VERSION"
    echo "Installed APK package: $APK_PACKAGE_VERSION"
    echo "apk --print-arch: $APK_PRINT_ARCH"
    if [ -n "$CONFIG_ARCH" ]; then
        echo "/etc/apk/arch: $CONFIG_ARCH"
    else
        echo "/etc/apk/arch: NOT PRESENT"
    fi
    echo "Installed database: $INSTALLED_DB ($DB_LAYOUT)"
    echo "Installed database SHA-256 before: $DB_BEFORE"
    echo "/etc/apk/world SHA-256 before: $WORLD_BEFORE"
    echo
    echo "=== OpenNDS package ==="
    echo "$OPENNDS_VERSION"
    echo
    echo "=== Resource snapshot (read-only) ==="
    echo "$OVERLAY_FREE"
    echo "$TMP_FREE"
    echo "$MEMORY"
    echo
    echo "=== Signature verification ==="
    echo "All three APKs passed apk verify using the router's default trusted key directories."
    echo
    echo "=== Package metadata ==="
    for file in "$WORK"/*.adbdump.txt; do
        echo "--- $(basename "$file") ---"
        grep -E '^  (name|version|arch|size|installed-size|depends):' "$file" || true
    done
} > "$WORK/PREFLIGHT-REPORT.txt"

# /dev/null disables configured repositories; --no-network prevents fetching;
# --no-cache prevents using cached repository packages; --simulate opens the
# installed APK database read-only. Missing dependencies fail safely.
set +e
apk --no-network --no-cache --no-logfile --simulate --repositories-file /dev/null \
    add "$SIGNED_DIR/packages/openlink-portal-1.0-r100.apk" \
        "$SIGNED_DIR/packages/luci-app-openlink-1.0-r96.apk" \
        "$SIGNED_DIR/packages/luci-app-openlink-captive-portal-1.0-r76.apk" \
    > "$WORK/FORWARD-SOLVER-PLAN.txt" 2>&1
solver_status=$?
set -e
cat "$WORK/FORWARD-SOLVER-PLAN.txt"

DB_AFTER="$(sha256sum "$INSTALLED_DB" | awk '{print $1}')"
WORLD_AFTER="$(sha256sum /etc/apk/world | awk '{print $1}')"

{
    echo
    echo "=== Solver result ==="
    if [ "$solver_status" -eq 0 ]; then
        echo "FORWARD_SIMULATION=PASS"
    else
        echo "FORWARD_SIMULATION=FAIL"
        echo "APK returned exit status $solver_status"
    fi
    echo "Installed database SHA-256 after: $DB_AFTER"
    echo "/etc/apk/world SHA-256 after: $WORLD_AFTER"
    [ "$DB_BEFORE" = "$DB_AFTER" ] && echo "Installed database unchanged: yes" || echo "Installed database unchanged: NO"
    [ "$WORLD_BEFORE" = "$WORLD_AFTER" ] && echo "World file unchanged: yes" || echo "World file unchanged: NO"
} >> "$WORK/PREFLIGHT-REPORT.txt"

[ "$DB_BEFORE" = "$DB_AFTER" ] || fail "Installed APK database changed during simulation; investigate."
[ "$WORLD_BEFORE" = "$WORLD_AFTER" ] || fail "APK world file changed during simulation; investigate."
[ "$solver_status" -eq 0 ] || fail "Forward solver simulation failed; do not install."

echo
echo "READ-ONLY PREFLIGHT PASSED."
echo "Reports retained at: $WORK"
echo "No package transaction was applied. No package database or world file was changed."
echo "This tests forward solving only. Identify the actual last-known-good signed package set before rollback simulation."
