#!/bin/sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT HUP INT TERM

mkdir -p "$TMP/bin"
cat > "$TMP/previous.sh" <<'PREVIOUS'
#!/bin/sh
printf 'previous\n' >> "$TEST_LOG"
PREVIOUS
cat > "$TMP/bin/curl" <<'CURL'
#!/bin/sh
printf 'curl\n' >> "$TEST_LOG"
CURL
cat > "$TMP/bin/logger" <<'LOGGER'
#!/bin/sh
:
LOGGER
chmod 0755 "$TMP/previous.sh" "$TMP/bin/curl" "$TMP/bin/logger"
printf '%s\n' "$TMP/previous.sh" > "$TMP/state"

# Redirect the wrapper's private state path only in this isolated test copy.
sed "s#OPENLINK_DHCP_STATE=\"/etc/openlink/dhcp-fingerprint-hook.original\"#OPENLINK_DHCP_STATE=\"$TMP/state\"#" \
    "$ROOT/openlink-portal/files/scripts/openlink-dhcp-script-wrapper" > "$TMP/wrapper"
chmod 0755 "$TMP/wrapper"

stage="normal DHCP event"
stage="normal hook then signal forwarding"
: > "$TMP/log"
(
    PATH="$TMP/bin:$PATH"
    TEST_LOG="$TMP/log"
    DNSMASQ_INTERFACE="br-voucher"
    DNSMASQ_VENDOR_CLASS="vendor-test"
    DNSMASQ_USER_CLASS0="class-test"
    DNSMASQ_REQUESTED_OPTIONS="1,3,6,15"
    export PATH TEST_LOG DNSMASQ_INTERFACE DNSMASQ_VENDOR_CLASS DNSMASQ_USER_CLASS0 DNSMASQ_REQUESTED_OPTIONS

    # dnsmasq invokes its stock wrapper with action/MAC/IP as positional
    # parameters, then sources USER_DHCPSCRIPT. Mimic that parent context:
    # the sourced hook inherits the existing positional parameters.
    set -- add "02:00:00:00:00:01" "192.0.2.10" "test-host"
    . "$TMP/wrapper"
    printf 'parent\n' >> "$TEST_LOG"
)
printf 'previous\ncurl\nparent\n' > "$TMP/expected"
if ! cmp -s "$TMP/expected" "$TMP/log"; then
    echo "DHCP wrapper test failed during: $stage" >&2
    echo "Expected:" >&2
    cat -A "$TMP/expected" >&2
    echo "Actual:" >&2
    cat -A "$TMP/log" >&2
    exit 1
fi

# A previous user hook may call "exit". The OpenLink wrapper must contain that
# exit in its nested shell so the stock dnsmasq parent still continues.
cat > "$TMP/previous-exit.sh" <<'PREVIOUS_EXIT'
#!/bin/sh
printf 'previous-exit\n' >> "$TEST_LOG"
exit 9
PREVIOUS_EXIT
chmod 0755 "$TMP/previous-exit.sh"
printf '%s\n' "$TMP/previous-exit.sh" > "$TMP/state"
stage="legacy hook calling exit"
: > "$TMP/log"
(
    PATH="$TMP/bin:$PATH"
    TEST_LOG="$TMP/log"
    DNSMASQ_INTERFACE="br-voucher"
    DNSMASQ_VENDOR_CLASS="vendor-test"
    DNSMASQ_USER_CLASS0="class-test"
    DNSMASQ_REQUESTED_OPTIONS="1,3,6,15"
    export PATH TEST_LOG DNSMASQ_INTERFACE DNSMASQ_VENDOR_CLASS DNSMASQ_USER_CLASS0 DNSMASQ_REQUESTED_OPTIONS
    set -- add "02:00:00:00:00:01" "192.0.2.10" "test-host"
    . "$TMP/wrapper"
    printf 'parent\n' >> "$TEST_LOG"
)
printf 'previous-exit\ncurl\nparent\n' > "$TMP/expected"
if ! cmp -s "$TMP/expected" "$TMP/log"; then
    echo "DHCP wrapper test failed during: $stage" >&2
    echo "Expected:" >&2
    cat -A "$TMP/expected" >&2
    echo "Actual:" >&2
    cat -A "$TMP/log" >&2
    exit 1
fi

cat > "$TMP/previous-set.sh" <<'PREVIOUS_SET'
#!/bin/sh
printf 'previous-set\n' >> "$TEST_LOG"
set -- changed arguments
set -eu
PREVIOUS_SET
chmod 0755 "$TMP/previous-set.sh"
printf '%s\n' "$TMP/previous-set.sh" > "$TMP/state"
stage="legacy hook changing positional arguments and shell options"
: > "$TMP/log"
(
    PATH="$TMP/bin:$PATH"
    TEST_LOG="$TMP/log"
    DNSMASQ_INTERFACE="br-voucher"
    DNSMASQ_VENDOR_CLASS="vendor-test"
    DNSMASQ_USER_CLASS0="class-test"
    DNSMASQ_REQUESTED_OPTIONS="1,3,6,15"
    export PATH TEST_LOG DNSMASQ_INTERFACE DNSMASQ_VENDOR_CLASS DNSMASQ_USER_CLASS0 DNSMASQ_REQUESTED_OPTIONS
    set -- add "02:00:00:00:00:01" "192.0.2.10" "test-host"
    . "$TMP/wrapper"
    printf 'parent\n' >> "$TEST_LOG"
)
printf 'previous-set\ncurl\nparent\n' > "$TMP/expected"
if ! cmp -s "$TMP/expected" "$TMP/log"; then
    echo "DHCP wrapper test failed during: $stage" >&2
    echo "Expected:" >&2
    cat -A "$TMP/expected" >&2
    echo "Actual:" >&2
    cat -A "$TMP/log" >&2
    exit 1
fi

# Restore the normal test hook for startup replay.
printf '%s\n' "$TMP/previous.sh" > "$TMP/state"
stage="dnsmasq startup replay with missing data"
: > "$TMP/log"
(
    PATH="$TMP/bin:$PATH"
    TEST_LOG="$TMP/log"
    DNSMASQ_INTERFACE=""
    DNSMASQ_DATA_MISSING="1"
    export PATH TEST_LOG DNSMASQ_INTERFACE DNSMASQ_DATA_MISSING

    # Startup replay events flagged as data-missing still chain the old hook,
    # but do not submit incomplete DHCP fingerprints.
    set -- old "02:00:00:00:00:01" "192.0.2.10" "test-host"
    . "$TMP/wrapper"
    printf 'parent\n' >> "$TEST_LOG"
)
printf 'previous\nparent\n' > "$TMP/expected"
cmp "$TMP/expected" "$TMP/log"

echo "dnsmasq sourced-hook chaining and parent continuation tests passed."
