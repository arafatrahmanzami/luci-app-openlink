#!/bin/sh
set -eux
ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
AUDIT="$ROOT/scripts/mir3-readonly-audit.sh"
OBSERVER="$ROOT/scripts/mir3-trial-save-observer.sh"
SIGNER="$ROOT/scripts/sign-openlink-apks.sh"
SIGNER_TEST="$ROOT/tests/sign-openlink-apks-mock.sh"
SOLVER="$ROOT/scripts/mir3-offline-solver-preflight.sh"
ROLLBACK_SOLVER="$ROOT/scripts/mir3-rollback-solver-preflight.sh"
[ -s "$AUDIT" ] && [ -s "$OBSERVER" ] && [ -s "$SIGNER" ] && [ -s "$SIGNER_TEST" ] && [ -s "$SOLVER" ] && [ -s "$ROLLBACK_SOLVER" ]
sh -n "$AUDIT"
sh -n "$OBSERVER"
bash -n "$SIGNER"
bash -n "$SIGNER_TEST"
sh -n "$SOLVER"
sh -n "$ROLLBACK_SOLVER"
grep -q 'ndsctl json' "$AUDIT"
grep -q 'Raw ndsctl JSON intentionally discarded' "$AUDIT"
grep -q 'fw4 print' "$AUDIT"
grep -q 'nft -a list ruleset' "$AUDIT"
grep -q 'etc-apk/installed' "$AUDIT"
grep -q 'lib-apk/installed' "$AUDIT"
grep -q '/lib/apk/keys' "$AUDIT"
grep -q 'keyring/effective' "$AUDIT"
grep -q '/lib/apk/db/installed' "$SOLVER"
grep -q 'staged-openlink-apk-inventory.txt' "$AUDIT"
grep -q '/etc/apk/cache' "$AUDIT"
grep -q 'apk verify' "$AUDIT"
grep -q 'apk verify' "$SOLVER"
grep -Fq 'apk info -v apk-openssl' "$SOLVER"
grep -Fq 'apk --no-network --no-cache --no-logfile --simulate --repositories-file /dev/null' "$SOLVER"
grep -Fq 'sha256sum "$INSTALLED_DB"' "$SOLVER"
grep -Fq 'sha256sum /etc/apk/world' "$SOLVER"
grep -q 'ndsctl-before.txt' "$OBSERVER"
grep -Fq -- '--allow-untrusted --sign-key' "$SIGNER"
grep -Fq -- '--keys-dir "$ROUTER_KEYS_DIR" verify' "$SIGNER"
grep -q 'expected_arches' "$SIGNER"
grep -Fq 'openlink-portal-1.0-r23.apk' "$ROLLBACK_SOLVER"
grep -Fq 'luci-app-openlink-1.0-r28.apk' "$ROLLBACK_SOLVER"
grep -Fq 'luci-app-openlink-captive-portal-1.0-r4.apk' "$ROLLBACK_SOLVER"
grep -Fq '408b56b247f11e29921cdfeb3d6e3838af5ec21e9cfec48a070a556f8adb48a5' "$ROLLBACK_SOLVER"
grep -Fq '5e7b58593d76b1afcbd78a4516cce22fc2f2015abb4c435b938debd7af77168a' "$ROLLBACK_SOLVER"
grep -Fq '6e1baee1c8da4ed21cca49705a8d9d339aa320a890fa7f4065dac1d899daeca8' "$ROLLBACK_SOLVER"
grep -Fq 'apk verify' "$ROLLBACK_SOLVER"
grep -Fq -- '--no-network --no-cache --no-logfile --simulate --repositories-file /dev/null' "$ROLLBACK_SOLVER"
grep -Fq 'ROLLBACK_SIMULATION=PASS' "$ROLLBACK_SOLVER"
grep -Fq 'sha256sum /etc/apk/world' "$ROLLBACK_SOLVER"
grep -Fq 'openlink-portal-1.0-r100.apk' "$SIGNER"
grep -Fq 'luci-app-openlink-1.0-r96.apk' "$SIGNER"
grep -Fq 'luci-app-openlink-captive-portal-1.0-r76.apk' "$SIGNER"
grep -Fq 'openlink-portal-1.0-r100.apk' "$SOLVER"
grep -Fq 'luci-app-openlink-1.0-r96.apk' "$SOLVER"
grep -Fq 'luci-app-openlink-captive-portal-1.0-r76.apk' "$SOLVER"
grep -q 'normal-trust verification' "$SIGNER_TEST"
bash "$SIGNER_TEST"
if grep -E 'apk[^\n]*(add|del|upgrade)' "$SIGNER"; then
  echo 'local package signer must not install or change packages' >&2
  exit 1
fi
if grep -E 'apk[[:space:]]+(del|upgrade|fix)' "$SOLVER" "$ROLLBACK_SOLVER"; then
  echo 'offline solver preflight must not remove, upgrade or fix packages' >&2
  exit 1
fi
grep -q 'apk --no-network --no-cache --no-logfile --simulate --repositories-file /dev/null' "$SOLVER" || {
  echo 'offline solver must require no-network, no-cache and simulate modes' >&2
  exit 1
}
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
