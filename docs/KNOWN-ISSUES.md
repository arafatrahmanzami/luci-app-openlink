# Known issues and diagnostic status

## Current candidate checkpoint — 2026-12-04

Current candidate base commit `75897cb2a9b92a2ab37fb61d0da3568b7622fbe7` passed source validation run `47469937612` and APK build run `47469937562`; artifact `15912355021` contains unsigned r35/r41/r18. The r36/r42/r19 baseline passed source Go formatting/tests/vet and source checks in run `47478942462`; matching APK build `47478942461` is still in progress. The failed-payment acknowledgement follow-up advances the candidate to backend r37, LuCI r43 and meta r20 and requires fresh CI. Public packages remain unsigned; no router installation or runtime certification has been performed.

- Free Trial Save latency/prolonged CPU and duration/re-prompt behavior remain open pending timestamped MIR3 measurements.
- Duplicate firewall/UCI/nftables entries remain open pending comparison of UCI sections with active fw4/nftables state.
- Current source stages broad OpenLink zone ACCEPT policies and a router-access rule; guest reachability to LuCI/SSH/HTTP/HTTPS must be measured with OpenNDS v11.2 rules active before least-privilege redesign.
- The optional separate management-only HTTPS listener is implemented but disabled by default; LuCI General Settings exposes the local bind/certificate/key paths. When enabled or requested with invalid configuration, HTTP admin routes remain blocked while FAS/portal HTTP continues. Certificate provisioning/trust lifecycle and MIR3 runtime behavior still require acceptance; when the listener is disabled, the existing HTTP management exposure remains.
- Portal hostname and provider Copy controls are implemented in source, but require DNS/mobile-captive-assistant and real-browser validation.
- Data quota exhaustion blocks traffic but does not guarantee immediate OpenNDS deauthentication or a portal re-prompt.
- The order layer now snapshots voucher terms and implements idempotent voucher fulfilment after provider-authoritative verification plus refund/reversal revocation after confirmed OpenNDS deauthentication. No adapter is registered, no credentials or public HTTPS callback listener are configured, and no customer checkout/plan catalogue exists; these are not live online payments.
- The next r33/r39/r16 source/package set is awaiting fresh CI and has no trusted release signature. The r32/r38/r15 artifact is only an earlier unsigned baseline. The separate credential.key backup, fresh inventory, trust checks and solver simulations remain open.

See docs/IMPLEMENTATION-STATUS-2026-12-04.md, docs/RELEASE_CHECKLIST.md and docs/QUOTA-ARCHITECTURE.md for the current source/CI state and exact remaining gates. The historical issue notes below remain source-level analysis and must not be interpreted as completed runtime validation.

This file distinguishes confirmed source behavior from router reports that still require runtime evidence. A passing Go test suite does not mark these items resolved.

## 1. Free Internet Trial: slow save, CPU load, and session expiry

Tracking: [GitHub issue #2](https://github.com/arafatrahmanzami/luci-app-openlink/issues/2).

**Status: open — requires router-side measurements.**

### What the current source establishes

- Free Trial settings (enable, duration, upload/download rates, and optional free_trial_data_limit) are policy-only changes in the LuCI transaction code.
- A policy-only Save does not stage network, DHCP, firewall, wireless, or OpenNDS changes. The transaction code returns before applying those secondary changes, and the LuCI hook confirms the UCI transaction without restarting network services.
- The Free Trial HTTP handler calls ndsctl auth after validating the short-lived FAS session and current OpenNDS client. On an unsuccessful authorization response it tries at most three times, with two one-second retry pauses. Those pauses alone cannot explain a multi-minute Save operation. A slow or blocked ndsctl command, router-side process contention, or an unrelated service loop still needs to be measured.
- The backend stores a hashed browser-profile identifier in /data/free_trials.json. It is not a hardware identity. The one-time claim record is not a per-session expiry timer; OpenNDS is responsible for ending the authorized session at the configured duration.
- Candidate r20 adds an optional combined upload+download data allowance in decimal MB for each one-time browser identity. One nftables quota counter is mapped to the client's OpenNDS-verified IP; no periodic accounting daemon is used.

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

The transaction code removes duplicate zones, forwarding entries, and portal rules matching the OpenLink identifiers before creating the canonical named sections. This does not prove that the router has no duplicate entries originating from a previous package, a separate OpenNDS include, or another firewall configuration.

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

**Status: foundation only; live payment processing is not implemented.** Manual bKash/Nagad/Rocket details remain display-only. Automatic payment initiation, provider-specific verification, authoritative status reconciliation, customer checkout, a server-owned plan catalogue and voucher issuance after verified payment require an agreed plan catalogue and authorized merchant/aggregator sandbox credentials.

## 7. Administrator live-client count

Tracking: [GitHub issue #5](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5).

**Status: source implementation added; CI/MIR3 verification pending.** Candidate r24 now calls `ndsctl json` once per authenticated dashboard request and counts only OpenNDS clients whose state is `Authenticated`. This includes voucher, Trial and Provider Pass sessions; preauthenticated and trusted MAC records are not counted. The helper validates JSON size, MAC keys and matching client MACs, and the existing dashboard displays an unavailable marker if the OpenNDS query fails. No permanent polling daemon is used. Tracking remains in [issue #5](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5) until candidate CI and router checks pass.

## 8. Target architecture coverage

**Status: limited to the documented baseline.**

The current backend Makefile explicitly builds MIPSLE soft-float. Other architectures must not be advertised as supported until their own SDK package build, metadata inspection, installation, upgrade, and router runtime tests pass.
