module("luci.controller.openlink", package.seeall)

local http = require "luci.http"
local util = require "luci.util"
local json = require "luci.jsonc"
local dispatcher = require "luci.dispatcher"
local uci = require "luci.model.uci".cursor()
local template = require "luci.template"
local fs = require "nixio.fs"
local sys = require "luci.sys"

local SYSTEM_SESSION = "00000000000000000000000000000000"

local function encode_query(value)
    return (tostring(value):gsub("([^%w%-_%.~])", function(c)
        return string.format("%%%02X", string.byte(c))
    end))
end

local function redirect_settings(status, message)
    http.redirect(dispatcher.build_url("admin", "services", "openlink") ..
        "?ol_status=" .. status .. "&ol_message=" .. encode_query(message or ""))
end

local function read_rollback_record()
    local result, err = util.ubus("session", "get", {
        ubus_rpc_session = SYSTEM_SESSION,
        keys = { "rollback" }
    })
    if err or type(result) ~= "table" or type(result.values) ~= "table" then
        return nil
    end
    if type(result.values.rollback) ~= "table" then return nil end
    return result.values.rollback
end

local function current_owned_transaction()
    local pending, seconds, rollback_sid, rollback_token = uci:rollback_pending()
    if not pending then return nil end

    local record = read_rollback_record()
    local current_sid = dispatcher.context.authsession
    if not record or record.owner ~= "openlink" or
        record.session ~= rollback_sid or record.token ~= rollback_token or
        rollback_sid ~= current_sid then
        return nil
    end

    return {
        record = record,
        seconds = seconds,
        session = rollback_sid,
        token = rollback_token
    }
end

local function restart_opennds()
    if not fs.access("/etc/init.d/opennds", "x") then
        return false, "OpenNDS init script is unavailable."
    end

    local rc = sys.call("/etc/init.d/opennds restart >/dev/null 2>&1")
    if rc ~= 0 or sys.call("pidof opennds >/dev/null 2>&1") ~= 0 then
        return false, "OpenNDS did not return to a running state after restart."
    end

    return true
end

local function render_confirm_page(transaction, error_message)
    template.render("openlink/confirm", {
        pending = transaction ~= nil,
        remaining = transaction and math.max(0, math.floor(transaction.seconds)) or 0,
        rollback_token = transaction and transaction.token or "",
        csrf_token = dispatcher.context.authtoken or "",
        confirm_url = dispatcher.build_url("admin", "services", "openlink", "confirm"),
        error_message = error_message or "",
        opennds_restart_pending = transaction and type(transaction.record.action) == "table" and
            transaction.record.action.opennds_reload == true and
            transaction.record.action.opennds_was_running == true or false,
        settings_url = dispatcher.build_url("admin", "services", "openlink")
    })
end

local function run_post_confirm_actions(record, session)
    local action = type(record.action) == "table" and record.action or {}
    local messages = {}

    if action.theme == true then
        local theme = uci:get("openlink", "settings", "theme") or "default"
        local allowed = {
            default = true,
            modern = true,
            corporate = true,
            music = true,
            ["bangla-business"] = true
        }
        if not allowed[theme] then
            messages[#messages + 1] = "Configuration confirmed, but the selected theme is invalid."
        else
            local result, err = util.ubus("openlink", "apply_action", {
                ubus_rpc_session = session,
                setup = false,
                theme = true
            })
            if err or type(result) ~= "table" or result.success ~= true then
                messages[#messages + 1] = "Configuration confirmed, but theme synchronization failed."
            end
        end
    end

    if action.lifecycle == true then
        local enabled = uci:get("openlink", "settings", "enabled")
        local method = enabled == "1" and "start_service" or "stop_service"
        local result, err = util.ubus("openlink", method, {
            ubus_rpc_session = session
        })
        if err or type(result) ~= "table" or result.success ~= true then
            messages[#messages + 1] = "Configuration confirmed, but the requested portal service state could not be verified."
        elseif method == "start_service" and action.opennds_reload == true and
            action.opennds_was_running == true then
            local restarted, restart_error = restart_opennds()
            if not restarted then
                messages[#messages + 1] = "Portal started, but OpenNDS could not reload the new gateway settings: " .. tostring(restart_error)
            end
        end
    end

    return messages
end

function index()
    local page = entry({ "admin", "services", "openlink" },
        cbi("openlink/settings"), _( "OpenLink Captive Portal" ), 60)
    page.dependent = true
    page.acl_depends = { "luci-app-openlink" }

    local confirm = entry({ "admin", "services", "openlink", "confirm" },
        call("action_confirm"))
    confirm.leaf = true
    confirm.acl_depends = { "luci-app-openlink" }

    local password = entry({ "admin", "services", "openlink", "password" },
        call("action_password"))
    password.leaf = true
    password.acl_depends = { "luci-app-openlink" }
end

function action_confirm()
    if http.getenv("REQUEST_METHOD") == "POST" then
        if not dispatcher.test_post_security() then return end

        local transaction = current_owned_transaction()
        local submitted_token = http.formvalue("rollback_token") or ""
        if not transaction or submitted_token == "" or
            submitted_token ~= transaction.token then
            http.status(403, "Forbidden")
            render_confirm_page(nil, "This confirmation is no longer valid. The router may already have rolled back the changes.")
            return
        end

        local decision = http.formvalue("decision")
        if decision == "rollback" then
            local ok, err = uci:rollback()
            if not ok then
                render_confirm_page(current_owned_transaction(),
                    "Rollback could not be completed: " .. tostring(err or "unknown UCI error"))
                return
            end

            -- OpenNDS has not been restarted while confirmation is pending.
            -- Its running process still uses the previous confirmed settings.
            -- Reverting the UCI snapshot therefore requires no daemon restart.
            redirect_settings("success", "OpenLink configuration was rolled back.")
            return
        elseif decision ~= "confirm" then
            http.status(400, "Bad Request")
            render_confirm_page(transaction, "Unknown confirmation action.")
            return
        end

        -- Read and validate the server-side action record before confirm clears it.
        local record = transaction.record
        local action = type(record.action) == "table" and record.action or {}
        local needs_opennds_restart = action.opennds_reload == true and
            action.opennds_was_running == true and action.lifecycle ~= true

        -- OpenNDS does not register a procd UCI reload trigger; its own
        -- OpenWrt documentation requires an explicit restart for config changes.
        -- Restart while rollback is still armed, so a failed restart can restore
        -- the old UCI files and reapply the old OpenNDS configuration.
        if needs_opennds_restart then
            if transaction.seconds < 20 then
                render_confirm_page(transaction,
                    "Too little rollback time remains to safely restart OpenNDS. Let the transaction roll back, then apply the change again.")
                return
            end

            local restarted, restart_error = restart_opennds()
            if not restarted then
                local rolled_back, rollback_error = uci:rollback()
                local restored, restore_error = false, nil
                if rolled_back then
                    restored, restore_error = restart_opennds()
                end
                local message = "OpenNDS restart failed: " .. tostring(restart_error)
                if rolled_back then
                    message = message .. " The UCI transaction was rolled back."
                    if not restored then
                        message = message .. " Restoring the previous OpenNDS runtime also failed: " .. tostring(restore_error)
                    end
                else
                    message = message .. " UCI rollback failed: " .. tostring(rollback_error or "unknown UCI error")
                end
                http.status(500, "OpenNDS restart failed")
                render_confirm_page(nil, message)
                return
            end
        end

        local ok, err = uci:confirm(transaction.token)
        if not ok then
            local rolled_back, rollback_error = uci:rollback()
            local restored, restore_error = false, nil
            if needs_opennds_restart and rolled_back then
                restored, restore_error = restart_opennds()
            end
            local message = "Confirmation failed: " .. tostring(err or "unknown UCI error")
            if rolled_back then
                message = message .. " The configuration was rolled back."
                if needs_opennds_restart and not restored then
                    message = message .. " Restoring the previous OpenNDS runtime failed: " .. tostring(restore_error)
                end
            elseif rollback_error then
                message = message .. " Rollback also failed: " .. tostring(rollback_error)
            end
            http.status(500, "Confirmation failed")
            render_confirm_page(nil, message)
            return
        end

        local messages = run_post_confirm_actions(record, transaction.session)
        if #messages > 0 then
            redirect_settings("error", table.concat(messages, " "))
        else
            redirect_settings("success", "OpenLink configuration confirmed successfully.")
        end
        return
    end

    render_confirm_page(current_owned_transaction(), nil)
end

function action_password()
    if not dispatcher.test_post_security() then return end

    local password = http.formvalue("password")
    if type(password) ~= "string" or #password < 12 or #password > 72 or
        password:find("[\r\n]") then
        http.status(400, "Bad Request")
        http.prepare_content("application/json")
        http.write(json.stringify({
            success = false,
            error = "Password must be 12-72 bytes and contain no line breaks."
        }))
        return
    end

    if not fs.access("/opt/voucher/voucher_server", "x") then
        http.status(503, "Service Unavailable")
        http.prepare_content("application/json")
        http.write(json.stringify({ success = false, error = "OpenLink credential backend is unavailable." }))
        return
    end

    -- The command string is static. The password is sent only on stdin, never
    -- interpolated into a shell command, UCI option, log, or redirect URL.
    local pipe = io.popen("/opt/voucher/voucher_server credential-set 2>/dev/null", "w")
    if not pipe then
        http.status(503, "Service Unavailable")
        http.prepare_content("application/json")
        http.write(json.stringify({ success = false, error = "Could not start the credential backend." }))
        return
    end

    local wrote = pipe:write(password, "\n")
    local closed, _, code = pipe:close()
    if not wrote or not closed or (code and code ~= 0) then
        http.status(500, "Internal Server Error")
        http.prepare_content("application/json")
        http.write(json.stringify({ success = false, error = "Administrator password update failed." }))
        return
    end

    http.prepare_content("application/json")
    http.write(json.stringify({ success = true }))
end
