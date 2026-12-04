# Payment order foundation

This document describes the experimental provider-neutral payment-order layer. It is not a live payment integration and must not be advertised as accepting online payments.

## Current behavior

- Orders are stored in `/data/payment_orders.json` using atomic JSON replacement and mode 0600.
- Currency is fixed to BDT. `amount_minor` is an integer number of paisa; floating-point amounts are not accepted.
- An order contains a provider slug, plan key, amount, currency, idempotency key, status, provider transaction ID, provider event IDs, and timestamps.
- The authenticated admin API can create and list orders. Creation is idempotent for the same provider/key and rejects reuse of that key with a different plan or amount.
- A provider adapter must implement two trust stages: `VerifyCallback` authenticates and parses the signed callback, then `FetchTransactionStatus` queries the provider's authenticated server API. The server compares provider, order ID, transaction ID, amount and currency before accepting the API-reported status. A valid callback signature alone is not sufficient. No adapter is registered by default.
- The callback handler rejects plaintext HTTP. It is deliberately not mounted on the captive portal HTTP mux; a dedicated public HTTPS callback listener and provider-specific adapter are prerequisites.
- No customer checkout page, provider API client, merchant credential, provider reconciliation job, or automatic voucher issuance is enabled.

## Current state transitions

- `pending` may become `verified` or `failed` only after a signed callback is authenticated and the provider's server API confirms the matching transaction status. An API outage returns 503; an authoritative pending response leaves the order pending.
- `verified` may become `refunded` or `reversed`, referencing the original verified transaction.
- `refunded` may become `reversed` if the provider reports a subsequent reversal.
- Event IDs and transaction IDs are checked for reuse; repeated event IDs are idempotent.
- Amount and currency must exactly match the persisted order. This foundation supports full-order refunds only; partial refunds are not modeled.

## Adapter requirements before enabling a provider

1. Implement the provider's actual signature algorithm and timestamp/replay validation.
2. Implement `FetchTransactionStatus` as a server-to-server query of the provider's authenticated transaction API. Do not infer settlement from the callback body or callback signature.
3. Normalize provider-specific event IDs, order references, transaction IDs, status, amount, and currency into `PaymentNotification`.
4. Verify merchant account identity, exact order reference, BDT amount, and transaction status.
5. Handle duplicate, delayed, out-of-order, failed, refunded, and reversed notifications.
6. Provide a dedicated TLS listener reachable at the provider's required public callback URL. Do not expose callbacks over captive-portal HTTP or bind the public callback to the LAN-only management listener.
7. Implement idempotent voucher fulfillment with durable order-to-voucher linkage and crash recovery before enabling automatic issuance.
8. Complete sandbox tests and merchant acceptance using real provider credentials before enabling the adapter.

Until those requirements are met, leave the adapter registry empty. An unconfigured provider returns HTTP 503; this is intentional fail-closed behavior.
