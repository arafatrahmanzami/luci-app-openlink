# OpenLink admin frontend reconstruction

Date: 2026-12-11

## Scope and provenance

The candidate contained a compiled React admin bundle with no corresponding tracked source project or source map. The old bundle exposed only the original dashboard, voucher list and basic settings calls. The current tracked frontend is therefore a **reconstruction against the existing OpenLink backend contracts**, not a recovery of the original React source.

The new source lives in **frontend-admin/**:

- **index.html** — application shell and local asset references.
- **app.css** — responsive Bento-inspired visual system, dark/light theme tokens and mobile layout.
- **app.js** — same-origin admin API client, navigation, forms and feature views.

It is dependency-free vanilla JavaScript. It does not download fonts, chart libraries, icons or other runtime assets from a third party. It stores only the display theme preference in browser local storage; administrator passwords, voucher/session tokens and provider secrets are not stored there.

## Implemented views

- **Dashboard:** voucher face value, voucher status, request-scoped OpenNDS authenticated-client count, six-month voucher-value chart, plans and redeemed subnets. The revenue figure is explicitly described as voucher face value and not provider-confirmed cash receipts.
- **Vouchers:** list/search, CSV export, single and batch creation, edit and delete, lifetime limits, directional speed limits, per-voucher idle timeout, device cap and daily/monthly upload/download quotas with IANA timezone.
- **Live sessions:** authenticated and preauthenticated OpenNDS clients, exact voucher binding where available, start/expiry details and disconnect action for an authenticated client.
- **Voucher audit:** recent event history, full-ledger verification and JSONL export.
- **Provider Pass:** claim history, integrity verification and JSONL export.
- **Payments:** read-only view of payment plans, provider capabilities, provider configuration status, broker configuration status and stored order/refund states.
- **Settings:** brand/theme selection and administrator password change.

The dashboard uses the existing same-origin /admin/* routes and the existing HttpOnly admin cookie. Requests are not sent to a third-party service.

## Live-session API

Two protected routes were added to the Go backend:

- GET /admin/sessions
- POST /admin/sessions/deauthenticate with a JSON mac field.

Both routes are registered behind the existing administrator-network and authentication middleware. The read endpoint executes one ndsctl json query when the view is opened or refreshed; it does not start a polling daemon. A voucher is associated with an OpenNDS client only when exactly one stored device binding matches the session token, MAC address and IP address. Raw session tokens and redeemable voucher codes are never returned to the browser.

The disconnect endpoint validates the MAC address, takes a fresh OpenNDS client snapshot, and only calls ndsctl deauth for a client that is currently authenticated. A preauthenticated, trusted or absent client cannot be disconnected through this action. OpenNDS continues to own BinAuth accounting and quota settlement.

## Payment and source-material boundaries

The Payments view is intentionally read-only. It does not collect merchant credentials, broker site keys, perform merchant activation, initiate payments, reconcile orders or issue refunds. The existing standalone payment-plans.html page is retained in the package for the authorised adult/business operator workflow; provider-pass-history.html is also retained as a standalone compatibility page. Direct Nagad/Rocket adapter capability is not claimed.

The uploaded latest openwrt.sh was inspected but never executed. Its device-approval and guest-zone presentation were treated as design reference only. Its router-wide password, network, firewall and custom manual-transaction implementation was not transplanted. The supplied YouTube description was used as a high-level feature brief; the linked video itself was not independently accessible during this review. The Google Drive reference was not independently accessible from the connected file sources.

## Build and validation

Run from the repository root before a package build:

~~~sh
bash scripts/build-admin-frontend.sh
sh tests/admin-ui-static.sh
~~~

The build script copies the tracked source to openlink-portal/files/admin/{index.html,app.js,app.css}. The Go package Makefile installs only those three current application assets plus the two retained standalone admin pages; the old hashed bundle remains in the repository for historical reference but is not included by the new explicit install rules.

The backend validation workflow runs Node.js syntax checks, route-presence checks, output/source comparison, Go unit/regression tests, Go vet, govulncheck, shell/Lua/JSON checks and the MIPSLE backend smoke build. The dedicated X-WRT 26.10 APK build workflow also runs the frontend build before copying the package source into its SDK.

## Deployment state

All changes are confined to release-candidate/mipsle-20261129. PR #1 remains draft, open and unmerged. No router configuration, firewall, Wi-Fi, package installation, reboot, sysupgrade, merchant credential or payment-provider state was changed. The new UI and Sessions endpoint have source-level CI coverage; they still require the exact r53/r58/r38 APK build, signing/trust verification, offline solver/rollback checks and controlled MIR3 acceptance before any installation.
