#!/usr/bin/env ucode

'use strict';

import * as fs from 'fs';
import { cursor } from 'uci';

const HIDDEN_KEYS = {
    admin_pass: true,
    lifecycle_migrated: true,
    opennds_managed: true,
    voucher_key_2g: true,
    voucher_key_5g: true
};



function run_command(argv) {
    let child = fs.popen(argv, 'r');

    if (!child)
        return { success: false, code: 127, error: 'Could not start command' };

    let output = '';
    try {
        output = child.read('all') ?? '';
    }
    catch (e) {
        child.close();
        return { success: false, code: 1, error: e.message ?? 'Command read failed' };
    }

    let code = child.close();
    if (type(code) != 'int')
        code = 1;

    return {
        success: code == 0,
        code: code,
        output: substr(output, 0, 8192)
    };
}

function run_sequence(commands, continue_on_error) {
    let failures = [];

    for (let i, argv in commands) {
        let result = run_command(argv);

        if (!result.success) {
            push(failures, {
                command: join(argv, ' '),
                code: result.code
            });

            if (!continue_on_error)
                break;
        }
    }

    return failures;
}

function get_hotspot_status() {
    let u = cursor();
    let iface = u.get('openlink', 'settings', 'interface') ?? 'br-voucher';

    if (type(iface) != 'string' || !match(iface, /^[A-Za-z0-9_.-]{1,15}$/))
        return { interface: 'invalid', network_status: 'unknown', firewall_status: 'unknown' };

    let network_result = run_command(['ifstatus', 'voucher']);
    let network_data = null;
    if (network_result.success) {
        try {
            network_data = json(network_result.output || '');
        }
        catch (e) {}
    }

    let firewall_result = run_command(['nft', 'list', 'chain', 'inet', 'fw4', 'input_openlink']);
    let isolation = u.get('openlink', 'settings', 'guest_isolation_enabled') == '1';

    return {
        interface: iface,
        network_status: network_data == null ? 'unknown' :
            (network_data.up == true ? 'up' : 'down'),
        device: network_data?.l3_device ?? network_data?.device ?? '',
        firewall_status: firewall_result.success ? 'active' : 'unknown',
        guest_isolation: isolation ? 'enabled' : 'disabled'
    };
}

function get_status() {
    let voucher_status = 'stopped';
    let raw_pid = fs.readfile('/var/run/voucher.pid');

    if (type(raw_pid) == 'string') {
        let pid = trim(raw_pid);

        if (match(pid, /^[1-9][0-9]*$/)) {
            let exe = fs.readlink('/proc/' + pid + '/exe');

            if (type(exe) == 'string') {
                exe = replace(exe, / \(deleted\)$/, '');

                if (exe == '/opt/voucher/voucher_server')
                    voucher_status = 'running';
            }
        }
    }

    // A single process check per status request; no polling or daemon.
    let opennds_check = run_command(['pidof', 'opennds']);
    let opennds_status = 'unknown';

    if (opennds_check.success)
        opennds_status = 'running';
    else if (opennds_check.code == 1)
        opennds_status = 'stopped';

    let status = 'degraded';

    if (voucher_status == 'running' && opennds_status == 'running')
        status = 'running';
    else if (voucher_status == 'stopped' && opennds_status == 'stopped')
        status = 'stopped';

    return {
        status,
        voucher_status,
        opennds_status,
        opennds_check_code: opennds_check.code,
        hotspot: get_hotspot_status()
    };
}

function get_config() {
    let result = {};
    let u = cursor();

    u.foreach('openlink', 'settings', (section) => {
        for (let key, value in section) {
            if (substr(key, 0, 1) == '.' || HIDDEN_KEYS[key] == true)
                continue;

            result[key] = value;
        }
    });

    return result;
}

function update_desired_state(enabled) {
    let u = cursor();
    let settings_section = null;
    let opennds_section = null;
    let openlink_changed = false;
    let opennds_changed = false;
    let previous_openlink = null;
    let previous_opennds = null;
    let previous_managed = null;

    u.foreach('openlink', 'settings', (section) => {
        settings_section = section['.name'];
        return false;
    });

    if (settings_section == null)
        return { success: false, error: 'OpenLink settings section is missing' };

    previous_openlink = u.get('openlink', settings_section, 'enabled');
    if (previous_openlink != enabled) {
        u.set('openlink', settings_section, 'enabled', enabled);
        openlink_changed = true;
    }

    previous_managed = u.get('openlink', settings_section, 'opennds_managed');
    if (previous_managed != '1') {
        u.set('openlink', settings_section, 'opennds_managed', '1');
        openlink_changed = true;
    }

    u.foreach('opennds', 'opennds', (section) => {
        opennds_section = section['.name'];
        return false;
    });

    if (opennds_section != null) {
        previous_opennds = u.get('opennds', opennds_section, 'enabled');
        if (previous_opennds != enabled) {
            u.set('opennds', opennds_section, 'enabled', enabled);
            opennds_changed = true;
        }
    }

    if (openlink_changed && !u.commit('openlink')) {
        u.revert('openlink');
        if (opennds_changed)
            u.revert('opennds');
        return { success: false, error: 'Could not save OpenLink enabled state' };
    }

    if (opennds_changed && !u.commit('opennds')) {
        u.revert('opennds');
        let restored = true;
        if (openlink_changed) {
            u.set('openlink', settings_section, 'enabled', previous_openlink ?? '0');
            u.set('openlink', settings_section, 'opennds_managed', previous_managed ?? '0');
            restored = u.commit('openlink');
        }
        return {
            success: false,
            error: 'Could not save openNDS enabled state',
            openlink_state_restored: restored
        };
    }

    return { success: true };
}

function prepare_runtime() {
    // Small one-time runtime preparation on explicit Start; no polling daemon.
    run_command(['mkdir', '-p', '/tmp/nds/log', '/tmp/nds/htdocs', '/tmp/ndscids']);
    run_command(['modprobe', 'ifb']);
    run_command(['ip', 'link', 'add', 'ifb0', 'type', 'ifb']);
    run_command(['ip', 'link', 'set', 'ifb0', 'up']);
}

function start_service() {
    // Capture runtime state before any explicit Start work. This lets a
    // failed partial start preserve services that were already running.
    let previous_status = get_status();
    if (previous_status.opennds_status == 'unknown')
        return { success: false, error: 'Cannot safely determine the existing OpenNDS state; no services were changed' };

    let voucher_was_running = previous_status.voucher_status == 'running';
    let opennds_was_running = previous_status.opennds_status == 'running';

    let migration = run_command(['/usr/libexec/openlink-backend-migrate']);
    if (!migration.success) {
        // Migration is a precondition. Do not stop, disable, or otherwise
        // disturb services that were already working.
        return {
            success: false,
            error: 'OpenLink backend migration failed; existing service state was preserved',
            code: migration.code,
            output: migration.output
        };
    }

    let desired = update_desired_state('1');
    if (!desired.success) {
        // The state helper compensates its own partial UCI commit. No service
        // start has occurred yet, so leave the existing processes untouched.
        return {
            success: false,
            error: 'Could not persist OpenLink desired state; existing services were not changed',
            desired_state_error: desired.error
        };
    }

    prepare_runtime();

    let failures = run_sequence([
        ['/etc/init.d/voucher', 'enable'],
        ['/etc/init.d/voucher', 'start'],
        ['/etc/init.d/opennds', 'enable'],
        ['/etc/init.d/opennds', 'start']
    ], false);

    let status = get_status();
    if (length(failures) || status.voucher_status != 'running' ||
        status.opennds_status != 'running') {
        // Undo only processes newly started by this request. Never stop a
        // service that was already running before the administrator clicked Start.
        let cleanup_failures = [];
        if (!voucher_was_running) {
            let stopped = run_command(['/etc/init.d/voucher', 'stop']);
            if (!stopped.success)
                push(cleanup_failures, { command: 'voucher stop (newly started)', code: stopped.code });
        }
        if (!opennds_was_running) {
            let stopped = run_command(['/etc/init.d/opennds', 'stop']);
            if (!stopped.success)
                push(cleanup_failures, { command: 'opennds stop (newly started)', code: stopped.code });
        }
        // Keep enabled=1 and the init links: that remains the requested state.
        // The status page reports degraded state so the administrator can retry
        // Start or explicitly Stop; no pre-existing running service is disrupted.
        return {
            success: false,
            error: 'Portal start failed; previously running services were preserved',
            start_failures: failures,
            cleanup_failures,
            status: get_status()
        };
    }

    return { success: true };
}

function stop_service() {
    let desired = update_desired_state('0');
    if (!desired.success)
        return desired;

    let failures = run_sequence([
        ['/etc/init.d/voucher', 'stop'],
        ['/etc/init.d/voucher', 'disable'],
        ['/etc/init.d/opennds', 'stop'],
        ['/etc/init.d/opennds', 'disable']
    ], true);

    // Reuse one final status snapshot for both service checks.
    let status = get_status();

    if (status.voucher_status == 'running') {
        push(failures, {
            command: 'verify voucher process stopped',
            code: 1
        });
    }

    if (status.opennds_status != 'stopped') {
        let code = status.opennds_check_code;
        if (code == 0)
            code = 1;

        push(failures, {
            command: 'verify openNDS process stopped',
            code
        });
    }

    if (length(failures))
        return { success: false, error: 'One or more service stop operations failed', failures };

    return { success: true };
}

function session_can_apply(session) {
    if (type(session) != 'string' ||
        length(session) != 32 ||
        !match(session, /^[0-9a-f]{32}$/) ||
        session == '00000000000000000000000000000000')
        return false;

    let conn = null;
    let permitted = false;

    try {
        conn = require('ubus').connect(null, 1);

        if (conn) {
            let access = conn.call('session', 'access', {
                ubus_rpc_session: session,
                scope: 'ubus',
                object: 'openlink',
                function: 'apply_action'
            });

            let error = conn.error();
            permitted = !error && access?.access === true;
        }
    }
    catch (e) {
        permitted = false;
    }

    // Ucode has no finally block; always clean up after the try/catch.
    if (conn) {
        try {
            conn.disconnect();
        }
        catch (e) {}
    }

    return permitted;
}

function apply_action(args) {
    if (type(args) != 'object' ||
        type(args.setup) != 'bool' ||
        type(args.theme) != 'bool' ||
        (args.hotspot_ttl != null && type(args.hotspot_ttl) != 'bool'))
        return { success: false, error: 'Invalid apply action arguments' };

    for (let key in args) {
        if (key != 'ubus_rpc_session' && key != 'setup' &&
            key != 'theme' && key != 'hotspot_ttl')
            return { success: false, error: 'Unsupported apply action argument' };
    }

    if (args.setup)
        return { success: false, error: 'Structural setup must be staged by the LuCI checked-Apply transaction' };

    let hotspot_ttl = args.hotspot_ttl == true;
    if (!args.theme && !hotspot_ttl)
        return { success: true, skipped: true };

    if (!session_can_apply(args.ubus_rpc_session))
        return { success: false, error: 'Permission denied for OpenLink apply action' };

    if (hotspot_ttl) {
        let sync = run_command(['/usr/libexec/openlink-hotspot-ttl', 'apply']);
        if (!sync.success)
            return { success: false, error: 'Hotspot TTL/Hop Limit rules could not be synchronized', code: sync.code, output: sync.output };
    }

    if (!args.theme)
        return { success: true, action: 'hotspot_ttl' };

    let u = cursor();
    let theme = u.get('openlink', 'settings', 'theme') ?? 'default';

    if (type(theme) != 'string')
        return { success: false, error: 'Invalid active theme value' };

    let result = run_command([
        '/opt/voucher/voucher_server',
        'settings-set',
        'active_theme',
        theme
    ]);

    if (!result.success)
        return {
            success: false,
            error: 'Theme synchronization failed',
            code: result.code,
            output: result.output
        };

    return { success: true, scheduled: false, action: 'theme' };
}

function run_worker(method, args) {
    if (type(args) != 'object')
        return { success: false, error: 'Invalid OpenLink request arguments' };

    try {
        switch (method) {
        case 'get_status':
            return get_status();
        case 'get_config':
            return get_config();
        case 'start_service':
            return start_service();
        case 'stop_service':
            return stop_service();
        case 'apply_action':
            return apply_action(args);
        default:
            return { success: false, error: 'Unknown OpenLink RPC method' };
        }
    }
    catch (e) {
        return { success: false, error: e.message ?? 'OpenLink worker failed' };
    }
}

if (ARGV[0] != null) {
    let result;

    try {
        let args = json(getenv('OPENLINK_ARGS') ?? '{}');
        result = run_worker(ARGV[0], args);
    }
    catch (e) {
        result = { success: false, error: 'Invalid OpenLink worker request' };
    }

    printf('%J\n', result);
}

return { run_worker };
