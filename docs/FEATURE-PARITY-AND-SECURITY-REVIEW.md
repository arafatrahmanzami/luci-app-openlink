# OpenLink feature-parity and security review

## Current candidate addendum — 2026-12-07

The current candidate is release-candidate source with backend r52, LuCI r58 and meta r37, built and source-validated in [run 47801810891](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47801810891), artifact [16053371362](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47801810891/artifacts/16053371362). The artifact is unsigned; no router installation or runtime certification is implied.

### Current source feature confirmations

- **Management-only HTTPS controls are present in LuCI.** General Settings includes an enable switch, explicit IPv4:port bind, certificate path and private-key path. Inputs validate basic formats; backend startup validates that the bind address is assigned to the trusted LAN interface, the certificate/key files are regular and bounded, the private key grants no group/other permissions, the certificate is currently valid and contains the bind IP as an IP SAN, and TLS 1.2 or newer is required. If HTTPS was requested but configuration/listener startup fails, plaintext administrator routes remain blocked while the separate HTTP FAS/portal remains available. Automated Go tests cover these fail-closed and certificate checks.
- **Certificate provisioning and trust lifecycle remain operational work.** LuCI accepts paths to administrator-supplied PEM files; it does not issue certificates, distribute a trusted CA to client devices or rotate certificates. A certificate whose IP SAN is not trusted by administrator clients will still show a browser trust warning. MIR3 TLS listener, certificate-chain and renewal behavior remain unaccepted.
- **Live administrator client count is source-implemented.** The dashboard queries OpenNDS on demand and counts only authenticated clients; if the OpenNDS query fails it displays an unavailable state rather than guessing from voucher records. No permanent polling daemon is used. Go regression tests cover successful counts and unavailable behavior.
- **Recurring daily/monthly directional voucher quotas** are implemented in source and included in r52/r58/r37 candidate APKs. They remain disabled by default and need controlled hardware validation of rollover, callback recovery, captive re-prompt, concurrency and resource usage.
- Guest firewall reachability, guest/LAN isolation, Free Trial save latency/re-prompt, theme appearance and quota exhaustion behavior still require read-only state or controlled MIR3/browser evidence.

## Historical candidate addendum — 2026-12-04

The comparison sections below document the earlier r19/r23-to-r22/r26/r3 review and are historical. The current code checkpoint is `adba2582484c8b162b6858f7da8c3a53b91d1562`, with backend r31, LuCI r37 and meta r14. Source validation run `47342566136` passed; APK build run `47342566133` is still in progress. No current-head APK artifact or installation approval is confirmed.

### New source changes beyond the earlier review

- Optional portal hostname configuration is available in LuCI and UCI. It is disabled by default; hostname validation rejects .local; DNS record ownership metadata prevents OpenLink from deleting unrelated records. The numeric gateway IP remains the fallback. Enabling a hostname does not change OpenNDS secure level 1 from HTTP to HTTPS.
- Provider Information and Payments now renders an individual Copy control for public values, including provider name/tagline/contact/address/hours/services and manual MFS/payment instructions. Values are HTML escaped. Clipboard API is preferred; an HTTP-compatible textarea fallback is provided. These are display/copy controls only, not payment processing.
- OpenLink administrator routes now use a request-scoped UCI read of portal_ip/netmask and reject direct peers in the guest IPv4 subnet. The handler ignores forwarded headers and fails closed on missing/malformed network information. This is a useful application-layer restriction, not network isolation.
- The FAS/portal listener remains HTTP on port 7891. A separate optional management-only HTTPS listener is implemented but disabled by default and configured manually through UCI; when enabled, HTTP admin routes are blocked while portal/FAS routes remain available. LuCI controls for TLS bind/certificate/key paths are now present in General Settings. Certificate issuance/trust lifecycle and MIR3 runtime behavior remain unverified.
- The current LuCI firewall staging still creates the OpenLink zone with input/output/forward ACCEPT policies and an explicit router rule for TCP/UDP 53, 67, 80, 443, 2050 and 7891. OpenNDS also manages users-to-router access. The current source does not establish that every listed service is reachable by unauthenticated guests; OpenNDS applies its own rules. Actual reachability and the minimum necessary rule set must be established from live fw4/nftables and OpenNDS state before changing policy.
- Source validation run `47342566136` passed for r31/r37/r14, including the configurable per-voucher concurrent-device policy. The X-WRT package build run `47342566133` is still in progress. Earlier r30/r36/r13 APKs are superseded; public CI packages remain unsigned and no router verification/installation is authorized.

- Reusable vouchers now expose a persisted per-voucher concurrent-device limit (1-16 for reusable vouchers, 1 for single-use) in LuCI create/edit/batch flows and the admin API. The production redemption path counts active session-token bindings, not historical device hashes; browser-profile identity is not hardware-secure.
- Voucher audit records use a versioned SHA-256 chain and authenticated verify/export endpoints; partial-write recovery and off-router replication remain open.
- Provider Pass claim/renewal history is append-only and privacy-minimized; payment orders have a provider-neutral foundation but no provider adapter or automated fulfillment.

### Current security release gates

1. Verify OpenNDS v11.2 users_to_router and users_to_router_passthrough on the live device, inspect active fw4/nftables chains, then packet-test guest access to DNS/DHCP/FAS and management services. Do not enable users_to_router_passthrough as a quick fix.
2. Complete management-only HTTPS acceptance: provision an administrator-trusted certificate with the correct LAN IP SAN, protect and rotate the private key, validate the TLS listener and trusted certificate chain on MIR3, and keep the FAS endpoint separate. The LuCI bind/certificate/key fields and fail-closed backend checks already exist; the listener remains optional and disabled by default.
3. Verify guest clients cannot access LuCI, SSH, other router services, or the LAN after OpenNDS authentication and deauthentication.
4. Complete the credential.key off-device backup and router trust/solver/storage gates before package deployment.
5. Measure CPU/RAM/flash and all voucher, Trial/Provider Pass, quota, expiry, re-prompt, reboot and rollback behavior on the MIR3.

The current candidate and outstanding real-device acceptance matrix are tracked in docs/IMPLEMENTATION-STATUS-2026-12-07.md and docs/RELEASE_CHECKLIST.md. The detailed comparison below is retained as historical evidence.

**Comparison baseline:** `main` at `55e34ff0f2193a8b8fb3c88b6217ae50243ce3ec` (backend r19 / LuCI r23)  
**Candidate under review:** `release-candidate/mipsle-20261129` (backend r22 / LuCI r26 / meta r3)  
**Review date:** 2026-12-01  
**Scope:** source and package-recipe comparison only; no router runtime certification.

## 1. LuCI configuration parity

A source comparison of the CBI settings model found that all nine existing tabs are present in both versions:

- Status
- General
- Network
- Free Trial
- Provider Pass
- Provider Info
- Voucher List
- Voucher Management
- Help & Documentation

Every option identifier extracted from the r23 baseline settings model is still present in r26. **Zero existing option identifiers were removed.** Eight options were added:

- Free Trial combined data allowance: `free_trial_data_limit`
- Provider Pass combined data allowance: `provider_pass_data_limit`
- Provider Pass rolling interval: `provider_pass_renewal_interval`, `provider_pass_renewal_unit`
- Provider business display: `provider_tagline`, `provider_address`, `provider_opening_hours`, `provider_services`

All nine tab IDs remain unchanged. The user-visible form's existing voucher controls, global policy/timeouts, network/wireless settings, portal settings, service controls and help section remain in the candidate. Source parity does not prove every control works on the MIR3; those are listed as runtime tests below.

## 2. Portal theme parity

The four existing visual themes are retained:

- `default`
- `modern`
- `corporate`
- `music`

The Bangla Business theme is added as `bangla-business`. It has been added to the backend renderer, LuCI theme synchronization allowlist and backend-start validation allowlist. A regression test covers all five supported themes and rejects invalid names; a shell guard checks both allowlists.

**Music audio clarification:** the prior `files/music.mp3` was a 31-byte text placeholder, not a playable MP3. The visual Music theme remains. The invalid placeholder is not shipped; licensed audio can be added later if supplied. This is removal of a broken placeholder asset, not removal of a working audio feature.

## 3. Authentication and route compatibility

The candidate keeps all route paths registered in the r19 backend source; no route path was removed. The current voucher/portal flow continues to use:

- OpenNDS FAS portal at `/portal`
- voucher authorization staging at `/binauth-stage`
- Free Trial staging at `/trial-stage`
- Provider Pass staging at `/provider-pass-stage`
- OpenNDS deauthentication accounting at `/nds-deauth`
- existing administrator login, logout, password change, settings, voucher and statistics routes under `/admin/*`

Two legacy MAC-based endpoints, `/auth` and `/binauth-check`, remain registered but deliberately return HTTP 410 Gone with `Cache-Control: no-store`. This is an intentional security migration away from the retired browser/MAC authentication path, not an accidental removal of the supported voucher login flow. The new FAS/device-bound OpenNDS flow remains. A regression test verifies both retired endpoints return 410.

OpenNDS 11.2 BinAuth callback processing remains installed at `/opt/voucher/custombinauth.sh`. It retains OpenNDS's default handler and forwards relevant deauthentication/quota events to the backend. The callback reason matcher has a CI regression test.

## 4. Installed package file / legacy source audit

The baseline r19 backend Makefile installed the backend executable, voucher init, OpenNDS custom BinAuth integration, themes, React admin assets, plus legacy root `index.html`, `splash.html` and the placeholder MP3. The candidate keeps the voucher init, active OpenNDS BinAuth integration, theme files and admin assets. The customer root page is now rendered by the Go backend from the selected theme; OpenNDS FAS uses `/portal`.

The following removed source files were not part of the baseline package install recipes or were obsolete NoDogSplash-era artifacts, so their deletion does not remove an installed OpenLink feature:

- Legacy NoDogSplash configuration, splash redirect and old standalone BinAuth script.
- Manual/legacy setup, reconcile-state and polling data daemon scripts not installed by the r19/r23 package Makefiles.
- Old pre-r15 LuCI backup copies and the unshipped Lua rpcd helper source.
- Obsolete NoDogSplash root/splash pages; active OpenNDS FAS and themed root-page rendering remain.

The candidate continues to install the voucher helper, wireless helper and backend migration helper. Its LuCI Makefile continues to install the CBI model, controller, transaction module, status view, QR library, ACL, Ucode rpcd provider and worker, UCI defaults and conffile.

## 5. Improvements and security changes in the candidate

- Voucher/settings/Trial/Provider Pass JSON writes enforce private file mode `0600`.
- Backend log creation now uses `0600` and explicitly hardens the mode of an existing log. A regression test starts with a `0644` log and verifies the result is `0600`.
- Administrator passwords use bcrypt; the stored password is also encrypted using AES-256-GCM with a root-only 32-byte key under `/etc/openlink/credential.key`.
- Admin sessions use random 256-bit tokens; only token hashes are retained in memory. Sessions expire after ten minutes.
- Login/password attempts are rate-limited by direct TCP peer address and bcrypt work is serialized to limit CPU exhaustion.
- Admin cookies use `HttpOnly` and `SameSite=Strict`; the `Secure` attribute is set if TLS is present.
- Legacy authentication endpoints are retired with 410/no-store responses.
- OpenNDS authorization and deauthorization outcomes are parsed and reconciled against the exact client token, IPv4 address and MAC. Ambiguous authorization outcomes retain the prepared quota binding instead of silently removing enforcement.
- ndsctl subprocesses used by Trial/Pass are deadline-bounded.
- nftables quota mapping operations check ownership and avoid overwriting a mapping belonging to another active quota/client.
- CI uses Go 1.27.4, runs `go test`, `go vet` and `govulncheck`, and Dependabot monitors Go modules and GitHub Actions weekly. The CI vulnerability scan for the reviewed source head completed with **“No vulnerabilities found.”** This is a Go dependency/reachable-code scan, not a full product penetration test or a guarantee against unknown vulnerabilities.
- The backend r22 package now installs a sysupgrade `keep.d` rule listing `/data` and `/etc/openlink/credential.key`, so future configuration backups include runtime records and the encryption key. A regression test checks those retention paths.

## 6. Explicit security limitation

The Go service still starts with `http.ListenAndServe(":7891", ...)`; the admin UI and its login/password-change requests are served over HTTP unless a separate trusted HTTPS layer is configured. `HttpOnly` and `SameSite` cookie attributes do not encrypt network traffic. OpenNDS `fas_secure_enabled=1` is not HTTPS for the administrator interface.

Therefore this candidate must **not** be described as providing end-to-end transport encryption for admin access. Before using the admin panel across an untrusted network, an HTTPS termination design and certificate trust must be configured and verified. This is an outstanding security release gate for deployments where the router's network path is not trusted.

## 7. Runtime verification still required

The source/package audit cannot prove runtime behavior. The following still require controlled MIR3 tests after a separately approved package upgrade or on a safe test router:

- Fresh service start/stop/enable/disable and reboot persistence.
- Voucher create/edit/batch/QR/print/delete, single-use/reusable, binding, expiry, reconnect and deauthentication.
- Free Trial save latency, CPU consumption, duration/expiry/re-prompt, rate limits and combined upload/download quota persistence.
- Provider Pass custom intervals, renewals, data limits, quota persistence and reconnect/re-prompt behavior.
- nft quota counter recovery, ownership after IP/MAC changes, exhaustion and deauthentication.
- Repeated LuCI saves, checked rollback, absence of duplicate firewall/nft objects, guest DHCP/DNS/isolation and firewall reload recovery.
- Dashboard live-session count compared with `ndsctl json`.
- All five themes in desktop/mobile/captive-assistant browsers.
- Admin login, forced password change, logout, password rotation and recovery after restart/backup restore.
- CPU/RAM/flash measurements on the 580 MHz MIR3.

Quota exhaustion blocks subsequent traffic but is not proven to cause immediate OpenNDS deauthentication or portal re-prompt. MFS payment fields remain informational/manual; there is no merchant API or signed payment callback verification. Browser Trial identity remains browser-profile based, not hardware-secure.

**Release conclusion:** this review found no removed existing LuCI tabs, option IDs, route paths or four visual themes. It found and fixed the Bangla Business theme allowlist regression. It documents intentional retirement of two legacy authentication endpoints and unshipped NoDogSplash/placeholder assets. Router runtime correctness, the HTTP admin transport limitation, and old-backup credential-key coverage remain separate gates.
