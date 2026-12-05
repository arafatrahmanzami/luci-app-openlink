# OpenLink hosted payment broker

This is a separate HTTPS service. It keeps SSLCOMMERZ merchant credentials and the public IPN endpoint away from the MIR3 router. The router calls the broker outbound over HTTPS using a site-specific HMAC key.

## Implemented in this module

- Site-authenticated, signed order creation and status lookup.
- Immutable BDT integer-paisa amount and voucher-term snapshots.
- Idempotent order creation keyed by the local OpenLink order ID.
- Hosted customer checkout page; payment details are entered only on the provider-hosted page.
- Server-side SSLCOMMERZ hosted-session creation.
- Public IPN endpoint that always validates the transaction with the SSLCOMMERZ Validation API.
- Exact order transaction ID, amount, currency, merchant-store and provider status checks.
- Risk-level 1 transactions are held for manual review and are not eligible for automatic voucher issuance.
- Atomic private JSON persistence and a single-instance file lock.

The OpenLink router integration now includes an outbound signed HTTPS client, administrator-controlled voucher plans, a customer checkout page at `/payment`, a hosted-checkout redirect, and a return/status flow. After return, the router fetches the authenticated broker status and invokes the existing one-time voucher fulfilment path only for a provider-verified order. The broker itself never connects to the router or issues the voucher.

## Requirements

- Go 1.26 or later.
- A public DNS name and valid TLS certificate for the broker.
- Authorized SSLCOMMERZ merchant onboarding and sandbox credentials for sandbox testing.
- A legally authorized adult/business representative must handle merchant onboarding, contracts, KYC and production credentials. The broker's public IP must be registered with SSLCOMMERZ before live refund requests are used.
- Do not use live mode until the merchant account has been approved and sandbox, callback, refund and reversal acceptance tests have passed.

## Configuration

All values are environment variables. Do not commit a real .env file or merchant credentials.

    PAYMENT_BROKER_LISTEN_ADDR=:8443
    PAYMENT_BROKER_PUBLIC_URL=https://pay.example.com
    PAYMENT_BROKER_STORE_PATH=/var/lib/openlink-payment-broker/payment-broker.json
    PAYMENT_BROKER_TLS_CERT=/run/secrets/tls.crt
    PAYMENT_BROKER_TLS_KEY=/run/secrets/tls.key

    SSLCOMMERZ_MODE=sandbox
    SSLCOMMERZ_STORE_ID=your-sandbox-store-id
    SSLCOMMERZ_STORE_PASSWORD=your-sandbox-store-password

    OPENLINK_SITE_KEYS=mir3-lab=REPLACE_WITH_64_OR_MORE_HEX_CHARACTERS
    OPENLINK_SITE_RETURN_URLS=mir3-lab=http://192.168.254.1:7891/payment/return

Each site key must be at least 32 random bytes. Use different keys per site and environment. The key authenticates the router; it is not a payment-provider credential.

## HTTPS deployment

The service terminates TLS itself. Mount a certificate and private key readable only by the service. Expose the configured listener on the public HTTPS port via a firewall/NAT mapping that preserves TLS. Do not publish the service over plaintext HTTP. The container example stores the database in a persistent volume and runs as a non-root user.

    docker build -t openlink-payment-broker:dev -f payment-broker/Dockerfile .
    docker run --detach --name openlink-payment-broker --restart unless-stopped       --publish 443:8443       --volume openlink-payment-data:/var/lib/openlink-payment-broker       --mount type=bind,src=/secure/path/tls.crt,dst=/run/secrets/tls.crt,readonly       --mount type=bind,src=/secure/path/tls.key,dst=/run/secrets/tls.key,readonly       --env-file /secure/path/openlink-payment-broker.env       openlink-payment-broker:dev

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

- POST /v1/sites/{site}/orders: create or retrieve an idempotent hosted checkout order. JSON contains the exact local order ID, server-selected plan, amount in paisa, BDT currency and immutable voucher terms. Returns an opaque checkout URL.
- GET /v1/sites/{site}/orders/{order-id}: return site-scoped broker status, transaction ID and validation/risk details. It never accepts a payment status from the router.
- GET /healthz: liveness only; it does not disclose merchant or order data.
- GET /checkout/{opaque-token} and POST /checkout/{opaque-token}/start: customer checkout.
- POST /ipn/sslcommerz: public provider notification; provider API validation is mandatory.\n- POST /v1/sites/{site}/orders/{order-id}/refund: signed, site-scoped full-refund request; the broker persists the refund transaction ID before calling SSLCOMMERZ.\n- A signed GET /v1/sites/{site}/orders/{order-id} also reconciles an outstanding refund against the provider status API. Refund processing does not revoke a voucher; OpenLink acts only when the provider reports `refunded`. A provider `cancelled` refund status is held for manual merchant review and cannot be automatically retried or treated as a completed refund.
- GET or POST /return/{opaque-token}: customer-facing return page; the redirect itself is never proof of payment.

The broker's SSLCOMMERZ IPN URL must be entered in the merchant portal and point to the public HTTPS broker endpoint (`https://pay.example.com/ipn/sslcommerz`); the router itself is not an IPN listener. For live refunds, SSLCOMMERZ requires the broker's public IP to be registered in the merchant account. Sandbox and production must use their respective credentials and endpoints.\n\nThe router's client configuration is stored separately at `/etc/openlink/payment-broker.json` with mode `0600`; it contains only the broker HTTPS origin, site ID and site-specific HMAC key. It does not contain SSLCOMMERZ credentials. Use the same site ID/key pair in `OPENLINK_SITE_KEYS` on the broker. The portal plan catalogue is managed through the authenticated `/admin/payments/plans` GET/POST API. It is stored at `/data/payment_plans.json` (mode `0600`).

## Router setup (operator-managed)

Create `/etc/openlink/payment-broker.json` on the router with restrictive permissions (`0600`):

    {"url":"https://pay.example.com","site_id":"mir3-lab","site_key_hex":"<the same site key configured on the broker>"}

Set the broker's `OPENLINK_SITE_RETURN_URLS` to the router's reachable captive-portal address. The router makes only outbound HTTPS requests; do not forward public broker or provider callback traffic to the router.

Configure a plan using the authenticated `/admin/payments/plans` API. Example request body (amounts are paisa, not taka):

    [{"id":"wifi-1h","name":"1 hour","amount_minor":5000,"enabled":true,"voucher_spec":{"name":"1 Hour","duration_minutes":60,"data_limit_mb":0,"upload_limit_kbit":0,"download_limit_kbit":0,"reusable":false,"max_devices":1}}]

The example creates a BDT 50.00 plan for a 60-minute voucher. A zero data or rate limit means unlimited in the current OpenLink voucher model. Plans are disabled unless `enabled` is true. The plan API requires the existing OpenLink administrator session; do not expose it publicly without that authentication.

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

Mocked tests do not prove that a merchant account is enabled, public callbacks are reachable, real sandbox settlement works, or a live payment has been received. Complete the authorized SSLCOMMERZ sandbox run before enabling payments.
