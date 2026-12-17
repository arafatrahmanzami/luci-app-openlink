# Daily and monthly quota architecture decision record

## Status

**Implemented and source-validated; current backend r79 package rebuild pending; not hardware-accepted.** The candidate contains daily/monthly directional voucher fields, LuCI create/edit/batch controls, a durable voucher-wide ledger, per-session OpenNDS quota reservations, BinAuth settlement, calendar boundary handling and startup recovery. The previous r78/r78/r59 bundle is historical and predates the portal privacy-withdrawal fix. SDK run #2230 passed download/target checks and is preparing pinned feed/host tools; the current three-package build is not complete. Limits remain zero/disabled by default; this feature is not installed or runtime-verified on the live MIR3.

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

The following upstream behaviors are now confirmed:

- OpenNDS 11.2 BinAuth is invoked for session authentication/deauthentication, idle/session timeout and directional upload/download quota exhaustion. For deauthentication methods, the default BinAuth receives client MAC, bytes incoming, bytes outgoing, session start/end, client token and custom string. `upquota_deauth` and `downquota_deauth` are the OpenNDS 11.2 directional quota reasons. See the [OpenNDS 11.2 BinAuth documentation](https://github.com/openNDS/openNDS/blob/v11.2.0/docs/source/binauth.rst).
- OpenNDS `ndsctl auth` supports per-session upload/download quota values, and its default BinAuth forwards the configured session limits. This provides an existing enforcement mechanism for a remaining directional allowance; it does not implement calendar accounting for OpenLink. See the [OpenNDS 11.2 BinAuth documentation](https://github.com/openNDS/openNDS/blob/v11.2.0/docs/source/binauth.rst) and [ndsctl documentation](https://github.com/openNDS/openNDS/blob/v11.2.0/docs/source/ndsctl.rst).
- [openNDS issue #778](https://github.com/openNDS/openNDS/issues/778) was implemented by commit `b70fdc9` after v11.2.0 and is present in `12.0.0beta`. The last supplied MIR3 inventory reports `opennds 11.2.0-r1`; exact X-WRT backport status is unknown. Check the installed binary or exact vendor source before relying on the per-client idle-timeout option; the global timeout remains the fallback.
- [openNDS issue #779](https://github.com/openNDS/openNDS/issues/779) remains open. The maintainer has said native recurring daily/monthly accounting is not planned because persistent usage, calendar/timezone resets and blocked-until-renewal state are FAS/BinAuth accounting responsibilities. The recommendation is to maintain the ledger in FAS/BinAuth and pass each session's remaining directional allowance to openNDS. OpenNDS enforces the session quota and reports its final transferred volume at deauthentication.

These documented interfaces provide a better design direction than adding daily/monthly nftables maps. They do not by themselves prove correct OpenLink accounting, concurrency handling or captive re-prompt on the MIR3.

## Required behavior

For a voucher with lifetime, daily and monthly limits, all active limits must apply simultaneously to every packet. A packet may pass only while every configured dimension has remaining allowance. A session must never fall through an unlimited path because one map/counter is missing.

Daily and monthly limits are per voucher, not per individual device. Multiple concurrent sessions using the same reusable voucher must consume shared period counters. Device addresses can change; quota ownership must follow the durable voucher/session binding, not historical IP addresses.

Calendar boundaries must use an explicit configured router timezone. Daily reset is at the defined local-day boundary; monthly reset is at the defined local-calendar boundary. Month-end, leap-year, daylight-saving transitions where relevant, router clock changes, timezone changes, missed maintenance windows, and a router being offline across a boundary require deterministic behavior. A rolling 24-hour/30-day interpretation must not be silently substituted for calendar resets.

## Implemented enforcement shape — OpenLink ledger plus OpenNDS session quotas

The proposed implementation should retain the existing combined lifetime nftables quota and use OpenNDS's existing per-session directional quotas for recurring limits. Do not add multiple recurring nftables maps unless later hardware evidence shows that OpenNDS's session quotas cannot meet the requirement.

For each voucher:

- Keep the current lifetime cap as one combined upload+download nftables quota. It is independent of calendar periods and must never be reset by a daily/monthly rollover.
- Store daily and monthly upload and download limits separately in the voucher policy. Store usage by explicit local calendar period IDs, not by rolling 24-hour/30-day windows.
- Before authorizing a session, calculate remaining daily and monthly upload and download allowances. For each direction, the grant is the smallest positive remaining allowance across enabled periods; no enabled period means inherit the existing OpenNDS quota/default semantics.
- Pass the calculated remaining upload/download allowance to `ndsctl auth` using its existing per-session `uploadquota` and `downloadquota` arguments in **KiB**. The byte grant is rounded down to an enforceable KiB amount; the reservation records exactly the amount OpenNDS can enforce.
- OpenNDS 11.2 defines `bytes_incoming` as download and `bytes_outgoing` as upload; the BinAuth settlement uses that mapping. OpenNDS reports byte counters while `ndsctl auth` quota arguments are KiB. See [OpenNDS 11.2 `auth.c`](https://github.com/openNDS/openNDS/blob/v11.2.0/src/auth.c) and [`ndsctl_thread.c`](https://github.com/openNDS/openNDS/blob/v11.2.0/src/ndsctl_thread.c).
- The durable reservation stores four separate amounts: daily upload, daily download, monthly upload and monthly download. A direction enabled only in one period is not counted against the other period.
- At session end, the backend verifies the token hash, voucher ID, device hash, custom data and both final counters; it commits settlement idempotently before removing the reservation and voucher binding.
- OpenLink's direct `ndsctl auth` path passes its comma-free `ol1:` custom value raw. The parser also accepts base64 custom data used by FAS flows.
- Continue using the current nftables lifetime counter and deauthentication cleanup as a separate cumulative cap.

### Concurrent session reservations are mandatory

A reusable voucher may have multiple devices authenticated at once. It is unsafe to grant every session the entire remaining daily/monthly allowance. Authorization must atomically reserve a bounded amount for the exact session before `ndsctl auth` is invoked. Compute available allowance as configured limit minus settled usage minus outstanding reservations, independently for each direction and period. When a session ends, replace its reservation with the actual OpenNDS-reported session byte totals. Unused reserved allowance is released only after the exact session is confirmed deauthenticated and its usage has been settled.

Reservations are durable in `/data/voucher_period_quotas.json` (mode 0600) and keyed by a SHA-256 hash of the OpenNDS session token plus the voucher/device binding. Duplicate or delayed deauth callbacks are idempotent; a stale callback cannot settle against or clear a newer session. Ambiguous auth/deauth outcomes retain reservations and fail closed until reconciled. Ledger schema version 2 stores the four independent directional-period reservations; startup includes a fail-closed migration path for version 1 records.

### Period-boundary behavior

For strict calendar semantics, define what happens to already authenticated sessions at the daily/monthly boundary. The conservative initial policy is to deauthenticate affected sessions at the boundary through normal OpenNDS, settle their final counters, advance the period IDs, then allow reauthentication against the new allowance. This is an event-driven one-shot boundary operation, not a high-frequency traffic polling daemon. A later design may allow sessions to cross a boundary only if it can prove that the old session cannot consume the new period's allowance or permit carry-over contrary to policy.

The candidate implementation contains these recurring fields, reservations, settlement records and boundary actions. This is source-level implementation only: it still requires a fresh X-WRT APK build, signature/solver checks, resource measurement and controlled MIR3 acceptance before installation.

## Durable accounting and crash-recovery protocol

The ledger must survive backend/router restarts without restoring a full period allowance to an active or ambiguous session.

1. **Persist policy and period identity.** Store each voucher's enabled directional limits, explicit timezone identifier, daily/monthly period IDs and settled usage. Validate the timezone and reset semantics before enabling the policy.
2. **Reserve before authorization.** Under the shared transaction lock, compute remaining allowance for each direction and period, subtract all active reservations, persist a bounded session reservation, then invoke `ndsctl auth` with the matching directional session quotas.
3. **Resolve the auth result.** A successful affirmative response or authoritative lookup matching the exact session token confirms the session. A definitive rejection permits safe reservation release. An ambiguous result keeps the reservation and any lifetime quota mapping until deauthentication or state is proven.
4. **Settle on BinAuth deauthentication.** Validate the exact token, voucher binding, event reason and nonnegative byte totals. Persist usage atomically and idempotently; convert or release the matching reservations only after the session-end counters have been checkpointed.
5. **Handle lost/duplicate events.** Keep a bounded durable set of processed session identifiers or equivalent monotonic settlement records. A duplicate callback must not add the same bytes twice; a stale callback must not clear a newer binding.
6. **Recover after restart.** Reconcile each persisted reservation with authoritative OpenNDS client state and the existing BinAuth session-restore state. Restore the correct session limits only when identity and remaining allowance can be established. Missing/ambiguous state remains reserved/exhausted; never recreate a full period allowance by guessing.
7. **Rollover only after settlement.** At a calendar boundary, persist a rollover intent, deauthenticate or otherwise safely gate old-period sessions, settle final usage, advance the period ID and initialize the next period's usage. A crash at any intermediate point must leave new authorizations blocked for that voucher until the intent is reconciled.

The operation order must prevent duplicate accounting, concurrent over-granting, stale callbacks clearing newer sessions, and a reset racing an active session. The lifetime nftables quota remains separate and is never reset by daily/monthly processing.

## Boundary scheduling and clock behavior

Use a single one-shot boundary timer inside the existing backend process, not a permanent accounting daemon or a tight polling loop. At startup and each timer firing, recompute the target calendar period from the configured timezone, process all overdue periods as one fail-closed transition, and schedule the next boundary. If the wall clock moves backward, the timezone changes unexpectedly, or the target period ID is earlier than the durable period ID, block affected authorizations until the clock/policy is reconciled. If the router is offline across one or more boundaries, never infer that a fresh period is safe merely from the current date; run the same pending-reset protocol first.

Timer scheduling does not replace restart recovery. The reset intent and period IDs must be durable so a backend or router restart cannot skip a boundary.

## Exhaustion and OpenNDS re-prompt are separate

The enforcement path differs by quota type:

- The existing combined lifetime nftables quota can drop further forwarding packets when exhausted. That independent nftables drop does not itself prove OpenNDS has deauthenticated the client or that the portal re-prompt appears.
- The proposed daily/monthly directional quotas are OpenNDS per-session quotas. OpenNDS 11.2 documents directional quota deauthentication reasons `upquota_deauth` and `downquota_deauth`, and the BinAuth callback reports the session's transfer totals. OpenLink must use those events to settle usage and confirm cleanup.
- In both cases, actual browser behavior and captive re-prompt must be measured. Packet blocking, OpenNDS deauthentication, session finalization and client portal reauthentication are separate acceptance checks.

Do not introduce a high-frequency `ndsctl`/nft polling loop or heavyweight daemon on the MIR3. Use the existing session lifecycle callback and one-shot calendar boundary handling. If the event bridge or accounting is ambiguous, retain reservations and fail closed rather than grant new allowance.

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

Lifetime nftables exhaustion blocks forwarding independently. Daily/monthly directional exhaustion uses OpenNDS per-session quotas and BinAuth deauthentication. Actual browser captive re-prompt remains a separate hardware acceptance criterion; do not report customer-visible behavior complete merely because source tests pass.

## Release gate

Before enabling recurring quotas on a live MIR3, complete these remaining release gates:

1. [x] Build backend r52, LuCI r58 and meta r37 with the matching X-WRT SDK. Run 47801810891 and artifact 16053371362 passed metadata, dependency and archive checks;
2. sign the exact APKs with the firmware-trusted key and complete normal-trust offline forward/rollback solver simulations;
3. test reset, restart recovery, callback loss/duplication, timezone changes and active-session rollover across interruption points;
4. verify the exhaustion-to-deauthentication bridge and actual captive re-prompt on openNDS 11.2.0-r1 without an expensive polling loop;
5. measure CPU, RAM, storage writes, concurrent sessions and reboot persistence on a representative 128 MiB MIR3.

Until those gates pass, the feature remains candidate-only and disabled by default; lifetime/access quotas remain the only behavior previously packaged and installed.