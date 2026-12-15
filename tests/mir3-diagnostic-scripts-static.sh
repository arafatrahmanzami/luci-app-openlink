#!/bin/sh
set -eu
ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
AUDIT="$ROOT/scripts/mir3-readonly-audit.sh"
OBSERVER="$ROOT/scripts/mir3-trial-save-observer.sh"
[ -s "$AUDIT" ] && [ -s "$OBSERVER" ]
sh -n "$AUDIT"
sh -n "$OBSERVER"
grep -q 'ndsctl json' "$AUDIT"
grep -q 'Raw ndsctl JSON intentionally discarded' "$AUDIT"
grep -q 'fw4 print' "$AUDIT"
grep -q 'nft -a list ruleset' "$AUDIT"
grep -q 'etc-apk/installed' "$AUDIT"
grep -q 'ndsctl-before.txt' "$OBSERVER"
grep -q 'measured_elapsed_seconds' "$OBSERVER"
grep -Fqx 'BASE=/tmp' "$(sed -n 's/^BASE=.*/&/p' "$AUDIT" | head -n 1)"
grep -Fq 'MAX_SECONDS=600' "$OBSERVER"
grep -Fq 'if [ "$#" -gt 0 ]; then MAX_SECONDS="$1"; fi' "$OBSERVER"
if grep -E '(^|[[:space:]])uci[[:space:]]+(set|commit|delete|add|rename)|ndsctl[[:space:]]+(auth|deauth|trust|untrust)|(/etc/init\.d/|reboot|sysupgrade|apk[[:space:]]+(add|del|upgrade))' "$AUDIT" "$OBSERVER"; then
  echo 'diagnostic scripts contain a potentially mutating command' >&2
  exit 1
fi
echo 'MIR3 diagnostic script static checks passed.'
