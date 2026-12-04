# OpenLink implementation status — 2026-12-04

## Candidate

- Repository: arafatrahmanzami/luci-app-openlink
- Branch: release-candidate/mipsle-20261129
- PR #1 remains open, draft, unmerged; main is untouched.
- Baseline source checkpoint `8756490d59a3842b140878144d1aad1fe54d6647` passed source validation run `47345746302` and X-WRT APK build run `47345746300`.
- The package build produced backend r31, LuCI r37 and meta r14. It passed the firmware-era APK 3.0.2-r5 reader, dependency/revision checks, MIPS soft-float ELF and bounds inspection, payload checksums and artifact upload. Artifact `15847289934` (3,319,642 bytes; SHA-256 `7fb6b157954a6e31b42209cc9e664191cae912c463eac8c1d72c5a103b7d895d`) is retained as the successful unsigned experimental baseline.
- The r32/r38/r15 follow-up hardens voucher audit JSONL appends and closes the legacy-admin device-policy race. Source validation run `47377416471` passed; APK build run `47377416573` was still in progress at the last check.
- A further staged update now requires provider-authoritative transaction status lookup after signed callback verification and hardens Provider Pass history JSONL append recovery. These changes are not yet on the branch or validated.
- Candidate package revisions after those staged backend changes: backend r33, LuCI r39 and meta r16. They require fresh source validation and APK build before approval.

## Functional source changes made in this pass

1. Voucher audit: new events use schema version 2, unique random event IDs, previous-line SHA-256 and event SHA-256. Added authenticated verify and JSONL export endpoints. Legacy records are accepted as an unverified prefix; local hash chaining is tamper-evident, not tamper-proof against a privileged attacker who can rewrite the whole ledger.
2. HTTPS management: separate optional TLS listener, disabled by default. It requires an explicit local IPv4 bind, certificate/key paths, a currently valid certificate with matching IP SAN, and a private key without group/other permissions. It does not generate certificates or change firewall rules. When enabled, HTTP /admin/ returns 404 while FAS/portal routes remain on HTTP. UCI options are documented in ADMIN-HTTPS-MANAGEMENT.md; no LuCI form for these options has been added yet.
3. Provider Pass: persisted claim sequence and append-only privacy-minimized claim/renewal JSONL history, plus an authenticated read endpoint. Browser IDs/hashes, IP/MAC, and session tokens are not written to this history. This history is not yet hash-chained or replicated off-router.
4. Payments: provider-neutral order persistence and adapter interface. Orders use integer BDT minor units, idempotency keys, exact amount/currency checks, provider event IDs, transaction uniqueness, and verified/failed/refunded/reversed transitions. A staged update requires both signed callback verification and an authenticated server-side transaction-status lookup before changing an order; it is not yet on the candidate branch. Callback handler rejects plaintext HTTP, no provider adapter is registered, and the handler is not mounted on the captive HTTP mux. No merchant credentials, provider-specific adapter, public HTTPS callback listener, customer checkout UI, reconciliation service, or automatic voucher fulfillment is enabled.
5. Voucher concurrent sessions: reusable voucher limits count active session-token bindings for session-aware redemption. Deauthentication releases a concurrent slot while historical device hashes remain. The production path now reads the per-voucher `max_devices` policy (1-16, default 1); single-use vouchers are restricted to one. The limit is exposed in LuCI create/edit/batch forms and the admin API. Reducing the limit below currently active distinct devices is rejected rather than silently disconnecting clients.

## Validation status

- Commit `44902b600c06fed31590c55a6482e87feeabbc1e` passed source validation run `47336255160`: Go tests/vet, govulncheck, shell syntax, BinAuth reason tests, Lua 5.1 syntax, LuCI transaction tests, JSON validation and MIPSLE soft-float smoke build.
- The same commit passed X-WRT 26.10 APK build run `47336255054`: all three APKs were produced, extracted with the firmware-era APK 3.0.2-r5 compatibility reader, metadata/dependency revisions checked against package Makefiles, MIPS soft-float ELF inspected, and package/payload checksums verified. Artifact `15843710228` is retained but superseded by r31/r37/r14.
- The baseline r31/r37/r14 concurrent-device-policy change passed source validation and package build. The audit/policy race follow-up has not yet completed CI. Do not install r32/r38/r15 until the current-head source validation, package build, signing/trust, exact firmware/ABI review and MIR3 acceptance gates are completed.
- Public CI APKs are unsigned. A trusted package-signing and device package-trust procedure is still required before installation.

## Still outstanding in source

- Daily/monthly customer quotas with simultaneous enforcement alongside lifetime limits, explicit timezone/reset boundaries, durable restart recovery, and verified OpenNDS deauthentication/re-prompt behavior. Do not add fields without an enforcement/reset architecture.
- Per-voucher idle-timeout enforcement. The current OpenNDS 11.2 integration exposes a global authenticated idle timeout, not a documented per-client idle override. Existing voucher Duration controls maximum session duration, not idle timeout. No fake field or polling workaround is shipped.
- Payment provider adapters, provider-authoritative status reconciliation, public HTTPS callback listener, customer checkout, a server-owned plan catalogue and idempotent voucher fulfillment. Provider API contracts and credentials are intentionally deferred; do not represent the current foundation as live payment processing.
- Off-router audit replication, backup/restore, retention policy and an operator recovery procedure remain outstanding. Local short-write/partial-write rollback and unterminated legacy JSONL recovery are implemented for voucher history and in a staged follow-up for Provider Pass history.
- Complete runbook, privacy/retention notice, support and incident handling documentation.

## Current source implementation — configurable concurrent devices

- `max_devices` is persisted per voucher. Existing records without this field and new forms default to 1.
- Reusable vouchers accept 1-16 distinct browser identities online at a time; active session-token bindings, not historical device hashes, determine occupancy.
- Confirmed deauthentication frees the corresponding slot while retaining the historical device hash.
- Single-use vouchers are restricted to a limit of 1. Invalid values are rejected.
- A policy reduction below the currently active distinct-device count is rejected until sessions have disconnected.
- Baseline r31/r37/r14 source validation and package build passed; r32/r38/r15 changes are awaiting fresh CI. Physical MIR3 runtime acceptance remains deferred. Browser-profile IDs remain the device identity; they are not hardware-secure identifiers.

## Voucher audit append hardening — source change awaiting CI

- Appends now use a full-write loop and restore the original ledger length after write or fsync failure; failed appends invalidate the cached head so the next attempt re-verifies the file.
- A valid legacy final JSON record without a trailing newline is delimited before the new event. The `previous_hash` remains anchored to the exact legacy JSON bytes, excluding the delimiter.
- A close warning after successful fsync is logged rather than returned as a transaction failure, avoiding a durable audit event paired with rolled-back voucher state.
- Regression tests cover partial-write rollback, short-write retries and extension of an unterminated legacy JSONL record.
- Older management clients that omit `max_devices` now preserve the current policy under the updater's write lock; explicit out-of-range values are rejected.

## Deferred external acceptance

- Merchant/provider sandbox credentials and provider API contract are intentionally deferred until supplied.
- Physical MIR3 testing is intentionally deferred. The router remains untouched; no package transfer/install, UCI/firewall/network/Wi-Fi change, service restart, reboot, or sysupgrade was performed.
- Fresh read-only router inventory, credential-key private backup, exact firmware/package ABI compatibility, APK trust verification, storage/solver preflight, and measured CPU/RAM/flash/runtime acceptance remain mandatory before any installation.

## Safety and release state

- Preserve all existing backups, archives, diagnostic files, package artifacts, and rollback material.
- Do not modify main.
- Keep PR #1 open, draft, and unmerged.
- Do not call OpenLink business-ready or field-certified until source tests, fresh package builds, payment-provider acceptance, and MIR3 acceptance have evidence.
