#!/bin/sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

bash scripts/build-admin-frontend.sh
command -v node >/dev/null 2>&1 || {
    echo "Node.js is required for admin frontend syntax validation." >&2
    exit 1
}
node --check frontend-admin/app.js
node --check openlink-portal/files/admin/app.js

required_routes="
/admin/login
/admin/logout
/admin/stats
/admin/vouchers
/admin/add
/admin/update
/admin/delete
/admin/sessions
/admin/sessions/deauthenticate
/admin/devices
/admin/system
/admin/blocked
/admin/blocked/apply
/admin/notifications
/admin/device-identity/reviews
/admin/telegram/status
/admin/reports
/admin/allowlist
/admin/allowlist/apply
/admin/audit
/admin/audit/verify
/admin/audit/export
/admin/provider-pass/history
/admin/provider-pass/history/verify
/admin/provider-pass/history/export
/admin/payments/plans
/admin/payments/orders
/admin/payments/providers
/admin/payments/provider-config
/admin/payments/broker-config
/admin/payments/manual-requests
/admin/settings
/admin/update-settings
/admin/change-password
"
for route in $required_routes; do
    grep -Fq "$route" frontend-admin/app.js || {
        echo "Admin UI is missing required API route: $route" >&2
        exit 1
    }
done

grep -Fq "openlink-admin-theme" frontend-admin/app.js
grep -Fq "Voucher face value" frontend-admin/app.js
grep -Fq "read-only" frontend-admin/app.js
grep -Fq "preemptivemac" frontend-admin/app.js
grep -Fq "not trustedmac" frontend-admin/app.js
grep -Fq "restart OpenNDS" frontend-admin/app.js
grep -Fq 'adminMACAllowlistHandler' openlink-portal/backend/main.go
grep -Fq 'adminMACAllowlistApplyHandler' openlink-portal/backend/main.go
grep -Fq 'adminDevicesHandler' openlink-portal/backend/main.go
grep -Fq 'device-entry' frontend-admin/app.js
grep -Fq 'next_session_upload_rate_kbps' frontend-admin/app.js
grep -Fq 'next_session_download_rate_kbps' frontend-admin/app.js
grep -Fq 'applyAdminDeviceSpeedCaps(clientMAC, periodLimits)' openlink-portal/backend/main.go
grep -Fq 'applyAdminDeviceSpeedCaps(clientMAC, limits)' openlink-portal/backend/free_trial_auth.go
grep -Fq 'applyAdminDeviceSpeedCaps(clientMAC, limits)' openlink-portal/backend/provider_pass_auth.go
grep -Fq 'Connected devices' frontend-admin/app.js
grep -Fq 'online_status_available' frontend-admin/app.js
grep -Fq 'access_policy_changed' openlink-portal/backend/admin_devices.go
grep -Fq 'device_summary' openlink-portal/backend/main.go
grep -Fq 'Online devices' frontend-admin/app.js
grep -Fq 'Allowed-list entries' frontend-admin/app.js
grep -Fq 'Blocked-list entries' frontend-admin/app.js
grep -Fq 'adminDashboardDeviceSummary' openlink-portal/backend/admin_dashboard_devices.go
grep -Fq 'adminSystemHandler' openlink-portal/backend/main.go
grep -Fq 'Router profile & traffic' frontend-admin/app.js
grep -Fq 'linux_sysfs_netdev' openlink-portal/backend/admin_system.go
if grep -Eiq 'fonts.googleapis.com|fonts.gstatic.com|localStorage.*(password|secret|token)'     frontend-admin/index.html frontend-admin/app.js; then
    echo "Admin frontend contains a remote font dependency or a sensitive localStorage reference." >&2
    exit 1
fi

for file in index.html app.js app.css; do
    cmp "frontend-admin/$file" "openlink-portal/files/admin/$file"
done

echo "Admin frontend source, route coverage, static output and JavaScript syntax checks passed."

grep -Fq 'adminBlockedDevicesHandler' openlink-portal/backend/main.go
grep -Fq 'adminBlockedDevicesApplyHandler' openlink-portal/backend/main.go
grep -Fq 'openlink_device_deny' openlink-portal/backend/admin_blocked.go
grep -Fq 'destroy table bridge' openlink-portal/backend/admin_blocked.go
grep -Fq 'ibrname' openlink-portal/backend/admin_blocked.go
grep -Fq 'blockedFirewallPortsSet = "guest_ports"' openlink-portal/backend/admin_blocked.go
grep -Fq 'ibrname @' openlink-portal/backend/admin_blocked.go
grep -Fq 'blockedFirewallPortsSet' openlink-portal/backend/admin_blocked.go
grep -Fq 'function renderBlockedDevices' frontend-admin/app.js
grep -Fq 'apply-blocked' frontend-admin/app.js
grep -Fq 'blocked-policy' frontend-admin/app.js
grep -Fq 'member ports' frontend-admin/app.js
grep -Fq 'adminNotificationsHandler' openlink-portal/backend/main.go
grep -Fq 'renderDataReports' frontend-admin/app.js
grep -Fq 'renderHotspotTools' frontend-admin/app.js
grep -Fq 'renderHotspotRequests' frontend-admin/app.js
grep -Fq 'data-action="hotspot-tool-tab"' frontend-admin/app.js
grep -Fq 'hotspot-tool-tabs' frontend-admin/app.css
grep -Fq 'A manual reference is an unverified customer claim' frontend-admin/app.js
grep -Fq 'telegramUsersReply' openlink-portal/backend/telegram_readonly.go
grep -Fq 'telegramVouchersReply' openlink-portal/backend/telegram_readonly.go
grep -Fq 'telegramBlockedReply' openlink-portal/backend/telegram_readonly.go
grep -Fq 'telegramTopVoucherUsageReply' openlink-portal/backend/telegram_readonly.go
grep -Fq 'voucher-level, not a per-device ranking' openlink-portal/backend/telegram_readonly.go
grep -Fq 'function renderNotifications' frontend-admin/app.js
grep -Fq 'notifications-ack-all' frontend-admin/app.js
grep -Fq 'notifications-clear' frontend-admin/app.js
grep -Fq 'adminTelegramStatusHandler' openlink-portal/backend/main.go
grep -Fq 'startTelegramRemoteControl()' openlink-portal/backend/main.go
grep -Fq 'function renderTelegram' frontend-admin/app.js
grep -Fq 'remote_admin_enabled' frontend-admin/app.js
grep -Fq 'control_admin_user_ids' frontend-admin/app.js
grep -Fq 'one-time code' frontend-admin/app.js
grep -Fq '/confirm' frontend-admin/app.js
grep -Fq 'admin_user_ids' openlink-portal/backend/telegram_readonly.go
grep -Fq 'telegramLongPollSeconds' openlink-portal/backend/telegram_readonly.go
grep -Fq 'maxAdminNotifications' openlink-portal/backend/admin_notifications.go

grep -Fq 'adminDataReportHandler' openlink-portal/backend/main.go
grep -Fq 'voucherPeriodQuotaMBBytes' openlink-portal/backend/admin_reports.go
grep -Fq 'LifetimeTrackedBytes' openlink-portal/backend/admin_reports.go
grep -Fq 'DailyUploadReservedBytes' openlink-portal/backend/admin_reports.go
grep -Fq 'download_this_session' openlink-portal/backend/admin_sessions.go
grep -Fq 'upload_this_session' openlink-portal/backend/admin_sessions.go
grep -Fq 'download_session_avg' openlink-portal/backend/admin_sessions.go
grep -Fq 'download_rate_limit_threshold' openlink-portal/backend/admin_sessions.go
grep -Fq 'function renderSessionsRows' frontend-admin/app.js
grep -Fq 'function renderDevicesRows' frontend-admin/app.js
grep -Fq 'async function refreshCurrentView' frontend-admin/app.js
grep -Fq 'stopSessionTrafficSampling();' frontend-admin/app.js
grep -Fq 'buildTelegramSpeedReply' openlink-portal/backend/telegram_readonly.go
grep -Fq 'case "list", "users"' openlink-portal/backend/telegram_readonly.go
grep -Fq 'case "voucher", "vouchers"' openlink-portal/backend/telegram_readonly.go
grep -Fq 'case "speed"' openlink-portal/backend/telegram_readonly.go
grep -Fq 'setInterval(sampleSessionTraffic, 15000)' frontend-admin/app.js
grep -Fq 'session_usage_available' frontend-admin/app.js

# Device identity review UI and authenticated backend route.
grep -Fq 'adminIdentityReviewHandler' openlink-portal/backend/main.go
grep -Fq 'device_identity_reviews.json' openlink-portal/backend/identity_review.go
grep -Fq 'function renderIdentityReviews' frontend-admin/app.js
grep -Fq 'function renderIdentityReviewPopup' frontend-admin/app.js
grep -Fq 'identity-review-inspect' frontend-admin/app.js
grep -Fq 'identity-review-dismiss' frontend-admin/app.js

grep -Fq 'startIdentityReviewPolling' frontend-admin/app.js

grep -Fq 'setInterval(async () =>' frontend-admin/app.js

grep -Fq 'risk_hybrid' luci-app-openlink/luasrc/model/cbi/openlink/settings.lua

# Customer manual-payment request lifecycle and admin review workflow.
grep -Fq 'mux.HandleFunc("/payment/manual", manualPaymentPortalHandler)' openlink-portal/backend/main.go
grep -Fq 'mux.HandleFunc("/payment/manual/track", manualPaymentTrackingPageHandler)' openlink-portal/backend/main.go
grep -Fq 'func manualPaymentTrackingPageHandler' openlink-portal/backend/manual_payment_requests.go
grep -Fq 'mux.HandleFunc("/payment/manual/request", manualPaymentRequestHandler)' openlink-portal/backend/main.go
grep -Fq 'mux.HandleFunc("/payment/manual/status", manualPaymentCustomerStatusHandler)' openlink-portal/backend/main.go
grep -Fq 'mux.HandleFunc("/payment/manual/cancel", manualPaymentCustomerCancelHandler)' openlink-portal/backend/main.go
grep -Fq 'adminManualPaymentRequestsHandler' openlink-portal/backend/main.go
grep -Fq 'manual-payment-review' frontend-admin/app.js
grep -Fq 'manual-payment-approve' frontend-admin/app.js
grep -Fq 'manual-payment-reject' frontend-admin/app.js
grep -Fq 'manual-payment-archive' frontend-admin/app.js
grep -Fq 'manual-payment-archive-export' frontend-admin/app.js
grep -Fq 'manualPaymentArchiveVisible' frontend-admin/app.js
grep -Fq 'archive_completed' openlink-portal/backend/manual_payment_requests.go
grep -Fq 'manualPaymentArchivePath' openlink-portal/backend/manual_payment_requests.go
grep -Fq 'func archiveManualPaymentRequests' openlink-portal/backend/manual_payment_requests.go
grep -Fq 'func listManualPaymentArchive' openlink-portal/backend/manual_payment_requests.go
grep -Fq 'func exportManualPaymentArchive' openlink-portal/backend/manual_payment_requests.go
grep -Fq 'redactExpiredManualPaymentArchiveLocked' openlink-portal/backend/manual_payment_requests.go
grep -Fq 'manualPaymentArchivePIIRetention = 90 * 24 * time.Hour' openlink-portal/backend/manual_payment_requests.go
grep -Fq 'manual_payment_archive.json' openlink-portal/backend/manual_payment_requests.go
grep -Fq 'Cancel pending request' openlink-portal/backend/manual_payment_requests.go

# SSLCOMMERZ channel filter: empty selection must explicitly reset an earlier
# filter, not serialize as an empty/omitted value that the broker treats as unchanged.
grep -Fq 'multiple size="6"' openlink-portal/files/admin/payment-plans.html
grep -Fq 'const selectedChannels=Array.from(channelSelect.selectedOptions).map(option=>option.value);' openlink-portal/files/admin/payment-plans.html
grep -Fq "payload.sslcommerz_multi_card_name=selectedChannels.length ? selectedChannels.join(',') : 'default';" openlink-portal/files/admin/payment-plans.html
# PayStation provider setup, configuration transport and whole-BDT plan checks.
grep -Fq 'id="paystation-provider-config"' openlink-portal/files/admin/payment-plans.html
grep -Fq 'id="shurjopay-provider-config"' openlink-portal/files/admin/payment-plans.html
grep -Fq 'id="shurjopay-sandbox-prefix"' openlink-portal/files/admin/payment-plans.html
grep -Fq 'id="shurjopay-live-prefix"' openlink-portal/files/admin/payment-plans.html
grep -Fq "saveProviderSettings('shurjopay')" openlink-portal/files/admin/payment-plans.html
grep -Fq 'value="shurjopay"' openlink-portal/files/admin/payment-plans.html
grep -Fq 'shurjopay_username' openlink-portal/backend/payment_broker_client.go
grep -Fq 'id="paystation-sandbox-merchant-id"' openlink-portal/files/admin/payment-plans.html
grep -Fq 'id="paystation-live-merchant-id"' openlink-portal/files/admin/payment-plans.html
grep -Fq "saveProviderSettings('paystation')" openlink-portal/files/admin/payment-plans.html
grep -Fq 'value="paystation"' openlink-portal/files/admin/payment-plans.html
grep -Fq "provider==='paystation' && amountMinor%100!==0" openlink-portal/files/admin/payment-plans.html
grep -Fq 'password is validated when a hosted checkout is created' openlink-portal/files/admin/payment-plans.html

# Direct Rocket Bill Pay is a bill-reference + TrxID route, not manual transfer
# review or merchant-present Rocket Mobile Pay.
grep -Fq 'id="rocketbillpay-provider-config"' openlink-portal/files/admin/payment-plans.html
grep -Fq 'id="rocket-sandbox-contract-json"' openlink-portal/files/admin/payment-plans.html
grep -Fq 'id="rocket-live-contract-json"' openlink-portal/files/admin/payment-plans.html
grep -Fq 'value="rocketbillpay"' openlink-portal/files/admin/payment-plans.html
grep -Fq 'rocketbillpay' openlink-portal/backend/payment_broker_client.go
grep -Fq 'rocket_contract_json' openlink-portal/backend/payment_broker_client.go
grep -Fq 'rocketbillpay' frontend-admin/app.js
grep -Fq 'rocket_contract_json' frontend-admin/app.js
grep -Fq 'func (s *Server) rocketBillPayVerify' payment-broker/main.go
grep -Fq 'ClaimRocketTransaction' payment-broker/store.go
grep -Fq 'checkoutRequestSameOrigin' payment-broker/main.go
grep -Fq 'payment-order-reconcile' frontend-admin/app.js
grep -Fq 'admin/payments/orders/status' frontend-admin/app.js
grep -Fq 'o.provider === "rocketbillpay" && o.status === "awaiting_payment"' frontend-admin/app.js
grep -Fq 'Reconcile Rocket TrxID' openlink-portal/files/admin/payment-plans.html
grep -Fq 'func adminPaymentOrderStatusHandler' openlink-portal/backend/payment_refund_admin.go
grep -Fq 'syncBrokerPaymentOrder(order.ID)' openlink-portal/backend/payment_refund_admin.go
grep -Fq 'request_method' payment-broker/rocket_billpay.go
grep -Fq 'response_format' payment-broker/rocket_billpay.go
grep -Fq 'func (c *RocketBillPay) GenerateBillNumber' payment-broker/rocket_billpay.go

grep -Fq 'under_review' openlink-portal/backend/manual_payment_requests.go


# Optional identity verification and weak-signal collection.
for route in /identity/start /identity/status /identity/verify /identity/return /identity/browser-signal /internal/dhcp-identity-event; do
    grep -Fq "mux.HandleFunc(\"$route\"" openlink-portal/backend/main.go
done
grep -Fq 'renderIdentityVerificationUI' openlink-portal/backend/portal_render.go
grep -Fq 'createIdentityFlow' openlink-portal/backend/payment_broker_client.go
grep -Fq 'identity_sms_otp_enabled' luci-app-openlink/luasrc/model/cbi/openlink/settings.lua
grep -Fq 'identity_google_account_enabled' luci-app-openlink/luasrc/model/cbi/openlink/settings.lua
grep -Fq 'identity_facebook_account_enabled' luci-app-openlink/luasrc/model/cbi/openlink/settings.lua
grep -Fq 'identity_dhcp_fingerprint_enabled' luci-app-openlink/luasrc/model/cbi/openlink/settings.lua
grep -Fq 'identity_browser_fingerprint_enabled' luci-app-openlink/luasrc/model/cbi/openlink/settings.lua
grep -Fq 'IdentityDHCPSignalEnabled' openlink-portal/backend/portal_settings.go
grep -Fq 'recordPendingDHCPSignal' openlink-portal/backend/identity_verification.go
grep -Fq 'commitPendingDHCPSignal' openlink-portal/backend/identity_verification.go
grep -Fq 'temporary memory until you consent' openlink-portal/backend/portal_render.go
grep -Fq 'identity/google/callback' payment-broker/identity.go
grep -Fq 'identity/facebook/callback' payment-broker/identity.go
grep -Fq 'Twilio Verify' payment-broker/README.md
grep -Fq 'openlink-dhcp-script-wrapper' openlink-portal/Makefile
grep -Fq 'openlink-dhcp-fingerprint-hook' openlink-portal/Makefile
grep -Fq '/etc/openlink/dhcp-fingerprint-hook.original' openlink-portal/files/sysupgrade/keep.d/openlink
grep -Fq 'USER_DHCPSCRIPT' openlink-portal/files/scripts/openlink-dhcp-fingerprint-hook
grep -Fq '. "$USER_DHCPSCRIPT"' openlink-portal/files/scripts/openlink-dhcp-fingerprint-hook
grep -Fq 'DNSMASQ_INIT="/etc/init.d/dnsmasq"' openlink-portal/files/scripts/openlink-dhcp-fingerprint-hook
grep -Fq 'section_count=' openlink-portal/files/scripts/openlink-dhcp-fingerprint-hook
grep -Fq 'identityOAuthWalledGardenReady' openlink-portal/backend/identity_walledgarden.go
grep -Fq 'walledgarden_fqdn_list' openlink-portal/backend/identity_walledgarden.go
grep -Fq 'nftset' openlink-portal/backend/identity_walledgarden.go
grep -Fq 'ProviderConsent' openlink-portal/backend/identity_verification.go
grep -Fq 'openlinkIdentityProviderConsent' openlink-portal/backend/portal_render.go
grep -Fq 'provider_consent: true' openlink-portal/backend/portal_render.go
grep -Fq 'openlink-identity-walledgarden' openlink-portal/Makefile
grep -Fq '/etc/openlink/identity-walledgarden.added' openlink-portal/files/sysupgrade/keep.d/openlink
sh tests/dhcp-script-wrapper.sh
sh tests/identity-walledgarden-helper.sh

echo "Optional identity routes, consent, OAuth walled garden, provider callbacks, DHCP hooks and backup coverage passed."

# Payments & Providers is embedded in LuCI with a host-restricted HTTPS frame policy.
grep -Fq 'action_payments' luci-app-openlink/luasrc/controller/openlink.lua
grep -Fq 'admin/?page=payments' luci-app-openlink/luasrc/controller/openlink.lua
grep -Fq 'iframe id="ol-payments-frame"' luci-app-openlink/luasrc/view/openlink/payments.htm
grep -Fq 'admin_https_luci_origin' luci-app-openlink/luasrc/model/cbi/openlink/settings.lua
grep -Fq 'adminFrameAncestors' openlink-portal/backend/main.go
grep -Fq 'normalizeAdminLuCIOrigin' openlink-portal/backend/admin_luci_frame.go
grep -Fq 'admin_https_luci_origin' luci-app-openlink/root/etc/config/openlink

# Telegram exposes only the named router reads and restart-only service mutation.
for resource in router-network router-wireless router-dhcp-leases router-firewall router-services; do
    grep -Fq "\"$resource\"" openlink-portal/backend/telegram_remote_admin.go
done
grep -Fq '"router-service"' openlink-portal/backend/telegram_remote_admin.go
grep -Fq 'validateTelegramRouterServicePayload' openlink-portal/backend/telegram_router_admin.go
grep -Fq 'exec.CommandContext(ctx, path, "restart")' openlink-portal/backend/telegram_router_admin.go
grep -Fq 'Open Payments & Providers in LuCI' luci-app-openlink/luasrc/model/cbi/openlink/settings.lua
grep -Fq 'OpenLink Payments & Providers' luci-app-openlink/luasrc/view/openlink/payments.htm
