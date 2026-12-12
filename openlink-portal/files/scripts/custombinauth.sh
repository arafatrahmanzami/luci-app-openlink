#!/bin/sh
# Sourced by OpenNDS 11.2.0's default binauth_log.sh.
# Keep the default BinAuth: it maintains authenticated-client recovery.

# Keep this reason matcher separate so the exact upstream callback names can
# be regression-tested without running curl or changing router state.
openlink_binauth_should_cleanup() {
	case "$1" in
		client_deauth|idle_deauth|timeout_deauth|upquota_deauth|downquota_deauth|upload_quota_deauth|download_quota_deauth|uprate_deauth|downrate_deauth|shutdown_deauth)
			return 0
			;;
		*)
			return 1
			;;
	esac
}

case "$1" in
	ndsctl_auth)
		# Do not call Go from this synchronous authorization callback.
		# The voucher/trial transaction may hold dataMutex.
		:
		;;
	ndsctl_deauth)
		# Rollback can call ndsctl deauth while Go holds dataMutex.
		# Defer the callback until OpenNDS releases its ndsctl lock.
		token="${7:-}"
		if [ -n "$token" ]; then
			(
				attempt=0
				while [ "$attempt" -lt 3 ]; do
					if /usr/bin/curl -fsS --connect-timeout 1 --max-time 3 \
						--data-urlencode "token=$token" \
						--data-urlencode "method=$1" \
						--data-urlencode "mac=${2:-}" \
						--data-urlencode "incoming=${3:-}" \
						--data-urlencode "outgoing=${4:-}" \
						--data-urlencode "session_start=${5:-}" \
						--data-urlencode "session_end=${6:-}" \
						--data-urlencode "custom=${8:-}" \
						http://127.0.0.1:7891/nds-deauth >/dev/null 2>&1; then
						exit 0
					fi
					attempt=$((attempt + 1))
					[ "$attempt" -lt 3 ] && sleep 2
				done
				/usr/bin/logger -t openlink "voucher deauthentication accounting callback failed after retries"
			) </dev/null >/dev/null 2>&1 &
		fi
		;;

	*)
		if openlink_binauth_should_cleanup "$1"; then
			# OpenNDS 11.2.0 passes the session token as argument 7.
			token="${7:-}"
			if [ -n "$token" ]; then
				/usr/bin/curl -fsS --connect-timeout 1 --max-time 3 \
					--data-urlencode "token=$token" \
					--data-urlencode "method=$1" \
					--data-urlencode "mac=${2:-}" \
					--data-urlencode "incoming=${3:-}" \
					--data-urlencode "outgoing=${4:-}" \
					--data-urlencode "session_start=${5:-}" \
					--data-urlencode "session_end=${6:-}" \
					--data-urlencode "custom=${8:-}" \
					http://127.0.0.1:7891/nds-deauth >/dev/null 2>&1 ||
					/usr/bin/logger -t openlink "voucher deauthentication accounting callback failed"
			fi
		fi
		;;
esac

# This file is sourced; do not exit the parent BinAuth script.
:
