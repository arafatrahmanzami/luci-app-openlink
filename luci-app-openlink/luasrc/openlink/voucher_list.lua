local M = {}

-- Attach a display-only serial to each voucher without changing its stored ID.
-- ipairs preserves the database/list order and produces a fresh 1..N sequence
-- after deletions or other changes to the visible list.
function M.with_serials(vouchers)
    local rows = {}
    if type(vouchers) ~= "table" then
        return rows
    end

    for serial, voucher in ipairs(vouchers) do
        rows[#rows + 1] = {
            serial = serial,
            voucher = voucher
        }
    end

    return rows
end

return M
