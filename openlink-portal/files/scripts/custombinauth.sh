#!/bin/sh
# Sourced by OpenNDS 11.0.0's default binauth_log.sh.
# Keep the default BinAuth: it maintains authenticated-client recovery.

case "$1" in
	ndsctl_auth)
		# Do not call Go from this synchronous authorization callback.
		# The voucher/trial transaction may hold dataMutex.
		:
		;;
	ndsctl_deauth)
		# Rollback can call ndsctl deauth while Go holds dataMutex.
		# Run cleanup asynchronously so OpenNDS can release its ndsctl
		# lock and the Go transaction can finish before cleanup proceeds.
		token="${7:-}"
		if [ -n "$token" ]; then
			(
				/usr/bin/curl -fsS --connect-timeout 1 --max-time 3 \
					--data-urlencode "token=$token" \
					http://127.0.0.1:7891/nds-deauth >/dev/null 2>&1 ||
					/usr/bin/logger -t openlink "voucher deauthentication cleanup callback failed"
			) </dev/null >/dev/null 2>&1 &
		fi
		;;
	client_deauth|idle_deauth|timeout_deauth|uprate_deauth|downrate_deauth|upquota_deauth|downquota_deauth|shutdown_deauth)
		# OpenNDS passes the session token as argument 7 for these methods.
		token="${7:-}"
		if [ -n "$token" ]; then
			/usr/bin/curl -fsS --connect-timeout 1 --max-time 3 \
				--data-urlencode "token=$token" \
				http://127.0.0.1:7891/nds-deauth >/dev/null 2>&1 ||
				/usr/bin/logger -t openlink "voucher deauthentication cleanup callback failed"
		fi
		;;
esac

# This file is sourced; do not exit the parent BinAuth script.
:
