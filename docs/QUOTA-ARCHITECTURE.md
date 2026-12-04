# Daily and monthly quota architecture decision record

## Status

**Proposed architecture only — not implemented.** No daily/monthly customer quota fields or UI controls are shipped. This document records requirements that must be satisfied before implementation.

## Existing enforcement model

The current runtime owns one nftables table: inet openlink_quota. It has:
- one map, client_quota, mapping an active IPv4 client to one named quota object;
- one clients set used by terminal drop rules;
- one named quota per voucher or Free Trial/Provider Pass claim;
- one forward-chain rule in each direction that applies the mapped quota and accepts while that quota is not exhausted;
- terminal drop rules for clients in the set once the quota expression no longer accepts.

Upload and download traffic use the same counter for the current per-voucher/access-claim cumulative allowance. The kernel counter is ephemeral: it is not automatically durable across router reboot. At session finalization, the backend reads the counter and persists usage to the corresponding JSON record.

Because the current map returns only one quota name for a client IP, merely adding daily or monthly fields would not enforce them alongside the existing lifetime quota. A stored setting is not an enforcement mechanism.

## Required behavior

For a voucher with lifetime, daily and monthly limits, all active limits must apply simultaneously to every packet. A packet may pass only while every configured dimension has remaining allowance. A session must never fall through an unlimited path because one map/counter is missing.

Daily and monthly limits are per voucher, not per individual device. Multiple concurrent sessions using the same reusable voucher must consume shared period counters. Device addresses can change; quota ownership must follow the durable voucher/session binding, not historical IP addresses.

Calendar boundaries must use an explicit configured router timezone. Daily reset is at the defined local-day boundary; monthly reset is at the defined local-calendar boundary. Month-end, leap-year, daylight-saving transitions where relevant, router clock changes and missed maintenance windows require deterministic tests. A rolling 24-hour/30-day interpretation must not be silently substituted for calendar resets.

## Proposed enforcement shape

The design target is three independent named counters per voucher where policy is enabled:
- lifetime counter, preserved across period changes;
- daily counter, created for the current local calendar day and shared by concurrent sessions for that voucher;
- monthly counter, created for the current local calendar month and shared by concurrent sessions for that voucher.

The runtime needs a way to associate one IP with multiple quota identities. A plausible direction is separate lifetime/daily/monthly IP-to-quota maps and one forward rule that requires all configured quota expressions to remain under their limits before accepting traffic. Exact nft syntax, expression evaluation order, set/drop behavior and disabled-dimension semantics must be proven against the firmware nftables 1.1.7-r1 build; this is a design target, not a verified nftables script.

Do not emulate multiple limits with independent terminal accept rules. The existing first matching quota rule accepts traffic, so a later quota rule could be bypassed. The acceptance rule must be one logical conjunction of all applicable dimensions, with a terminal drop path for any active client whose required mapping/counter is absent or exhausted.

## Reset and durability strategy

A period reset cannot blindly delete/recreate a kernel quota: a reset racing an active session could grant extra data, lose a final usage delta, or reset a lifetime counter.

Before implementation, select and test a reset/recovery mechanism with these properties:

1. Every active voucher has a durable period identifier and last verified usage checkpoint for each enabled period.
2. At a period boundary, affected sessions are deauthenticated or otherwise gated before their period counter is replaced; OpenNDS portal re-prompt behavior must be verified.
3. The backend snapshots the old kernel counter and persists its final usage before the old period object is removed.
4. The new period object starts at zero only after the new period ID is durably committed and the old object's usage is accounted for.
5. A missed boundary, clock rollback, write failure, missing object, counter-limit mismatch or interrupted reset fails closed. It must not silently grant a fresh allowance.
6. On restart, current period IDs and durable checkpoints are reconciled before clients are authorized. If exact usage since the last durable checkpoint cannot be recovered, the safe behavior is to mark the affected period exhausted pending reconciliation, not restore a full allowance.

A low-overhead implementation should use a one-shot boundary event or scheduled reconciliation, not a tight polling loop. It must be safe to retry and idempotent after partial failure. It must not introduce a permanently running accounting daemon. It must bound persistent writes and demonstrate that the checkpoint interval does not create an unacceptable allowance after an abrupt power loss.

## Required regression and hardware tests

Before exposing settings in LuCI or enabling this feature by default, tests must cover:
- multiple concurrent devices sharing the same voucher-wide lifetime/day/month counters;
- voucher limit combinations: lifetime only, daily only, monthly only, all three, and each disabled dimension;
- simultaneous upload and download counting;
- session IP/address changes without resetting any counter;
- missing map/counter, duplicate mapping, wrong period ID and corrupted durable checkpoint fail closed;
- resets at local midnight and month boundary, month-end, leap day, time-zone change, clock rollback/forward and missed boundary;
- reset interrupted before snapshot, after snapshot, after durable period-ID update and after object creation;
- backend/OpenNDS restart and simulated power loss with active clients;
- confirmed OpenNDS deauthentication and actual portal re-prompt after a period cap;
- bounded CPU, memory, flash writes and startup recovery on the 128 MiB MIR3.

Current quota exhaustion blocks packets but does not itself guarantee OpenNDS deauthentication or portal re-prompt. Those are separate acceptance criteria; do not report the feature complete merely because nft drops traffic.

## Release gate

Do not add customer-facing daily/monthly controls until the multi-map enforcement transaction is accepted by the firmware-matched nft parser, unit/integration tests cover recovery and calendar boundaries, and MIR3 runtime tests prove the deauthentication/re-prompt flow. Until then, lifetime/access quotas remain the only implemented caps.
