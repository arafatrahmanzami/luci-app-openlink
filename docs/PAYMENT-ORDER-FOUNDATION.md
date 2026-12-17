# Payment order foundation

**Payment implementation is a required OpenLink capability.** See [Payment integration roadmap](PAYMENT-INTEGRATION-ROADMAP.md) for the provider plan, hosted-broker architecture, onboarding dependencies and acceptance criteria. This document remains the source-level description of the current payment-order foundation; it is not evidence of a live provider integration.

This document describes the experimental provider-neutral payment-order layer. It is not a live payment integration and must not be advertised as accepting online payments.

## Current behavior

- Orders are stored in `/data/payment_orders.json` using atomic JSON replacement and mode 0600.
- Currency is fixed to BDT. `amount_minor` is an integer number of paisa; floating-point amounts are not accepted.
- An order contains a provider slug, plan key, BDT integer-paisa amount, idempotency key, status, provider transaction/event IDs, immutable voucher-term snapshot and optional voucher ID. New admin-created orders require the voucher-term snapshot.
- The authenticated admin API can create and list orders. Creation is idempotent for the same provider/key and rejects reuse with different plan, amount or voucher terms. The server validates duration, data/rate caps and reusable-voucher device policy before persisting the snapshot.
- The adapter contract has two trust stages: `VerifyCallback` authenticates and parses the signed callback, then `FetchTransactionStatus` queries the provider's authenticated server API. The server compares provider, order ID, transaction ID, amount and currency before accepting the API-reported status. No adapter is registered by default.
- The callback handler rejects plaintext HTTP. It is deliberately not mounted on the captive portal HTTP mux; a dedicated public HTTPS callback listener and provider-specific adapter are prerequisites.
- After a provider-authoritative `verified` result, the backend creates one voucher from the immutable order snapshot and records an order-to-voucher link. A provider-authoritative `failed` result is a terminal acknowledgement and never issues a voucher. The voucher stores the payment order ID, so a retry after a crash between the voucher write and order-link write finds the existing voucher instead of issuing a duplicate. A verified legacy order without a voucher snapshot fails closed for manual review.
- A confirmed `refunded` or `reversed` state triggers voucher revocation through the normal deletion path. If OpenNDS deauthentication fails, the voucher record is retained and the webhook returns a retryable 503; a repeated provider event retries the revocation. The historical payment order and voucher ID link remain after deletion.
- An authenticated admin reconciliation endpoint can retry voucher issuance/revocation for an already persisted verified/refunded/reversed order. It cannot alter payment status or treat a pending order as paid.
- There is still no customer checkout UI, provider API client, merchant credential, provider adapter, public webhook listener or enabled online payment channel. The adapter registry remains empty.

## Current state transitions

- `pending` may become `verified` or `failed` only after signed callback authentication and provider API confirmation of the matching transaction. Provider API outages return 503; an authoritative pending response leaves the order pending.
- `verified` may become `refunded` or `reversed`, referencing the original verified transaction.
- `refunded` may become `reversed` if the provider reports a subsequent reversal.
- Event IDs and transaction IDs are checked for reuse; repeated event IDs are idempotent.
- Amount and currency must exactly match the persisted order. This foundation supports full-order refunds only; partial refunds are not modeled.

## Adapter requirements before enabling a provider

1. Implement the provider's actual signature algorithm and timestamp/replay validation in `VerifyCallback`.
2. Implement `FetchTransactionStatus` as an authenticated server-to-server query; a callback body or signature alone is not proof of settlement.
3. Normalize provider-specific event IDs, order references, transaction IDs, status, amount, and currency into `PaymentNotification`.
4. Verify merchant account identity, exact order reference, BDT amount, and transaction status.
5. Handle duplicate, delayed, out-of-order, failed, refunded, and reversed notifications.
6. Provide a dedicated TLS listener reachable at the provider's required public callback URL. Do not expose callbacks over captive-portal HTTP or bind the public callback to the LAN-only management listener.
7. Complete the code-level fulfillment path using the persisted voucher spec, durable payment-order linkage, duplicate callback handling and crash-recovery tests. This source foundation is implemented; it remains disabled operationally until an actual provider adapter and public TLS callback endpoint are reviewed and accepted.
8. Complete provider sandbox tests and merchant acceptance using real provider credentials before registering any adapter or exposing a callback URL.

Until those requirements are met, leave the adapter registry empty. An unconfigured provider returns HTTP 503; this is intentional fail-closed behavior.
