#!/bin/sh
# Read-only OpenLink/MIR3 inventory. No config, firewall, service or package changes.
set -eu
umask 077
STAMP=$(date +%Y%m%d-%H%M%S 2>/dev/null || echo unknown)
BASE=/tmp
[ -n "$BASE" ] || BASE=/tmp
WORK="$BASE/openlink-mir3-audit-$STAMP"
ARCHIVE="$WORK.tar.gz"
mkdir -p "$WORK/etc-apk" "$WORK/keyring" "$WORK/uci" "$WORK/firewall" "$WORK/runtime"

redact_cfg() {
    sed -E \
      -e "s/^([^=]*(password|passwd|secret|token|credential|api[_-]?key|private[_-]?key|fas[_-]?key|key|psk)[^=]*)=.*/\\1='[REDACTED]'/ " \
      -e 's/([[:xdigit:]]{2}:){5}[[:xdigit:]]{2}/[MAC]/g'
}
redact_nds() {
    sed -E \
      -e 's/([[:xdigit:]]{2}:){5}[[:xdigit:]]{2}/[MAC]/g' \
      -e 's/([0-9]{1,3}\.){3}[0-9]{1,3}/[IP]/g' \
      -e 's/(Token:).*/\\1 [REDACTED]/'
}

{
    echo "Collected: $(date -Iseconds 2>/dev/null || date)"
    uname -a 2>&1 || true
    [ ! -r /etc/openwrt_release ] || cat /etc/openwrt_release
    [ ! -r /proc/version ] || cat /proc/version
    echo
    echo '=== APK ==='
    apk --version 2>&1 || true
    apk --print-arch 2>&1 || true
    [ ! -r /etc/apk/arch ] || cat /etc/apk/arch
    echo
    echo '=== Relevant package versions ==='
    for pkg in apk-openssl nftables-json kmod-nft-core kmod-nft-bridge opennds openlink-portal luci-app-openlink luci-app-openlink-captive-portal ca-bundle curl jsonfilter; do
        echo "--- $pkg ---"
        apk info -a "$pkg" 2>&1 || true
    done
    echo
    echo '=== Storage / memory ==='
    df -k /overlay /tmp 2>&1 || df -k 2>&1 || true
    awk '/^(MemTotal|MemFree|MemAvailable|Buffers|Cached|SwapTotal|SwapFree):/ {print}' /proc/meminfo 2>/dev/null || true
    cat /proc/loadavg 2>/dev/null || true
    echo
    ls -ln /opt/voucher/voucher_server 2>&1 || true
    du -k /opt/voucher/voucher_server 2>&1 || true
} > "$WORK/summary.txt" 2>&1

# APKv3 installations may keep the installed database under /lib/apk/db.
# Capture both known locations with distinct names; never assume one exists.
if [ -r /etc/apk/db/installed ]; then
    cp -p /etc/apk/db/installed "$WORK/etc-apk/installed"
fi
if [ -r /lib/apk/db/installed ]; then
    mkdir -p "$WORK/lib-apk"
    cp -p /lib/apk/db/installed "$WORK/lib-apk/installed"
fi
[ ! -r /etc/apk/world ] || cp -p /etc/apk/world "$WORK/etc-apk/world"
[ ! -r /etc/apk/arch ] || cp -p /etc/apk/arch "$WORK/etc-apk/arch"

# Keep the two trust directories separately and construct an effective merged
# public-key directory with /etc taking precedence over same-named /lib keys,
# matching APK's documented key lookup order.
mkdir -p "$WORK/keyring/etc-apk" "$WORK/keyring/lib-apk" "$WORK/keyring/effective"
for keydir in /etc/apk/keys /lib/apk/keys; do
    [ -d "$keydir" ] || continue
    case "$keydir" in
        /etc/apk/keys) destination="$WORK/keyring/etc-apk" ;;
        /lib/apk/keys) destination="$WORK/keyring/lib-apk" ;;
    esac
    for key in "$keydir"/*.pub; do
        [ -f "$key" ] || continue
        name=$(basename "$key")
        cp -p "$key" "$destination/$name"
        if [ ! -e "$WORK/keyring/effective/$name" ]; then
            cp -p "$key" "$WORK/keyring/effective/$name"
        fi
    done
done
if command -v sha256sum >/dev/null 2>&1; then
    (cd "$WORK/keyring" && find . -type f -name '*.pub' -exec sha256sum '{}' \; | sort) \
        > "$WORK/keyring/PUBLIC-KEY-SHA256SUMS.txt"
fi

for package in openlink opennds firewall; do
    if command -v uci >/dev/null 2>&1; then
        uci -q show "$package" 2>&1 | redact_cfg > "$WORK/uci/$package.txt" || true
    else
        echo 'uci not installed' > "$WORK/uci/$package.txt"
    fi
done
if command -v uci >/dev/null 2>&1; then
    uci -q show network 2>&1 | grep -E 'br-voucher|br-lan|voucher|guest|lan|wan' | redact_cfg > "$WORK/uci/network-relevant.txt" || true
fi

# Inventory only already-staged OpenLink APK files from narrow expected locations.
# This is read-only: never extract, copy, remove or modify any package file.
STAGED_LIST="$WORK/runtime/.staged-openlink-apks.tmp"
: > "$STAGED_LIST"
CACHE_SEARCH_ROOT=/etc/apk/cache
if command -v readlink >/dev/null 2>&1; then
    resolved_cache_root=$(readlink -f /etc/apk/cache 2>/dev/null || true)
    [ -z "$resolved_cache_root" ] || CACHE_SEARCH_ROOT="$resolved_cache_root"
fi
for search_root in /tmp "$CACHE_SEARCH_ROOT"; do
    [ -d "$search_root" ] || continue
    find "$search_root" -type f \( \
        -name 'openlink-portal-*.apk' -o \
        -name 'luci-app-openlink-*.apk' -o \
        -name 'luci-app-openlink-captive-portal-*.apk' \
        \) -print 2>/dev/null >> "$STAGED_LIST" || true
done
{
    echo "Collected: $(date -Iseconds 2>/dev/null || date)"
    echo "APK cache search path: $CACHE_SEARCH_ROOT"
    if [ ! -s "$STAGED_LIST" ]; then
        echo "No matching OpenLink APK files found in /tmp or /etc/apk/cache."
    else
        while IFS= read -r package_file; do
            [ -f "$package_file" ] || continue
            echo
            echo "--- $package_file ---"
            ls -ln "$package_file" 2>&1 || true
            sha256sum "$package_file" 2>&1 || true
            if command -v apk >/dev/null 2>&1; then
                if apk verify "$package_file" > "$WORK/runtime/.staged-apk-verify.tmp" 2>&1; then
                    echo "normal_trust_verify=PASS"
                else
                    echo "normal_trust_verify=FAIL_OR_UNSIGNED"
                fi
                cat "$WORK/runtime/.staged-apk-verify.tmp"
                if apk adbdump "$package_file" > "$WORK/runtime/.staged-apk-adbdump.tmp" 2>&1; then
                    grep -E '^  (name|version|arch|size|installed-size|depends|hashes):' \
                        "$WORK/runtime/.staged-apk-adbdump.tmp" || true
                else
                    echo "package_metadata=UNREADABLE"
                fi
            fi
        done < "$STAGED_LIST"
    fi
} > "$WORK/runtime/staged-openlink-apk-inventory.txt" 2>&1
rm -f "$STAGED_LIST" "$WORK/runtime/.staged-apk-verify.tmp" "$WORK/runtime/.staged-apk-adbdump.tmp"

if command -v fw4 >/dev/null 2>&1; then
    fw4 print 2>&1 | redact_cfg > "$WORK/firewall/fw4-print.txt" || true
else
    echo 'fw4 not installed' > "$WORK/firewall/fw4-print.txt"
fi
if command -v nft >/dev/null 2>&1; then
    nft -a list ruleset 2>&1 | sed -E 's/([[:xdigit:]]{2}:){5}[[:xdigit:]]{2}/[MAC]/g' > "$WORK/firewall/nft-ruleset.txt" || true
else
    echo 'nft not installed' > "$WORK/firewall/nft-ruleset.txt"
fi
if command -v bridge >/dev/null 2>&1; then bridge link show > "$WORK/firewall/bridge-links.txt" 2>&1 || true; fi
if command -v ip >/dev/null 2>&1; then
    ip -d link show 2>&1 | sed -E 's/([[:xdigit:]]{2}:){5}[[:xdigit:]]{2}/[MAC]/g' > "$WORK/firewall/ip-link.txt" || true
    ip -4 addr show dev br-voucher > "$WORK/firewall/br-voucher-address.txt" 2>&1 || true
fi

# Aggregate only. Raw ndsctl JSON contains MAC/IP/session tokens and is deleted.
if command -v ndsctl >/dev/null 2>&1; then
    RAW="$WORK/runtime/.ndsctl-json.tmp"
    if ndsctl json > "$RAW" 2>&1; then
        TOTAL=$(sed -n 's/.*"client_list_length":"\([0-9][0-9]*\)".*/\1/p' "$RAW" | head -n 1)
        AUTH=$(grep -c '"state":"Authenticated"' "$RAW" 2>/dev/null || true)
        PREAUTH=$(grep -c '"state":"Preauthenticated"' "$RAW" 2>/dev/null || true)
        BLOCKED=$(grep -c '"state":"AuthBlocked"' "$RAW" 2>/dev/null || true)
        TRUSTED=$(sed -n 's/.*"trusted_list_length":"\([0-9][0-9]*\)".*/\1/p' "$RAW" | head -n 1)
        [ -n "$TOTAL" ] || TOTAL=unknown
        [ -n "$AUTH" ] || AUTH=0
        [ -n "$PREAUTH" ] || PREAUTH=0
        [ -n "$BLOCKED" ] || BLOCKED=0
        [ -n "$TRUSTED" ] || TRUSTED=unknown
        {
            echo "Captured: $(date -Iseconds 2>/dev/null || date)"
            echo "client_list_length=$TOTAL"
            echo "authenticated=$AUTH"
            echo "preauthenticated=$PREAUTH"
            echo "authblocked=$BLOCKED"
            echo "trusted_list_length=$TRUSTED"
            echo 'Raw ndsctl JSON intentionally discarded.'
        } > "$WORK/runtime/ndsctl-client-counts.txt"
    else
        echo 'ndsctl json failed' > "$WORK/runtime/ndsctl-client-counts.txt"
    fi
    rm -f "$RAW"
    ndsctl status 2>&1 | redact_nds > "$WORK/runtime/ndsctl-status.txt" || true
else
    echo 'ndsctl not installed' > "$WORK/runtime/ndsctl-client-counts.txt"
    echo 'ndsctl not installed' > "$WORK/runtime/ndsctl-status.txt"
fi

if command -v ps >/dev/null 2>&1; then
    ps w 2>/dev/null | grep -E '[v]oucher_server|[o]pennds|[d]nsmasq|[f]w4|[n]ft|[u]httpd|[r]pcd|[h]ostapd' > "$WORK/runtime/processes.txt" || true
fi
if command -v top >/dev/null 2>&1; then top -b -n 1 2>&1 | head -n 24 > "$WORK/runtime/top.txt" || true; fi
if command -v sha256sum >/dev/null 2>&1; then
    (cd "$WORK" && find . -type f -exec sha256sum '{}' \; | sort) > "$WORK/SHA256SUMS"
fi
cat > "$WORK/README.txt" <<'NOTE'
Read-only OpenLink/MIR3 diagnostic snapshot.
Includes both possible APK installed-database locations, world/arch, public keys
from /etc/apk/keys and /lib/apk/keys plus an effective merged keyring, selected
redacted UCI, fw4/nftables, sanitized OpenNDS status, aggregate ndsctl state
counts, and process/resource data.
Raw ndsctl JSON is not retained. Archive mode is 0600. It may contain LAN/WAN
addresses and router topology; review before sharing. No Wi-Fi config, provider
credentials, private keys, logs, voucher codes or raw client MAC/IP/token lists.
NOTE

tar -czf "$ARCHIVE" -C "$BASE" "openlink-mir3-audit-$STAMP"
chmod 600 "$ARCHIVE"
echo "Audit archive: $ARCHIVE"
echo "Bytes: $(wc -c < "$ARCHIVE" | tr -d ' ')"
if command -v sha256sum >/dev/null 2>&1; then sha256sum "$ARCHIVE"; fi
rm -rf "$WORK"
