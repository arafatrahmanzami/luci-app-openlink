# OpenLink implementation and MIR3 status — 2026-12-15

This is the current status snapshot for the release candidate. The earlier [2026-12-07 status record](IMPLEMENTATION-STATUS-2026-12-07.md) is retained as historical evidence and is not the current package or payment checkpoint.

## Repository and candidate

- Repository: `arafatrahmanzami/luci-app-openlink`.
- Candidate branch: `release-candidate/mipsle-20261129`.
- Last successful SDK package-build source input: `9c5e3050589e10a92b39b0f33978b28c6b20bf4c`.
- The current branch head is `398e43dbceb60fee2826c6c59f1902d5e2a4e70c`. Source/MIPSLE validation passed in [push run #49373127243](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49373127243) and [PR run #49373144024](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49373144024); payment-broker unit/security checks passed in [PR run #49373143797](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49373143797). The full manual-payment notification regression covers submission, review, rejection and confirmed approval and rejects customer identifier leakage.
- The current recipes have advanced to backend r95, LuCI r87 and meta-package r68. The SDK package workflow supports manual dispatch or a deliberate `[package-build]` candidate push and has not yet been run for these revisions; the previously inspected r94/r86/r67 artifact is historical, not the current candidate bundle.
- PR #1 remains open, draft and unmerged; base branch is `main`.
- Main baseline at this checkpoint: `73297e567a113397b43ff02d10fb7844c695c23b`.
- The live Xiaomi Mi Router 3 has not been changed by this source work. Existing backups and rollback archives remain preserved.

## Current source and package validation

| Component | Candidate version | Package architecture |
|---|---:|---|
| `openlink-portal` | 1.0-r95 | `mipsel_24kc` |
| `luci-app-openlink` | 1.0-r87 | `mipsel_24kc` |
| `luci-app-openlink-captive-portal` | 1.0-r68 | `noarch` |

Historical SDK package-build validation for the prior r94/r86/r67 source checkpoint:

- [Push run #49361004353](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361004353): source validation, MIPSLE smoke build and full X-WRT 26.10 `ramips/mt7620` package build passed.
- [PR validation run #49361022326](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361022326): source validation and MIPSLE smoke build passed.
- [Broker run #49361022338](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361022338): broker unit/security validation passed.

Source validation includes Go tests, `go vet`, vulnerability scan, frontend build/static checks, shell and Lua 5.1 syntax, LuCI UCI transaction tests, OpenNDS BinAuth reason tests, theme allowlist tests, sysupgrade keep-file tests, JSON validation and MIPSLE soft-float compilation.

The last successful three-package bundle (r94/r86/r67) is [artifact #16795169987](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361004353/artifacts/16795169987), 4,566,360 bytes, uploaded artifact SHA-256:

`6a03714ca73f0063a26324ad38161384c1ca1aaa32f8e779b6fbf8b7c49f407d`

All three APKs were extracted and inspected with the X-WRT APK 3.0.5-r4 reader and a separately rebuilt APK 3.0.2-r5 compatibility reader. Package and payload checksum manifests passed. The MIPSLE smoke binary is a test artifact, not an installation package.

**Important:** the APKs are unsigned experimental CI artifacts. The `--allow-untrusted` option was used only for local package extraction/inspection. It is not a signature check and does not make the packages safe or approved to install.

## Implemented source capabilities

### Captive portal and voucher administration

The candidate includes the OpenNDS-backed captive portal, voucher lifecycle and batch operations, Free Trial and Provider Contact Pass, per-voucher rate/quota/session policies, durable usage state, LuCI settings, web admin UI, themes, backup/restore and sysupgrade preservation. Optional policies remain configurable and should remain disabled/unlimited until measured on the target router.

### Identity and review

The candidate includes Browser/MAC/Hybrid/Risk-based Hybrid identity policies, optional SMS and Google/Meta proofs, verified account binding, guest-consented DHCP/coarse browser review signals, a fail-closed identity resolver, an administrator review queue and manual inspection workflow. Browser storage, MAC addresses, DHCP characteristics and browser environment signals are not immutable device identity. Additional factors remain off by default until provider callbacks and router acceptance are completed.

### Payments

Seven provider routes are implemented in source:

1. SSLCOMMERZ hosted checkout, including the merchant-enabled channel filter.
2. Direct bKash v1.2.0-beta Tokenized Checkout without-agreement.
3. PayStation hosted aggregation.
4. shurjoPay hosted checkout.
5. PortPos v2 hosted invoices.
6. aamarPay hosted checkout.
7. A separate contract-mapped Rocket Bill Pay bill-reference/TrxID verification workflow.

The shared order system uses durable orders, immutable voucher-term snapshots, integer-paisa BDT amounts, authenticated broker requests, idempotency and order-to-voucher reconciliation. The broker, not the router or browser, holds payment provider credentials and performs authoritative provider verification.

Rocket Bill Pay has encrypted sandbox/live credential slots, bank-profiled bill-number generation, durable bill orders, customer TrxID submission, authenticated order-bound status lookup, exact Biller ID/bill number/TrxID/amount matching, replay protection and an admin reconciliation action. Its wire mapping must be filled from the actual DBBL-issued merchant guide. The current mapping profile supports HTTPS DBBL-owned hosts, JSON/form requests, JSON responses and explicit authentication placement. If the actual guide specifies another protocol, it needs reviewed implementation and tests. Mock tests are not DBBL certification.

A separate manual bKash/Nagad/Rocket request workflow supports customer submissions, pending/review/reject/operator-confirmed approval, duplicate-safe voucher fulfilment, audit history and encrypted off-router archive backup/preview restore. A customer-provided transaction reference, screenshot, SMS or IVR message is not authoritative payment proof. The operator must independently verify the merchant-side transfer before approval.
Manual-payment lifecycle events are also written to the local notification feed using generic messages with no customer transaction reference, payer phone, client IP or MAC. Notification persistence errors are now logged instead of silently discarded, with a regression test for event coverage and privacy.

**Payment acceptance is not complete:** no genuine provider-hosted sandbox end-to-end transaction has been completed through OpenLink, and no production merchant credentials or transactions are configured. Direct Nagad remains unimplemented pending its provider-issued merchant contract. Rocket Bill Pay source support exists, but DBBL contract review and real sandbox acceptance remain pending. SSLCOMMERZ/PayStation wallet channels are aggregator routes, not direct Nagad/Rocket APIs. Automatic Bangla QR fulfillment requires a merchant-specific acquiring bank/PSP/PSO API and authenticated order-bound transaction status. Automatic refunds/reversals remain manual where a provider contract does not expose a complete authoritative lifecycle.

Merchant onboarding, contracts, eligibility/KYC and any real payment credentials must be handled by an appropriately authorized adult/business representative. Merchant secrets and personal payment data must not be put in chat, Git, router UCI or CI artifacts. Keep online payment plans disabled until the intended provider routes pass genuine acceptance.

### Telegram remote administration

Telegram controls a limited, allowlisted subset of OpenLink administrator functions. Remote writes are opt-in, confirmation-bound and audited; arbitrary shell, SSH, Wi-Fi/WAN/LAN/DHCP/DNS/firewall configuration, firmware/reboot and merchant-payment mutations are excluded. Full guest IP addresses are intentionally retained in private messages to configured allowlisted administrators under the documented operator-approved data-sharing policy. Voucher redemption codes, FAS/session tokens and credentials remain withheld.

## Outstanding release and MIR3 acceptance gates

### Package trust and compatibility

- Refresh the read-only MIR3 inventory. The last supplied inventory is dated 2026-12-07 and reported kernel 6.18.55.
- Obtain the complete current `/etc/apk/db/installed`, `/etc/apk/world`, trusted keys, `/etc/apk/arch`, `apk --print-arch` and exact installed package versions.
- The current SDK job reports generic `LINUX_VERSION-6.18=.64` but does not ship `staging_dir/target-*/kernel.version`; do not infer a full kernel build hash or module vermagic from that value.
- The r94 package build emitted no `kmod-nft-bridge` APK/module, and OpenLink has no direct dependency on that module because the quota table uses nftables family `inet`. This does not prove the live router's dependency state: the backend still depends on `nftables-json`; verify the existing `kmod-nft-core` chain against the exact installed package database/world without replacing or upgrading kernel modules.
- Sign the exact APKs with a private key trusted by the router and verify them with the router keyring. Then run normal-trust offline forward/rollback solver checks. Measure transaction scratch space, free overlay after transaction and rollback behavior. Do not install the unsigned CI artifacts.

### Router runtime acceptance

- [Issue #2 — Free Trial save latency, CPU and session expiry](https://github.com/arafatrahmanzami/luci-app-openlink/issues/2) remains open pending timestamped save measurements, CPU/process snapshots, OpenNDS state and actual expiry/re-prompt evidence.
- [Issue #3 — duplicate firewall entries](https://github.com/arafatrahmanzami/luci-app-openlink/issues/3) remains open pending sanitized live `uci show firewall`, relevant `fw4 print`, nftables and LuCI screenshot evidence that identifies the actual duplicate object.
- [Issue #5 — dashboard live-client count](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5) remains open pending comparison with `ndsctl json` for voucher, Free Trial, Provider Pass, deauthentication and OpenNDS-unavailable states.
- Complete controlled checks for guest isolation, DNS/DHCP, OpenNDS callbacks, quotas/re-prompt, identity conflicts/manual review, LuCI operation, runtime RSS/CPU, uninstall/rollback and retention of existing administrator data.

### Merchant acceptance

- [Issue #4 — MFS payment verification and voucher issuance](https://github.com/arafatrahmanzami/luci-app-openlink/issues/4) remains open until genuine provider-side sandbox tests and deployment gates pass.
- Obtain the official DBBL Bill Pay Biller API guide and approved sandbox through the authorized merchant representative; verify the actual protocol and complete a real bill payment plus authoritative TrxID status lookup.
- Obtain Nagad's provider-issued merchant contract before implementing a direct Nagad adapter.
- Obtain the acquiring bank/PSP/PSO Bangla QR merchant API before implementing automatic QR fulfillment.
- Complete provider-specific callback, duplicate/late notification, timeout, reconciliation, refund/reversal and exactly-once voucher acceptance tests.

### Remaining source hygiene

The current source workflow reports a non-blocking Go formatting cleanup warning for `manual_payment_requests_test.go`. The workflow's review artifact contains a formatted copy; Go tests, vet and the source validation workflow passed. This is cleanup debt, not a live-payment or router acceptance result.

## No installation or live-router change

No candidate APK has been installed. No router configuration, network, firewall, DHCP, wireless, OpenNDS service, feed, reboot or sysupgrade operation was performed by this source work. PR #1 remains draft/open/unmerged; `main` remains unchanged. Preserve all existing backup and rollback archives until the agreed captive-portal and voucher-auth acceptance tests pass.
