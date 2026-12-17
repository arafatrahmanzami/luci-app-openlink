# OpenLink payment integration roadmap

**Status (17 December 2026):** The source contains seven selectable provider routes: SSLCOMMERZ (existing hosted checkout plus the new optional Invoice API checkout mode), direct bKash v1.2.0-beta Tokenized Checkout without-agreement, PayStation hosted aggregation, shurjoPay hosted checkout, PortPos v2 hosted invoices, aamarPay hosted checkout and contract-mapped Rocket Bill Pay TrxID verification. SSLCOMMERZ Invoice mode can request the provider-generated Bangla QR and payment link; it is a second checkout mode for the same SSLCOMMERZ merchant account, not an eighth provider or a direct Bangladesh Bank/acquirer QR integration. These are not seven direct mobile-financial-service integrations. SSLCOMMERZ and PayStation wallet options are aggregator-owned channels; they are not direct Nagad or Rocket APIs. **Direct Nagad is not implemented.** Rocket Bill Pay source support exists, but it is not accepted until the exact DBBL-issued biller API contract has been reviewed and a genuine DBBL sandbox bill payment and authoritative status lookup have passed. **No genuine provider sandbox transaction has completed end-to-end through OpenLink for any provider route.** Mocked unit tests are not sandbox acceptance.

The current candidate recipes are backend r99 / LuCI r95 / meta r75. The preceding r99/r94/r74 bundle in [run #49961581634](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49961581634) is now superseded because r95 fixes the voucher-update validator scope and batch recurring-quota argument handling. The candidate-only X-WRT 26.10 `ramips/mt7620` SDK build for r99/r95/r75 is [workflow run #49973837490](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49973837490); inspect its checkout SHA and final artifact before use. The source/MIPSLE workflow and broker workflow must also pass on the final PR head. All CI APK outputs remain unsigned experimental artifacts and are not installation-approved.

No merchant credentials or production transactions are configured. Merchant onboarding, KYC, contracts, sandbox/production account access and payment credentials must be managed by an authorized adult/business representative. Do not put credentials in chat, Git, UCI, source code or CI.

PayStation's [official hosted-checkout documentation](https://www.paystation.com.bd/documentation) lists bKash, Nagad, Rocket and Upay alongside cards and internet banking; the owner enters PayStation Merchant ID/password, not separate wallet API keys. Channel availability and settlement still require account-specific confirmation and sandbox acceptance. shurjoPay may expose merchant-enabled wallet/card channels; PortPos and aamarPay are separate hosted-gateway adapters. Every provider verifies the saved order reference, BDT currency and amount through its provider API before fulfilment. PortPos IPN and customer returns are only triggers; the broker makes an authenticated invoice lookup. aamarPay returns are navigation/notification only; the broker performs its documented Search Transaction lookup and accepts only status code 2 / Successful. aamarPay 0 remains pending; 3 and 7 become terminal failures. PortPos and aamarPay refunds remain manual in OpenLink: although PortPos documents a refund request endpoint, the documented invoice-read response does not provide a sufficiently clear final refund amount/status confirmation for safe automatic voucher revocation. **No provider-hosted sandbox transaction has yet been executed end-to-end through OpenLink.** Several providers do publish public/demo sandbox routes; the missing step is configuring the appropriate sandbox credentials and callback-reachable broker environment and running the complete checkout, authoritative status lookup and voucher-fulfilment acceptance tests. No production merchant credentials or production transactions are configured.
**Direct Nagad remains unimplemented. Direct Rocket Bill Pay now has a source-level contract-mapped adapter and customer flow, but its exact DBBL wire contract and merchant sandbox acceptance are still pending.** Bangladesh QR automation still requires an acquirer/PSP merchant QR and authenticated transaction-status API. Google Pay needs an eligible PSP and merchant/domain approval; Apple's current supported-country list does not include Bangladesh.  
**Bangla QR is not itself a merchant server API.** Bangladesh Bank describes it as an interoperable EMV Merchant-Presented QR standard and its guideline assigns merchant onboarding and transaction participation to the acquirer/issuer/processor ecosystem. OpenLink therefore needs an acquiring bank/PSP/PSO's merchant-specific QR and transaction-status integration contract before it can safely automate voucher issuance. A displayed QR, customer receipt, screenshot or manually entered reference cannot authorize a voucher.  
**Currency:** BDT (integer paisa).  
**Default state:** Online payments are disabled and hidden unless a provider and plan are explicitly configured and the broker confirms provider availability. Voucher login, Free Trial, Provider Pass and the captive portal continue to work without online payment services.

## Public-provider documentation check — 2026-12-15

- **Nagad:** the official [Merchant Pay page](https://nagad.com.bd/en/services/?service=merchant-pay) describes the customer-facing Merchant Pay service, including merchant account/QR payments. It does not publish the server-to-server merchant checkout, credential, callback or authoritative status-query contract needed for a direct OpenLink adapter. The direct Nagad route remains unimplemented until the authorized merchant receives the current provider-issued API guide and sandbox profile. PayStation/SSLCOMMERZ Nagad channels remain aggregator routes, not a direct Nagad adapter.
- **DBBL/Rocket:** the official [Rocket Bill Payment page](https://www.dutchbanglabank.com/rocket/bill-payment.html) describes customer bill payment using a Rocket account, while the official [Merchant Payment page](https://www.dutchbanglabank.com/rocket/merchant-payment.html) describes a merchant-initiated mobile flow. Those public pages do not specify the server-to-server Rocket Bill Pay Biller API. The current adapter therefore stays contract-mapped and unaccepted until the authorized biller receives DBBL's exact API guide and genuine sandbox credentials; public biller names/codes or a customer TrxID alone are insufficient.
- **Bangla QR:** Bangladesh Bank's [National QR guideline](https://www.bb.org.bd/mediaroom/circulars/psd/jan062021psd01.pdf) assigns merchant onboarding, merchant identifiers and settlement functions to acquirers/participants. Its [27 September 2026 dispute-resolution guideline](https://www.bb.org.bd/mediaroom/circulars/psd-2/sep272026psd-205.pdf) also defines acquirer/issuer status-inquiry and dispute handling. OpenLink therefore needs a selected acquirer's merchant contract, QR-generation method and authoritative transaction-status/reconciliation interface; there is no safe universal merchant endpoint to invent.

## Latest official payment-documentation cross-check — 2026-12-17

- **SSLCOMMERZ Invoice/Bangla QR:** the official [Invoice API guide](https://developer.sslcommerz.com/doc/v4/invoice.html) documents the invoice endpoints and `is_bangla_qr_enabled` request flag, and states that API access to production Bangla QR requires communication with the SSLCOMMERZ Business KAM using the production Store ID. OpenLink's request toggle, invoice status verification and QR rendering are implemented; production QR activation and merchant acceptance remain outside source code.
- **Nagad:** the official [Merchant Pay page](https://nagad.com.bd/bn/services/?service=merchant-pay) documents customer-side app/USSD payment steps, QR scanning and confirmation. It does not publish a server-to-server merchant API, callback or authoritative verification contract. This does not justify inventing a direct adapter or reverse-engineering the customer app. Direct Nagad remains unavailable until the merchant receives official integration documentation and a sandbox profile.
- **DBBL/Rocket:** DBBL's [Rocket Biller directory](https://app.dutchbanglabank.com/DBBLWeb/MobileBiller) lists biller names/codes, but is not the server-to-server biller integration contract. The current Rocket adapter remains a contract-mapped implementation; the actual HTTP profile, authentication, fields, response codes and final-paid status must come from DBBL's approved biller documentation and sandbox.
- **Bangla QR:** an invoice API that can return a QR payload is not the same thing as a direct acquiring-bank integration. The OpenLink invoice QR path can display the payload from SSLCOMMERZ when that merchant feature is enabled. Direct acquirer/PSP QR generation and authoritative transaction lookup still require a separate merchant contract.

## 1. Current implementation boundary

The candidate contains a provider-neutral durable-order foundation and seven independently selectable provider routes. Six use their reviewed hosted/direct provider APIs; Rocket Bill Pay uses a separate merchant-biller TrxID verification flow whose wire profile must be populated from the DBBL-issued contract:

- Durable local payment orders, atomic private persistence, idempotency and immutable voucher-term snapshots.
- A separate HTTPS payment broker with site-specific HMAC authentication, timestamp/nonce replay protection and persistent order state.
- SSLCOMMERZ hosted-session creation, documented comma-separated `multi_card_name` filtering, public IPN handling, server-side transaction validation and on-demand status reconciliation.
- Direct bKash v1.2.0-beta Tokenized Checkout without-agreement (mode 0011), with broker-held token grant/refresh, server-side execute/query verification and full-refund status lookup.
- PayStation hosted aggregation with merchant-ID-header invoice status verification, exact invoice/reference/BDT amount binding, payment-channel metadata and an unauthenticated IPN treated only as a lookup hint.
- shurjoPay hosted checkout with broker-held token acquisition, `secret-pay` initiation, provider-order/customer-order binding and server-side verification requiring payable and received amounts to equal the saved BDT order amount.
- PortPos v2 invoice creation with timestamped Bearer authentication, hosted redirect, encrypted sandbox/live app keys, invoice-ID and merchant-reference binding, BDT amount/currency checking and authenticated gateway-approval lookup; its IPN is only a trigger for a fresh invoice read.
- aamarPay JSON hosted checkout with encrypted sandbox/live store ID/signature key, exact merchant transaction lookup, store/reference/amount/currency checks and documented status-code handling. Its credential setup probe is reachability-only; a genuine provider-verified sandbox order remains required for live activation.
- Provider ID is stored on every order; status queries, transaction references and refunds are dispatched to the same provider that created the order.
- Router-side outbound broker requests, customer checkout/return/status pages and one-time voucher issuance only after provider-authoritative verification.
- Admin plan catalogue with per-plan provider selection, order review, reconciliation and refund controls.
- Fail-closed optionality: no valid broker connection or no enabled plan hides the customer payment link and makes the checkout page unavailable. Each provider remains unavailable unless its own broker adapter is configured.

### Phase A.2 — SSLCOMMERZ Invoice API and optional Bangla QR

The SSLCOMMERZ provider now has a separate, selectable Invoice checkout mode alongside the existing hosted-session flow. The setting is stored independently for sandbox and live credentials. The authenticated OpenLink Payments manager is opened from the LuCI **Payments & Providers** tab. The LuCI tab is a secure entry/deep link into the OpenLink Payments screen, not a native CBI credential form. The optional router Administrator HTTPS listener is disabled by default and must first be configured with a valid local IPv4 bind and certificate/key in LuCI; only then does the browser submit provider settings to the router's same-origin HTTPS administrator endpoint. The router forwards them to the hosted broker over the authenticated site channel, and the broker encrypts its credential record. The router does not commit merchant passwords or the Invoice API refer to UCI. Status responses reveal only whether the refer is configured, not its value.

Invoice creation uses the documented `/gwprocess/v4/invoice.php` endpoint and submits the original OpenLink transaction ID, exact BDT amount, merchant refer, account/order reference, customer identity, product-profile/shipping fields and an IPN URL. The broker stores the returned invoice ID and payment link with the durable order. When Bangla QR is enabled, it validates and renders the returned `bangla_qr_code` payload locally; when disabled, any unsolicited QR payload is discarded and the customer sees only the payment-link instructions. The customer page never treats a QR scan, browser return, screenshot or customer claim as proof of payment.

Invoice status is requested from SSLCOMMERZ at `/validator/api/v4/` using `action=invoicePaymentStatus`. `PENDING` stays unpaid and `FAILED` becomes a failed order. A `VALID` invoice status is not sufficient by itself: OpenLink also queries and validates the original transaction and requires the exact stored transaction ID, BDT amount and currency before fulfilment. The IPN listener accepts either the standard `val_id`/`tran_id` notification or an invoice-ID-only notification. In the latter case the invoice ID is only a lookup hint; the broker repeats the same provider-side invoice and transaction verification before changing order state. Ambiguous, unavailable or mismatched provider responses do not issue a voucher.

SSLCOMMERZ's [Invoice API documentation](https://developer.sslcommerz.com/doc/v4/invoice.html) documents the invoice request/response, Bangla QR payload, invoice status query and the `VALID`/`PENDING`/`FAILED` states. It also says production Bangla QR must be enabled by the merchant's SSLCOMMERZ Business KAM for the production Store ID. The general [SSLCOMMERZ v4 integration guide](https://developer.sslcommerz.com/doc/v4/) recommends a server-to-server IPN listener and server-side transaction validation. OpenLink's mock tests now cover invoice creation, status reconciliation, transaction binding, IPN variants, persistence, QR rendering and the QR-disabled path. **No genuine SSLCOMMERZ sandbox Invoice checkout or production KAM enablement has been performed**, so this is source implementation, not merchant acceptance. Keep the online plan disabled until the authorized business operator completes the provider sandbox and reconciliation checklist.

**Not yet accepted:** no genuine merchant sandbox end-to-end transaction has been completed for any of the six earlier hosted/direct providers, and no genuine DBBL Rocket Bill Pay sandbox payment has been verified. The broker has not been provisioned with merchant sandbox credentials or a callback/status-reachable test deployment. This does **not** mean every provider lacks a sandbox: SSLCOMMERZ has sandbox registration <https://developer.sslcommerz.com/registration/>; bKash has a demo merchant portal <https://merchantdemo.sandbox.bka.sh/>; PayStation publishes sandbox environments and test instructions <https://www.paystation.com.bd/documentation>; shurjoPay documents sandbox endpoints <https://web2.shurjopay.com.bd/frontend-developers/direct-integration-with-api>; aamarPay publishes a sandbox API environment and test-store fields <https://aamarpay.readme.io/reference/initiate-payment-json>; and PortPos provides sandbox App keys after login to its sandbox panel <https://developer.portpos.com/documentation-v2.php>. OpenLink has not run those hosted sandbox flows. The responsible adult/business operator must handle any merchant onboarding/account access and provision the broker's test configuration; no live credentials or live transactions are present. The previous package recipes were backend `openlink-portal 1.0-r92`, LuCI `luci-app-openlink 1.0-r84` and meta-package `luci-app-openlink-captive-portal 1.0-r65`; that unsigned SDK artifact predates Rocket Bill Pay. The earlier source recipes were r96/r88/r69 and passed exact-head PR source/MIPSLE validation; the X-WRT SDK build completed successfully in PR run #49376401822, with the three-package bundle uploaded as artifact #16803477316. The r94/r86/r67 X-WRT SDK build and dual-reader extraction/checksum inspection are historical evidence only in [run #49361004353](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361004353), producing unsigned experimental [artifact #16795169987](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361004353/artifacts/16795169987). The current r99/r94/r74 source validation and SDK package build are tracked separately at the top of this document. Public CI APKs remain unsigned experimental outputs and are not install-approved.

**Deployment remains blocked:** no candidate package has been installed and public CI APKs are unsigned. The current X-WRT SDK job reports generic `LINUX_VERSION-6.18=.64` but does not ship `staging_dir/target-*/kernel.version`; do not infer a complete build hash or module vermagic. The r94 package build emitted no `kmod-nft-bridge` package/module, and OpenLink has no direct bridge-kmod dependency because it uses only nftables `inet openlink_quota`. The backend still depends on `nftables-json`; a fresh MIR3 inventory and normal-trust offline solver must prove the router's existing `kmod-nft-core` stack is satisfied without replacing/upgrading any kernel module. The last supplied MIR3 inventory (2026-12-07) reported kernel 6.18.55. Runtime RSS/high-water, flash/scratch headroom, trusted signing, solver/rollback and controlled MIR3 acceptance remain open. The live router and its backups have not been modified.

Provider implementation boundary: SSLCOMMERZ, direct bKash, PayStation, shurjoPay, PortPos v2 and aamarPay are implemented in source and covered by broker tests, but none has passed genuine OpenLink merchant sandbox acceptance. Rocket Bill Pay now has a separate source adapter and workflow: its biller ID and generated bill number are displayed with the fixed order amount; a customer supplies only a TrxID; the broker sends an authenticated status lookup and requires the configured final-paid response to echo the expected biller ID, bill number, TrxID and exact BDT amount before fulfilment. TrxIDs are durably reserved before the status call and cannot be reused across orders. The adapter supports POST requests with a bank-mapped JSON or form body, JSON response paths, amount units and configured Basic/body/custom-header authentication; it deliberately rejects GET so API passwords cannot be exposed in URL query/access logs. It does not invent DBBL endpoints or status codes. Its bill-number length/prefix/alphabet and request/response field mappings must come from the exact DBBL-issued guide. The current source restricts endpoint hosts to DBBL-owned domain suffixes; any official bank host outside that allowlist requires a reviewed code change. If DBBL requires GET, XML, signed/encrypted payloads, another HTTP method or a non-DBBL-owned host, the adapter needs a separate security/protocol review before any request is sent. This adapter has mocked contract tests only and has not been tested against a genuine DBBL merchant sandbox. The previous customer-present Rocket Merchant Pay page is a different product and is not automated. Automatic Rocket refunds/reversals remain unavailable pending a DBBL-issued final-status contract. SSLCOMMERZ's [official v4 documentation](https://developer.sslcommerz.com/doc/v4/index.html) documents the `multi_card_name` filter; merchant-account channel enablement remains unverified. Do not invent endpoints, signatures or settlement semantics or substitute reverse-engineered libraries for provider-issued contracts. Merchant onboarding, agreements, eligibility checks and any real merchant credentials must be handled by an appropriately authorized adult/business representative.
### Phase A.1 — Nagad and Rocket as SSLCOMMERZ hosted channels

OpenLink exposes SSLCOMMERZ's documented `multi_card_name` selector in LuCI and sends it during hosted-session creation. It accepts comma-separated, distinct allowlisted identifiers within the provider's 30-character field limit; the UI supports any combination that fits, with an empty selection restoring the unfiltered merchant-enabled list. The filter is separate for sandbox/live and bound to the credential version; live activation requires the same selector as the provider-verified sandbox acceptance. This is a merchant-account-dependent display filter, not proof that any particular wallet is provisioned or settled.

This is aggregator-channel support, not a direct Nagad or DBBL/Rocket API adapter. The payment order remains pinned to provider `sslcommerz`; SSLCOMMERZ owns the wallet-specific interaction and settlement. The broker now preserves the `card_type` field from the authenticated validation response as `payment_channel` metadata and exposes that value with the signed site order. It is never used to decide whether a payment is verified.

Before describing either wallet as accepted in a deployment, an authorized merchant representative must obtain account-specific confirmation, select the appropriate channel/group in sandbox, perform a separate transaction for each wallet, and check that the provider's authenticated validation response identifies the expected method. Test cancellation, unknown outcomes, refunds/reversals and settlement reports. Changing the sandbox filter creates a new credential version and invalidates its previous acceptance; the live filter is blocked unless it matches the verified sandbox filter. A general channel list or marketing page is not proof of merchant-account activation.

SSLCOMMERZ's current merchant onboarding page also says its seven-day trial does not permit digital-product sales and lists business documentation requirements (https://join.sslcommerz.com/). OpenLink sells a Wi-Fi access voucher/service; do not assume this product category qualifies for the trial. The merchant's authorised adult/business representative must obtain written eligibility guidance before attempting onboarding or test transactions. No one should misclassify the product to bypass provider rules.

## Manual-payment request workflow (implemented in candidate source)

The candidate contains a separate manual-payment lifecycle for plans where an operator explicitly enables manual payment channels:

1. A customer with a valid OpenNDS/FAS session opens the manual-payment page, selects an enabled plan and channel, and submits a transaction reference and payer phone number.
2. OpenLink rate-limits submissions by client IP, prevents duplicate transaction references per channel, stores a pending request privately, and shows a request ID plus a cancellation code on the confirmation page.
3. The customer can later use the track page with the request ID and cancellation code to check status. Cancellation is allowed only while the request remains pending.
4. The authenticated admin Requests page can move a request into review, reject it with a note, approve it only after recording a verification note and explicitly confirming that the merchant-side amount, channel and reference were independently checked, and archive completed requests. Voucher issuance is linked to the manual request ID so approval retries can reconcile instead of issuing a second voucher.
5. Only terminal requests (approved, rejected, cancelled and expired) can be archived. Pending, under-review and approval-in-progress entries stay in the active queue. Archiving is explicit, authenticated and retry-reconcilable; archive export is available as JSON and excludes cancellation-token hashes.
6. Full archived details are retained for 90 days from archival. The first archive view/export or customer status lookup after that deadline redacts raw transaction reference, payer phone, client IP/MAC, cancellation hash and review note. The archive keeps amount/channel/plan/status/timestamps/voucher terms and an SHA-256 reference digest to prevent duplicate submissions; customer status credentials expire after redaction. Active queue limit is 2,000 records / 4 MiB; archive limit is 10,000 records / 16 MiB. Reaching a limit fails closed. Download and verify a protected off-router backup before the local archive reaches its cap; the code does not silently prune archive history.

The 90-day PII detail period is a technical default, not a finding that it satisfies applicable accounting, tax, fraud, dispute or privacy obligations. The responsible business operator must review and adjust the period before customer deployment. The local append log records lifecycle/archive/redaction events but is not cryptographically tamper-proof; the downloaded archive must be stored with access controls and encryption at rest.

This is deliberately a manual operator workflow. It does not call wallet APIs or verify an SMS, screenshot or customer-supplied transaction reference. A transaction reference is an unverified claim, not settlement proof. The operator must independently inspect the authorized merchant account and match the exact amount, channel and reference before approval. This is not equivalent to a provider-integrated SSLCOMMERZ, bKash, Nagad or Rocket adapter.

### Phase B — PayStation hosted aggregator

A separate PayStation adapter is now integrated into the candidate broker and router client. The public API reference documents sandbox and production hosts, the hosted /initiate-payment request (merchant ID and password in the form body), merchant-ID-header /transaction-status lookup and status fields including invoice number, merchant reference, amount, provider transaction ID and payment method. Its hosted page lists bKash, Nagad, Rocket, Upay and card methods when enabled for the merchant account.

OpenLink represents PayStation as its own aggregator provider. A PayStation order is pinned to the exact encrypted merchant credential version; the server verifies invoice number, the original OpenLink transaction reference, whole-BDT amount, BDT currency, provider transaction ID and returned payment channel before voucher fulfilment. Its IPN notification has no authentication, so the callback body is only an invoice lookup hint. The broker obtains status again using the authenticated server-to-server status API before changing the order. Browser return and IPN contents alone never prove payment.

The public API exposes a generic refund state but does not document a refund-initiation endpoint or a confirmed refund amount. OpenLink therefore does not initiate PayStation refunds and does not revoke voucher access based on that generic status. An authorised merchant operator must initiate and independently reconcile refunds in the PayStation merchant portal; OpenLink needs a provider-documented full-refund confirmation contract before automating revocation.

LuCI now exposes separate sandbox/live PayStation merchant ID and password fields, plan selection and whole-BDT amount validation. The status API connectivity probe does not prove the initiate-payment password: that password is checked when a hosted checkout is created. Live activation remains gated on an actual provider-verified sandbox order tied to the exact configured sandbox credentials. No merchant credentials or real transactions have been provisioned by these source changes.

### Phase C — shurjoPay hosted gateway

The candidate includes a separate shurjoPay provider ID with independently encrypted sandbox/live username, password and merchant prefix. The broker obtains a short-lived token, initiates the hosted checkout through `secret-pay`, and verifies the provider order server-to-server before voucher fulfilment. Verification binds the provider order ID to the original OpenLink transaction reference and checks BDT currency, amount, payable amount and received amount; both payable and received must equal the complete saved order amount. The customer browser return is navigation only, not payment proof. Card and wallet methods remain merchant-account-specific and each intended method requires a separate sandbox test.

The public API reviewed documents token, hosted checkout and transaction verification, but not a complete refund initiation/status flow. OpenLink therefore leaves shurjoPay refunds to the merchant portal and does not automatically revoke vouchers based on an unsupported or ambiguous refund status. Dedicated broker tests exercise token acquisition, checkout fields, bearer authorization, order binding, BDT amount checks and full payable/received amounts. No merchant credentials or real transactions are provisioned by these source changes.

### Phase G — PortPos v2 hosted invoices

The candidate's PortPos adapter creates a v2 invoice, stores the returned invoice ID against the immutable OpenLink order and redirects to the provider's allowlisted hosted payment URL. The broker signs each request with the PortPos documented timestamped Bearer token, then uses the authenticated invoice-read endpoint to verify invoice ID, merchant reference, BDT currency and exact amount. Fulfilment additionally requires the invoice's accepted order state, gateway APPROVED status and provider approval code. The PortPos IPN endpoint accepts invoice/reference/amount only as a lookup hint and re-queries the invoice before changing order status. A read-only missing-invoice probe does not create or charge an order.

PortPos documents a refund request endpoint, but its published invoice-read example does not give OpenLink a reliable terminal refund amount/status contract for confirming the final funds returned. OpenLink therefore leaves refund initiation and confirmation to the merchant portal; it does not expose a refund button or automatically revoke voucher access based solely on a refund-request response. The broker test suite covers invoice creation, authenticated invoice lookup, order/reference/amount/currency checks, approval gating, credential isolation and the manual-refund boundary. See the [PortPos v2 API documentation](https://developer.portpos.com/documentation-v2.php).

### Phase H — aamarPay hosted checkout

The candidate's aamarPay adapter creates a JSON hosted checkout with the merchant's sandbox/live store ID and signature key. Browser success/fail/cancel POSTs are accepted as return navigation only; the broker queries the documented Search Transaction API using the stored merchant transaction ID and checks the returned store identity, merchant reference, amount, currency and bank/provider transaction ID. The documented status mapping is 0 initiated/pending, 2 successful, 3 expired and 7 failed; the adapter requires status 2 / Successful before fulfilment, keeps 0 pending and marks 3/7 failed. A setup probe checks API reachability and JSON behavior only—it is not proof that the merchant keys are valid. A provider-verified sandbox purchase is still required before enabling live mode.

The public aamarPay documentation reviewed does not establish a complete final refund-status API, so refunds remain merchant-portal/manual and no automatic voucher revocation is tied to an ambiguous refund notification. Dedicated tests cover hosted checkout, server-side transaction lookup, reference/store/amount/currency binding, success/expired/failed states, read-only credential probe and the manual-refund boundary. See the [aamarPay JSON initiate documentation](https://aamarpay.readme.io/reference/initiate-payment-json) and [Search Transaction API](https://aamarpay.readme.io/reference/search-transaction).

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

Google Pay is not a standalone OpenLink payment rail. Google requires an existing payment service provider to process Google Pay transactions, and production integration requires merchant/domain approval. Add it only through a named PSP/acquirer adapter that exposes a documented merchant API or hosted checkout, supports the merchant's eligible entity and BDT settlement, and passes sandbox and production-access acceptance. Do not assume the SSLCOMMERZ channel list or a generic wallet label proves Google Pay support.

### Phase B — direct bKash v1.2.0-beta without-agreement flow

A first direct bKash adapter is now present in candidate source, separate from SSLCOMMERZ. It is optional and is enabled only when the broker receives an approved merchant's bKash sandbox/live credentials. The current adapter targets the v1.2.0-beta Tokenized-without-Agreement endpoint family and uses mode 0011 for the one-time hosted flow, broker-held token grant/refresh, hosted checkout redirect, server-side execute, payment-status query and full-refund status lookup. bKash's official merchant plugin documents the v1.2.0-beta Tokenized-without-Agreement integration type. The merchant demo portal separately lists Tokenized Checkout v2, which requires an Agreement ID; that v2 product is not implemented here. A merchant account provisioned for another Checkout product/version must not use this adapter without matching implementation and sandbox tests.

The broker binds each bKash payment to the stored OpenLink order, merchant invoice, amount, BDT currency, bKash payment ID and returned transaction ID. The browser return is not treated as payment proof. A provider query must confirm the exact stored order before voucher issuance. An ambiguous refund outcome is held for manual review instead of automatically issuing another refund request.

The implementation has mocked API tests but has **not** passed a real merchant sandbox transaction. The exact tokenized product version, onboarding parameters, sandbox credentials and any merchant-specific requirements must be confirmed for each authorized merchant before activation. Agreement/tokenized recurring checkout remains out of scope and is not enabled.

Official references:
- https://developer.bka.sh/docs/checkout-url-process-overview
- https://developer.bka.sh/reference
- https://github.com/bKash-developer/bKash-for-woocommerce

### Phase C — Direct Nagad adapter

The separate SSLCOMMERZ hosted-channel route is documented in Phase A.1. PayStation hosted checkout also lists Nagad when enabled for the merchant account. These are aggregator routes, not a direct Nagad API adapter.

**Public-source audit rechecked 15 December 2026:** Nagad's public merchant-service page confirms that Merchant Pay is a service, but the public material reviewed does not expose a developer API contract. Community integration documentation reports that the Nagad Online Payment API Integration Guide v3.3 is supplied to merchants during onboarding and describes initialize, place-order and status-check operations. That is useful discovery context only; it is not an authoritative substitute for the exact provider-issued contract for a particular merchant.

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

### Phase D — Direct Rocket / DBBL Bill Pay adapter

The separate SSLCOMMERZ hosted-channel route is documented in Phase A.1. PayStation hosted checkout also lists Rocket when enabled for the merchant account. Those are aggregator routes, not a direct DBBL/Rocket adapter.

**Two DBBL/Rocket products must not be conflated:**

1. **Rocket Merchant Pay (merchant-present):** DBBL's public merchant-payment page describes the merchant initiating a transaction from the merchant's mobile, issuing a receipt, and the customer receiving SMS/IVR confirmation. That public description does not specify a server-to-server checkout or status API. This flow is not an online self-service captive-portal checkout.
2. **Rocket Bill Pay (biller/reference verification):** DBBL publishes a Rocket Biller directory with biller codes and names. A third-party RISE CRM integration guide describes a distinct Bill Pay integration in which the customer pays a bill in the Rocket app or USSD, then submits the transaction ID (TrxID); the bill is confirmed against the Biller ID, bill number and required amount. The guide says DBBL issues API credentials to onboarded billers and mentions a Biller ID, API User ID/password and Auth username/password. This is useful evidence that a biller transaction-check product may exist, but it is **third-party implementation documentation, not DBBL's official API contract**. Do not assume its credential names, endpoint, authentication scheme, request/response schema or status meanings are current or authoritative.

**Implemented in candidate source — contract mapping and TrxID workflow:** OpenLink now has a separate Rocket Bill Pay provider ID and encrypted sandbox/live credential slots, a bank-profiled bill-number generator, durable order storage, a customer page showing the DBBL Biller ID / bill number / exact BDT amount, a TrxID submission endpoint, and an order-bound server-to-server status lookup. The bank profile maps the status endpoint, JSON/form request encoding, request field names, response JSON paths, amount units, authentication placement, bill-number length/prefix/alphabet and exact final status values. The adapter verifies that a final success response echoes the configured Biller ID, generated bill number and submitted TrxID and confirms the exact BDT amount; the customer-supplied TrxID itself is never proof. Pending/timeout cases remain reserved for reconciliation, not-found/failed cases can be corrected, and a TrxID cannot be reserved or verified against another order. The browser never requests or stores Rocket PINs or OTPs. Automatic refunds/reversals remain manual.

**DBBL wire acceptance is still blocked on the official contract, not on the OpenLink order flow.** An authorized adult/business representative must obtain the current DBBL Bill Pay Biller API guide, a registered biller account and sandbox credentials. That guide must confirm the official endpoint host/path, HTTP method, request and response formats, exact credential roles, authentication/signature or encryption requirements, bill-number restrictions, source-IP allowlisting, TrxID lookup semantics, success/pending/not-found/failure codes, amount/currency meaning, timeout/retry rules, duplicate and settlement behavior, and refund/reversal API (or its absence). The current profile supports JSON/form requests and JSON responses with Basic/body/custom-header authentication; if DBBL requires XML, signed/encrypted payloads, a different HTTP method, or a non-DBBL-owned host, add and review the missing protocol support before attempting requests. Do not infer those details from community guides. Merchant secrets must remain in the broker's encrypted configuration, never in chat, Git, CI or router UCI.

The Rocket adapter currently has mocked tests for bill-number formatting, mapped JSON/form requests, amount encodings, authentication modes, success/pending/not-found/failure states, wrong biller/bill number/TrxID/amount, credential probing and TrxID replay protection. These are not DBBL certification. A genuine provider-authoritative sandbox payment and status lookup are still required before live mode is possible; the broker's existing exact-credential fingerprint sandbox gate remains in force. If DBBL only provisions merchant-present Mobile Pay and does not provision the Bill Pay API to this merchant, the route must stay disabled.

If SSLCOMMERZ confirms that an enabled channel accepts Rocket wallets, test it through the hosted flow. OpenLink's session adapter sends the documented `multi_card_name` filter when configured; this is still selection through SSLCOMMERZ, not a direct Rocket adapter or evidence that Rocket settles for the merchant.

References:
- DBBL Rocket Merchant Payment (official): https://www.dutchbanglabank.com/rocket/merchant-payment.html
- DBBL Rocket Biller directory (official): https://app.dutchbanglabank.com/DBBLWeb/MobileBiller
- RISE Rocket Bill Pay integration guide (third-party discovery only; not an implementation authority): https://risedocs.fairsketch.com/doc/view/rocket-payment-method/379

### Phase E — Bangla QR acquiring integration

Bangladesh Bank's National QR Code Standard for Retail Payment defines Bangla QR as an interoperable, EMV Merchant-Presented QR format: the merchant presents the QR and the customer scans it with the customer's financial-institution application. The guideline applies to issuers, acquirers, transaction processors, third-party payment aggregators and merchants; merchant onboarding is handled through the participant/acquirer framework. It is a QR scheme/format and settlement framework, not by itself a public merchant API endpoint.

A safe OpenLink integration therefore requires an authorized acquiring bank, PSP or PSO to provide the exact merchant integration pack and sandbox. At minimum that contract must specify:
- whether the merchant receives static or transaction-specific/dynamic QR payloads;
- how a payment is uniquely bound to an OpenLink order and exact BDT amount;
- the authenticated server-side confirmation/status or reconciliation mechanism;
- merchant/acquirer identity, transaction IDs, signing/authentication and replay handling;
- timeout, duplicate, reversal, refund and settlement-report semantics.

Until those requirements are documented and tested, Bangla QR may be handled only as a manually verified offline payment method. A displayed QR, customer-provided receipt, screenshot, SMS or transaction reference is not an authoritative payment confirmation and must never trigger automatic voucher issuance. Do not generate a QR payload by guessing EMV fields or merchant identifiers.

Official reference:
- Bangladesh Bank, *Guidelines for Bangla QR Code Based Payments* (National QR Code Standard for Retail Payment): https://www.bb.org.bd/mediaroom/circulars/psd/jan062021psd01.pdf

### Phase F — Apple Pay

Apple's current published supported-country/region list does not include Bangladesh. Keep Apple Pay hidden for a Bangladesh-based merchant deployment unless the acquirer/PSP confirms in writing that the merchant's legal entity, processing country, currency and cardholders are eligible and supplies a supported integration. Apple Pay acceptance is PSP/acquirer-dependent; do not add a local button or claim support from frontend code alone.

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


## Owner credential and live-payment setup

The administrator Payments screen provides separate credential forms for all seven source-implemented broker routes. Rocket Bill Pay additionally requires the exact DBBL-issued API mapping profile:

| Provider | Owner-supplied merchant fields |
|---|---|
| SSLCOMMERZ | Store ID, Store password, optional exact multi_card_name allowed by the merchant account |
| bKash | Merchant username, password, App key and App secret |
| PayStation | Merchant ID and merchant password/API key |
| shurjoPay | Merchant username, password and merchant prefix |
| PortPos | App key and secret key |
| aamarPay | Store ID and signature key |
| Rocket Bill Pay | DBBL-issued Biller ID, API User ID/password, authentication username/password and the exact DBBL-issued contract mapping profile (JSON) |

Sandbox and live credentials are stored as separate credential versions. Secret inputs are write-only; blank secret fields preserve the saved value. After the router's optional Administrator HTTPS listener has been explicitly configured and enabled (it is disabled by default), the router sends these values over same-origin HTTPS to the hosted broker, where the broker encrypts its provider configuration file using the separately mounted PAYMENT_BROKER_CREDENTIAL_KEY_FILE. Do not place merchant credentials in router UCI, .env, source control, CI artifacts or support chat. A responsible business owner or authorized merchant representative must obtain and enter these values.

Before using the screen, the operator must deploy the hosted broker behind a publicly reachable HTTPS endpoint with valid TLS; configure PAYMENT_BROKER_PUBLIC_URL, per-site OPENLINK_SITE_KEYS and OPENLINK_SITE_RETURN_URLS; mount the provider-configuration master key as a private 32-byte file; and configure the same Site ID/HMAC key in LuCI → Payments. Keep the site key and provider master key in a protected password manager/off-host backup. The router's broker connection setting is write-only for the key and rejects credential edits without same-origin HTTPS. Enabling HTTPS administration is a prerequisite for the LuCI Payments Manager; do not submit merchant credentials while the HTTPS listener is unavailable.

Configure one provider in Sandbox mode first, enter its test credentials, save/test, create an enabled test payment plan and perform a real provider-hosted sandbox checkout through the reachable broker callback. OpenLink must verify the provider's authoritative server-side order status and amount before sandbox proof is accepted. The checkbox only requests recording that proof; it cannot manufacture a proof order. Live activation remains blocked until the broker finds a matching verified sandbox order for the exact sandbox credential fingerprint. Then switch the form to Live, enter provider-issued production values and enable live mode only after the merchant owner approves the change.

PayStation may expose Nagad, Rocket, bKash, Upay or card channels only when the merchant has enabled those channels in its PayStation account; these remain PayStation aggregation transactions, not direct Nagad/Rocket APIs. Direct Nagad still needs its own official merchant API contract, credentials and test environment. The Rocket Bill Pay source adapter exists, but its exact DBBL-issued contract and genuine merchant sandbox acceptance remain outstanding. These are distinct from aggregator-hosted Nagad/Rocket channels. Manual payment receiving account numbers remain in Provider Info settings and are not API credentials. Refund initiation/status support remains provider-specific.

All seven source-implemented routes currently have mocked broker-contract tests. No genuine hosted sandbox checkout, callback, authoritative status reconciliation and voucher-issuance acceptance sequence has yet been executed through this hosted broker. Owner-run acceptance remains required before live mode.