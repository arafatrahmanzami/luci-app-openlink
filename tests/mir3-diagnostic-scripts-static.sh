#!/bin/sh
set -eu
ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
AUDIT="$ROOT/scripts/mir3-readonly-audit.sh"
OBSERVER="$ROOT/scripts/mir3-trial-save-observer.sh"
SIGNER="$ROOT/scripts/sign-openlink-apks.sh"
SIGNER_TEST="$ROOT/tests/sign-openlink-apks-mock.sh"
[ -s "$AUDIT" ] && [ -s "$OBSERVER" ] && [ -s "$SIGNER" ] && [ -s "$SIGNER_TEST" ]
sh -n "$AUDIT"
sh -n "$OBSERVER"
bash -n "$SIGNER"
bash -n "$SIGNER_TEST"
grep -q 'ndsctl json' "$AUDIT"
grep -q 'Raw ndsctl JSON intentionally discarded' "$AUDIT"
grep -q 'fw4 print' "$AUDIT"
grep -q 'nft -a list ruleset' "$AUDIT"
grep -q 'etc-apk/installed' "$AUDIT"
grep -q 'lib-apk/installed' "$AUDIT"
grep -q '/lib/apk/keys' "$AUDIT"
grep -q 'keyring/effective' "$AUDIT"
grep -q 'ndsctl-before.txt' "$OBSERVER"
grep -Fq -- '--allow-untrusted --sign-key' "$SIGNER"
grep -Fq -- '--keys-dir "$ROUTER_KEYS_DIR" verify' "$SIGNER"
grep -q 'expected_arches' "$SIGNER"
grep -q 'normal-trust verification' "$SIGNER_TEST"
bash "$SIGNER_TEST"
if grep -E 'apk[^\n]*(add|del|upgrade)' "$SIGNER"; then
  echo 'local package signer must not install or change packages' >&2
  exit 1
fi
grep -q 'measured_elapsed_seconds' "$OBSERVER"
grep -Fqx 'BASE=/tmp' "$AUDIT"
grep -Fqx 'BASE=/tmp' "$OBSERVER"
grep -Fq 'MAX_SECONDS=600' "$OBSERVER"
grep -Fq 'if [ "$#" -gt 0 ]; then MAX_SECONDS="$1"; fi' "$OBSERVER"
if grep -E '(^|[[:space:]])uci[[:space:]]+(set|commit|delete|add|rename)|ndsctl[[:space:]]+(auth|deauth|trust|untrust)|(/etc/init\.d/|reboot|sysupgrade|apk[[:space:]]+(add|del|upgrade))' "$AUDIT" "$OBSERVER"; then
  echo 'diagnostic scripts contain a potentially mutating command' >&2
  exit 1
fi
echo 'MIR3 diagnostic script static checks passed.'
