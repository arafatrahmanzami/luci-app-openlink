#!/usr/bin/env bash
# Sign the exact experimental OpenLink r100/r96/r76 APKs on the maintainer host.
# The private key is read in place and is never copied into the output.
# This script never installs packages or contacts the router.
set -Eeuo pipefail
umask 077

fail() {
    printf 'ERROR: %s\n' "$*" >&2
    exit 1
}

: "${APK_BIN:?Set APK_BIN to the X-WRT APK 3.0.5 host executable}"
: "${SOURCE_ROOT:?Set SOURCE_ROOT to the unpacked experimental bundle root}"
: "${SIGNING_KEY:?Set SIGNING_KEY to the existing firmware-trusted private key}"
: "${ROUTER_KEYS_DIR:?Set ROUTER_KEYS_DIR to keyring/effective from a fresh router audit}"
: "${OUTPUT_DIR:?Set OUTPUT_DIR to a new destination for signed APK copies}"

for variable in APK_BIN SOURCE_ROOT SIGNING_KEY ROUTER_KEYS_DIR OUTPUT_DIR; do
    value="${!variable}"
    [[ "$value" = /* ]] || fail "$variable must be an absolute path."
done

[[ -x "$APK_BIN" ]] || fail "APK_BIN is not executable."
[[ -f "$SIGNING_KEY" && ! -L "$SIGNING_KEY" ]] || fail "SIGNING_KEY must be a regular, non-symlink file."
[[ -d "$ROUTER_KEYS_DIR" ]] || fail "ROUTER_KEYS_DIR does not exist."
[[ -d "$SOURCE_ROOT/packages" && -s "$SOURCE_ROOT/SHA256SUMS" ]] || fail "SOURCE_ROOT is not the expected extracted bundle."
[[ ! -e "$OUTPUT_DIR" ]] || fail "OUTPUT_DIR already exists; refusing to overwrite it."

key_mode="$(stat -c '%a' "$SIGNING_KEY")"
if (( (8#$key_mode & 077) != 0 )); then
    fail "SIGNING_KEY is accessible to group or other users; make its permissions 0600 or 0400 first."
fi

shopt -s nullglob
trusted_keys=( "$ROUTER_KEYS_DIR"/*.pub )
shopt -u nullglob
(( ${#trusted_keys[@]} > 0 )) || fail "No .pub files found in ROUTER_KEYS_DIR."

apk_version="$("$APK_BIN" --version 2>&1)" || fail "Could not run APK_BIN --version."
[[ "$apk_version" == *"3.0.5"* ]] || fail "Expected X-WRT APK 3.0.5-r4 host tool; got: $apk_version"

# The downloaded build bundle must match its manifest before any signature
# operation. This validates the unsigned inputs, not their trust.
(
    cd "$SOURCE_ROOT"
    sha256sum -c SHA256SUMS
) || fail "Source bundle SHA-256 manifest failed."

package_names=(
    "openlink-portal-1.0-r100.apk"
    "luci-app-openlink-1.0-r96.apk"
    "luci-app-openlink-captive-portal-1.0-r76.apk"
)
expected_names=(
    "openlink-portal"
    "luci-app-openlink"
    "luci-app-openlink-captive-portal"
)
expected_versions=(
    "1.0-r100"
    "1.0-r96"
    "1.0-r76"
)
expected_arches=(
    "mipsel_24kc"
    "mipsel_24kc"
    "noarch"
)

for i in "${!package_names[@]}"; do
    source_file="$SOURCE_ROOT/packages/${package_names[$i]}"
    [[ -f "$source_file" && ! -L "$source_file" ]] || fail "Missing or unsafe input package: ${package_names[$i]}"
done

output_parent="$(dirname "$OUTPUT_DIR")"
mkdir -p "$output_parent"
work="$(mktemp -d "$OUTPUT_DIR.tmp.XXXXXX")"
chmod 700 "$work"
cleanup() {
    status=$?
    trap - EXIT HUP INT TERM
    if [[ -n "${work:-}" && -d "$work" ]]; then
        rm -rf -- "$work"
    fi
    exit "$status"
}
trap cleanup EXIT HUP INT TERM
mkdir -m 700 "$work/packages" "$work/reports"

{
    printf 'Tool: %s\n' "$apk_version"
    printf 'Source bundle: verified SHA256SUMS before signing\n'
    printf 'Trust basis: effective public keys captured from /etc/apk/keys and /lib/apk/keys\n'
    printf 'Signing key material: not copied to this output\n'
    printf 'Signing operation: apk --allow-untrusted --sign-key KEY adbsign FILE\n'
    printf 'Verification operation: apk --keys-dir TRUSTED_KEYS verify FILE (without --allow-untrusted)\n'
} > "$work/REPORT.txt"

for i in "${!package_names[@]}"; do
    name="${package_names[$i]}"
    expected_name="${expected_names[$i]}"
    expected_version="${expected_versions[$i]}"
    expected_arch="${expected_arches[$i]}"
    source_file="$SOURCE_ROOT/packages/$name"
    signed_file="$work/packages/$name"
    metadata_file="$work/reports/$name.adbdump.txt"
    sign_log="$work/reports/$name.sign.log"
    verify_log="$work/reports/$name.verify.log"

    cp -- "$source_file" "$signed_file"
    before="$(sha256sum "$signed_file" | awk '{print $1}')"

    # The source packages are intentionally unsigned. --allow-untrusted is
    # confined to this one operation on our own just-built package copies.
    # Never use it for verification or on the router.
    "$APK_BIN" --allow-untrusted --sign-key "$SIGNING_KEY" adbsign "$signed_file" \
        > "$sign_log" 2>&1 || {
            cat "$sign_log" >&2
            fail "APK signing command failed for $name."
        }

    after="$(sha256sum "$signed_file" | awk '{print $1}')"
    [[ "$before" != "$after" ]] || {
        cat "$sign_log" >&2
        fail "Signing did not change $name; refusing to trust the command exit status."
    }

    # This normal-trust verification against the router's public keyring is
    # authoritative. No untrusted override is permitted here.
    "$APK_BIN" --keys-dir "$ROUTER_KEYS_DIR" verify "$signed_file" \
        > "$verify_log" 2>&1 || {
            cat "$verify_log" >&2
            fail "$name did not verify against the captured router keyring."
        }

    "$APK_BIN" adbdump "$signed_file" > "$metadata_file" 2>&1 || {
        cat "$metadata_file" >&2
        fail "Could not read signed package metadata for $name."
    }
    grep -Fq "  name: $expected_name" "$metadata_file" || fail "Unexpected package name in signed $name."
    grep -Fq "  version: $expected_version" "$metadata_file" || fail "Unexpected package version in signed $name."
    grep -Fq "  arch: $expected_arch" "$metadata_file" || fail "Unexpected package architecture in signed $name."
    grep -Fq "  hashes:" "$metadata_file" || fail "Package metadata is incomplete for $name."

    printf '%s\n' "$name: signed-file SHA-256 $after; normal-trust verification passed" \
        >> "$work/REPORT.txt"
done

(
    cd "$work"
    find packages reports -type f -print0 | LC_ALL=C sort -z | xargs -0 -r sha256sum > SHA256SUMS
    sha256sum -c SHA256SUMS
)

chmod 600 "$work"/packages/*.apk "$work"/SHA256SUMS "$work"/REPORT.txt
chmod 700 "$work/packages" "$work/reports"
mv -- "$work" "$OUTPUT_DIR"
work=""
trap - EXIT HUP INT TERM

printf 'Signed package copies created: %s\n' "$OUTPUT_DIR"
printf 'No package was installed. Keep the private signing key outside this directory.\n'
