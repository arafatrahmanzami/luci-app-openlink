# OpenLink implementation status — 2026-12-04

## Candidate

- Repository: arafatrahmanzami/luci-app-openlink
- Branch: release-candidate/mipsle-20261129
- PR #1 remains open, draft, unmerged; main is untouched.
- Baseline source commit `e0bc478b76cf1d046273327557c3e91cfbbe5126` passed source validation run `47377416471` and X-WRT APK build run `47377416573`.
- The package build produced backend r32, LuCI r38 and meta r15. It passed the firmware-era APK 3.0.2-r5 reader, dependency/revision checks, MIPS soft-float ELF/bounds inspection, payload checksums and artifact upload. Artifact `15862597635` (3,324,113 bytes; bundle SHA-256 `3d5835ecc0689cda74f53090e0c702442a2078713756474113d2c937b0f72b33`) is the successful unsigned experimental baseline.
- The next candidate source adds provider-authoritative transaction-status verification after signed callback validation, full-write/rollback and unterminated-JSONL recovery for Provider Pass history, and the management HTTPS fail-closed/UI update. These changes have not yet passed CI.
- Candidate package revisions for the next HTTPS-management update: backend r34, LuCI r40 and meta r17. They require fresh source validation and X-WRT package build before approval.

## Functional source changes made in this pass

1. Voucher audit: new events use schema version 2, unique random event IDs, previous-line SHA-256 and event SHA-256. Added authenticated verify and JSONL export endpoints. Legacy records are accepted as an unverified prefix; local hash chaining is tamper-evident, not tamper-proof against a privileged attacker who can rewrite the whole ledger.
2. HTTPS management: separate optional TLS listener, disabled by default. LuCI General Settings now exposes the local IPv4 bind, certificate path and private-key path; the backend still validates the address against network.lan, certificate validity/IP SAN and private-key mode. It does not generate certificates or change firewall rules. When HTTPS settings are requested but invalid or listener startup fails, the backend keeps FAS/portal HTTP running and continues blocking HTTP /admin/ instead of exiting or falling back to plaintext. Changes require a controlled backend-only restart; this follow-up needs fresh CI.
3. Provider Pass: persisted claim sequence and append-only privacy-minimized claim/renewal JSONL history, plus an authenticated read endpoint. Browser IDs/hashes, IP/MAC, and session tokens are not written to this history. This history is not yet hash-chained or replicated off-router.
4. Payments: provider-neutral order persistence and adapter interface. Orders use integer BDT minor units, idempotency keys, exact amount/currency checks, provider event IDs, transaction uniqueness, and verified/failed/refunded/reversed transitions. The candidate adapter contract now requires signed callback authentication and an authenticated server-side transaction-status lookup; provider/order/transaction/amount/currency must match, and pending/API-outage responses cannot mark an order paid. No provider adapter is registered, the HTTPS-only callback handler is not mounted on a listener, and there is no merchant credential, public webhook listener, customer checkout or automatic voucher fulfillment.
5. Voucher concurrent sessions: reusable voucher limits count active session-token bindings for session-aware redemption. Deauthentication releases a concurrent slot while historical device hashes remain. The production path now reads the per-voucher `max_devices` policy (1-16, default 1); single-use vouchers are restricted to one. The limit is exposed in LuCI create/edit/batch forms and the admin API. Reducing the limit below currently active distinct devices is rejected rather than silently disconnecting clients.

## Validation status

- Baseline commit `e0bc478b76cf1d046273327557c3e91cfbbe5126` passed source validation run `47377416471` and X-WRT APK build run `47377416573`. The built r32/r38/r15 packages passed the APK 3.0.2-r5 compatibility reader, metadata/dependency-floor checks, MIPS soft-float ELF and bounds inspection, payload manifests and checksums. Artifact `15862597635` (3,324,113 bytes; bundle SHA-256 `3d5835ecc0689cda74f53090e0c702442a2078713756474113d2c937b0f72b33`) is unsigned experimental baseline material.
- The next candidate source is r33/r39/r16. It adds the signed-callback plus authoritative provider-status contract, pending-order validation and Provider Pass history append recovery. These changes still require their own source validation and package build. Do not install these packages; signing/trust, exact firmware/ABI review and MIR3 acceptance remain open.
- Public CI APKs are unsigned. A trusted package-signing and device package-trust procedure is still required before installation.

## Still outstanding in source

- Daily/monthly customer quotas with simultaneous enforcement alongside lifetime limits, explicit timezone/reset boundaries, durable restart recovery and verified OpenNDS deauthentication/re-prompt behavior. See `docs/QUOTA-ARCHITECTURE.md`; no daily/monthly controls are shipped.
- Per-voucher idle-timeout enforcement. The current OpenNDS 11.2 integration exposes a global authenticated idle timeout, not a documented per-client idle override. Existing voucher Duration controls maximum session duration, not idle timeout. No fake field or polling workaround is shipped.
- Provider-specific adapters, provider-authoritative reconciliation retries, public HTTPS callback listener, customer checkout, server-owned plan catalogue and idempotent voucher fulfillment. The generic signed-callback/authoritative-status contract is now present, but provider API contracts and credentials are deferred; do not represent the current foundation as live payment processing.
- Off-router audit replication, backup/restore and retention policy remain outstanding. Voucher audit and Provider Pass history appends now use full-write handling, rollback on partial-write/fsync errors and delimiter recovery for valid unterminated legacy JSONL records; latest Provider Pass/payment changes still await CI.
- Operations runbook, privacy/retention notice, support/incident-response guide and quota architecture decision record are in the candidate tree. Actual customer retention periods, off-router replication and legal review still require operator decisions.

## Current source implementation — configurable concurrent devices

- `max_devices` is persisted per voucher. Existing records without this field and new forms default to 1.
- Reusable vouchers accept 1-16 distinct browser identities online at a time; active session-token bindings, not historical device hashes, determine occupancy.
- Confirmed deauthentication frees the corresponding slot while retaining the historical device hash.
- Single-use vouchers are restricted to a limit of 1. Invalid values are rejected.
- A policy reduction below the currently active distinct-device count is rejected until sessions have disconnected.
- Baseline r32/r38/r15 source validation and package build passed. The new r33/r39/r16 follow-up awaits fresh CI and package build. Physical MIR3 runtime acceptance remains deferred. Browser-profile IDs remain the device identity; they are not hardware-secure identifiers.

## Voucher audit and Provider Pass history append hardening — baseline plus follow-up

- Appends now use a full-write loop and restore the original ledger length after write or fsync failure; failed appends invalidate the cached head so the next attempt re-verifies the file.
- A valid legacy final JSON record without a trailing newline is delimited before the new event. The `previous_hash` remains anchored to the exact legacy JSON bytes, excluding the delimiter.
- A close warning after successful fsync is logged rather than returned as a transaction failure, avoiding a durable audit event paired with rolled-back voucher state.
- Regression tests cover partial-write rollback, short-write retries, extension of an unterminated voucher JSONL ledger and Provider Pass JSONL history.
- Older management clients that omit `max_devices` preserve the current policy under the updater's write lock; explicit out-of-range values are rejected.
- Voucher audit/device policy baseline passed run `47377416471`; Provider Pass/payment follow-up needs a fresh run.

## Deferred external acceptance

- Merchant/provider sandbox credentials and provider API contract are intentionally deferred until supplied.
- Physical MIR3 testing is intentionally deferred. The router remains untouched; no package transfer/install, UCI/firewall/network/Wi-Fi change, service restart, reboot, or sysupgrade was performed.
- Fresh read-only router inventory, credential-key private backup, exact firmware/package ABI compatibility, APK trust verification, storage/solver preflight, and measured CPU/RAM/flash/runtime acceptance remain mandatory before any installation.

## Safety and release state

- Preserve all existing backups, archives, diagnostic files, package artifacts, and rollback material.
- Do not modify main.
- Keep PR #1 open, draft, and unmerged.
- Do not call OpenLink business-ready or field-certified until source tests, fresh package builds, payment-provider acceptance, and MIR3 acceptance have evidence.
