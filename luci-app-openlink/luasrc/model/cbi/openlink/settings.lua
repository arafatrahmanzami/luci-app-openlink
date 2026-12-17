local m, s, o
local uci = require "luci.model.uci".cursor()
local json = require "luci.jsonc"
local util = require "luci.util"
local dispatcher = require "luci.dispatcher"
local fs = require "nixio.fs"
local openlink_transaction = require "luci.openlink.transaction"
local openlink_voucher_list = require "luci.openlink.voucher_list"
local openlink_form = require "luci.openlink.form"
local openlink_parse_uint = openlink_form.parse_uint
local openlink_valid_price = openlink_form.valid_price

-- Cache one voucher database snapshot for this LuCI request. The status panel,
-- list, and optional edit summary all render during the same CBI page render;
-- they must not reopen and decode the same JSON file independently.
local voucher_snapshot_loaded = false
local voucher_snapshot = {}
local voucher_snapshot_state = "missing"

local function openlink_voucher_snapshot()
    if voucher_snapshot_loaded then
        return voucher_snapshot, voucher_snapshot_state
    end

    voucher_snapshot_loaded = true
    local file = io.open("/data/voucher.json", "r")
    if not file then
        voucher_snapshot_state = "missing"
        return voucher_snapshot, voucher_snapshot_state
    end

    local data = file:read("*a") or ""
    file:close()

    local records = json.parse(data)
    if type(records) ~= "table" then
        voucher_snapshot_state = "invalid"
        return voucher_snapshot, voucher_snapshot_state
    end

    voucher_snapshot = records
    voucher_snapshot_state = "ok"
    return voucher_snapshot, voucher_snapshot_state
end

-- Read the private recurring quota ledger once per LuCI render. The ledger is
-- authoritative for daily/monthly usage; do not infer it from lifetime totals.
local period_quota_snapshot_loaded = false
local period_quota_accounts = {}
local period_quota_snapshot_state = "missing"

local function openlink_voucher_period_quota_snapshot()
    if period_quota_snapshot_loaded then
        return period_quota_accounts, period_quota_snapshot_state
    end

    period_quota_snapshot_loaded = true
    local file = io.open("/data/voucher_period_quotas.json", "r")
    if not file then
        period_quota_snapshot_state = "missing"
        return period_quota_accounts, period_quota_snapshot_state
    end

    local size = file:seek("end") or 0
    if size <= 0 or size > 1024 * 1024 then
        file:close()
        period_quota_snapshot_state = "invalid"
        return period_quota_accounts, period_quota_snapshot_state
    end
    file:seek("set", 0)
    local data = file:read("*a") or ""
    file:close()

    local ledger = json.parse(data)
    if type(ledger) ~= "table" or ledger.version ~= 1 or type(ledger.accounts) ~= "table" then
        period_quota_snapshot_state = "invalid"
        return period_quota_accounts, period_quota_snapshot_state
    end

    period_quota_accounts = ledger.accounts
    period_quota_snapshot_state = "ok"
    return period_quota_accounts, period_quota_snapshot_state
end

local function openlink_period_quota_usage_text(used_bytes, limit_mb)
    limit_mb = tonumber(limit_mb) or 0
    if limit_mb <= 0 then return nil end
    used_bytes = tonumber(used_bytes) or 0
    if used_bytes < 0 or used_bytes ~= used_bytes or used_bytes == math.huge then
        return translate("Usage unavailable")
    end
    return string.format("%.2f / %d MB", used_bytes / 1000000, limit_mb)
end

-- Read the latest bounded voucher audit history for the dedicated business
-- history tab. Only the newest 200 JSON-lines records are retained in memory.
local function openlink_voucher_audit_snapshot(limit)
    limit = limit or 200
    local file = io.open("/data/voucher_history.jsonl", "r")
    if not file then
        return {}, "missing"
    end

    local records = {}
    local size = file:seek("end") or 0
    local start = math.max(0, size - 512 * 1024)
    file:seek("set", start)
    if start > 0 then
        -- Discard a possibly partial first line from the bounded tail window.
        file:read("*l")
    end
    for line in file:lines() do
        if #line > 16384 then
            file:close()
            return {}, "invalid"
        end
        local event = json.parse(line)
        if type(event) ~= "table" or
            type(event.action) ~= "string" or
            type(event.voucher_id) ~= "number" or
            type(event.timestamp) ~= "string" then
            file:close()
            return {}, "invalid"
        end
        records[#records + 1] = event
        if #records > limit then
            table.remove(records, 1)
        end
    end
    file:close()
    return records, "ok"
end

local function openlink_encode_query(value)
    return (tostring(value):gsub("([^%w%-_%.~])", function(c)
        return string.format("%%%02X", string.byte(c))
    end))
end

local function openlink_html_escape(value)
    return tostring(value or "")
        :gsub("&", "&amp;")
        :gsub("<", "&lt;")
        :gsub(">", "&gt;")
        :gsub('"', "&quot;")
        :gsub("'", "&#39;")
end

local function openlink_portal_access_host()
    local ip = uci:get("openlink", "settings", "portal_ip") or "192.168.254.1"
    local enabled = uci:get("openlink", "settings", "portal_hostname_enabled") or "0"
    local hostname = uci:get("openlink", "settings", "portal_hostname") or "hotspot.home.arpa"
    if enabled == "1" and openlink_transaction.valid_portal_hostname(hostname) then
        return hostname:lower()
    end
    return ip
end

local function openlink_portal_base_url()
    local port = uci:get("openlink", "settings", "port") or "7891"
    return "http://" .. openlink_portal_access_host() .. ":" .. port .. "/"
end

local function openlink_admin_management_base_url()
    if uci:get("openlink", "settings", "admin_https_enabled") == "1" then
        local bind = uci:get("openlink", "settings", "admin_https_bind") or ""
        local host, port = bind:match("^([0-9%.]+):([0-9]+)$")
        if not host or not port or #host > 15 then return nil end
        local octets = 0
        for part in host:gmatch("[0-9]+") do
            local value = tonumber(part)
            if not value or value < 0 or value > 255 then return nil end
            octets = octets + 1
        end
        local port_number = tonumber(port)
        if octets ~= 4 or not port_number or port_number < 1 or port_number > 65535 or
            host:match("^127%.") or host == "0.0.0.0" then
            return nil
        end
        return "https://" .. host .. ":" .. port .. "/"
    end
    return openlink_portal_base_url()
end

local function openlink_json_for_script(value)
    local encoded = json.stringify(value) or "null"
    local replacements = {
        ["<"] = "\\u003c",
        [">"] = "\\u003e",
        ["&"] = "\\u0026"
    }
    encoded = encoded:gsub("[<>&]", function(char)
        return replacements[char]
    end)
    encoded = encoded:gsub("\226\128\168", "\\u2028")
    encoded = encoded:gsub("\226\128\169", "\\u2029")
    return encoded
end

local function openlink_delete_voucher(id)
    local command = "/usr/libexec/openlink-voucher delete " .. util.shellquote(id) ..
        " 2>&1; _ol_rc=$?; printf '\\n__OPENLINK_EXIT:%s\\n' \"$_ol_rc\""
    local output = luci.sys.exec(command) or ""
    local exit_code = tonumber(output:match("\n__OPENLINK_EXIT:(%d+)\n?$"))
    output = output:gsub("\n__OPENLINK_EXIT:%d+\n?$", "")
    output = output:gsub("^%s+", ""):gsub("%s+$", "")
    if #output > 300 then output = output:sub(1, 300) .. "..." end
    return exit_code == 0, output, exit_code
end

local function openlink_run_voucher_helper(action, ...)
    local command = "/usr/libexec/openlink-voucher " .. util.shellquote(action)
    for i = 1, select("#", ...) do
        command = command .. " " .. util.shellquote(tostring(select(i, ...)))
    end

    local output = luci.sys.exec(command ..
        " 2>&1; _ol_rc=$?; printf '\\n__OPENLINK_EXIT:%s\\n' \"$_ol_rc\"") or ""

    local exit_code = tonumber(output:match("\n__OPENLINK_EXIT:(%d+)\n?$"))
    output = output:gsub("\n__OPENLINK_EXIT:%d+\n?$", "")
    output = output:gsub("^%s+", ""):gsub("%s+$", "")
    if #output > 400 then
        output = output:sub(1, 400) .. "..."
    end

    if not exit_code then
        output = "Could not determine voucher helper exit status. " .. output
    elseif output == "" then
        output = exit_code == 0 and "Voucher operation completed." or "Voucher operation failed."
    end

    return exit_code == 0, output, exit_code
end

local function openlink_redirect_notice(status, message, tab)
    tab = tab or "vouchers_mgmt"
    luci.http.redirect(luci.dispatcher.build_url("admin", "services", "openlink") ..
        "?ol_status=" .. status .. "&ol_message=" .. openlink_encode_query(message) ..
        "&t=" .. math.random(100000, 999999) .. "#" .. tab)
end

-- Start/Stop actions from the integrated Portal Status tab.
local status_action = luci.http.formvalue("do_status_action")
if status_action and status_action ~= "" then
    if not dispatcher.test_post_security() then return end

    local method
    if status_action == "start" then
        method = "start_service"
    elseif status_action == "stop" then
        method = "stop_service"
    else
        openlink_redirect_notice("error", "Invalid Portal Status action.", "status")
        return
    end

    local result, ubus_error = util.ubus("openlink", method, {})
    if type(result) == "table" and result.success == true then
        local message = status_action == "start" and
            "OpenLink Portal started successfully." or
            "OpenLink Portal stopped successfully."
        openlink_redirect_notice("success", message, "status")
    else
        local message = type(result) == "table" and result.error or nil
        message = message or tostring(ubus_error or "Portal service operation failed.")
        openlink_redirect_notice("error", message, "status")
    end
    return
end

-- Handle Batch Delete action from Table (POST + LuCI CSRF token required)
local batch_delete = luci.http.formvalue("batch_delete")
if batch_delete and batch_delete ~= "" then
    if not dispatcher.test_post_security() then return end
    local total, deleted, failures = 0, 0, {}
    for id in string.gmatch(batch_delete, '([^,]+)') do
        if id:match("^[1-9]%d*$") and tonumber(id) <= 2147483647 then
            total = total + 1
            local ok, output = openlink_delete_voucher(id)
            if ok then
                deleted = deleted + 1
            else
                failures[#failures + 1] = "#" .. id .. ": " .. (output ~= "" and output or "delete failed")
            end
        else
            failures[#failures + 1] = "Invalid voucher ID: " .. id
        end
    end
    if #failures == 0 then
        openlink_redirect_notice("success", string.format("Deleted %d voucher(s).", deleted))
    else
        local message = string.format("Deleted %d of %d valid voucher(s). %s",
            deleted, total, table.concat(failures, "; "))
        openlink_redirect_notice("error", message)
    end
    return
end

-- Handle Single Delete action from Table (POST + LuCI CSRF token required)
local delete_id = luci.http.formvalue("delete")
if delete_id and delete_id ~= "" then
    if not dispatcher.test_post_security() then return end
    if not delete_id:match("^[1-9]%d*$") or tonumber(delete_id) > 2147483647 then
        luci.http.status(400, "Invalid voucher ID")
        return
    end
    local ok, output = openlink_delete_voucher(delete_id)
    if ok then
        openlink_redirect_notice("success", output ~= "" and output or ("Deleted voucher ID " .. delete_id .. " successfully."))
    else
        openlink_redirect_notice("error", output ~= "" and output or ("Could not delete voucher ID " .. delete_id .. "."))
    end
    return
end

-- URL handler: Update Voucher (no CBI form involvement)
if luci.http.formvalue("do_update_voucher") == "1" then
    if not dispatcher.test_post_security() then return end
    local function reject_update(message)
        luci.http.status(400, "Bad Request")
        luci.http.prepare_content("text/plain")
        luci.http.write("Voucher update rejected: " .. message)
    end

    local id = luci.http.formvalue("v_id") or ""
    if not id:match("^%d+$") or tonumber(id) < 1 or tonumber(id) > 2147483647 then
        reject_update("invalid voucher ID")
        return
    end

    do
        local code = luci.http.formvalue("v_code") or ""
        local name = luci.http.formvalue("v_name") or ""
        local duration_text = luci.http.formvalue("v_dur_val") or ""
        local unit = luci.http.formvalue("v_dur_unit") or ""
        local dl = luci.http.formvalue("v_dl") or ""
        local upload_limit_text = luci.http.formvalue("v_upload_limit") or ""
        local download_limit_text = luci.http.formvalue("v_download_limit") or ""
        local price = luci.http.formvalue("v_price") or ""
        local reusable = luci.http.formvalue("v_reusable") or ""
        local max_devices_text = luci.http.formvalue("v_max_devices") or "1"
        local idle_timeout_text = luci.http.formvalue("v_idle_timeout") or "0"
        local daily_upload_text = luci.http.formvalue("v_daily_upload_limit_mb") or "0"
        local daily_download_text = luci.http.formvalue("v_daily_download_limit_mb") or "0"
        local monthly_upload_text = luci.http.formvalue("v_monthly_upload_limit_mb") or "0"
        local monthly_download_text = luci.http.formvalue("v_monthly_download_limit_mb") or "0"
        local quota_timezone = luci.http.formvalue("v_quota_timezone") or ""

        local unit_factors = {
            minutes = 1,
            hours = 60,
            days = 1440,
            months = 43200,
            years = 525600
        }

        local duration_value = tonumber(duration_text)
        local data_limit = tonumber(dl)
        local upload_limit = tonumber(upload_limit_text)
        local download_limit = tonumber(download_limit_text)
        local price_value = tonumber(price)

        if not duration_text:match("^%d+$") or not duration_value or duration_value < 1 then
            reject_update("invalid duration")
            return
        end
        if not unit_factors[unit] then
            reject_update("invalid duration unit")
            return
        end

        local dur = duration_value * unit_factors[unit]
        if dur > 2147483647 then
            reject_update("duration is too large")
            return
        end
        if not dl:match("^%d+$") or not data_limit or data_limit > 2147483647 then
            reject_update("invalid data limit")
            return
        end
        if not upload_limit_text:match("^%d+$") or #upload_limit_text > 10 or
            not upload_limit or upload_limit > 2147483647 then
            reject_update("invalid upload speed limit")
            return
        end
        if not download_limit_text:match("^%d+$") or #download_limit_text > 10 or
            not download_limit or download_limit > 2147483647 then
            reject_update("invalid download speed limit")
            return
        end
        if not (price:match("^%d+$") or price:match("^%d+%.%d$") or price:match("^%d+%.%d%d$"))
            or not price_value or price_value < 0
            or price_value ~= price_value or price_value == math.huge then
            reject_update("invalid price")
            return
        end
        if reusable ~= "0" and reusable ~= "1" then
            reject_update("invalid reusable setting")
            return
        end
        local max_devices = tonumber(max_devices_text)
        if not max_devices_text:match("^%d+$") or not max_devices or max_devices < 1 or max_devices > 16 or
            (reusable == "0" and max_devices ~= 1) then
            reject_update("concurrent device limit must be 1-16; single-use vouchers must use 1")
            return
        end
        local idle_timeout = openlink_parse_uint(idle_timeout_text, 0, 35791394)
        if idle_timeout == nil then
            reject_update("idle timeout must be 0 (global) or 1-35791394 minutes")
            return
        end
        local quotas, quota_error = openlink_form.parse_period_quotas(
            daily_upload_text, daily_download_text,
            monthly_upload_text, monthly_download_text, quota_timezone
        )
        if not quotas then
            reject_update(quota_error)
            return
        end
        local daily_upload = quotas.daily_upload
        local daily_download = quotas.daily_download
        local monthly_upload = quotas.monthly_upload
        local monthly_download = quotas.monthly_download
        quota_timezone = quotas.timezone

        local cmd = "/usr/libexec/openlink-voucher edit " ..
            util.shellquote(id) .. " " .. util.shellquote(code) .. " " ..
            util.shellquote(name) .. " " .. util.shellquote(dur) .. " " ..
            util.shellquote(dl) .. " " .. util.shellquote(price) .. " " ..
            util.shellquote(reusable) .. " " .. util.shellquote(upload_limit_text) .. " " ..
            util.shellquote(download_limit_text) .. " " .. util.shellquote(max_devices_text) .. " " ..
            util.shellquote(idle_timeout_text) .. " " ..
            util.shellquote(daily_upload_text) .. " " .. util.shellquote(daily_download_text) .. " " ..
            util.shellquote(monthly_upload_text) .. " " .. util.shellquote(monthly_download_text) .. " " ..
            util.shellquote(quota_timezone) .. " 2>&1"

        local output = luci.sys.exec(cmd ..
            "; _ol_rc=$?; printf '\\n__OPENLINK_EXIT:%s\\n' \"$_ol_rc\"") or ""

        local exit_code = tonumber(output:match("\n__OPENLINK_EXIT:(%d+)\n?$"))
        output = output:gsub("\n__OPENLINK_EXIT:%d+\n?$", "")
        output = output:gsub("^%s+", ""):gsub("%s+$", "")
        if #output > 400 then output = output:sub(1, 400) .. "..." end

        local status = exit_code == 0 and "success" or "error"
        if not exit_code then
            output = "Could not determine helper exit status. " .. output
        elseif output == "" then
            output = exit_code == 0 and "Voucher updated successfully." or "Voucher update failed."
        end

        local function encode(s)
            return (tostring(s):gsub("([^%w%-_%.~])", function(c)
                return string.format("%%%02X", string.byte(c))
            end))
        end

        luci.http.redirect(luci.dispatcher.build_url("admin", "services", "openlink") ..
            "?edit=" .. id .. "&ol_status=" .. status ..
            "&ol_message=" .. encode(output) ..
            "&t=" .. math.random(100000, 999999) .. "#vouchers_mgmt")
        return
    end
end

local OPENLINK_DURATION_FACTORS = {
    minutes = 1,
    hours = 60,
    days = 1440,
    months = 43200,
    years = 525600
}

-- URL handler: Create one voucher (POST + LuCI CSRF token required).
if luci.http.formvalue("do_create_voucher") == "1" then
    if not dispatcher.test_post_security() then return end

    local function reject(message)
        openlink_redirect_notice("error", "Voucher not created: " .. message)
    end

    local code = luci.http.formvalue("s_code") or ""
    local name = luci.http.formvalue("s_name") or ""
    local duration_text = luci.http.formvalue("s_dur_val") or ""
    local unit = luci.http.formvalue("s_dur_unit") or ""
    local data_limit_text = luci.http.formvalue("s_dl") or ""
    local upload_limit_text = luci.http.formvalue("s_upload_limit") or "0"
    local download_limit_text = luci.http.formvalue("s_download_limit") or "0"
    local price = luci.http.formvalue("s_price") or ""
    local reusable = luci.http.formvalue("s_reusable") or ""
    local max_devices_text = luci.http.formvalue("s_max_devices") or "1"
    local idle_timeout_text = luci.http.formvalue("s_idle_timeout") or "0"
    local daily_upload_text = luci.http.formvalue("s_daily_upload_limit_mb") or "0"
    local daily_download_text = luci.http.formvalue("s_daily_download_limit_mb") or "0"
    local monthly_upload_text = luci.http.formvalue("s_monthly_upload_limit_mb") or "0"
    local monthly_download_text = luci.http.formvalue("s_monthly_download_limit_mb") or "0"
    local quota_timezone = luci.http.formvalue("s_quota_timezone") or ""

    if #code > 64 or code:find("[%c]") then
        reject("custom code must be at most 64 characters and contain no control characters")
        return
    end
    if #name > 128 or name:find("[%c]") then
        reject("name must be at most 128 characters and contain no control characters")
        return
    end

    local duration_value = openlink_parse_uint(duration_text, 1, 2147483647)
    local factor = OPENLINK_DURATION_FACTORS[unit]
    if not duration_value or not factor then
        reject("invalid duration or duration unit")
        return
    end

    local duration = duration_value * factor
    if duration > 2147483647 then
        reject("duration is too large")
        return
    end

    local data_limit = openlink_parse_uint(data_limit_text, 0, 2147483647)
    local upload_limit = openlink_parse_uint(upload_limit_text, 0, 2147483647)
    local download_limit = openlink_parse_uint(download_limit_text, 0, 2147483647)
    if not data_limit then
        reject("invalid data limit")
        return
    end
    if not upload_limit or not download_limit then
        reject("invalid upload or download speed limit")
        return
    end
    if not openlink_valid_price(price) then
        reject("invalid price")
        return
    end
    if reusable ~= "0" and reusable ~= "1" then
        reject("invalid voucher type")
        return
    end
    local max_devices = openlink_parse_uint(max_devices_text, 1, 16)
    if not max_devices or (reusable == "0" and max_devices ~= 1) then
        reject("concurrent device limit must be 1-16; single-use vouchers must use 1")
        return
    end
    local idle_timeout = openlink_parse_uint(idle_timeout_text, 0, 35791394)
    if idle_timeout == nil then
        reject("idle timeout must be 0 (global) or 1-35791394 minutes")
        return
    end
    local quotas, quota_error = openlink_form.parse_period_quotas(
        daily_upload_text, daily_download_text,
        monthly_upload_text, monthly_download_text, quota_timezone
    )
    if not quotas then
        reject(quota_error)
        return
    end
    local daily_upload = quotas.daily_upload
    local daily_download = quotas.daily_download
    local monthly_upload = quotas.monthly_upload
    local monthly_download = quotas.monthly_download
    quota_timezone = quotas.timezone

    local ok, output = openlink_run_voucher_helper(
        "create-one", code, name, tostring(duration),
        tostring(data_limit), price, reusable,
        tostring(upload_limit), tostring(download_limit), tostring(max_devices),
        tostring(idle_timeout),
        tostring(daily_upload), tostring(daily_download),
        tostring(monthly_upload), tostring(monthly_download), quota_timezone
    )

    openlink_redirect_notice(
        ok and "success" or "error",
        output ~= "" and output or (ok and "Voucher created successfully." or "Voucher creation failed.")
    )
    return
end

-- URL handler: Create multiple vouchers (POST + LuCI CSRF token required).
if luci.http.formvalue("do_create_vouchers") == "1" then
    if not dispatcher.test_post_security() then return end

    local function reject(message)
        openlink_redirect_notice("error", "Batch creation rejected: " .. message)
    end

    local count = openlink_parse_uint(luci.http.formvalue("c_count") or "10", 1, 100)
    local duration_value = openlink_parse_uint(luci.http.formvalue("c_dur_val") or "1", 1, 2147483647)
    local unit = luci.http.formvalue("c_dur_unit") or "days"
    local factor = OPENLINK_DURATION_FACTORS[unit]
    local data_limit_text = luci.http.formvalue("c_dl") or "0"
    local upload_limit_text = luci.http.formvalue("c_upload_limit") or "0"
    local download_limit_text = luci.http.formvalue("c_download_limit") or "0"
    local price = luci.http.formvalue("c_price") or "0"
    local reusable = luci.http.formvalue("c_reusable") or "0"
    local max_devices_text = luci.http.formvalue("c_max_devices") or "1"
    local idle_timeout_text = luci.http.formvalue("c_idle_timeout") or "0"
    local daily_upload_text = luci.http.formvalue("c_daily_upload_limit_mb") or "0"
    local daily_download_text = luci.http.formvalue("c_daily_download_limit_mb") or "0"
    local monthly_upload_text = luci.http.formvalue("c_monthly_upload_limit_mb") or "0"
    local monthly_download_text = luci.http.formvalue("c_monthly_download_limit_mb") or "0"
    local quota_timezone = luci.http.formvalue("c_quota_timezone") or ""

    if not count then
        reject("batch size must be between 1 and 100")
        return
    end
    if not duration_value or not factor then
        reject("invalid duration or duration unit")
        return
    end

    local duration = duration_value * factor
    if duration > 2147483647 then
        reject("duration is too large")
        return
    end

    local data_limit = openlink_parse_uint(data_limit_text, 0, 2147483647)
    local upload_limit = openlink_parse_uint(upload_limit_text, 0, 2147483647)
    local download_limit = openlink_parse_uint(download_limit_text, 0, 2147483647)
    if not data_limit then
        reject("invalid data limit")
        return
    end
    if not upload_limit or not download_limit then
        reject("invalid upload or download speed limit")
        return
    end
    if not openlink_valid_price(price) then
        reject("invalid price")
        return
    end
    if reusable ~= "0" and reusable ~= "1" then
        reject("invalid voucher type")
        return
    end
    local max_devices = openlink_parse_uint(max_devices_text, 1, 16)
    if not max_devices or (reusable == "0" and max_devices ~= 1) then
        reject("concurrent device limit must be 1-16; single-use vouchers must use 1")
        return
    end
    local idle_timeout = openlink_parse_uint(idle_timeout_text, 0, 35791394)
    if idle_timeout == nil then
        reject("idle timeout must be 0 (global) or 1-35791394 minutes")
        return
    end

    local quotas, quota_error = openlink_form.parse_period_quotas(
        daily_upload_text, daily_download_text,
        monthly_upload_text, monthly_download_text, quota_timezone
    )
    if not quotas then
        reject(quota_error)
        return
    end

    local ok, output = openlink_run_voucher_helper(
        "create", tostring(count), tostring(duration),
        tostring(data_limit), price, reusable,
        tostring(upload_limit), tostring(download_limit), tostring(max_devices),
        tostring(idle_timeout),
        tostring(quotas.daily_upload), tostring(quotas.daily_download),
        tostring(quotas.monthly_upload), tostring(quotas.monthly_download), quotas.timezone
    )

    openlink_redirect_notice(
        ok and "success" or "error",
        output ~= "" and output or (ok and "Batch creation completed." or "Batch creation failed.")
    )
    return
end

-- Voucher updates use the explicit POST handler above.

-- Helper to split minutes into a readable unit
local function split_duration(mins)
    mins = tonumber(mins) or 1440
    if mins >= 525600 and mins % 525600 == 0 then return mins / 525600, "years"
    elseif mins >= 43200 and mins % 43200 == 0 then return mins / 43200, "months"
    elseif mins >= 1440 and mins % 1440 == 0 then return mins / 1440, "days"
    elseif mins >= 60 and mins % 60 == 0 then return mins / 60, "hours"
    else return mins, "minutes" end
end

-- Load edit variables if "Edit" was clicked
local edit_id = luci.http.formvalue("edit") or ""
local edit_code = ""
local edit_name = ""
local edit_duration = "1440"
local edit_price = "0"
local edit_reusable = "0"
local edit_datalimit = "0"
local edit_uploadlimit = "0"
local edit_downloadlimit = "0"
local edit_maxdevices = "1"
local edit_idle_timeout = "0"
local edit_daily_upload = "0"
local edit_daily_download = "0"
local edit_monthly_upload = "0"
local edit_monthly_download = "0"
local edit_quota_timezone = ""

if edit_id ~= "" then
    local vouchers = openlink_voucher_snapshot()
    for _, v in ipairs(vouchers) do
        if tostring(v.id) == edit_id then
            edit_code = v.code or ""
            edit_name = v.name or ""
            edit_duration = tostring(v.duration or 1440)
            edit_price = tostring(v.price or 0)
            edit_reusable = v.is_reusable and "1" or "0"
            edit_datalimit = tostring(v.data_limit or 0)
            edit_uploadlimit = tostring(v.upload_limit or 0)
            edit_downloadlimit = tostring(v.download_limit or 0)
            edit_maxdevices = tostring(v.max_devices or 1)
            edit_idle_timeout = tostring(v.idle_timeout or 0)
            edit_daily_upload = tostring(v.daily_upload_limit_mb or 0)
            edit_daily_download = tostring(v.daily_download_limit_mb or 0)
            edit_monthly_upload = tostring(v.monthly_upload_limit_mb or 0)
            edit_monthly_download = tostring(v.monthly_download_limit_mb or 0)
            edit_quota_timezone = tostring(v.quota_timezone or "")
            break
        end
    end
end

local edit_dur_val, edit_dur_unit = split_duration(edit_duration)

m = Map("openlink", translate("OpenLink Captive Portal"),
    translate("Configure the captive portal, network interface, timeouts, firewall, and vouchers."))

-- OpenLink uses the standard LuCI/rpcd checked-Apply mechanism. All related
-- UCI packages are chained into the same authenticated session transaction.
-- Keep LuCI's standard rollback timeout; do not mutate global luci.config.
m.apply_on_parse = true
m.flow.hidesavebtn = true
m:chain("network")
m:chain("dhcp")
m:chain("firewall")
m:chain("wireless")
m:chain("opennds")

-- CBI discards the return value from UCI apply(). Use a per-Map cursor proxy
-- to retain the exact token returned by this Apply, without monkey-patching
-- the shared luci.model.uci module or claiming another tab's transaction.
local openlink_base_cursor = m.uci
local openlink_cursor_proxy = setmetatable({}, { __index = openlink_base_cursor })
openlink_cursor_proxy.apply = function(_, rollback)
    if m.openlink_r15_block_apply then
        return false, "OpenLink Apply was blocked because unrelated UCI changes are pending"
    end

    if m.openlink_r15_fast_apply then
        local committed, commit_error =
            openlink_transaction.commit_policy_only(openlink_base_cursor)
        m.openlink_r15_apply_success = committed == true
        m.openlink_r15_apply_error = commit_error
        return committed, commit_error
    end

    local result, err = openlink_base_cursor.apply(openlink_base_cursor, rollback)
    if rollback == true then
        m.openlink_r15_apply_token = type(result) == "string" and result or nil
    end
    return result, err
end
m.uci = openlink_cursor_proxy

local OPENLINK_TRANSACTION_CONFIGS = {
    "openlink", "network", "dhcp", "firewall", "wireless", "opennds"
}
local OPENLINK_SYSTEM_SESSION = "00000000000000000000000000000000"

local function openlink_read_rollback_record()
    local result = util.ubus("session", "get", {
        ubus_rpc_session = OPENLINK_SYSTEM_SESSION,
        keys = { "rollback" }
    })
    if type(result) == "table" and type(result.values) == "table" and
        type(result.values.rollback) == "table" then
        return result.values.rollback
    end
    return nil
end

local function openlink_revert_transaction(cursor)
    for _, config in ipairs(OPENLINK_TRANSACTION_CONFIGS) do
        cursor:revert(config)
    end
end

local function openlink_has_changes(changes)
    if type(changes) ~= "table" then return true end
    for _, records in pairs(changes) do
        if type(records) == "table" and #records > 0 then return true end
    end
    return false
end

local function openlink_find_foreign_changes(changes)
    if type(changes) ~= "table" then
        return "unknown"
    end
    for config, records in pairs(changes) do
        if config ~= "openlink" and type(records) == "table" and #records > 0 then
            return tostring(config)
        end
    end
    return nil
end

local initial_changes = uci:changes()
local preexisting_pending = openlink_has_changes(initial_changes)
local pending, pending_seconds, pending_sid, pending_token = uci:rollback_pending()
local pending_record = pending and openlink_read_rollback_record() or nil

m.openlink_r15_pending = false
m.openlink_r15_pending_seconds = nil
m.openlink_r15_blocked = false
m.openlink_r15_preexisting_pending = preexisting_pending

if preexisting_pending then
    m.save = false
    m.pageaction = false
    m.message = translate(
        "Other unsaved router configuration changes are pending in this LuCI session. Apply or revert them separately, then reopen OpenLink."
    )
elseif pending then
    if pending_record and pending_record.owner == "openlink" and
        pending_record.session == pending_sid and
        pending_sid == dispatcher.context.authsession and
        pending_record.token == pending_token then
        m.openlink_r15_pending = true
        m.openlink_r15_pending_seconds = pending_seconds
        m.save = false
        m.pageaction = false
        m.message = translate(
            "OpenLink has a configuration transaction awaiting confirmation. Confirm it before making further changes."
        )
    else
        m.openlink_r15_blocked = true
        m.save = false
        m.pageaction = false
        m.message = translate(
            "Another LuCI configuration transaction is awaiting confirmation. OpenLink changes are disabled until it is confirmed or rolled back."
        )
    end
end

-- This banner is rendered by the package's own CBI model. It links to a
-- package-local confirmation page; it does not change global LuCI templates.
local transaction_notice_sec = m:section(SimpleSection)
local transaction_notice = transaction_notice_sec:option(DummyValue, "_transaction_notice", "")
transaction_notice.rawhtml = true
transaction_notice.cfgvalue = function()
    if m.openlink_r15_pending then
        local url = dispatcher.build_url("admin", "services", "openlink", "confirm")
        local seconds = math.max(0, math.floor(tonumber(m.openlink_r15_pending_seconds) or 0))
        return '<div role="alert" style="padding:14px;margin:8px 0;border-left:4px solid #d97706;background:var(--background-color);">' ..
            '<strong>' .. translate("Configuration awaiting confirmation") .. '</strong>' ..
            '<p>' .. translate("Verify that the router and portal are still reachable, then confirm or roll back the changes.") .. '</p>' ..
            '<p>' .. translate("Automatic rollback in") .. ' ' .. tostring(seconds) .. ' ' .. translate("seconds") .. '.</p>' ..
            '<a class="btn cbi-button cbi-button-apply" href="' .. url .. '">' ..
            translate("Review and Confirm Changes") .. '</a></div>'
    elseif m.openlink_r15_blocked then
        return '<div role="alert" class="alert-message warning">' ..
            translate("A different router configuration transaction is pending. OpenLink editing is temporarily disabled.") ..
            '</div>'
    end
    return ""
end

-- Recheck the shared LuCI UCI session immediately before parsing this form.
-- If another application staged a package delta after this page was opened,
-- do not let an OpenLink Apply commit those unrelated changes.
m.on_parse = function(self)
    local foreign = openlink_find_foreign_changes(self.uci:changes())
    if foreign then
        self.save = false
        self.readinput = false
        self.pageaction = false
        self.openlink_r15_foreign_pending = true
        self.openlink_r15_block_apply = true
        self.message = translate(
            "Another configuration page has pending changes in %s. OpenLink will not apply those changes; return after resolving them."
        ):format(foreign)
    end
end

-- Display voucher operation feedback after redirect.
local notice_status = luci.http.formvalue("ol_status") or ""
local notice_message = luci.http.formvalue("ol_message") or ""

if notice_status == "success" or notice_status == "error" then
    local notice_sec = m:section(SimpleSection)
    local notice = notice_sec:option(DummyValue, "_voucher_notice", "")
    notice.rawhtml = true
    notice.cfgvalue = function()
        local color = notice_status == "success" and "#18794e" or "#b42318"
        local title = notice_status == "success" and "Success" or "Error"
        local message = tostring(notice_message)
            :gsub("&", "&amp;"):gsub("<", "&lt;"):gsub(">", "&gt;")
            :gsub('"', "&quot;"):gsub("'", "&#39;")
        return '<div role="status" style="padding:12px;margin:8px 0;border-left:4px solid ' ..
            color .. ';background:var(--background-color);">' ..
            '<strong>' .. title .. ':</strong> ' .. message .. '</div>'
    end
end

-- Top Level Admin Button (Reduced gap, clickable URL with explicit color)
local admin_sec = m:section(SimpleSection)
local admin_btn = admin_sec:option(DummyValue, "_admin_top", "")
admin_btn.rawhtml = true
admin_btn.cfgvalue = function()
    local base = openlink_admin_management_base_url()
    if not base then
        return '<div role="alert" style="margin-bottom:5px;padding:12px;border-left:4px solid var(--error);">' ..
            '<strong>' .. translate("HTTPS management was requested, but the bind address is invalid.") .. '</strong> ' ..
            translate("Plain HTTP administrator access is intentionally not offered. Correct the HTTPS settings and restart the voucher backend.") ..
            '</div>'
    end
    local url = base .. "admin/"
    local safe_url = openlink_html_escape(url)
    return '<div style="margin-bottom:5px;padding-bottom:5px;border-bottom:1px solid var(--border-color);width:100%;">' ..
        '<a href="' .. safe_url .. '" target="_blank" rel="noopener noreferrer" class="btn cbi-button cbi-button-positive" style="font-size:1.1em;padding:8px 16px;font-weight:bold;">' .. translate("Open Admin Panel") .. '</a>' ..
        '<p class="cbi-value-description" style="margin-top:5px;font-size:1em;">URL: <a href="' .. safe_url .. '" target="_blank" rel="noopener noreferrer" style="color:#4da6ff;text-decoration:underline;"><code style="color:inherit;background:none;border:0;padding:0;">' .. safe_url .. '</code></a></p></div>'
end

s = m:section(TypedSection, "settings")
s.anonymous = true
s.addremove = false

-- ==========================================
-- TAB: Payment Providers
-- Merchant credentials are configured in the authenticated HTTPS admin app.
-- They are never written to UCI or stored on the router.
-- ==========================================
s:tab("payments", translate("Payments & Providers"))
o = s:taboption("payments", DummyValue, "_payment_provider_manager", "")
o.rawhtml = true
o.cfgvalue = function()
    local base = openlink_admin_management_base_url()
    if not base then
        return '<div role="alert" class="alert-message warning">' ..
            translate("Configure a valid HTTPS administrator bind before opening payment-provider settings.") ..
            '</div>'
    end
    local url = openlink_html_escape(base .. "admin/?page=payments")
    return '<div style="max-width:760px;padding:16px;border:1px solid var(--border-color);border-radius:8px;">' ..
        '<h3 style="margin-top:0;">' .. translate("Payment provider management") .. '</h3>' ..
        '<p>' .. translate("Configure SSLCOMMERZ hosted or Invoice/Bangla QR checkout, bKash, PayStation, shurjoPay, PortPos, aamarPay and Rocket Bill Pay from the authenticated OpenLink Payments page.") .. '</p>' ..
        '<p>' .. translate("Each provider has separate sandbox and live credentials. Merchant secrets are sent over HTTPS to the hosted broker and stored encrypted there; LuCI never writes them to router UCI.") .. '</p>' ..
        '<a class="btn cbi-button cbi-button-positive" href="' .. url .. '" target="_blank" rel="noopener noreferrer">' ..
        translate("Open Payment & Provider Manager") .. '</a>' ..
        '<p class="cbi-value-description" style="margin-top:12px;">' ..
        translate("Keep live payment plans disabled until the provider-authorized sandbox checkout, payment verification and settlement checks have passed.") ..
        '</p></div>'
end

-- ==========================================
-- TAB 1: General Settings
-- ==========================================
s:tab("status", translate("Portal Status"))
o = s:taboption("status", DummyValue, "_portal_status", "")
o.rawhtml = true
o.cfgvalue = function()
    local result, status_error = util.ubus("openlink", "get_status", {})

    local function status_color(value)
        if value == "running" or value == "ok" then return "#16a34a" end
        if value == "stopped" or value == "missing" or value == "invalid" then return "#dc2626" end
        return "#d97706"
    end

    local function status_label(value)
        if value == "running" then return translate("Running") end
        if value == "stopped" then return translate("Stopped") end
        if value == "degraded" then return translate("Degraded / Partial") end
        if value == "ok" then return translate("OK") end
        if value == "missing" then return translate("Missing") end
        if value == "invalid" then return translate("Invalid") end
        return translate("Unknown")
    end

    local function status_row(label, value)
        local safe_label = openlink_html_escape(label)
        local safe_value = openlink_html_escape(status_label(value))
        return '<div style="display:flex; flex-wrap:wrap; justify-content:space-between; gap:8px; padding:10px 12px; border-bottom:1px solid var(--border-color);">' ..
            '<span>' .. safe_label .. '</span><strong style="color:' .. status_color(value) .. ';">' .. safe_value .. '</strong></div>'
    end

    local overall = type(result) == "table" and result.status or "unknown"
    local html = '<div style="max-width:760px;">' ..
        '<h3 style="margin-top:0;">' .. translate("OpenLink Service Health") .. '</h3>' ..
        '<div style="border:1px solid var(--border-color); border-radius:6px; overflow:hidden;">'

    if type(result) == "table" then
        html = html .. status_row(translate("Overall Portal"), overall) ..
            status_row(translate("Voucher Server"), result.voucher_status or "unknown") ..
            status_row(translate("openNDS Gateway"), result.opennds_status or "unknown")
    else
        html = html .. '<div style="padding:12px; color:#d97706;">' ..
            translate("Unable to retrieve service status") .. ': ' ..
            openlink_html_escape(status_error or "ubus status request failed") .. '</div>'
    end

    local records, database_state = openlink_voucher_snapshot()
    local database_detail = translate("Voucher database is not readable")
    if database_state == "ok" then
        database_detail = string.format(translate("Readable (%d vouchers)"), #records)
    elseif database_state == "invalid" then
        database_detail = translate("Voucher database JSON is invalid")
    end

    local settings_state = uci:get("openlink", "settings", "portal_ip") and "ok" or "missing"
    html = html .. status_row(translate("Voucher Database"), database_state)
    html = html .. '<div style="padding:0 12px 10px; color:var(--text-color-secondary); font-size:0.9em;">' ..
        openlink_html_escape(database_detail) .. '</div>'
    html = html .. status_row(translate("OpenLink Configuration"), settings_state)
    html = html .. '</div>'

    local action_url = dispatcher.build_url("admin", "services", "openlink")
    local csrf_token = dispatcher.context and dispatcher.context.authtoken or ""
    local action_script = '<script>function openlinkSubmitStatusAction(action) {' ..
        'if (action !== "start" && action !== "stop") return;' ..
        'var form = document.createElement("form"); form.method = "post"; form.action = ' ..
        openlink_json_for_script(action_url) .. ';' ..
        'var values = { token: ' .. openlink_json_for_script(csrf_token) .. ', do_status_action: action };' ..
        'Object.keys(values).forEach(function(key) { var input = document.createElement("input"); input.type = "hidden"; input.name = key; input.value = values[key]; form.appendChild(input); });' ..
        'document.body.appendChild(form); form.submit(); }</script>'

    html = html .. '<div style="display:flex; flex-wrap:wrap; gap:10px; margin-top:16px;">' ..
        '<button type="button" class="btn cbi-button cbi-button-apply" onclick="openlinkSubmitStatusAction(\'start\')">' .. translate("Start Portal") .. '</button>' ..
        '<button type="button" class="btn cbi-button cbi-button-reset" onclick="openlinkSubmitStatusAction(\'stop\')">' .. translate("Stop Portal") .. '</button></div>' ..
        '<p class="cbi-value-description" style="margin-top:12px;">' ..
        translate("Status is checked once when this tab is rendered. Start and Stop use the existing OpenLink service manager; no polling daemon is used.") .. '</p></div>' ..
        action_script

    return html
end

s:tab("general", translate("General Settings"))

o = s:taboption("general", Flag, "enabled", translate("Enable Portal"))
o.rmempty = false; o.retain = true

o = s:taboption("general", ListValue, "device_identity_mode", translate("Device Identity Policy"))
o:value("browser", translate("Browser only (legacy-compatible)"))
o:value("mac", translate("OpenNDS-observed MAC only"))
o:value("hybrid", translate("Hybrid (browser + OpenNDS MAC)"))
o:value("risk_hybrid", translate("Risk-based Hybrid (browser + MAC + configured verification factors)"))
o.default = "browser"
o.rmempty = false
o.retain = true
o.description = translate("Browser-only (the default) and Hybrid/Risk-based Hybrid reuse the same random 256-bit browser ID stored in this browser's localStorage, so reconnecting with a newly randomized Wi-Fi MAC alone does not create a new device identity. OpenNDS session tokens are saved only as active-session bindings and refreshed on reconnect; the temporary FAS session handle is not a permanent identity. Clearing site storage, private browsing or switching browsers creates a new browser ID. MAC-only mode treats a changed randomized MAC as a new identity; use verified account binding or administrator review when recovery across browser-storage changes is required. MAC-only uses the client MAC reported by OpenNDS; it is not hardware attestation. Hybrid links browser and MAC aliases but rejects conflicts. Each enabled SMS/Google/Facebook factor is a required server-verified check before voucher, trial or provider-pass access. DHCP and coarse browser characteristics are weak review signals only and never grant access. Existing installations remain in Browser-only mode.")
 
o = s:taboption("general", Flag, "identity_review_enabled", translate("Manual Identity Review"))
o.default = "1"
o.rmempty = false
o.retain = true
o.description = translate("Keep a bounded local review queue for missing, failed or conflicting identity checks. Disabling this stops new review records; it does not clear existing records.")

o = s:taboption("general", Flag, "identity_review_popup_enabled", translate("Admin Identity Review Popup"))
o.default = "1"
o.rmempty = false
o.retain = true
o.description = translate("Show an administrator popup and pending-count badge when unresolved identity reviews are detected. It is shown only inside the authenticated admin panel.")

o = s:taboption("general", Flag, "identity_sms_otp_enabled", translate("Require SMS OTP verification"))
o.default = "0"
o.rmempty = false
o.retain = true
o.description = translate("Uses Twilio Verify through the hosted HTTPS identity broker. The hotspot guest must enter an international-format phone number and verify a one-time code. Requires broker-side Twilio API Key and Verify Service configuration. Verification proves temporary control of a phone number, not device ownership.")

o = s:taboption("general", Flag, "identity_google_account_enabled", translate("Require Google account verification"))
o.default = "0"
o.rmempty = false
o.retain = true
o.description = translate("Uses Google OpenID Connect through the hosted HTTPS identity broker. Requires a registered OAuth web client and exact callback URL on the broker. Preauthenticated guests also need the OpenNDS HTTPS FQDN walled garden using dnsmasq-full with nftset support; after reviewing existing entries, run /usr/libexec/openlink-identity-walledgarden enable. The backend refuses OAuth if these prerequisites are missing. Only the verified account subject digest is bound; email and profile details are not requested.")

o = s:taboption("general", Flag, "identity_facebook_account_enabled", translate("Require Facebook account verification"))
o.default = "0"
o.rmempty = false
o.retain = true
o.description = translate("Uses Meta/Facebook Login through the hosted HTTPS identity broker. Requires a registered Meta app and exact callback URL on the broker. Preauthenticated guests also need the OpenNDS HTTPS FQDN walled garden using dnsmasq-full with nftset support; after reviewing existing entries, run /usr/libexec/openlink-identity-walledgarden enable. The backend refuses OAuth if these prerequisites are missing. Only the validated account subject digest is bound; email, friends and unrelated profile details are not requested.")

o = s:taboption("general", Flag, "identity_dhcp_fingerprint_enabled", translate("Collect weak DHCP fingerprint signal"))
o.default = "0"
o.rmempty = false
o.retain = true
o.description = translate("Collects bounded dnsmasq vendor/user-class and requested-option categories for risk review only. It cannot identify hardware, authenticate a user or grant/deny access. To enable the event hook, first review the current DHCP script, then run /usr/libexec/openlink-dhcp-fingerprint-hook enable. The helper saves and chains an existing dhcpscript and can restore it with disable.")

o = s:taboption("general", Flag, "identity_browser_fingerprint_enabled", translate("Allow consent-based coarse browser signal"))
o.default = "0"
o.rmempty = false
o.retain = true
o.description = translate("The guest must explicitly tick a consent box. Only coarse browser family, OS family, language bucket, screen class and CPU class are sent. No Canvas, WebGL, AudioContext, fonts or exact screen dimensions are collected. This remains a weak review signal only.")

o = s:taboption("general", DummyValue, "_identity_optional_factors_status", translate("Identity verification service status"))
o.rawhtml = false
o.cfgvalue = function(self, section)
    local mode = uci:get("openlink", section, "device_identity_mode") or "browser"
    local required = uci:get("openlink", section, "identity_sms_otp_enabled") == "1" or
        uci:get("openlink", section, "identity_google_account_enabled") == "1" or
        uci:get("openlink", section, "identity_facebook_account_enabled") == "1"
    if required and mode ~= "risk_hybrid" then
        return translate("WARNING: A mandatory provider factor is enabled but Device Identity Policy is not Risk-based Hybrid. Access remains blocked until Risk-based Hybrid is restored or the factor is explicitly disabled.")
    end
    return translate("Provider factors require configured hosted-broker credentials and exact callback URLs. Google/Facebook also require the reversible OpenNDS FQDN walled garden and dnsmasq nftset support. Never put provider secrets on this router or in this repository.")
end
o.description = translate("Google/Facebook prove account control; SMS proves temporary phone control. None proves immutable physical-device identity. Obtain informed consent and any legally required parent/guardian consent before enabling personal-data factors.");

-- Administrator credentials are updated through a separate authenticated
-- package-local POST endpoint. They are never written into UCI or held across
-- the checked-Apply confirmation window.
o = s:taboption("general", Value, "_admin_password", translate("Admin Password"))
o.password = true
o.rmempty = true
o.description = translate(
    "Enter a new password, then use Update Password. Passwords are never stored in UCI."
)
o.cfgvalue = function(self, section) return nil end
o.write = function(self, section, value)
    if type(value) == "string" and value ~= "" then
        self:add_error(section, "invalid",
            translate("Use the separate Update Password button; do not submit the password with Save & Apply."))
        return false
    end
    return true
end

local password_action = s:taboption("general", DummyValue, "_admin_password_action", "")
password_action.rawhtml = true
password_action.cfgvalue = function()
    return [[
<button type="button" class="btn cbi-button cbi-button-positive" onclick="openlinkUpdateAdminPassword()">]] ..
        translate("Update Password") .. [[</button>
<span id="openlink-password-result" role="status" style="margin-left:10px;"></span>
<script>
function openlinkUpdateAdminPassword() {
    var field = document.querySelector('[name="cbid.openlink.settings._admin_password"]');
    var token = document.querySelector('input[name="token"]');
    var result = document.getElementById('openlink-password-result');
    if (!field || !token || !token.value || !field.value) {
        if (result) result.textContent = 'Enter a password and reload the page if the session token is missing.';
        return;
    }
    if (field.value.length < 12 || field.value.length > 72 || /[\r\n]/.test(field.value)) {
        if (result) result.textContent = 'Password must be 12-72 bytes and contain no line breaks.';
        return;
    }
    var endpoint = ]] .. json.stringify(dispatcher.build_url("admin", "services", "openlink", "password")) .. [[;
    fetch(endpoint, {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
        body: new URLSearchParams({ token: token.value, password: field.value }).toString()
    }).then(function(response) {
        return response.json().then(function(data) {
            if (!response.ok || !data.success) throw new Error(data.error || 'Password update failed');
            return data;
        });
    }).then(function() {
        field.value = '';
        if (result) result.textContent = 'Administrator password updated.';
    }).catch(function(error) {
        if (result) result.textContent = error.message || 'Password update failed.';
    });
}
</script>
]]
end

o = s:taboption("general", DummyValue, "_admin_https_header", "")
o.rawhtml = true
o.cfgvalue = function()
    return '<h3 style="border-bottom:1px solid var(--border-color);margin-top:20px;padding-bottom:5px;">' ..
        translate("Administrator HTTPS Management") .. '</h3>'
end

o = s:taboption("general", Flag, "admin_https_enabled", translate("Enable HTTPS for Administrator Panel"))
o.default = "0"
o.rmempty = false
o.retain = true
o.description = translate("Disabled by default. When enabled, HTTP /admin/ is blocked and the administrator panel is available only at the HTTPS bind address. FAS and captive portal traffic remains on HTTP port 7891.")

o = s:taboption("general", Value, "admin_https_bind", translate("HTTPS Management Bind (IPv4:Port)"))
o:depends("admin_https_enabled", "1")
o.rmempty = true
o.retain = true
o.placeholder = "192.168.5.1:8443"
o.description = translate("Must exactly match network.lan.ipaddr and be assigned to the router LAN interface. Do not bind to 0.0.0.0, loopback, the guest portal address or the voucher bridge.")
o.validate = function(self, value, section)
    local host, port = tostring(value or ""):match("^([0-9%.]+):([0-9]+)$")
    if not host or #host > 15 then
        return nil, translate("Enter a local IPv4 address and explicit port, for example 192.168.5.1:8443.")
    end
    local octets = 0
    for part in host:gmatch("[0-9]+") do
        local number = tonumber(part)
        if not number or number < 0 or number > 255 then
            return nil, translate("Each IPv4 octet must be between 0 and 255.")
        end
        octets = octets + 1
    end
    local port_number = tonumber(port)
    if octets ~= 4 or not port_number or port_number < 1 or port_number > 65535 or
        host:match("^127%.") or host == "0.0.0.0" then
        return nil, translate("Use a non-loopback IPv4 bind address and a port between 1 and 65535.")
    end
    return host .. ":" .. port
end

o = s:taboption("general", Value, "admin_https_cert", translate("HTTPS Certificate Path"))
o:depends("admin_https_enabled", "1")
o.rmempty = true
o.retain = true
o.placeholder = "/etc/openlink/tls/admin.crt"
o.validate = function(self, value, section)
    if type(value) ~= "string" or value:sub(1, 1) ~= "/" or value:find("[%z\r\n]") then
        return nil, translate("Enter an absolute path to a PEM certificate file.")
    end
    return value
end

o = s:taboption("general", Value, "admin_https_key", translate("HTTPS Private Key Path"))
o:depends("admin_https_enabled", "1")
o.rmempty = true
o.retain = true
o.placeholder = "/etc/openlink/tls/admin.key"
o.validate = function(self, value, section)
    if type(value) ~= "string" or value:sub(1, 1) ~= "/" or value:find("[%z\r\n]") then
        return nil, translate("Enter an absolute path to a PEM private-key file.")
    end
    return value
end

o = s:taboption("general", Value, "admin_https_luci_origin", translate("LuCI HTTPS Origin for Payments"))
o:depends("admin_https_enabled", "1")
o.rmempty = true
o.retain = true
o.placeholder = "https://192.168.5.1"
o.description = translate("Optional exact HTTPS origin of this LuCI interface. It must use the same LAN IPv4 address as the OpenLink HTTPS bind. Leave blank for the default HTTPS origin, or include a custom LuCI port. LuCI itself must already be served over HTTPS.")
o.validate = function(self, value, section)
    if value == nil or value == "" then return "" end
    local host, port = tostring(value):match("^https://([0-9%.]+):([0-9]+)$")
    if not host then host = tostring(value):match("^https://([0-9%.]+)$") end
    local bind = uci:get("openlink", "settings", "admin_https_bind") or ""
    local bind_host = bind:match("^([0-9%.]+):[0-9]+$")
    local port_number = port and tonumber(port) or 443
    local octets = 0
    for part in tostring(host or ""):gmatch("[0-9]+") do
        local number = tonumber(part)
        if not number or number < 0 or number > 255 then return nil, translate("Invalid IPv4 address.") end
        octets = octets + 1
    end
    if not host or host ~= bind_host or octets ~= 4 or not port_number or port_number < 1 or port_number > 65535 or
        host:match("^127%.") or host == "0.0.0.0" then
        return nil, translate("Enter an HTTPS origin on the same LAN IPv4 address as the HTTPS management bind.")
    end
    return "https://" .. host .. (port_number == 443 and "" or (":" .. tostring(port_number)))
end

o = s:taboption("general", DummyValue, "_admin_https_restart_notice", "")
o.rawhtml = true
o.cfgvalue = function()
    return '<div style="padding:10px;margin:8px 0;border-left:4px solid var(--warning);background:var(--background-color);">' ..
        '<strong>' .. translate("Backend restart required.") .. '</strong> ' ..
        translate("After Save & Apply is confirmed, restart only the OpenLink backend from a trusted SSH session with /etc/init.d/voucher restart. OpenNDS is not restarted. If HTTPS settings are invalid, the portal remains available but HTTP administrator access remains blocked; repair the certificate or bind over SSH.") ..
        '</div>'
end

o = s:taboption("general", Value, "port", translate("Portal Port"))
o.default = "7891"; o.datatype = "port"; o.retain = true
o.description = translate("This release uses a fixed backend and FAS port (7891). Only 7891 is supported.")

o = s:taboption("general", ListValue, "theme", translate("Portal Theme"))
o:value("default", translate("Default Theme"))
o:value("modern", translate("Modern Theme"))
o:value("corporate", translate("Corporate Theme"))
o:value("music", translate("Music Theme"))
o:value("bangla-business", translate("Bangla Business / Service Center Theme"))
o.default = "modern"; o.retain = true


o = s:taboption("general", DummyValue, "_music_audio_upload", translate("Music Theme Audio"))
o.rawhtml = true
o.cfgvalue = function()
    local path = "/www/voucher/music.mp3"
    local stat = fs.lstat(path)
    local installed = stat and stat.type == "reg"
    local size_text = installed and string.format("Installed MP3: %d bytes.", tonumber(stat.size) or 0) or
        translate("No MP3 is installed. The Music Theme will be visual-only until an audio file is uploaded.")
    local selected_theme = uci:get("openlink", "settings", "theme") or "default"
    local theme_text = selected_theme == "music" and
        translate("Music Theme is selected; new portal page loads will use this track.") or
        translate("Music Theme is not selected. Choose Music Theme above and Save & Apply to use this track.")
    local endpoint = openlink_html_escape(dispatcher.build_url("admin", "services", "openlink", "music"))
    local token = openlink_html_escape(dispatcher.context.authtoken or "")
    local remove_style = installed and "" or "display:none;"
    return '<div id="openlink-music-audio" data-endpoint="' .. endpoint .. '" style="padding:12px;margin:8px 0;border:1px solid var(--border-color);border-radius:8px;">' ..
        '<p><strong>' .. translate("Upload a background track for the Music Theme") .. '</strong></p>' ..
        '<p>' .. translate("MP3 only, maximum 5 MiB. Uploading replaces the current track and applies it immediately for new portal loads. No router reboot or service restart is needed.") .. '</p>' ..
        '<p>' .. size_text .. ' ' .. theme_text .. '</p>' ..
        '<input type="hidden" id="openlink-music-token" value="' .. token .. '">' ..
        '<div style="display:flex;flex-wrap:wrap;gap:8px;align-items:center;">' ..
        '<input type="file" id="openlink-music-file" accept=".mp3,audio/mpeg">' ..
        '<button type="button" class="cbi-button cbi-button-action" id="openlink-music-upload">' .. translate("Upload and Apply MP3") .. '</button>' ..
        '<button type="button" class="cbi-button" id="openlink-music-remove" style="' .. remove_style .. '">' .. translate("Remove Audio") .. '</button>' ..
        '</div>' ..
        '<p id="openlink-music-status" role="status" aria-live="polite" style="margin-top:8px;"></p>' ..
        '</div>' ..
        '<script>(function(){' ..
        'var root=document.getElementById("openlink-music-audio");' ..
        'if(!root||root.dataset.bound==="1")return;root.dataset.bound="1";' ..
        'var input=document.getElementById("openlink-music-file");' ..
        'var token=document.getElementById("openlink-music-token");' ..
        'var upload=document.getElementById("openlink-music-upload");' ..
        'var remove=document.getElementById("openlink-music-remove");' ..
        'var status=document.getElementById("openlink-music-status");' ..
        'async function send(action){' ..
        'var data=new FormData();data.append("token",token.value);data.append("music_action",action);' ..
        'if(action==="upload"){var file=input.files&&input.files[0];if(!file){status.textContent="Choose an MP3 file first.";return;}data.append("music_file",file,file.name);}' ..
        'upload.disabled=true;remove.disabled=true;status.textContent="Uploading...";' ..
        'try{var response=await fetch(root.dataset.endpoint,{method:"POST",credentials:"same-origin",body:data});' ..
        'var result=await response.json();if(!response.ok||!result||result.success!==true)throw new Error(result&&result.message?result.message:"Music audio operation failed.");' ..
        'status.textContent=result.message||"Music audio updated.";if(action==="upload"){input.value="";remove.style.display="";}' ..
        'else{remove.style.display="none";}' ..
        '}catch(error){status.textContent=error&&error.message?error.message:"Music audio operation failed";' ..
        '}finally{upload.disabled=false;remove.disabled=false;}}' ..
        'upload.addEventListener("click",function(){send("upload");});' ..
        'remove.addEventListener("click",function(){if(window.confirm("Remove the installed Music Theme audio?"))send("remove");});' ..
        '})();</script>'
end


o = s:taboption("general", DummyValue, "_hdr_timeout", "")
o.rawhtml = true
o.cfgvalue = function() return '<h3 style="border-bottom:1px solid var(--border-color); margin-top:20px; padding-bottom:5px;">' .. translate("Timeouts & Limits") .. '</h3>' end

o = s:taboption("general", Value, "authidletimeout", translate("Inactivity Timeout (mins)"))
o.default = "120"; o.datatype = "range(1, 1440)"; o.retain = true
o = s:taboption("general", Value, "sessiontimeout", translate("Forced Session Timeout (mins)"))
o.default = "1440"; o.datatype = "range(1, 10080)"; o.retain = true
o = s:taboption("general", Value, "preauthidletimeout", translate("Pre-Auth Idle Timeout (mins)"))
o.default = "30"; o.datatype = "range(1, 1440)"; o.retain = true
o = s:taboption("general", Value, "checkinterval", translate("Check Interval (secs)"))
o.default = "60"; o.datatype = "range(10, 3600)"; o.retain = true
o = s:taboption("general", Value, "maxclients", translate("Max Concurrent Clients"))
o.default = "250"; o.datatype = "range(1, 1000)"; o.retain = true
o = s:taboption("general", Value, "leasetime", translate("DHCP Lease Time"))
o.default = "12h"; o.retain = true
o = s:taboption("general", Flag, "disable_ipv6", translate("Disable IPv6 on Portal Interface"))
o.default = "1"; o.retain = true

o = s:taboption("general", DummyValue, "_hdr_dhcp", "")
o.rawhtml = true
o.cfgvalue = function() return '<h3 style="border-bottom:1px solid var(--border-color); margin-top:20px; padding-bottom:5px;">' .. translate("DHCP & Firewall") .. '</h3>' end

o = s:taboption("general", Flag, "dhcp_enabled", translate("Enable DHCP Server"))
o.default = "1"; o.retain = true
o = s:taboption("general", Value, "dhcp_start", translate("DHCP Start IP"))
o.default = "192.168.254.100"; o.datatype = "ipaddr"; o:depends("dhcp_enabled", "1"); o.retain = true
o = s:taboption("general", Value, "dhcp_limit", translate("DHCP Limit"))
o.default = "150"; o.datatype = "range(1, 250)"; o:depends("dhcp_enabled", "1"); o.retain = true
o = s:taboption("general", Value, "dns1", translate("Primary DNS"))
o.default = "8.8.8.8"; o.datatype = "ipaddr"; o.retain = true
o.description = translate("Used for guest clients while local portal hostname mode is disabled. When hostname mode is enabled, DHCP advertises the router as DNS so the local hostname resolves; the router uses its configured upstream DNS.")
o = s:taboption("general", Value, "dns2", translate("Secondary DNS"))
o.default = "8.8.4.4"; o.datatype = "ipaddr"; o.retain = true
o.description = translate("Not advertised to guest clients while local portal hostname mode is enabled. Disable hostname mode to restore the configured DNS1/DNS2 client settings.")
o = s:taboption("general", Flag, "fw_forward", translate("Allow Forwarding to WAN"))
o.default = "1"; o.retain = true

-- ==========================================
-- TAB 2: Network & Wireless
-- ==========================================
s:tab("network", translate("Network & Wireless"))

o = s:taboption("network", Flag, "auto_bridge", translate("Auto-Create Bridge Interface"))
o.default = "1"; o.retain = true
o = s:taboption("network", Value, "interface", translate("Gateway Interface"))
o.default = "br-voucher"; o.rmempty = false; o.retain = true
o = s:taboption("network", Value, "portal_ip", translate("Portal IP Address"))
o.default = "192.168.254.1"; o.datatype = "ipaddr"; o.retain = true

o = s:taboption("network", Flag, "guest_isolation_enabled", translate("Guest Network Isolation"))
o.default = "0"; o.rmempty = false; o.retain = true
o.description = translate("Blocks guest access to private IPv4/IPv6 networks and router administration. DNS, DHCP, OpenNDS and the OpenLink portal remain reachable. Explicitly bound existing AP sections must already have Wi-Fi client isolation enabled; OpenLink will not silently change a user-owned AP's radio settings.")
o = s:taboption("network", Flag, "portal_hostname_enabled", translate("Use a Local Portal Hostname"))
o.default = "0"; o.rmempty = false; o.retain = true
o.description = translate("Optional customer portal DNS alias. When enabled, guest clients use the router for DNS so the local name resolves. The current IP address remains the fallback. This is HTTP and does not enable HTTPS.")
o = s:taboption("network", Value, "portal_hostname", translate("Portal Hostname"))
o.default = "hotspot.home.arpa"; o.maxlength = 253; o.rmempty = false; o.retain = true
o:depends("portal_hostname_enabled", "1")
o.description = translate("Suggested local name: hotspot.home.arpa. Do not use .local because it is reserved for multicast DNS. You may use a DNS name in a domain you control. Local hostname mode requires OpenLink guest DHCP/DNS to be enabled.")
o.validate = function(self, value)
    local normalized = tostring(value or ""):lower()
    if not openlink_transaction.valid_portal_hostname(normalized) then
        return nil, translate("Enter a valid fully qualified hostname. Do not enter an IP, URL, port, localhost or .local name.")
    end
    return normalized
end
o = s:taboption("network", Value, "netmask", translate("Subnet Mask"))
o.default = "255.255.255.0"; o.datatype = "ipaddr"; o.retain = true

o = s:taboption("network", Flag, "voucher_2g", translate("Enable 2.4 GHz SSID"))
o.default = "1"; o.retain = true
o = s:taboption("network", Value, "voucher_ssid_2g", translate("2.4 GHz SSID Name"))
o.default = "OpenLink_Voucher_2G"; o:depends("voucher_2g", "1"); o.rmempty = false; o.retain = true
o = s:taboption("network", Value, "voucher_bind_2g", translate("Bind Existing 2.4 GHz AP Section"))
o.optional = true; o.rmempty = true; o.maxlength = 15; o:depends("voucher_2g", "1"); o.retain = true
o.description = translate("Leave blank to create/use the dedicated OpenLink SSID. To bind an existing AP, enter its wireless UCI section name; it must already be an enabled AP attached to network voucher on the 2.4 GHz radio. LAN/WAN SSIDs are refused and never reassigned.")

o = s:taboption("network", Flag, "voucher_5g", translate("Enable 5 GHz SSID"))
o.default = "1"; o.retain = true
o = s:taboption("network", Value, "voucher_ssid_5g", translate("5 GHz SSID Name"))
o.default = "OpenLink_Voucher_5G"; o:depends("voucher_5g", "1"); o.rmempty = false; o.retain = true
o = s:taboption("network", Value, "voucher_bind_5g", translate("Bind Existing 5 GHz AP Section"))
o.optional = true; o.rmempty = true; o.maxlength = 15; o:depends("voucher_5g", "1"); o.retain = true
o.description = translate("Leave blank to create/use the dedicated OpenLink SSID. To bind an existing AP, enter its wireless UCI section name; it must already be an enabled AP attached to network voucher on the 5 GHz radio. LAN/WAN SSIDs are refused and never reassigned.")

o = s:taboption("network", ListValue, "voucher_encryption", translate("Wireless Security"))
o:value("none", translate("None (Open)"))
o:value("psk2", translate("WPA2-PSK"))
o:value("sae", translate("WPA3-SAE"))
o.default = "psk2"; o.rmempty = false; o.retain = true
o = s:taboption("network", Value, "voucher_key_2g", translate("2.4 GHz Password"))
o.password = true; o:depends("voucher_encryption", "psk2"); o:depends("voucher_encryption", "sae"); o.retain = true
o = s:taboption("network", Value, "voucher_key_5g", translate("5 GHz Password"))
o.password = true; o:depends("voucher_encryption", "psk2"); o:depends("voucher_encryption", "sae"); o.retain = true

o = s:taboption("network", Value, "download_limit", translate("Download Limit (kbit/s, 0 = unlimited)"))
o.default = "0"; o.datatype = "uinteger"; o.retain = true
o = s:taboption("network", Value, "upload_limit", translate("Upload Limit (kbit/s, 0 = unlimited)"))
o.default = "0"; o.datatype = "uinteger"; o.retain = true

o = s:taboption("network", Flag, "hotspot_ttl_enabled", translate("Enable Hotspot IPv4 TTL / IPv6 Hop Limit"))
o.default = "0"; o.rmempty = false; o.retain = true
o.description = translate("Optional hop-count normalization on forwarded traffic through the OpenLink gateway interface only. Disabled by default. This is a packet-handling setting, not device identification, authentication, or a security boundary.")
o = s:taboption("network", Value, "hotspot_ipv4_ttl", translate("IPv4 TTL Value"))
o.default = "64"; o.datatype = "range(1,255)"; o.rmempty = false; o:depends("hotspot_ttl_enabled", "1"); o.retain = true
o = s:taboption("network", Value, "hotspot_ipv6_hoplimit", translate("IPv6 Hop Limit Value"))
o.default = "64"; o.datatype = "range(1,255)"; o.rmempty = false; o:depends("hotspot_ttl_enabled", "1"); o.retain = true
o = s:taboption("network", ListValue, "hotspot_ttl_direction", translate("Traffic Direction"))
o:value("guest_to_uplink", translate("Guest to upstream"))
o:value("uplink_to_guest", translate("Upstream to guest"))
o:value("both", translate("Both directions"))
o.default = "both"; o.rmempty = false; o:depends("hotspot_ttl_enabled", "1"); o.retain = true

-- ==========================================
-- TAB 3: Free Internet Trial
-- ==========================================
s:tab("trial", translate("Free Internet Trial"))

o = s:taboption("trial", Flag, "free_trial_enabled", translate("Enable Free Internet Trial"))
o.default = "0"; o.rmempty = false; o.retain = true
o.description = translate("Allow each new browser identity to claim one free trial. Disabling this blocks new trial claims.")

o = s:taboption("trial", Value, "free_trial_duration", translate("Trial Duration (minutes)"))
o.default = "5"; o.datatype = "range(1, 35791394)"; o.rmempty = false; o.retain = true

o = s:taboption("trial", Value, "free_trial_upload_rate", translate("Trial Upload Limit (kbit/s, 0 = unlimited)"))
o.default = "0"; o.datatype = "uinteger"; o.rmempty = false; o.retain = true

o = s:taboption("trial", Value, "free_trial_download_rate", translate("Trial Download Limit (kbit/s, 0 = unlimited)"))
o.default = "0"; o.datatype = "uinteger"; o.rmempty = false; o.retain = true

o = s:taboption("trial", Value, "free_trial_data_limit", translate("Trial Total Data Limit (MB, 0 = unlimited)"))
o.default = "0"; o.datatype = "range(0, 2147483647)"; o.rmempty = false; o.retain = true
o.description = translate("Combined upload + download allowance for this one-time trial claim. Enforced by a single nftables quota counter; no polling daemon.")

-- ==========================================
-- TAB 4: Provider Contact Pass
-- ==========================================
s:tab("provider_pass", translate("Provider Contact Pass"))

o = s:taboption("provider_pass", Flag, "provider_pass_enabled", translate("Enable Provider Contact Pass"))
o.default = "0"; o.rmempty = false; o.retain = true
o.description = translate("Allow a browser identity to claim a separate general-internet pass. This is independent of vouchers and the free trial.")

o = s:taboption("provider_pass", Value, "provider_pass_duration", translate("Provider Pass Duration (minutes)"))
o.default = "5"; o.datatype = "range(1, 35791394)"; o.rmempty = false; o.retain = true

o = s:taboption("provider_pass", ListValue, "provider_pass_renewal", translate("Renewal Policy"))
o:value("once", translate("Once (lifetime)"))
o:value("daily", translate("Once per local calendar day"))
o:value("monthly", translate("Once per local calendar month"))
o:value("yearly", translate("Once per local calendar year"))
o:value("interval", translate("Custom interval"))
o.default = "once"; o.rmempty = false; o.retain = true
o.description = translate("Custom intervals are measured from the previous successful claim. Existing daily/monthly/yearly policies keep their local calendar behavior.")

o = s:taboption("provider_pass", Value, "provider_pass_renewal_interval", translate("Custom Renewal Interval"))
o.default = "1"; o.datatype = "range(1, 10000)"; o.rmempty = false; o.retain = true
o:depends("provider_pass_renewal", "interval")
o.description = translate("Number of units between claims (1–10000).")

o = s:taboption("provider_pass", ListValue, "provider_pass_renewal_unit", translate("Custom Renewal Unit"))
o:value("minutes", translate("Minutes"))
o:value("hours", translate("Hours"))
o:value("days", translate("Days"))
o:value("weeks", translate("Weeks"))
o:value("months", translate("Months"))
o:value("years", translate("Years"))
o.default = "days"; o.rmempty = false; o.retain = true
o:depends("provider_pass_renewal", "interval")

o = s:taboption("provider_pass", Value, "provider_pass_upload_rate", translate("Provider Pass Upload Limit (kbit/s)"))
o.default = "0"; o.datatype = "uinteger"; o.rmempty = false; o.retain = true
o.description = translate("Enter 0 for unlimited or a positive upload rate in kbit/s.")

o = s:taboption("provider_pass", Value, "provider_pass_download_rate", translate("Provider Pass Download Limit (kbit/s)"))
o.default = "0"; o.datatype = "uinteger"; o.rmempty = false; o.retain = true
o.description = translate("Enter 0 for unlimited or a positive download rate in kbit/s.")

o = s:taboption("provider_pass", Value, "provider_pass_data_limit", translate("Provider Pass Total Data Limit (MB, 0 = unlimited)"))
o.default = "0"; o.datatype = "range(0, 2147483647)"; o.rmempty = false; o.retain = true
o.description = translate("Combined upload + download allowance for each successfully renewed pass period. Enforced by a single nftables quota counter; no polling daemon.")

-- ==========================================
-- TAB 5: Provider Information & Payments
-- ==========================================
s:tab("provider_info", translate("Provider Information & Payments"))

o = s:taboption("provider_info", Flag, "provider_info_enabled", translate("Display Provider Contact Information"))
o.default = "0"; o.rmempty = false; o.retain = true
o.description = translate("Show the provider details below on the customer portal.")

o = s:taboption("provider_info", Value, "provider_business_name", translate("Provider / Business Name"))
o.maxlength = 128; o.rmempty = true; o.retain = true

o = s:taboption("provider_info", Value, "provider_tagline", translate("Business Tagline"))
o.maxlength = 160; o.rmempty = true; o.retain = true
o.description = translate("Shown on the Bangla Business portal theme.")

o = s:taboption("provider_info", Value, "provider_address", translate("Business Address"))
o.maxlength = 160; o.rmempty = true; o.retain = true

o = s:taboption("provider_info", Value, "provider_opening_hours", translate("Opening Hours"))
o.maxlength = 160; o.rmempty = true; o.retain = true

o = s:taboption("provider_info", TextValue, "provider_services", translate("Services Offered"))
o.rows = 6; o.wrap = "soft"; o.rmempty = true; o.retain = true
o.description = translate("Enter one service per line, for example: Computer typing, Photocopy, Lamination, Online form assistance, Passport photo or Studio service.")

o = s:taboption("provider_info", Value, "provider_contact_email", translate("Contact Email"))
o.maxlength = 160; o.rmempty = true; o.retain = true

o = s:taboption("provider_info", Value, "provider_contact_phone", translate("Contact Phone"))
o.maxlength = 64; o.rmempty = true; o.retain = true

o = s:taboption("provider_info", Value, "provider_whatsapp", translate("WhatsApp Contact"))
o.maxlength = 64; o.rmempty = true; o.retain = true

o = s:taboption("provider_info", Flag, "provider_payment_enabled", translate("Display Manual Payment Details"))
o.default = "0"; o.rmempty = false; o.retain = true
o.description = translate("Display the payment details below as manual instructions only. No automatic payment verification is performed.")

o = s:taboption("provider_info", Value, "provider_bkash", translate("bKash Payment Details"))
o.maxlength = 128; o.rmempty = true; o.retain = true

o = s:taboption("provider_info", Value, "provider_nagad", translate("Nagad Payment Details"))
o.maxlength = 128; o.rmempty = true; o.retain = true

o = s:taboption("provider_info", Value, "provider_rocket", translate("Rocket Payment Details"))
o.maxlength = 128; o.rmempty = true; o.retain = true

o = s:taboption("provider_info", TextValue, "provider_payment_instructions", translate("Manual Payment Instructions"))
o.rows = 4; o.wrap = "soft"; o.rmempty = true; o.retain = true
o.description = translate("Optional instructions for customers. Text is displayed as plain text, not interpreted as HTML.")

local provider_copy_note = s:taboption("provider_info", DummyValue, "_provider_copy_note", "")
provider_copy_note.rawhtml = true
provider_copy_note.cfgvalue = function()
    local admin_base = nil
    if uci:get("openlink", "settings", "admin_https_enabled") == "1" then
        admin_base = openlink_admin_management_base_url()
    end
    local payment_url = admin_base and (admin_base .. "admin/payment-plans.html") or nil
    local note = '<p style="padding:10px;border-left:3px solid var(--primary-color);background:var(--background-color-high);">' ..
        openlink_html_escape(translate("Enabled provider and payment fields are displayed publicly on the customer portal with individual Copy buttons. Never enter payment PINs, passwords, private API credentials or one-time codes here.")) ..
        '</p>'
    local payments_luci_url = dispatcher.build_url("admin", "services", "openlink", "payments")
    note = note .. '<div style="padding:12px;margin:10px 0;border:1px solid var(--border-color);border-radius:8px;">' ..
        '<strong>' .. openlink_html_escape(translate("Payments & Providers")) .. '</strong>' ..
        '<p>' .. openlink_html_escape(translate("Open the authenticated payment and provider manager embedded inside LuCI. Merchant credentials remain encrypted by the hosted broker and are not stored in router UCI.")) .. '</p>' ..
        '<a class="btn cbi-button cbi-button-positive" href="' .. openlink_html_escape(payments_luci_url) .. '">' ..
        openlink_html_escape(translate("Open Payments & Providers")) .. '</a></div>'
    if payment_url then
        note = note .. '<div style="padding:12px;margin:10px 0;border:1px solid var(--border-color);border-radius:8px;">' ..
            '<strong>' .. openlink_html_escape(translate("Online payment plans")) .. '</strong>' ..
            '<p>' .. openlink_html_escape(translate("Manage fixed BDT prices and the voucher terms customers can purchase. This page is separate from manual bKash/Nagad/Rocket payment details.")) .. '</p>' ..
            '<a class="btn cbi-button cbi-button-positive" href="' .. openlink_html_escape(payment_url) .. '" target="_blank" rel="noopener noreferrer">' ..
            openlink_html_escape(translate("Manage Online Payment Plans")) .. '</a></div>'
    else
        note = note .. '<p class="alert-message warning">' ..
            openlink_html_escape(translate("Configure a valid administrator HTTPS bind to open the online payment plan manager.")) ..
            '</p>'
    end
    return note
end

-- ==========================================
-- TAB 6: Vouchers List
-- ==========================================
s:tab("vouchers_list", translate("Vouchers List"))

o = s:taboption("vouchers_list", DummyValue, "_auto_switch", "")
o.rawhtml = true
o.cfgvalue = function()
    if edit_id ~= "" then
        return '<script>document.addEventListener("DOMContentLoaded",function(){var tabs=document.querySelectorAll(".cbi-tabmenu li a");for(var i=0;i<tabs.length;i++){if(tabs[i].innerHTML.indexOf("Voucher Management")>-1){tabs[i].click();break;}}});</script>'
    end
    return ""
end

o = s:taboption("vouchers_list", DummyValue, "_table", "")
o.rawhtml = true
o.cfgvalue = function()
    local vouchers = openlink_voucher_snapshot()
    local voucher_rows = openlink_voucher_list.with_serials(vouchers)
    local vouchers_json = openlink_json_for_script(vouchers)
    local portal_ip = uci:get("openlink", "settings", "portal_ip") or "192.168.254.1"
    local portal_port = uci:get("openlink", "settings", "port") or "7891"
    local portal_base = openlink_portal_base_url()
    local admin_base = openlink_admin_management_base_url() or ""
    local portal_base_json = openlink_json_for_script(portal_base)
    local admin_base_json = openlink_json_for_script(admin_base)

    local js = string.format([[
    <script src="/luci-static/resources/openlink/qrcode.js"></script>
    <script>
    var allVouchers = %s;
    var openlinkPortalBase = %s;
    var openlinkAdminBase = %s;
    function openlinkRenderHelpQr(elementId, value, label) {
        var container = document.getElementById(elementId);
        if (!container) return;

        container.textContent = '';

        try {
            if (typeof qrcode !== 'function')
                throw new Error('Local QR library is unavailable');

            var qr = qrcode(0, 'M');
            qr.addData(String(value));
            qr.make();

            var image = document.createElement('img');
            image.alt = label;
            image.width = 176;
            image.height = 176;
            image.style.maxWidth = '100%%';
            image.style.height = 'auto';
            image.style.display = 'block';
            image.style.margin = '0 auto';
            image.src = qr.createDataURL(4, 4);

            container.appendChild(image);

            var caption = document.createElement('p');
            caption.textContent = label;
            caption.style.marginTop = '8px';
            container.appendChild(caption);
        } catch (error) {
            var message = document.createElement('span');
            message.textContent = 'QR code unavailable: ' +
                (error && error.message ? error.message : 'generation failed');
            container.appendChild(message);
            console.error('OpenLink QR:', error);
        }
    }

    function openlinkInitializeHelpQrs() {
        openlinkRenderHelpQr(
            'openlink-portal-help-qr',
            openlinkPortalBase,
            'Scan to open the captive portal'
        );

        var adminQr = document.getElementById('openlink-admin-help-qr');
        if (!openlinkAdminBase) {
            if (adminQr) adminQr.textContent = 'Admin QR unavailable: configure a valid HTTPS management bind.';
        } else {
            openlinkRenderHelpQr(
                'openlink-admin-help-qr',
                openlinkAdminBase + 'admin/',
                'Scan to open the administrator login'
            );
        }
    }

    function openlinkSetupHelpQrRefresh() {
        openlinkInitializeHelpQrs();
        var helpTab = document.querySelector('li[data-tab="help"] a');
        if (helpTab) {
            helpTab.addEventListener('click', function() {
                window.setTimeout(openlinkInitializeHelpQrs, 100);
            });
        }
    }

    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', openlinkSetupHelpQrRefresh);
    } else {
        openlinkSetupHelpQrRefresh();
    }
    function submitOpenLinkAction(fields) {
        var tokenNode = document.querySelector('input[name="token"]');
        if (!tokenNode || !tokenNode.value) {
            alert('Your LuCI session token is missing. Reload this page and try again.');
            return false;
        }

        var form = document.createElement('form');
        form.method = 'POST';
        form.action = window.location.pathname + window.location.search;

        var addField = function(name, value) {
            var input = document.createElement('input');
            input.type = 'hidden';
            input.name = name;
            input.value = String(value);
            form.appendChild(input);
        };

        addField('token', tokenNode.value);
        addField('cbi.submit', '1');
        Object.keys(fields).forEach(function(key) {
            addField(key, fields[key]);
        });

        document.body.appendChild(form);
        form.submit();
        return true;
    }

    function doUpdateVoucher() {
        var editField = function(key) {
            var name = 'cbid.openlink.settings.' + key;
            var e = document.querySelector('[name="' + name + '"]');
            if (!e) throw new Error('Missing edit field: ' + key);
            return e.value;
        };

        try {
            var p = new URLSearchParams(window.location.search);
            var id = p.get('edit') || editField('action_edit_id');

            if (!/^[1-9][0-9]*$/.test(id))
                throw new Error('Invalid voucher ID');

            var duration = editField('action_edit_duration_val');
            var unit = editField('action_edit_duration_unit');
            var dataLimit = editField('action_edit_datalimit');
            var uploadLimit = editField('action_edit_uploadlimit');
            var downloadLimit = editField('action_edit_downloadlimit');
            var price = editField('action_edit_price');
            var reusable = editField('action_edit_reusable');
            var maxDevices = editField('action_edit_max_devices');
            var idleTimeout = editField('action_edit_idle_timeout');
            var dailyUpload = editField('action_edit_daily_upload');
            var dailyDownload = editField('action_edit_daily_download');
            var monthlyUpload = editField('action_edit_monthly_upload');
            var monthlyDownload = editField('action_edit_monthly_download');
            var quotaTimezone = editField('action_edit_quota_timezone');

            if (!/^[1-9][0-9]*$/.test(duration) ||
                !/^[0-9]+$/.test(dataLimit) ||
                !/^[0-9]{1,10}$/.test(uploadLimit) || Number(uploadLimit) > 2147483647 ||
                !/^[0-9]{1,10}$/.test(downloadLimit) || Number(downloadLimit) > 2147483647 ||
                !/^(0|[0-9]+)(\.[0-9]{1,2})?$/.test(price) ||
                !/^[01]$/.test(reusable) ||
                !/^(?:[1-9]|1[0-6])$/.test(maxDevices) ||
                !/^[0-9]{1,8}$/.test(idleTimeout) || Number(idleTimeout) > 35791394 ||
                !/^[0-9]{1,10}$/.test(dailyUpload) || Number(dailyUpload) > 2147483647 ||
                !/^[0-9]{1,10}$/.test(dailyDownload) || Number(dailyDownload) > 2147483647 ||
                !/^[0-9]{1,10}$/.test(monthlyUpload) || Number(monthlyUpload) > 2147483647 ||
                !/^[0-9]{1,10}$/.test(monthlyDownload) || Number(monthlyDownload) > 2147483647 ||
                (quotaTimezone !== '' && (!/^[A-Za-z0-9_+./-]{1,64}$/.test(quotaTimezone))) ||
                ((Number(dailyUpload) + Number(dailyDownload) + Number(monthlyUpload) + Number(monthlyDownload)) > 0 && quotaTimezone === '') ||
                (reusable === "0" && maxDevices !== "1"))
                throw new Error('Please enter valid voucher values');

            submitOpenLinkAction({
                do_update_voucher: '1',
                v_id: id,
                v_code: editField('action_edit_code'),
                v_name: editField('action_edit_name'),
                v_dur_val: duration,
                v_dur_unit: unit,
                v_dl: dataLimit,
                v_upload_limit: uploadLimit,
                v_download_limit: downloadLimit,
                v_price: price,
                v_reusable: reusable,
                v_max_devices: maxDevices,
                v_idle_timeout: idleTimeout,
                v_daily_upload_limit_mb: dailyUpload,
                v_daily_download_limit_mb: dailyDownload,
                v_monthly_upload_limit_mb: monthlyUpload,
                v_monthly_download_limit_mb: monthlyDownload,
                v_quota_timezone: quotaTimezone
            });
        } catch (e) {
            alert('Voucher update not submitted: ' + e.message);
        }
    }

    function doCreateVoucher() {
        var g = function(key) {
            var e = document.querySelector('[name="cbid.openlink.settings.' + key + '"]');
            return e ? e.value : '';
        };

        var duration = g('action_single_duration_val');
        var dataLimit = g('action_single_datalimit');
        var uploadLimit = g('action_single_uploadlimit');
        var downloadLimit = g('action_single_downloadlimit');
        var price = g('action_single_price');
        var reusable = g('action_single_reusable');
        var maxDevices = g('action_single_max_devices');
        var idleTimeout = g('action_single_idle_timeout');
        var dailyUpload = g('action_single_daily_upload');
        var dailyDownload = g('action_single_daily_download');
        var monthlyUpload = g('action_single_monthly_upload');
        var monthlyDownload = g('action_single_monthly_download');
        var quotaTimezone = g('action_single_quota_timezone');

        if (!/^[1-9][0-9]*$/.test(duration)) {
            alert('Enter a valid positive duration.');
            return;
        }
        if (!/^[0-9]+$/.test(dataLimit)) {
            alert('Enter a valid data limit (0 means unlimited).');
            return;
        }
        if (!/^[0-9]{1,10}$/.test(uploadLimit) || Number(uploadLimit) > 2147483647 ||
            !/^[0-9]{1,10}$/.test(downloadLimit) || Number(downloadLimit) > 2147483647) {
            alert('Enter valid upload and download speed limits (0 inherits the global limit).');
            return;
        }
        if (!/^[0-9]+(\.[0-9]{1,2})?$/.test(price)) {
            alert('Enter a valid non-negative price.');
            return;
        }
        if (!/^[01]$/.test(reusable)) {
            alert('Select a valid voucher type.');
            return;
        }
        if (!/^(?:[1-9]|1[0-6])$/.test(maxDevices) || (reusable === '0' && maxDevices !== '1')) {
            alert('Use a concurrent device limit from 1 to 16; single-use vouchers must use 1.');
            return;
        }
        if (!/^[0-9]{1,8}$/.test(idleTimeout) || Number(idleTimeout) > 35791394) {
            alert('Idle timeout must be 0 (global) or 1-35791394 minutes.');
            return;
        }

        if (!/^[0-9]{1,10}$/.test(dailyUpload) || Number(dailyUpload) > 2147483647 ||
            !/^[0-9]{1,10}$/.test(dailyDownload) || Number(dailyDownload) > 2147483647 ||
            !/^[0-9]{1,10}$/.test(monthlyUpload) || Number(monthlyUpload) > 2147483647 ||
            !/^[0-9]{1,10}$/.test(monthlyDownload) || Number(monthlyDownload) > 2147483647 ||
            (quotaTimezone !== '' && !/^[A-Za-z0-9_+./-]{1,64}$/.test(quotaTimezone)) ||
            ((Number(dailyUpload) + Number(dailyDownload) + Number(monthlyUpload) + Number(monthlyDownload)) > 0 && quotaTimezone === '')) {
            alert('Enter valid recurring quota values and an IANA timezone (for example Asia/Dhaka).');
            return;
        }

        submitOpenLinkAction({
            do_create_voucher: '1',
            s_code: g('action_single_code'),
            s_name: g('action_single_name'),
            s_dur_val: duration,
            s_dur_unit: g('action_single_duration_unit'),
            s_dl: dataLimit,
            s_upload_limit: uploadLimit,
            s_download_limit: downloadLimit,
            s_price: price,
            s_reusable: reusable,
            s_max_devices: maxDevices,
            s_idle_timeout: idleTimeout,
            s_daily_upload_limit_mb: dailyUpload,
            s_daily_download_limit_mb: dailyDownload,
            s_monthly_upload_limit_mb: monthlyUpload,
            s_monthly_download_limit_mb: monthlyDownload,
            s_quota_timezone: quotaTimezone
        });
    }

    function doCreateVouchers() {
        var g = function(n) {
            var e = document.querySelector('[name="' + n + '"]');
            return e ? e.value : '';
        };
        submitOpenLinkAction({
            do_create_vouchers: '1',
            c_count: g('c_count') || g('cbid.openlink.settings.action_count') || '10',
            c_dur_val: g('c_dur_val') || g('cbid.openlink.settings.action_duration_val') || '1',
            c_dur_unit: g('c_dur_unit') || g('cbid.openlink.settings.action_duration_unit') || 'days',
            c_dl: g('c_dl') || g('cbid.openlink.settings.action_datalimit') || '0',
            c_upload_limit: g('c_upload_limit') || g('cbid.openlink.settings.action_uploadlimit') || '0',
            c_download_limit: g('c_download_limit') || g('cbid.openlink.settings.action_downloadlimit') || '0',
            c_price: g('c_price') || g('cbid.openlink.settings.action_price') || '0',
            c_reusable: g('c_reusable') || g('cbid.openlink.settings.action_reusable') || '0',
            c_max_devices: g('c_max_devices') || g('cbid.openlink.settings.action_max_devices') || '1',
            c_idle_timeout: g('c_idle_timeout') || g('cbid.openlink.settings.action_idle_timeout') || '0',
            c_daily_upload_limit_mb: g('c_daily_upload_limit_mb') || g('cbid.openlink.settings.action_daily_upload') || '0',
            c_daily_download_limit_mb: g('c_daily_download_limit_mb') || g('cbid.openlink.settings.action_daily_download') || '0',
            c_monthly_upload_limit_mb: g('c_monthly_upload_limit_mb') || g('cbid.openlink.settings.action_monthly_upload') || '0',
            c_monthly_download_limit_mb: g('c_monthly_download_limit_mb') || g('cbid.openlink.settings.action_monthly_download') || '0',
            c_quota_timezone: g('c_quota_timezone') || g('cbid.openlink.settings.action_quota_timezone') || ''
        });
    }
    function getDurationStr(mins) {
        if (mins >= 525600) return (mins / 525600).toFixed(1) + ' years';
        if (mins >= 43200) return (mins / 43200).toFixed(1) + ' months';
        if (mins >= 1440) return (mins / 1440).toFixed(1) + ' days';
        if (mins >= 60) return (mins / 60).toFixed(1) + ' hours';
        return mins + ' min';
    }
    function toggleAll(source) {
        var checkboxes = document.querySelectorAll('.vchk');
        for(var i=0; i<checkboxes.length; i++) { checkboxes[i].checked = source.checked; }
    }
    function getSelected() {
        var selected = [];
        var checkboxes = document.querySelectorAll('.vchk:checked');
        for(var i=0; i<checkboxes.length; i++) { selected.push(checkboxes[i].value); }
        return selected;
    }
    function deleteSelected() {
        var selected = getSelected();
        if (selected.length === 0) { alert('No vouchers selected'); return; }
        if (confirm('Delete ' + selected.length + ' vouchers?')) {
            submitOpenLinkAction({ batch_delete: selected.join(',') });
        }
    }
    function deleteVoucher(id) {
        if (confirm('Are you sure you want to delete this voucher?')) {
            submitOpenLinkAction({ delete: String(id) });
        }
    }
    function openlinkPrintVouchers(vouchers, pageTitle) {
        var w = window.open('', '_blank');
        if (!w) {
            alert('The print window was blocked. Allow pop-ups for this router page.');
            return;
        }

        var d = w.document;
        d.open();
        d.write('<!doctype html><html><head><meta charset="utf-8"><title>OpenLink Vouchers</title><style>');
        d.write('@page { margin: 10mm; }');
        d.write('body { font-family: sans-serif; margin: 0; padding: 10mm; color: #000; }');
        d.write('.grid { display:flex; flex-wrap:wrap; gap:5mm; }');
        d.write('.voucher { width:72mm; min-height:58mm; box-sizing:border-box; padding:4mm; border:1px dotted #999; page-break-inside:avoid; overflow-wrap:anywhere; }');
        d.write('h3 { margin:0 0 3mm; font-size:12pt; }');
        d.write('p { margin:1.5mm 0; font-size:9pt; }');
        d.write('.code { font-size:13pt; font-weight:bold; letter-spacing:1px; }');
        d.write('.url { font-size:8pt; overflow-wrap:anywhere; }');
        d.write('.qr { display:block; width:28mm; height:28mm; margin:3mm auto; }');
        d.write('.limits { border-top:1px solid #aaa; border-bottom:1px solid #aaa; padding:1.2mm 0; margin:2mm 0; }');
       d.write('.limits p { margin:0.7mm 0; font-size:8.5pt; line-height:1.25; }');
       d.write('.qr-error { font-size:8pt; color:#900; }');
        d.write('</style></head><body><h2 id="page-title"></h2><div class="grid" id="voucher-grid"></div></body></html>');
        d.close();

        d.getElementById('page-title').textContent = pageTitle || 'OpenLink Vouchers';
        var grid = d.getElementById('voucher-grid');

        (vouchers || []).forEach(function(v) {
            var card = d.createElement('div');
            card.className = 'voucher';

            var heading = d.createElement('h3');
            heading.textContent = 'OpenLink Voucher #' +
                String(v.id == null ? '' : v.id);
            card.appendChild(heading);

            var name = d.createElement('p');
            name.textContent = 'Name: ' + String(v.name || '');
            card.appendChild(name);

            var priceValue = Number(v.price);
            var price = d.createElement('p');
            price.textContent = 'Price: ' +
                (isFinite(priceValue) && priceValue >= 0 ?
                    'BDT ' + priceValue.toFixed(2) : 'BDT 0.00');
            card.appendChild(price);

            var code = d.createElement('p');
            code.className = 'code';
            code.textContent = 'Code: ' + String(v.code || '');
            card.appendChild(code);

            var duration = d.createElement('p');
            duration.textContent = 'Duration: ' +
                getDurationStr(Number(v.duration) || 0);
           card.appendChild(duration);
            var dataLimit = Number(v.data_limit) || 0;
            var uploadLimit = Number(v.upload_limit) || 0;
            var downloadLimit = Number(v.download_limit) || 0;
            var dailyUploadLimit = Number(v.daily_upload_limit_mb) || 0;
            var dailyDownloadLimit = Number(v.daily_download_limit_mb) || 0;
            var monthlyUploadLimit = Number(v.monthly_upload_limit_mb) || 0;
            var monthlyDownloadLimit = Number(v.monthly_download_limit_mb) || 0;
            var limits = d.createElement('div');
            limits.className = 'limits';

            var dataLine = d.createElement('p');
            dataLine.textContent = 'Data limit: ' +
                (dataLimit === 0 ? 'Unlimited' : dataLimit + ' MB');
            limits.appendChild(dataLine);

            var uploadLine = d.createElement('p');
            uploadLine.textContent = 'Upload limit: ' +
                (uploadLimit === 0 ? 'Global / inherited' : uploadLimit + ' kbit/s');
            limits.appendChild(uploadLine);

            var downloadLine = d.createElement('p');
            downloadLine.textContent = 'Download limit: ' +
                (downloadLimit === 0 ? 'Global / inherited' : downloadLimit + ' kbit/s');
            limits.appendChild(downloadLine);

            if (dailyUploadLimit > 0 || dailyDownloadLimit > 0) {
                var dailyLine = d.createElement('p');
                dailyLine.textContent = 'Daily quota: upload ' +
                    (dailyUploadLimit > 0 ? dailyUploadLimit + ' MB' : 'unlimited') +
                    ', download ' +
                    (dailyDownloadLimit > 0 ? dailyDownloadLimit + ' MB' : 'unlimited') +
                    ' (' + String(v.quota_timezone || 'timezone unavailable') + ')';
                limits.appendChild(dailyLine);
            }
            if (monthlyUploadLimit > 0 || monthlyDownloadLimit > 0) {
                var monthlyLine = d.createElement('p');
                monthlyLine.textContent = 'Monthly quota: upload ' +
                    (monthlyUploadLimit > 0 ? monthlyUploadLimit + ' MB' : 'unlimited') +
                    ', download ' +
                    (monthlyDownloadLimit > 0 ? monthlyDownloadLimit + ' MB' : 'unlimited') +
                    ' (' + String(v.quota_timezone || 'timezone unavailable') + ')';
                limits.appendChild(monthlyLine);
            }
            card.appendChild(limits);

           var loginUrl = openlinkPortalBase + '?voucher=' +
                encodeURIComponent(String(v.code || ''));

            var portal = d.createElement('p');
            portal.className = 'url';
            portal.textContent = 'Portal: ' + loginUrl;
            card.appendChild(portal);

            // Generate this voucher's QR locally in the parent LuCI page.
            try {
                if (typeof qrcode !== 'function')
                    throw new Error('Local QR library is unavailable');

                var voucherQr = qrcode(0, 'M');
                voucherQr.addData(loginUrl);
                voucherQr.make();

                var qrImage = d.createElement('img');
                qrImage.className = 'qr';
                qrImage.alt = 'QR code for voucher ' + String(v.code || '');
                qrImage.src = voucherQr.createDataURL(4, 4);
                card.appendChild(qrImage);
            } catch (error) {
                var qrError = d.createElement('p');
                qrError.className = 'qr-error';
                qrError.textContent =
                    'QR code could not be generated for this voucher.';
                card.appendChild(qrError);
                console.error('OpenLink voucher QR:', error);
            }

            var instruction = d.createElement('p');
            instruction.textContent =
                'Open the portal address and enter the voucher code.';
            card.appendChild(instruction);

            grid.appendChild(card);
        });

        w.setTimeout(function() {
            w.focus();
            w.print();
        }, 400);
    }

    function printVoucherById(id) {
        var voucher = null;
        for (var i = 0; i < allVouchers.length; i++) {
            if (String(allVouchers[i].id) === String(id)) {
                voucher = allVouchers[i];
                break;
            }
        }

        if (!voucher) {
            alert('Voucher not found. Reload the page and try again.');
            return;
        }

        openlinkPrintVouchers([voucher], 'OpenLink Voucher');
    }

    function printSelected() {
        var selected = getSelected();
        if (selected.length === 0) { alert('No vouchers selected'); return; }
        var toPrint = allVouchers.filter(function(v) { return selected.includes(v.id.toString()); });
        generatePrintWindow(toPrint);
    }
    function generatePrintWindow(vouchers) {
        openlinkPrintVouchers(vouchers, 'OpenLink Vouchers');
    }

    </script>
    ]], vouchers_json, portal_base_json, admin_base_json)

    local html = '<div style="width:100%;">' ..
                 js ..
                 '<div style="margin-bottom: 15px; display: flex; gap: 10px; align-items: center;">' ..
                 '<button type="button" onclick="printSelected()" class="btn cbi-button cbi-button-action" style="padding: 6px 12px; font-size: 0.9em;">Print Selected</button>' ..
                 '<button type="button" onclick="deleteSelected()" class="btn cbi-button cbi-button-remove" style="padding: 6px 12px; font-size: 0.9em;">Delete Selected</button>' ..
                 '</div>' ..
                 '<div style="overflow-x:auto; width: 100%;">' ..
                 '<table class="table cbi-section-table" style="width:100%; border-collapse:collapse; text-align:left;">' ..
                 '<tr class="tr cbi-rowstyle-1">' ..
                 '<th class="th" style="padding:10px; width:30px;"><input type="checkbox" onclick="toggleAll(this)"/></th>' ..
                 '<th class="th" style="padding:10px;">' .. translate("No.") .. '</th>' ..
                 '<th class="th" style="padding:10px;">' .. translate("Voucher ID") .. '</th>' ..
                 '<th class="th" style="padding:10px;">' .. translate("Code") .. '</th>' ..
                 '<th class="th" style="padding:10px;">' .. translate("Name") .. '</th>' ..
                 '<th class="th" style="padding:10px;">' .. translate("Price (BDT)") .. '</th>' ..
                 '<th class="th" style="padding:10px;">' .. translate("Duration") .. '</th>' ..
                 '<th class="th" style="padding:10px; min-width:175px;">' .. translate("Limits (Data / Upload / Download / Idle)") .. '</th>' ..
                 '<th class="th" style="padding:10px;">' .. translate("Type") .. '</th>' ..
                 '<th class="th" style="padding:10px;">' .. translate("Status") .. '</th>' ..
                 '<th class="th" style="padding:10px;">' .. translate("Expiry") .. '</th>' ..
                 '<th class="th" style="padding:10px;">' .. translate("Created") .. '</th>' ..
                 '<th class="th" style="padding:10px;">' .. translate("Actions") .. '</th>' ..
                 '</tr>'
    local html_parts = { html }

    if #vouchers > 0 then
        for _, row in ipairs(voucher_rows) do
            local serial = row.serial
            local v = row.voucher
            local dur = v.duration or 0
            local dur_str
            if dur >= 525600 then dur_str = string.format("%.1f years", dur/525600)
            elseif dur >= 43200 then dur_str = string.format("%.1f months", dur/43200)
            elseif dur >= 1440 then dur_str = string.format("%.1f days", dur/1440)
            elseif dur >= 60 then dur_str = string.format("%.1f hours", dur/60)
            else dur_str = dur .. " min" end
            local dl = v.data_limit or 0
            local dl_str = dl == 0 and translate("Unlimited") or (dl .. " MB")
            local ul = tonumber(v.upload_limit) or 0
            local down = tonumber(v.download_limit) or 0
            local ul_str = ul == 0 and translate("Global / inherited") or (ul .. " kbit/s")
            local down_str = down == 0 and translate("Global / inherited") or (down .. " kbit/s")
            local idle = tonumber(v.idle_timeout) or 0
            local idle_str = idle == 0 and translate("Global authidletimeout") or (idle .. " min")

            local quota_accounts, quota_state = openlink_voucher_period_quota_snapshot()
            local quota_account = quota_accounts[tostring(v.id)] or {}
            local daily_upload_text = openlink_period_quota_usage_text(quota_account.daily_upload_used, v.daily_upload_limit_mb)
            local daily_download_text = openlink_period_quota_usage_text(quota_account.daily_download_used, v.daily_download_limit_mb)
            local monthly_upload_text = openlink_period_quota_usage_text(quota_account.monthly_upload_used, v.monthly_upload_limit_mb)
            local monthly_download_text = openlink_period_quota_usage_text(quota_account.monthly_download_used, v.monthly_download_limit_mb)

            local daily_quota_text = ""
            if (tonumber(v.daily_upload_limit_mb) or 0) > 0 or (tonumber(v.daily_download_limit_mb) or 0) > 0 then
                if quota_state == "invalid" then
                    daily_quota_text = translate("Usage unavailable (quota ledger unreadable)")
                elseif quota_state == "missing" then
                    daily_quota_text = translate("No usage record yet")
                else
                    local parts = {}
                    if daily_upload_text then parts[#parts + 1] = translate("Up") .. " " .. daily_upload_text end
                    if daily_download_text then parts[#parts + 1] = translate("Down") .. " " .. daily_download_text end
                    daily_quota_text = table.concat(parts, ", ") .. " · " ..
                        tostring(quota_account.daily_period or translate("period not started")) .. " (" ..
                        tostring(v.quota_timezone or "UTC") .. ")"
                end
            end

            local monthly_quota_text = ""
            if (tonumber(v.monthly_upload_limit_mb) or 0) > 0 or (tonumber(v.monthly_download_limit_mb) or 0) > 0 then
                if quota_state == "invalid" then
                    monthly_quota_text = translate("Usage unavailable (quota ledger unreadable)")
                elseif quota_state == "missing" then
                    monthly_quota_text = translate("No usage record yet")
                else
                    local parts = {}
                    if monthly_upload_text then parts[#parts + 1] = translate("Up") .. " " .. monthly_upload_text end
                    if monthly_download_text then parts[#parts + 1] = translate("Down") .. " " .. monthly_download_text end
                    monthly_quota_text = table.concat(parts, ", ") .. " · " ..
                        tostring(quota_account.monthly_period or translate("period not started")) .. " (" ..
                        tostring(v.quota_timezone or "UTC") .. ")"
                end
            end

            local limits_html = '<div style="min-width:220px; white-space:normal; line-height:1.45;">' ..
                '<div><b>' .. translate("Data") .. ':</b> ' .. openlink_html_escape(dl_str) .. '</div>' ..
                '<div><b>' .. translate("Upload") .. ':</b> ' .. openlink_html_escape(ul_str) .. '</div>' ..
                '<div><b>' .. translate("Download") .. ':</b> ' .. openlink_html_escape(down_str) .. '</div>' ..
                '<div><b>' .. translate("Authenticated idle") .. ':</b> ' .. openlink_html_escape(idle_str) .. '</div>' ..
                (daily_quota_text ~= "" and ('<div><b>' .. translate("Daily") .. ':</b> ' .. openlink_html_escape(daily_quota_text) .. '</div>') or '') ..
                (monthly_quota_text ~= "" and ('<div><b>' .. translate("Monthly") .. ':</b> ' .. openlink_html_escape(monthly_quota_text) .. '</div>') or '') ..
                '</div>'
            local status = v.is_used and '<span style="color:#e74c3c; font-weight:bold;">' .. translate("Used") .. '</span>' or '<span style="color:#2ecc71; font-weight:bold;">' .. translate("Unused") .. '</span>'

            local expiry = v.expiration
            if expiry == "0001-01-01T00:00:00Z" or not expiry then
                local created = v.created_at
                if created and created ~= "" then
                    local y, mo, d, h, mi, s = created:match("(%d+)-(%d+)-(%d+)T(%d+):(%d+):(%d+)")
                    if y then
                        local created_time = os.time({year=tonumber(y), month=tonumber(mo), day=tonumber(d), hour=tonumber(h), min=tonumber(mi), sec=tonumber(s)})
                        local expire_time = created_time + (v.duration or 0) * 60
                        expiry = os.date("%Y-%m-%d", expire_time)
                    else
                        expiry = translate("Never")
                    end
                else
                    expiry = translate("Never")
                end
            else
                expiry = expiry:sub(1, 10)
            end

            local created = v.created_at and v.created_at:sub(1, 10) or "N/A"

            local id_number = tonumber(v.id)
            local voucher_id = "0"
            if id_number and id_number >= 1 and
                id_number <= 2147483647 and id_number % 1 == 0 then
                voucher_id = string.format("%.0f", id_number)
            end

            local expiry_text = openlink_html_escape(expiry)
            local created_text = openlink_html_escape(created)
            local code_text = openlink_html_escape(v.code or "?")
            local name_text = openlink_html_escape(v.name or "?")
            local price_value = tonumber(v.price)
            local price_text = translate("Invalid")
            if price_value and price_value == price_value and
                price_value >= 0 and price_value < math.huge then
                price_text = string.format("BDT %.2f", price_value)
            end

            html_parts[#html_parts + 1] = '<tr class="tr">' ..
                   '<td class="td" style="padding:10px;"><input type="checkbox" class="vchk" value="' .. voucher_id .. '"/></td>' ..
                   '<td class="td" style="padding:10px;">' .. tostring(serial) .. '</td>' ..
                   '<td class="td" style="padding:10px;">' .. voucher_id .. '</td>' ..
                   '<td class="td" style="padding:10px; font-family:monospace;">' .. code_text .. '</td>' ..
                   '<td class="td" style="padding:10px;">' .. name_text .. '</td>' ..
                   '<td class="td" style="padding:10px; white-space:nowrap;">' .. openlink_html_escape(price_text) .. '</td>' ..
                   '<td class="td" style="padding:10px;">' .. openlink_html_escape(dur_str) .. '</td>' ..
                   '<td class="td" style="padding:8px 10px; white-space:normal;">' .. limits_html .. '</td>' ..
                   '<td class="td" style="padding:10px;">' .. (v.is_reusable and translate("Reusable") or translate("Single Use")) .. '</td>' ..
                   '<td class="td" style="padding:10px;">' .. status .. '</td>' ..
                   '<td class="td" style="padding:10px;">' .. expiry_text .. '</td>' ..
                   '<td class="td" style="padding:10px;">' .. created_text .. '</td>' ..
                   '<td class="td" style="padding:10px; white-space:nowrap;">' ..
                   '<button type="button" onclick="printVoucherById(\'' .. voucher_id .. '\')" class="btn cbi-button cbi-button-action" style="padding:4px 8px;font-size:0.85em;margin-right:4px;">Print</button>' ..
                   '<a href="?edit=' .. voucher_id .. '&t=' .. math.random(100000, 999999) .. '" class="btn cbi-button cbi-button-action" style="padding:4px 8px;font-size:0.85em;margin-right:4px;">Edit</a>' ..
                   '<button type="button" onclick="deleteVoucher(' .. voucher_id .. ')" class="btn cbi-button cbi-button-remove" style="padding:4px 8px;font-size:0.85em;">Del</button>' ..
                   '</td></tr>'
        end
    else
        html_parts[#html_parts + 1] =
            '<tr><td colspan="13" style="text-align:center; padding:20px;">' ..
            translate("No vouchers found.") .. '</td></tr>'
    end
    html_parts[#html_parts + 1] = '</table></div></div>'
    return table.concat(html_parts)
end

-- ==========================================
-- TAB 4: Voucher Management
-- ==========================================
s:tab("voucher_history", translate("Voucher History"))

o = s:taboption("voucher_history", DummyValue, "_audit_history", "")
o.rawhtml = true
o.cfgvalue = function()
    local records, state = openlink_voucher_audit_snapshot(200)
    if state == "missing" then
        return '<div class="cbi-value-description">' ..
            translate("No voucher history is recorded yet. History begins with this version; older activity is not reconstructed.") ..
            '</div>'
    end
    if state ~= "ok" then
        return '<div class="alert-message warning">' ..
            translate("Voucher history is unreadable or contains an invalid record. Do not discard the history file.") ..
            '</div>'
    end

    local labels = {
        created = translate("Created"),
        updated = translate("Updated"),
        redeemed = translate("Redeemed"),
        redemption_pending = translate("Redemption reserved; OpenNDS result pending"),
        device_added = translate("Device added"),
        quota_exhausted = translate("Data quota exhausted"),
        deleted = translate("Deleted")
    }
    local html = {
        '<div style="width:100%;overflow-x:auto;">',
        '<p class="cbi-value-description">',
        translate("Latest 200 voucher events. Redeemable voucher codes and device/session identifiers are not stored in this history."),
        '</p>',
        '<table class="table cbi-section-table" style="width:100%;min-width:780px;">',
        '<tr><th>' .. translate("Time (UTC)") .. '</th><th>' .. translate("Event") ..
        '</th><th>' .. translate("Voucher ID") .. '</th><th>' .. translate("Name") ..
        '</th><th>' .. translate("Price (BDT)") .. '</th><th>' .. translate("Duration") ..
        '</th><th>' .. translate("Data Limit") .. '</th><th>' .. translate("Data Used") ..
        '</th><th>' .. translate("Devices") .. '</th></tr>'
    }

    if #records == 0 then
        html[#html + 1] = '<tr><td colspan="9" style="text-align:center;padding:18px;">' ..
            translate("No voucher events have been recorded yet.") .. '</td></tr>'
    else
        for i = #records, 1, -1 do
            local event = records[i]
            local snapshot = event.after or event.before or {}
            local price = tonumber(snapshot.price_bdt)
            local priceText = price and price >= 0 and string.format("BDT %.2f", price) or "N/A"
            local duration = tonumber(snapshot.duration_minutes) or 0
            local durationText = duration > 0 and (duration .. " min") or "N/A"
            local dataLimit = tonumber(snapshot.data_limit_mb) or 0
            local dataLimitText = dataLimit == 0 and translate("Unlimited") or (dataLimit .. " MB")
            local usedBytes = tonumber(snapshot.data_used_bytes) or 0
            local usedText = string.format("%.2f MB", usedBytes / 1048576)
            local devices = tonumber(snapshot.device_count) or 0
            local action = labels[event.action] or translate("Other")
            html[#html + 1] =
                '<tr><td>' .. openlink_html_escape(event.timestamp) .. '</td>' ..
                '<td>' .. openlink_html_escape(action) .. '</td>' ..
                '<td>' .. openlink_html_escape(event.voucher_id) .. '</td>' ..
                '<td>' .. openlink_html_escape(snapshot.name or "") .. '</td>' ..
                '<td>' .. openlink_html_escape(priceText) .. '</td>' ..
                '<td>' .. openlink_html_escape(durationText) .. '</td>' ..
                '<td>' .. openlink_html_escape(dataLimitText) .. '</td>' ..
                '<td>' .. openlink_html_escape(usedText) .. '</td>' ..
                '<td>' .. openlink_html_escape(devices) .. '</td></tr>'
        end
    end
    html[#html + 1] = '</table></div>'
    return table.concat(html)
end

s:tab("vouchers_mgmt", translate("Voucher Management"))

if edit_id ~= "" then
    o = s:taboption("vouchers_mgmt", DummyValue, "_edit_info", "")
    o.rawhtml = true
    o.cfgvalue = function()
        local vouchers = openlink_voucher_snapshot()
        for _, v in ipairs(vouchers) do
            if tostring(v.id) == edit_id then
                local dur = v.duration or 0
                local dl = v.data_limit or 0
                local ul = tonumber(v.upload_limit) or 0
                local down = tonumber(v.download_limit) or 0
                local price_value = tonumber(v.price)
                local price_text = translate("Invalid")
                if price_value and price_value == price_value and
                    price_value >= 0 and price_value < math.huge then
                    price_text = string.format("BDT %.2f", price_value)
                end
                return '<div style="padding:15px;background:rgba(0,100,200,0.08);border-radius:5px;margin-bottom:15px;">' ..
                    '<h4 style="margin-top:0;">' .. translate("Editing Voucher ID") .. ' ' .. openlink_html_escape(edit_id) .. '</h4>' ..
                    '<table class="table" style="width:100%;">' ..
                    '<tr><td><b>' .. translate("Code") .. ':</b></td><td style="font-family:monospace;">' .. openlink_html_escape(v.code or "") .. '</td></tr>' ..
                    '<tr><td><b>' .. translate("Name") .. ':</b></td><td>' .. openlink_html_escape(v.name or "") .. '</td></tr>' ..
                    '<tr><td><b>' .. translate("Current Price") .. ':</b></td><td>' .. openlink_html_escape(price_text) .. '</td></tr>' ..
                    '<tr><td><b>' .. translate("Current Duration") .. ':</b></td><td>' .. dur .. ' minutes (' .. string.format("%.1f", dur/1440) .. ' days)</td></tr>' ..
                    '<tr><td><b>' .. translate("Current Data Limit") .. ':</b></td><td>' .. (dl == 0 and translate("Unlimited") or (dl .. " MB")) .. '</td></tr>' ..
                    '<tr><td><b>' .. translate("Current Upload Limit") .. ':</b></td><td>' .. (ul == 0 and translate("Global / inherited") or (ul .. " kbit/s")) .. '</td></tr>' ..
                    '<tr><td><b>' .. translate("Current Download Limit") .. ':</b></td><td>' .. (down == 0 and translate("Global / inherited") or (down .. " kbit/s")) .. '</td></tr>' ..
                    '<tr><td><b>' .. translate("Authenticated Idle Timeout") .. ':</b></td><td>' .. ((tonumber(v.idle_timeout) or 0) == 0 and translate("Global authidletimeout") or ((tonumber(v.idle_timeout) or 0) .. " minutes")) .. '</td></tr>' ..
                    '<tr><td><b>' .. translate("Status") .. ':</b></td><td>' .. (v.is_used and translate("Used") or translate("Unused")) .. '</td></tr>' ..
                    '</table></div>'
            end
        end
        return ""
    end
end

o = s:taboption("vouchers_mgmt", DummyValue, "_hdr_edit", "")
o.rawhtml = true
o.cfgvalue = function() return '<h3 style="border-bottom:1px solid var(--border-color); margin-top:20px; padding-bottom:5px;">' .. translate("Edit Voucher") .. '</h3>' end

-- These are transient edit controls, not persistent OpenLink UCI settings.
-- Always display the values loaded from the voucher selected by ?edit=ID.
-- Do not let CBI restore or save stale action_edit_* values.
local function set_edit_value(option, value)
    option.cfgvalue = function(self, section)
        return value
    end
    option.write = function(self, section, value)
        -- Intentionally do not persist transient edit controls to UCI.
    end
end

o = s:taboption("vouchers_mgmt", Value, "action_edit_id", translate("Voucher ID to Edit"))
o.datatype = "uinteger"
set_edit_value(o, edit_id)

o = s:taboption("vouchers_mgmt", Value, "action_edit_code", translate("New Code (leave blank to keep)"))
set_edit_value(o, edit_code)

o = s:taboption("vouchers_mgmt", Value, "action_edit_name", translate("New Name (leave blank to keep)"))
set_edit_value(o, edit_name)

o = s:taboption("vouchers_mgmt", Value, "action_edit_duration_val", translate("New Duration"))
o.datatype = "uinteger"
set_edit_value(o, tostring(edit_dur_val))

o = s:taboption("vouchers_mgmt", ListValue, "action_edit_duration_unit", translate("Unit"))
o:value("minutes", "Minutes"); o:value("hours", "Hours"); o:value("days", "Days"); o:value("months", "Months")
o:value("years", "Years")
set_edit_value(o, edit_dur_unit)

o = s:taboption("vouchers_mgmt", Value, "action_edit_datalimit", translate("New Data Limit (MB, 0 = unlimited)"))
o.datatype = "uinteger"
set_edit_value(o, edit_datalimit)
o.description = translate("Non-zero per-voucher data limits are enforced by OpenLink using nftables quotas. Set 0 for unlimited.")

o = s:taboption("vouchers_mgmt", Value, "action_edit_uploadlimit", translate("New Upload Limit (kbit/s, 0 = inherit global)"))
o.datatype = "uinteger"
set_edit_value(o, edit_uploadlimit)
o.description = translate("Set an independent upload speed for this voucher. Zero inherits the global OpenLink/openNDS policy. Applies on the next authorization; active sessions are not reconfigured.")

o = s:taboption("vouchers_mgmt", Value, "action_edit_downloadlimit", translate("New Download Limit (kbit/s, 0 = inherit global)"))
o.datatype = "uinteger"
set_edit_value(o, edit_downloadlimit)
o.description = translate("Set an independent download speed for this voucher. Zero inherits the global OpenLink/openNDS policy. Applies on the next authorization; active sessions are not reconfigured.")

o = s:taboption("vouchers_mgmt", Value, "action_edit_daily_upload", translate("Daily Upload Quota (MB, 0 = unlimited)"))
o.datatype = "uinteger"
set_edit_value(o, edit_daily_upload)

o = s:taboption("vouchers_mgmt", Value, "action_edit_daily_download", translate("Daily Download Quota (MB, 0 = unlimited)"))
o.datatype = "uinteger"
set_edit_value(o, edit_daily_download)

o = s:taboption("vouchers_mgmt", Value, "action_edit_monthly_upload", translate("Monthly Upload Quota (MB, 0 = unlimited)"))
o.datatype = "uinteger"
set_edit_value(o, edit_monthly_upload)

o = s:taboption("vouchers_mgmt", Value, "action_edit_monthly_download", translate("Monthly Download Quota (MB, 0 = unlimited)"))
o.datatype = "uinteger"
set_edit_value(o, edit_monthly_download)

o = s:taboption("vouchers_mgmt", Value, "action_edit_quota_timezone", translate("Recurring Quota Timezone (IANA)"))
o.maxlength = 64
set_edit_value(o, edit_quota_timezone)
o.description = translate("Daily resets use local midnight; monthly resets use the first day of the local calendar month. Use an IANA name such as Asia/Dhaka. Changing this policy requires all sessions to be disconnected and settled.")

o = s:taboption("vouchers_mgmt", Value, "action_edit_price", translate("New Price (BDT)"))
o.datatype = "ufloat"
o.description = translate("Amount in Bangladeshi taka (BDT), with up to two decimal places. This is price recordkeeping only; it does not collect or verify payment.")
set_edit_value(o, edit_price)

o = s:taboption("vouchers_mgmt", ListValue, "action_edit_reusable", translate("Voucher Type"))
o:value("0", translate("Single Use"))
o:value("1", translate("Reusable"))
set_edit_value(o, edit_reusable)

o = s:taboption("vouchers_mgmt", Value, "action_edit_idle_timeout", translate("Authenticated Idle Timeout (minutes, 0 = global)"))
o.datatype = "range(0, 35791394)"
set_edit_value(o, edit_idle_timeout)
o.description = translate("Per-voucher authenticated inactivity timeout in minutes, applied on the next authorization. 0 inherits OpenNDS authidletimeout. Requires openNDS 12 for enforcement; openNDS 11.2 ignores this override and retains the global timeout.")

o = s:taboption("vouchers_mgmt", Value, "action_edit_max_devices", translate("Concurrent Device Limit (1-16)"))
o.datatype = "range(1, 16)"
set_edit_value(o, edit_maxdevices)
o.description = translate("For reusable vouchers, this is the maximum number of distinct browser identities allowed online simultaneously. Confirmed deauthentication releases a slot. Single-use vouchers must use 1.")

o = s:taboption("vouchers_mgmt", DummyValue, "_edit_btn", translate("Update Voucher"))
o.rawhtml = true
o.cfgvalue = function()
    return '<button type="button" onclick="doUpdateVoucher()" class="cbi-button cbi-button-action" style="padding:6px 16px; cursor:pointer;">' .. translate("Update Voucher") .. '</button>'
end


o = s:taboption("vouchers_mgmt", DummyValue, "_hdr_create", "")
o.rawhtml = true
o.cfgvalue = function() return '<h3 style="border-bottom:1px solid var(--border-color); margin-top:30px; padding-bottom:5px;">' .. translate("Create Vouchers") .. '</h3>' end

-- Voucher builder fields are transient form input. The JavaScript submits
-- them to the dedicated voucher actions; never persist them in /etc/config.
local function transient_control(option)
    option.write = function(self, section, value)
        -- Intentionally do not write this field to UCI.
    end
end

-- Individual voucher creation. These controls are transient, not UCI settings.
o = s:taboption("vouchers_mgmt", DummyValue, "_hdr_create_one", "")
o.rawhtml = true
o.cfgvalue = function()
    return '<h4 style="margin:15px 0 10px;">' .. translate("Create One Voucher") .. '</h4>'
end

o = s:taboption("vouchers_mgmt", Value, "action_single_code", translate("Custom Voucher Code (optional)"))
transient_control(o)
o.rmempty = true
o.maxlength = 64
o.description = translate("Leave blank to generate a unique voucher code automatically.")

o = s:taboption("vouchers_mgmt", Value, "action_single_name", translate("Voucher Name (optional)"))
transient_control(o)
o.rmempty = true
o.maxlength = 128
o.description = translate("Leave blank to use the voucher code as its name.")

o = s:taboption("vouchers_mgmt", Value, "action_single_duration_val", translate("Duration"))
transient_control(o)
o.default = "1"
o.datatype = "uinteger"

o = s:taboption("vouchers_mgmt", ListValue, "action_single_duration_unit", translate("Duration Unit"))
transient_control(o)
o:value("minutes", translate("Minutes"))
o:value("hours", translate("Hours"))
o:value("days", translate("Days"))
o:value("months", translate("Months"))
o:value("years", translate("Years"))
o.default = "days"

o = s:taboption("vouchers_mgmt", Value, "action_single_datalimit", translate("Data Limit (MB, 0 = unlimited)"))
transient_control(o)
o.default = "0"
o.datatype = "uinteger"
o.description = translate("Non-zero limits are enforced per voucher using nftables quotas.")

o = s:taboption("vouchers_mgmt", Value, "action_single_uploadlimit", translate("Upload Limit (kbit/s, 0 = inherit global)"))
transient_control(o)
o.default = "0"
o.datatype = "uinteger"
o.description = translate("Zero inherits the global OpenLink/openNDS upload policy.")

o = s:taboption("vouchers_mgmt", Value, "action_single_downloadlimit", translate("Download Limit (kbit/s, 0 = inherit global)"))
transient_control(o)
o.default = "0"
o.datatype = "uinteger"
o.description = translate("Zero inherits the global OpenLink/openNDS download policy.")

o = s:taboption("vouchers_mgmt", Value, "action_single_daily_upload", translate("Daily Upload Quota (MB, 0 = unlimited)"))
transient_control(o)
o.default = "0"
o.datatype = "uinteger"

o = s:taboption("vouchers_mgmt", Value, "action_single_daily_download", translate("Daily Download Quota (MB, 0 = unlimited)"))
transient_control(o)
o.default = "0"
o.datatype = "uinteger"

o = s:taboption("vouchers_mgmt", Value, "action_single_monthly_upload", translate("Monthly Upload Quota (MB, 0 = unlimited)"))
transient_control(o)
o.default = "0"
o.datatype = "uinteger"

o = s:taboption("vouchers_mgmt", Value, "action_single_monthly_download", translate("Monthly Download Quota (MB, 0 = unlimited)"))
transient_control(o)
o.default = "0"
o.datatype = "uinteger"

o = s:taboption("vouchers_mgmt", Value, "action_single_quota_timezone", translate("Recurring Quota Timezone (IANA)"))
transient_control(o)
o.maxlength = 64
o.description = translate("Daily resets use local midnight; monthly resets use the first day of the local calendar month. Use an IANA name such as Asia/Dhaka. Required when any recurring quota is enabled.")

o = s:taboption("vouchers_mgmt", Value, "action_single_price", translate("Price (BDT)"))
transient_control(o)
o.default = "0"
o.datatype = "ufloat"
o.description = translate("Amount in Bangladeshi taka (BDT), with up to two decimal places. This is price recordkeeping only; it does not collect or verify payment.")

o = s:taboption("vouchers_mgmt", ListValue, "action_single_reusable", translate("Voucher Type"))
transient_control(o)
o:value("0", translate("Single Use"))
o:value("1", translate("Reusable"))
o.default = "0"

o = s:taboption("vouchers_mgmt", Value, "action_single_idle_timeout", translate("Authenticated Idle Timeout (minutes, 0 = global)"))
transient_control(o)
o.default = "0"
o.datatype = "range(0, 35791394)"
o.description = translate("Per-voucher authenticated inactivity timeout for new authorizations. 0 inherits OpenNDS authidletimeout. Requires openNDS 12 for enforcement; openNDS 11.2 keeps using the global timeout.")

o = s:taboption("vouchers_mgmt", Value, "action_single_max_devices", translate("Concurrent Device Limit (1-16)"))
transient_control(o)
o.default = "1"
o.datatype = "range(1, 16)"
o.description = translate("For reusable vouchers, set the maximum number of distinct browser identities allowed online simultaneously. Single-use vouchers must use 1.")

o = s:taboption("vouchers_mgmt", DummyValue, "_create_one_btn", translate("Create One Voucher"))
o.rawhtml = true
o.cfgvalue = function()
    return '<button type="button" onclick="doCreateVoucher()" class="cbi-button cbi-button-action" style="padding:6px 16px; cursor:pointer;">' .. translate("Create One Voucher") .. '</button>'
end

o = s:taboption("vouchers_mgmt", DummyValue, "_hdr_create_batch", "")
o.rawhtml = true
o.cfgvalue = function()
    return '<h4 style="margin:24px 0 10px;">' .. translate("Create Multiple Vouchers") .. '</h4>'
end

o = s:taboption("vouchers_mgmt", Value, "action_count", translate("Number to Create"))
transient_control(o)
o.default = "10"; o.datatype = "range(1, 100)"

o = s:taboption("vouchers_mgmt", Value, "action_duration_val", translate("Duration"))
transient_control(o)
o.default = "1"; o.datatype = "uinteger"
o = s:taboption("vouchers_mgmt", ListValue, "action_duration_unit", translate("Unit"))
transient_control(o)
o:value("minutes", "Minutes"); o:value("hours", "Hours"); o:value("days", "Days"); o:value("months", "Months")
o:value("years", "Years")
o.default = "days"

o = s:taboption("vouchers_mgmt", Value, "action_datalimit", translate("Data Limit per Voucher (MB, 0 = unlimited)"))
transient_control(o)
o.default = "0"; o.datatype = "uinteger"
o = s:taboption("vouchers_mgmt", Value, "action_uploadlimit", translate("Upload Limit per Voucher (kbit/s, 0 = inherit global)"))
transient_control(o)
o.default = "0"; o.datatype = "uinteger"
o.description = translate("Applied to every voucher in this batch. Zero inherits the global upload policy.")
o = s:taboption("vouchers_mgmt", Value, "action_downloadlimit", translate("Download Limit per Voucher (kbit/s, 0 = inherit global)"))
transient_control(o)
o.default = "0"; o.datatype = "uinteger"
o.description = translate("Applied to every voucher in this batch. Zero inherits the global download policy.")
o = s:taboption("vouchers_mgmt", Value, "action_daily_upload", translate("Daily Upload Quota per Voucher (MB, 0 = unlimited)"))
transient_control(o)
o.default = "0"; o.datatype = "uinteger"

o = s:taboption("vouchers_mgmt", Value, "action_daily_download", translate("Daily Download Quota per Voucher (MB, 0 = unlimited)"))
transient_control(o)
o.default = "0"; o.datatype = "uinteger"

o = s:taboption("vouchers_mgmt", Value, "action_monthly_upload", translate("Monthly Upload Quota per Voucher (MB, 0 = unlimited)"))
transient_control(o)
o.default = "0"; o.datatype = "uinteger"

o = s:taboption("vouchers_mgmt", Value, "action_monthly_download", translate("Monthly Download Quota per Voucher (MB, 0 = unlimited)"))
transient_control(o)
o.default = "0"; o.datatype = "uinteger"

o = s:taboption("vouchers_mgmt", Value, "action_quota_timezone", translate("Recurring Quota Timezone (IANA)"))
transient_control(o)
o.maxlength = 64
o.description = translate("Applied to every voucher in this batch. Daily resets use local midnight; monthly resets use the first day of the local calendar month. A timezone such as Asia/Dhaka is required when any recurring quota is enabled.")

o = s:taboption("vouchers_mgmt", Value, "action_price", translate("Price (BDT)"))
transient_control(o)
o.default = "0"; o.datatype = "ufloat"
o.description = translate("Amount in Bangladeshi taka (BDT), with up to two decimal places. This is price recordkeeping only; it does not collect or verify payment.")

o = s:taboption("vouchers_mgmt", ListValue, "action_reusable", translate("Voucher Type"))
transient_control(o)
o:value("0", translate("Single Use"))
o:value("1", translate("Reusable"))
o.default = "0"
o.description = translate("Applies to all vouchers in this batch.")

o = s:taboption("vouchers_mgmt", Value, "action_idle_timeout", translate("Authenticated Idle Timeout per Voucher (minutes, 0 = global)"))
transient_control(o)
o.default = "0"
o.datatype = "range(0, 35791394)"
o.description = translate("Applied to every voucher in this batch, for new authorizations. 0 inherits OpenNDS authidletimeout. Requires openNDS 12 for enforcement; openNDS 11.2 keeps using the global timeout.")

o = s:taboption("vouchers_mgmt", Value, "action_max_devices", translate("Concurrent Device Limit per Voucher (1-16)"))
transient_control(o)
o.default = "1"
o.datatype = "range(1, 16)"
o.description = translate("Applied to each reusable voucher in this batch. Single-use vouchers must use 1.")

o = s:taboption("vouchers_mgmt", DummyValue, "_create_btn", translate("Create Vouchers"))
o.rawhtml = true
o.cfgvalue = function()
    return '<button type="button" onclick="doCreateVouchers()" class="cbi-button cbi-button-action" style="padding:6px 16px; cursor:pointer;">' .. translate("Create Vouchers") .. '</button>'
end


o = s:taboption("vouchers_mgmt", DummyValue, "_hdr_delete", "")
o.rawhtml = true
o.cfgvalue = function() return '<h3 style="border-bottom:1px solid var(--border-color); margin-top:30px; padding-bottom:5px;">' .. translate("Delete Vouchers by Range") .. '</h3>' end

o = s:taboption("vouchers_mgmt", Value, "action_delete_start", translate("Start Voucher ID"))
transient_control(o)
o.datatype = "uinteger"
o = s:taboption("vouchers_mgmt", Value, "action_delete_end", translate("End Voucher ID"))
transient_control(o)
o.datatype = "uinteger"
o.description = translate("To delete a single voucher, enter its ID in 'Start ID' and leave 'End ID' blank. To delete a batch, enter the first and last IDs.")

o = s:taboption("vouchers_mgmt", Button, "_delete_btn", translate("Delete Range")); o.retain = true
o.inputstyle = "remove"
o.write = function(self, section)
    local start_value = luci.http.formvalue("cbid.openlink.settings.action_delete_start") or ""
    local end_value = luci.http.formvalue("cbid.openlink.settings.action_delete_end") or ""
    if not start_value:match("^%d+$") then return end

    local start_id = tonumber(start_value)
    local end_id = end_value == "" and start_id or tonumber(end_value)
    if not start_id or not end_id or start_id < 1 or end_id < start_id or
        end_id > 2147483647 or (end_id - start_id) >= 500 then
        return
    end

    for i = start_id, end_id do
        luci.sys.exec("/usr/libexec/openlink-voucher delete " .. i .. " >/dev/null 2>&1")
    end
end

-- ==========================================
-- TAB 5: Help & Documentation
-- ==========================================
s:tab("help", translate("Help & Documentation"))

o = s:taboption("help", DummyValue, "_help", "")
o.rawhtml = true
o.cfgvalue = function()
    local ip = uci:get("openlink", "settings", "portal_ip") or "192.168.254.1"
    local admin_base = openlink_admin_management_base_url()
    local url = admin_base and (admin_base .. "admin/") or ""
    local display_url = url ~= "" and url or translate("Unavailable: correct the HTTPS bind, certificate and key settings.")
    local href = url ~= "" and url or "#"
    return string.format([[
    <div style="padding: 20px; line-height: 1.8; background: var(--background-color-high); border-radius: 8px; border: 1px solid var(--border-color);">
        <h2 style="margin-top:0; color: var(--text-color-high);">OpenLink Captive Portal Setup Guide</h2>
        <p>This application configures your router to provide a secure, isolated guest network that redirects clients to a voucher login page.</p>

        <h3 style="margin-top:20px; border-bottom:1px solid var(--border-color); padding-bottom:5px;">1. Network & Wireless</h3>
        <ul style="margin-left: 20px;">
            <li><b>Auto-Create Bridge:</b> Automatically creates the bridge interface (<code style="color: var(--text-color-high);">br-voucher</code>) and assigns the IP.</li>
            <li><b>Portal IP Address:</b> The gateway IP for the isolated guest network (e.g., <a href="http://%s/" target="_blank" style="color: #4da6ff; text-decoration: underline;"><code style="color: inherit; background: none; border: none; padding: 0;">%s</code></a>).</li>
            <li><b>Wireless Passwords:</b> Set separate passwords for 2.4 GHz and 5 GHz networks.</li>
            <li><b>Bandwidth Limits:</b> Set aggregate download and upload limits in kbit/s (0 = unlimited). These are global limits per interface.</li>
            <li><b>Authenticated Idle Timeout:</b> Vouchers may override the global authenticated inactivity timeout in minutes. 0 inherits global <code>authidletimeout</code>. Per-client enforcement requires openNDS 12; openNDS 11.2 ignores the override and continues using the global timeout.</li>
        </ul>

        <h3 style="margin-top:20px; border-bottom:1px solid var(--border-color); padding-bottom:5px;">2. Timeouts, DHCP & Firewall</h3>
        <ul style="margin-left: 20px;">
            <li>Configures the DHCP server to assign IPs to clients (e.g., starting at <code style="color: var(--text-color-high);">192.168.254.100</code>).</li>
            <li>Creates an isolated firewall zone for the network (<code style="color: var(--text-color-high);">voucher</code>) with masquerading enabled, allowing clients to access the internet while blocking access to your main LAN.</li>
        </ul>

        <h3 style="margin-top:20px; border-bottom:1px solid var(--border-color); padding-bottom:5px;">3. Vouchers</h3>
        <ul style="margin-left: 20px;">
            <li><b>Create:</b> Generate one or multiple vouchers. Set Single Use or Reusable, a data quota, and independent upload/download speeds.</li>
            <li><b>Edit:</b> Change the code, name, or duration of an existing voucher.</li>
            <li><b>Print/PDF:</b> In the Vouchers List, select vouchers and click "Print Selected" to generate low-ink, compact QR codes for printing.</li>
            <li><b>Delete:</b> Revoke vouchers individually or in batches by range.</li>
            <li><b>History:</b> The Voucher History tab retains create, edit, redemption, device-add and delete events with BDT plan values. It begins recording after this version is installed and does not reconstruct older events.</li>
            <li><i>Per-voucher data quotas are enforced using nftables. Upload and download speed limits are applied independently by openNDS. A speed value of 0 inherits the global OpenLink/openNDS policy; a data quota of 0 means unlimited.</i></li>
        </ul>

        <h3 style="margin-top:20px; border-bottom:1px solid var(--border-color); padding-bottom:5px;">4. Admin Panel</h3>
        <p>Click the <b>Open Admin Panel</b> button at the top of this page.</p>
        <p><b>URL:</b> <a href="%s" target="_blank" rel="noopener noreferrer" style="color: #4da6ff; text-decoration: underline;"><code style="color: inherit; background: none; border: none; padding: 0;">%s</code></a></p>
        <p><a href="%s" target="_blank" rel="noopener noreferrer" class="btn cbi-button cbi-button-positive">Open Admin Panel</a></p>
        <p>Log in with the admin password set in the General Settings tab.</p>
    </div>
    ]], ip, ip, href, display_url, href)
end

o = s:taboption("help", DummyValue, "_qr_footer", "")
o.rawhtml = true
o.cfgvalue = function()
    local ip = uci:get("openlink", "settings", "portal_ip") or "192.168.254.1"
    local port = uci:get("openlink", "settings", "port") or "7891"
    local portal_url = openlink_portal_base_url()
    local ip_fallback_url = "http://" .. ip .. ":" .. port .. "/"
    local admin_url = ip_fallback_url .. "admin/"
    local safe_portal_url = openlink_html_escape(portal_url)
    local safe_ip_fallback_url = openlink_html_escape(ip_fallback_url)
    local safe_admin_url = openlink_html_escape(admin_url)
    return '<div style="display:flex; flex-wrap:wrap; justify-content:center; align-items:stretch; gap:16px; margin-top:24px;">' ..
        '<div style="flex:1 1 260px; min-width:230px; text-align:center; padding:16px; border:1px solid var(--border-color); border-radius:8px; background:var(--background-color-high);">' ..
        '<h4 style="margin-top:0;">' .. translate("Portal Access") .. '</h4>' ..
        '<div id="openlink-portal-help-qr" style="margin:12px auto; text-align:center;"><span>Generating local QR code...</span></div>' ..
        '<p>' .. translate("Portal address") .. ': <a href="' .. safe_portal_url .. '">' .. safe_portal_url .. '</a></p>' ..
        '<p>' .. translate("IP fallback") .. ': <a href="' .. safe_ip_fallback_url .. '">' .. safe_ip_fallback_url .. '</a></p>' ..
        '<p style="font-size:0.9em;">' .. translate("Scan to open the captive portal login page. Use the IP fallback if local DNS is unavailable.") .. '</p></div>' ..
        '<div style="flex:1 1 260px; min-width:230px; text-align:center; padding:16px; border:1px solid var(--border-color); border-radius:8px; background:var(--background-color-high);">' ..
        '<h4 style="margin-top:0;">' .. translate("Admin Panel Address") .. '</h4>' ..
        '<div id="openlink-admin-help-qr" style="margin:12px auto; text-align:center;"><span>Generating local QR code...</span></div>' ..
        '<p><a href="' .. safe_admin_url .. '">' .. safe_admin_url .. '</a></p>' ..
        '<p style="font-size:0.9em;">' .. translate("Scan to open the administrator login page.") .. '</p></div></div>'
end

if edit_id and edit_id ~= "" and m and m.render then
    local __orig = m.render
    m.render = function(self, ...)
        local r = __orig(self, ...)
        luci.http.write([[
<script>setTimeout(function(){
  var tabs = document.querySelectorAll('li[data-tab="vouchers_mgmt"] a');
  if (tabs.length > 0) tabs[0].click();
}, 300);</script>
]])
        return r
    end
end



-- Invalid submissions and ordinary voucher actions must never leave UCI deltas.
m.state_handler = function(self, state)
    if not self.save and not self.openlink_r15_preexisting_pending and
        not self.openlink_r15_foreign_pending then
        -- Before on_before_commit, only this page's main config can have
        -- received form deltas. Never revert another app's chained configs.
        self.uci:revert("openlink")
    end
    return state
end

local function openlink_sync_theme()
    local theme = uci:get("openlink", "settings", "theme") or "default"
    local allowed = {
        default = true,
        modern = true,
        corporate = true,
        music = true,
        ["bangla-business"] = true
    }
    if not allowed[theme] then
        return false, translate("The selected portal theme is invalid.")
    end

    local rc = luci.sys.call(
        "/opt/voucher/voucher_server settings-set active_theme " ..
        util.shellquote(theme) .. " >/dev/null 2>&1"
    )
    if rc ~= 0 then
        return false, translate("Settings were saved, but theme synchronization failed.")
    end
    return true
end

-- Stage all secondary package changes inside the same LuCI-authenticated UCI
-- session before rpcd creates the checked-Apply snapshot.
m.on_before_commit = function(self)
    local changes = self.uci:changes()
    local foreign = openlink_find_foreign_changes(changes)
    if foreign then
        self.openlink_r15_stage_error = translate(
            "Another configuration page staged changes in %s; OpenLink refused to apply them."
        ):format(foreign)
        self.openlink_r15_block_apply = true
        self.uci:revert("openlink")
        self.save = false
        return
    end

    local action, classify_error = openlink_transaction.classify(changes)
    if not action then
        self.openlink_r15_stage_error = classify_error or "Could not classify OpenLink changes"
        self.openlink_r15_block_apply = true
        openlink_revert_transaction(self.uci)
        self.save = false
        return
    end

    action.opennds_reload = action.network == true or action.opennds == true or action.hostname == true
    action.opennds_was_running = action.opennds_reload and
        luci.sys.call("pidof opennds >/dev/null 2>&1") == 0 or false

    self.openlink_r15_action = action
    local ok, stage_error = openlink_transaction.stage(self.uci, action)
    if not ok then
        self.openlink_r15_stage_error = stage_error or "OpenLink configuration validation failed"
        self.openlink_r15_block_apply = true
        openlink_revert_transaction(self.uci)
        self.save = false
        return
    end

    -- Only changes that can affect connectivity or service lifecycle need
    -- checked rollback. Policy/content/theme updates touch OpenLink UCI only;
    -- commit them immediately without allocating rpcd's global rollback slot.
    local requires_confirmation = action.structural == true or
        action.opennds == true or action.lifecycle == true

    -- Keep CBI's normal apply hook so it does not commit every package in
    -- parsechain. The cursor proxy handles policy-only saves by committing
    -- just the OpenLink package and skipping rpcd's global rollback snapshot.
    self.apply_on_parse = true
    self.openlink_r15_fast_apply = not requires_confirmation
end

-- CBI's on_after_apply hook runs even when uci:apply() fails. Never infer
-- success from this callback: require a live rollback record owned by this
-- exact authenticated LuCI session.
m.on_after_apply = function(self)
    if self.openlink_r15_stage_error then
        self.message = translate("OpenLink changes were not applied: ") ..
            tostring(self.openlink_r15_stage_error)
        return
    end

    local action = self.openlink_r15_action or {}

    if not action.changed then
        self.message = translate("No OpenLink settings were changed.")
        return
    end

    if self.openlink_r15_fast_apply then
        if self.openlink_r15_apply_success ~= true then
            self.message = translate("OpenLink policy settings could not be applied: ") ..
                tostring(self.openlink_r15_apply_error or "unknown UCI error")
            return
        end

        if action.theme then
            local theme_ok, theme_error = openlink_sync_theme()
            if not theme_ok then
                self.message = theme_error
                return
            end
        end

        self.message = translate(
            "OpenLink policy and content settings were saved without a checked rollback or network service restart."
        )
        return
    end

    local is_pending, seconds, rollback_sid, rollback_token = self.uci:rollback_pending()
    local current_sid = dispatcher.context.authsession

    if not is_pending or rollback_sid ~= current_sid or
        type(rollback_token) ~= "string" or rollback_token == "" or
        rollback_token ~= self.openlink_r15_apply_token then
        openlink_revert_transaction(self.uci)
        self.message = translate(
            "Checked Apply did not create a rollback transaction for this LuCI session. No OpenLink follow-up actions were run."
        )
        return
    end

    local record = {
        owner = "openlink",
        session = rollback_sid,
        token = rollback_token,
        timeout = os.time() + math.max(1, math.floor(tonumber(seconds) or 1)),
        action = {
            structural = action.structural == true,
            opennds = action.opennds == true,
            lifecycle = action.lifecycle == true,
            theme = action.theme == true,
            hotspot_ttl = action.hotspot_ttl == true,
            opennds_reload = action.opennds_reload == true,
            opennds_was_running = action.opennds_was_running == true
        }
    }

    local stored, store_error = util.ubus("session", "set", {
        ubus_rpc_session = OPENLINK_SYSTEM_SESSION,
        values = { rollback = record }
    })
    if store_error then
        self.uci:rollback()
        self.message = translate(
            "OpenLink could not safely record rollback ownership; the router configuration was rolled back."
        )
        return
    end

    self.openlink_r15_pending = true
    self.openlink_r15_pending_seconds = seconds
    self.message = translate(
        "OpenLink configuration is applied provisionally. Verify connectivity, then confirm or roll back before the timeout."
    )
end

-- Ordinary CBI submissions (including voucher actions) do not Apply router
-- configuration. Discard their temporary CBI deltas; the voucher helpers have
-- already performed their separate backend operation.
m.commit_handler = function(self)
    if luci.http.formvalue("cbi.apply") ~= "1" then
        openlink_revert_transaction(self.uci)
    end
end


return m
