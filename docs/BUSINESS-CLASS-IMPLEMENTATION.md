# Business-class implementation plan

Status: implementation plan and source audit only. This document is not evidence that the features below are implemented or field-validated.

Target branch: `release-candidate/mipsle-20261129`. Keep PR #1 open and draft; never modify `main`. The live MIR3 router remains out of scope for changes until the separate backup, compatibility, rollback, and authorization gates are satisfied.

## Design constraints

- Keep the captive portal and OpenNDS FAS HTTP flow operational.
- Management HTTPS is a separate, optional listener, disabled by default. It must bind only to an explicitly configured management/LAN address, use explicitly configured certificate and private-key paths, and serve management routes/assets only. Enabling it must not change the FAS listener, portal URL, OpenNDS configuration, firewall, or guest network.
- When optional HTTPS management is enabled, admin routes on the shared HTTP listener must be disabled or safely rejected; leaving a parallel plaintext admin login would defeat the feature. The portal and FAS routes remain available over HTTP.
- No self-signed certificate should be silently generated or trusted. Certificate/key permissions, matching, validity, renewal, and startup failure behavior must be explicit. If TLS is enabled but unusable, fail closed for management without preventing the captive portal from starting.
- Keep defaults lightweight on MIR3: no periodic polling, no heavyweight database daemon, bounded memory, atomic persistence, and bounded command timeouts.
- Preserve existing runtime data, credentials, and backups. No destructive migrations or automatic reset of nftables/OpenNDS state.

## Workstreams and acceptance gates

### 1. Daily/monthly customer quota engine
Implement independent upload+download accounting periods with explicit configured timezone, calendar-period boundaries, reset behavior, and durable high-water accounting. Define whether usage is per voucher, customer identity, or both; avoid ambiguous identity merges. Define post-quota behavior (deauthenticate/re-prompt, block until next period, or configured alternative) and default it to disabled/unlimited for existing installations. Kernel counter loss, clock rollback, reboot, persistence failure, and partial deauthentication must fail closed and be recoverable. Do not claim completion until both directions, period boundaries, reboot recovery, and confirmed OpenNDS deauthentication/re-prompt have tests.

### 2. Per-voucher session policies
Add validated per-voucher idle timeout and concurrent-device settings with backward-compatible defaults. Enforce them using authoritative OpenNDS client state and race-safe session ownership; do not emulate per-voucher idle timeouts with a polling loop. If OpenNDS cannot provide a reliable per-client idle event, document that limitation and reject unsupported per-voucher settings rather than pretending they are enforced. Test reconnects, DHCP changes, concurrent login races, revocation, and stale session cleanup.

### 3. Provider Pass event ledger
Keep the existing current-claim state used for authorization separate from an append-only event ledger. Record successful claims and renewals with unique event IDs, UTC timestamps, renewal period, policy, and non-identifying outcome metadata. Do not record redeemable voucher codes, browser hashes, IP/MAC addresses, or session tokens. Append and fsync only after the authorization/persistence transaction reaches its defined commit point; expose bounded, authenticated history and export. Distinguish Provider Pass usage from paid orders and payment transactions.

### 4. Payment/order processing
Do not represent manual payment instructions or a Provider Pass claim as a verified payment. Define an order state machine with unique order IDs, BDT amount validation, provider reference IDs, idempotency, authenticated/signed provider callbacks, replay protection, reconciliation, refund/reversal states, and audit linkage. Implement a provider adapter only after the merchant/aggregator sandbox contract and credentials are available. Until then, keep payment collection disabled and clearly label payment fields as display-only instructions.

### 5. Management security and optional HTTPS
Harden management independently of captive portal/FAS. Review authentication, session cookie flags, CSRF/origin checks, request size limits, rate limits, guest/LAN route isolation, and firewall assumptions. Add an optional TLS listener with explicit bind address, port, certificate and key. Default disabled. TLS listener exposes admin UI/API only. HTTP listener keeps portal/FAS routes; when TLS management is enabled, plaintext admin routes are rejected. Test listener separation, wrong/missing certificates, bind failures, cookie Secure behavior, origin/CSRF rejection, and no plaintext admin fallback.

### 6. Audit integrity and recovery
Add versioned event schemas, stable event IDs, bounded export, integrity verification (hash chaining with documented limits), restore tooling, retention controls, and explicit backup/restore instructions. Explain that local hash chaining does not protect against an attacker who can rewrite the entire file and key; off-router replication is needed for stronger tamper resistance. Define disk-full and partial-write behavior. Do not backfill historical events unless the source data proves them.

### 7. MIR3 acceptance and operations
After source tests and exact SDK/package compatibility checks, perform a separately authorized read-only device inventory and then controlled acceptance only after credential backup, rollback verification, package signatures/trust, free-space analysis, and explicit install authorization. Measure idle/peak CPU, RAM, flash, save latency, Free Trial lifecycle, duplicate firewall idempotency, quota directions and period resets, reboot recovery, dashboard count, Provider Pass renewal, guest/LAN isolation, themes/captive assistants, and concurrency. Preserve all backups and diagnostics. Publish measured limits and a support/incident/privacy/retention runbook.

## Current source-audit findings

- Current source uses a shared HTTP server on `:7891` for portal/FAS and admin routes. There is no separate TLS management listener in the inspected startup path.
- The current Provider Pass claim store retains one latest claim per browser identity. It is not a complete append-only claim/renewal event history.
- Existing nftables quota machinery covers voucher lifetime quotas and Free Trial/Provider Pass access quotas. This does not implement a general daily/monthly customer quota engine.
- Existing voucher idle timeout and maximum client settings are global; per-voucher enforcement is not established.
- BDT price fields are recordkeeping/display only. They are not payment verification or order processing.
- Existing voucher audit history is local JSONL with fsync and private permissions; it is not off-router replicated or cryptographically tamper-evident.

## Release discipline

Every source change must include regression tests, update package release revisions and dependency floors where required, pass source validation, rebuild all three X-WRT APKs, and independently verify package metadata and hashes. New artifacts supersede prior artifacts; never reuse old signatures. Router installation is a separate gated activity and is not implied by CI success.
