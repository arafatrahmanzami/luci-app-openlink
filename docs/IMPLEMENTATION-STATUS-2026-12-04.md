# OpenLink implementation status — 2026-12-04

## Candidate

- Repository: arafatrahmanzami/luci-app-openlink
- Branch: release-candidate/mipsle-20261129
- PR #1 remains open, draft, unmerged; main is untouched.
- Verified baseline commit `ee310904e5071cfa226dec1418fefa2a09e74939` passed source validation run `47385396327` and X-WRT 26.10 package build run `47385396464`.
- The verified package set is backend r34, LuCI r40 and meta r17. Artifact `15869528777` is 3,325,425 bytes; bundle SHA-256 `6ac47314ec7aada9309d229cd06a9caddb63cc689df3853d86518313f91d2195`. APK 3.0.2-r5 compatibility-reader, dependency, MIPS soft-float ELF/bounds and payload SHA-256 checks passed. It is unsigned experimental output and explicitly not certified against the older r33269 firmware.
- The current source follow-up adds bounded Provider Pass history reads, authenticated full-history export and a 10-second deadline around provider-authoritative payment status requests. Candidate package revisions are backend r35, LuCI r41 and meta r18; this follow-up still needs source validation and a fresh X-WRT package build.

## Functional source changes made in this pass

1. Voucher audit: new events use schema version 2, unique random event IDs, previous-line SHA-256 and event SHA-256. Added authenticated verify and JSONL export endpoints. Legacy records are accepted as an unverified prefix; local hash chaining is tamper-evident, not tamper-proof against a privileged attacker who can rewrite the whole ledger.
2. HTTPS management: separate optional TLS listener, disabled by default. LuCI General Settings now exposes the local IPv4 bind, certificate path and private-key path; the backend still validates the address against network.lan, certificate validity/IP SAN and private-key mode. It does not generate certificates or change firewall rules. When HTTPS settings are requested but invalid or listener startup fails, the backend keeps FAS/portal HTTP running and continues blocking HTTP /admin/ instead of exiting or falling back to plaintext. Changes require a controlled backend-only restart; this follow-up needs fresh CI.
3. Provider Pass: persisted claim sequence and append-only privacy-minimized claim/renewal JSONL history, plus authenticated read and full-export endpoints in the pending follow-up. Routine page reads scan only a bounded 256 KiB tail window (up to 200 newest events); full export validates the complete file and is capped at 16 MiB. Browser IDs/hashes, IP/MAC and session tokens are not recorded. The history is not hash-chained and export is manual; no automatic off-router replication is configured.
4. Payments: provider-neutral order persistence and adapter interface. Orders use integer BDT minor units, idempotency keys, exact amount/currency checks, provider event IDs, transaction uniqueness and guarded status transitions. The adapter contract requires signed callback authentication and an authenticated server-side transaction-status lookup; provider/order/transaction/amount/currency must match. Provider lookups receive a 10-second context deadline in the pending follow-up; outages/timeouts leave orders pending. No provider adapter is registered, the callback handler is not mounted on a listener, and there are no merchant credentials, public webhook listener, checkout or automatic voucher fulfillment.
5. Voucher concurrent sessions: reusable voucher limits count active session-token bindings for session-aware redemption. Deauthentication releases a concurrent slot while historical device hashes remain. The production path now reads the per-voucher `max_devices` policy (1-16, default 1); single-use vouchers are restricted to one. The limit is exposed in LuCI create/edit/batch forms and the admin API. Reducing the limit below currently active distinct devices is rejected rather than silently disconnecting clients.

## Validation status

- Baseline commit `e0bc478b76cf1d046273327557c3e91cfbbe5126` passed source validation run `47377416471` and X-WRT APK build run `47377416573`. The built r32/r38/r15 packages passed the APK 3.0.2-r5 compatibility reader, metadata/dependency-floor checks, MIPS soft-float ELF and bounds inspection, payload manifests and checksums. Artifact `15862597635` (3,324,113 bytes; bundle SHA-256 `3d5835ecc0689cda74f53090e0c702442a2078713756474113d2c937b0f72b33`) is unsigned experimental baseline material.
- Baseline r34/r40/r17 on `ee310904` passed source validation `47385396327` and package build `47385396464`; artifact `15869528777` is unsigned, experimental and not certified for the older r33269 firmware. The r35/r41/r18 follow-up has not yet run CI. Do not install any artifact; signing/trust, exact firmware/ABI review and MIR3 acceptance remain open.
- Public CI APKs are unsigned. A trusted package-signing and device package-trust procedure is still required before installation.

## Still outstanding in source

- Daily/monthly customer quotas with simultaneous enforcement alongside lifetime limits, explicit timezone/reset boundaries, durable restart recovery and verified OpenNDS deauthentication/re-prompt behavior. See `docs/QUOTA-ARCHITECTURE.md`; no daily/monthly controls are shipped.
- Per-voucher idle-timeout enforcement. The current OpenNDS 11.2 integration exposes a global authenticated idle timeout, not a documented per-client idle override. Existing voucher Duration controls maximum session duration, not idle timeout. No fake field or polling workaround is shipped.
- Provider-specific adapters, provider-authoritative reconciliation retries, public HTTPS callback listener, customer checkout, server-owned plan catalogue and idempotent voucher fulfillment. The generic signed-callback/authoritative-status contract is now present, but provider API contracts and credentials are deferred; do not represent the current foundation as live payment processing.
- Off-router audit replication, backup/restore and retention policy remain outstanding. Voucher audit and Provider Pass history appends use full-write handling, rollback on partial-write/fsync errors and delimiter recovery for valid unterminated JSONL records. Voucher audit is hash-chained; Provider Pass history is not. A validated full-history export is in the pending r35/r41/r18 follow-up; this change still needs CI.
- Operations runbook, privacy/retention notice, support/incident-response guide and quota architecture decision record are in the candidate tree. Actual customer retention periods, off-router replication and legal review still require operator decisions.

## Current source implementation — configurable concurrent devices

- `max_devices` is persisted per voucher. Existing records without this field and new forms default to 1.
- Reusable vouchers accept 1-16 distinct browser identities online at a time; active session-token bindings, not historical device hashes, determine occupancy.
- Confirmed deauthentication frees the corresponding slot while retaining the historical device hash.
- Single-use vouchers are restricted to a limit of 1. Invalid values are rejected.
- A policy reduction below the currently active distinct-device count is rejected until sessions have disconnected.
- The r34/r40/r17 baseline passed source validation and package build. The r35/r41/r18 export/deadline follow-up is pending CI. Physical MIR3 runtime acceptance remains deferred. Browser-profile IDs remain the device identity; they are not hardware-secure identifiers.

## Voucher audit and Provider Pass history append hardening — baseline plus follow-up

- Appends now use a full-write loop and restore the original ledger length after write or fsync failure; failed appends invalidate the cached head so the next attempt re-verifies the file.
- A valid legacy final JSON record without a trailing newline is delimited before the new event. The `previous_hash` remains anchored to the exact legacy JSON bytes, excluding the delimiter.
- A close warning after successful fsync is logged rather than returned as a transaction failure, avoiding a durable audit event paired with rolled-back voucher state.
- Regression tests cover partial-write rollback, short-write retries, extension of an unterminated voucher JSONL ledger and Provider Pass JSONL history.
- Older management clients that omit `max_devices` preserve the current policy under the updater's write lock; explicit out-of-range values are rejected.
- Voucher audit, configurable-device policy, signed-callback/provider-authoritative payment contract, Provider Pass append recovery and TLS management fail-closed/UI behavior passed baseline source validation run `47385396327`; the r35/r41/r18 history export and provider-deadline follow-up still needs CI.

## Deferred external acceptance

- Merchant/provider sandbox credentials and provider API contract are intentionally deferred until supplied.
- Physical MIR3 testing is intentionally deferred. The router remains untouched; no package transfer/install, UCI/firewall/network/Wi-Fi change, service restart, reboot, or sysupgrade was performed.
- Fresh read-only router inventory, credential-key private backup, exact firmware/package ABI compatibility, APK trust verification, storage/solver preflight, and measured CPU/RAM/flash/runtime acceptance remain mandatory before any installation.

## Safety and release state

- Preserve all existing backups, archives, diagnostic files, package artifacts, and rollback material.
- Do not modify main.
- Keep PR #1 open, draft, and unmerged.
- Do not call OpenLink business-ready or field-certified until source tests, fresh package builds, payment-provider acceptance, and MIR3 acceptance have evidence.
