#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(cd -- "$(dirname -- "$0")/.." && pwd)"
SIGNER="$ROOT/scripts/sign-openlink-apks.sh"
TMP="$(mktemp -d "${TMPDIR:-/tmp}/openlink-sign-test.XXXXXX")"
trap 'rm -rf -- "$TMP"' EXIT HUP INT TERM

mkdir -p "$TMP/input/packages" "$TMP/trust"
printf 'test router public key\n' > "$TMP/trust/router.pub"
printf 'mock private key\n' > "$TMP/private.key"
chmod 600 "$TMP/private.key"

cat > "$TMP/mock-apk" <<'MOCK_APK'
#!/bin/sh
set -eu
if [ "$1" = "--version" ]; then
    echo "apk-tools 3.0.5, compiled for x86_64"
    exit 0
fi
case "$1" in
    --allow-untrusted)
        shift
        [ "$1" = "--sign-key" ] || exit 91
        shift
        key="$1"
        [ -s "$key" ] || exit 92
        shift
        [ "$1" = "adbsign" ] || exit 93
        shift
        file="$1"
        printf '\nMOCK-SIGNED-BY-TEST-KEY\n' >> "$file"
        echo "mock signing step completed"
        ;;
    --keys-dir)
        shift
        keydir="$1"
        shift
        [ "$1" = "verify" ] || exit 94
        shift
        file="$1"
        [ -s "$keydir/router.pub" ] || exit 95
        grep -q 'MOCK-SIGNED-BY-TEST-KEY' "$file" || exit 96
        [ "${MOCK_REJECT_VERIFY:-0}" = "0" ] || exit 97
        echo "mock trust verification passed"
        ;;
    adbdump)
        file="$2"
        cat "$file"
        ;;
    *)
        echo "unexpected mock apk invocation: $*" >&2
        exit 98
        ;;
esac
MOCK_APK
chmod 700 "$TMP/mock-apk"

make_package() {
    local filename="$1" name="$2" version="$3" arch="$4"
    {
        printf '  name: %s\n' "$name"
        printf '  version: %s\n' "$version"
        printf '  arch: %s\n' "$arch"
        printf '  hashes: mock\n'
    } > "$TMP/input/packages/$filename"
}
make_package openlink-portal-1.0-r100.apk openlink-portal 1.0-r100 mipsel_24kc
make_package luci-app-openlink-1.0-r96.apk luci-app-openlink 1.0-r96 mipsel_24kc
make_package luci-app-openlink-captive-portal-1.0-r76.apk luci-app-openlink-captive-portal 1.0-r76 noarch
(cd "$TMP/input" && sha256sum packages/*.apk > SHA256SUMS)

APK_BIN="$TMP/mock-apk" \
SOURCE_ROOT="$TMP/input" \
SIGNING_KEY="$TMP/private.key" \
ROUTER_KEYS_DIR="$TMP/trust" \
OUTPUT_DIR="$TMP/signed-ok" \
bash "$SIGNER"

[ -s "$TMP/signed-ok/SHA256SUMS" ]
[ "$(find "$TMP/signed-ok/packages" -maxdepth 1 -type f -name '*.apk' | wc -l)" -eq 3 ]
grep -q 'normal-trust verification passed' "$TMP/signed-ok/REPORT.txt"
if grep -R -Fq 'mock private key' "$TMP/signed-ok"; then
    echo "private key material was copied into signer output" >&2
    exit 1
fi

set +e
MOCK_REJECT_VERIFY=1 \
APK_BIN="$TMP/mock-apk" \
SOURCE_ROOT="$TMP/input" \
SIGNING_KEY="$TMP/private.key" \
ROUTER_KEYS_DIR="$TMP/trust" \
OUTPUT_DIR="$TMP/signed-rejected" \
bash "$SIGNER" > "$TMP/rejected.out" 2>&1
status=$?
set -e
[ "$status" -ne 0 ] || {
    echo "signer accepted a package that failed trusted verification" >&2
    exit 1
}
[ ! -e "$TMP/signed-rejected" ] || {
    echo "signer published output after trusted verification failed" >&2
    exit 1
}
if compgen -G "$TMP/signed-rejected.tmp.*" > /dev/null; then
    echo "signer left temporary files after failure" >&2
    exit 1
fi

echo "OpenLink local signer mock tests passed (cryptographic verification is exercised only on the real maintainer host)."
