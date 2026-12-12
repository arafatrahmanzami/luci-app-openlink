# Privacy, data handling and retention

## Purpose

OpenLink stores data needed for voucher redemption, authenticated session recovery, usage limits, administrator authentication and operational history. This document describes the source-level records and current retention limitations; it is not a claim of legal compliance or a substitute for the operator's customer notice and jurisdiction-specific review.

## Data categories

### Voucher database — /data/voucher.json

Voucher records include voucher ID/code/name, plan duration and price, expiration, data/rate limits, usage, browser-device hashes and current device bindings. A binding can include IP address, MAC address, OpenNDS session token and update time. Treat the complete file as highly sensitive. Do not expose it in support tickets or public repositories.

### Administrator configuration and credential material

- /data/settings.json stores the administrator password hash and encrypted administrator credential, along with portal/provider display settings.
- /etc/openlink/credential.key is the 32-byte AES-256-GCM key used to decrypt the administrator credential. Its directory is created with mode 0700 and the file with mode 0600. Loss of this key can make the encrypted credential unrecoverable; disclosure compromises its confidentiality.
- /data/admin-initial-password is a root-only bootstrap secret while the first administrator password change is required. It should be removed by the successful password-change path.
- /etc/config/openlink can contain management/TLS paths, wireless/portal options and other sensitive configuration. Review and redact before sharing.
- If management TLS is configured manually, its private key is also secret and must remain outside Git and diagnostic archives.

### Free Trial and Provider Pass claims

/data/free_trials.json and /data/provider_pass_claims.json contain hashed browser identifiers and claim times; their access-claim objects may also contain current IP, MAC, OpenNDS session token and quota identifiers. A browser-profile hash is not a hardware identity and can be reset by clearing browser storage.

The append-only Provider Pass history /data/provider_pass_history.jsonl is designed to omit browser IDs/hashes, IP/MAC addresses and session tokens. It records claim/renewal sequence, action, time and relevant policy/allowance metadata. New v2 records use a local SHA-256 event chain; existing v1 records remain an unverified legacy prefix. The chain is tamper-evident, not tamper-proof against a privileged local attacker who can rewrite the whole file. Treat it as operational business data nonetheless.

### Voucher audit history

/data/voucher_history.jsonl stores versioned voucher lifecycle snapshots and a local SHA-256 event chain. It is designed not to store voucher codes, browser hashes, IP/MAC addresses or session tokens. The hash chain is tamper-evident, not tamper-proof against a privileged local attacker who can rewrite the whole ledger. Legacy prefix records are accepted as unverified.

### Payment orders

/data/payment_orders.json stores provider slug, plan key, integer BDT minor amount, currency, idempotency key, status, provider transaction/event IDs, immutable voucher-term snapshot, voucher linkage and timestamps. Do not share this database publicly. Candidate source includes SSLCOMMERZ and direct bKash adapters plus verified voucher fulfilment/reconciliation paths, but the broker is not deployed with merchant credentials and no genuine merchant sandbox acceptance has been completed. Direct Nagad/Rocket adapters are not implemented.

### Logs

Backend logs are written to /tmp/voucher.log with mode 0600. System/OpenNDS logs and diagnostic outputs may still include IP addresses, MAC addresses, voucher metadata, session identifiers or error context. Treat them as sensitive until reviewed and redacted.

## Access and disclosure

Restrict router root access and management access to authorized operators. When HTTPS management is disabled (the default), authenticated admin traffic remains on HTTP port 7891 and is not transport-encrypted. The guest-subnet filter does not encrypt traffic. The optional separate management HTTPS listener requires an explicitly configured certificate and trusted management network; it has no LuCI setup form.

Never publish or paste:
- credential key bytes, bootstrap password, admin password, TLS private keys or session cookies;
- voucher database/claims files, unredacted client identifiers, session tokens or payment order databases;
- unredacted router backups, config archives, diagnostics or logs.

For support, share only the minimum redacted excerpt needed to reproduce the issue.

## Retention and deletion status

There is currently no automated retention, expiry or off-router replication policy for voucher audit history and Provider Pass history. Their local files can grow until storage pressure occurs. The payment-order database is capped by application validation at 5,000 records; this is a storage safety bound, not a retention policy. The voucher and claim databases have their own product lifecycle behavior, but no unified privacy deletion workflow is provided.

Do not invent an age-based deletion period or delete operational history ad hoc. Before deploying to customers, the operator must define:
1. purpose and retention period for vouchers, claim bindings, audit events and payment records;
2. legal/accounting retention needs for paid orders and refunds;
3. a secure off-router backup/replication destination and recovery test;
4. a deletion/erasure procedure that respects legal holds, fraud review and audit integrity;
5. how customers are informed about browser binding and session data.

Any future retention feature must be tested for bounded CPU/RAM/flash usage, failure recovery and integrity before enabling pruning.
