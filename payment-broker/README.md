# OpenLink hosted payment broker

This is a separate HTTPS service. It keeps all merchant API credentials and public provider callbacks away from the MIR3 router. The router calls the broker outbound over HTTPS using a site-specific HMAC key. Each order is pinned to one provider ID; status reconciliation and refunds always use that original provider.

## Implemented in this module

- Provider registry with independently optional SSLCOMMERZ, direct bKash, PayStation hosted aggregation, shurjoPay hosted checkout, PortPos v2, aamarPay hosted checkout and direct Rocket Bill Pay TrxID verification.
- PayStation hosted checkout exposes the merchant-enabled bKash, Nagad, Rocket, Upay and card channels through one PayStation provider account. OpenLink verifies its invoice, merchant reference, BDT amount, provider transaction ID and returned payment method through the merchant-ID-header server-side status API. The public API status probe verifies reachability only; the merchant password is exercised when /initiate-payment creates a hosted session.
- PayStation's public API documents a generic refund transaction status but not a merchant refund-initiation endpoint or a confirmed refund-amount field. OpenLink does not initiate or automatically confirm PayStation refunds; these remain manual merchant-portal operations.
- shurjoPay hosted checkout obtains a short-lived API token, starts the provider-hosted payment and verifies the provider order server-to-server. It binds provider order ID, OpenLink transaction ID, BDT amount, payable amount and received amount; both payable and received must equal the full order amount. The public API reviewed does not document a complete refund initiation/status flow, so refunds remain merchant-portal/manual.
- PortPos v2 creates a hosted invoice using its timestamped Bearer authentication and pins the returned invoice ID to the original order. An authenticated invoice-read request checks invoice ID, merchant reference, exact BDT amount/currency and gateway APPROVED status with an approval code. PortPos IPN and browser return fields are only lookup hints; the broker queries the original invoice. PortPos documents a refund-request endpoint, but OpenLink keeps refunds manual because the reviewed invoice-read response does not establish a reliably confirmed final refund amount/status.
- aamarPay uses JSON hosted checkout and the documented Search Transaction API. The broker checks the store identity, exact merchant transaction ID, BDT amount/currency and success status code `2` with `Successful` text before fulfilment. Status `0` remains pending; `3` (expired) and `7` (failed) become terminal failures. Its setup probe is reachability-only and does not prove the merchant keys; live activation still requires a provider-verified sandbox order. The reviewed public API does not document a complete refund-status lifecycle, so refunds remain manual.
- **Rocket Bill Pay** is implemented as a direct bill-reference / TrxID verification workflow, separate from Rocket merchant-present Mobile Pay and from aggregator-hosted Rocket channels. OpenLink pins a credential version, creates a DBBL-profiled bill number, stores it with the order, displays the DBBL-issued Biller ID and exact BDT amount, then accepts the customer's TrxID. The broker maps the order's bill number, TrxID, Biller ID and amount into the configured DBBL status-query request. It only accepts an explicit configured paid state with an exact amount and echoed biller ID, bill number and TrxID; unmatched, pending, failed, unknown, timed-out or reused Trxn IDs never issue a voucher. Customer PINs and OTPs are never requested or stored.
- Rocket's actual bank wire contract is not assumed. Sandbox/live profiles are encrypted with merchant credentials and explicitly map the DBBL HTTPS endpoint, request format, bill-number prefix/length/alphabet, amount units, request/response field names, authentication placement and status values from the bank-issued guide. The source's default allowlist is restricted to DBBL-owned domain suffixes. The read-only setup probe uses a generated nonexistent bill/TrxID and requires the configured not-found state; it tests connectivity/authentication only, not payment acceptance. Live mode remains gated on a verified sandbox payment tied to the exact credential fingerprint. Refunds/reversals remain manual until DBBL supplies an authoritative final-refund API contract.
- Site-authenticated, signed order creation and status lookup; provider ID is stored with every order.
- Immutable BDT integer-paisa amounts and voucher-term snapshots.
- Idempotent order creation keyed by the local OpenLink order ID.
- Hosted customer checkout page; payment details are entered only on the provider's hosted page.
- SSLCOMMERZ hosted-session creation, public IPN handling and mandatory server-side transaction validation.
- PayStation hosted checkout and `POST /ipn/paystation`. The provider IPN is unauthenticated; OpenLink treats its invoice number only as a lookup hint and re-queries the order through the authenticated merchant-ID-header status API before updating payment state.
- shurjoPay `get_token`, `secret-pay` and `verification` lifecycle. Browser return is navigation only; the broker verifies the stored provider order ID server-to-server.
- PortPos `POST /payment/v2/invoice`, authenticated `GET /payment/v2/invoice/{invoice_id}` and `POST /ipn/portpos`. The notification handler queries the original invoice using the order-pinned credentials; it never trusts the IPN body as payment proof.
- aamarPay `POST /jsonpost.php` and authenticated-credential Search Transaction `GET /api/v1/trxcheck/request.php`; success/fail/cancel POSTs are supported as return navigation, and the broker verifies the order through the search API.
- Direct bKash v1.2.0-beta Tokenized Checkout without-agreement flow (mode 0011): private token grant/refresh, one-time hosted checkout, server-side execute/payment-status verification and full-refund initiation/status lookup. bKash's official merchant plugin documents Tokenized - Without Agreement under v1.2.0-beta; the demo portal separately lists Tokenized Checkout v2, which requires an Agreement ID. This adapter does not implement that v2 product. Merchant accounts provisioned for another product/version need a separate tested adapter.
- Exact provider, order/invoice, transaction, amount and currency checks before voucher fulfilment.
- Full refunds are reconciled against the original provider references. An ambiguous bKash refund outcome is held for manual merchant review; it is not automatically retried.
- Atomic private JSON persistence and a single-instance file lock.

The OpenLink router integration includes an outbound signed HTTPS client, provider-specific administrator payment plans, a customer checkout page at `/payment`, a hosted-checkout redirect and a return/status flow. The router fetches authenticated broker status and invokes the existing one-time voucher fulfilment path only for a provider-verified order. The broker never connects to the router or issues the voucher.

## Optional identity verification services

The broker now has server-side identity-verification routes for Twilio Verify SMS, Google OpenID Connect and Meta/Facebook Login. Provider secrets remain exclusively in the hosted broker environment. The router authenticates its broker requests with the existing per-site HMAC key; verified provider subjects are returned only as a site-keyed HMAC digest. The broker does not return account email, phone number, OAuth tokens or profile fields.

Configure only the providers that the hotspot operator intends to offer:

- **SMS:** Twilio Verify. Configure an API Key SID, API Key secret and Verify Service SID. The customer phone number is sent to Twilio over HTTPS in E.164 format; Twilio generates and checks the one-time code. The broker limits new verifications per phone and per router client IP, and limits code attempts per flow.
- **Google:** register an OAuth web client and set the exact redirect URI to `https://pay.example.com/identity/google/callback`. The broker requests only the `openid` scope, validates the ID-token RS256 signature against Google's published signing keys, and checks issuer, audience, expiry, nonce and state. It does not request email or profile information.
- **Facebook:** register a Meta Login app and set the exact redirect URI to `https://pay.example.com/identity/facebook/callback`. The broker validates the access token with Meta's `debug_token` endpoint, verifies the returned user ID with the Graph API and `appsecret_proof`, and requests only `public_profile`. It does not request email, friends, pages or unrelated profile fields.

Google and Facebook additionally require a preauthenticated-client walled garden. OpenNDS 11.2 uses walledgarden_fqdn_list and walledgarden_port_list and requires dnsmasq-full with nftset support. The router package installs the explicit helper /usr/libexec/openlink-identity-walledgarden enable|disable|status; it is never run during installation. The helper preserves existing list entries and records only the entries it adds. The router backend independently checks the installed dnsmasq feature set and required provider/broker FQDNs before creating an OAuth flow, failing closed if they are unavailable.

OAuth state, nonce, SMS phone number and provider token are held only in bounded in-memory flows with a ten-minute expiry. A broker restart invalidates unfinished flows. No OTP, phone number, OAuth access token, email or raw provider subject is written to broker order storage or logs. Each site receives an HMAC digest derived with its own site key, so the same account is not represented by a cross-site stable identifier.

These routes do not become active merely because the code is present. The relevant provider credentials and exact callback registrations must be configured on the hosted broker. Use test accounts first. The hotspot operator must provide a clear, voluntary notice and obtain any required guardian consent before processing children's phone or account data. An account/phone proof means control of that account or phone at verification time; it is not hardware identity and does not independently prove a physical device.

## Nagad and Rocket status

**Via SSLCOMMERZ hosted checkout — supported conditionally, not yet merchant-accepted.** SSLCOMMERZ's current public merchant information lists Nagad and Rocket among its standard payment channels, and its December 2026 campaign also names both among participating wallet/MFS partners:
- https://sslcommerz.com/pricing/
- https://campaign.sslcommerz.com/year_end_2026/index.html

OpenLink now supports SSLCOMMERZ's documented `multi_card_name` hosted-checkout filter. The selector accepts comma-separated allowlisted identifiers within the provider's 30-character limit; LuCI permits any distinct allowlisted combination that fits and keeps sandbox/live values separate. The filter is included in the keyed credential-version fingerprint and original order routing. Changing the sandbox selection invalidates the previous sandbox acceptance; live activation requires the same filter as the provider-verified sandbox order. Leaving the filter empty leaves the provider's merchant-enabled gateway list unfiltered. This makes mobile-banking methods, potentially including Nagad/Rocket, selectable only when the merchant account has those methods enabled; it does **not** prove account availability or settlement.

The broker now captures SSLCOMMERZ's documented `card_type` validation field as non-authoritative `payment_channel` metadata, persists it with the order, and returns it in the signed site-order status response. The field is for audit/display only. Voucher fulfilment still requires the authenticated SSLCOMMERZ validation API to confirm the exact stored order, transaction, BDT amount and currency. It never marks a payment successful by itself.

Before describing either channel as accepted by a deployment, the merchant's authorised representative must obtain SSLCOMMERZ confirmation that Nagad and Rocket are enabled for that account, run a separate hosted-checkout sandbox purchase for each channel, and confirm that the provider validation response identifies the expected channel. Refund/reversal behaviour and settlement reports must also be checked against the account's terms. Each such order remains an `sslcommerz` order, not a direct `nagad` or `rocket` adapter.

**Direct Nagad — adapter not implemented.** Nagad's provider-specific merchant integration contract is not available in the public developer material reviewed. Community examples are not authoritative implementation contracts. A direct adapter needs the current Nagad-issued specification for the authorised merchant, including exact sandbox/live hosts, request and response schemas, cryptographic algorithms and key formats, callback authentication, transaction-status query, retry/timeout behaviour, and refund/reversal semantics. Do not guess or copy reverse-engineered endpoints.

**Direct Rocket Bill Pay — workflow and contract-mapped adapter implemented; DBBL acceptance pending.** The public Merchant Pay description below is a different product and is not used by this adapter:
- https://www.dutchbanglabank.com/rocket/merchant-payment.html

The Rocket Bill Pay code supports an order-bound customer TrxID submission and authenticated server-side bill-status query. A customer-supplied TrxID, screenshot, SMS or IVR confirmation is not treated as proof. The implementation requires the DBBL-issued Biller ID, unique bill-number rules and an encrypted contract mapping for the exact request/response protocol. The public RISE guide and DBBL biller directory are discovery references only; they do not supply an authoritative DBBL wire contract. An authorized merchant representative must obtain the current DBBL Bill Pay guide, sandbox endpoint and test credentials, then populate the mapping from that guide. If DBBL uses a protocol feature not supported by the current JSON/form mapping profile (for example XML, detached signatures or payload encryption), that feature requires a reviewed adapter extension before any test or live traffic.

The Rocket Bill Pay setup probe is a read-only lookup of a deliberately non-existent bill/TrxID and is not payment acceptance. The adapter has mocked contract tests, but has not passed a genuine DBBL merchant sandbox checkout. Live activation remains blocked until a provider-verified sandbox payment is linked to the exact sandbox credential version. Automatic refund/reversal is not implemented because the authoritative DBBL lifecycle is not yet available; reconcile such cases manually under the merchant agreement.

**Direct Nagad — adapter not implemented.** Nagad's provider-specific merchant integration contract is not available in the public developer material reviewed. Community examples are not authoritative implementation contracts. A direct adapter needs the current Nagad-issued specification for the authorised merchant, including exact sandbox/live hosts, request and response schemas, cryptographic algorithms and key formats, callback authentication, transaction-status query, retry/timeout behaviour, and refund/reversal semantics. Do not guess or copy reverse-engineered endpoints.

Until account-specific sandbox acceptance has passed, direct Nagad and the new Rocket Bill Pay route must remain clearly marked **unverified** in deployment status. Aggregator wallet channels remain aggregator payments and do not imply direct wallet API integrations.

**Google Pay and Apple Pay.** These are PSP/acquirer-dependent wallet methods, not standalone OpenLink settlement rails. Google requires an existing PSP to process Google Pay transactions and merchant/domain production approval. Apple's current published country list does not include Bangladesh. Keep both hidden unless a named acquirer/PSP confirms the merchant's country/entity, BDT processing, domain eligibility, API contract and production acceptance in writing.

**Bangla QR.** Bangladesh Bank's EMV Merchant-Presented QR standard requires participation by the merchant's acquirer/issuer/processor ecosystem. Automatic voucher issuance requires the acquirer's/PSP's merchant QR generation and authenticated transaction-status/reconciliation contract. A static QR image, screenshot, SMS, customer receipt or entered reference remains manual-review evidence, never settlement proof.

## Requirements

- Go 1.27 or later.
- A public DNS name and valid TLS certificate for the broker.
- For each enabled gateway, an approved merchant account and the gateway's authorized sandbox/live API credentials.
- A legally authorized adult/business representative must handle merchant onboarding, contracts, KYC and production credentials. Credentials belong only on the hosted broker, never on the router, repository, chat or CI artifacts.
- Do not use live mode until each enabled merchant account has passed its own sandbox, callback, status, refund and reversal acceptance tests.

## Rocket Bill Pay merchant contract profile

The admin Payments screen has a separate **Rocket Bill Pay** provider form for sandbox and live:
- DBBL-issued Biller ID.
- API User ID and API password.
- Auth username and password.
- Non-secret contract-mapping JSON.

The credential fields are write-only and stored in the provider-config AES-GCM envelope. The order pins the selected environment and credential-version ID. Blank credential inputs preserve the existing value. Do not put passwords, keys or tokens into the JSON profile.

The following is a **schema template only**, not a DBBL request example. Replace every field and status value with the exact names and semantics in the authorized current DBBL merchant guide:

```json
{
  "endpoint_url": "https://<DBBL-issued-host>/<DBBL-issued-status-path>",
  "request_method": "POST",
  "request_format": "json",
  "response_format": "json",
  "bill_number_prefix": "OL",
  "bill_number_length": 30,
  "bill_number_alphabet": "alphanumeric",
  "amount_format": "decimal_string",
  "response_amount_format": "decimal_taka",
  "auth_mode": "http_basic",
  "request_fields": {
    "biller_id": "<exact request field>",
    "bill_number": "<exact request field>",
    "amount": "<exact request field>",
    "trx_id": "<exact request field>",
    "api_user_id": "<exact request field>",
    "api_password": "<exact request field>"
  },
  "response_fields": {
    "status": "<exact response field or dotted JSON path>",
    "amount": "<exact response field or dotted JSON path>",
    "biller_id": "<exact echoed field>",
    "bill_number": "<exact echoed field>",
    "trx_id": "<exact echoed field>",
    "validation_id": "<optional unique verification reference>"
  },
  "success_values": ["<exact final-paid code>"],
  "pending_values": ["<exact pending code>"],
  "not_found_values": ["<exact not-found code>"],
  "failure_values": ["<exact terminal failure code>"]
}
```

The profile must explicitly set `request_method` to `POST` or `GET` and `response_format` to `json`. JSON and URL-encoded form requests are supported; GET is accepted only with URL-encoded query fields, while POST carries the selected body encoding. Prefer POST unless DBBL's issued guide requires GET, because GET places mapped credential values in the URL query string. The response is currently JSON; XML or signed/encrypted payload formats require a reviewed adapter extension. Supported amount formats are decimal string, decimal number, integer paisa or whole-BDT integer. Supported authentication placement is HTTP Basic, request-body fields or two dedicated HTTP headers. For HTTP Basic and header modes the request-fields mapping need not contain auth username/password; for body-field mode it must include both. The current bill-number profile requires a total length from 8 to 30 characters, a configured prefix and alphabet, with at least six random suffix characters. Use the exact bill-number rules from DBBL rather than copying the sample. Only HTTPS hosts beneath `dutchbanglabank.com` or `dbbl.com` are accepted by this build; another host named in an official DBBL guide requires a reviewed source allowlist change.

The setup probe checks only that the configured endpoint/auth mapping returns the configured not-found result for a random nonexistent bill reference. It is not a payment and does not satisfy sandbox acceptance. A real test bill payment and a provider-confirmed status query are required before the exact sandbox credentials can be accepted for live-mode gating.

## Configuration

The broker can start with **no merchant providers configured**. Merchant credentials are entered later from the authenticated OpenLink LuCI payment-provider setup screen, when the operator is ready to configure or enable a provider. They are not environment variables.

The service requires a separate 32-byte encryption key for provider credentials. Generate it once on the broker host and keep it outside the persistent data volume:

    umask 077
    openssl rand -out provider-config.key 32
    sudo chown 65532:65532 provider-config.key
    sudo chmod 0400 provider-config.key

Mount this file read-only at `/run/secrets/provider-config.key`. Configure:

```dotenv
PAYMENT_BROKER_LISTEN_ADDR=:8443
PAYMENT_BROKER_PUBLIC_URL=https://pay.example.com
PAYMENT_BROKER_STORE_PATH=/var/lib/openlink-payment-broker/payment-broker.json
PAYMENT_BROKER_PROVIDER_CONFIG_PATH=/var/lib/openlink-payment-broker/providers.enc
PAYMENT_BROKER_TLS_CERT=/run/secrets/tls.crt
PAYMENT_BROKER_TLS_KEY=/run/secrets/tls.key
PAYMENT_BROKER_CREDENTIAL_KEY_FILE=/run/secrets/provider-config.key

OPENLINK_SITE_KEYS=mir3-lab=REPLACE_WITH_64_OR_MORE_HEX_CHARACTERS
OPENLINK_SITE_RETURN_URLS=mir3-lab=http://192.168.254.1:7891/payment/return
```

The provider configuration uses envelope version 2 and AES-256-GCM with a fresh nonce for each write and authenticated associated data. The encryption key is not stored beside the ciphertext. The encrypted file is created with mode `0600`; its temporary write is synced before atomic replacement. Its parent directory must be mode `0700` or stricter; the broker refuses to load or write credentials from a group/world-accessible directory. The Docker image prepares the data directory with mode `0700`; bind-mounted host directories must have the same restriction. Back up the encrypted configuration and matching key separately in protected storage. Losing or replacing the key makes existing provider credentials unrecoverable; restoring ciphertext without the matching key must fail closed.

Sandbox and production credentials are separate credential sets for each provider. They are tested against their own provider endpoint and are never copied between environments. An order stores its immutable provider environment and a keyed HMAC-SHA256 credential-version fingerprint. The HMAC subkey is derived with domain separation from the separate 32-byte broker credential master key; it is never stored with orders or returned by an API. An order database leak alone therefore cannot be used for offline guessing of merchant credential values. All referenced credential versions remain inside the AES-GCM encrypted credential envelope, allowing callbacks, transaction reconciliation and refunds for existing orders to use the exact merchant credentials originally used after an environment switch or credential rotation. The broker retains at most 32 credential versions per provider and fails closed before accepting a further rotation; it never silently deletes an old version. Sandbox acceptance is bound to a digest of the exact sandbox credential set only. Changing sandbox credentials clears acceptance and requires a new sandbox checkout/callback/status test; changing production credentials does not invalidate sandbox acceptance. Live activation requires a saved, checked live credential set and an accepted sandbox credential set.

The order store schema requires versioned provider references for orders created after this configuration system is enabled. Orders created by older environment-variable deployments do not contain these references and are deliberately refused for automatic callback validation or refunds; reconcile and close any legacy in-flight orders with the merchant before enabling the new broker. Do not silently fall back to whichever credentials happen to be active.

From LuCI, an authenticated administrator must use HTTPS to submit credentials. The router forwards them to the broker over HTTPS using that site's signed HMAC request. The router never writes merchant credentials to UCI or its payment-broker connection file. The broker tests the provider credentials before saving; provider secrets are never returned by status APIs or written to logs. Empty secret fields during an update retain the existing value. Disabling a provider prevents new orders but retains its encrypted configuration and adapter for reconciliation of existing orders.

Sandbox mode can be enabled after its credential check. To record sandbox acceptance, the authenticated broker handler now requires an existing order for that provider in the `sandbox` environment, tied to the exact keyed fingerprint of the currently saved sandbox credentials, with a non-empty provider validation ID and final `verified` state. Pending, risk-review, failed, cancelled, refunded, refund-pending, live-environment or different-credential orders do not qualify. The proof order ID and credential fingerprint are encrypted with the provider configuration. The UI checkbox is only an operator confirmation; it cannot create acceptance by itself. The broker also rechecks that exact proof order before enabling live mode. Legacy checkbox-only acceptance records are invalidated on load while preserving the encrypted merchant credentials.

This gate proves that at least one matching sandbox checkout reached provider-verified status. It does not establish merchant approval, contract eligibility, refund/reversal acceptance, settlement readiness, production callback reachability or legal authority to operate. Complete the provider's current merchant onboarding and acceptance process before live use. Merchant registration, contracts, identity checks and production credentials must be handled by an appropriately authorized adult/business representative. Never place merchant secrets in source control, CI, router config, chat or ordinary environment files.

The old `SSLCOMMERZ_*` and `BKASH_*` environment variables are no longer used to configure providers. Configure sandbox and production credentials independently in the LuCI provider setup form; select the environment whose credentials you are entering. The selected environment becomes active (or remains disabled if its enable checkbox is clear).

Each site key must be at least 32 random bytes. Use different keys per site and environment. The key authenticates that router site; it is not a payment-provider credential.

## HTTPS deployment

The service terminates TLS itself. Mount a certificate and private key readable only by the service. Expose the configured listener on the public HTTPS port via a firewall/NAT mapping that preserves TLS. Do not publish the service over plaintext HTTP. The container example stores the database in a persistent volume and runs as a non-root user.

    docker build -t openlink-payment-broker:dev -f payment-broker/Dockerfile .
    docker run --detach --name openlink-payment-broker --restart unless-stopped       --publish 443:8443       --volume openlink-payment-data:/var/lib/openlink-payment-broker       --mount type=bind,src=/secure/path/tls.crt,dst=/run/secrets/tls.crt,readonly       --mount type=bind,src=/secure/path/tls.key,dst=/run/secrets/tls.key,readonly       --mount type=bind,src=/secure/path/provider-config.key,dst=/run/secrets/provider-config.key,readonly       --env-file /secure/path/openlink-payment-broker.env       openlink-payment-broker:dev

Before exposing it publicly, restrict access to the persistent data volume and secret files, configure a firewall, verify certificate renewal, backups, monitoring and restore procedures, and run the full provider sandbox acceptance. The current JSON store intentionally supports only one broker process/instance; do not scale horizontally or run active-active replicas against the same file.

## Router-to-broker API

The router signs the exact request using HMAC-SHA256. The canonical message is:

    unix_timestamp
    nonce
    HTTP_METHOD
    URL_ESCAPED_PATH
    hex(SHA256(request_body))

Headers:

- X-OpenLink-Timestamp: Unix seconds, within three minutes of broker time.
- X-OpenLink-Nonce: random URL-safe nonce, 24–96 characters.
- X-OpenLink-Signature: lowercase hex HMAC-SHA256 digest.

The site return URL is an operator-configured portal URL. Example for the MIR3 voucher network: `mir3-lab=http://192.168.254.1:7891/payment/return` (the current captive-portal listener is on TCP 7891). The browser redirect is only a navigation aid; it never proves payment. The router independently checks the signed broker order status.

Endpoints:

- POST /v1/sites/{site}/orders: create or retrieve an idempotent hosted checkout order. JSON contains the exact local order ID, provider ID, server-selected plan, amount in paisa, BDT currency and immutable voucher terms. Returns an opaque checkout URL.
- GET /v1/sites/{site}/orders/{order-id}: return site-scoped broker status, transaction ID and validation/risk details. It never accepts a payment status from the router.
- GET /healthz: public liveness only; it does not disclose configured provider names, merchant credentials or order data.
- GET /v1/sites/{site}/admin/providers: signed site-authenticated provider setup status; never returns secret values.
- POST /v1/sites/{site}/admin/providers/{provider}: signed site-authenticated credential save, provider connectivity check and enable/disable operation.
- GET /checkout/{opaque-token} and POST /checkout/{opaque-token}/start: customer checkout.
- POST /ipn/sslcommerz: public SSLCOMMERZ notification; provider API validation is mandatory.
- bKash uses the broker return callback at /return/{opaque-token}; the broker executes and queries the stored bKash payment ID before it can mark the order verified.\n- POST /v1/sites/{site}/orders/{order-id}/refund: signed, site-scoped full-refund request; the broker persists the refund transaction ID before calling SSLCOMMERZ.\n- A signed GET /v1/sites/{site}/orders/{order-id} also reconciles an outstanding refund against the provider status API. Refund processing does not revoke a voucher; OpenLink acts only when the provider reports `refunded`. A provider `cancelled` refund status is held for manual merchant review and cannot be automatically retried or treated as a completed refund.
- GET or POST /return/{opaque-token}: customer-facing return page; the redirect itself is never proof of payment.

The broker's SSLCOMMERZ IPN URL must be entered in the merchant portal and point to the public HTTPS broker endpoint (`https://pay.example.com/ipn/sslcommerz`); the router itself is not an IPN listener. For live refunds, SSLCOMMERZ requires the broker's public IP to be registered in the merchant account. Sandbox and production must use their respective credentials and endpoints.\n\nThe router's client configuration is stored separately at `/etc/openlink/payment-broker.json` with mode `0600`; it contains only the broker HTTPS origin, site ID and site-specific HMAC key. It does not contain SSLCOMMERZ credentials. Use the same site ID/key pair in `OPENLINK_SITE_KEYS` on the broker. The portal plan catalogue is managed through the authenticated `/admin/payments/plans` GET/POST API. It is stored at `/data/payment_plans.json` (mode `0600`).

## Router setup (operator-managed)

Create `/etc/openlink/payment-broker.json` on the router with restrictive permissions (`0600`):

    {"url":"https://pay.example.com","site_id":"mir3-lab","site_key_hex":"<the same site key configured on the broker>"}

Set the broker's `OPENLINK_SITE_RETURN_URLS` to the router's reachable captive-portal address. The router makes only outbound HTTPS requests; do not forward public broker or provider callback traffic to the router.

Configure a plan using the authenticated `/admin/payments/plans` API. Example request body (amounts are paisa, not taka):

    [{"id":"wifi-1h","name":"1 hour","amount_minor":5000,"enabled":true,"voucher_spec":{"name":"1 Hour","duration_minutes":60,"data_limit_mb":0,"upload_limit_kbit":0,"download_limit_kbit":0,"reusable":false,"max_devices":1}}]

The example creates a BDT 50.00 SSLCOMMERZ plan for a 60-minute voucher. For a direct bKash v1.2.0-beta without-agreement plan, add "provider":"bkash"; first configure and credential-check the approved merchant account in the LuCI provider setup screen, then enable the provider on the hosted broker with the matching Checkout v1.2.0-beta product access. Merchant credentials are not configured through environment variables. A zero data or rate limit means unlimited in the current OpenLink voucher model. Plans are disabled unless `enabled` is true. The plan API requires the existing OpenLink administrator session; do not expose it publicly without that authentication.

## Status handling

- pending, initiating, awaiting_payment, initiation_unknown: do not issue a voucher.
- verified: provider validation matched the stored order and risk level was not flagged; eligible for router-side fulfillment.
- risk_review: do not issue automatically; manual merchant review is required.
- failed or cancelled: no voucher.\n- refund processing or an ambiguous/cancelled refund query: existing voucher access remains; an operator must recheck status. Only provider `refunded` transitions to refund fulfillment and voucher revocation.
- Provider validation outage or mismatched data: IPN returns an error; retry after reconciliation. Never treat an API timeout as payment success or failure.

## Test

Run from this directory:

    go test -race ./...
    go vet ./...

Mocked tests do not prove that a merchant account is enabled, public callbacks are reachable, real sandbox settlement works, or a live payment has been received. Complete separate authorized sandbox acceptance runs for each provider before enabling it for production. Rocket Bill Pay's order/TrxID route and contract-mapped adapter are present in source, but the official DBBL Bill Pay guide must be supplied and mapped before real DBBL sandbox traffic. A genuine DBBL sandbox bill payment, authoritative status response and voucher fulfilment run are still required. Direct Nagad remains unavailable pending its provider-issued merchant API guide and sandbox access.


## Owner-operated deployment and merchant credential setup

The router does not need merchant API credentials. Deploy this broker on a separately managed host with a stable public HTTPS hostname, valid TLS certificate, callback-reachable network path and persistent storage. Keep provider callbacks on this host; the MIR3 only makes signed outbound requests.

### Required broker secrets and site pairing

- PAYMENT_BROKER_CREDENTIAL_KEY_FILE: mount a separate, private 32-byte random key file for encrypting providers.enc. Do not place the key bytes in this repository or the .env file. Back up this key securely; losing it prevents decrypting provider credentials.
- OPENLINK_SITE_KEYS: create at least 32 random bytes per site, hex-encode them, and set the exact same Site ID/key pair in the broker environment and LuCI Payments → Hosted broker connection form. The router stores this key in /etc/openlink/payment-broker.json with mode 0600 and never returns it to the browser.
- OPENLINK_SITE_RETURN_URLS: set the matching router payment-return URL for each Site ID. This target is browser navigation only, not payment proof.
- PAYMENT_BROKER_TLS_CERT / PAYMENT_BROKER_TLS_KEY: configure the broker's publicly trusted HTTPS certificate and private key. Callback URLs must be registered with each merchant provider exactly as deployed.
- PAYMENT_BROKER_ARCHIVE_DIR: optional persistent directory for the encrypted manual-payment archive mirror. It defaults beside the broker order store; place it on a separate persistent volume when practical.

Example generation commands for the authorized operator on the broker host (store the output in the owner's password manager; never paste generated output into chat):

```sh
umask 077
openssl rand -hex 32   # use this value for the site HMAC key on both ends
openssl rand 32 > /run/secrets/provider-config.key
chmod 600 /run/secrets/provider-config.key
```

The exact key file path must match PAYMENT_BROKER_CREDENTIAL_KEY_FILE. Environment placeholders in .env.example are documentation only and must be replaced with independently generated secrets before the service starts.

### Entering provider credentials

An authorized merchant owner enters credentials in the authenticated OpenLink administrator Payments page over same-origin HTTPS. The form has separate sandbox/live credential sets for each adapter:

| Adapter | Fields supplied by the merchant owner |
|---|---|
| SSLCOMMERZ | Store ID, Store password, optional merchant-approved multi_card_name |
| bKash | Merchant username, password, App key, App secret |
| PayStation | Merchant ID and merchant password |
| shurjoPay | Merchant username, password, prefix |
| PortPos | App key, secret key |
| aamarPay | Store ID, signature key |

The fields are write-only. Empty secret values preserve the saved value; provider credentials are stored in the broker's encrypted provider store, not in the router's UCI or backend config. Provider setup probes do not count as a genuine payment acceptance test. Configure sandbox first, complete a real provider-hosted test checkout, ensure broker callback and authoritative status lookup succeed, and only then record sandbox proof. Live activation refuses to proceed without a matching verified sandbox order tied to that sandbox credential version.

Do not send merchant usernames/passwords, API keys, PINs, OTPs or signing secrets in support messages. The repository and CI must contain only placeholders. Real onboarding and account operations are performed by the business owner or authorized merchant representative.

### Nagad, Rocket and refunds

PayStation's [official hosted-checkout documentation](https://www.paystation.com.bd/documentation) lists bKash, Nagad, Rocket and Upay mobile wallets alongside cards and internet banking. The owner enters PayStation's Merchant ID and password once; customers choose among the wallet methods displayed by the PayStation-hosted checkout. The actual methods available to a specific merchant account must be confirmed with PayStation and tested in that account's sandbox. These are PayStation aggregate transactions, not direct Nagad, DBBL Rocket or Upay API adapters. Direct Nagad's integration guide is merchant-onboarding material rather than a public API contract; an authorized owner must supply the exact current provider-issued guide before a direct adapter can be implemented. Rocket Bill Pay is separately implemented as a contract-mapped customer TrxID workflow; the owner must configure the official DBBL Bill Pay Biller ID, wire profile and encrypted merchant credentials from the current DBBL-issued guide, then complete genuine sandbox acceptance before live mode can be considered. DBBL's public [Rocket Merchant Payment](https://www.dutchbanglabank.com/rocket/merchant-payment.html) page describes a different merchant-mobile/receipt/SMS/IVR workflow, which is not automated. Manual receiving account numbers are configured separately through OpenLink Provider Info and do not enable automatic settlement verification. Refund initiation/status is not automatically enabled for providers without a verified refund confirmation contract; such refunds remain manual.

### Encrypted archive mirror and recovery

When the router broker connection is configured, the startup/daily archive maintenance pass encrypts the full manual-payment archive using AES-256-GCM with a purpose-derived key from the site's HMAC secret and uploads only ciphertext. The broker validates the envelope and stores up to 30 full snapshots per site with restricted file permissions. The Payments page's Back up archive now action can trigger an immediate snapshot. Preview remote restore decrypts and validates the latest snapshot on the router, shows additions/duplicates and requires explicit confirmation before import. Import adds terminal archive history only; it never recreates pending requests, payment orders, cancellation codes or voucher entitlements. Retain the site key to keep older snapshots decryptable. This mirror is encrypted backup storage, not an independent payment ledger or tamper-proof audit service.