# Telegram Remote Administration

## Purpose and scope

OpenLink's Telegram integration can provide remote control of a reviewed subset of the existing OpenLink administrator panel without exposing the router's SSH, LuCI or captive-portal HTTP listener to the public internet. The router makes an outbound connection to Telegram's Bot API; a public IP address or separately hosted control server is not required for this bot channel.

For the configured allowlisted private-chat administrators, Telegram status and inventory replies intentionally retain full guest IP addresses. This is an operator-approved disclosure to those specific administrator accounts, not a public endpoint or a masked-IP mode. Treat the messages and the receiving Telegram accounts/devices as sensitive operational data; restrict the allowlist and do not forward guest details to untrusted recipients. Voucher redemption codes, FAS/session tokens and credentials remain withheld.

Telegram now supports OpenLink administration plus router-wide inspection of interface/network state, wireless state (SSID/security metadata only; Wi-Fi keys are not returned), DHCP leases, firewall UCI entries and selected service status. It also supports confirmed restarts for a fixed service allowlist. It is not unrestricted router-root administration: there is no shell, arbitrary UCI write, arbitrary file access, generic HTTP proxy or firmware transaction.

## Access model

The existing admin_user_ids array remains the allowlist for private, read-only Telegram monitoring. Remote changes are disabled by default and require both:

- remote_admin_enabled: true
- control_admin_user_ids: one or more positive numeric Telegram user IDs, all also present in admin_user_ids

A Telegram administrator not listed in control_admin_user_ids remains monitoring-only. Group chats, forwarded messages, bot senders, unknown accounts and chat/user ID mismatches remain rejected. Keep the control allowlist as small as possible.

The bot token remains in /etc/openlink/telegram-bot.json. The file must be a root-owned regular file with mode 0600, and must not be placed in UCI, command-line arguments, repository files, logs or chat messages.

Example configuration shape (replace the token and IDs with real values on the router; this is documentation only):

~~~json
{
  "enabled": true,
  "bot_token": "REPLACE_WITH_TELEGRAM_BOT_TOKEN",
  "admin_user_ids": [123456789],
  "remote_admin_enabled": true,
  "control_admin_user_ids": [123456789]
}
~~~

Omitting the two new keys preserves the earlier read-only behavior.

## Commands

Panel reference:

- /panel — shows whether the current account can remotely administer OpenLink.
- /get system
- /get sessions
- /get devices
- /get stats
- /get settings
- /get blocked
- /get allowlist
- /get reports
- /get notifications
- /get router-network
- /get router-wireless
- /get router-dhcp-leases
- /get router-firewall
- /get router-services

Existing status commands remain available: /stats, /online, /users, /vouchers, /banned, /speed, /top and /log. The existing voucher-list commands continue to withhold saved voucher redemption codes.

Prepared operations (every write requires /confirm):

- /post session-disconnect {"mac":"aa:bb:cc:dd:ee:ff"}
- /post voucher-add {"name":"Plan","code":"YOUR-NEW-CODE","duration":60,"price":20}
- /post voucher-update {"id":1,"name":"Updated plan"}
- /post voucher-delete {"id":1}
- /post device-save {"mac":"aa:bb:cc:dd:ee:ff","name":"Device","notes":""}
- /post settings-update {"active_theme":"modern"}
- /post blocked-save {"enabled":true,"devices":[]}
- /post blocked-apply {}
- /post allowlist-save {"enabled":true,"devices":[]}
- /post allowlist-apply {}
- /post notification-action {"action":"ack","id":"notification-id"}
- /post router-service {"service":"dnsmasq","action":"restart"} — the fixed restart allowlist is opennds, dnsmasq, odhcpd, uhttpd and rpcd.

The voucher-update example includes the required duration, price, data-limit and reusable fields expected by the existing admin handler. The payment-plan example contains the full required plan and voucher specification; amount_minor is an integer in paisa (10000 = BDT 100.00). The remote read formatter also hides payment checkout URLs and idempotency keys while retaining non-secret provider transaction references. The voucher-add action requires an explicit voucher code. After confirmation, the bot returns the new voucher ID but never echoes the voucher code in its response; the administrator can view the submitted code in the authenticated local admin panel. The bot does not expose a generic voucher-record listing through /get.

Identity review only supports the existing manual inspect/dismiss actions; it cannot approve an identity or grant access. Payment plan edits can enable, disable or change public plan options, so they require the same preview and explicit confirmation. Payment orders and manual requests are available as read-only views. Telegram device-directory and dashboard-stat reads use non-persisting read paths: they do not refresh the saved device last-seen fields or create OpenNDS snapshot notifications. Live guests remain available through /online. The selected operations call the same existing Go handler functions as the local OpenLink administrator panel. Existing request validation and OpenNDS/nftables checks therefore remain in force; Telegram does not implement a second copy of those business rules. Only compile-time named handlers are reachable.

## Confirmation, limits and audit

A /post request only validates and stages a JSON object. It does not change router state. The bot returns a preview with sensitive fields redacted and a cryptographically random one-time confirmation code. The code is bound to the sender's numeric Telegram user ID, expires after 90 seconds and is consumed before the operation is called. Three incorrect codes discard the pending operation. /cancel discards it. A new staged action replaces the same administrator's previous pending action.

The Telegram interface allows notification acknowledgements but deliberately blocks the clear-all action, because the shared notification feed also carries remote-administration audit events. Pending operations are kept only in RAM and are lost on backend restart. The local OpenLink notification/audit feed records the action name and outcome, but not the bot token, Telegram administrator ID or submitted JSON body. The bot checks and reports failures when it cannot persist the final success, rejection or cancellation marker; an already executed operation is not falsely reported as rolled back. The earlier prepared/execution audit entry remains the evidence to inspect before retrying. The confirmation code is bound to the same authorized Telegram account and is an explicit execution confirmation, not an independent second authentication factor. The command channel remains private-chat only, and normal per-admin command rate limiting still applies.

## Deliberately excluded from the Telegram remote-control surface

The implementation still does not expose:

- arbitrary shell commands, exec, arbitrary file access or unrestricted HTTP requests
- SSH/LuCI credential retrieval or password changes
- Wi-Fi SSID/key/encryption edits, radio toggles, WAN/LAN addressing, DHCP/DNS mutations, routing or general firewall changes
- firmware installation, reboot or sysupgrade
- payment refunds, merchant/provider credentials, payment-broker configuration or unattended manual-payment approval/rejection

These are broader router-wide or financial operations and need individual narrowly scoped handlers, recovery paths and hardware acceptance tests. The local OpenLink administrator panel and its authentication/network restrictions remain unchanged. Telegram remote administration is not a replacement for a securely designed operating-system management channel.

## Validation and rollout

The expanded router views and service controls are covered by unit tests for route allowlisting, exact service names, restart-only actions and rejection of path traversal or arbitrary service names. The LuCI Payments & Providers page embeds the existing authenticated manager and adds a frame-ancestor allowance for only the configured LAN HTTPS origin; merchant credential handling is not duplicated in LuCI. These changes must pass Go tests, static checks, Lua 5.1 syntax, the MIPSLE smoke build, X-WRT SDK package build and APK payload inspection. Current recipes are backend r100, LuCI r96 and meta r76. The live MIR3 is not changed by this source work. Before enabling remote writes on a router, back up its configuration and independently verify the numeric Telegram IDs. Do not copy the example token or IDs literally.
