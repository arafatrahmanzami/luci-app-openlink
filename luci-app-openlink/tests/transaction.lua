-- Run with: lua5.1 luci-app-openlink/tests/transaction.lua
local transaction = dofile("luci-app-openlink/luasrc/openlink/transaction.lua")

local function cursor_with(changes, result, err)
    local cursor = {
        pending = changes,
        commits = {},
        apply_calls = 0
    }
    function cursor:changes()
        return self.pending
    end
    function cursor:commit(config)
        self.commits[#self.commits + 1] = config
        return result ~= false, err
    end
    function cursor:apply()
        self.apply_calls = self.apply_calls + 1
        return false, "apply() must not be called for policy-only changes"
    end
    return cursor
end

-- Policy-only setting delta commits exactly the OpenLink package.
do
    local cursor = cursor_with({
        openlink = {
            { "set", "settings", "free_trial_enabled", "1" }
        }
    })
    local ok, err = transaction.commit_policy_only(cursor)
    assert(ok == true, tostring(err))
    assert(#cursor.commits == 1 and cursor.commits[1] == "openlink")
    assert(cursor.apply_calls == 0)
end

-- Any unrelated pending package blocks the policy-only fast path.
do
    local cursor = cursor_with({
        openlink = {
            { "set", "settings", "free_trial_enabled", "1" }
        },
        firewall = {
            { "set", "openlink", "enabled", "1" }
        }
    })
    local ok, err = transaction.commit_policy_only(cursor)
    assert(ok == false and type(err) == "string")
    assert(#cursor.commits == 0)
    assert(cursor.apply_calls == 0)
end

-- No pending changes is a successful no-op, with no UCI write.
do
    local cursor = cursor_with({})
    local ok, err = transaction.commit_policy_only(cursor)
    assert(ok == true, tostring(err))
    assert(#cursor.commits == 0)
    assert(cursor.apply_calls == 0)
end

-- A commit failure is reported and not converted into a success.
do
    local cursor = cursor_with({
        openlink = {
            { "set", "settings", "free_trial_enabled", "0" }
        }
    }, false, "simulated commit failure")
    local ok, err = transaction.commit_policy_only(cursor)
    assert(ok == false)
    assert(err == "simulated commit failure")
    assert(#cursor.commits == 1 and cursor.commits[1] == "openlink")
    assert(cursor.apply_calls == 0)
end

-- Malformed unrelated changes fail closed.
do
    local cursor = cursor_with({ firewall = "malformed" })
    local ok, err = transaction.commit_policy_only(cursor)
    assert(ok == false and type(err) == "string")
    assert(#cursor.commits == 0)
end

-- Local hostname validation: home.arpa is preferred; .local and malformed names are rejected.
do
    for _, hostname in ipairs({
        "hotspot.home.arpa",
        "portal.home.arpa",
        "portal.example.com",
        "xn--bcher-kva.de"
    }) do
        assert(transaction.valid_portal_hostname(hostname), "valid hostname rejected: " .. hostname)
    end

    for _, hostname in ipairs({
        "",
        "hotspot",
        "hotspot.local",
        "printer.local",
        "localhost",
        "portal..home.arpa",
        "-portal.home.arpa",
        "portal-.home.arpa",
        "http://hotspot.home.arpa",
        "hotspot.home.arpa:7891",
        "192.168.254.1",
        "999.1.1.1",
        "bad host.home.arpa",
        "home.arpa"
    }) do
        assert(not transaction.valid_portal_hostname(hostname), "invalid hostname accepted: " .. hostname)
    end
end

-- Hostname changes must use checked Apply and update DNS/FAS without staging timeout changes.
do
    local action, err = transaction.classify({
        openlink = {
            { "set", "settings", "portal_hostname_enabled", "1" }
        }
    })
    assert(action, tostring(err))
    assert(action.hostname == true)
    assert(action.dhcp == true)
    assert(action.opennds == false)
    assert(action.structural == true)
end

print("OpenLink policy-only and hostname transaction tests passed.")
