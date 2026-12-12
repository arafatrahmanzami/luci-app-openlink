# OpenLink payment integration roadmap

**Status (12 December 2026):** SSLCOMMERZ hosted checkout and a first direct bKash v1.2.0-beta Tokenized Checkout without-agreement adapter are implemented in candidate source; neither has passed real merchant sandbox acceptance. The manual-payment request, track-later, pending-cancellation and authenticated admin review/approve/reject workflow is also implemented in candidate source; it remains operator-verified and is not a wallet API integration. SSLCOMMERZ's current official merchant information lists Nagad and Rocket among its standard channels, so both may be usable through the existing unrestricted hosted-checkout selector when enabled for a particular merchant account. That account-specific availability and each channel's sandbox settlement remain unverified. The broker now captures the SSLCOMMERZ `card_type` validation field as order-level `payment_channel` metadata for audit/display; it is not payment proof. Direct Nagad and Rocket adapters remain blocked on their exact authorised provider API contracts. DBBL's public [Rocket Merchant Payment description](https://www.dutchbanglabank.com/rocket/merchant-payment.html) describes a merchant-initiated mobile transaction followed by a receipt and SMS/IVR confirmation; it is not a published server API contract. The current Nagad API contract in this project is also not an official merchant-issued document.  
**Currency:** BDT (integer paisa).  
**Default state:** Disabled and hidden. Each provider is independently optional. Owners without merchant API access can leave online checkout disabled; voucher login, free-trial, Provider Pass and other captive-portal functions continue to work normally.

## 1. Current implementation boundary

The candidate contains the provider-neutral order foundation, a provider registry, and two provider adapters:

- Durable local payment orders, atomic private persistence, idempotency and immutable voucher-term snapshots.
- A separate HTTPS payment broker with site-specific HMAC authentication, timestamp/nonce replay protection and persistent order state.
- SSLCOMMERZ hosted-session creation, public IPN handling, server-side transaction validation and on-demand status reconciliation.
- Direct bKash v1.2.0-beta Tokenized Checkout without-agreement (mode 0011), with broker-held token grant/refresh, server-side execute/query verification and full-refund status lookup.
- Provider ID is stored on every order; status queries, transaction references and refunds are dispatched to the same provider that created the order.
- Router-side outbound broker requests, customer checkout/return/status pages and one-time voucher issuance only after provider-authoritative verification.
- Admin plan catalogue with per-plan provider selection, order review, reconciliation and refund controls.
- Fail-closed optionality: no valid broker connection or no enabled plan hides the customer payment link and makes the checkout page unavailable. Each provider remains unavailable unless its own broker adapter is configured.

**Not yet accepted:** no real SSLCOMMERZ or bKash sandbox end-to-end transaction has been completed; the broker is not deployed; and no merchant credentials are configured.  **Current MIPSLE source checkpoint (12 December 2026):** candidate source commit `e829ad1ce3a21900ba94cf5c260299ed24ecbc6d` passed the full source validation and MIPSLE smoke build in [CI run #1928](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49003737643); the payment-broker unit/security workflow passed in [run #639](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49003737631). The candidate package revisions are backend `openlink-portal 1.0-r71`, LuCI `luci-app-openlink 1.0-r72` and meta-package `luci-app-openlink-captive-portal 1.0-r53`. The experimental SDK APK build for these revisions has not yet completed; there are no current APK artifacts or signing results to distribute. The previous r67/r68/r49 archive is historical and does not contain the latest manual-payment workflow and identity-review additions.

**Deployment remains blocked:** no candidate package has been installed. Public CI APKs are unsigned. Your latest supplied MIR3 inventory reports kernel 6.18.55 and an installed `kmod-nft-bridge-6.18.55-r1`; previous X-WRT SDK kernel-package output was 6.18.64. The backend depends on `kmod-nft-bridge`, so the actual APK solver must prove the installed router module satisfies that dependency and does not propose the 6.18.64 module. Your latest supplied resource sample reports 11,820 KiB MemAvailable and 27,656 KiB free overlay space. The candidate ELF's 32.17 MiB zero-fill RW segment is not a measured RSS, but actual runtime RSS/high-water and low-memory stability tests remain mandatory. Firmware-trusted signing, the current package DB/world capture, ordinary-trust solver and rollback simulation, transaction-space assessment, runtime memory measurement and controlled MIR3 acceptance remain open. The live router and its backups have not been modified.

Only SSLCOMMERZ and bKash are currently implemented as provider adapters. Nagad and Rocket are not implemented as selectable adapters. Nagad's public merchant information does not expose the full API contract; its current integration pack must be obtained through authorized merchant onboarding. DBBL's public [Rocket merchant-payment page](https://www.dutchbanglabank.com/rocket/merchant-payment.html) describes a merchant-initiated SMS/IVR process, not an automated e-commerce API specification. SSLCOMMERZ's [official v4 gateway list](https://sslcommerz.com/integration-document/) includes the identifier `dbblmobilebanking`, but the merchant must confirm in writing whether this channel covers Rocket for that specific account. Do not invent endpoints, signatures or settlement semantics. Once the exact merchant API contracts and sandbox access are supplied by the provider to an authorized adult/business representative, those adapters can be added independently without requiring owners to enable them. Do not substitute third-party reverse-engineered libraries or guessed endpoints for the signed merchant integration pack.
### Phase A.1 — Nagad and Rocket as SSLCOMMERZ hosted channels

SSLCOMMERZ's current public merchant site lists Nagad and Rocket among the standard payment channels (https://sslcommerz.com/pricing/). Its December 2026 campaign identifies both as participating wallet/MFS partners (https://campaign.sslcommerz.com/year_end_2026/index.html). The existing OpenLink SSLCOMMERZ session request intentionally omits `multi_card_name`, the documented parameter for restricting the hosted channel selector. Therefore these channels can be available inside the existing SSLCOMMERZ flow if the merchant account has them enabled by SSLCOMMERZ.

This is aggregator-channel support, not a direct Nagad or DBBL/Rocket API adapter. The payment order remains pinned to provider `sslcommerz`; SSLCOMMERZ owns the wallet-specific interaction and settlement. The broker now preserves the `card_type` field from the authenticated validation response as `payment_channel` metadata and exposes that value with the signed site order. It is never used to decide whether a payment is verified.

Before enabling these labels for a merchant deployment, an authorised representative must obtain written account-specific confirmation, perform separate Nagad and Rocket sandbox checkouts, confirm that the server-side validation response identifies the expected channel, and test cancellation, unknown outcomes, refunds/reversals and reconciliation. An official channel list or marketing page is not proof that a given merchant account has that channel enabled.

SSLCOMMERZ's current merchant onboarding page also says its seven-day trial does not permit digital-product sales and lists business documentation requirements (https://join.sslcommerz.com/). OpenLink sells a Wi-Fi access voucher/service; do not assume this product category qualifies for the trial. The merchant's authorised adult/business representative must obtain written eligibility guidance before attempting onboarding or test transactions. No one should misclassify the product to bypass provider rules.

## Manual-payment request workflow (implemented in candidate source)

The candidate contains a separate manual-payment lifecycle for plans where an operator explicitly enables manual payment channels:

1. A customer with a valid OpenNDS/FAS session opens the manual-payment page, selects an enabled plan and channel, and submits a transaction reference and payer phone number.
2. OpenLink rate-limits submissions by client IP, prevents duplicate transaction references per channel, stores a pending request privately, and shows a request ID plus a cancellation code on the confirmation page.
3. The customer can later use the track page with the request ID and cancellation code to check status. Cancellation is allowed only while the request remains pending.
4. The authenticated admin Requests page can move a request into review, reject it with a note, or approve it only after recording a verification note and explicitly confirming that the merchant-side amount, channel and reference were independently checked. Voucher issuance is linked to the manual request ID so approval retries can reconcile instead of issuing a second voucher.

This is deliberately a manual operator workflow. It does not call wallet APIs or verify an SMS, screenshot or customer-supplied transaction reference. A transaction reference is an unverified claim, not settlement proof. The operator must independently inspect the authorized merchant account and match the exact amount, channel and reference before approval. This is not equivalent to a provider-integrated SSLCOMMERZ, bKash, Nagad or Rocket adapter.

## 2. Required architecture: hosted payment broker

Do not turn the MIR3 router into a public payment server. Do not expose the captive portal HTTP listener on port 7891 to the public internet. The public provider callback and merchant credentials belong on a separately hosted, TLS-protected payment broker.

### Purchase and fulfillment flow

1. The pre-auth captive portal displays only administrator-configured voucher plans and their BDT prices. The plan identifier, price and voucher terms are read from the server-side plan catalogue; the browser cannot set or change the amount or voucher limits.
2. The local voucher backend creates a pending payment order with an immutable voucher-term snapshot and a cryptographically random order ID. It sends an authenticated, site-bound HTTPS request to the payment broker.
3. The broker verifies the router/site identity, order ID, exact BDT amount, plan and immutable terms, then starts the selected provider's hosted checkout and returns only the provider checkout URL and an opaque return reference.
4. The customer's browser is redirected to the provider-hosted payment page. OpenLink never collects or stores card numbers, card security codes, wallet PINs, OTPs or provider login credentials.
5. Provider IPN/webhook notifications arrive at the broker's public HTTPS endpoint. The broker authenticates/parses the provider event and queries the provider's authenticated server API. The callback body and the customer's browser return are not payment proof.
6. The broker persists the authoritative state and event identity. It handles duplicates and out-of-order notifications and exposes a site-authenticated order-status result.
7. The customer's browser returns to the local portal using a short-lived opaque reference. The router makes an on-demand authenticated HTTPS status request to the broker. Only a provider-authoritative verified result matching the local order, provider, transaction, amount and BDT currency may enter the existing voucher-fulfillment path.
8. The local backend issues one voucher from the immutable order snapshot. Existing idempotency and order-to-voucher linkage protect retries. The portal then displays the voucher code and lets the customer redeem it.
9. Refund or reversal events are verified by the broker and relayed as authoritative state. The router uses the existing deauthentication/revocation path; failed revocation remains retryable and must not silently remove the record while an authenticated session is still active.

### MIR3 resource policy

- No always-running payment polling daemon on the router.
- No provider SDK or heavyweight runtime on MIR3 unless a measured requirement justifies it.
- No public inbound payment listener on the router.
- Provider secrets, signing keys and callback endpoints stay on the broker.
- The router makes only on-demand HTTPS calls for checkout creation, return/status lookup and explicit reconciliation.
- Broker credentials are site-specific, revocable and stored with restrictive permissions. Prefer mutual TLS or request signatures with timestamp, nonce and replay protection.
- A router outage must not turn an unverified order into a paid order. The broker retains the verified result until the router can reconcile it.

## 3. Provider rollout

### Phase A — SSLCOMMERZ hosted checkout

Use the official SSLCOMMERZ Hosted Payment API as the first aggregator integration, subject to merchant onboarding and the actual channel list enabled for the merchant account.

The official documentation describes server-side session initiation, redirect to a hosted payment page, server-to-server IPN, and mandatory transaction validation. It lists card and local mobile/internet banking channel identifiers including bKash, DBBL Mobile Banking and Upay. The final checkout channels must be taken from the merchant's enabled configuration rather than hard-coded assumptions.

Official references:
- https://developer.sslcommerz.com/doc/v4/index.html
- https://developer.sslcommerz.com/doc/v4/google-pay-integration.html

The initial adapter must:
- Create the hosted checkout session from the broker, not from browser JavaScript or the router.
- Use a unique merchant transaction ID tied to the immutable local order.
- Always supply a public broker IPN URL.
- Treat the browser success URL as a user-experience redirect only.
- Validate the IPN transaction with the provider's validation API.
- Match the validation response's transaction ID, amount and currency to the persisted order.
- Reject invalid, non-BDT, mismatched, duplicate or risk-flagged transactions according to the merchant's agreed risk policy.
- Handle timeout/unknown outcomes by querying the provider; never convert a network error into payment success or failure.
- Use sandbox credentials in test environments and separate production credentials in the production secret store.

Google Pay is a separate enablement step within SSLCOMMERZ. Its hosted-checkout documentation says the merchant must ask SSLCOMMERZ operations to enable it; the method must remain hidden until that approval and end-to-end sandbox/merchant testing are complete.

### Phase B — direct bKash v1.2.0-beta without-agreement flow

A first direct bKash adapter is now present in candidate source, separate from SSLCOMMERZ. It is optional and is enabled only when the broker receives an approved merchant's bKash sandbox/live credentials. The current adapter targets the v1.2.0-beta Tokenized-without-Agreement endpoint family and uses mode 0011 for the one-time hosted flow, broker-held token grant/refresh, hosted checkout redirect, server-side execute, payment-status query and full-refund status lookup. bKash's official merchant plugin documents the v1.2.0-beta Tokenized-without-Agreement integration type. The merchant demo portal separately lists Tokenized Checkout v2, which requires an Agreement ID; that v2 product is not implemented here. A merchant account provisioned for another Checkout product/version must not use this adapter without matching implementation and sandbox tests.

The broker binds each bKash payment to the stored OpenLink order, merchant invoice, amount, BDT currency, bKash payment ID and returned transaction ID. The browser return is not treated as payment proof. A provider query must confirm the exact stored order before voucher issuance. An ambiguous refund outcome is held for manual review instead of automatically issuing another refund request.

The implementation has mocked API tests but has **not** passed a real merchant sandbox transaction. The exact tokenized product version, onboarding parameters, sandbox credentials and any merchant-specific requirements must be confirmed for each authorized merchant before activation. Agreement/tokenized recurring checkout remains out of scope and is not enabled.

Official references:
- https://developer.bka.sh/docs/checkout-url-process-overview
- https://developer.bka.sh/reference
- https://github.com/bKash-developer/bKash-for-woocommerce

### Phase C — Direct Nagad adapter

The separate SSLCOMMERZ hosted-channel route is documented in Phase A.1. It may expose Nagad when enabled for a specific merchant account; it does not constitute a direct Nagad adapter.

**Audit checked 7 December 2026:** Nagad's public merchant-service page confirms that Merchant Pay is a service, but the public material reviewed does not expose a developer API contract. Community integration documentation reports that the Nagad Online Payment API Integration Guide v3.3 is supplied to merchants during onboarding and describes initialize, place-order and status-check operations. That is useful discovery context only; it is not an authoritative substitute for the exact provider-issued contract for a particular merchant.

A community SDK currently describes RSA-encrypted/signed request payloads, an IP-allowlisted HTTPS merchant server, a hosted payment URL, and a status query that binds the payment reference, order ID, merchant ID and exact BDT amount. It also reports that the v3.3 guide does not document a refund/cancel API. These details are **unverified third-party implementation notes**, not an OpenLink implementation spec and not confirmation of a merchant's provisioned endpoints or cryptographic parameters.

A second independent community SDK's current documentation (nagad-sdk v0.1.0, reviewed 6 December 2026) also describes initialize/complete/verify operations and RSA handling, but explicitly labels its implementation unofficial and not production-proven; its feature-status page says it has not been tested against the live gateway and its documentation reports no public refund or webhook/IPN specification. This corroborates the need for the authorized merchant guide and sandbox evidence; it does not make the community SDK a supported dependency or an authoritative contract.

Reference (community implementation, not provider documentation):
- https://nagad-sdk.tashanto.com/docs/
- https://nagad-sdk.tashanto.com/docs/status/

Do not implement this adapter from community code or copied endpoint examples. The exact current provider-issued guide/version is required, including request/response schemas, signing and encryption algorithms, key formats, callback semantics, authoritative status-query procedure, environment hosts, IP allowlisting rules, timeout/retry requirements and any refund/reversal API (or an explicit statement that these are unavailable).

The adapter is not complete until the provider-issued contract has been reviewed and mocked tests plus an authorized sandbox suite cover signature verification, replay, order/merchant/amount/currency binding, status query, duplicate and out-of-order returns, timeout/unknown outcomes, and documented refund/reversal behaviour. If the documented product has no automated refund API, expose that limitation explicitly; never fabricate a refund endpoint.

References:
- Nagad official [Be a Merchant page](https://frontend.nagad.com.bd/en/forms/?form=be-a-merchant) (public onboarding entry; it does not publish the merchant API contract).
- Community v3.3 implementation notes (discovery only; not an implementation authority): https://ecash.bd/gateways/nagad/

### Phase D — Direct Rocket / DBBL adapter

The separate SSLCOMMERZ hosted-channel route is documented in Phase A.1. It may expose Rocket when enabled for a specific merchant account; it does not constitute a direct DBBL/Rocket adapter.

**Audit checked 7 December 2026:** DBBL's public Rocket Merchant Payment page describes a merchant-initiated transaction from the merchant's mobile, a receipt issued to the customer, and customer SMS/IVR confirmation. It does not specify a server-to-server e-commerce checkout API, callback, transaction-status query endpoint or programmatic refund contract.

That documented merchant-present flow is not equivalent to OpenLink's automated hosted checkout and cannot safely be represented as a successful online voucher purchase. Do not build a direct Rocket adapter around screenshots, SMS messages, IVR confirmation, manual receipts or customer-supplied transaction IDs.

Before implementing a direct Rocket adapter, an authorized DBBL-provided e-commerce/API specification must establish the exact Rocket product, server-side initiation, authenticated status lookup, callback or return semantics, transaction identifiers, settlement rules, reversal/refund process, sandbox hosts and test credentials. If DBBL only offers the merchant-initiated mobile flow for the relevant merchant product, direct automated Rocket checkout must remain unsupported.

If a separate, currently enabled SSLCOMMERZ channel is confirmed by SSLCOMMERZ to accept Rocket wallets, it may be tested as an SSLCOMMERZ channel; it must not be advertised as a direct Rocket adapter or assumed available based only on a channel label. The current OpenLink SSLCOMMERZ session request does not set `multi_card_name`. SSLCOMMERZ documents that parameter as the mechanism for restricting the hosted gateway list and says to omit it to display all available gateways, so an account-enabled DBBL Mobile Banking channel can appear in the existing hosted checkout without a new OpenLink provider ID. This is only a channel-display/selection capability, not evidence of Rocket wallet settlement.

Official reference:
- https://www.dutchbanglabank.com/rocket/merchant-payment.html

### Phase E — Apple Pay

Apple's published country/region support list does not include Bangladesh at the time of this roadmap. Keep Apple Pay disabled for a Bangladesh-based merchant deployment unless an acquiring partner and eligible merchant entity in a supported region explicitly provision it and legal/contractual review confirms the arrangement. Do not imply that an Apple Pay button can be enabled locally simply by adding frontend code.

Official reference:
- https://support.apple.com/en-us/102775

## Provider availability visibility — implemented in candidate source

The broker's public `GET /healthz` response is now liveness-only and does not disclose adapter configuration. A separate `GET /v1/sites/{site}/providers` endpoint returns configured adapter names only after the same timestamped, nonce-protected site HMAC authentication used by order requests.

The router backend exposes the result through the authenticated, LAN-restricted `GET /admin/payments/providers` endpoint. It uses a request-scoped three-second timeout, returns only `reachable` and the provider-name list, and reports an unavailable state without exposing transport details or secrets. It is an on-demand administrator action; customer portal requests do not poll the broker.

The payment-plan editor shows configured adapters and marks plans whose provider is unavailable. It allows operators to disable plans while the broker is down, but blocks enabling a new plan or reactivating a disabled plan until a successful signed capability check confirms that provider. The backend enforces the same rule and returns HTTP 503 when the broker cannot be reached or HTTP 409 when the chosen provider is not configured. Editing an already-enabled plan is not blocked merely because the broker has a temporary outage.

The capability response is not evidence of merchant account approval, sandbox acceptance, payment success or settlement. Provider credentials and authoritative transaction checks remain broker-only. This work is independent of the Nagad/Rocket merchant-contract blockers.

## 4. Security and operational requirements

- The server-side plan catalogue is the only source of price and voucher terms. Never trust a browser-supplied price or bandwidth/duration limit.
- Use integer paisa for every order amount and settlement comparison.
- Never expose store passwords, API keys, private keys, access tokens or signing material to LuCI, the captive portal, logs, customer HTML or browser storage.
- Never collect PAN/card number, CVV, wallet PIN or OTP in OpenLink forms.
- Require HTTPS with certificate validation for router-to-broker and broker-to-provider requests.
- Public provider callbacks terminate only at the broker's TLS endpoint. Validate request size, content type, provider identity, event signature/reference, timestamp/replay controls as prescribed by the provider, and authoritative status via provider API.
- Use unique event IDs and provider transaction IDs with durable replay/idempotency checks.
- Do not issue a voucher on redirect alone, unsigned callback, screenshot, SMS, customer message or local browser state.
- Keep merchant keys out of GitHub, issue comments, CI artifacts and this repository. Use an adult/legal business representative's authorized merchant onboarding and the broker's secret-management mechanism.
- Apply explicit cancellation and expiry rules to pending orders. A late verified payment must reconcile safely and never cause duplicate voucher issue.
- Full refunds/reversals must have tested voucher deauthentication and revocation. Partial refunds require a separate accounting and entitlement policy and are not supported by the current order foundation.
- Add redacted operational audit events and reconciliation reporting without logging cardholder or wallet authentication data.
- Define settlement reporting, fees, merchant accounting, dispute handling, retention and support responsibilities before production enablement.

## 5. Test and acceptance gates

### Local automated tests

- Provider-specific request/response parsing and decimal-to-paisa conversion.
- Wrong store/merchant identity, unknown order, wrong provider, wrong transaction, amount/currency mismatch and malformed values.
- Invalid signature, stale timestamp, replayed event and duplicate transaction.
- Duplicate, delayed, out-of-order, failed, cancelled, expired, pending, refunded and reversed events.
- Provider timeout, ambiguous outcome and retry after broker/router restart.
- Payment verified but voucher persistence fails; duplicate fulfilment after recovery; refund deauthentication failure; idempotent re-delivery.
- No voucher is issued for pending, failed, unverified or mismatched orders.
- No paid order is discarded when the browser closes or the router is temporarily offline.

### Sandbox/merchant acceptance

- Separate sandbox and production environments and credentials.
- Provider's supported payment channels confirmed against the actual merchant account.
- End-to-end hosted checkout with customer return and IPN received independently.
- Provider transaction query confirms exact amount, currency, transaction and merchant.
- Test success, customer cancel, timeout, network interruption, duplicate notification, refund and reversal.
- Test voucher issuance exactly once and successful authentication on the guest network.
- Run refund/reversal acceptance with active voucher sessions and confirm safe deauthentication/re-prompt.

### Release gate

No payment channel is enabled in production until its provider adapter, broker deployment, secret handling, merchant approval, sandbox results, callback reachability, reconciliation, refunds and end-to-end voucher tests are reviewed and signed off. A successful compile or mocked test is not live-payment acceptance.

## 6. Required external prerequisites

Actual merchant onboarding, contracts, KYC and production credentials must be completed by the legally authorized adult/business representative. Do not bypass provider eligibility or identity checks. No merchant secret or personal financial credential should be pasted into chat or committed to the repository.

The OpenLink source can be developed and tested with mocks and provider sandboxes before production credentials exist. Live processing cannot be honestly claimed until authorized merchant access and provider acceptance are complete.
