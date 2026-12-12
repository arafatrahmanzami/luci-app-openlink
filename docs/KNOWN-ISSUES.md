# Known issues and diagnostic status

## Current candidate checkpoint — 2026-12-13

The current candidate recipes target backend r78, LuCI r78 and meta r59. The latest package-source commit is `7fac0c5a1d8faad6b715da2fdac849948c47946c`; the current branch differs from it only in six documentation files. Source validation passed on prior source-equivalent head `d05357382f042c5a250e40541e4b8fdc13ab5d7f` in run [#2218](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49039679335), with hosted broker checks in [#782](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49039679346). The newest documentation commits triggered runs #2219–#2222 and broker runs #783/#784; their final statuses must be checked before treating the current documentation head as green. The X-WRT SDK package build [#2210](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49036873950) completed successfully and uploaded the aligned r78/r78/r59 artifact [#16644237407](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49036873950/artifacts/16644237407). The artifact was downloaded locally; outer ZIP/inner tar digests and every top-level SHA256SUMS entry passed. Public CI signing is disabled.

The new SMS/Google/Facebook provider proofs, guest-consented weak DHCP/browser signals, fail-closed Risk-based Hybrid behavior, admin identity review queue, privacy withdrawal and OAuth walled-garden gate are implemented and pass source/broker tests. Live provider credentials, callback registration and merchant/provider sandbox acceptance remain outstanding. All additional factors remain off by default.

No candidate APK has been installed. CI artifacts remain unsigned and not firmware-certified; exact trusted-key signing, offline solver/rollback, kernel-module compatibility, resource and MIR3 acceptance gates remain open.

### Still open — requires evidence or implementation

- Free Trial Save latency/prolonged CPU and session expiry/re-prompt behavior require timestamped MIR3 measurements.
- Duplicate firewall/UCI/nftables entries and guest-zone isolation require comparison of the exact UCI sections with active fw4/nftables state.
- The current source stages broad OpenLink zone ACCEPT policies and router-access rules; least-privilege guest reachability must be measured with OpenNDS 11.2 active.
- Optional separate management-only HTTPS is implemented but disabled by default. Certificate provisioning/trust lifecycle, narrow firewall reachability and MIR3 runtime behavior remain unaccepted.
- Current per-voucher combined data allowance is an nftables lifetime cap. It blocks forwarding at exhaustion but does not itself guarantee OpenNDS deauthentication or a portal re-prompt.
- Per-voucher authenticated idle-timeout policy is implemented in OpenLink and uses openNDS's optional final auth argument. Upstream [issue #778](https://github.com/openNDS/openNDS/issues/778) is completed on openNDS 12.0.0beta; live MIR3 openNDS 11.2.0-r1 ignores that argument, so only the global idle timeout is effective there.
- Recurring daily/monthly directional quotas are implemented in candidate source and included in the r52/r58/r37 experimental APKs, but they are not MIR3-accepted. Upstream [issue #779](https://github.com/openNDS/openNDS/issues/779) remains open; OpenLink uses a durable ledger plus OpenNDS per-session directional quotas. Source tests and X-WRT package inspection passed in run 47801810891; they cover period/direction reservation and authoritative full-client-list startup recovery. Remaining evidence includes signing/solver, period-boundary and actual restart/captive re-prompt tests on the router.
- Payment source includes SSLCOMMERZ hosted checkout and direct bKash adapters with mocked tests, but no genuine merchant sandbox acceptance; the broker is not deployed with merchant credentials. Direct Nagad/Rocket adapters are not implemented.
- Mobile captive-assistant/theme testing, portal hostname DNS checks and dashboard comparison with `ndsctl json` remain device/browser acceptance tasks.
- Current r78/r78/r59 APKs have been built and inspected in CI and their exact archive/package hashes are recorded in `docs/COMPATIBILITY.md`. They remain unsigned experimental outputs. Exact trusted-key verification, offline solver/rollback simulation, peak storage and runtime RSS remain gates.

PR #1 stays draft/open/unmerged, `main` remains unchanged, and the live MIR3 remains untouched. Preserve all backups and rollback archives.

See [current implementation status](IMPLEMENTATION-STATUS-2026-12-07.md), [release checklist](RELEASE_CHECKLIST.md), [MIR3 recovery runbook](MIR3-UPGRADE-RECOVERY.md), and [quota architecture](QUOTA-ARCHITECTURE.md).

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

**Status: open — no valid audio asset is available in the current source baseline.**

The theme markup exists, but the repository's music.mp3 was checked and contains placeholder text, not playable MP3 audio. Do not package or advertise it as music. A valid, licensed audio file must be supplied and verified before audio playback can be called functional.

## 4. Provider Contact Pass renewal and data allowance

**Status: implementation is present in the candidate source; current source validation passed, while MIR3 runtime validation remains pending.**

The candidate retains configurable rolling intervals of 1–10,000 minutes, hours, days, weeks, months, or years. Legacy once/daily/monthly/yearly policies retain their prior router-local calendar semantics. Custom intervals are anchored to the last successful claim; month/year arithmetic clamps month-end dates. Provider Pass claim/renewal history is also recorded in a privacy-minimized append-only JSONL file. The combined upload+download data allowance is enforced by nftables without polling; exhaustion blocks further packets but is not itself an OpenNDS deauthentication signal.

## 5. Bangla Business theme

**Status: implemented on the release-candidate branch; router/browser verification pending.**

The candidate includes a fifth selectable theme with editable business name, tagline, address, opening hours, and a bounded service list (one service per line). Business strings and list entries are HTML-escaped, and list rendering is bounded to 24 entries. The theme reuses the existing OpenNDS FAS voucher, Free Trial, and Provider Pass handlers. It has backend rendering tests, but still requires browser/layout validation on the reference router.

## 6. Verified MFS payments and voucher issuance

Tracking: [GitHub issue #4](https://github.com/arafatrahmanzami/luci-app-openlink/issues/4).

**Status: source adapters and order/fulfilment foundation implemented; genuine provider acceptance and deployment remain incomplete.**

- SSLCOMMERZ hosted-checkout and direct bKash v1.2.0-beta Tokenized Checkout without-agreement (mode 0011) adapters are present in candidate source with automated/mock tests.
- The broker is not deployed with merchant credentials. Neither adapter has completed a genuine merchant sandbox end-to-end transaction. The broker's provider capability status indicates configuration only; it is not proof of merchant approval, transaction success or settlement.
- Direct Nagad and direct Rocket adapters are not implemented or selectable. The exact merchant-issued API specification, sandbox access, authoritative status/reversal semantics and provider approval are prerequisites. Nagad/Rocket may appear inside SSLCOMMERZ hosted checkout only if the specific merchant account has those channels enabled and each channel passes its own sandbox acceptance. The returned `card_type` is audit metadata, not payment proof. Bangla QR is an EMV Merchant-Presented QR scheme, not itself a public merchant API; automatic issuance needs the acquiring bank/PSP/PSO's merchant-specific transaction-confirmation contract.
- Source order handling requires provider-authoritative status verification before voucher issuance and supports idempotency/reconciliation paths. That source functionality is not a live payment integration until the hosted broker, callbacks, secrets, and merchant acceptance tests are in place.
- Merchant onboarding, identity checks and provider secrets must be handled by an authorized adult/business representative. Do not store credentials in the repository, issues, chat or CI.


## 7. Administrator live-client count

Tracking: [GitHub issue #5](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5).

**Status: source implementation added; CI/MIR3 verification pending.** Candidate r24 now calls `ndsctl json` once per authenticated dashboard request and counts only OpenNDS clients whose state is `Authenticated`. This includes voucher, Trial and Provider Pass sessions; preauthenticated and trusted MAC records are not counted. The helper validates JSON size, MAC keys and matching client MACs, and the existing dashboard displays an unavailable marker if the OpenNDS query fails. No permanent polling daemon is used. Tracking remains in [issue #5](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5) until candidate CI and router checks pass.

## 8. Target architecture coverage

**Status: limited to the documented baseline.**

The current backend Makefile explicitly builds MIPSLE soft-float. Other architectures must not be advertised as supported until their own SDK package build, metadata inspection, installation, upgrade, and router runtime tests pass.
