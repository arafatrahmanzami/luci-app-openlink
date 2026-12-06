# OpenLink implementation status — 2026-12-06

## Latest verified state — 2026-12-06

### Release candidate and package build

- Repository: `arafatrahmanzami/luci-app-openlink`.
- Branch: `release-candidate/mipsle-20261129`.
- Latest source commit before these documentation-only follow-ups: `198ef4abb866e60e6360bfd0339e88383d046400`; subsequent commits update documentation only.
- PR #1 remains open, draft and unmerged. `main` is unchanged.
- GitHub Actions run [47610252477](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47610252477) passed both source validation/MIPSLE smoke build and the X-WRT SDK package-build job.
- Built packages: backend `openlink-portal 1.0-r45`, LuCI `luci-app-openlink 1.0-r52`, and meta-package `luci-app-openlink-captive-portal 1.0-r29`.
- SDK target: X-WRT 26.10 `ramips/mt7620`, `mipsel_24kc`, MIPSLE soft-float, musl, GCC 15.3.0, APK 3.0.5-r4.
- Artifact: `openlink-xwrt-26.10-ramips-mt7620-apk-packages-experimental`, ID `15971077443`, size 4,192,601 bytes, SHA-256 `f7b47b02b4814179f715698890421d9d1bc99384a0c8463f7240de9ab37b837f`. It includes the three APKs and package/build audit records.
- The build validated package metadata and dependency floors, extracted packages using APK 3.0.5-r4 and rebuilt APK 3.0.2-r5 compatibility readers, checked payload modes and SHA-256 manifests, and checked the backend MIPS ELF/soft-float structure and file bounds.
- The public artifact is unsigned experimental output. The build is not firmware certification or installation approval.

### Payment-provider status

- The broker supports SSLCOMMERZ hosted checkout and direct bKash v1.2.0-beta Tokenized Checkout without-agreement flow (mode 0011). The provider selected on each order is preserved for reconciliation and refund routing.
- Neither SSLCOMMERZ nor bKash has completed an authorized real merchant sandbox end-to-end acceptance run. The broker is not deployed and has no merchant credentials.
- Nagad is not implemented or selectable. Nagad's current merchant integration guide is not publicly published. Third-party implementations describe a guide v3.3-style initialize/place-order/status-check flow, but this is discovery context, not the exact provider-issued contract. Current endpoints, cryptography, callback/status semantics and refund limitations must be confirmed against the merchant's official guide before coding and activation.
- Direct Rocket/DBBL integration is not implemented or selectable. DBBL's public Rocket merchant-pay page describes a merchant-initiated SMS/IVR flow, not a server-to-server online checkout API. SSLCOMMERZ's official v4 gateway list contains `dbblmobilebanking`, labelled “DBBL Mobile Banking”. This is only a possible aggregator route: the merchant must confirm whether it includes Rocket wallets, that the channel is enabled, and that the sandbox result proves the selected channel. If it is used, the order remains an SSLCOMMERZ order, not a direct Rocket order.
- Online payment remains disabled/hidden unless the private broker connection and an enabled plan exist.
- The LuCI payment-plan editor now distinguishes direct Nagad/Rocket adapters from the possible SSLCOMMERZ `dbblmobilebanking` hosted channel. The UI does not add a separate Rocket or Nagad provider choice. A refreshed three-package X-WRT build is required to package this UI clarification.

### MIR3 and release safety

- The last supplied router inventory is dated 2026-11-30: X-WRT SNAPSHOT r0-d4ebb18, kernel 6.18.55, MIPSLE mipsel_24kc, musl, APK/OpenSSL 3.0.5-r4 and openNDS 11.2.0-r1.
- A fresh read-only router inventory is still required. Trusted package-signing-key verification, offline dependency/upgrade/rollback solver checks, storage headroom and controlled MIR3 runtime acceptance are also outstanding.
- No candidate package has been transferred or installed. No router UCI, firewall, network, Wi-Fi, service, reboot or sysupgrade operation was performed.
- Existing router backups and rollback archives remain protected until the previously agreed r8 captive-portal and voucher-authentication acceptance tests pass.


## Current candidate checkpoint

- Verified baseline head: `f7f57dac7737a8886ae000363f713898110ea50c`.
- Source validation run `47479423140` and X-WRT 26.10 APK build run `47479423192` passed for that baseline.
- Artifact `15915743007` contains backend r37, LuCI r43 and meta r20; APK 3.0.2-r5 compatibility, metadata/dependency, MIPS32 soft-float ELF/bounds and payload checksum checks passed. It remains unsigned experimental output, not router-certified.
- Startup voucher-quota session reconciliation is now implemented in source. Candidate revisions advance to backend r38, LuCI r44 and meta r21; these require fresh source validation and a matching APK build.
- PR #1 remains open, draft and unmerged. `main` and the MIR3 router remain untouched.

## Startup voucher-quota recovery follow-up — awaiting CI

- Startup now reconciles active voucher sessions even when the nftables table and named lifetime-quota object survive.
- Missing IP-to-quota map/set entries are restored only after resolving the exact OpenNDS session token and confirming authenticated state.
- DHCP address changes are handled by mapping the new IP first, persisting the token-bound address, then removing the old quota-owned mapping.
- Already-exhausted sessions remain mapped to their exhausted counter and are deauthenticated; bindings are finalized only after confirmed deauthentication.
- Ambiguous lookup/deauthentication retains the durable binding and saved-IP map where possible; startup records a recovery error and new limited-voucher authorization is blocked until a backend restart retries recovery.
- This does not implement daily/monthly limits, add polling, or provide a runtime exhaustion callback while the backend is already running.

## Baseline CI evidence

- Source validation run `47479423140`: passed.
- X-WRT 26.10 package build run `47479423192`: passed.
- Artifact `15915743007`: backend r37 / LuCI r43 / meta r20, unsigned experimental.
- Current source follow-up: r38/r44/r21, awaiting validation/build.

## Candidate

- Repository: arafatrahmanzami/luci-app-openlink
- Branch: release-candidate/mipsle-20261129
- PR #1 remains open, draft, unmerged; main is untouched.
- Verified baseline commit `ee310904e5071cfa226dec1418fefa2a09e74939` passed source validation run `47385396327` and X-WRT 26.10 package build run `47385396464`.
- The verified package set is backend r34, LuCI r40 and meta r17. Artifact `15869528777` is 3,325,425 bytes; bundle SHA-256 `6ac47314ec7aada9309d229cd06a9caddb63cc689df3853d86518313f91d2195`. APK 3.0.2-r5 compatibility-reader, dependency, MIPS soft-float ELF/bounds and payload SHA-256 checks passed. It is unsigned experimental output and explicitly not certified against the older r33269 firmware.
- Code checkpoint before this payment-fulfilment change: `75897cb2a9b92a2ab37fb61d0da3568b7622fbe7`. It passed source validation run `47469937612` and X-WRT 26.10 APK build run `47469937562`. Artifact `15912355021` (3,326,097 bytes; bundle SHA-256 `2adb5bae3eaed779875339a9851ce835acccb68220af3a36f2131b9b08be7a9a`) contains backend r35, LuCI r41 and meta r18; APK 3.0.2-r5 compatibility extraction, metadata/dependencies, MIPS soft-float ELF bounds and payload hashes passed. It is unsigned, experimental and superseded by the change below.
- Payment fulfilment/revocation source at r36/r42/r19 passed Go formatting and unit/regression tests in source-validation run `47478942462`; the same run also passed Go vet, vulnerability scanning, shell checks and BinAuth/theme/sysupgrade checks. The matching r36/r42/r19 X-WRT build run `47478942461` is still in progress, with no artifact confirmed yet.
- A follow-up corrects terminal failed-payment acknowledgement without voucher issuance and tightens operator reconciliation eligibility. Candidate package revisions advance to backend r37, LuCI r43 and meta r20; this follow-up has not yet run CI.

## Functional source changes made in this pass

1. Voucher audit: new events use schema version 2, unique random event IDs, previous-line SHA-256 and event SHA-256. Added authenticated verify and JSONL export endpoints. Legacy records are accepted as an unverified prefix; local hash chaining is tamper-evident, not tamper-proof against a privileged attacker who can rewrite the whole ledger.
2. HTTPS management: separate optional TLS listener, disabled by default. LuCI General Settings now exposes the local IPv4 bind, certificate path and private-key path; the backend still validates the address against network.lan, certificate validity/IP SAN and private-key mode. It does not generate certificates or change firewall rules. When HTTPS settings are requested but invalid or listener startup fails, the backend keeps FAS/portal HTTP running and continues blocking HTTP /admin/ instead of exiting or falling back to plaintext. Changes require a controlled backend-only restart; this follow-up needs fresh CI.
3. Provider Pass: persisted claim sequence and append-only privacy-minimized claim/renewal JSONL history, plus authenticated read and full-export endpoints in the pending follow-up. Routine page reads scan only a bounded 256 KiB tail window (up to 200 newest events); full export validates the complete file and is capped at 16 MiB. Browser IDs/hashes, IP/MAC and session tokens are not recorded. New Provider Pass history events use a local SHA-256 chain; existing v1 records remain an unverified legacy prefix. The chain is tamper-evident, not tamper-proof against a privileged attacker who can rewrite the whole file. Export remains manual; no automatic off-router replication or retention policy is configured.
4. Payments: provider-neutral order persistence, multi-provider broker routing, SSLCOMMERZ and direct bKash source adapters are present in the current candidate. Orders retain the selected provider and immutable voucher terms; only provider-authoritative verification can fulfil a voucher. Confirmed provider refunds/reversals revoke the linked voucher through confirmed OpenNDS deauthentication; ambiguous bKash refund outcomes are held for manual merchant review. Payment remains optional and hidden until the broker and an enabled plan are configured. No real provider sandbox transaction or production deployment has been accepted; direct Nagad and Rocket adapters remain blocked on the exact authorized merchant API contracts.
5. Voucher concurrent sessions: reusable voucher limits count active session-token bindings for session-aware redemption. Deauthentication releases a concurrent slot while historical device hashes remain. The production path now reads the per-voucher `max_devices` policy (1-16, default 1); single-use vouchers are restricted to one. The limit is exposed in LuCI create/edit/batch forms and the admin API. Reducing the limit below currently active distinct devices is rejected rather than silently disconnecting clients.

## Validation status

- Baseline commit `e0bc478b76cf1d046273327557c3e91cfbbe5126` passed source validation run `47377416471` and X-WRT APK build run `47377416573`. The built r32/r38/r15 packages passed the APK 3.0.2-r5 compatibility reader, metadata/dependency-floor checks, MIPS soft-float ELF and bounds inspection, payload manifests and checksums. Artifact `15862597635` (3,324,113 bytes; bundle SHA-256 `3d5835ecc0689cda74f53090e0c702442a2078713756474113d2c937b0f72b33`) is unsigned experimental baseline material.
- Baseline r34/r40/r17 on `ee310904` passed source validation `47385396327` and package build `47385396464`; artifact `15869528777` is unsigned, experimental and not certified for the older r33269 firmware. The r35/r41/r18 follow-up has not yet run CI. Do not install any artifact; signing/trust, exact firmware/ABI review and MIR3 acceptance remain open.
- Public CI APKs are unsigned. A trusted package-signing and device package-trust procedure is still required before installation.

## Still outstanding in source

- Daily/monthly customer quotas with simultaneous enforcement alongside lifetime limits, explicit timezone/reset boundaries, durable restart recovery and verified OpenNDS deauthentication/re-prompt behavior. See `docs/QUOTA-ARCHITECTURE.md`; no daily/monthly controls are shipped.
- Per-voucher idle-timeout enforcement. The current OpenNDS 11.2 integration exposes a global authenticated idle timeout, not a documented per-client idle override. Existing voucher Duration controls maximum session duration, not idle timeout. No fake field or polling workaround is shipped.
- Provider-specific adapters, provider-authoritative reconciliation worker for missed callbacks, public HTTPS callback listener, customer checkout and server-owned plan catalogue. Voucher fulfilment/revocation from verified/refunded/reversed order states and an authenticated admin reconciliation action are implemented at source level. A failed provider result is acknowledged as a terminal state without issuing a voucher; operator reconciliation rejects pending/failed orders. No provider is registered and credentials/contracts are deferred; do not represent this as live payment processing.
- Off-router audit replication, backup/restore and retention policy remain outstanding. Voucher audit and Provider Pass history appends use full-write handling, rollback on partial-write/fsync errors and delimiter recovery for valid unterminated JSONL records. Voucher audit and new Provider Pass history events are hash-chained. Provider Pass history adds authenticated full-ledger verification while retaining bounded 256 KiB recent-history reads and a 16 MiB export cap. A lightweight standalone admin page at `/admin/provider-pass-history.html` displays recent records, runs the full verifier, and links to protected export; it uses the existing authenticated APIs and avoids changing the minified React bundle. Legacy v1 events remain an unverified prefix. The new Provider Pass hash-chain implementation requires fresh source validation and a matching three-package build.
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

## Payment voucher fulfilment and refund recovery — source implementation awaiting CI

- New authenticated admin payment-order requests must include an immutable voucher-term snapshot (duration, quota, rates, reuse and concurrent-device limit). Invalid combinations are rejected; the order amount remains integer BDT paisa and determines the voucher price.
- A provider-authoritative verified state issues one voucher through the existing voucher/audit/quota persistence path. `payment_order_id` is a unique durable backlink; the order stores `voucher_id` after the voucher commit.
- A provider retry can repair the order link if the process stopped after committing the voucher but before committing the order update. Repeated verified notifications do not issue a second voucher.
- Refund/reversal updates the durable order state, then deletes the linked voucher only after tracked OpenNDS sessions have been deauthenticated and nftables state cleanup succeeds. Failed revocation keeps the voucher record, returns a retryable 503 and is retried by a repeated provider event. Historical order/voucher linkage is retained.
- A legacy verified order without a voucher snapshot does not auto-issue anything; it returns a fail-closed manual-review error.
- This source path is not a live payment integration: the adapter registry remains empty, the webhook is not mounted on a public TLS listener, and customer checkout/plan catalogue/credentials remain deferred.

## Deferred external acceptance

- Merchant/provider sandbox credentials and provider API contract are intentionally deferred until supplied.
- Physical MIR3 testing is intentionally deferred. The router remains untouched; no package transfer/install, UCI/firewall/network/Wi-Fi change, service restart, reboot, or sysupgrade was performed.
- Fresh read-only router inventory, credential-key private backup, exact firmware/package ABI compatibility, APK trust verification, storage/solver preflight, and measured CPU/RAM/flash/runtime acceptance remain mandatory before any installation.

## Safety and release state

- Preserve all existing backups, archives, diagnostic files, package artifacts, and rollback material.
- Do not modify main.
- Keep PR #1 open, draft, and unmerged.
- Do not call OpenLink business-ready or field-certified until source tests, fresh package builds, payment-provider acceptance, and MIR3 acceptance have evidence.
