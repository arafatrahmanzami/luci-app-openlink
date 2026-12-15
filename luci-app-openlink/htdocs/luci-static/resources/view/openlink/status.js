'use strict';
'require view';
'require rpc';
'require ui';

var callStatus = rpc.declare({ object: 'openlink', method: 'get_status', expect: { '': {} } });
var callStart = rpc.declare({ object: 'openlink', method: 'start_service' });
var callStop = rpc.declare({ object: 'openlink', method: 'stop_service' });

function showError(message) {
    ui.addNotification(null, E('p', {}, message));
}

function runAction(call) {
    return call().then(function(result) {
        if (!result || result.success !== true) {
            showError(result && result.error
                ? result.error
                : _('Portal operation failed.'));
            return;
        }

        location.reload();
    }).catch(function(error) {
        showError(_('Portal operation request failed: ') + String(error));
    });
}

function stateLabel(state) {
    if (state === 'running')
        return _('Running');
    if (state === 'stopped')
        return _('Stopped');
    if (state === 'degraded')
        return _('Degraded / Partial');
    return _('Unknown');
}

function stateColor(state) {
    if (state === 'running')
        return 'green';
    if (state === 'stopped')
        return 'red';
    return 'orange';
}

return view.extend({
    render: function() {
        var self = this;

        return callStatus().then(function(result) {
            result = result || {};
            var overall = result.status || 'unknown';

            return E('div', { 'class': 'cbi-section' }, [
                E('h3', {}, _('OpenLink Portal Status')),
                E('p', {}, [
                    _('Overall Portal: '),
                    E('strong', {
                        'style': 'color:' + stateColor(overall)
                    }, stateLabel(overall))
                ]),
                E('p', {}, [
                    _('Voucher Server: '),
                    E('strong', {
                        'style': 'color:' + stateColor(result.voucher_status)
                    }, stateLabel(result.voucher_status))
                ]),
                E('p', {}, [
                    _('openNDS Gateway: '),
                    E('strong', {
                        'style': 'color:' + stateColor(result.opennds_status)
                    }, stateLabel(result.opennds_status))
                ]),
                E('h4', {}, _('Hotspot Network')),
                E('p', {}, [
                    _('Gateway interface: '),
                    E('strong', {}, (result.hotspot && result.hotspot.interface) || _('Unknown'))
                ]),
                E('p', {}, [
                    _('Network interface: '),
                    E('strong', {}, (result.hotspot && result.hotspot.network_status) || _('Unknown'))
                ]),
                E('p', {}, [
                    _('Firewall: '),
                    E('strong', {}, (result.hotspot && result.hotspot.firewall_status) || _('Unknown'))
                ]),
                E('p', {}, [
                    _('Guest isolation: '),
                    E('strong', {}, (result.hotspot && result.hotspot.guest_isolation) || _('Unknown'))
                ]),
                E('p', { 'class': 'cbi-value-description' },
                    _('Start Portal starts the voucher server and starts openNDS if needed. Stop Portal stops and disables both services.')),
                E('div', { 'class': 'cbi-page-actions' }, [
                    E('button', {
                        'class': 'btn cbi-button-apply',
                        'click': ui.createHandlerFn(self, function() {
                            return runAction(callStart);
                        })
                    }, _('Start Portal')),
                    ' ',
                    E('button', {
                        'class': 'btn cbi-button-reset',
                        'click': ui.createHandlerFn(self, function() {
                            return runAction(callStop);
                        })
                    }, _('Stop Portal'))
                ])
            ]);
        }).catch(function(error) {
            return E('div', { 'class': 'cbi-section' }, [
                E('h3', {}, _('OpenLink Portal Status')),
                E('p', {}, _('Unable to retrieve portal status: ') + String(error))
            ]);
        });
    }
});
