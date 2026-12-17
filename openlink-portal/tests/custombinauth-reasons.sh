#!/bin/sh
set -eu

script="openlink-portal/files/scripts/custombinauth.sh"

# Source with no event so no command is executed; then test the same matcher
# used by the production callback dispatch.
set -- test_only
. "$script"
set --

for reason in \
	client_deauth idle_deauth timeout_deauth \
	upload_quota_deauth download_quota_deauth shutdown_deauth \
	uprate_deauth downrate_deauth upquota_deauth downquota_deauth
do
	if ! openlink_binauth_should_cleanup "$reason"; then
		echo "Expected deauth callback to be handled: $reason" >&2
		exit 1
	fi
done

for reason in ndsctl_auth ndsctl_deauth upload_throttle download_throttle unknown
do
	if openlink_binauth_should_cleanup "$reason"; then
		echo "Unexpected deauth callback match: $reason" >&2
		exit 1
	fi
done

echo "OpenNDS BinAuth deauthentication reason tests passed."
