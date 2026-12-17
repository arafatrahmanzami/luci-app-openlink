#!/bin/sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT HUP INT TERM
mkdir -p "$TMP/bin" "$TMP/mock" "$TMP/openlink"
printf '%s\n' 'custom.example.test' > "$TMP/mock/domains"
printf '%s\n' '80' > "$TMP/mock/ports"
printf '%s\n' 'https://pay.example.test:9443/' > "$TMP/broker-url"
printf '%s\n' '{"url":"https://pay.example.test:9443/","site_id":"test-site","site_key_hex":"0000000000000000000000000000000000000000000000000000000000000000"}' > "$TMP/payment-broker.json"
chmod 0600 "$TMP/payment-broker.json"
: > "$TMP/restarts"

cat > "$TMP/bin/uci" <<'UCI'
#!/bin/sh
if [ "${1-}" = "-q" ]; then shift; fi
command="${1-}"
[ "$#" -gt 0 ] && shift || true
case "$command" in
    get)
        case "${1-}" in
            openlink.settings.device_identity_mode) printf 'risk_hybrid\n' ;;
            openlink.settings.identity_google_account_enabled) printf '1\n' ;;
            openlink.settings.identity_facebook_account_enabled) printf '0\n' ;;
            opennds.@opennds[0].walledgarden_fqdn_list) cat "$MOCK_STATE/domains" ;;
            opennds.@opennds[0].walledgarden_port_list) cat "$MOCK_STATE/ports" ;;
            *) exit 1 ;;
        esac
        ;;
    show)
        [ "${1-}" = "opennds" ] || exit 1
        printf "opennds.@opennds[0]='opennds'\n"
        ;;
    add_list)
        entry="${1-}"
        case "$entry" in
            *.walledgarden_fqdn_list=*) printf '%s\n' "${entry##*=}" >> "$MOCK_STATE/domains" ;;
            *.walledgarden_port_list=*) printf '%s\n' "${entry##*=}" >> "$MOCK_STATE/ports" ;;
            *) exit 1 ;;
        esac
        ;;
    del_list)
        entry="${1-}"
        case "$entry" in
            *.walledgarden_fqdn_list=*) file="$MOCK_STATE/domains" ;;
            *.walledgarden_port_list=*) file="$MOCK_STATE/ports" ;;
            *) exit 1 ;;
        esac
        value="${entry##*=}"
        grep -Fvx "$value" "$file" > "$file.tmp" || true
        mv "$file.tmp" "$file"
        ;;
    commit)
        [ "${1-}" = "opennds" ] || exit 1
        ;;
    *)
        exit 1
        ;;
esac
UCI

cat > "$TMP/bin/dnsmasq" <<'DNSMASQ'
#!/bin/sh
printf 'Compile time options: IPv6 nftset\n'
DNSMASQ

cat > "$TMP/bin/jsonfilter" <<'JSONFILTER'
#!/bin/sh
cat "$MOCK_BROKER_URL"
JSONFILTER

cat > "$TMP/bin/opennds" <<'OPENNDS'
#!/bin/sh
[ "${1-}" = "restart" ] || exit 1
printf 'restart\n' >> "$MOCK_RESTARTS"
OPENNDS

chmod 0755 "$TMP/bin/"*
export MOCK_STATE="$TMP/mock"
export MOCK_BROKER_URL="$TMP/broker-url"
export MOCK_RESTARTS="$TMP/restarts"
export OPENLINK_IDENTITY_WG_UCI="$TMP/bin/uci"
export OPENLINK_IDENTITY_WG_DNSMASQ="$TMP/bin/dnsmasq"
export OPENLINK_IDENTITY_WG_JSONFILTER="$TMP/bin/jsonfilter"
export OPENLINK_IDENTITY_WG_OPENNDS_INIT="$TMP/bin/opennds"
export OPENLINK_IDENTITY_WG_BROKER_CONFIG="$TMP/payment-broker.json"
export OPENLINK_IDENTITY_WG_STATE_DIR="$TMP/openlink"

HELPER="$ROOT/openlink-portal/files/scripts/openlink-identity-walledgarden"
sh -n "$HELPER"
sh "$HELPER" enable
[ -f "$TMP/openlink/identity-walledgarden.added" ]
grep -Fxq 'custom.example.test' "$TMP/mock/domains"
grep -Fxq 'accounts.google.com' "$TMP/mock/domains"
grep -Fxq 'pay.example.test' "$TMP/mock/domains"
grep -Fxq '443' "$TMP/mock/ports"
grep -Fxq '9443' "$TMP/mock/ports"
grep -Fxq '80' "$TMP/mock/ports"
grep -Fq 'domain|pay.example.test' "$TMP/openlink/identity-walledgarden.added"
! grep -Fq 'domain|custom.example.test' "$TMP/openlink/identity-walledgarden.added"

# Disable must remove only helper-added entries, preserving the pre-existing
# operator domain and port configuration.
sh "$HELPER" disable
[ ! -e "$TMP/openlink/identity-walledgarden.added" ]
[ "$(cat "$TMP/mock/domains")" = "custom.example.test" ]
[ "$(cat "$TMP/mock/ports")" = "80" ]

# A dnsmasq build without nftset must be rejected without changing UCI or
# restarting OpenNDS.
cat > "$TMP/bin/dnsmasq" <<'DNSMASQ_NO_NFTSET'
#!/bin/sh
printf 'Compile time options: IPv6 no-nftset\n'
DNSMASQ_NO_NFTSET
chmod 0755 "$TMP/bin/dnsmasq"
if sh "$HELPER" enable >/dev/null 2>&1; then
    echo "OAuth walled garden accepted dnsmasq without nftset." >&2
    exit 1
fi
[ ! -e "$TMP/openlink/identity-walledgarden.added" ]
[ "$(cat "$TMP/mock/domains")" = "custom.example.test" ]
[ "$(cat "$TMP/mock/ports")" = "80" ]
[ "$(wc -l < "$TMP/restarts" | tr -d ' ')" = "2" ]

echo "OpenLink OAuth walled-garden helper tests passed."
