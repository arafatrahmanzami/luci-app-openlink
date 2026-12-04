# OpenLink implementation status — 2026-12-04

## Candidate

- Repository: arafatrahmanzami/luci-app-openlink
- Branch: release-candidate/mipsle-20261129
- PR #1 remains open, draft, unmerged; main is untouched.
- Current code checkpoint: `adba2582484c8b162b6858f7da8c3a53b91d1562`.
- Source validation run `47342566136` passed on this exact commit, including Go tests/vet, govulncheck, shell/BinAuth/theme/sysupgrade checks, Lua 5.1 syntax, LuCI transaction tests, JSON validation and MIPSLE soft-float smoke build.
- X-WRT 26.10 APK build run `47342566133` is still in progress for this exact commit. No current-head artifact or package hashes are confirmed yet.
- Current package revisions: backend 1.0-r31, LuCI 1.0-r37, convenience meta-package 1.0-r14. Artifact `15843710228` for r30/r36/r13 is retained as superseded historical evidence only.

## Functional source changes made in this pass

1. Voucher audit: new events use schema version 2, unique random event IDs, previous-line SHA-256 and event SHA-256. Added authenticated verify and JSONL export endpoints. Legacy records are accepted as an unverified prefix; local hash chaining is tamper-evident, not tamper-proof against a privileged attacker who can rewrite the whole ledger.
2. HTTPS management: separate optional TLS listener, disabled by default. It requires an explicit local IPv4 bind, certificate/key paths, a currently valid certificate with matching IP SAN, and a private key without group/other permissions. It does not generate certificates or change firewall rules. When enabled, HTTP /admin/ returns 404 while FAS/portal routes remain on HTTP. UCI options are documented in ADMIN-HTTPS-MANAGEMENT.md; no LuCI form for these options has been added yet.
3. Provider Pass: persisted claim sequence and append-only privacy-minimized claim/renewal JSONL history, plus an authenticated read endpoint. Browser IDs/hashes, IP/MAC, and session tokens are not written to this history. This history is not yet hash-chained or replicated off-router.
4. Payments: provider-neutral order persistence and adapter interface. Orders use integer BDT minor units, idempotency keys, exact amount/currency checks, provider event IDs, transaction uniqueness, and verified/failed/refunded/reversed transitions. Callback handler rejects plaintext HTTP and no provider adapter is registered by default. The handler is not mounted on the captive HTTP mux. No merchant credentials, provider-specific adapter, public HTTPS callback listener, customer checkout UI, reconciliation service, or automatic voucher fulfillment is implemented.
5. Voucher concurrent sessions: reusable voucher limits count active session-token bindings for session-aware redemption. Deauthentication releases a concurrent slot while historical device hashes remain. The production path now reads the per-voucher `max_devices` policy (1-16, default 1); single-use vouchers are restricted to one. The limit is exposed in LuCI create/edit/batch forms and the admin API. Reducing the limit below currently active distinct devices is rejected rather than silently disconnecting clients.

## Validation status

- Commit `44902b600c06fed31590c55a6482e87feeabbc1e` passed source validation run `47336255160`: Go tests/vet, govulncheck, shell syntax, BinAuth reason tests, Lua 5.1 syntax, LuCI transaction tests, JSON validation and MIPSLE soft-float smoke build.
- The same commit passed X-WRT 26.10 APK build run `47336255054`: all three APKs were produced, extracted with the firmware-era APK 3.0.2-r5 compatibility reader, metadata/dependency revisions checked against package Makefiles, MIPS soft-float ELF inspected, and package/payload checksums verified. Artifact `15843710228` is retained but superseded by r31/r37/r14.
- The configurable concurrent-device-policy change passed the current-head source-validation run. Do not install r31/r37/r14 until the current-head APK build, signing/trust, exact firmware/ABI review and MIR3 acceptance gates are completed.
- Public CI APKs are unsigned. A trusted package-signing and device package-trust procedure is still required before installation.

## Still outstanding in source

- Daily/monthly customer quotas with simultaneous enforcement alongside lifetime limits, explicit timezone/reset boundaries, durable restart recovery, and verified OpenNDS deauthentication/re-prompt behavior. Do not add fields without an enforcement/reset architecture.
- Per-voucher idle-timeout enforcement. The current OpenNDS 11.2 integration exposes a global authenticated idle timeout, not a documented per-client idle override. Existing voucher Duration controls maximum session duration, not idle timeout. No fake field or polling workaround is shipped.
- Payment provider adapters, provider-authoritative status reconciliation, public HTTPS callback listener, customer checkout, a server-owned plan catalogue and idempotent voucher fulfillment. Provider API contracts and credentials are intentionally deferred; do not represent the current foundation as live payment processing.
- Audit append partial-write/trailing-newline recovery, off-router replication, backup/restore and a documented operator recovery procedure. The current append path still needs hardening and external replication is not configured.
- Complete runbook, privacy/retention notice, support and incident handling documentation.

## Current source implementation — configurable concurrent devices

- `max_devices` is persisted per voucher. Existing records without this field and new forms default to 1.
- Reusable vouchers accept 1-16 distinct browser identities online at a time; active session-token bindings, not historical device hashes, determine occupancy.
- Confirmed deauthentication frees the corresponding slot while retaining the historical device hash.
- Single-use vouchers are restricted to a limit of 1. Invalid values are rejected.
- A policy reduction below the currently active distinct-device count is rejected until sessions have disconnected.
- Current source validation passed; the current APK build is still in progress and physical MIR3 runtime acceptance remains deferred. Browser-profile IDs remain the device identity; they are not hardware-secure identifiers.

## Deferred external acceptance

- Merchant/provider sandbox credentials and provider API contract are intentionally deferred until supplied.
- Physical MIR3 testing is intentionally deferred. The router remains untouched; no package transfer/install, UCI/firewall/network/Wi-Fi change, service restart, reboot, or sysupgrade was performed.
- Fresh read-only router inventory, credential-key private backup, exact firmware/package ABI compatibility, APK trust verification, storage/solver preflight, and measured CPU/RAM/flash/runtime acceptance remain mandatory before any installation.

## Safety and release state

- Preserve all existing backups, archives, diagnostic files, package artifacts, and rollback material.
- Do not modify main.
- Keep PR #1 open, draft, and unmerged.
- Do not call OpenLink business-ready or field-certified until source tests, fresh package builds, payment-provider acceptance, and MIR3 acceptance have evidence.
