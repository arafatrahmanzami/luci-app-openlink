# Known issues and diagnostic status

## Current candidate checkpoint — 2026-12-15

The current source recipes are backend `openlink-portal 1.0-r97`, LuCI `luci-app-openlink 1.0-r89` and meta-package `luci-app-openlink-captive-portal 1.0-r70`; their matching SDK package build and source validation are pending. The built r96/r88/r69 artifact is historical and does not include the new per-device speed caps. The current production code and package recipes passed source/MIPSLE and broker validation; the additional diagnostic scripts and static CI test also passed source run [#49451504384](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49451504384), while broker checks passed in [#49451504476](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49451504476). The matching r96/r88/r69 SDK build completed in PR run #49376401822; artifact #16803477316 was independently downloaded and its outer ZIP and inner manifest SHA-256 checks passed. The packages remain unsigned, so trust/signing and router acceptance gates are still open.

The SMS/Google/Facebook provider proofs, guest-consented weak DHCP/browser signals, fail-closed Risk-based Hybrid behavior, admin identity review queue, privacy withdrawal and OAuth walled-garden gate are implemented and pass source/broker tests. Live identity-provider credentials/callback acceptance and merchant/provider sandbox acceptance remain outstanding. All additional identity factors remain off by default.

No candidate APK has been installed. CI artifacts remain unsigned and not firmware-certified; exact trusted-key signing, offline solver/rollback, package transaction headroom, candidate runtime RSS/CPU and controlled MIR3 acceptance remain open. The last supplied MIR3 inventory is dated 2026-12-07 and must be refreshed. Read-only collection and the controlled Free Trial Save observer are now in [`docs/MIR3-ACCEPTANCE-DIAGNOSTICS.md`](MIR3-ACCEPTANCE-DIAGNOSTICS.md), with scripts in `scripts/`; CI checks their syntax and rejects obvious mutation commands. They do not replace actual MIR3 measurements.
The new manual-payment notification code records submit/review/reject/approval events in the local private feed with generic text and logs persistence failures; a regression test covers privacy minimization. Rocket Bill Pay also now rejects GET profiles because credential-bearing query strings can be retained in access logs; the POST-only restriction has a regression test. This source change does not validate any merchant settlement or replace the operator's merchant-side verification.

### Still open — requires evidence or implementation

- Saved per-device upload/download caps are now stored with the Connected Devices record and applied to the next voucher, Free Trial or Provider Pass authorization. Zero inherits the base rate; a stricter saved cap wins. OpenNDS 11.2 does not change an active session, so a real MIR3 fresh-session rate test is still needed.

- Free Trial Save latency/prolonged CPU and session expiry/re-prompt behavior require timestamped MIR3 measurements.
- Duplicate firewall/UCI/nftables entries and guest-zone isolation require comparison of the exact UCI sections with active fw4/nftables state.
- The current source stages broad OpenLink zone ACCEPT policies and router-access rules; least-privilege guest reachability must be measured with OpenNDS 11.2 active.
- Optional separate management-only HTTPS is implemented but disabled by default. Certificate provisioning/trust lifecycle, narrow firewall reachability and MIR3 runtime behavior remain unaccepted.
- Current per-voucher combined data allowance is an nftables lifetime cap. It blocks forwarding at exhaustion but does not itself guarantee OpenNDS deauthentication or a portal re-prompt.
- Per-voucher authenticated idle-timeout policy is implemented and passes openNDS's optional final auth argument. Upstream #778 was implemented after v11.2.0 and is present in 12.0.0beta. The last supplied MIR3 inventory reports 11.2.0-r1; exact vendor backport status is unknown, so verify the installed binary/package source before assuming the override is effective.
- Recurring daily/monthly directional quotas are implemented in the r90 candidate source and included in the inspected [r90/r82/r63 SDK artifact #16728162072](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49236176427/artifacts/16728162072), but they are not MIR3-accepted. Upstream [issue #779](https://github.com/openNDS/openNDS/issues/779) remains open; the maintainer design places persistent calendar accounting in FAS/BinAuth while OpenNDS enforces each session's remaining directional allowance. Source tests cover period/direction reservations and recovery; remaining evidence includes duplicate/delayed/missing BinAuth end events, session restore, period boundaries and actual restart/captive re-prompt tests on the exact router build.
- Manual payment requests support authenticated terminal-only archiving, complete JSON export, validated/idempotent history-only import, startup and daily 90-day PII redaction, and AES-256-GCM encrypted off-router archive snapshots when the hosted broker is configured. Restore is preview-first and pinned to the exact previewed snapshot; it rejects conflicts and does not recreate active requests, payment orders, cancellation credentials or voucher entitlements. The local archive is capped at 10,000 records / 16 MiB, the active queue at 2,000 / 4 MiB; both fail closed. The 90-day period is provisional and requires business/legal retention review. The local archive does not auto-prune at capacity; the remote mirror is a recovery copy, not permission to delete local records.
- The six earlier hosted/direct adapters (SSLCOMMERZ, direct bKash v1.2.0-beta without-agreement, PayStation, shurjoPay, PortPos v2 and aamarPay) have mocked broker contract tests, but no provider-hosted sandbox end-to-end transaction has been executed through OpenLink. The new Rocket Bill Pay adapter adds a customer bill-reference/TrxID flow, bank-profiled bill-number generation, encrypted sandbox/live credentials, server-side status lookup and TrxID replay protection, also with mocked tests only. The DBBL-issued wire contract and genuine sandbox acceptance remain outstanding. No live merchant credentials are configured. Direct Nagad remains unimplemented pending its own provider-issued contract; aggregator wallet options are not direct MFS APIs.
- Mobile captive-assistant/theme testing, portal hostname DNS checks and dashboard comparison with `ndsctl json` remain device/browser acceptance tasks.
- The r90/r82/r63, r92/r84/r65, r94/r86/r67 and r95/r87/r68 APK bundles are historical. The most recent completed SDK build was r95/r87/r68, [artifact #16802323245](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49374359343/artifacts/16802323245); dual-reader extraction and SHA-256 checks passed, but that set predates the r96 Rocket credential-URL fix. The r96/r88/r69 SDK package set is built and dual-reader inspected in artifact #16803477316; trusted router-key signing, normal-trust offline forward/rollback solver checks, exact live `nftables-json`/`kmod-nft-core` dependency verification, package transaction scratch-space measurement and candidate runtime RSS/CPU measurement remain gates.

PR #1 stays draft/open/unmerged, `main` remains unchanged, and the live MIR3 remains untouched. Preserve all backups and rollback archives.

See [current implementation status](IMPLEMENTATION-STATUS-2026-12-15.md), [release checklist](RELEASE_CHECKLIST.md), [MIR3 recovery runbook](MIR3-UPGRADE-RECOVERY.md), and [quota architecture](QUOTA-ARCHITECTURE.md).

## 1. Free Internet Trial: slow save, CPU load, and session expiry

Tracking: [GitHub issue #2](https://github.com/arafatrahmanzami/luci-app-openlink/issues/2).

**Status: open — requires router-side measurements.**

### What the current source establishes

- Free Trial settings (enable, duration, upload/download rates, and optional free_trial_data_limit) are policy-only changes in the LuCI transaction code.
- A policy-only Save does not stage network, DHCP, firewall, wireless, or OpenNDS changes. The transaction code returns before applying those secondary changes, and the LuCI hook confirms the UCI transaction without restarting network services.
- The Free Trial HTTP handler calls ndsctl auth after validating the short-lived FAS session and current OpenNDS client. On an unsuccessful authorization response it tries at most three times, with two one-second retry pauses. Those pauses alone cannot explain a multi-minute Save operation. A slow or blocked ndsctl command, router-side process contention, or an unrelated service loop still needs to be measured.
- The shared configurable device-identity resolver is used for voucher, Free Trial and Provider Pass claims. Browser only remains the default for compatibility; MAC and Hybrid modes use OpenNDS-observed MAC aliases, and Risk-based Hybrid can require configured phone/account proofs. These identifiers/proofs are not immutable hardware identity. Optional DHCP and coarse browser-environment signals are consented review evidence only. The one-time claim record is not a per-session expiry timer; OpenNDS is responsible for ending the authorized session at the configured duration.
- Current candidate source supports an optional combined upload+download Free Trial allowance in decimal MB for each one-time logical identity. One named nftables quota counter is mapped to the OpenNDS-verified client IP; no periodic accounting daemon is used.

### What remains unproven

The source does not establish why the reported router continues forwarding traffic after the configured trial duration, or why CPU remains high after a Free Trial setting is saved. The new data cap blocks further packets when its nftables counter is exhausted, but it does not force an immediate OpenNDS deauthentication event; the normal OpenNDS session timeout/deauth event is still responsible for clearing the client and triggering a portal re-prompt. Do not claim that the reported duration/CPU/re-prompt bug is fixed without a controlled MIR3 test.

### Required runtime evidence

For one controlled test, record timestamps immediately before and after saving the Free Trial setting, plus CPU/process snapshots and the OpenNDS/backend logs. Redact passwords, FAS secrets, session tokens, voucher codes, and client identifiers before sharing. Also record the exact trial duration and whether the client is still listed as authenticated by ndsctl status after that duration.

## 2. Duplicate OpenLink firewall entries

Tracking: [GitHub issue #3](https://github.com/arafatrahmanzami/luci-app-openlink/issues/3).

**Status: open — source has canonicalization, but the reported duplicate has not been identified.**

The current LuCI transaction and first-install defaults use named UCI sections for:

- firewall.openlink — the guest-network zone;
- firewall.openlink_wan — guest-to-WAN forwarding when enabled;
- firewall.nds_portal — the OpenLink portal access rule.

The transaction code removes duplicate zones, forwarding entries, and portal rules matching the OpenLink identifiers before creating the canonical named sections. The current LuCI transaction regression test seeds duplicate OpenLink-owned zones, forwardings and portal rules, applies reconciliation, asserts exactly one of each canonical object remains, and confirms unrelated LAN/WAN zones, forwarding and portal rules are preserved. This is source-level coverage; it does not prove that the live router's reported duplicate has the same type or origin.

Before changing cleanup code, compare the sanitized output of uci show firewall with the active fw4 rules. A zone, forwarding section, firewall rule, and OpenNDS-generated chain are different objects and should not be mistaken for duplicate copies of the same object.

## 3. Music theme audio

**Status: partially addressed in candidate source — optional MP3 upload is implemented in LuCI; package and live-router acceptance remain pending.**

The Music Theme no longer depends on a bundled soundtrack. The LuCI General tab provides an administrator-only MP3 upload, replace and remove control (maximum 5 MiB), which streams the file to a temporary location, checks the MP3 frame/header markers and atomically applies it as `/www/voucher/music.mp3`. No default audio file is shipped. Until an administrator uploads a valid MP3 they are entitled to use, the Music Theme remains visual-only. The header check is not a full audio decode, so the resulting portal playback must still be tested in a browser. The r90/r71 candidate must pass CI/package inspection and live LuCI upload acceptance before this issue can be closed.

## 4. Provider Contact Pass renewal and data allowance

**Status: implementation is present in the candidate source; current source validation passed, while MIR3 runtime validation remains pending.**

The candidate retains configurable rolling intervals of 1–10,000 minutes, hours, days, weeks, months, or years. Legacy once/daily/monthly/yearly policies retain their prior router-local calendar semantics. Custom intervals are anchored to the last successful claim; month/year arithmetic clamps month-end dates. Provider Pass claim/renewal history is also recorded in a privacy-minimized append-only JSONL file. The combined upload+download data allowance is enforced by nftables without polling; exhaustion blocks further packets but is not itself an OpenNDS deauthentication signal.

## 5. Bangla Business theme

**Status: implemented on the release-candidate branch; router/browser verification pending.**

The candidate includes a fifth selectable theme with editable business name, tagline, address, opening hours, and a bounded service list (one service per line). Business strings and list entries are HTML-escaped, and list rendering is bounded to 24 entries. The theme reuses the existing OpenNDS FAS voucher, Free Trial, and Provider Pass handlers. It has backend rendering tests, but still requires browser/layout validation on the reference router.

## 6. Verified MFS payments and voucher issuance

Tracking: [GitHub issue #4](https://github.com/arafatrahmanzami/luci-app-openlink/issues/4).

**Status: source adapters and order/fulfilment foundation implemented; genuine provider acceptance and deployment remain incomplete.**

- Six separately selectable adapters are present in candidate source with provider-specific mocked tests: SSLCOMMERZ hosted checkout, direct bKash Tokenized Checkout v1.2.0-beta without-agreement (mode 0011), PayStation hosted aggregation, shurjoPay hosted checkout, PortPos v2 hosted invoices and aamarPay JSON checkout/Search Transaction.
- Six-provider broker CI passed in [run #935](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49216850933). The exact-source validation and r90/r82/r63 SDK package build passed in [run #2410](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49236176427). No provider merchant credentials have been provisioned and no genuine merchant sandbox end-to-end transaction has been completed; a configured capability is not proof of approval, payment or settlement.
- Direct Nagad remains unimplemented pending provider-issued merchant specifications. Rocket Bill Pay now has a source-level contract-mapped adapter and TrxID workflow, but it is not DBBL-certified: official endpoint/field/status/bill-number details and a genuine merchant sandbox run remain required. The separate merchant-present Rocket Mobile Pay product is not automated. Wallet channels displayed by an aggregator are account-specific aggregator routes, not direct MFS integrations. Bangla QR automation requires an acquiring bank/PSP/PSO merchant contract and authenticated transaction confirmation.
- PortPos and aamarPay verify orders through authenticated server-side lookup bound to the stored transaction reference, amount and BDT currency; callback/return messages are triggers only. PayStation, shurjoPay, PortPos and aamarPay refunds remain manual because their reviewed interfaces do not establish a complete final-refund confirmation lifecycle for OpenLink.
- A separate manual bKash/Nagad/Rocket flow allows a customer to submit a transaction reference, payer phone and plan. It stays pending until an authorized operator independently checks the merchant-side transaction and records explicit approval; a reference or screenshot is not proof of settlement. Voucher issuance is bound to the request ID to make approval retries idempotent.
- Merchant onboarding, identity checks, business contracts and provider credentials must be handled by an authorized adult/business representative. Never store merchant secrets in the repository, issues, chat or CI.


## 7. Administrator live-client count

Tracking: [GitHub issue #5](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5).

**Status: source implementation added; CI/MIR3 verification pending.** Candidate r24 now calls `ndsctl json` once per authenticated dashboard request and counts only OpenNDS clients whose state is `Authenticated`. This includes voucher, Trial and Provider Pass sessions; preauthenticated and trusted MAC records are not counted. The helper validates JSON size, MAC keys and matching client MACs, and the existing dashboard displays an unavailable marker if the OpenNDS query fails. No permanent polling daemon is used. Tracking remains in [issue #5](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5) until candidate CI and router checks pass.

## 8. Target architecture coverage

**Status: limited to the documented baseline.**

The current backend Makefile explicitly builds MIPSLE soft-float. Other architectures must not be advertised as supported until their own SDK package build, metadata inspection, installation, upgrade, and router runtime tests pass.
