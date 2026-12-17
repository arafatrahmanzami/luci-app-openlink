# Support and incident response

## Initial triage

For each issue, record:
- date/time and timezone;
- exact firmware/build, OpenLink backend/LuCI/meta versions, OpenNDS version and package manager;
- whether the symptom is reproducible and the smallest controlled sequence;
- affected feature (voucher, Trial, Provider Pass, portal, admin, quota, payment display, package upgrade);
- exact error text and relevant redacted log lines.

Separate source-confirmed behavior from router observations. A successful build or unit test is not proof of runtime behavior on the MIR3.

## Evidence preservation

Before troubleshooting anything that could alter state, preserve:
- relevant current UCI excerpts and their hashes;
- /data databases and append-only histories;
- audit verification result and an original copy of the ledger;
- ndsctl status and relevant OpenNDS logs;
- nft -a list table inet openlink_quota output, if present;
- service logs, /tmp/voucher.log, memory/filesystem snapshots;
- exact package filenames, hashes, signatures and solver-simulation output;
- the existing known-good backup and rollback package set.

Keep originals private and unchanged. Never delete a corrupt line, reset a quota counter, recreate an nftables table, rotate a history file or overwrite a backup to make a diagnostic green. Do not reboot before preserving volatile evidence unless continued operation is an immediate safety concern.

## Redaction

Before sharing support material, remove:
- administrator passwords, initial bootstrap passwords, credential key contents and TLS private keys;
- cookies, FAS secrets, OpenNDS session tokens and payment secrets/signatures;
- voucher codes, browser IDs/hashes, IP and MAC addresses, customer names/phone/email/payment references;
- unrelated UCI configuration, Wi-Fi keys and public-network details.

Use stable placeholders such as CLIENT_A, VOUCHER_A and ORDER_A so events can be correlated without exposing the original values. Do not share raw /data archives or full config backups.

## Incident categories

### Authentication or portal outage

Preserve OpenNDS status, service state, FAS configuration excerpt, the exact client error and redacted logs. Do not disable OpenNDS enforcement or bypass the captive portal as a workaround. Verify whether the issue is FAS reachability, authentication rejection, client identity binding or session expiry.

### Quota exhaustion or unexpected Internet access

Capture nftables quota state, client mapping, voucher/access-claim record, OpenNDS authenticated-client state and timestamps. A packet drop is not proof of OpenNDS deauthentication. Do not re-add a quota or reset its byte counter until the durable owner record and active sessions are reconciled.

### Audit integrity failure

Preserve the original voucher JSONL ledger, its file metadata, the audit verification output, voucher database and logs. The local hash chain is tamper-evident, not a trusted remote anchor. Do not silently truncate or regenerate it; recovery must preserve the original and document the integrity gap.

### Suspected payment discrepancy

A pending order is not a paid order. Provider-specific callbacks are not enabled in the current build; the adapter registry is intentionally empty and automatic voucher fulfillment is disabled. Preserve the order ID, amount/currency, provider correspondence and redacted logs. Do not issue a voucher or edit the order database based solely on a screenshot or customer statement. A future provider integration must obtain authoritative server-side transaction status.

### Package/firmware incident

Preserve exact signed/unsigned package copies and hashes, package-manager logs, current package database, firmware/kernel/ABI inventory, conffile hashes and free-space evidence. Do not force installation with trust bypass or install an artifact from a different firmware/ABI. Compare against a verified rollback set and obtain explicit approval before any transaction.

## Escalation and closure

Escalate any suspected credential exposure, audit tampering, unauthorized Internet access, unexpected firewall change, data loss or payment mismatch. Keep the original evidence, record every operator action and do not claim resolution until the affected feature is retested in the target environment.

A ticket may be closed as source-fixed only when the regression test and CI run are identified. A MIR3 runtime issue requires an actual controlled router test and recorded result. A release/installation issue additionally requires exact firmware ABI, package trust, solver and rollback evidence.
