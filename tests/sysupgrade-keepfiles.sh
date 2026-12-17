#!/bin/sh
set -eu

KEEP_FILE="openlink-portal/files/sysupgrade/keep.d/openlink"
MAKEFILE="openlink-portal/Makefile"

test -s "$KEEP_FILE"
grep -Fqx '/data' "$KEEP_FILE"
grep -Fqx '/etc/openlink/credential.key' "$KEEP_FILE"
grep -Fq '$(INSTALL_DATA) ./files/sysupgrade/keep.d/openlink $(1)/lib/upgrade/keep.d/openlink' "$MAKEFILE"

echo "OpenLink /data and credential key are included in sysupgrade keep rules."
