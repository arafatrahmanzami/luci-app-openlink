# RoseNet upstream review and OpenLink adoption decisions — 2026-12-11

## Scope and reviewed revisions

Read-only comparison performed against:

- RoseNet v3.4 tag: `04321fd615c582d5c7d65f1304ae7f4cc54b19b3` (2026-06-23).
- RoseNet v5.0 release tag: `9b2facad768b978d107f32a59cca3e528821bd52` (published 2026-12-08).
- RoseNet current `main` at review time: `36b39f8285cadc53456a9292776025b8b1c6c7f5` (frontend redesign, 2026-12-08).
- OpenLink candidate: `release-candidate/mipsle-20261129`, expected base head `834077e45a411682e5509207d24aba861ab35d48`.

This review is an upstream feature/security comparison. No RoseNet code or assets have been copied into OpenLink by this change.

## Upstream changes

1. **Admin UI (v3.4):** React 18 + Vite + Tailwind replaced the previous vanilla admin page. Source is in `frontend-admin/`; generated static output is written to `frontend/admin/`. The release workflow builds the frontend separately and shares the output with release builds.
2. **Admin views (v3.5–v5.0):** Reports, logs, sessions, zones, dashboard, voucher and settings views are present in the React application. The latest commit changes the visual system and component styling.
3. **Backend (v5.0):** RoseNet removes its legacy Go server and moves voucher/admin functions to native OpenWrt `ucode`, OpenNDS ThemeSpec Mode 3, custom BinAuth, and a separate `uhttpd` instance.
4. **Session recovery:** older RoseNet history added a retry-based `ndsctl auth` recovery routine for its previous backend. This is not a safe drop-in recovery strategy for OpenLink.
5. **Installer:** RoseNet's installer removes its legacy service/binary, configures its own ThemeSpec and FAS settings, and rewrites OpenNDS configuration. It is a standalone installation script, not a reusable package-upgrade procedure for OpenLink.

## OpenLink parity and gaps verified at candidate head

| Area | OpenLink at review time | Decision |
|---|---|---|
| Revenue and sales summaries | `/admin/stats` already returns revenue totals, six-month sales, voucher status, plan summaries and /24 subnet counts. | Do not duplicate RoseNet's basic reports. Correct financial semantics separately. |
| Live online count | Stats query OpenNDS on demand, distinguish unavailable from zero, and do not substitute voucher records. | Keep this behavior. |
| Sessions view | The current bundled React Sessions view loads voucher records and derives activity from voucher timestamps/duration. It is not a live per-session OpenNDS view. | A real live-session view is a valid follow-up, but requires a tracked frontend source project and a tested session API/UI change. |
| User activity/history | OpenLink already has durable voucher audit APIs, chain verification/export, and Provider Pass history APIs. | Build a dedicated audit UI using those APIs rather than replacing them with a voucher-history table. |
| Payments | OpenLink has payment plans, provider configuration, broker orders, reconciliation and refund routes absent from RoseNet's dashboard. | Preserve these workflows; future financial reporting must derive collected revenue from provider-verified broker orders, not voucher face value alone. |
| Captive portal | OpenLink uses its current secure FAS flow, device/session binding and OpenNDS 11.2 integration. RoseNet v5 uses ThemeSpec Mode 3. | Do not switch modes or transplant RoseNet's portal scripts. |
| Backend runtime | OpenLink has Go logic for device binding, recurring quota accounting/recovery, nftables enforcement, trials/provider pass, audit and payments. | Do not replace the Go backend with RoseNet's smaller ucode backend in the release candidate. Any ucode work must be a separate, measured feature-parity prototype. |

## Important compatibility and security boundaries

- RoseNet's installer is **not to be run on an OpenLink router**. It removes the old voucher service and binary, migrates its own FAS key, removes NoDogSplash when found, rewrites `/etc/config/opennds`, selects ThemeSpec Mode 3, and configures a separate `uhttpd` listener on port 7891.
- OpenLink already uses port 7891 for its local backend/FAS endpoints. Reusing RoseNet's listener and routes would conflict.
- RoseNet's standalone README documents a default admin password. Its ucode source also has a weak fallback path if secure random/hash support is unavailable. Neither its default credential model nor fallback behavior should be copied into OpenLink.
- OpenLink's existing BinAuth wrapper deliberately preserves OpenNDS's default `binauth_log.sh` processing and defers deauthentication accounting to avoid lock re-entry. Keep this path; do not replace it with the older RoseNet retry loop.
- RoseNet v5 source is GPL-3.0. Any later source reuse must retain applicable copyright/license notices and be reviewed file-by-file.

## Frontend source/build finding

OpenLink's candidate contains generated admin assets under `openlink-portal/files/admin/`, but the reviewed tree does not contain the corresponding React/Vite source project or source maps. The HTML references hashed generated JS/CSS assets.

Consequently, a reproducible `npm ci && npm run build` workflow cannot yet be truthfully added for the current OpenLink UI. A new source project must first be reconstructed/recovered and checked against the current bundle's complete behavior, including payments, refunds, audit history, Provider Pass, voucher editing, security settings, and quota controls. Replacing the current bundle with RoseNet's smaller UI would silently remove OpenLink functionality.

## Adopt / defer / reject

### Adopt as design and workflow requirements

- Keep frontend source tracked separately from generated distribution assets.
- Build the frontend once in CI, then pass the exact artifact to package/release jobs.
- Pin Node and package-manager versions; commit one lockfile; use frozen/clean installs.
- Ensure the output path, relative asset URLs, cache behavior, package install paths and hashed asset references are verified before release.
- Consider RoseNet's updated visual design only after the complete OpenLink UI has source parity and screenshots/regression coverage.

### Defer pending implementation evidence

- Reconstruct/recover and track the current OpenLink React source.
- Add a true OpenNDS live-session table using a request-scoped client snapshot and explicit unavailable/error states.
- Add provider-verified payment/reconciliation/refund reporting distinct from voucher face value.
- Evaluate optional static compression only after measuring actual flash and serving behavior.

### Reject for the current candidate

- Replacing the Go backend with RoseNet's ucode backend.
- Changing OpenLink from its current secure FAS architecture to ThemeSpec Mode 3.
- Copying RoseNet's installer, OpenNDS UCI configuration, default admin credentials, or legacy reauthentication loop.
- Replacing the current admin bundle with RoseNet's UI before feature parity is demonstrated.

## Validation and change record

This review document is documentation-only. It does not modify runtime code, package Makefiles, admin assets, payment integrations, OpenNDS configuration, or router state.

The candidate's existing CI should be used to check the resulting branch commit. A successful documentation-only CI run does not establish UI feature parity, package readiness, or MIR3 runtime acceptance.
