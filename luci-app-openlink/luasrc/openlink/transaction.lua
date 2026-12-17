-- OpenLink configuration transaction helpers.
-- Structural changes are staged through the authenticated LuCI UCI cursor
-- and use rpcd checked Apply. Policy-only changes commit only the OpenLink
-- package so unrelated configuration subscribers are not notified.

local M = {}

local POLICY_OPTIONS = {
    device_identity_mode = true,
    free_trial_enabled = true,
    free_trial_duration = true,
    free_trial_upload_rate = true,
    free_trial_download_rate = true,
    free_trial_data_limit = true,
    provider_pass_enabled = true,
    provider_pass_duration = true,
    provider_pass_renewal = true,
    provider_pass_renewal_interval = true,
    provider_pass_renewal_unit = true,
    provider_pass_upload_rate = true,
    provider_pass_download_rate = true,
    provider_pass_data_limit = true,
    provider_info_enabled = true,
    provider_business_name = true,
    provider_tagline = true,
    provider_address = true,
    provider_opening_hours = true,
    provider_services = true,
    provider_contact_email = true,
    provider_contact_phone = true,
    provider_whatsapp = true,
    provider_payment_enabled = true,
    provider_bkash = true,
    provider_nagad = true,
    provider_rocket = true,
    provider_payment_instructions = true,
    upload_limit = true,
    download_limit = true
}

local OPENNDS_OPTIONS = {
    authidletimeout = true,
    sessiontimeout = true,
    preauthidletimeout = true,
    checkinterval = true,
    maxclients = true
}

local NETWORK_OPTIONS = {
    auto_bridge = true,
    interface = true,
    portal_ip = true,
    netmask = true,
    disable_ipv6 = true
}

local HOSTNAME_OPTIONS = {
    portal_hostname_enabled = true,
    portal_hostname = true
}

local DHCP_OPTIONS = {
    dhcp_enabled = true,
    dhcp_start = true,
    dhcp_limit = true,
    leasetime = true,
    dns1 = true,
    dns2 = true
}

local FIREWALL_OPTIONS = {
    fw_forward = true,
    hotspot_ttl_enabled = true,
    hotspot_ipv4_ttl = true,
    hotspot_ipv6_hoplimit = true,
    hotspot_ttl_direction = true
}

local WIRELESS_OPTIONS = {
    voucher_2g = true,
    voucher_ssid_2g = true,
    voucher_5g = true,
    voucher_ssid_5g = true,
    voucher_encryption = true,
    voucher_key_2g = true,
    voucher_key_5g = true,
    voucher_bind_2g = true,
    voucher_bind_5g = true
}

local function uget(uci, config, section, option, default)
    local value
    if option then
        value = uci:get(config, section, option)
    else
        value = uci:get(config, section)
    end
    if value == false then
        error("Unable to read UCI option " .. config .. "." .. section ..
            (option and ("." .. option) or ""), 0)
    end
    if value == nil then
        return default
    end
    return value
end

local function must(ok, err, description)
    if not ok then
        error((description or "UCI operation failed") ..
            (err and (": " .. tostring(err)) or ""), 0)
    end
end

local function uset(uci, config, section, option, value)
    local ok, err = uci:set(config, section, option, value)
    must(ok, err, "Could not set " .. config .. "." .. section .. "." .. option)
end

local function utset(uci, config, section, values)
    local ok, err = uci:tset(config, section, values)
    must(ok, err, "Could not update " .. config .. "." .. section)
end

local function udelete(uci, config, section, option)
    local exists
    if option then
        exists = uget(uci, config, section, option)
    else
        exists = uget(uci, config, section)
    end
    if exists ~= nil then
        local ok, err = uci:delete(config, section, option)
        must(ok, err, "Could not delete " .. config .. "." .. section)
    end
end

local function ensure_section(uci, config, section, section_type)
    local current = uget(uci, config, section)
    if current and current ~= section_type then
        error(config .. "." .. section .. " exists with unexpected type " .. tostring(current), 0)
    end
    if not current then
        local ok, err = uci:set(config, section, section_type)
        must(ok, err, "Could not create " .. config .. "." .. section)
    end
end

local function sections(uci, config, section_type)
    local result = {}
    local ok, err = uci:foreach(config, section_type, function(section)
        result[#result + 1] = section
    end)
    if not ok and err and err ~= "No data" then
        error("Could not enumerate " .. config .. " sections: " .. tostring(err), 0)
    end
    return result
end

local function valid_name(value)
    -- Linux interface names are limited to IFNAMSIZ - 1 bytes.
    return type(value) == "string" and #value >= 1 and #value <= 15 and
        value:match("^[%w_.%-]+$") ~= nil
end

local function ipv4_number(value)
    if type(value) ~= "string" then return nil end
    local a, b, c, d = value:match("^(%d+)%.(%d+)%.(%d+)%.(%d+)$")
    if not a then return nil end
    local octets = { tonumber(a), tonumber(b), tonumber(c), tonumber(d) }
    for _, octet in ipairs(octets) do
        if not octet or octet < 0 or octet > 255 then return nil end
    end
    return ((octets[1] * 256 + octets[2]) * 256 + octets[3]) * 256 + octets[4]
end

local function valid_portal_hostname(host)
    if type(host) ~= "string" then return false end
    host = host:lower()

    if #host < 3 or #host > 253 then return false end
    if host:find("[^a-z0-9%.%-]") or host:find("%.%.") or
        host:sub(1, 1) == "." or host:sub(-1) == "." then
        return false
    end

    -- Reject any dotted-quad numeric address, even if one octet is invalid.
    if host:match("^%d+%.%d+%.%d+%.%d+$") or ipv4_number(host) then
        return false
    end

    local reserved_suffixes = {
        ".local", ".localhost", ".test", ".invalid", ".example"
    }
    for _, suffix in ipairs(reserved_suffixes) do
        if host == suffix:sub(2) or host:sub(-#suffix) == suffix then
            return false
        end
    end

    -- home.arpa is a special-use namespace; require a hostname below it.
    if host == "home.arpa" then return false end
    if host:sub(-5) == ".arpa" and host:sub(-10) ~= ".home.arpa" then
        return false
    end

    local labels = 0
    for label in host:gmatch("[^.]+") do
        if #label > 63 or label:sub(1, 1) == "-" or label:sub(-1) == "-" or
            not label:match("^[a-z0-9%-]+$") then
            return false
        end
        labels = labels + 1
    end
    return labels >= 2
end

function M.valid_portal_hostname(host)
    return valid_portal_hostname(host)
end

local function mask_prefix(mask)
    local number = ipv4_number(mask)
    if not number then return nil end

    local prefix, zero_seen = 0, false
    for bit = 31, 0, -1 do
        local set = math.floor(number / (2 ^ bit)) % 2 == 1
        if set then
            if zero_seen then return nil end
            prefix = prefix + 1
        else
            zero_seen = true
        end
    end

    if prefix < 1 or prefix > 30 then return nil end
    return prefix
end

local function validate_dhcp(settings)
    local gateway = ipv4_number(settings.portal_ip)
    local start = ipv4_number(settings.dhcp_start)
    local prefix = mask_prefix(settings.netmask)
    local limit = tonumber(settings.dhcp_limit)

    if not gateway or not start or not prefix then
        error("OpenLink DHCP: invalid gateway, start address, or subnet mask", 0)
    end
    if not limit or limit < 1 or limit > 250 or limit ~= math.floor(limit) then
        error("OpenLink DHCP: pool limit must be an integer between 1 and 250", 0)
    end

    for _, dns in ipairs({ settings.dns1 or "", settings.dns2 or "" }) do
        if dns ~= "" and not ipv4_number(dns) then
            error("OpenLink DHCP: invalid DNS IPv4 address " .. dns, 0)
        end
    end

    local block_size = 2 ^ (32 - prefix)
    local network = math.floor(gateway / block_size) * block_size
    local broadcast = network + block_size - 1
    local end_address = start + limit - 1

    if gateway == network or gateway == broadcast then
        error("OpenLink DHCP: gateway cannot be the network or broadcast address", 0)
    end
    if start <= network or end_address >= broadcast then
        error("OpenLink DHCP: requested pool exceeds the usable subnet range", 0)
    end
    if gateway >= start and gateway <= end_address then
        error("OpenLink DHCP: requested pool includes the portal gateway", 0)
    end

    -- OpenWrt's dhcp.<section>.start is a host-offset from the subnet's
    -- network address, not a dotted IPv4 address. The OpenLink UI stores an
    -- IP address, so translate it only after validating the complete pool.
    return string.format("%.0f", start - network)
end

local function stage_network(uci, settings)
    local iface = settings.interface
    if not valid_name(iface) then
        error("OpenLink: gateway interface name is invalid", 0)
    end
    local gateway = ipv4_number(settings.portal_ip)
    local prefix = mask_prefix(settings.netmask)
    if not gateway or not prefix then
        error("OpenLink: portal IPv4 address or subnet mask is invalid", 0)
    end

    local block_size = 2 ^ (32 - prefix)
    local network = math.floor(gateway / block_size) * block_size
    local broadcast = network + block_size - 1
    if gateway == network or gateway == broadcast then
        error("OpenLink: portal gateway cannot be the network or broadcast address", 0)
    end

    if settings.auto_bridge == "1" then
        -- Never attach the voucher interface to a bridge/device already used
        -- by another logical network (for example br-lan). This prevents an
        -- accidental portal address from being added to the management LAN.
        for _, other in ipairs(sections(uci, "network", "interface")) do
            if other[".name"] ~= "voucher" then
                local device = other.device
                local ifname = other.ifname
                local uses_interface = device == iface or ifname == iface
                if type(ifname) == "table" then
                    for _, name in ipairs(ifname) do
                        if name == iface then uses_interface = true end
                    end
                end
                if uses_interface then
                    error("OpenLink: interface " .. iface .. " is already assigned to network." ..
                        tostring(other[".name"]) .. "; choose a dedicated voucher bridge", 0)
                end
            end
        end

        local found_device = nil
        for _, device in ipairs(sections(uci, "network", "device")) do
            if device.name == iface then
                found_device = device
                break
            end
        end

        if found_device and found_device.type ~= "bridge" then
            error("OpenLink: existing device " .. iface .. " is not a bridge; refusing to take it over", 0)
        end

        if not found_device then
            ensure_section(uci, "network", "openlink_voucher_bridge", "device")
            utset(uci, "network", "openlink_voucher_bridge", {
                name = iface,
                type = "bridge",
                bridge_empty = "1"
            })
        end

        ensure_section(uci, "network", "voucher", "interface")
        utset(uci, "network", "voucher", {
            device = iface,
            proto = "static",
            ipaddr = settings.portal_ip,
            netmask = settings.netmask,
            ipv6 = settings.disable_ipv6 == "1" and "0" or "1"
        })
    else
        local current_type = uget(uci, "network", "voucher")
        if current_type ~= "interface" then
            error("OpenLink: Auto-Create Bridge is disabled, but network.voucher is not an interface", 0)
        end
        local current = uci:get_all("network", "voucher") or {}
        if current.device ~= iface and current.ifname ~= iface then
            error("OpenLink: existing network.voucher does not use the configured gateway interface", 0)
        end
        if current.ipaddr ~= settings.portal_ip or current.netmask ~= settings.netmask then
            error("OpenLink: existing network.voucher IP settings do not match OpenLink; enable Auto-Create Bridge or align the interface manually", 0)
        end
        -- IPv6 is still an OpenLink-managed property when an administrator
        -- supplies an existing voucher interface instead of auto-creating it.
        uset(uci, "network", "voucher", "ipv6",
            settings.disable_ipv6 == "1" and "0" or "1")
    end
end

function M.stage_portal_hostname_dns(uci, settings)
    local section_name = "openlink_portal_hostname"
    local section_type = uget(uci, "dhcp", section_name)
    local record_managed = uget(uci, "openlink", "settings", "portal_hostname_record_managed") == "1"
    local managed_name = uget(uci, "openlink", "settings", "portal_hostname_record_name")
    local managed_ip = uget(uci, "openlink", "settings", "portal_hostname_record_ip")

    if settings.portal_hostname_enabled == "1" then
        local hostname = settings.portal_hostname
        if not valid_portal_hostname(hostname) then
            error("OpenLink hostname: enter a valid fully qualified hostname; .local is reserved for multicast DNS", 0)
        end
        hostname = hostname:lower()

        if section_type and section_type ~= "domain" then
            error("OpenLink hostname: dhcp.openlink_portal_hostname exists with a different section type", 0)
        end

        if record_managed then
            if section_type == "domain" then
                local current = uci:get_all("dhcp", section_name) or {}
                if type(managed_name) ~= "string" or type(managed_ip) ~= "string" or
                    current.name ~= managed_name or current.ip ~= managed_ip then
                    error("OpenLink hostname: its managed DNS record was changed outside OpenLink; refusing to overwrite it", 0)
                end
            end
        elseif section_type == "domain" then
            -- This is an administrator-owned record. Reuse only an exact
            -- match; do not claim ownership or alter it.
            local current = uci:get_all("dhcp", section_name) or {}
            if current.name ~= hostname or current.ip ~= settings.portal_ip then
                error("OpenLink hostname: the reserved DNS section already exists with different values; refusing to overwrite it", 0)
            end
        end

        -- Keep home.arpa queries inside the router's local resolver.
        -- Check dnsmasq before changing the domain record.
        if hostname:sub(-10) == ".home.arpa" then
            local dnsmasq_sections = sections(uci, "dhcp", "dnsmasq")
            local dnsmasq = dnsmasq_sections[1]
            if not dnsmasq or type(dnsmasq[".name"]) ~= "string" then
                error("OpenLink hostname: no dnsmasq section is available for the local home.arpa zone", 0)
            end

            local local_domains = uci:get_list("dhcp", dnsmasq[".name"], "local")
            if local_domains == false then
                error("OpenLink hostname: could not read dnsmasq local-domain settings", 0)
            end
            local_domains = local_domains or {}
            local found = false
            for _, domain in ipairs(local_domains) do
                if domain == "/home.arpa/" then
                    found = true
                    break
                end
            end
            if not found then
                local_domains[#local_domains + 1] = "/home.arpa/"
                local ok, err = uci:set_list("dhcp", dnsmasq[".name"], "local", local_domains)
                must(ok, err, "Could not keep home.arpa DNS queries local")
            end
        end

        if not (section_type == "domain" and not record_managed) then
            ensure_section(uci, "dhcp", section_name, "domain")
            utset(uci, "dhcp", section_name, {
                name = hostname,
                ip = settings.portal_ip
            })
            uset(uci, "openlink", "settings", "portal_hostname_record_managed", "1")
            uset(uci, "openlink", "settings", "portal_hostname_record_name", hostname)
            uset(uci, "openlink", "settings", "portal_hostname_record_ip", settings.portal_ip)
        end
    elseif record_managed then
        if section_type and section_type ~= "domain" then
            error("OpenLink hostname: managed DNS section has an unexpected type; refusing to delete it", 0)
        end
        if section_type == "domain" then
            local current = uci:get_all("dhcp", section_name) or {}
            if type(managed_name) ~= "string" or type(managed_ip) ~= "string" or
                current.name ~= managed_name or current.ip ~= managed_ip then
                error("OpenLink hostname: its managed DNS record was changed outside OpenLink; refusing to delete it", 0)
            end
            udelete(uci, "dhcp", section_name)
        end
        udelete(uci, "openlink", "settings", "portal_hostname_record_managed")
        udelete(uci, "openlink", "settings", "portal_hostname_record_name")
        udelete(uci, "openlink", "settings", "portal_hostname_record_ip")
    end
end

local function stage_dhcp(uci, settings)
    M.stage_portal_hostname_dns(uci, settings)
    local current_type = uget(uci, "dhcp", "voucher")

    if current_type and current_type ~= "dhcp" then
        error("OpenLink DHCP: dhcp.voucher exists with an unexpected section type", 0)
    end

    if settings.dhcp_enabled == "1" then
        ensure_section(uci, "dhcp", "voucher", "dhcp")
        local start_offset = validate_dhcp(settings)
        local lease = settings.leasetime ~= "" and settings.leasetime or "12h"
        if type(lease) ~= "string" or
            not (lease:match("^[1-9][0-9]*[smhdw]?$" ) or lease == "infinite") then
            error("OpenLink DHCP: lease time must be a positive number optionally followed by s, m, h, d or w", 0)
        end
        utset(uci, "dhcp", "voucher", {
            interface = "voucher",
            ignore = "0",
            start = tostring(start_offset),
            limit = tostring(settings.dhcp_limit),
            leasetime = lease,
            dhcpv4 = "server",
            dhcpv6 = "disabled",
            ra = "disabled"
        })

        local options = uci:get_list("dhcp", "voucher", "dhcp_option")
        local retained = {}
        for _, option in ipairs(options) do
            if not (type(option) == "string" and option:match("^6,[%d.,]+$")) then
                retained[#retained + 1] = option
            end
        end
        local dns = "6"
        if settings.portal_hostname_enabled == "1" then
            -- Guest clients must query the router to resolve the local FQDN.
            dns = dns .. "," .. settings.portal_ip
        else
            if settings.dns1 ~= "" then dns = dns .. "," .. settings.dns1 end
            if settings.dns2 ~= "" then dns = dns .. "," .. settings.dns2 end
        end
        if dns ~= "6" then retained[#retained + 1] = dns end
        local ok, err = uci:set_list("dhcp", "voucher", "dhcp_option", retained)
        must(ok, err, "Could not update voucher DHCP DNS options")
    elseif current_type == "dhcp" then
        uset(uci, "dhcp", "voucher", "ignore", "1")
    end
end

local function stage_firewall(uci, settings)
    local isolation = settings.guest_isolation_enabled or "0"
    if isolation ~= "0" and isolation ~= "1" then
        error("OpenLink isolation: enable flag must be 0 or 1", 0)
    end

    ensure_section(uci, "firewall", "openlink", "zone")
    utset(uci, "firewall", "openlink", {
        name = "openlink",
        input = isolation == "1" and "REJECT" or "ACCEPT",
        output = "ACCEPT",
        forward = isolation == "1" and "REJECT" or "ACCEPT",
        masq = "1",
        network = "voucher"
    })

    for _, section in ipairs(sections(uci, "firewall", "zone")) do
        if section[".name"] ~= "openlink" and section.name == "openlink" then
            udelete(uci, "firewall", section[".name"])
        end
    end

    if settings.fw_forward == "1" then
        ensure_section(uci, "firewall", "openlink_wan", "forwarding")
        utset(uci, "firewall", "openlink_wan", { src = "openlink", dest = "wan" })
    else
        udelete(uci, "firewall", "openlink_wan")
    end

    for _, section in ipairs(sections(uci, "firewall", "forwarding")) do
        if section[".name"] ~= "openlink_wan" and
            section.src == "openlink" and section.dest == "wan" then
            udelete(uci, "firewall", section[".name"])
        end
    end

    for _, section in ipairs(sections(uci, "firewall", "rule")) do
        if section[".name"] ~= "nds_portal" and
            section.name == "Allow-OpenLink-Portal" and section.src == "openlink" then
            udelete(uci, "firewall", section[".name"])
        end
    end

    ensure_section(uci, "firewall", "nds_portal", "rule")
    utset(uci, "firewall", "nds_portal", {
        name = "Allow-OpenLink-Portal",
        src = "openlink",
        proto = "tcp udp",
        -- In isolation mode do not expose common LuCI/admin HTTP(S) ports.
        -- OpenNDS pre-auth interception uses 2050 and FAS remains on 7891.
        dest_port = isolation == "1" and "53 67 2050 7891" or "53 67 80 443 2050 7891",
        target = "ACCEPT"
    })

    -- Explicitly reject guest forwarding to private/local address space,
    -- even if another zone forwarding is added later. Only sections reserved
    -- below are managed; similarly named administrator rules are not changed.
    local isolation_rules = {
        { "openlink_isolate_10", "OpenLink guest isolation 10/8", "ipv4", "10.0.0.0/8" },
        { "openlink_isolate_172", "OpenLink guest isolation 172.16/12", "ipv4", "172.16.0.0/12" },
        { "openlink_isolate_192", "OpenLink guest isolation 192.168/16", "ipv4", "192.168.0.0/16" },
        { "openlink_isolate_linklocal", "OpenLink guest isolation link-local", "ipv4", "169.254.0.0/16" },
        { "openlink_isolate_ula", "OpenLink guest isolation IPv6 ULA", "ipv6", "fc00::/7" },
        { "openlink_isolate_v6linklocal", "OpenLink guest isolation IPv6 link-local", "ipv6", "fe80::/10" }
    }
    for _, rule in ipairs(isolation_rules) do
        local section, name, family, destination = rule[1], rule[2], rule[3], rule[4]
        local current_type = uget(uci, "firewall", section)
        local current = current_type and uci:get_all("firewall", section) or nil
        if isolation == "1" then
            if current_type and current_type ~= "rule" then
                error("OpenLink isolation: reserved firewall section " .. section .. " has an unexpected type", 0)
            end
            if current and current.name ~= name then
                error("OpenLink isolation: reserved firewall section " .. section .. " is owned by another rule", 0)
            end
            ensure_section(uci, "firewall", section, "rule")
            utset(uci, "firewall", section, {
                name = name,
                src = "openlink",
                family = family,
                proto = "all",
                dest_ip = destination,
                target = "REJECT"
            })
        elseif current then
            if current_type ~= "rule" or current.name ~= name then
                error("OpenLink isolation: refusing to remove an unowned firewall section " .. section, 0)
            end
            udelete(uci, "firewall", section)
        end
    end
end

local function radio_band(uci, radio)
    local band = uget(uci, "wireless", radio, "band")
    if band == "2g" or band == "5g" then return band end

    local hwmode = uget(uci, "wireless", radio, "hwmode")
    if hwmode == "11g" or hwmode == "g" then return "2g" end
    if hwmode == "11a" or hwmode == "a" then return "5g" end
    return nil
end

local function check_ssid(name, value)
    if type(value) ~= "string" or #value < 1 or #value > 32 then
        error("OpenLink wireless: " .. name .. " must contain 1-32 bytes", 0)
    end
end

local function check_key(name, value, encryption)
    if encryption == "psk2" and type(value) == "string" and
        #value == 64 and value:match("^[%x]+$") then
        return
    end
    if type(value) ~= "string" or #value < 8 or #value > 63 then
        error("OpenLink wireless: " .. name .. " password must contain 8-63 characters", 0)
    end
end

local function get_wireless_section(uci, name)
    local section_type = uget(uci, "wireless", name)
    if not section_type then return nil end
    if section_type ~= "wifi-iface" then
        error("OpenLink wireless: " .. name .. " has an unexpected section type", 0)
    end
    local values = uci:get_all("wireless", name)
    if type(values) ~= "table" then
        error("OpenLink wireless: cannot read " .. name, 0)
    end
    return values
end

local function stage_wireless(uci, settings)
    local enable2 = settings.voucher_2g ~= "0"
    local enable5 = settings.voucher_5g ~= "0"
    if (settings.voucher_2g ~= "0" and settings.voucher_2g ~= "1") or
        (settings.voucher_5g ~= "0" and settings.voucher_5g ~= "1") then
        error("OpenLink wireless: band enable flags must be 0 or 1", 0)
    end

    local radios = { ["2g"] = {}, ["5g"] = {} }
    for _, radio in ipairs(sections(uci, "wireless", "wifi-device")) do
        local band = radio_band(uci, radio[".name"])
        if band then radios[band][#radios[band] + 1] = radio[".name"] end
    end
    if enable2 and #radios["2g"] ~= 1 then
        error("OpenLink wireless: expected exactly one 2.4 GHz radio, detected " .. #radios["2g"], 0)
    end
    if enable5 and #radios["5g"] ~= 1 then
        error("OpenLink wireless: expected exactly one 5 GHz radio, detected " .. #radios["5g"], 0)
    end

    local migrated = settings.voucher_wireless_migrated == "1"
    local bind2 = settings.voucher_bind_2g or ""
    local bind5 = settings.voucher_bind_5g or ""
    local isolation = settings.guest_isolation_enabled or "0"
    if isolation ~= "0" and isolation ~= "1" then
        error("OpenLink wireless: guest isolation flag must be 0 or 1", 0)
    end
    local ssid2_cfg = settings.voucher_ssid_2g or ""
    local ssid5_cfg = settings.voucher_ssid_5g or ""
    local ssid2 = ssid2_cfg ~= "" and ssid2_cfg or "OpenLink_Voucher_2G"
    local ssid5 = ssid5_cfg ~= "" and ssid5_cfg or "OpenLink_Voucher_5G"
    local key2 = settings.voucher_key_2g or ""
    local key5 = settings.voucher_key_5g or ""
    local encryption_cfg = settings.voucher_encryption or "none"
    local encryption = encryption_cfg

    if encryption ~= "none" and encryption ~= "psk2" and encryption ~= "sae" then
        error("OpenLink wireless: unsupported encryption mode " .. tostring(encryption), 0)
    end

    local old2 = get_wireless_section(uci, "openlink_2g")
    local old5 = get_wireless_section(uci, "openlink_5g")
    local legacy = get_wireless_section(uci, "openlink_voucher")
    local legacy_band, legacy_ssid, legacy_key, legacy_encryption

    local function validate_managed(values, name)
        if not values then return end
        if values.network ~= "voucher" or values.mode ~= "ap" then
            error("OpenLink wireless: refusing to take over " .. name .. " because it is not an AP on the voucher network", 0)
        end
        if not migrated then
            if encryption_cfg == "none" then
                local current = values.encryption or "none"
                if current ~= "none" and current ~= "psk2" and current ~= "sae" then
                    error("OpenLink wireless: unsupported existing encryption in " .. name, 0)
                end
                if current ~= "none" then
                    if encryption ~= "none" and encryption ~= current then
                        error("OpenLink wireless: managed bands use different encryption modes", 0)
                    end
                    encryption = current
                end
            end
        end
    end

    validate_managed(old2, "openlink_2g")
    validate_managed(old5, "openlink_5g")

    local function validate_bound(section, band)
        if section == "" then return nil end
        if not valid_name(section) or section == "openlink_voucher" then
            error("OpenLink wireless: existing AP section name is invalid or reserved", 0)
        end
        local values = get_wireless_section(uci, section)
        if not values then
            error("OpenLink wireless: selected AP section " .. section .. " does not exist", 0)
        end
        if values.mode ~= "ap" or values.network ~= "voucher" then
            error("OpenLink wireless: selected AP " .. section ..
                " must already be an AP attached to the voucher network; OpenLink will not move LAN/WAN SSIDs", 0)
        end
        if values.disabled == "1" then
            error("OpenLink wireless: selected AP " .. section .. " is disabled", 0)
        end
        if radio_band(uci, values.device) ~= band then
            error("OpenLink wireless: selected AP " .. section .. " is not on the " .. band .. " radio", 0)
        end
        if isolation == "1" and values.isolate ~= "1" then
            error("OpenLink wireless: enable Wi-Fi client isolation on existing AP " .. section ..
                " before enabling Guest Network Isolation", 0)
        end
        return values
    end

    local bound2 = validate_bound(bind2, "2g")
    local bound5 = validate_bound(bind5, "5g")
    if bind2 ~= "" and bind2 == bind5 then
        error("OpenLink wireless: one AP section cannot be bound to both bands", 0)
    end

    if not migrated and old2 then
        if ssid2_cfg == "" or ssid2_cfg == "OpenLink_Voucher_2G" then
            if old2.ssid and old2.ssid ~= "" then ssid2 = old2.ssid end
        end
        if key2 == "" then key2 = old2.key or "" end
    end
    if not migrated and old5 then
        if ssid5_cfg == "" or ssid5_cfg == "OpenLink_Voucher_5G" then
            if old5.ssid and old5.ssid ~= "" then ssid5 = old5.ssid end
        end
        if key5 == "" then key5 = old5.key or "" end
    end

    if legacy then
        if legacy.network ~= "voucher" or legacy.mode ~= "ap" or
            type(legacy.device) ~= "string" or legacy.device == "" then
            error("OpenLink wireless: legacy section is not a valid voucher AP", 0)
        end
        legacy_band = radio_band(uci, legacy.device)
        if legacy_band ~= "2g" and legacy_band ~= "5g" then
            error("OpenLink wireless: cannot identify the legacy radio band", 0)
        end
        local target = legacy_band == "2g" and old2 or old5
        if target then
            error("OpenLink wireless: both legacy and managed " .. legacy_band .. " sections exist; refusing to overwrite either", 0)
        end
        legacy_ssid = legacy.ssid
        legacy_key = legacy.key or ""
        legacy_encryption = legacy.encryption or "none"
        if not legacy_ssid or legacy_ssid == "" then
            error("OpenLink wireless: legacy section has no SSID", 0)
        end
        if legacy_encryption ~= "none" and legacy_encryption ~= "psk2" and legacy_encryption ~= "sae" then
            error("OpenLink wireless: unsupported legacy encryption", 0)
        end

        if not migrated then
            if encryption_cfg == "none" then
                if encryption ~= "none" and encryption ~= legacy_encryption then
                    error("OpenLink wireless: legacy and managed bands use different encryption modes", 0)
                end
                if legacy_encryption ~= "none" then encryption = legacy_encryption end
            end
            if legacy_band == "2g" then
                if ssid2_cfg == "" or ssid2_cfg == "OpenLink_Voucher_2G" then ssid2 = legacy_ssid end
                if key2 == "" then key2 = legacy_key end
            else
                if ssid5_cfg == "" or ssid5_cfg == "OpenLink_Voucher_5G" then ssid5 = legacy_ssid end
                if key5 == "" then key5 = legacy_key end
            end
        end
    end

    if not migrated and legacy_band == "2g" and enable5 and encryption ~= "none" and key5 == "" then
        key5 = legacy_key or ""
    elseif not migrated and legacy_band == "5g" and enable2 and encryption ~= "none" and key2 == "" then
        key2 = legacy_key or ""
    end

    if enable2 then
        check_ssid("2.4 GHz SSID", ssid2)
        if encryption ~= "none" then check_key("2.4 GHz", key2, encryption) end
    end
    if enable5 then
        check_ssid("5 GHz SSID", ssid5)
        if encryption ~= "none" then check_key("5 GHz", key5, encryption) end
    end

    if legacy then
        local target_name = "openlink_" .. legacy_band
        ensure_section(uci, "wireless", target_name, "wifi-iface")
        local copy = {}
        for key, value in pairs(legacy) do
            if type(key) == "string" and key:sub(1, 1) ~= "." then copy[key] = value end
        end
        utset(uci, "wireless", target_name, copy)
        udelete(uci, "wireless", "openlink_voucher")
    end

    local function apply_band(band, enabled, radio, ssid, key, bound_section)
        local section = "openlink_" .. band
        local current = get_wireless_section(uci, section)
        if not enabled then
            if current then uset(uci, "wireless", section, "disabled", "1") end
            return
        end

        if bound_section and bound_section ~= "" then
            -- The selected user-owned AP is deliberately left untouched.
            -- Disable only OpenLink's former managed AP to avoid duplicate
            -- coverage on the same band; checked Apply can roll this back.
            if bound_section ~= section and current and current.disabled ~= "1" then
                uset(uci, "wireless", section, "disabled", "1")
            end
            return
        end

        ensure_section(uci, "wireless", section, "wifi-iface")
        utset(uci, "wireless", section, {
            device = radio,
            network = "voucher",
            mode = "ap",
            ssid = ssid,
            encryption = encryption
        })
        -- OpenLink owns these dedicated AP sections, so keep their client
        -- isolation flag synchronized with the explicit administrator option.
        uset(uci, "wireless", section, "isolate", isolation)
        if encryption == "none" then
            udelete(uci, "wireless", section, "key")
        else
            uset(uci, "wireless", section, "key", key)
        end
        uset(uci, "wireless", section, "disabled", "0")
    end

    apply_band("2g", enable2, radios["2g"][1], ssid2, key2, bind2)
    apply_band("5g", enable5, radios["5g"][1], ssid5, key5, bind5)

    if not migrated then
        uset(uci, "openlink", "settings", "voucher_ssid_2g", ssid2)
        uset(uci, "openlink", "settings", "voucher_ssid_5g", ssid5)
        uset(uci, "openlink", "settings", "voucher_encryption", encryption)
        if encryption == "none" then
            udelete(uci, "openlink", "settings", "voucher_key_2g")
            udelete(uci, "openlink", "settings", "voucher_key_5g")
        else
            if key2 ~= "" then uset(uci, "openlink", "settings", "voucher_key_2g", key2) end
            if key5 ~= "" then uset(uci, "openlink", "settings", "voucher_key_5g", key5) end
        end
        uset(uci, "openlink", "settings", "voucher_wireless_migrated", "1")
    end
end

local function bounded_integer(name, value, minimum, maximum)
    local number = tonumber(value)
    if not number or number ~= math.floor(number) or
        number < minimum or number > maximum then
        error("OpenNDS: " .. name .. " must be an integer between " ..
            minimum .. " and " .. maximum, 0)
    end
    return tostring(number)
end

local function stage_opennds(uci, settings, action)
    local section_name
    for _, section in ipairs(sections(uci, "opennds", "opennds")) do
        section_name = section[".name"]
        break
    end
    section_name = section_name or "setup"
    ensure_section(uci, "opennds", section_name, "opennds")

    -- Lifecycle is deliberately handled only after the checked-Apply
    -- transaction is confirmed. Do not start/stop OpenNDS provisionally.

    if action.network or action.hostname then
        local walledgarden_fqdns = { settings.portal_ip }
        local fas_options = {
            fwhook_enabled = "1",
            gatewayinterface = settings.interface,
            gatewayname = "OpenLink Captive Portal",
            fasport = "7891",
            faspath = "/portal",
            fasremoteip = settings.portal_ip,
            fas_secure_enabled = "1"
        }
        if settings.portal_hostname_enabled == "1" then
            local fas_fqdn = settings.portal_hostname:lower()
            fas_options.fasremotefqdn = fas_fqdn
            walledgarden_fqdns[#walledgarden_fqdns + 1] = fas_fqdn
        else
            -- An empty FQDN disables the optional alias. Do not write a
            -- sentinel hostname: openNDS would interpret it as a real FQDN.
            udelete(uci, "opennds", section_name, "fasremotefqdn")
        end

        utset(uci, "opennds", section_name, fas_options)

        if uget(uci, "opennds", section_name, "faskey") == "OpenLinkFASKey2026" then
            udelete(uci, "opennds", section_name, "faskey")
        end

        -- Preserve openNDS's built-in BinAuth handler. OpenLink's custom
        -- policy hook is provided separately by custombinauth.sh.
        udelete(uci, "opennds", section_name, "binauth")

        local ok, err = uci:set_list("opennds", section_name,
            "walledgarden_fqdn_list", walledgarden_fqdns)
        must(ok, err, "Could not update OpenNDS walled garden")
    end

    if action.opennds then
        utset(uci, "opennds", section_name, {
            checkinterval = bounded_integer("check interval", settings.checkinterval or "60", 10, 3600),
            maxclients = bounded_integer("maximum clients", settings.maxclients or "250", 1, 1000),
            authidletimeout = bounded_integer("authentication idle timeout", settings.authidletimeout or "120", 1, 1440),
            sessiontimeout = bounded_integer("session timeout", settings.sessiontimeout or "1440", 1, 10080),
            preauthidletimeout = bounded_integer("pre-authentication idle timeout", settings.preauthidletimeout or "30", 1, 1440)
        })
    end

end

function M.classify(changes)
    local action = {
        changed = false,
        structural = false,
        network = false,
        dhcp = false,
        firewall = false,
        wireless = false,
        opennds = false,
        lifecycle = false,
        theme = false,
        policy = false,
        port = false,
        hostname = false
    }

    if type(changes) ~= "table" then
        return nil, "Could not inspect pending UCI changes"
    end

    local records = changes.openlink
    if records == nil then return action end
    if type(records) ~= "table" then
        return nil, "OpenLink UCI change data is malformed"
    end

    action.changed = #records > 0
    for _, change in ipairs(records) do
        if type(change) ~= "table" then
            return nil, "OpenLink UCI change record is malformed"
        end

        local operation = change[1] or change.operation
        local section = change[2] or change.section
        local option = change[3] or change.option

        if section == "settings" and (operation == "set" or operation == "remove") then
            if option == "theme" then
                action.theme = true
            elseif option == "enabled" then
                action.lifecycle = true
            elseif OPENNDS_OPTIONS[option] then
                action.opennds = true
            elseif NETWORK_OPTIONS[option] then
                action.network = true
            elseif HOSTNAME_OPTIONS[option] then
                action.hostname = true
            elseif DHCP_OPTIONS[option] then
                action.dhcp = true
            elseif FIREWALL_OPTIONS[option] then
                action.firewall = true
                -- WAN-forwarding changes already reload fw4 through checked Apply.
                -- Only TTL/Hop Limit option changes need the post-confirm fragment sync.
                if option ~= "fw_forward" then
                    action.hotspot_ttl = true
                end
            elseif option == "guest_isolation_enabled" then
                action.firewall = true
                action.wireless = true
            elseif WIRELESS_OPTIONS[option] then
                action.wireless = true
            elseif option == "port" then
                action.port = true
            elseif POLICY_OPTIONS[option] then
                action.policy = true
            elseif type(option) == "string" and
                (option:match("^action_") or option:match("^_")) then
                -- Voucher editor controls are transient form values, not router topology.
            else
                return nil, "No safe Apply handler exists for OpenLink option: " .. tostring(option)
            end
        else
            return nil, "Unsupported OpenLink UCI change; section or operation is not permitted"
        end
    end

    if action.network then
        -- The TTL/Hop Limit nft fragment is scoped to this interface. Refresh
        -- it after an interface/gateway topology change, after checked Apply.
        action.hotspot_ttl = true
    end

    if action.hostname then
        -- Hostname changes need DNS + the FAS redirect settings, but must not
        -- overwrite OpenNDS timeout values managed by a separate option group.
        action.dhcp = true
    end

    action.structural = action.network or action.dhcp or action.firewall or action.wireless
    if action.network then
        -- Gateway-interface and address changes also require corresponding
        -- firewall and DHCP settings, while OpenNDS gateway/FAS settings are
        -- staged separately without overwriting its timeout values.
        action.firewall = true
        action.dhcp = true
    end

    return action
end

-- Commit only OpenLink's own policy/content delta. Do not call UCI apply()
-- here: rpcd's checked-apply snapshot is unnecessary for settings that cannot
-- alter connectivity, and CBI's apply_on_parse=false commits every chained
-- config package (emitting config.change even for untouched packages).
function M.commit_policy_only(uci)
    if type(uci) ~= "table" or type(uci.changes) ~= "function" or
        type(uci.commit) ~= "function" then
        return false, "Invalid UCI cursor for policy-only commit"
    end

    local changes, changes_error = uci:changes()
    if type(changes) ~= "table" then
        return false, changes_error or "Could not inspect pending UCI changes"
    end

    for config, records in pairs(changes) do
        if config ~= "openlink" then
            if type(records) ~= "table" then
                return false, "Malformed pending UCI changes for " .. tostring(config)
            end
            if #records > 0 then
                return false, "Refusing policy-only commit with pending changes in " ..
                    tostring(config)
            end
        end
    end

    local pending = changes.openlink
    if pending ~= nil and type(pending) ~= "table" then
        return false, "Malformed pending OpenLink UCI changes"
    end

    if type(pending) == "table" and #pending > 0 then
        return uci:commit("openlink")
    end

    return true
end

function M.stage(uci, action)
    if type(uci) ~= "table" or type(action) ~= "table" then
        return false, "Invalid OpenLink transaction arguments"
    end

    -- No secondary package should be touched for policy/content/theme-only saves.
    if not (action.network or action.hostname or action.dhcp or action.firewall or action.wireless or
        action.opennds or action.lifecycle or action.port) then
        return true
    end

    local ok, err = pcall(function()
        local settings = {
            enabled = uget(uci, "openlink", "settings", "enabled", "0"),
            port = uget(uci, "openlink", "settings", "port", "7891"),
            interface = uget(uci, "openlink", "settings", "interface", "br-voucher"),
            portal_ip = uget(uci, "openlink", "settings", "portal_ip", "192.168.254.1"),
            portal_hostname_enabled = uget(uci, "openlink", "settings", "portal_hostname_enabled", "0"),
            portal_hostname = uget(uci, "openlink", "settings", "portal_hostname", "hotspot.home.arpa"),
            netmask = uget(uci, "openlink", "settings", "netmask", "255.255.255.0"),
            auto_bridge = uget(uci, "openlink", "settings", "auto_bridge", "1"),
            disable_ipv6 = uget(uci, "openlink", "settings", "disable_ipv6", "1"),
            dhcp_enabled = uget(uci, "openlink", "settings", "dhcp_enabled", "1"),
            dhcp_start = uget(uci, "openlink", "settings", "dhcp_start", "192.168.254.100"),
            dhcp_limit = uget(uci, "openlink", "settings", "dhcp_limit", "150"),
            leasetime = uget(uci, "openlink", "settings", "leasetime", "12h"),
            dns1 = uget(uci, "openlink", "settings", "dns1", "8.8.8.8"),
            dns2 = uget(uci, "openlink", "settings", "dns2", "8.8.4.4"),
            fw_forward = uget(uci, "openlink", "settings", "fw_forward", "1"),
            voucher_2g = uget(uci, "openlink", "settings", "voucher_2g", "1"),
            voucher_5g = uget(uci, "openlink", "settings", "voucher_5g", "1"),
            voucher_ssid_2g = uget(uci, "openlink", "settings", "voucher_ssid_2g", "OpenLink_Voucher_2G"),
            voucher_ssid_5g = uget(uci, "openlink", "settings", "voucher_ssid_5g", "OpenLink_Voucher_5G"),
            voucher_key_2g = uget(uci, "openlink", "settings", "voucher_key_2g", ""),
            voucher_key_5g = uget(uci, "openlink", "settings", "voucher_key_5g", ""),
            voucher_bind_2g = uget(uci, "openlink", "settings", "voucher_bind_2g", ""),
            voucher_bind_5g = uget(uci, "openlink", "settings", "voucher_bind_5g", ""),
            guest_isolation_enabled = uget(uci, "openlink", "settings", "guest_isolation_enabled", "0"),
            hotspot_ttl_enabled = uget(uci, "openlink", "settings", "hotspot_ttl_enabled", "0"),
            hotspot_ipv4_ttl = uget(uci, "openlink", "settings", "hotspot_ipv4_ttl", "64"),
            hotspot_ipv6_hoplimit = uget(uci, "openlink", "settings", "hotspot_ipv6_hoplimit", "64"),
            hotspot_ttl_direction = uget(uci, "openlink", "settings", "hotspot_ttl_direction", "both"),
            voucher_encryption = uget(uci, "openlink", "settings", "voucher_encryption", "none"),
            voucher_wireless_migrated = uget(uci, "openlink", "settings", "voucher_wireless_migrated", "0"),
            authidletimeout = uget(uci, "openlink", "settings", "authidletimeout", "120"),
            sessiontimeout = uget(uci, "openlink", "settings", "sessiontimeout", "1440"),
            preauthidletimeout = uget(uci, "openlink", "settings", "preauthidletimeout", "30"),
            checkinterval = uget(uci, "openlink", "settings", "checkinterval", "60"),
            maxclients = uget(uci, "openlink", "settings", "maxclients", "250")
        }

        if action.port and settings.port ~= "7891" then
            error("OpenLink currently uses a fixed backend/FAS port of 7891. Changing Portal Port is not supported by this build.", 0)
        end
        if settings.portal_hostname_enabled ~= "0" and settings.portal_hostname_enabled ~= "1" then
            error("OpenLink hostname: enable flag must be 0 or 1", 0)
        end
        if settings.portal_hostname_enabled == "1" and
            not valid_portal_hostname(settings.portal_hostname) then
            error("OpenLink hostname: enter a valid fully qualified hostname; do not use .local", 0)
        end
        if settings.portal_hostname_enabled == "1" and settings.dhcp_enabled ~= "1" then
            error("OpenLink hostname: local hostname mode requires the OpenLink guest DHCP/DNS service to be enabled", 0)
        end

        if action.firewall and settings.guest_isolation_enabled ~= "0" and
            settings.guest_isolation_enabled ~= "1" then
            error("OpenLink isolation: enable flag must be 0 or 1", 0)
        end

        if action.network then
            if settings.auto_bridge ~= "0" and settings.auto_bridge ~= "1" then
                error("OpenLink: Auto-Create Bridge flag must be 0 or 1", 0)
            end
            if settings.disable_ipv6 ~= "0" and settings.disable_ipv6 ~= "1" then
                error("OpenLink: IPv6 disable flag must be 0 or 1", 0)
            end
            stage_network(uci, settings)
        end

        if action.dhcp then
            if settings.dhcp_enabled ~= "0" and settings.dhcp_enabled ~= "1" then
                error("OpenLink: DHCP enable flag must be 0 or 1", 0)
            end
            stage_dhcp(uci, settings)
        end

        if action.firewall then
            if settings.fw_forward ~= "0" and settings.fw_forward ~= "1" then
                error("OpenLink: WAN forwarding flag must be 0 or 1", 0)
            end
            if settings.hotspot_ttl_enabled ~= "0" and settings.hotspot_ttl_enabled ~= "1" then
                error("OpenLink TTL: enable flag must be 0 or 1", 0)
            end
            if settings.hotspot_ttl_enabled == "1" then
                local ipv4_ttl = tonumber(settings.hotspot_ipv4_ttl or "")
                local ipv6_hoplimit = tonumber(settings.hotspot_ipv6_hoplimit or "")
                if not ipv4_ttl or ipv4_ttl ~= math.floor(ipv4_ttl) or ipv4_ttl < 1 or ipv4_ttl > 255 then
                    error("OpenLink TTL: IPv4 TTL must be an integer from 1 to 255", 0)
                end
                if not ipv6_hoplimit or ipv6_hoplimit ~= math.floor(ipv6_hoplimit) or
                    ipv6_hoplimit < 1 or ipv6_hoplimit > 255 then
                    error("OpenLink TTL: IPv6 Hop Limit must be an integer from 1 to 255", 0)
                end
                if settings.hotspot_ttl_direction ~= "guest_to_uplink" and
                    settings.hotspot_ttl_direction ~= "uplink_to_guest" and
                    settings.hotspot_ttl_direction ~= "both" then
                    error("OpenLink TTL: traffic direction is invalid", 0)
                end
                if not valid_name(settings.interface) then
                    error("OpenLink TTL: hotspot gateway interface name is invalid", 0)
                end
            end
            stage_firewall(uci, settings)
        end

        if action.wireless then
            stage_wireless(uci, settings)
        end

        if action.network or action.opennds or action.hostname then
            stage_opennds(uci, settings, action)
        end
    end)

    if not ok then return false, tostring(err) end
    return true
end

return M
