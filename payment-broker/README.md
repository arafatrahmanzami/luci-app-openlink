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

This broker does not itself create an OpenLink voucher. The router-side client must fetch the broker's authenticated order status and pass only a verified result into the existing payment-order fulfillment code. That router integration is a separate acceptance gate.

## Requirements

- Go 1.26 or later.
- A public DNS name and valid TLS certificate for the broker.
- Authorized SSLCOMMERZ merchant onboarding and sandbox credentials for sandbox testing.
- A legally authorized adult/business representative must handle merchant onboarding, contracts, KYC and production credentials.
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

Endpoints:

- POST /v1/sites/{site}/orders: create or retrieve an idempotent hosted checkout order. JSON contains the exact local order ID, server-selected plan, amount in paisa, BDT currency and immutable voucher terms. Returns an opaque checkout URL.
- GET /v1/sites/{site}/orders/{order-id}: return site-scoped broker status, transaction ID and validation/risk details. It never accepts a payment status from the router.
- GET /healthz: liveness only; it does not disclose merchant or order data.
- GET /checkout/{opaque-token} and POST /checkout/{opaque-token}/start: customer checkout.
- POST /ipn/sslcommerz: public provider notification; provider API validation is mandatory.
- GET or POST /return/{opaque-token}: customer-facing return page; the redirect itself is never proof of payment.

The router integration must use HTTPS certificate verification, bounded request timeouts, unique request nonces, a site-specific secret, and the existing voucher fulfillment path. Do not store provider credentials on the router.

## Status handling

- pending, initiating, awaiting_payment, initiation_unknown: do not issue a voucher.
- verified: provider validation matched the stored order and risk level was not flagged; eligible for router-side fulfillment.
- risk_review: do not issue automatically; manual merchant review is required.
- failed or cancelled: no voucher.
- Provider validation outage or mismatched data: IPN returns an error; retry after reconciliation. Never treat an API timeout as payment success or failure.

## Test

Run from this directory:

    go test -race ./...
    go vet ./...

Mocked tests do not prove that a merchant account is enabled, public callbacks are reachable, real sandbox settlement works, or a live payment has been received. Complete the authorized SSLCOMMERZ sandbox run before enabling payments.
