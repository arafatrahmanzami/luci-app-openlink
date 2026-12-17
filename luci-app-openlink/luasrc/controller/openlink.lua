module("luci.controller.openlink", package.seeall)

local http = require "luci.http"
local util = require "luci.util"
local json = require "luci.jsonc"
local dispatcher = require "luci.dispatcher"
local uci = require "luci.model.uci".cursor()
local template = require "luci.template"
local fs = require "nixio.fs"
local nixio = require "nixio"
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

    if action.hotspot_ttl == true then
        local result, err = util.ubus("openlink", "apply_action", {
            ubus_rpc_session = session,
            setup = false,
            theme = false,
            hotspot_ttl = true
        })
        if err or type(result) ~= "table" or result.success ~= true then
            messages[#messages + 1] = "Configuration confirmed, but hotspot TTL/Hop Limit rules could not be synchronized: " ..
                tostring(result and result.error or err or "unknown error")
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

    local payments = entry({ "admin", "services", "openlink", "payments" },
        call("action_payments"), _("Payments & Providers"), 61)
    payments.leaf = true
    payments.acl_depends = { "luci-app-openlink" }

    local password = entry({ "admin", "services", "openlink", "password" },
        call("action_password"))
    password.leaf = true
    password.acl_depends = { "luci-app-openlink" }

    local music = entry({ "admin", "services", "openlink", "music" },
        call("action_music_upload"))
    music.leaf = true
    music.acl_depends = { "luci-app-openlink" }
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

-- Optional Music Theme audio upload. This route replaces only the static MP3
-- served by the portal; it does not change UCI, firewall rules or service state.
local MUSIC_AUDIO_DIR = "/www/voucher"
local MUSIC_AUDIO_PATH = MUSIC_AUDIO_DIR .. "/music.mp3"
local MUSIC_UPLOAD_LIMIT = 5 * 1024 * 1024

local function music_json_response(status, success, message)
    local reason = ({
        [200] = "OK",
        [400] = "Bad Request",
        [403] = "Forbidden",
        [405] = "Method Not Allowed",
        [411] = "Length Required",
        [409] = "Conflict",
        [413] = "Payload Too Large",
        [500] = "Internal Server Error",
        [503] = "Service Unavailable"
    })[status] or "Error"
    http.status(status, reason)
    http.prepare_content("application/json")
    http.write(json.stringify({
        success = success == true,
        message = tostring(message or "")
    }) or '{"success":false,"message":"Response encoding failed."}')
end

-- This deliberately validates MP3 container/frame markers, not every audio
-- frame. It is a lightweight format check, not a substitute for an MP3 decoder.
local function openlink_valid_mp3(path, size)
    if type(size) ~= "number" or size < 128 or size > MUSIC_UPLOAD_LIMIT then
        return false
    end

    local file = io.open(path, "rb")
    if not file then return false end

    local header = file:read(10) or ""
    local offset = 0

    if header:sub(1, 3) == "ID3" then
        local major, revision, flags, a, b, c, d = header:byte(4, 10)
        if not major or major < 2 or major > 4 or revision == 255 or
            not a or a > 127 or b > 127 or c > 127 or d > 127 then
            file:close()
            return false
        end

        local tag_size = a * 2097152 + b * 16384 + c * 128 + d
        if tag_size > size - 10 then
            file:close()
            return false
        end
        offset = 10 + tag_size
        if major == 4 and flags and math.floor(flags / 16) % 2 == 1 then
            offset = offset + 10
        end
        if offset + 4 > size then
            file:close()
            return false
        end
    end

    file:seek("set", offset)
    local frame = file:read(4) or ""
    file:close()

    local first, second, third = frame:byte(1, 3)
    if first ~= 255 or not second or second < 224 or second > 251 then
        return false
    end

    local layer = math.floor(second / 4) % 4
    local sample_rate_index = math.floor((third or 0) / 4) % 4
    return layer ~= 0 and sample_rate_index ~= 3
end

function action_music_upload()
    if http.getenv("REQUEST_METHOD") ~= "POST" then
        music_json_response(405, false, "POST is required.")
        return
    end

    local content_length = tonumber(http.getenv("CONTENT_LENGTH") or "")
    if not content_length or content_length < 1 then
        music_json_response(411, false, "A Content-Length header is required for the bounded MP3 upload.")
        return
    end
    if content_length > MUSIC_UPLOAD_LIMIT + 65536 then
        music_json_response(413, false, "The MP3 must be no larger than 5 MiB.")
        return
    end

    local directory_stat = fs.lstat(MUSIC_AUDIO_DIR)
    if not directory_stat or directory_stat.type ~= "dir" then
        music_json_response(503, false, "The portal audio directory is unavailable.")
        return
    end

    local temp_path = string.format("%s/.music-upload-%d-%d-%06d.tmp",
        MUSIC_AUDIO_DIR, nixio.getpid(), os.time(), math.random(0, 999999))
    local upload_file
    local upload_seen = false
    local upload_active = false
    local upload_complete = false
    local upload_bytes = 0
    local upload_error

    local function close_upload_file()
        if upload_file then
            local ok, err = upload_file:close()
            upload_file = nil
            if not ok and not upload_error then
                upload_error = "Could not finish writing the uploaded MP3: " ..
                    tostring(err or "write error")
            end
        end
    end

    local function cleanup_upload()
        close_upload_file()
        fs.unlink(temp_path)
    end

    -- Stream the file part to disk; never hold a user-supplied MP3 in RAM.
    http.setfilehandler(function(meta, chunk, eof)
        if type(meta) == "table" and meta.name then
            if meta.name == "music_file" then
                if not upload_seen then
                    upload_seen = true
                    local original_name = tostring(meta.file or "")
                    local basename = original_name:gsub("\\", "/"):match("([^/]+)$") or ""
                    if not basename:lower():match("%.mp3$") then
                        upload_error = "Choose an MP3 file with a .mp3 filename."
                    else
                        upload_file = io.open(temp_path, "wb")
                        if not upload_file then
                            upload_error = "Could not create a temporary file in the portal directory."
                        else
                            upload_active = true
                        end
                    end
                elseif upload_complete then
                    upload_error = "Only one MP3 file may be uploaded at a time."
                elseif not upload_active then
                    upload_error = upload_error or "The MP3 upload could not be opened."
                end
                -- LuCI may repeat the current part metadata for each chunk.
                -- When the file is already active, keep streaming the same part.
            elseif meta.file then
                upload_error = "Unexpected file field in upload."
                close_upload_file()
                upload_active = false
            end
        end

        if upload_active and type(chunk) == "string" and #chunk > 0 then
            upload_bytes = upload_bytes + #chunk
            if upload_bytes > MUSIC_UPLOAD_LIMIT then
                upload_error = "The MP3 must be no larger than 5 MiB."
                close_upload_file()
                upload_active = false
            elseif upload_file and not upload_error then
                local ok, err = upload_file:write(chunk)
                if not ok then
                    upload_error = "Could not write the uploaded MP3: " ..
                        tostring(err or "write error")
                    close_upload_file()
                    upload_active = false
                end
            end
        end

        if upload_active and eof then
            close_upload_file()
            upload_active = false
            upload_complete = true
        end
    end)

    -- Set the streaming handler before CSRF validation parses the multipart body.
    if not dispatcher.test_post_security() then
        cleanup_upload()
        return
    end

    local action = http.formvalue("music_action") or "upload"
    if action == "remove" then
        if upload_seen then
            cleanup_upload()
            music_json_response(400, false, "Do not attach a file when removing the audio.")
            return
        end

        local current = fs.lstat(MUSIC_AUDIO_PATH)
        if not current then
            music_json_response(200, true, "No custom MP3 is currently installed.")
            return
        end
        if current.type ~= "reg" then
            music_json_response(409, false,
                "The installed audio path is not a regular file; it was left unchanged.")
            return
        end
        local removed, err = fs.unlink(MUSIC_AUDIO_PATH)
        if not removed then
            music_json_response(500, false,
                "Could not remove the MP3: " .. tostring(err or "filesystem error"))
            return
        end
        music_json_response(200, true,
            "Audio removed. The Music Theme will be silent until another MP3 is uploaded.")
        return
    elseif action ~= "upload" then
        cleanup_upload()
        music_json_response(400, false, "Unknown Music Theme audio action.")
        return
    end

    if upload_error then
        cleanup_upload()
        music_json_response(400, false, upload_error)
        return
    end
    if not upload_seen or not upload_complete or upload_bytes <= 0 then
        cleanup_upload()
        music_json_response(400, false, "Choose one non-empty MP3 file first.")
        return
    end

    local temp_stat = fs.lstat(temp_path)
    if not temp_stat or temp_stat.type ~= "reg" or temp_stat.size ~= upload_bytes or
        not openlink_valid_mp3(temp_path, upload_bytes) then
        cleanup_upload()
        music_json_response(400, false,
            "The uploaded file does not contain a recognised MP3 header.")
        return
    end

    local current = fs.lstat(MUSIC_AUDIO_PATH)
    if current and current.type ~= "reg" then
        cleanup_upload()
        music_json_response(409, false,
            "The existing audio path is not a regular file; it was left unchanged.")
        return
    end

    if not fs.chmod(temp_path, 420) then
        cleanup_upload()
        music_json_response(500, false,
            "Could not set safe permissions on the uploaded MP3.")
        return
    end

    local moved, move_error = fs.rename(temp_path, MUSIC_AUDIO_PATH)
    if not moved then
        cleanup_upload()
        music_json_response(500, false,
            "Could not apply the uploaded MP3: " .. tostring(move_error or "rename failed"))
        return
    end

    music_json_response(200, true,
        "MP3 uploaded and applied. New Music Theme portal loads will use this track; no service restart is required.")
end



function action_payments()
    local admin_url = ""
    local luci_origin = ""
    if uci:get("openlink", "settings", "admin_https_enabled") == "1" then
        local bind = uci:get("openlink", "settings", "admin_https_bind") or ""
        local host, port = bind:match("^([0-9%.]+):([0-9]+)$")
        local port_number = tonumber(port)
        local valid = host and #host <= 15 and port_number and port_number >= 1 and port_number <= 65535
        local octets = 0
        if valid then
            for part in host:gmatch("[0-9]+") do
                local number = tonumber(part)
                if not number or number < 0 or number > 255 then valid = false break end
                octets = octets + 1
            end
            valid = valid and octets == 4 and not host:match("^127%.") and host ~= "0.0.0.0"
        end
        if valid then
            admin_url = "https://" .. host .. ":" .. port .. "/admin/?page=payments"
            luci_origin = uci:get("openlink", "settings", "admin_https_luci_origin") or ""
            if luci_origin == "" then luci_origin = "https://" .. host end
        end
    end
    template.render("openlink/payments", {
        admin_url = admin_url,
        luci_origin = luci_origin,
        settings_url = dispatcher.build_url("admin", "services", "openlink")
    })
end
