-- Run with: lua5.1 luci-app-openlink/tests/form.lua
local form = dofile("luci-app-openlink/luasrc/openlink/form.lua")

local function eq(actual, expected, label)
    assert(actual == expected, (label or "value") .. ": expected " ..
        tostring(expected) .. ", got " .. tostring(actual))
end

for _, case in ipairs({
    {"0", 0, 0, 0},
    {"1", 1, 0, 16},
    {"2147483647", 2147483647, 0, 2147483647}
}) do
    eq(form.parse_uint(case[1], case[3], case[4]), case[2], "parse_uint " .. case[1])
end

for _, value in ipairs({"", "-1", "+1", "1.0", "1e3", " 1", "1 ", "2147483648", "00000000000"}) do
    eq(form.parse_uint(value, 0, 2147483647), nil, "reject unsigned integer " .. string.format("%q", value))
end
eq(form.parse_uint("16", 1, 16), 16, "device limit upper bound")
eq(form.parse_uint("17", 1, 16), nil, "device limit over upper bound")

for _, value in ipairs({"0", "12", "12.3", "12.34", "999999999999999999999999"}) do
    eq(form.valid_price(value), true, "valid price " .. value)
end
for _, value in ipairs({"", "-1", "+1", "1.234", "1e3", "NaN", "Infinity", "1.", ".5", "1.00x"}) do
    eq(form.valid_price(value), false, "invalid price " .. string.format("%q", value))
end

local unlimited = assert(form.parse_period_quotas("0", "0", "0", "0", ""))
eq(unlimited.daily_upload, 0, "unlimited daily upload")
eq(unlimited.monthly_download, 0, "unlimited monthly download")
eq(unlimited.timezone, "", "unlimited timezone")

local recurring = assert(form.parse_period_quotas("100", "200", "300", "400", "Asia/Dhaka"))
eq(recurring.daily_upload, 100, "daily upload")
eq(recurring.daily_download, 200, "daily download")
eq(recurring.monthly_upload, 300, "monthly upload")
eq(recurring.monthly_download, 400, "monthly download")
eq(recurring.timezone, "Asia/Dhaka", "timezone")

local invalid, err = form.parse_period_quotas("1", "0", "0", "0", "")
eq(invalid, nil, "recurring quota requires timezone")
assert(err:find("timezone", 1, true), "missing timezone error should be actionable")

invalid = form.parse_period_quotas("1x", "0", "0", "0", "Asia/Dhaka")
eq(invalid, nil, "malformed quota rejected")
invalid = form.parse_period_quotas("0", "0", "0", "0", "Asia/Dhaka\n")
eq(invalid, nil, "control character in timezone rejected")
invalid = form.parse_period_quotas("0", "0", "0", "0", string.rep("a", 65))
eq(invalid, nil, "oversized timezone rejected")

print("OpenLink LuCI form validation tests passed.")
