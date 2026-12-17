-- Shared, side-effect-free validation for OpenLink LuCI form handlers.
-- Keep form parsing outside the CBI model so it can be unit-tested on host Lua 5.1.
local M = {}

function M.parse_uint(value, minimum, maximum)
    if type(value) ~= "string" or not value:match("^%d+$") or #value > 10 then
        return nil
    end
    local number = tonumber(value)
    if not number or number % 1 ~= 0 or number < minimum or number > maximum then
        return nil
    end
    return number
end

function M.valid_price(value)
    if type(value) ~= "string" or #value == 0 or #value > 32 or
        not (value:match("^%d+$") or value:match("^%d+%.%d$") or value:match("^%d+%.%d%d$")) then
        return false
    end
    local number = tonumber(value)
    return number ~= nil and number >= 0 and number == number and number ~= math.huge
end

function M.parse_period_quotas(daily_upload_text, daily_download_text,
        monthly_upload_text, monthly_download_text, timezone)
    local daily_upload = M.parse_uint(daily_upload_text, 0, 2147483647)
    local daily_download = M.parse_uint(daily_download_text, 0, 2147483647)
    local monthly_upload = M.parse_uint(monthly_upload_text, 0, 2147483647)
    local monthly_download = M.parse_uint(monthly_download_text, 0, 2147483647)

    if daily_upload == nil or daily_download == nil or
        monthly_upload == nil or monthly_download == nil then
        return nil, "invalid daily/monthly quota value"
    end

    if type(timezone) ~= "string" or #timezone > 64 or
        (timezone ~= "" and not timezone:match("^[%w_+./%-]+$")) then
        return nil, "a valid IANA timezone is required for recurring quotas"
    end

    local recurring_enabled = daily_upload > 0 or daily_download > 0 or
        monthly_upload > 0 or monthly_download > 0
    if recurring_enabled and timezone == "" then
        return nil, "a valid IANA timezone is required for recurring quotas"
    end

    return {
        daily_upload = daily_upload,
        daily_download = daily_download,
        monthly_upload = monthly_upload,
        monthly_download = monthly_download,
        timezone = timezone
    }
end

return M
