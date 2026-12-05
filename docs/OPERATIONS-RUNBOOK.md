# OpenLink operations runbook

## Scope and safety boundary

This is a source-backed operator runbook, not permission to modify a live router. Before any install, upgrade, service restart, UCI/firewall edit, network change or firmware operation, capture the current state, preserve backups, verify package trust/compatibility and obtain separate approval for the exact action.

The public CI APKs are unsigned. A successful build does not authorize installation. Keep PR #1 draft/open/unmerged and keep main unchanged until release gates are explicitly closed.

## Routine read-only health review

Record the date/time and current firmware/package versions. Use read-only inspection first:

- Confirm the OpenLink backend process and OpenNDS process are present.
- Review ndsctl status for the expected gateway, FAS mode and authenticated clients.
- Inspect uci show opennds and only the required OpenLink UCI keys. Do not copy unrelated settings or Wi-Fi secrets into an issue.
- Inspect the dedicated quota table with nft -a list table inet openlink_quota when it exists. Do not create, flush, reset or destroy quota objects during diagnosis.
- Review service logs and /tmp/voucher.log. Logs and command output may contain IP addresses, voucher metadata or session identifiers; redact before sharing.

For a reported client problem, capture one bounded test: timestamp, device browser, voucher type, configured duration/quota, portal result, ndsctl status before/after, quota state before/after, and relevant redacted logs. Do not infer re-prompt behavior from packet drops alone.

## Voucher audit history

The backend exposes authenticated admin routes on the configured admin listener:

- GET /admin/audit/verify verifies the local SHA-256 event chain.
- GET /admin/audit?limit=100 returns up to 200 recent parsed events.
- GET /admin/audit/export downloads the full voucher-audit JSONL file after verifying the chain.
- GET /admin/provider-pass/history/verify verifies the complete local SHA-256 chain, including the v2 chain anchored to any legacy v1 prefix.
- GET /admin/provider-pass/history?limit=100 returns newest events from a bounded 256 KiB tail window (maximum 200); it validates event hashes and links within the returned window.
- GET /admin/provider-pass/history/export verifies the complete Provider Pass JSONL chain and downloads it for protected manual backup (maximum 16 MiB).
- Open `/admin/provider-pass-history.html` for a standalone read-only view of the latest events, full-chain verification, and protected JSONL export. The page uses the existing authenticated APIs and does not alter claim state.

Use an authenticated administrator session from a trusted management network. The optional separate HTTPS management listener is disabled by default and manually configured; when disabled, management is still HTTP. Do not expose admin cookies or session data in support material.

The audit chain is tamper-evident against accidental modification, not tamper-proof against a privileged attacker who can rewrite the ledger. Legacy records are accepted as an unverified prefix; new records chain from the exact previous record bytes. Verification does not prove that a local disk copy was never replaced by an attacker.

If verification fails, preserve a read-only copy of the ledger and related database/logs before attempting repair. Do not truncate the file, remove the damaged line or recreate the chain to make the verification endpoint green. Escalate for recovery review.

## Protected data backup

The current runtime data files include:

- /data/voucher.json
- /data/settings.json
- /data/free_trials.json
- /data/provider_pass_claims.json
- /data/provider_pass_history.jsonl
- /data/voucher_history.jsonl
- /data/payment_orders.json (when created)
- /etc/config/openlink
- /etc/openlink/credential.key
- Any manually provisioned management TLS certificate/private key.

The initial administrator bootstrap file /data/admin-initial-password may exist before the required first password change; treat it as a secret and ensure it is handled only in protected backup material if still present. Do not disclose it in chat, issues or logs.

Take consistent backups using the controlled maintenance procedure for the specific firmware. Store them off-router in a private directory (0700) with files mode 0600 or stricter. Validate archive integrity and checksums privately. The credential key must be backed up separately if the configuration archive omits it. Never put backups, private keys, voucher databases, device hashes, session tokens or unredacted logs in GitHub.

New Provider Pass history events are linked with a local SHA-256 chain. Legacy v1 records are retained as an unverified prefix; the first v2 event anchors to the exact preceding legacy record bytes. The chain is tamper-evident, not tamper-proof against a privileged local attacker who can rewrite the whole file. Page reads are bounded to the latest 256 KiB; full verification/export scans the complete file and export is limited to 16 MiB. Use the authenticated verify endpoint before export, then verify the received file with a locally generated SHA-256 checksum. No automatic replication or retention/pruning is configured. Do not delete or rotate history ad hoc.

## Payment operation

The payment order foundation now contains source-level voucher fulfilment and refund revocation from an immutable order snapshot. It is not a live payment integration: the provider adapter registry is empty by default, the callback route is not mounted on the captive HTTP listener, there is no dedicated public webhook listener or customer checkout, and manual provider contact/payment details remain display-only.

Never mark an order paid based on a screenshot, customer message, callback body, or unverified webhook. The adapter contract requires signed callback verification and a separate provider-authoritative status query, checking order ID, transaction ID, exact BDT amount and currency. Provider status lookups use a 10-second context deadline; provider API outages or timeouts leave orders pending. Once a real adapter/listener is enabled, a verified order creates exactly one voucher from its immutable voucher_spec; refunds/reversals revoke that voucher only after confirmed OpenNDS deauthentication. A failed issuance or revocation is returned as retryable 503. Provider callback retry or the authenticated POST /admin/payments/orders/reconcile action can resume the already persisted verified/refunded/reversed order; it cannot mark an order paid. No adapter, public callback listener, checkout or provider credentials are configured. Do not manually edit /data/payment_orders.json to force a paid state.

## Quota and session operation

The current nftables quota table maps each active IPv4 client to one quota object. Lifetime voucher and access-pass caps are implemented, but daily/monthly customer quotas are not. Quota exhaustion blocks further packets; it is not a substitute for OpenNDS deauthentication or portal re-prompt. See docs/QUOTA-ARCHITECTURE.md for the required multi-counter/reset/reboot design; do not expose controls until it is prototyped and tested.

Voucher Duration is a maximum session duration. It is not an idle timeout. OpenNDS 11.2 exposes the authenticated idle timeout globally in the current integration; no per-voucher idle-timeout control is implemented.

If quota state is missing or mismatched, preserve the JSON databases, nftables dump, OpenNDS state and logs before any recovery. Never reset a counter or recreate a table without proving which active sessions and durable records own it.

## Recovery checklist

1. Stop interactive changes and record the exact timestamp, firmware, package versions and symptom.
2. Preserve relevant logs, UCI excerpts, database files, append-only histories, audit verification output, nftables state, OpenNDS status and backup hashes.
3. Redact passwords, credential material, browser hashes, MAC/IP addresses, voucher codes, session tokens and payment identifiers before sharing diagnostics.
4. Verify the audit chain and retain the original ledger if it fails.
5. Compare database backups and package artifacts privately; do not overwrite the last known-good copy.
6. Prepare forward and reverse package simulations using the exact firmware-matched package manager/ABI and trusted signatures.
7. Obtain separate approval before a service restart, package operation, UCI/firewall/network change or reboot.

Do not call a system recovered solely because the web UI loads. Re-check voucher redemption, OpenNDS authentication, data quota, deauthentication/re-prompt, firewall isolation, DHCP/DNS/WAN and resource usage in the approved test environment.
