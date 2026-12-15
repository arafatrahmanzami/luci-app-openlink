#!/bin/sh
# Passive Free Trial Save latency / CPU observer. No configuration changes.
set -eu
umask 077
MAX_SECONDS="$1"
[ -n "$MAX_SECONDS" ] || MAX_SECONDS=600
case "$MAX_SECONDS" in ''|*[!0-9]*) echo 'Usage: mir3-trial-save-observer.sh [max-seconds 30..1800]' >&2; exit 2 ;; esac
[ "$MAX_SECONDS" -ge 30 ] && [ "$MAX_SECONDS" -le 1800 ] || { echo 'max-seconds must be 30..1800' >&2; exit 2; }
STAMP=$(date +%Y%m%d-%H%M%S 2>/dev/null || echo unknown)
BASE="$TMPDIR"
[ -n "$BASE" ] || BASE=/tmp
WORK="$BASE/openlink-trial-save-$STAMP"
mkdir -p "$WORK"
chmod 700 "$WORK"

safe_nds_status() {
    if command -v ndsctl >/dev/null 2>&1; then
        ndsctl status 2>&1 | sed -E \
          -e 's/([[:xdigit:]]{2}:){5}[[:xdigit:]]{2}/[MAC]/g' \
          -e 's/([0-9]{1,3}\.){3}[0-9]{1,3}/[IP]/g' \
          -e 's/(Token:).*/\1 [REDACTED]/'
    else
        echo 'ndsctl not installed'
    fi
}
sample_once() {
    echo "===== $(date -Iseconds 2>/dev/null || date) ====="
    echo "loadavg: $(cat /proc/loadavg 2>/dev/null || echo unavailable)"
    awk '/^(MemFree|MemAvailable|Buffers|Cached|SwapFree):/ {print}' /proc/meminfo 2>/dev/null || true
    if command -v ps >/dev/null 2>&1; then
        ps w 2>/dev/null | grep -E '[v]oucher_server|[o]pennds|[d]nsmasq|[f]w4|[n]ft|[u]httpd|[r]pcd' || true
    fi
}

safe_nds_status > "$WORK/ndsctl-before.txt"
sample_once > "$WORK/resources-before.txt"
cat <<PROMPT
Passive observation only; no router configuration will be changed.
Press ENTER here immediately before clicking Save once in LuCI.
When LuCI reports completion or failure, return and press ENTER again.
The process sampler stops after $MAX_SECONDS seconds even if the Save is slower.
PROMPT
read -r _
START=$(date +%s)
echo "save_start_epoch=$START" > "$WORK/timing.txt"
echo "save_start_time=$(date -Iseconds 2>/dev/null || date)" >> "$WORK/timing.txt"

(
    ELAPSED=0
    while [ "$ELAPSED" -lt "$MAX_SECONDS" ]; do
        sample_once
        sleep 3
        ELAPSED=$((ELAPSED + 3))
    done
    echo '[sample cap reached]'
) > "$WORK/resource-samples.txt" 2>&1 &
SAMPLER=$!
trap 'kill "$SAMPLER" 2>/dev/null || true; wait "$SAMPLER" 2>/dev/null || true' EXIT HUP INT TERM
read -r _
END=$(date +%s)
kill "$SAMPLER" 2>/dev/null || true
wait "$SAMPLER" 2>/dev/null || true
trap - EXIT HUP INT TERM

echo "save_end_epoch=$END" >> "$WORK/timing.txt"
echo "save_end_time=$(date -Iseconds 2>/dev/null || date)" >> "$WORK/timing.txt"
echo "measured_elapsed_seconds=$((END - START))" >> "$WORK/timing.txt"
safe_nds_status > "$WORK/ndsctl-after.txt"
sample_once > "$WORK/resources-after.txt"
cat > "$WORK/README.txt" <<'NOTE'
Save timing is from first ENTER before clicking Save to second ENTER after the
LuCI Save result; it includes the terminal return/keypress delay. Resource samples
are passive and occur about every three seconds. Record exact browser timings too.
For expiry/re-prompt, separately record configured duration, successful test-client
authorization time, expected expiry, authenticated state after expiry, and whether
the captive portal re-prompts. This script never deauthenticates clients.
Review before sharing. No raw ndsctl JSON, voucher codes, FAS tokens or client
MAC/IP lists are included.
NOTE
ARCHIVE="$WORK.tar.gz"
tar -czf "$ARCHIVE" -C "$BASE" "openlink-trial-save-$STAMP"
chmod 600 "$ARCHIVE"
echo "Observation archive: $ARCHIVE"
echo "Measured Save elapsed seconds: $((END - START))"
if command -v sha256sum >/dev/null 2>&1; then sha256sum "$ARCHIVE"; fi
rm -rf "$WORK"
