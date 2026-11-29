# Known issues and diagnostic status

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

**Status: candidate implementation added; CI and router validation pending.**

The candidate adds configurable rolling intervals of 1–10,000 minutes, hours, days, weeks, months, or years. Legacy once/daily/monthly/yearly policies remain supported with their prior router-local calendar semantics. Custom intervals are anchored to the last successful claim; month/year arithmetic clamps dates such as January 31 to the final day of the target month. Candidate r20 implements a separate combined upload+download data allowance for each successful Provider Pass renewal cycle. Both access-method quota counters are enforced in nftables without polling; exhaustion blocks further packets but is not itself an OpenNDS deauthentication signal.

## 5. Bangla Business theme

**Status: implemented on the release-candidate branch; router/browser verification pending.**

The candidate includes a fifth selectable theme with editable business name, tagline, address, opening hours, and a bounded service list (one service per line). Business strings and list entries are HTML-escaped, and list rendering is bounded to 24 entries. The theme reuses the existing OpenNDS FAS voucher, Free Trial, and Provider Pass handlers. It has backend rendering tests, but still requires browser/layout validation on the reference router.

## 6. Verified MFS payments and voucher issuance

Tracking: [GitHub issue #4](https://github.com/arafatrahmanzami/luci-app-openlink/issues/4).

**Status: not implemented.** The portal currently displays manual bKash/Nagad/Rocket payment details only. Automatic payment initiation, trusted server-side callback verification, idempotent transaction reconciliation, and voucher issuance after verified payment require authorized merchant/aggregator API access and sandbox credentials.

## 7. Administrator live-client count

Tracking: [GitHub issue #5](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5).

**Status: source implementation added; CI/MIR3 verification pending.** Candidate r24 now calls `ndsctl json` once per authenticated dashboard request and counts only OpenNDS clients whose state is `Authenticated`. This includes voucher, Trial and Provider Pass sessions; preauthenticated and trusted MAC records are not counted. The helper validates JSON size, MAC keys and matching client MACs, and the existing dashboard displays an unavailable marker if the OpenNDS query fails. No permanent polling daemon is used. Tracking remains in [issue #5](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5) until candidate CI and router checks pass.

## 8. Target architecture coverage

**Status: limited to the documented baseline.**

The current backend Makefile explicitly builds MIPSLE soft-float. Other architectures must not be advertised as supported until their own SDK package build, metadata inspection, installation, upgrade, and router runtime tests pass.
