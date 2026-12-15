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

-- Device identity policy is an OpenLink-only setting. Saving it must not
-- trigger network, firewall, DHCP, OpenNDS or lifecycle changes.
do
    for _, mode in ipairs({ "browser", "mac", "hybrid" }) do
        local action, err = transaction.classify({
            openlink = {
                { "set", "settings", "device_identity_mode", mode }
            }
        })
        assert(action, tostring(err))
        assert(action.policy == true)
        assert(action.structural == false)
        assert(action.network == false)
        assert(action.firewall == false)
        assert(action.dhcp == false)
        assert(action.opennds == false)
        assert(action.lifecycle == false)
    end
end

-- Hotspot TTL changes are firewall/structural changes and use checked Apply.
do
    for _, option in ipairs({ "hotspot_ttl_enabled", "hotspot_ipv4_ttl",
        "hotspot_ipv6_hoplimit", "hotspot_ttl_direction" }) do
        local action, err = transaction.classify({
            openlink = { { "set", "settings", option, "1" } }
        })
        assert(action, tostring(err))
        assert(action.firewall == true and action.structural == true)
        assert(action.hotspot_ttl == true)
    end
end

-- The WAN-forwarding toggle must not cause a second, unrelated TTL fragment sync.
do
    local action, err = transaction.classify({
        openlink = { { "set", "settings", "fw_forward", "0" } }
    })
    assert(action, tostring(err))
    assert(action.firewall == true and action.structural == true)
    assert(action.hotspot_ttl ~= true)
end

-- Gateway-interface changes also regenerate the interface-scoped TTL fragment.
do
    local action, err = transaction.classify({
        openlink = { { "set", "settings", "interface", "br-guest-new" } }
    })
    assert(action, tostring(err))
    assert(action.network == true and action.hotspot_ttl == true)
end

-- Hotspot SSID binding and guest isolation are structural changes; they must
-- flow through checked Apply rather than the policy-only commit path.
do
    local action, err = transaction.classify({
        openlink = {
            { "set", "settings", "voucher_bind_2g", "guest24" }
        }
    })
    assert(action, tostring(err))
    assert(action.wireless == true and action.structural == true)
    assert(action.network == false and action.firewall == false)

    action, err = transaction.classify({
        openlink = {
            { "set", "settings", "guest_isolation_enabled", "1" }
        }
    })
    assert(action, tostring(err))
    assert(action.firewall == true and action.wireless == true and action.structural == true)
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


-- Hostname DNS record ownership/update/cleanup tests use a minimal UCI cursor.
local function hostname_cursor(seed)
    local db = seed or {
        dhcp = {
            dnsmasq = { [".type"] = "dnsmasq", ["local"] = { "/lan/" } }
        },
        openlink = { settings = { [".type"] = "settings" } }
    }
    local cursor = { db = db }

    function cursor:get(config, section, option)
        local sections = self.db[config]
        local value = sections and sections[section]
        if not value then return nil end
        if option then return value[option] end
        return value[".type"]
    end

    function cursor:get_all(config, section)
        local sections = self.db[config]
        local value = sections and sections[section]
        if not value then return nil end
        local copy = {}
        for key, item in pairs(value) do
            if type(item) == "table" then
                local list = {}
                for i, entry in ipairs(item) do list[i] = entry end
                copy[key] = list
            else
                copy[key] = item
            end
        end
        return copy
    end

    function cursor:set(config, section, option, value)
        self.db[config] = self.db[config] or {}
        if value == nil then
            self.db[config][section] = { [".type"] = option }
        else
            self.db[config][section] = self.db[config][section] or { [".type"] = "settings" }
            self.db[config][section][option] = value
        end
        return true
    end

    function cursor:tset(config, section, values)
        self.db[config] = self.db[config] or {}
        self.db[config][section] = self.db[config][section] or { [".type"] = "settings" }
        for key, value in pairs(values) do
            self.db[config][section][key] = value
        end
        return true
    end

    function cursor:delete(config, section, option)
        local sections = self.db[config]
        local value = sections and sections[section]
        if not value then return true end
        if option then value[option] = nil else sections[section] = nil end
        return true
    end

    function cursor:get_list(config, section, option)
        local value = self.db[config] and self.db[config][section]
        if not value or type(value[option]) ~= "table" then return {} end
        local copy = {}
        for i, entry in ipairs(value[option]) do copy[i] = entry end
        return copy
    end

    function cursor:set_list(config, section, option, values)
        self.db[config] = self.db[config] or {}
        self.db[config][section] = self.db[config][section] or { [".type"] = "dnsmasq" }
        local copy = {}
        for i, entry in ipairs(values) do copy[i] = entry end
        self.db[config][section][option] = copy
        return true
    end

    function cursor:foreach(config, section_type, callback)
        local sections = self.db[config] or {}
        for name, value in pairs(sections) do
            if value[".type"] == section_type then
                local entry = {}
                for key, item in pairs(value) do entry[key] = item end
                entry[".name"] = name
                callback(entry)
            end
        end
        return true
    end

    return cursor
end

local function portal_hostname_settings(hostname, ip, enabled)
    return {
        portal_hostname = hostname or "hotspot.home.arpa",
        portal_ip = ip or "192.168.254.1",
        portal_hostname_enabled = enabled or "1"
    }
end

-- Create a record and track the exact values OpenLink owns.
do
    local cursor = hostname_cursor()
    transaction.stage_portal_hostname_dns(cursor, portal_hostname_settings())
    local record = cursor:get_all("dhcp", "openlink_portal_hostname")
    assert(record and record[".type"] == "domain")
    assert(record.name == "hotspot.home.arpa" and record.ip == "192.168.254.1")
    assert(cursor:get("openlink", "settings", "portal_hostname_record_managed") == "1")
    assert(cursor:get("openlink", "settings", "portal_hostname_record_name") == "hotspot.home.arpa")
    assert(cursor:get("openlink", "settings", "portal_hostname_record_ip") == "192.168.254.1")
    local local_domains = cursor:get_list("dhcp", "dnsmasq", "local")
    assert(#local_domains == 2 and local_domains[2] == "/home.arpa/")
end

-- Updating the gateway and name together is safe when the record still matches
-- the exact previously tracked values.
do
    local cursor = hostname_cursor()
    transaction.stage_portal_hostname_dns(cursor, portal_hostname_settings("hotspot.home.arpa", "192.168.254.1"))
    transaction.stage_portal_hostname_dns(cursor, portal_hostname_settings("portal.home.arpa", "192.168.254.2"))
    local record = cursor:get_all("dhcp", "openlink_portal_hostname")
    assert(record.name == "portal.home.arpa" and record.ip == "192.168.254.2")
    assert(cursor:get("openlink", "settings", "portal_hostname_record_name") == "portal.home.arpa")
    assert(cursor:get("openlink", "settings", "portal_hostname_record_ip") == "192.168.254.2")
end

-- Disabling at the same time as changing the portal IP removes the old
-- OpenLink-owned record using its saved ownership tuple, not the new IP.
do
    local cursor = hostname_cursor()
    transaction.stage_portal_hostname_dns(cursor, portal_hostname_settings("hotspot.home.arpa", "192.168.254.1"))
    local disabled = portal_hostname_settings("hotspot.home.arpa", "192.168.254.9", "0")
    transaction.stage_portal_hostname_dns(cursor, disabled)
    assert(cursor:get("dhcp", "openlink_portal_hostname") == nil)
    assert(cursor:get("openlink", "settings", "portal_hostname_record_managed") == nil)
    assert(cursor:get("openlink", "settings", "portal_hostname_record_name") == nil)
    assert(cursor:get("openlink", "settings", "portal_hostname_record_ip") == nil)
end

-- Existing matching administrator-owned records are reused but never claimed
-- or removed by OpenLink.
do
    local cursor = hostname_cursor({
        dhcp = {
            dnsmasq = { [".type"] = "dnsmasq", ["local"] = { "/home.arpa/" } },
            openlink_portal_hostname = {
                [".type"] = "domain",
                name = "hotspot.home.arpa",
                ip = "192.168.254.1"
            }
        },
        openlink = { settings = { [".type"] = "settings" } }
    })
    transaction.stage_portal_hostname_dns(cursor, portal_hostname_settings())
    assert(cursor:get("openlink", "settings", "portal_hostname_record_managed") == nil)
    transaction.stage_portal_hostname_dns(cursor, portal_hostname_settings("hotspot.home.arpa", "192.168.254.1", "0"))
    assert(cursor:get_all("dhcp", "openlink_portal_hostname") ~= nil)
end

-- Conflicting or externally modified records fail closed and remain untouched.
do
    local cursor = hostname_cursor({
        dhcp = {
            dnsmasq = { [".type"] = "dnsmasq", ["local"] = {} },
            openlink_portal_hostname = {
                [".type"] = "domain",
                name = "other.home.arpa",
                ip = "192.168.254.9"
            }
        },
        openlink = { settings = { [".type"] = "settings" } }
    })
    local ok = pcall(transaction.stage_portal_hostname_dns, cursor, portal_hostname_settings())
    assert(not ok)
    local record = cursor:get_all("dhcp", "openlink_portal_hostname")
    assert(record.name == "other.home.arpa" and record.ip == "192.168.254.9")
end

do
    local cursor = hostname_cursor()
    transaction.stage_portal_hostname_dns(cursor, portal_hostname_settings())
    -- Simulate a manual dnsmasq edit after OpenLink created its record.
    cursor.db.dhcp.openlink_portal_hostname.ip = "192.168.254.77"
    local ok = pcall(transaction.stage_portal_hostname_dns, cursor, portal_hostname_settings("portal.home.arpa", "192.168.254.2"))
    assert(not ok)
    local record = cursor:get_all("dhcp", "openlink_portal_hostname")
    assert(record.ip == "192.168.254.77")
end



-- The checked transaction writes a real FAS FQDN only when local hostname
-- mode is active; disabling it removes the UCI option rather than writing
-- a fake "disabled" hostname.
do
    -- M.stage reads the pending UCI values from the cursor, not from the
    -- classifier's change-record argument. Model the staged setting here.
    local cursor = hostname_cursor({
        dhcp = {
            dnsmasq = { [".type"] = "dnsmasq", ["local"] = { "/lan/" } }
        },
        openlink = {
            settings = {
                [".type"] = "settings",
                portal_hostname_enabled = "1",
                portal_hostname = "hotspot.home.arpa",
                portal_ip = "192.168.254.1",
                dhcp_enabled = "1"
            }
        }
    })
    local action, err = transaction.classify({
        openlink = {
            { "set", "settings", "portal_hostname_enabled", "1" }
        }
    })
    assert(action, tostring(err))
    local ok, stage_error = transaction.stage(cursor, action)
    assert(ok, tostring(stage_error))
    assert(cursor:get("opennds", "setup", "fasremotefqdn") == "hotspot.home.arpa")
    local garden = cursor:get_list("opennds", "setup", "walledgarden_fqdn_list")
    assert(#garden == 2 and garden[1] == "192.168.254.1" and garden[2] == "hotspot.home.arpa")
end

do
    local cursor = hostname_cursor({
        dhcp = {
            dnsmasq = { [".type"] = "dnsmasq", ["local"] = { "/home.arpa/" } },
            voucher = { [".type"] = "dhcp", dhcp_option = { "6,192.168.254.1" } },
            openlink_portal_hostname = {
                [".type"] = "domain",
                name = "hotspot.home.arpa",
                ip = "192.168.254.1"
            }
        },
        openlink = {
            settings = {
                [".type"] = "settings",
                portal_hostname_enabled = "0",
                portal_hostname = "hotspot.home.arpa",
                portal_ip = "192.168.254.1",
                portal_hostname_record_managed = "1",
                portal_hostname_record_name = "hotspot.home.arpa",
                portal_hostname_record_ip = "192.168.254.1"
            }
        },
        opennds = {
            setup = {
                [".type"] = "opennds",
                fasremotefqdn = "hotspot.home.arpa",
                walledgarden_fqdn_list = { "192.168.254.1", "hotspot.home.arpa" }
            }
        }
    })
    local action, err = transaction.classify({
        openlink = {
            { "set", "settings", "portal_hostname_enabled", "0" }
        }
    })
    assert(action, tostring(err))
    local ok, stage_error = transaction.stage(cursor, action)
    assert(ok, tostring(stage_error))
    assert(cursor:get("opennds", "setup", "fasremotefqdn") == nil)
    local garden = cursor:get_list("opennds", "setup", "walledgarden_fqdn_list")
    assert(#garden == 1 and garden[1] == "192.168.254.1")
end

-- Hostname mode cannot be enabled while OpenLink guest DHCP/DNS is disabled.
do
    local cursor = hostname_cursor({
        dhcp = {
            dnsmasq = { [".type"] = "dnsmasq", ["local"] = {} }
        },
        openlink = {
            settings = {
                [".type"] = "settings",
                portal_hostname_enabled = "1",
                portal_hostname = "hotspot.home.arpa",
                dhcp_enabled = "0"
            }
        }
    })
    local action, err = transaction.classify({
        openlink = {
            { "set", "settings", "portal_hostname_enabled", "1" }
        }
    })
    assert(action, tostring(err))
    local ok, stage_error = transaction.stage(cursor, action)
    assert(ok == false and tostring(stage_error):find("requires the OpenLink guest DHCP/DNS service"))
end


-- Firewall reconciliation removes duplicate OpenLink-owned UCI entries while
-- preserving unrelated zones, forwardings, and rules.
do
    local cursor = hostname_cursor({
        openlink = {
            settings = {
                [".type"] = "settings",
                fw_forward = "1"
            }
        },
        firewall = {
            openlink = {
                [".type"] = "zone",
                name = "openlink",
                input = "DROP",
                network = "old"
            },
            old_openlink_zone = {
                [".type"] = "zone",
                name = "openlink",
                input = "ACCEPT",
                network = "voucher"
            },
            lan = {
                [".type"] = "zone",
                name = "lan",
                input = "ACCEPT",
                network = "lan"
            },
            openlink_wan = {
                [".type"] = "forwarding",
                src = "openlink",
                dest = "wan"
            },
            old_openlink_forward = {
                [".type"] = "forwarding",
                src = "openlink",
                dest = "wan"
            },
            lan_wan = {
                [".type"] = "forwarding",
                src = "lan",
                dest = "wan"
            },
            nds_portal = {
                [".type"] = "rule",
                name = "Old OpenLink Portal Rule",
                src = "openlink"
            },
            old_openlink_portal = {
                [".type"] = "rule",
                name = "Allow-OpenLink-Portal",
                src = "openlink"
            },
            unrelated_portal = {
                [".type"] = "rule",
                name = "Allow-Other-Service",
                src = "openlink"
            }
        }
    })

    local action, classify_error = transaction.classify({
        openlink = {
            { "set", "settings", "fw_forward", "1" }
        }
    })
    assert(action, tostring(classify_error))
    assert(action.firewall == true)

    local ok, stage_error = transaction.stage(cursor, action)
    assert(ok, tostring(stage_error))

    local function matching_count(section_type, predicate)
        local count = 0
        for _, section in pairs(cursor.db.firewall) do
            if section[".type"] == section_type and predicate(section) then
                count = count + 1
            end
        end
        return count
    end

    assert(matching_count("zone", function(section)
        return section.name == "openlink"
    end) == 1, "duplicate OpenLink firewall zones remain")

    assert(matching_count("forwarding", function(section)
        return section.src == "openlink" and section.dest == "wan"
    end) == 1, "duplicate OpenLink-to-WAN forwardings remain")

    assert(matching_count("rule", function(section)
        return section.name == "Allow-OpenLink-Portal" and section.src == "openlink"
    end) == 1, "duplicate OpenLink portal firewall rules remain")

    assert(cursor.db.firewall.lan ~= nil, "unrelated LAN zone was removed")
    assert(cursor.db.firewall.lan_wan ~= nil, "unrelated WAN forwarding was removed")
    assert(cursor.db.firewall.unrelated_portal ~= nil, "unrelated portal rule was removed")
    assert(cursor.db.firewall.nds_portal.name == "Allow-OpenLink-Portal",
        "canonical OpenLink portal rule was not updated")
end

-- Invalid hotspot TTL values/directions are rejected before a transaction can be staged.
do
    local function ttl_cursor(values)
        local settings = {
            [".type"] = "settings", enabled = "0", port = "7891",
            interface = "br-voucher", portal_ip = "192.168.254.1",
            portal_hostname_enabled = "0", portal_hostname = "hotspot.home.arpa",
            netmask = "255.255.255.0", auto_bridge = "1", disable_ipv6 = "1",
            dhcp_enabled = "1", dhcp_start = "192.168.254.100",
            dhcp_limit = "150", leasetime = "12h", dns1 = "8.8.8.8",
            dns2 = "8.8.4.4", fw_forward = "1", guest_isolation_enabled = "0",
            hotspot_ttl_enabled = "1", hotspot_ipv4_ttl = "64",
            hotspot_ipv6_hoplimit = "64", hotspot_ttl_direction = "both"
        }
        for k,v in pairs(values or {}) do settings[k]=v end
        return hostname_cursor({ openlink={settings=settings}, firewall={} })
    end
    local action = assert(transaction.classify({
        openlink = { { "set", "settings", "hotspot_ipv4_ttl", "999" } }
    }))
    local cursor = ttl_cursor({ hotspot_ipv4_ttl = "999" })
    local ok, err = transaction.stage(cursor, action)
    assert(ok == false and tostring(err):find("IPv4 TTL"))

    action = assert(transaction.classify({
        openlink = { { "set", "settings", "hotspot_ttl_direction", "invalid" } }
    }))
    cursor = ttl_cursor({ hotspot_ttl_direction = "invalid" })
    ok, err = transaction.stage(cursor, action)
    assert(ok == false and tostring(err):find("direction"))
end

-- Guest isolation is opt-in, keeps required FAS/DNS/DHCP/OpenNDS ports open,
-- denies private networks and refuses to overwrite administrator-owned rules.
do
    local cursor = hostname_cursor({
        openlink = {
            settings = {
                [".type"] = "settings",
                guest_isolation_enabled = "1",
                fw_forward = "1"
            }
        },
        firewall = {},
        wireless = {
            radio2g = { [".type"] = "wifi-device", band = "2g" },
            radio5g = { [".type"] = "wifi-device", band = "5g" }
        }
    })
    local action, err = transaction.classify({
        openlink = { { "set", "settings", "guest_isolation_enabled", "1" } }
    })
    assert(action, tostring(err))
    local ok, stage_error = transaction.stage(cursor, action)
    assert(ok, tostring(stage_error))
    assert(cursor:get("firewall", "openlink", "input") == "REJECT")
    assert(cursor:get("firewall", "openlink", "forward") == "REJECT")
    assert(cursor:get("firewall", "nds_portal", "dest_port") == "53 67 2050 7891")
    assert(cursor:get("firewall", "openlink_isolate_10", "dest_ip") == "10.0.0.0/8")
    assert(cursor:get("firewall", "openlink_isolate_ula", "dest_ip") == "fc00::/7")
    assert(cursor:get("firewall", "openlink_wan", "dest") == "wan")
    assert(cursor:get("wireless", "openlink_2g", "isolate") == "1")
    assert(cursor:get("wireless", "openlink_5g", "isolate") == "1")
end

-- Disabling isolation clears the flag only on OpenLink-owned AP sections.
do
    local cursor = hostname_cursor({
        openlink = {
            settings = {
                [".type"] = "settings",
                guest_isolation_enabled = "0",
                fw_forward = "1",
                voucher_2g = "1",
                voucher_5g = "1",
                voucher_wireless_migrated = "1"
            }
        },
        firewall = {},
        wireless = {
            radio2g = { [".type"] = "wifi-device", band = "2g" },
            radio5g = { [".type"] = "wifi-device", band = "5g" },
            openlink_2g = { [".type"] = "wifi-iface", device = "radio2g", network = "voucher", mode = "ap", ssid = "Guest2G", encryption = "none", isolate = "1" },
            openlink_5g = { [".type"] = "wifi-iface", device = "radio5g", network = "voucher", mode = "ap", ssid = "Guest5G", encryption = "none", isolate = "1" }
        }
    })
    local action, err = transaction.classify({
        openlink = { { "set", "settings", "guest_isolation_enabled", "0" } }
    })
    assert(action, tostring(err))
    local ok, stage_error = transaction.stage(cursor, action)
    assert(ok, tostring(stage_error))
    assert(cursor:get("wireless", "openlink_2g", "isolate") == "0")
    assert(cursor:get("wireless", "openlink_5g", "isolate") == "0")
end

print("OpenLink policy-only, hostname, wireless binding and isolation transaction tests passed.")
