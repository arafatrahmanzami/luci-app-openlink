# OpenLink implementation status — 2026-12-04

## Candidate

- Repository: arafatrahmanzami/luci-app-openlink
- Branch: release-candidate/mipsle-20261129
- PR #1 remains open, draft, unmerged; main is untouched.
- Source checkpoint before the latest TLS-routing regression-test commit: `a66af4f937363cbce52d720dd1a6c0aee237d4ce`. The routing regression test was then added in `fb8ea8cf9c0821194ca79d6377f7326642ec6056`.
- Candidate package revisions: backend 1.0-r30, LuCI 1.0-r36, convenience meta-package 1.0-r13.
- The package revisions and source changes are not yet certified by a successful current-head validation/build. Do not install or publish these packages yet.

## Functional source changes made in this pass

1. Voucher audit: new events use schema version 2, unique random event IDs, previous-line SHA-256 and event SHA-256. Added authenticated verify and JSONL export endpoints. Legacy records are accepted as an unverified prefix; local hash chaining is tamper-evident, not tamper-proof against a privileged attacker who can rewrite the whole ledger.
2. HTTPS management: separate optional TLS listener, disabled by default. It requires an explicit local IPv4 bind, certificate/key paths, a currently valid certificate with matching IP SAN, and a private key without group/other permissions. It does not generate certificates or change firewall rules. When enabled, HTTP /admin/ returns 404 while FAS/portal routes remain on HTTP. UCI options are documented in ADMIN-HTTPS-MANAGEMENT.md; no LuCI form for these options has been added yet.
3. Provider Pass: persisted claim sequence and append-only privacy-minimized claim/renewal JSONL history, plus an authenticated read endpoint. Browser IDs/hashes, IP/MAC, and session tokens are not written to this history. This history is not yet hash-chained or replicated off-router.
4. Payments: provider-neutral order persistence and adapter interface. Orders use integer BDT minor units, idempotency keys, exact amount/currency checks, provider event IDs, transaction uniqueness, and verified/failed/refunded/reversed transitions. Callback handler rejects plaintext HTTP and no provider adapter is registered by default. The handler is not mounted on the captive HTTP mux. No merchant credentials, provider-specific adapter, public HTTPS callback listener, customer checkout UI, reconciliation service, or automatic voucher fulfillment is implemented.
5. Voucher concurrent sessions: reusable voucher limit checks now count active session-token bindings for session-aware redemption. Deauthentication releases a concurrent slot while historical device hashes remain. The current limit passed by the production path remains one; per-voucher configurable limits and per-voucher idle timeouts are not implemented.

## Validation status

- Earlier source validation and X-WRT package build for r29/r35/r12 passed, but those artifacts predate these changes and are superseded.
- A later source-validation attempt on an intermediate commit failed the gofmt-only gate. Formatting fixes were committed afterward; the current branch head still needs a fresh full source-validation run.
- An intermediate X-WRT APK build was running for an earlier commit. Its result cannot certify the current branch head.
- No new package artifact, package checksum, signature, or current firmware compatibility claim is available yet.

## Still outstanding in source

- Daily/monthly customer quotas with simultaneous enforcement alongside lifetime limits, explicit timezone/reset boundaries, durable accounting, and verified OpenNDS deauthentication/re-prompt recovery.
- Per-voucher idle-timeout enforcement. OpenNDS idle timeout is global in the current integration; adding a stored field or polling loop would not be a valid implementation.
- Per-voucher configurable concurrent-device limits. The active-slot accounting correction is in place, but the production limit is still fixed at one.
- Payment provider adapters, provider-authoritative transaction verification, public HTTPS callback listener, customer checkout, order reconciliation, and idempotent voucher fulfillment. These can be completed after provider API contracts and credentials are supplied; do not represent the current foundation as live payment processing.
- Audit off-router replication, retention controls, backup/restore, and operator recovery for disk-full or partial-write conditions.
- Complete runbook, privacy/retention notice, support and incident handling documentation.

## Deferred external acceptance

- Merchant/provider sandbox credentials and provider API contract are intentionally deferred until supplied.
- Physical MIR3 testing is intentionally deferred. The router remains untouched; no package transfer/install, UCI/firewall/network/Wi-Fi change, service restart, reboot, or sysupgrade was performed.
- Fresh read-only router inventory, credential-key private backup, exact firmware/package ABI compatibility, APK trust verification, storage/solver preflight, and measured CPU/RAM/flash/runtime acceptance remain mandatory before any installation.

## Safety and release state

- Preserve all existing backups, archives, diagnostic files, package artifacts, and rollback material.
- Do not modify main.
- Keep PR #1 open, draft, and unmerged.
- Do not call OpenLink business-ready or field-certified until source tests, fresh package builds, payment-provider acceptance, and MIR3 acceptance have evidence.