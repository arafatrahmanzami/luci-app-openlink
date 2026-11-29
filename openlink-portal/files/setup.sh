#!/bin/sh
# OpenLink setup for OpenNDS 11.0.0.
# OpenNDS owns captive-portal firewalling and its FAS key.

set -eu

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
RELEASE_ROOT="$(dirname "$SCRIPT_DIR")"

die() {
	echo "ERROR: $*" >&2
	exit 1
}

[ "$(id -u)" = "0" ] || die "Run this installer as root."

# Locate the release archive layout.
if [ -f "$RELEASE_ROOT/opt/voucher/voucher_server" ]; then
	BIN_SRC="$RELEASE_ROOT/opt/voucher/voucher_server"
	WEB_SRC="$RELEASE_ROOT/www/voucher"
elif [ -f "$RELEASE_ROOT/voucher_server" ]; then
	BIN_SRC="$RELEASE_ROOT/voucher_server"
	WEB_SRC="$RELEASE_ROOT/frontend"
else
	die "Cannot locate voucher_server in $RELEASE_ROOT"
fi

[ -x /etc/init.d/opennds ] || die "OpenNDS is not installed. Install the OpenLink package with its opennds dependency first."
[ -f /etc/config/opennds ] || die "/etc/config/opennds is missing."
[ -x /etc/init.d/voucher ] || die "The packaged /etc/init.d/voucher service is missing."
[ -d "$WEB_SRC" ] || die "Cannot locate the OpenLink web frontend at $WEB_SRC."

CALLBACK_SRC=""
for candidate in \
	"$RELEASE_ROOT/opt/voucher/custombinauth.sh" \
	"$SCRIPT_DIR/scripts/custombinauth.sh" \
	"$SCRIPT_DIR/custombinauth.sh"; do
	if [ -f "$candidate" ]; then
		CALLBACK_SRC="$candidate"
		break
	fi
done
[ -n "$CALLBACK_SRC" ] || die "Cannot locate custombinauth.sh."

command -v uci >/dev/null 2>&1 || die "uci is not available."
command -v ip >/dev/null 2>&1 || die "ip is not available."

echo "=================================================="
echo "       OpenLink / OpenNDS Setup Wizard"
echo "=================================================="

DEFAULT_INTERFACE="$(uci -q get network.lan.device 2>/dev/null || true)"
[ -n "$DEFAULT_INTERFACE" ] || \
	DEFAULT_INTERFACE="$(uci -q get network.lan.ifname 2>/dev/null || true)"
[ -n "$DEFAULT_INTERFACE" ] || DEFAULT_INTERFACE="br-lan"

echo "Available interfaces:"
ip -o link show | awk -F': ' '{print " - " $2}'

printf "Enter OpenNDS gateway interface [%s]: " "$DEFAULT_INTERFACE"
IFS= read -r USER_INTERFACE || USER_INTERFACE=""
INTERFACE="${USER_INTERFACE:-$DEFAULT_INTERFACE}"

ip link show dev "$INTERFACE" >/dev/null 2>&1 || \
	die "Interface $INTERFACE does not exist."

DEFAULT_IP="$(
	ip -o -4 addr show dev "$INTERFACE" 2>/dev/null |
		awk '{sub(/\/.*/, "", $4); print $4; exit}'
)"
[ -n "$DEFAULT_IP" ] || \
	die "Interface $INTERFACE has no IPv4 address. OpenNDS requires an IPv4 gateway interface."

# Find the logical OpenWrt network section associated with the selected device.
NET_NAME="$(
	uci -q show network 2>/dev/null |
		grep -F "device='$INTERFACE'" |
		head -n 1 |
		cut -d. -f2 |
		cut -d= -f1
)"

if [ -z "$NET_NAME" ]; then
	NET_NAME="$(
		uci -q show network 2>/dev/null |
			grep -F "ifname='$INTERFACE'" |
			head -n 1 |
			cut -d. -f2 |
			cut -d= -f1
	)"
fi

if [ -z "$NET_NAME" ]; then
	printf "Enter the logical network section for %s (for example lan): " "$INTERFACE"
	IFS= read -r NET_NAME || NET_NAME=""
	[ -n "$NET_NAME" ] || die "A logical network section is required."
fi

uci -q get "network.$NET_NAME" >/dev/null 2>&1 || \
	die "network.$NET_NAME does not exist."

is_uint() {
	case "$1" in
		""|*[!0-9]*) return 1 ;;
		*) return 0 ;;
	esac
}

echo
echo "--- OpenNDS timeout and client settings ---"

printf "Authenticated idle timeout in minutes [120]: "
IFS= read -r IDLE_TIMEOUT || IDLE_TIMEOUT=""
IDLE_TIMEOUT="${IDLE_TIMEOUT:-120}"

printf "Forced session timeout in minutes [1440, 0 = unlimited]: "
IFS= read -r FORCE_TIMEOUT || FORCE_TIMEOUT=""
FORCE_TIMEOUT="${FORCE_TIMEOUT:-1440}"

printf "Pre-authentication idle timeout in minutes [30]: "
IFS= read -r PREAUTH_TIMEOUT || PREAUTH_TIMEOUT=""
PREAUTH_TIMEOUT="${PREAUTH_TIMEOUT:-30}"

printf "Maximum concurrent clients [250]: "
IFS= read -r MAXCLIENTS || MAXCLIENTS=""
MAXCLIENTS="${MAXCLIENTS:-250}"

printf "OpenNDS timeout/quota check interval in seconds [15]: "
IFS= read -r CHECK_INTERVAL || CHECK_INTERVAL=""
CHECK_INTERVAL="${CHECK_INTERVAL:-15}"

is_uint "$IDLE_TIMEOUT" || die "Invalid authenticated idle timeout."
is_uint "$FORCE_TIMEOUT" || die "Invalid session timeout."
is_uint "$PREAUTH_TIMEOUT" || die "Invalid pre-authentication timeout."
is_uint "$MAXCLIENTS" || die "Invalid maximum client count."
is_uint "$CHECK_INTERVAL" || die "Invalid check interval."

[ "$IDLE_TIMEOUT" -gt 0 ] || die "Authenticated idle timeout must be greater than zero."
[ "$PREAUTH_TIMEOUT" -gt 0 ] || die "Pre-authentication timeout must be greater than zero."
[ "$MAXCLIENTS" -gt 0 ] || die "Maximum clients must be greater than zero."
[ "$CHECK_INTERVAL" -gt 0 ] || die "Check interval must be greater than zero."

printf "DHCP lease time for %s [12h]: " "$NET_NAME"
IFS= read -r LEASETIME || LEASETIME=""
LEASETIME="${LEASETIME:-12h}"

printf "Disable IPv6 on this portal network? (y/n) [y]: "
IFS= read -r DISABLE_IPV6 || DISABLE_IPV6=""
DISABLE_IPV6="${DISABLE_IPV6:-y}"

case "$DISABLE_IPV6" in
	y|Y|n|N) ;;
	*) die "Enter y or n for the IPv6 setting." ;;
esac

echo
echo "Configuration:"
echo " Gateway interface       : $INTERFACE"
echo " Gateway IPv4            : $DEFAULT_IP"
echo " Network section         : $NET_NAME"
echo " Authenticated idle      : $IDLE_TIMEOUT minutes"
echo " Session timeout         : $FORCE_TIMEOUT minutes"
echo " Pre-authentication idle : $PREAUTH_TIMEOUT minutes"
echo " Maximum clients         : $MAXCLIENTS"
echo " Check interval          : $CHECK_INTERVAL seconds"
echo " DHCP lease              : $LEASETIME"
echo " Disable IPv6            : $DISABLE_IPV6"
echo " FAS endpoint            : http://$DEFAULT_IP:7891/portal"
echo

# Prepare directories and replace only the packaged application files.
mkdir -p /www/voucher /opt/voucher /data
chmod 755 /data

echo "Stopping the OpenLink voucher service..."
/etc/init.d/voucher stop 2>/dev/null || true
killall voucher_server 2>/dev/null || true

echo "Installing OpenLink application files..."
cp "$BIN_SRC" /opt/voucher/voucher_server
chmod 755 /opt/voucher/voucher_server

cp -R "$WEB_SRC"/. /www/voucher/
cp "$CALLBACK_SRC" /opt/voucher/custombinauth.sh
chmod 755 /opt/voucher/custombinauth.sh

# Locate the actual OpenNDS 11.0.0 UCI section.
SECTION="$(
	uci -q show opennds 2>/dev/null |
		sed -n 's/^opennds\.\([^.=]*\)=opennds$/\1/p' |
		head -n 1
)"
[ -n "$SECTION" ] || die "Could not locate the OpenNDS UCI section."

echo "Configuring OpenNDS local FAS..."

uci set "opennds.$SECTION.gatewayinterface=$INTERFACE"
uci set "opennds.$SECTION.login_option_enabled=0"
uci set "opennds.$SECTION.fasport=7891"
uci set "opennds.$SECTION.faspath=/portal"
uci set "opennds.$SECTION.fas_secure_enabled=1"
uci set "opennds.$SECTION.fwhook_enabled=1"
uci set "opennds.$SECTION.custombinauth=/opt/voucher/custombinauth.sh"

uci set "opennds.$SECTION.maxclients=$MAXCLIENTS"
uci set "opennds.$SECTION.preauthidletimeout=$PREAUTH_TIMEOUT"
uci set "opennds.$SECTION.authidletimeout=$IDLE_TIMEOUT"
uci set "opennds.$SECTION.sessiontimeout=$FORCE_TIMEOUT"
uci set "opennds.$SECTION.checkinterval=$CHECK_INTERVAL"

# Bind local FAS to the gateway address. This preserves fasport 7891
# in OpenNDS 11.0.0 instead of allowing fallback to gatewayport 2050.
uci set "opennds.$SECTION.fasremoteip=$DEFAULT_IP"
uci set "opennds.$SECTION.fasremotefqdn=disabled"

# Never set, replace, generate, or print faskey.

# Permit unauthenticated clients to reach the local Go FAS on TCP 7891.
if ! uci -q show "opennds.$SECTION.users_to_router" 2>/dev/null |
	grep -Fq "'allow tcp port 7891'"; then
	uci add_list "opennds.$SECTION.users_to_router=allow tcp port 7891"
fi

# Ensure OpenNDS can restore its firewall integration after fw4 reloads.
uci set firewall.opennds=include
uci set firewall.opennds.type=script
uci set firewall.opennds.path=/usr/lib/opennds/restart.sh

# The nft quota engine matches the selected ingress device.
uci -q get openlink.settings >/dev/null 2>&1 || \
	uci set openlink.settings=settings
uci set "openlink.settings.interface=$INTERFACE"

# Preserve the previous optional DHCP and IPv6 setup controls.
if uci -q get "dhcp.$NET_NAME" >/dev/null 2>&1; then
	uci set "dhcp.$NET_NAME.leasetime=$LEASETIME"
	if [ "$DISABLE_IPV6" = "y" ] || [ "$DISABLE_IPV6" = "Y" ]; then
		uci set "network.$NET_NAME.ipv6=0"
		uci set "dhcp.$NET_NAME.ra=disabled"
		uci set "dhcp.$NET_NAME.dhcpv6=disabled"
		uci set "dhcp.$NET_NAME.ndp=disabled"
	fi
	uci commit dhcp
	uci commit network
else
	echo "WARNING: dhcp.$NET_NAME was not found; DHCP and IPv6 settings were not changed."
fi

uci commit opennds
uci commit openlink
uci commit firewall

# Remove the previous NoDogSplash service from active startup, if installed.
# Its package and configuration are not deleted.
if [ -x /etc/init.d/nodogsplash ]; then
	/etc/init.d/nodogsplash stop 2>/dev/null || true
	/etc/init.d/nodogsplash disable 2>/dev/null || true
fi

# Apply the OpenNDS firewall include and start services in dependency order.
if [ -x /etc/init.d/firewall ]; then
	/etc/init.d/firewall reload
fi

/etc/init.d/opennds enable
/etc/init.d/opennds restart

/etc/init.d/voucher enable
/etc/init.d/voucher restart

if [ -n "$(uci -q get "opennds.$SECTION.faskey" 2>/dev/null || true)" ]; then
	echo "OpenNDS FAS key is initialized."
else
	echo "WARNING: OpenNDS has not yet exposed its generated FAS key."
	echo "Check logread for OpenNDS initialization errors."
fi

echo
echo "=================================================="
echo "OpenLink setup completed."
echo "Gateway interface : $INTERFACE ($DEFAULT_IP)"
echo "FAS portal        : http://$DEFAULT_IP:7891/portal"
echo "Admin panel       : http://$DEFAULT_IP:7891/admin/"
echo "OpenNDS           : enabled"
echo "=================================================="
