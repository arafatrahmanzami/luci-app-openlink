local voucher_list = dofile("luci-app-openlink/luasrc/openlink/voucher_list.lua")

local function assert_equal(actual, expected, message)
    if actual ~= expected then
        error((message or "values differ") ..
            ": expected " .. tostring(expected) ..
            ", got " .. tostring(actual))
    end
end

local records = {
    { id = 3, code = "FIRST" },
    { id = 4, code = "SECOND" },
    { id = 6, code = "FOURTH" }
}

local rows = voucher_list.with_serials(records)
assert_equal(#rows, 3, "row count")
for index, row in ipairs(rows) do
    assert_equal(row.serial, index, "visible serial")
    assert_equal(row.voucher, records[index], "voucher reference/order")
    assert_equal(row.voucher.id, records[index].id, "persistent voucher ID")
end

-- Serial numbering starts at one for the current visible list, while the
-- underlying IDs stay unchanged and may legitimately contain gaps.
assert_equal(rows[1].serial, 1, "first visible serial after deletion")
assert_equal(rows[1].voucher.id, 3, "first persistent ID after deletion")
assert_equal(rows[3].serial, 3, "last visible serial after deletion")
assert_equal(rows[3].voucher.id, 6, "last persistent ID after deletion")
assert_equal(records[1].id, 3, "source records remain unchanged")

assert_equal(#voucher_list.with_serials({}), 0, "empty list")
assert_equal(#voucher_list.with_serials(nil), 0, "missing list")

print("Voucher list serial regression tests passed.")
