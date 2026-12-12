#!/bin/sh
# Keep all theme-selection boundaries in sync with the backend renderer.
set -eu

LUA_FILE="luci-app-openlink/luasrc/model/cbi/openlink/settings.lua"
CONFIRM_CONTROLLER="luci-app-openlink/luasrc/controller/openlink.lua"
START_HELPER="luci-app-openlink/root/usr/libexec/openlink-backend-migrate"

grep -Eq '\["bangla-business"\][[:space:]]*=[[:space:]]*true' "$LUA_FILE"
grep -Fq '["bangla-business"] = true' "$CONFIRM_CONTROLLER"
grep -Eq 'default\|modern\|corporate\|music\|bangla-business\)' "$START_HELPER"

echo "Bangla Business theme is accepted by LuCI sync, checked-Apply confirmation, and backend start."
