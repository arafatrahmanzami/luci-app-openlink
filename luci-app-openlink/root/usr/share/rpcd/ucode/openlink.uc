#!/usr/bin/env ucode

'use strict';

import { connect } from 'ubus';

let bus = connect();



const signatures = {
    get_status: {},
    get_config: {},
    start_service: {},
    stop_service: {},
    apply_action: { setup: false, theme: false, hotspot_ttl: false }
};

let methods = {};

function register(method, signature) {
    signature.ubus_rpc_session = '';

    methods[method] = {
        args: signature,

        call: function(request) {
            let encoded = sprintf('%J', request.args || {});

            if (length(encoded) > 65536)
                return { success: false, error: 'Request too large' };

            if (!bus)
                return { success: false, error: 'Ubus connection unavailable' };

            let deferred = bus.defer('file', 'exec', {
                command: '/usr/bin/ucode',
                params: [
                    '/usr/share/ucode/openlink/worker.uc',
                    method
                ],
                env: {
                    OPENLINK_ARGS: encoded
                }
            }, (status, response) => {
                if (status != 0 || !response || response.code != 0) {
                    request.reply({
                        success: false,
                        error: 'OpenLink worker failed',
                        code: status || response?.code || 1
                    });
                    return;
                }

                let result;
                try {
                    result = json(response.stdout || '');
                }
                catch (e) {}

                request.reply(
                    type(result) == 'object'
                        ? result
                        : { success: false, error: 'Invalid OpenLink worker response' }
                );
            });

            return deferred || {
                success: false,
                error: 'Unable to start OpenLink worker'
            };
        }
    };
}

for (let method, signature in signatures)
    register(method, signature);

return { openlink: methods };
