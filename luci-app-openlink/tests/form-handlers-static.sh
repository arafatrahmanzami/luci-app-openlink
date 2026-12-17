#!/bin/sh
# Guard the CBI POST handlers against local-scope/order and omitted batch-quota regressions.
set -eu

LUA_FILE="luci-app-openlink/luasrc/model/cbi/openlink/settings.lua"

grep -Fq 'local openlink_form = require "luci.openlink.form"' "$LUA_FILE"
grep -Fq 'local openlink_parse_uint = openlink_form.parse_uint' "$LUA_FILE"
grep -Fq 'local openlink_valid_price = openlink_form.valid_price' "$LUA_FILE"

# The pure validator must be imported before the first POST handler uses it.
import_line="$(grep -nF 'local openlink_parse_uint = openlink_form.parse_uint' "$LUA_FILE" | cut -d: -f1)"
update_line="$(grep -nF 'if luci.http.formvalue("do_update_voucher") == "1" then' "$LUA_FILE" | cut -d: -f1)"
[ "$import_line" -lt "$update_line" ]

# Every voucher creation/update path must validate recurring limits through the shared helper.
[ "$(grep -Fc 'openlink_form.parse_period_quotas(' "$LUA_FILE")" -eq 3 ]

# Batch creation must pass parsed values, never uninitialized locals.
grep -Fq 'tostring(quotas.daily_upload), tostring(quotas.daily_download)' "$LUA_FILE"
grep -Fq 'tostring(quotas.monthly_upload), tostring(quotas.monthly_download), quotas.timezone' "$LUA_FILE"

echo "OpenLink LuCI form-handler ordering and recurring quota wiring passed."
