# Screenshot-derived hotspot feature parity and implementation plan

Date: 2026-12-11

## Current-source clarification — 2026-12-15

The feature matrix later in this document was first recorded from a screenshot-derived inventory on 11–12 December. The following source changes supersede older statements that describe Telegram as read-only, device history or denylist as missing, or manual payment tracking as unimplemented:

- Telegram remote administration now has a separate opt-in control allowlist and named OpenLink admin reads plus selected writes. Writes require a preview and a one-use confirmation code bound to the same administrator. This is not unrestricted router administration: shell/SSH, Wi-Fi/WAN/LAN/DHCP/DNS/routing/general firewall, firmware/reboot and financial approval/refund/merchant-secret operations remain excluded. It is still disabled by default and has not been accepted on the MIR3.
- The local notification feed includes guest connection/state/disconnection events and manual MFS request submission, review, rejection and operator-confirmed approval. Payment references, payer phone numbers and client IP/MAC values are not put in those notification messages. Hosted provider settlement notifications are not claimed as complete.
- Device usage history records completed sessions from OpenNDS deauthentication callbacks. It keeps a session count, first/last timestamps and up to ten recent completed-session summaries, deduplicated with session-token digests. Live OpenNDS per-session counters still disappear when OpenNDS removes a client.
- Manual bKash/Nagad/Rocket requests have a customer tracking page with 15-second status refresh and cancellation while pending, plus a separate admin queue for review, rejection and explicitly confirmed approval. Voucher issuance requires independent merchant-side verification. The Hotspot Tools Requests tab remains a read-only hosted/provider-order view.
- Rocket Bill Pay contract parsing now rejects GET profiles because they would place merchant API credentials in URL query strings. The supported profile is POST with a JSON or form body and explicit auth placement; DBBL contract acceptance remains external.
- Saved per-device upload/download caps are implemented for the next voucher, Free Trial or Provider Pass authorization; OpenNDS 11.2 does not alter an already-authenticated session. Trusted-LAN/guest-zone classification remains deferred until the actual router topology and management reachability are reviewed. Direct Nagad, official DBBL Rocket Bill Pay contract acceptance, automatic Bangla QR fulfillment and real MIR3 runtime acceptance also remain open. The 15 December implementation status, known-issues list and release checklist are the current release-gate sources.

## Implementation checkpoint — OpenNDS per-session telemetry and Hotspot Tools navigation

Date: 2026-12-12

The candidate now exposes current OpenNDS per-session usage and policy metadata in Live Sessions and Connected Devices, and derives bounded interval rates from repeated snapshots.

### Evidence and data semantics

- The implementation is based on the OpenNDS 11.2 `ndsctl json` output: `download_this_session` and `upload_this_session` are emitted in kB; `download_session_avg` and `upload_session_avg` are emitted as session-average kbit/s; rate-threshold and quota values are strings, with `"null"` representing an unset/unlimited policy.
- Upstream source: [OpenNDS v11.2.0 `src/util.c`](https://github.com/openNDS/openNDS/blob/v11.2.0/src/util.c#L1470-L1546) emits the thresholds, quotas, per-session kB counters and session-average rates. The `ndsctl json` path updates client counters before returning the snapshot: [same source](https://github.com/openNDS/openNDS/blob/v11.2.0/src/util.c#L1550-L1608).
- Backend parsing validates non-negative integer counters, finite non-negative rates and Unix timestamps. Raw OpenNDS session tokens remain internal and are never included in the public admin JSON response. Voucher linkage still requires the exact token, MAC and IP binding.
- Protected `GET /admin/sessions` and `GET /admin/devices` include safe current-session counters, average rates, rate/quota thresholds, interface/type metadata and a capture timestamp. Only authenticated live sessions are marked as having usable session counters. Offline saved devices do not inherit stale counters.
- The browser samples the active Sessions/Devices view every 15 seconds while it remains open. It derives interval kbit/s from two counters and their capture timestamps, keyed by MAC/IP/session-start time so a reconnect cannot reuse the previous session's baseline. Sampling stops on navigation/logout; no router-side polling daemon or persistent history database was added.
- The UI distinguishes session total usage, OpenNDS session-average throughput, browser-derived 15-second interval rates and the configured rate/quota policy. These are not Wi-Fi PHY speed or router-wide totals.
- Session counters are live-session data; when OpenNDS removes a client after deauthentication, this view no longer has that client's historical per-device total. Voucher-level durable quota history remains separate.

### Why saved per-device speed caps are next-session only

OpenNDS 11.2 `ndsctl auth` assigns a client's session start/end, upload/download rates and quotas only inside the `Preauthenticated` branch. It does not apply new values to an already-Authenticated record. See [OpenNDS v11.2.0 `src/ndsctl_thread.c`](https://github.com/openNDS/openNDS/blob/v11.2.0/src/ndsctl_thread.c#L616-L639). OpenLink therefore stores optional upload/download maxima with the saved device record and applies the lower of the device cap and inherited nonzero voucher/global/OpenNDS rate on the next voucher, Free Trial or Provider Pass authorization. Zero inherits the baseline. The UI distinguishes active OpenNDS rates from saved next-session caps; it never claims to modify or disconnect a live session. A fresh-session MIR3 rate measurement remains required; no extra tc/nftables rate rules or polling daemon are added.

### Telegram aliases and Hotspot Tools continuity

- Telegram now has eleven read-only commands: `/help`, `/stats`, `/online`, `/list`, `/users`, `/voucher`, `/vouchers`, `/banned`, `/speed`, `/top`, `/log`.
- `/list` aliases the bounded live user list; `/voucher` aliases voucher metadata without redemption codes; `/speed` shows the configured per-session limits/quotas without changing them. `/income`, `/set` and `/reboot` remain unavailable.
- Hotspot Tools now refreshes the selected sub-tab after supported saves/applies/disconnects instead of unexpectedly navigating away. Leaving the Users tab or logging out stops the 15-second session sampler.

### Validation and package state

- [Latest completed source-validation run #1621](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/48924989420) passed on code head `67fe4fac16ce91d26637a10bdedce13c52b138eb`. It covers Go formatting, all Go unit/regression tests, vet, govulncheck, admin frontend build/Node syntax/static checks, shell syntax, OpenNDS BinAuth checks, theme allowlists, sysupgrade keep rules, Lua 5.1, LuCI transaction tests, voucher-list regression, tracked JSON validation and the MIPSLE backend smoke build. The current PR head `747820507258ac84e055cb712a02295366488fb5` is a documentation-only successor; source code is unchanged. A further PR run is queued against that documentation head.
- MIPSLE smoke artifact [#16595406373](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/48924989420/artifacts/16595406373), SHA-256 `32e544c009d36be68ae076a080be0472113be68a39011dc10ebb8409ccd360c0`; formatted Go source artifact [#16594981716](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/48924989420/artifacts/16594981716), SHA-256 `b15f05c71df32d3305e9318b9e29e1addae14cf8229f94822b5d25233f84748d`. The MIPSLE smoke artifact is a test binary, not an installable package.
- Current Makefile revisions are backend r65, LuCI r66 (requires backend r65), and convenience meta-package r47 (requires LuCI r66/backend r65).
- The APK SDK workflow `.github/workflows/xwrt-sdk-package-build.yml` is manual-dispatch only by design; the source-validation workflow reports its package job as skipped. It has not been dispatched for these revisions. No installable APKs have been produced, signed, solver-checked or installed.

## Implementation checkpoint — Data reports, Hotspot Tools and Telegram read-only inventory

Date: 2026-12-12

The missing Data view, seven-tab Hotspot Tools shell and additional safe Telegram read-only commands are now source-implemented on the release-candidate branch. The current source-validation workflow passed in [GitHub Actions run #1566](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/48855110228). The matching X-WRT APK build job was skipped, so this is source validation, not package or MIR3 acceptance.

### Data and quota reports

- Backend: `openlink-portal/backend/admin_reports.go` and `admin_reports_test.go`.
- Protected endpoint: `GET /admin/reports`, behind the existing admin-network restriction and authentication middleware.
- Lifetime totals are reported only for vouchers with a configured lifetime data limit; the source is the persisted voucher usage recorded from the named nftables quota counter. Unlimited vouchers are not presented as zero-usage vouchers.
- Daily/monthly reports use the existing durable recurring-quota ledger and each voucher's configured timezone/current calendar period. Upload and download settled bytes are reported separately. Active session quota reservations are shown separately from settled usage.
- The report withholds daily/monthly values if the ledger is unavailable or any configured period timezone is invalid. It does not reuse counters from the previous period.
- The Data & Reports page shows tracked voucher lifetime usage and current daily/monthly upload/download accounting. It does not claim per-device usage, device rankings, router-wide totals or provider-confirmed revenue.

### Hotspot Tools seven-tab interface

The admin UI now has a Hotspot Tools sub-application with the requested tabs:

1. Summary — existing dashboard and device-policy summary.
2. Requests — read-only provider-backed order records and stored status only.
3. Users — current OpenNDS sessions plus the saved device directory.
4. Vouchers — existing voucher management service.
5. Blocked — existing persistent guest-bridge denylist page.
6. Data — the new voucher quota reports.
7. Settings — existing branding and administrator settings.

The sub-application reuses existing pages and backend services instead of creating a second voucher/session/policy engine. Requests does not accept manual TrxIDs and has no approve/reject controls; a user-submitted reference is not payment proof.

### Telegram read-only inventory commands

The disabled-by-default outbound long-poll pilot now supports eight read-only commands:

- `/help`, `/stats`, `/online`, `/log` — existing pilot commands.
- `/users` — current OpenNDS clients joined to verified voucher/allowlist metadata and saved labels; bounded to ten entries and MACs are masked.
- `/vouchers` — voucher ID, plan, duration, lifecycle state and expiry metadata; redeemable voucher codes are never returned.
- `/banned` — saved denylist entries plus a check of current bridge membership and the active nftables table before saying enforcement is active.
- `/top` — top daily settled voucher quota usage by voucher, with upload/download separated. It explicitly says this is **not** a per-device ranking.

Telegram still cannot create vouchers, approve payments, change settings, change speed/firewall policy, execute shell/UCI, deauthenticate devices or reboot. It remains an optional read-only remote status interface; no real token has been configured and no live Telegram bot has been used.

### Validation and package checkpoint

- [Run #1566](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/48855110228) — **success**.
- Passed: Go formatting, all Go unit/regression tests, Go vet, govulncheck, shell syntax, admin frontend build/Node syntax/static checks, OpenNDS BinAuth checks, theme allowlists, sysupgrade keep rules, Lua 5.1, LuCI transaction tests, voucher-list regression tests, tracked JSON validation and MIPSLE backend smoke cross-compile.
- MIPSLE smoke artifact [#16559942692](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/48855110228/artifacts/16559942692), SHA-256 `b7eb1d59a47eacdfed9fc8644f74c54f4a1b8c2d416bd4cee427d8746f99e75d`.
- Formatted source artifact [#16558544566](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/48855110228/artifacts/16558544566), SHA-256 `b551815a4dd87f5b7d657373b0d61ba5ac3773e3463703d766e04c71d047d310`.
- The X-WRT 26.10 experimental APK build job was skipped. Current Makefile revisions are backend **r63**, LuCI **r64** (requires backend r63), and convenience meta-package **r45** (requires LuCI r64/backend r63). No matching APK set has been built, inspected, signed or solver-verified.

## Implementation checkpoint — Dashboard device policy summary

Date: 2026-12-11

A request-scoped device summary has been added to the existing `GET /admin/stats` response, and the rebuilt Dashboard now shows Online Devices, Allowed-list Entries and Blocked-list Entries.

- Backend: `openlink-portal/backend/admin_dashboard_devices.go` and `admin_dashboard_devices_test.go`; integrated into `adminStatsHandler` in `main.go`.
- OpenNDS is read once per Dashboard refresh. The summary separates total clients, authenticated clients and preauthenticated clients; unavailable snapshots remain unavailable rather than showing zero.
- Allowed-list count means enabled records in the saved OpenLink preemptive allowlist. It also reports applied-entry count, whether OpenNDS restart is pending and the number of authenticated live sessions whose MAC matches an applied OpenLink-owned `preemptivemac` entry. Pending policy is not counted as currently allowlisted online.
- Blocked-list count means saved denylist records. The summary separately reports whether the policy is enabled, requires Apply, and whether a previous Apply is recorded. It does **not** claim that a saved entry is actively blocking traffic now; the Blocked Devices page remains the place to verify the current nftables bridge table and topology.
- Allowlist and denylist storage failures are exposed as unavailable, not silently converted to zero. These counts are source-level policy and snapshot metadata, not hardware-verified subscriber or packet-accounting metrics.
- The UI adds the three summary cards with footnotes distinguishing saved, applied, pending and live-client counts.
- Backend package revision is r60, LuCI r61, convenience meta-package r42. LuCI requires backend r60; the meta-package requires LuCI r61 and backend r60.
- Regression coverage includes successful and unavailable OpenNDS states, active and pending allowlist/denylist policy metadata, and loading the two persistent state files.

The full source validation for this change is currently pending in GitHub Actions run #1515. No APK package build or MIR3 hardware acceptance has been performed for this stage.

## Implementation checkpoint — Telegram read-only remote status pilot

Date: 2026-12-11

An optional outbound Telegram Bot API long-polling client and a redacted LuCI status page are source-implemented on the release-candidate branch. This is a **read-only pilot**, not the full remote-control feature set, and it has not been enabled or tested against a live Telegram bot or the MIR3 router.

- Backend: `openlink-portal/backend/telegram_readonly.go` and `telegram_readonly_test.go`.
- Protected status endpoint: `GET /admin/telegram/status`.
- The Go daemon starts the poller only when `/etc/openlink/telegram-bot.json` exists, is a regular file owned by root with exact mode `0600`, validates successfully and has `enabled: true`. Missing config means disabled. The token is never placed in UCI, frontend JavaScript, status API, logs or documentation.
- The config contains only `enabled`, `bot_token` and up to eight unique positive `admin_user_ids`. No token-entry control is provided in LuCI. Disable with `enabled: false` and restart the local OpenLink voucher service.
- Accepts text commands only in private chats where Telegram's numeric sender ID equals the private chat ID and is explicitly allowlisted. Group chats, unknown users, bots and forwarded messages are ignored without replying. No user IDs are stored in the local action record.
- Transport is outbound HTTPS `getUpdates` long polling, 20-second poll timeout, 30-second HTTP deadline, at most 20 updates per response, 1 MiB response bound, 2-second per-administrator command interval and exponential retry backoff capped at two minutes. No inbound listener or webhook is installed; WAN DNS/Internet/TLS connectivity to Telegram is required.
- Update offset is persisted atomically under `/data/telegram_bot_state.json`, mode `0600`, so processed updates are not replayed after a service restart.
- Supported commands: `/help`, `/stats`, `/online`, `/users`, `/vouchers`, `/banned`, `/top`, `/log`. `/users` is bounded to ten entries and masks MAC addresses; `/vouchers` never returns redemption codes; `/banned` verifies current bridge ports and active nftables state; `/top` reports daily settled voucher quota usage by voucher, not per-device. Replies do not expose session tokens, bot tokens or payment secrets.
- Accepted read-only commands create a privacy-minimised local notification with command name only—no token or administrator ID. Unknown users and forwarded/group traffic are ignored rather than storing personal identifiers.
- The Telegram status page shows enabled/connected state, administrator count, last successful poll time and the read-only command set. It does not return the token or configured IDs.
- There are no Telegram commands for voucher creation/edit/delete, firewall or allowlist changes, device blocking/unblocking, disconnect, speed changes, shell/UCI execution, payments, installation, upgrade or reboot. These remain deferred.
- Backend package revision is now r60, LuCI package revision r61 and convenience meta-package revision r42. The LuCI package requires backend r60; the meta-package requires LuCI r61 and backend r60.
- Regression tests cover config validation, command parsing, allowlist/private-chat/forward rejection, long-poll parameters, private update-offset persistence, action notification redaction and ensuring API errors do not expose the bot token.

The extended eight-command read-only pilot and related Data/Hotspot Tools source passed in [GitHub Actions run #1566](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/48855110228). No real Telegram token has been provisioned, no remote command has been sent, and no router settings or firewall have been changed.

## Implementation checkpoint — persistent blocked-device denylist

Date: 2026-12-11

The persistent blocked-device inventory, protected API and admin UI are source-implemented on the release-candidate branch. Source validation passed in [GitHub Actions run #48743147115](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/48743147115); the experimental APK job was skipped. This feature is **not yet MIR3 hardware-accepted**.

- Backend: `openlink-portal/backend/admin_blocked.go` and `admin_blocked_test.go`.
- Protected routes: `GET/POST /admin/blocked` and `POST /admin/blocked/apply`, behind administrator authentication and the existing guest-network restriction.
- Persistent state: `/data/device_denylist.json`, schema version 1, atomic writes, mode `0600`, maximum 128 saved MAC entries.
- The backend owns a dedicated firewall4 nftables include section and a managed rules file at `/data/openlink_device_deny.nft`. It refuses collisions with an unowned UCI include, an unowned existing nft table, an occupied rules-file path, or unrelated pending firewall UCI changes.
- The policy uses an nftables **bridge-family** table. It enumerates actual member ports of the configured OpenNDS guest bridge from `/sys/class/net/<bridge>/brif`, stores them as a named `ifname` set and matches `ibrname @guest_ports` plus the blocked source-MAC set. It targets ports attached to the guest bridge, not the bridge-master name, and does not drop traffic on the trusted LAN.
- Apply is separate from Save. Before reload, OpenLink renders the firewall4 ruleset and runs `nft -c -f -`; after reload, it verifies the active bridge table, guest-port set and blocked-MAC set before reporting the policy active. Existing sessions are sent to `ndsctl deauth` for cleanup; the persistent bridge rule provides reconnect denial.
- The snippet begins with `destroy table bridge openlink_device_deny` so repeated firewall reloads can replace the managed table idempotently. This command requires nftables userspace 1.0.7 or newer; the actual target firmware's nft version still needs confirmation. Apply preflight fails closed when unsupported. The last-known MIR3 kernel was 6.18.55, but current router package/version state has not been re-read.
- The API records the applied bridge and exact member ports. If the bridge or its membership changes, the page reports stale/pending and requires Apply again instead of claiming the old rule is still complete.
- The UI has a Blocked Devices page with add/edit/remove, enable/disable, explicit Apply confirmation, enforcement status, bridge/port display and randomized/spoofed-MAC limitations. Removing a saved entry does not lift the current firewall drop until the updated policy is applied.
- Backend package revision: r57. LuCI revision: r59. Convenience meta-package revision: r39. LuCI and meta-package minimum backend dependency floors now require r57; the meta-package requires LuCI r59.

Validation: [GitHub Actions run #48743147115](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/48743147115) passed the complete source-validation and MIPSLE smoke pipeline, including denylist Go tests, Go vet, govulncheck, frontend build/static/syntax checks, shell, BinAuth, themes, sysupgrade rules, Lua/LuCI tests and JSON checks. The X-WRT 26.10 package-build job was skipped. No r57/r59/r39 APK set has been built, inspected, signed or solver-verified, and no firewall rule has been applied to the live MIR3.

References:
- [nftables 1.0.7 release notes](https://lwn.net/Articles/926067/).
- [nftables bridge filtering documentation](https://wiki.nftables.org/wiki-nftables/index.php/Bridge_filtering).
- [OpenWrt firewall4 documentation](https://openwrt.org/docs/guide-user/firewall/firewall_configuration).

## Implementation checkpoint — router profile and gateway traffic monitor

Date: 2026-12-11

The router profile endpoint, administrator-facing page and bounded dashboard traffic monitor are now source-implemented and CI-validated on the candidate branch.

- Backend: `openlink-portal/backend/admin_system.go` and `admin_system_test.go`.
- Protected endpoint: `GET /admin/system`, behind the existing administrator-network and authentication middleware.
- Router identity comes from local `/proc`, `/tmp/sysinfo`, `/etc/openwrt_release` and fixed UCI option reads. The page displays hostname, model/board, firmware/release, kernel, uptime, direct administrator peer IP and configured LAN IP. It does not invent a browser MAC address.
- Traffic counters are read from `/sys/class/net/<configured-openNDS-gateway-interface>/statistics/{rx_bytes,tx_bytes}`. They are explicitly interface-level RX/TX counters, not per-device usage and not guaranteed guest-only totals.
- The dashboard requests a new snapshot every 10 seconds only while the authenticated dashboard is open, keeps at most 18 browser-side samples, and stops sampling on navigation/logout. No router-side polling daemon was added.
- RX/TX are described relative to the Linux interface, not incorrectly labelled as client upload/download. Counter decreases or interface changes clear the sample history and display a warning.
- If the gateway interface or counters are unavailable, the UI reports unavailable instead of fabricating values.
- Backend package revision is r56.

Validation:
- [Run #48738117020](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/48738117020) passed the router profile backend and frontend checks, Go tests/vet/govulncheck, Lua/LuCI checks, shell/JSON checks and MIPSLE smoke build.
- [Run #48738478911](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/48738478911) passed the bounded dashboard traffic monitor/frontend checks and full source validation.
- Both package-build jobs were skipped by design. Backend r56 / LuCI r58 / meta r38 are not yet built as a matching APK set, package-inspected, signed or solver-verified.
- No MIR3 hardware acceptance has been performed.

## Implementation checkpoint — persistent connected-device directory

Date: 2026-12-11

The first implementation stage from this specification is now source-implemented and CI-validated on the release-candidate branch. It is not yet MIR3 hardware-accepted.

- Backend: `openlink-portal/backend/admin_devices.go` and `admin_devices_test.go`.
- Protected API: `GET/POST/DELETE /admin/devices`, behind the existing administrator authentication and guest-network restriction.
- Storage: `/data/devices.json`, schema version 1, atomic writes, permission `0600`, maximum 128 saved records.
- Each saved record contains a validated unicast MAC, required friendly name, optional note, creation/update timestamps, and last-seen/last-known IPv4 metadata.
- The API joins saved labels with a fresh OpenNDS client snapshot. Unknown live clients are transient and are not automatically persisted. Saved devices absent from a successful OpenNDS snapshot are shown offline. If the OpenNDS query fails, presence is shown as unknown instead of incorrectly claiming offline.
- The admin UI has a Connected Devices page with add/edit/remove label actions. Label operations do not authorize, block, disconnect or change speed policy. Removing a label does not remove an OpenNDS allowlist entry.
- No LAN scan, ARP inference, firewall modification or background polling service was added.
- Backend package revision: r55.

Validation: [GitHub Actions run #48737066056](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/48737066056) passed Go formatting, unit/regression tests, vet, govulncheck, shell checks, admin frontend syntax/static checks, BinAuth/theme/sysupgrade checks, Lua/LuCI tests, JSON validation and the MIPSLE backend smoke build. Its APK package-build job was skipped by design. This is source validation, not an installable APK or MIR3 hardware acceptance.

## Source and confidence

This document records a feature inventory transcribed from a user-provided Gemini conversation summarising screenshots of a third-party hotspot interface and Telegram bot. The original image files were not attached to this repository review. Therefore:

- Items explicitly listed under “screenshot-described” are treated as requirements reported by that transcript, not independently verified runtime behavior.
- Suggestions written by Gemini after its screenshot summary are labelled “proposed”, not screenshot evidence.
- OpenLink statuses below are based on the release-candidate source at the time of this review, not a live MIR3 test.
- No third-party source code, assets, branding, endpoint paths or implementation details are copied. OpenLink will implement its own compatible feature set against OpenWrt/openNDS.

Candidate baseline reviewed: `release-candidate/mipsle-20261129`, PR #1, current head is tracked in the PR and remains draft/open/unmerged; `main` remains untouched. PR #1 remains draft/open/unmerged; `main` and the MIR3 router remain untouched.

## Feature parity matrix

| Reported feature | Candidate status | Evidence / required work |
|---|---|---|
| Hotspot runs locally on the router without a user-operated public-IP server | **Present in architecture; device acceptance pending** | The portal/FAS and OpenLink backend run on the router. The existing architecture does not require a separate OpenLink-hosted management server. Verify offline/local behavior on MIR3 before claiming runtime acceptance. |
| Remote Telegram control without a public IP | **Partial — extended read-only pilot source implemented** | Optional outbound `getUpdates`, root-owned mode-0600 config, private-chat numeric admin allowlist, persisted update offset, bounded polling/retry/rate limits and a redacted status page are in the candidate. Eleven read-only commands are supported: `/help`, `/stats`, `/online`, `/list`, `/users`, `/voucher`, `/vouchers`, `/banned`, `/speed`, `/top`, `/log`. `/list` and `/voucher` are read-only aliases; `/speed` reports current policy and does not modify it. The bot is disabled by default and not yet configured against a live Telegram bot or hardware-tested. |
| Dashboard cards for online, allowed and blocked devices | **Source implemented; latest CI passed** | Dashboard shows the total OpenNDS client snapshot with authenticated/preauthenticated breakdown, saved allowlist entries plus applied/online matches and saved blocked-list entries plus enabled/pending/Apply-recorded state. Unavailable sources remain unavailable. Blocked entries are not presented as proof of currently active nftables drops; check the Blocked Devices page for live rule verification. Per-device current-session telemetry is available on the Sessions/Devices pages; persistent per-device history remains separate. |
| Live upload/download graph and since-boot totals | **Partial — gateway RX/TX and session telemetry implemented** | The dashboard samples configured OpenNDS gateway-interface RX/TX counters every 10 seconds; Live Sessions/Connected Devices show OpenNDS per-session kB totals and session-average rates, plus 15-second interval rates derived from two snapshots while the view is open. Session data is not persistent after a client leaves, and gateway counters are not per-device or guaranteed guest-only totals. MIR3 interface scope and offload effects remain to verify. |
| Router/admin profile with IP, MAC, session duration, model and firmware | **Partial — router profile source implemented** | The Router Profile & Traffic page reads hostname, model/board, firmware/release, kernel and uptime from router-local sources and shows direct management peer IP plus configured LAN IP. Browser MAC and administrator session duration are not claimed because the current source cannot reliably provide them. MIR3 runtime values remain unverified. |
| Notifications for new connections and payment events, with clear-all | **Partial — local event feed source implemented** | A private mode-0600 feed stores at most 200 records, detects OpenNDS client appearance/state/disappearance on successful `/admin/stats` snapshots, records blocked-policy applies and accepted Telegram read-only commands, and supports mark-read, mark-all-read and clear. Clearing the feed does not delete voucher/security audit history. Payment events are not yet integrated and no user-entered transaction reference is treated as proof of payment. |
| Device identity policy: browser, MAC and combined continuity | **Source implemented; automated tests pass, firmware acceptance pending** | General Settings now offers Browser-only (default and legacy-compatible), OpenNDS-observed MAC-only, and Hybrid. Hybrid keeps one logical device hash and links browser/MAC aliases; either alias can recover a saved record, and conflicting aliases fail closed. Browser storage has been restored as an optional identity signal in all five themes. MAC remains spoofable/randomizable and is not hardware attestation. See `docs/DEVICE-IDENTITY-POLICIES.md`. |
| Connected devices: label, IP, MAC, network zone, online state, usage and speed | **Partial — directory and live-session telemetry source implemented** | Connected Devices stores friendly names/notes and last-seen metadata and joins a fresh OpenNDS snapshot. For currently authenticated sessions it now shows OpenNDS per-session upload/download kB, session-average rates, 15-second snapshot-derived interval rates and reported rate/quota thresholds. It does not yet provide trusted LAN/guest zone classification, durable per-device history after disconnect or a general speed override. |
| Per-device speed-limit selector | **Not implemented — current policy is read-only** | Live Sessions and Connected Devices display the rate/quota values OpenNDS reports for the current session. OpenNDS 11.2 `ndsctl auth` applies new rate/quota values only while the client is Preauthenticated; it does not update an already-Authenticated session. A general override needs a separately owned enforcement design and MIR3 validation. |
| Online, saved-allowed (including offline), and blocked-device views | **Partial — device directory and blocked list source implemented** | The Connected Devices page joins saved labels with an on-demand OpenNDS snapshot and preserves offline entries. A separate persistent blocked-device list, enable/disable control and Apply UI exist. Online/offline correlation and enforcement remain subject to actual MIR3 bridge/firewall acceptance. |
| MAC-address device blocking form and blocked list | **Source implemented; hardware acceptance pending** | OpenLink stores a bounded denylist and applies an owned nftables bridge-family rule matching the current member ports of the verified OpenNDS guest bridge plus source MAC. Apply has ownership checks, fw4 render and nft dry-run, reload verification and rollback attempts. It does not block a MAC on the trusted LAN, and randomized/spoofed MACs can evade a MAC-only policy. MIR3 nft/kernel support, bridge topology, reload, reboot and bypass acceptance remain pending. |
| Manual payment requests showing plan, amount, channel, transaction reference and client | **Not equivalent; defer financial actions** | OpenLink currently has a provider-neutral hosted-checkout/order foundation and read-only admin order status. The described manual transaction-reference request queue is a different workflow. Do not label user-entered references as provider-verified payment. |
| Voucher usage and daily/monthly data reports | **Source implemented; latest CI passed** | Protected `/admin/reports` and the Data & Reports UI use existing voucher lifetime nftables counters and the recurring quota ledger. Daily/monthly upload/download settled bytes and active reservations are separate and use the voucher timezone/current calendar period. These are voucher-level values, not per-device or router-wide measurements. |
| User sees pending payment status, auto-refresh and cancellation | **Partial / different flow** | Hosted checkout and order status/return handling exist; a manual-request state machine and customer cancellation control are not established by the current UI. Hotspot Tools Requests only lists provider-backed order status. Any future payment-facing workflow requires authorised adult/business operation and authoritative provider rules. |
| Home/Connected/Settings/Profile/Hotspot Tools and Summary/Requests/Users/Vouchers/Blocked/Data tabs | **Partial — seven-tab Hotspot Tools source implemented** | The responsive Hotspot Tools sub-application has Summary, Requests, Users, Vouchers, Blocked, Data and Settings tabs. It reuses existing authenticated services and preserves the selected sub-tab after supported save/apply/disconnect actions. Requests is provider-order status only, not a manual TrxID queue or approval interface. Browser MAC and administrator session duration remain unavailable; persistent per-device history after disconnect is not implemented. |
| Telegram commands: /list, /users, /voucher(s), /online, /top, /income, /banned, /stats, /speed, /set, /reboot, /log, /help | **Partial — eleven read-only commands source implemented** | `/help`, `/stats`, `/online`, `/log`, `/list`, `/users`, `/voucher`, `/vouchers`, `/banned`, `/speed` and `/top` are implemented in the disabled-by-default pilot. `/list` aliases the bounded user list; `/voucher` aliases metadata without redemption codes; `/speed` only reads current session rate/quota policy. No command changes policy or exposes codes/tokens. `/income`, `/set` and `/reboot` remain unavailable. |
| One-tap plan approval, expiry warnings and Telegram inline actions | **Proposed, not confirmed screenshot behavior** | Gemini presented these as additional suggestions. Keep them as optional follow-on requirements, not as claims about the pictured system. |

## Confirmed OpenLink source baseline

The current rebuilt admin frontend is dependency-free vanilla JavaScript and uses the same-origin authenticated admin API. Its implemented views are:

- Dashboard: voucher face value, voucher states, request-scoped OpenNDS authenticated-client count, six-month voucher-value summary, plans and redeemed client subnets. Voucher value is explicitly not represented as provider-confirmed cash receipts.
- Vouchers: search/export, create/batch, edit/delete, lifetime limits, speed limits, idle timeout, reusable-device policy and daily/monthly upload/download quotas with timezone.
- Live Sessions: OpenNDS authenticated and preauthenticated clients, voucher binding only where token/MAC/IP match exactly, session timing and deauthentication of an authenticated session.
- MAC Allowlist: optional persistent `preemptivemac` entries, saved separately from applying them, bounded at 32 devices in this release, per-device timeout/rates/quotas, ownership metadata and safe OpenNDS apply/retry behavior.
- Voucher Audit and Provider Pass history: separate history/integrity views.
- Payments: read-only plan/provider/order/refund status. Merchant credentials, merchant activation, reconciliation and refunds are not exposed in this dashboard.
- Settings: portal brand/theme and administrator password controls.

Important distinctions:

1. `preemptivemac` is conditional, monitored access with per-client time/rate/quota policies. It is not the same as OpenNDS `trustedmac`, which grants unconditional access without the same usage controls. Continue to avoid `trustedmac` for this feature.
2. The current live-session API queries OpenNDS on demand; it does not run a polling daemon. It does not return raw session tokens or redeemable voucher codes.
3. The current dashboard's online count is specifically the count of OpenNDS clients in the Authenticated state. Do not count preauthenticated clients as online Internet-authorised clients.
4. Current per-voucher accounting, OpenNDS live-session counters and router-wide interface throughput are three distinct data sources. OpenNDS counters are session-scoped and do not create durable per-device history after disconnect.
5. A MAC address is not strong device identity. Randomised/private MACs and spoofing can change or defeat simple MAC matching.

## Local-first and remote-control design

### Local hotspot

Keep the captive portal, voucher/authentication path, local management API and durable runtime data on the router. The local portal and local voucher flow must remain usable independently of Telegram availability. No public IP address or user-operated VPS is required for local administration.

### Telegram transport

Use Telegram Bot API `getUpdates` long polling from the router as an optional outbound client. This avoids requiring an inbound public IP or webhook listener, but **does require the router to have working outbound Internet/DNS/TLS connectivity to Telegram**. If the WAN link or Telegram is unavailable, the local hotspot continues and remote commands queue only within Telegram's documented update-retention window.

The bot is disabled by default. The first source implementation follows these constraints:

- Accept private-chat commands only from explicitly configured numeric administrator user IDs where sender ID equals private chat ID; reject groups, unknown users, bots and forwarded messages by default.
- Keep the bot token in a root-owned mode-0600 secret file, never UCI, browser JavaScript, logs, screenshots, source control or chat messages. Do not expose a token-entry field in the admin UI.
- Persist the last handled update ID atomically; safely handle duplicate updates and restarts.
- Use bounded long-poll timeouts, request deadlines, rate limits, message-size limits and exponential backoff. Do not create a high-frequency polling loop.
- Never provide a shell, arbitrary command execution, UCI passthrough, arbitrary file read/write, package installation, sysupgrade or unrestricted reboot interface.
- The pilot commands are read-only and use existing OpenLink data helpers. Do not create a second implementation of voucher or firewall policy.
- Record accepted read-only command names in the local notification feed without storing the administrator ID. Unknown/group/forwarded messages are silently ignored and not persisted, to avoid retaining personal identifiers from untrusted senders.
- Any later mutation command must reuse the local UI's validated service methods and state ownership rules, and require a short-lived, single-use confirmation bound to the same administrator and target.
- The local disable switch is `enabled: false` in the root-only config and takes effect after the local service restarts. The status API/UI displays enabled/connected state and last successful poll time; it never returns the token or configured IDs.

### Initial command mapping

| Command | Safe initial behavior | Dependencies / limits |
|---|---|---|
| `/help` | **Implemented in read-only pilot** — show enabled commands and capability boundaries | No router mutation |
| `/stats` | **Implemented in read-only pilot** — return voucher and OpenNDS count summary with source timestamp | Unavailable values remain explicitly unavailable; no revenue claim |
| `/online` | **Implemented in read-only pilot** — return request-scoped OpenNDS counts and at most ten IP/state entries | No raw tokens, MAC list or voucher codes |
| `/users` | **Implemented in read-only pilot** — current OpenNDS sessions with verified voucher/allowlist joins and saved labels | At most ten entries; MACs masked; no session tokens or voucher codes |
| `/vouchers` | List voucher metadata, expiry/status and remaining quota where known | Never disclose redeemable codes in a group or unsolicited context |
| `/voucher` | **Implemented as a read-only alias** for voucher metadata; no remote create/edit/delete operation | Redeemable codes are never returned; remote voucher creation remains disabled |
| `/banned` | **Implemented in read-only pilot** — list saved denylist entries and report whether current bridge/nftables enforcement is verified | Does not change or apply firewall policy |
| `/speed` | **Implemented read-only** — show current authenticated OpenNDS session rate thresholds/quotas | Does not change policy or claim measured Wi-Fi link speed; general live override remains deferred |
| `/top` | **Implemented as voucher-level daily quota usage** from the recurring quota ledger | Not a per-device ranking or income/revenue report |
| `/log` | **Implemented in read-only pilot** — show at most five local notification messages | No MAC/IP fields, passwords, tokens or payment secrets are returned |
| `/set` | Do not expose generic settings mutation. Add only explicit allowlisted settings one by one | No arbitrary UCI keys/values |
| `/reboot` | Optional later phase; two-step confirmation and audit, with local UI still available after restart | Never combine with install/upgrade actions |
| `/list` | **Implemented as a read-only alias** for the bounded current OpenNDS user/session list | MACs masked; no credentials returned |

Inline buttons must call the same command authorization path as text commands. A callback must be re-authorized against the caller's numeric user ID; possession of a forwarded or copied button is not permission.

## Device inventory, allow/deny and telemetry design

- Base the connected guest-device view on a bounded OpenNDS client snapshot. Do not scan the LAN or infer devices from ARP/neighbour caches as if they were authenticated hotspot clients.
- Store optional friendly labels separately from authentication identity and voucher records. A label must never grant access.
- Display network zone only when it can be derived from trusted local interface/bridge membership. Do not infer a LAN/Hotspot distinction from IP string patterns alone.
- Maintain the allowlist as a distinct preemptive-access policy. Maintain any future denylist as a separate explicitly owned policy; never mix deny rules with `trustedmac` or overwrite administrator-managed firewall/OpenNDS entries.
- Before any per-device block/unblock implementation, confirm the available openNDS 11.2/OpenWrt enforcement mechanism and its effect on authenticated, preauthenticated and reconnecting clients. A disconnect alone is not a persistent block.
- Use documented kernel interface counters for router/bridge totals and label them “since current boot”. Counters reset across reboot and may include traffic other than guest clients depending on interface selection.
- Use per-client bytes/rates only when the actual MIR3 OpenNDS JSON/BinAuth or OpenLink-owned accounting source provides them with known direction and reset semantics. Do not fabricate values or infer traffic from voucher face value.
- Avoid a background polling daemon on the MIR3. Prefer on-demand snapshots and low-frequency, bounded sampling initiated by an open dashboard view. Measure CPU/RAM on hardware before enabling graphs by default.

## Notification model

Create a bounded, local event feed for events such as guest client connected/disconnected, voucher redeemed/expired, allowlist/denylist change, administrative action and system warning. Each event should have a timestamp, event type, redacted device identifier/label and source. Payment-related notices, if ever shown, must say “provider-reported order status” and carry no claim of settlement unless verified by the configured provider integration.

“Clear notifications” should clear/acknowledge only the notification feed. It must not erase voucher audit chains, security/admin audit records or financial order history. Retention, maximum entry count and privacy behavior must be documented.

## Payment boundary

The screenshot-described manual TrxID/request/approve/reject flow is not the same as OpenLink's hosted-checkout provider-neutral order foundation. Do not accept a user-entered transaction reference as payment proof. Keep the rebuilt admin Payments view read-only in this development workflow. Merchant API contracts, credentials, live/sandbox activation, transaction reconciliation, payment approval and refunds require the authorised adult/business operator process and authoritative provider documentation.

## Implementation sequence and acceptance gates

1. **Device inventory foundation — source implemented and CI validated:** a bounded persistent label/notes registry and authenticated API are in the candidate. It joins a fresh OpenNDS client snapshot without persisting unknown clients or changing network policy. MIR3 runtime acceptance remains pending.
2. **Router profile and traffic telemetry — source implemented and CI validated:** protected `/admin/system`, router-local identity/uptime, configured OpenNDS gateway-interface RX/TX counters, and bounded browser-side dashboard sampling are in the candidate. Live Sessions/Connected Devices also expose OpenNDS 11.2 current-session kB counters, session averages, snapshot-derived interval rates and reported thresholds/quotas. These values disappear with the live session; there is no durable per-device history. Validate actual MIR3 counter scope and flow-offload effects before hardware acceptance.
3. **Persistent device deny policy — source implemented, hardware acceptance pending:** a separate mode-0600 denylist, guest-bridge-member-port nftables policy, ownership-aware fw4 include, `nft -c` preflight, post-reload verification, stale bridge-membership detection, explicit Apply UI and regression tests are in the candidate. Verify the exact MIR3 nftables userspace/kernel module, bridge members, repeated firewall reloads, reboot recovery and bypass behavior before enabling it on hardware.
4. **Notifications and reports — source implemented, latest CI passed:** the bounded event feed is in the candidate. Dashboard policy summary reports OpenNDS online/authenticated/preauthenticated clients, allowlist saved/applied/online matches and denylist saved/enabled/pending/Apply-recorded counts. Protected `/admin/reports` and Data & Reports show voucher lifetime quota counters and timezone-aware daily/monthly settled/reserved direction totals. Per-device ranking remains unavailable until trustworthy per-client counters exist.
5. **Telegram read-only pilot — source implemented, activation pending:** optional outbound long polling, root-owned secret config, private-chat allowlist, update persistence, rate limiting/backoff and redacted status page are in the candidate. The eleven commands are `/help`, `/stats`, `/online`, `/list`, `/users`, `/voucher`, `/vouchers`, `/banned`, `/speed`, `/top`, `/log`. The aliases return read-only lists/metadata; `/speed` reports current OpenNDS session policy without changing it. No test bot has been configured and no mutation commands are enabled.
6. **Telegram mutations:** add one command at a time after the matching local UI/API feature has its own tests; require per-command authorization, idempotency and one-time confirmation. Reboot is a later optional action.
7. **Navigation/UI — source implemented:** responsive mobile navigation includes Dashboard, Vouchers, Connected Devices, Live Sessions, MAC Allowlist, Blocked Devices, Router Profile, Notifications, Telegram, Data & Reports, Payments, Audit, Provider Pass, Settings, and a seven-tab Hotspot Tools sub-application. Saving/applying or disconnecting from a Hotspot Tools tab preserves the selected sub-tab. Requests remains a read-only provider-order status view.
8. **MIR3 acceptance:** all source checks, X-WRT 26.10 APK builds and inspections, signature/trust checks, offline package solver/rollback tests, resource measurements and controlled hardware acceptance remain mandatory. Keep the router untouched until those gates pass.

## Non-goals and safety invariants

- No copying of third-party proprietary code or exact branding.
- No public-IP/VPS requirement for local hotspot operation.
- No dependency on Telegram for captive authentication or local administration.
- No arbitrary shell/UCI command execution from Telegram.
- No LAN-wide device scanning.
- No unverified traffic, payment, income or settlement numbers.
- No payment approval, merchant credential handling, reconciliation or refund actions in this development workflow.
- No router deployment, firmware change, package install, reboot or backup deletion as part of this source-only parity review.
