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

### Optional identity verification and consent records

The following files are created only when the corresponding optional identity features are used. They live under `/data`, are written atomically with mode `0600`, and rely on the existing root-only `/etc/openlink/credential.key` for purpose-separated HMAC digests.

- `/data/device_identity_bindings.json`: Google/Facebook account bindings. Each record stores the factor name, a site-keyed provider-subject digest, the logical OpenLink device hash, first-bound/last-verified timestamps and expiry. It does not store email, profile data, OAuth tokens or a raw provider subject. Records expire after 365 days from the last successful verification and are refreshed on a later successful verification; maximum 512 records.
- `/data/device_identity_signals.json`: optional weak browser/DHCP signals. Each record stores factor name, the observed client MAC, a keyed digest of the approved coarse signal fields, update time and expiry. It does not store raw browser attributes, DHCP vendor/user classes or requested-option strings. Records expire after seven days; maximum 256 records. MAC remains personal/device-associated data and the file must be protected accordingly.
- `/data/device_identity_signal_consents.json`: per-MAC DHCP signal consent record. It stores only a keyed MAC digest, grant time and expiry, not a raw MAC or the guest's browser ID. Consent expires after 30 days; maximum 256 records. Browser-environment collection requires an explicit portal action on each submission and is not used as a persistent browser identifier.
- Pending DHCP lease characteristics are held only in process RAM (maximum 128 clients, maximum ten minutes) until the same guest's active FAS session explicitly grants DHCP consent. Before consent, no raw DHCP field or digest is written to disk. After consent, only the keyed digest is persisted and the raw observation is removed from the pending buffer.
- `/data/device_identity_reviews.json`: bounded administrator review queue (maximum 200 records, at most 100 pending, 15-minute deduplication window, 30-day record retention). It records feature, reason, selected policy, a boolean indicating whether a browser signal was present, optional client MAC/IP, status, timestamps and the administrator's review note. It does not contain raw browser/DHCP attributes, OTP values, phone numbers or provider tokens.

SMS phone numbers, OTPs, OAuth authorization state/nonces/tokens and unfinished provider flows are held only in the hosted broker's bounded in-memory flow store, with a ten-minute flow expiry. Broker restart invalidates unfinished flows. Phone values and tokens are not written to broker order storage or logs. The router receives only the verified factor and a site-keyed subject digest; the router's transient proof store is also bounded and tied to the FAS session, client IP and OpenNDS-observed MAC.

The portal provides a separate provider-consent control and a weak-signal consent control. Weak-signal collection can be skipped. The collapsed Privacy choices panel remains available after an administrator disables collection or changes identity mode. A successful withdrawal removes that MAC's DHCP consent, any pending RAM-only DHCP observation and saved browser/DHCP weak-signal records. It does not delete Google/Facebook account bindings or payment/audit history; those have separate identity/account and legal/business retention considerations. A deletion/erasure request for account bindings must be handled through an authorized administrator process; there is no general self-service account-binding erasure workflow yet.

These are implementation retention bounds, not a legal conclusion that a particular retention period is appropriate. Before deployment, the operator must provide a suitable notice, document purpose/lawful basis and retention, and obtain any legally required guardian consent for children's personal data.

### Voucher audit history

/data/voucher_history.jsonl stores versioned voucher lifecycle snapshots and a local SHA-256 event chain. It is designed not to store voucher codes, browser hashes, IP/MAC addresses or session tokens. The hash chain is tamper-evident, not tamper-proof against a privileged local attacker who can rewrite the whole ledger. Legacy prefix records are accepted as unverified.

### Payment orders

/data/payment_orders.json stores provider slug, plan key, integer BDT minor amount, currency, idempotency key, status, provider transaction/event IDs, immutable voucher-term snapshot, voucher linkage and timestamps. Do not share this database publicly. Candidate source includes six provider adapters with mocked contract tests, but the hosted broker has not been provisioned for a genuine merchant sandbox end-to-end acceptance run. Some providers publish test environments; the remaining blocker is the absence of a configured and exercised account-specific integration, not a claim that every provider lacks a sandbox. Direct Nagad/Rocket API adapters remain unimplemented pending provider-issued contracts.

### Manual wallet requests and archive

The manual bKash/Nagad/Rocket workflow is separate from provider-verified hosted checkout. Customer-supplied transaction references, payer phone numbers and screenshots are claims, not settlement proof. An authenticated operator must independently verify the merchant-side transfer before approving a request and issuing its voucher.

- `/data/manual_payment_requests.json` is the active queue. It may contain the request ID, plan and voucher-term snapshot, BDT amount/channel, transaction reference, payer phone, client IP/MAC, status/review note and a SHA-256 hash of the customer cancellation code. The raw cancellation code is not stored. The file is atomically written with mode `0600`; application limits are 2,000 records and 4 MiB. Pending requests have a 24-hour expiry, applied lazily when the store is next read or changed; no polling daemon is used.
- `/data/manual_payment_archive.json` is a separate atomic mode-`0600` file. Only terminal requests (approved, rejected, cancelled or expired) can be moved. Pending, under-review and approval-in-progress requests remain active. The archive is capped at 10,000 records and 16 MiB; reaching either limit fails closed and does not overwrite older history.
- Archiving is explicit and authenticated in the administrator Requests page. The archive is saved before the active queue is compacted. A retry reconciles by request ID if the archive save completed but the active-queue save did not. Archived transaction-reference digests are checked when new requests are created, so a moved or privacy-redacted reference cannot be submitted again as a duplicate.
- Full archived request details are retained for 90 days from the archive timestamp. A startup retention pass and a single low-frequency 24-hour worker redact expired details even if nobody opens the admin archive; archive view/export and customer status lookup also perform a catch-up pass. Redaction clears the raw transaction reference, payer phone, client IP/MAC, cancellation-token hash and review note. It retains amount, currency, channel, plan/voucher specification, status, timestamps, voucher ID and a SHA-256 reference digest for duplicate prevention. The digest is not encryption or proof of settlement. After redaction, customer tracking/cancellation credentials no longer work.
- The authenticated archive view returns the latest 100 records; JSON export includes the full archive and excludes cancellation-token hashes. Exports can still contain payer/client details during the 90-day window; protect them as sensitive business records.
- The active queue and local archive limits are safety bounds, not authority to delete records. The local archive still fails closed at 10,000 records / 16 MiB and does not silently prune or overwrite business history. When a broker connection is configured, startup and daily maintenance also sends a complete archive snapshot to the hosted broker; the router encrypts the JSON with AES-256-GCM before upload, so the broker stores ciphertext only. The broker keeps up to 30 full snapshots per site with private directory/file modes. This remote mirror is a backup, not a reason to delete the local archive.
- The admin Payments page also has a manual backup action and a preview-first remote restore. Restore imports only validated completed archive-history records, skips identical duplicate IDs, rejects conflicting IDs/reference digests and collisions with active manual requests, and never recreates payment orders, pending requests, cancellation credentials or voucher entitlements.
- `/data/manual_payment_history.jsonl` receives request lifecycle, archive and PII-redaction events with mode `0600`. It is a local append log, not a cryptographically tamper-proof ledger; a privileged root user can rewrite local files. Storage use must be monitored and the log must be included in the operator's protected backup plan.

The 90-day detail period is a conservative project default for the source implementation, not a legal/accounting determination. Before real customer use, the responsible business operator must review the period against applicable payment, tax, dispute, fraud and privacy obligations and adjust the policy if required. Local archive summaries are not auto-deleted when capacity is reached. The broker mirror rotates old backup snapshots only after a newer complete archive snapshot has been durably stored; every retained snapshot is a full archive, not a partial set of records. Preserve the site HMAC key securely: the archive-encryption key is derived from it, and rotation without retaining the old key makes previous snapshots undecryptable. The separate provider credential master-key file must also be backed up securely; losing it makes stored merchant credentials unrecoverable.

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

Manual-payment requests now have a defined source-level archive lifecycle: terminal records can be moved to a bounded protected archive, details are redacted 90 days after archival on access/export, and an authenticated full JSON export is available. The active queue is capped at 2,000 records / 4 MiB; the archive at 10,000 records / 16 MiB. Both limits fail closed. No archive-summary deletion, archive import/restore operation or automatic off-router replication is implemented. The operator must keep a verified protected export before the local archive approaches its cap.

Voucher audit history and Provider Pass history still have no automated retention, expiry or off-router replication policy; their files can grow until storage pressure occurs. The payment-order database is capped by application validation at 5,000 records; this is a storage safety bound, not a retention policy. The voucher and claim databases have their own product lifecycle behavior. Optional weak-signal consent withdrawal is implemented, but there is no unified privacy deletion workflow for voucher, payment, account-binding and permanent audit history.

The 90-day manual-payment detail period is a project default only. The responsible business operator must review it against applicable legal, tax/accounting, payment-dispute, fraud and privacy requirements before customer deployment. Do not infer that 90 days satisfies statutory retention or chargeback requirements. Do not delete operational history ad hoc.

Before deploying to customers, the operator must define:
1. purpose and retention period for vouchers, claim bindings, audit events, payment records and archived manual requests;
2. legal/accounting retention needs for paid orders, reversals, disputes and refunds;
3. a secure off-router backup/replication destination, encryption/access controls and restore test;
4. a deletion/erasure procedure that respects legal holds, fraud review and audit integrity;
5. how customers are informed about browser binding, payment request data and tracking-code expiry.

Any future retention/pruning feature must be tested for bounded CPU/RAM/flash usage, failure recovery and archive integrity before enabling pruning.
