# Daily and monthly quota architecture decision record

## Status

**Proposed architecture only — not implemented.** No daily/monthly customer quota fields or UI controls are shipped. This document records the requirements and platform semantics that must be proven before implementation.

Candidate branch: `release-candidate/mipsle-20261129`. Keep PR #1 draft/open/unmerged, `main` untouched, and the live MIR3 router unchanged.

## Existing enforcement model

The current runtime owns one nftables table: `inet openlink_quota`. It has:

- one map, `client_quota`, mapping an active IPv4 client to one named quota object;
- one `clients` set used by terminal drop rules;
- one named quota per voucher or Free Trial/Provider Pass claim;
- one forward-chain rule in each direction that applies the mapped quota and accepts while that quota is not exhausted;
- terminal drop rules for clients in the set once the quota expression no longer accepts.

Upload and download traffic use the same counter for the current per-voucher/access-claim cumulative allowance. The kernel counter is ephemeral: it is not automatically durable across router reboot. At session finalization, the backend reads the counter and persists usage to the corresponding JSON record.

Because the current map returns only one quota name for a client IP, merely adding daily/monthly fields would not enforce them alongside the existing lifetime quota. A stored setting is not an enforcement mechanism.

## Confirmed upstream platform semantics

The following are documented upstream behaviors, not yet a validation of OpenLink's proposed combined rules on the exact MIR3 firmware:

- nftables named quota objects can be referenced by rules and maps (as map values), can be listed with their current byte count, and can be reset in place. The documented reset operation returns the current byte count and resets the object to its initial value. See the [nftables quota documentation](https://wiki.nftables.org/wiki-nftables/index.php/Quotas) and [netfilter nftables manual](https://www.netfilter.org/projects/nftables/manpage.html).
- OpenNDS 11.2 BinAuth is invoked after authentication/deauthentication, idle timeout, session timeout, and OpenNDS upload/download quota exhaustion. The corresponding reasons include `idle_deauth`, `timeout_deauth`, `upquota_deauth`, `downquota_deauth`, `ndsctl_auth`, and `ndsctl_deauth`. These callbacks report OpenNDS events; they do not constitute a notification that an independent nftables named quota has reached its threshold. See the [OpenNDS BinAuth documentation](https://opennds.readthedocs.io/en/stable/binauth.html).
- OpenNDS documents `authidletimeout` as a global authenticated idle timeout. Its `preemptivemac` per-client parameter list includes `sessiontimeout`, `uploadrate`, `downloadrate`, `uploadquota`, `downloadquota`, and `custom`, but does not document a per-client idle-timeout override. See [OpenNDS client timeout documentation](https://opennds.readthedocs.io/en/latest/config_clients.html).

These semantics support further design work but do not prove that multiple mapped quota expressions can be combined safely in one OpenLink forward rule on the target kernel/parser.

## Required behavior

For a voucher with lifetime, daily and monthly limits, all active limits must apply simultaneously to every packet. A packet may pass only while every configured dimension has remaining allowance. A session must never fall through an unlimited path because one map/counter is missing.

Daily and monthly limits are per voucher, not per individual device. Multiple concurrent sessions using the same reusable voucher must consume shared period counters. Device addresses can change; quota ownership must follow the durable voucher/session binding, not historical IP addresses.

Calendar boundaries must use an explicit configured router timezone. Daily reset is at the defined local-day boundary; monthly reset is at the defined local-calendar boundary. Month-end, leap-year, daylight-saving transitions where relevant, router clock changes, timezone changes, missed maintenance windows, and a router being offline across a boundary require deterministic behavior. A rolling 24-hour/30-day interpretation must not be silently substituted for calendar resets.

## Proposed enforcement shape

The design target is three independent named counters per voucher where policy is enabled:

- lifetime counter, preserved across period changes;
- daily counter, shared by all active sessions for that voucher during the current local calendar day;
- monthly counter, shared by all active sessions for that voucher during the current local calendar month.

A plausible layout is separate lifetime/daily/monthly IP-to-quota maps, with one allow rule whose quota expressions form a logical conjunction. Disabled dimensions must be handled explicitly; they must not be omitted in a way that allows an active dimension's missing map to fall through to an unconditional accept. The implementation must decide and test whether a shared practically-unlimited quota object or dimension-specific rule branches are safe for disabled dimensions.

The exact expression order, map lookup behavior, packet accounting direction, missing-map behavior, rule priorities, terminal drops, and atomic update semantics must be tested with the exact firmware-matched nftables parser and kernel. The existing target is expected to use nftables 1.1.7-r1, but a host parser or generic documentation is not sufficient evidence.

Do not emulate multiple limits with independent terminal accept rules. An early accept can bypass a later quota rule. The acceptance decision must be one logical conjunction of every active dimension, with a terminal drop path for an active client whose required mapping/counter is absent or exhausted.

## Reset and crash-recovery protocol

A period reset cannot blindly delete/recreate a kernel quota: a reset racing an active session could grant extra data, lose a final usage delta, or reset a lifetime counter. Named quota reset is preferable to delete/recreate only after the exact target parser has validated the command and its returned counter semantics.

The candidate reset protocol is:

1. **Persist reset intent first.** Durably record the old period ID, target period ID, configured timezone identifier, and a `reset_pending` marker for each affected voucher. New limited-voucher authorizations must fail closed while that marker exists.
2. **Gate affected sessions.** Resolve every durable OpenNDS token and deauthenticate all active sessions for the voucher. Require positive deauthentication confirmation and confirm the old IP-to-quota mappings are removed or otherwise unusable. If lookup, deauthentication, or mapping cleanup is ambiguous, do not reset the counter.
3. **Checkpoint the old period.** With sessions gated, read the old named quota and persist the final observed usage against the old period ID. If the object is missing, mismatched, or usage cannot be accounted for, mark the affected period exhausted and stop.
4. **Reset the named period object.** Issue the target nftables `reset quota` operation only after the old usage checkpoint is durable. Verify the returned count against the checkpoint and inspect the new counter value. The lifetime quota is never reset.
5. **Commit the new period.** Persist the new period ID and a cleared `reset_pending` marker only after the new quota object and map state have been verified. Clients remain deauthenticated and must pass through normal voucher authorization again.
6. **Recover idempotently after interruption.** If startup finds `reset_pending`, it must keep new limited-voucher authorization blocked, re-check OpenNDS sessions and mapping ownership, and reconcile the old checkpoint and target counter. A reset that may have occurred but cannot be proven must fail closed; it must not restore a fresh allowance based on guesswork.

The ordering is deliberate. A crash after the durable checkpoint but before the kernel reset can safely retry the reset while authorization remains blocked. A crash after the kernel reset but before the new period commit can be reconciled only from the durable intent/checkpoint and verified kernel state; ambiguous state remains exhausted. There must be no path that resets the lifetime counter or grants a second daily/monthly allowance after restart.

## Boundary scheduling and clock behavior

Use a single one-shot boundary timer inside the existing backend process, not a permanent accounting daemon or a tight polling loop. At startup and each timer firing, recompute the target calendar period from the configured timezone, process all overdue periods as one fail-closed transition, and schedule the next boundary. If the wall clock moves backward, the timezone changes unexpectedly, or the target period ID is earlier than the durable period ID, block affected authorizations until the clock/policy is reconciled. If the router is offline across one or more boundaries, never infer that a fresh period is safe merely from the current date; run the same pending-reset protocol first.

Timer scheduling does not replace restart recovery. The reset intent and period IDs must be durable so a backend or router restart cannot skip a boundary.

## Exhaustion and OpenNDS re-prompt are separate

An nftables quota can stop forwarding packets after a threshold. That alone does not prove OpenNDS has deauthenticated the client or that the captive-portal detection flow will show the login page again. OpenNDS BinAuth events are triggered by OpenNDS's own lifecycle and quota enforcement; they are not a direct callback from OpenLink's independent nftables quota object.

Before this feature can be called complete, a separate event-driven mechanism must be proven that links a combined-quota exhaustion event to the exact OpenNDS session token, confirms deauthentication, finalizes the durable binding, and makes the client receive the portal again. Avoid introducing a high-frequency `ndsctl`/nft polling loop or a heavyweight daemon on the MIR3. If no acceptable event bridge is proven, keep the UI control hidden and report packet blocking and portal re-prompt as separate capabilities.

## Required regression and hardware tests

Before exposing settings in LuCI or enabling this feature by default, tests must cover:

- multiple concurrent devices sharing the same voucher-wide lifetime/day/month counters;
- voucher limit combinations: lifetime only, daily only, monthly only, all three, and each disabled dimension;
- simultaneous upload and download counting;
- session IP/address changes without resetting any counter;
- missing map/counter, duplicate mapping, wrong period ID, timezone mismatch and corrupted durable checkpoint fail closed;
- resets at local midnight and month boundary, month-end, leap day, timezone change, clock rollback/forward and missed boundary;
- reset interrupted before intent persistence, after intent, after deauthentication, after checkpoint persistence, after kernel reset, and before new-period commit;
- backend/OpenNDS restart and simulated power loss with active clients, including OpenNDS auth-restore behavior;
- confirmed OpenNDS deauthentication and actual portal re-prompt after a period cap;
- bounded CPU, memory, flash writes and startup recovery on the 128 MiB MIR3.

Current quota exhaustion blocks packets but does not itself guarantee OpenNDS deauthentication or portal re-prompt. Those are separate acceptance criteria; do not report the feature complete merely because nft drops traffic.

## Release gate

Do not add customer-facing daily/monthly controls until:

1. the multi-map, multi-quota allow/drop transaction is accepted by the firmware-matched nft parser and kernel;
2. reset and restart recovery are tested across every interruption point;
3. timezone and calendar-boundary behavior has deterministic tests;
4. the exhaustion-to-deauthentication event bridge works without an expensive polling loop;
5. the real MIR3 confirms the portal re-prompt, concurrency, resource and reboot behavior.

Until then, lifetime/access quotas remain the only implemented caps.