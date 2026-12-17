# Changelog

## 2026-12-17 — LuCI voucher form validation fixes and r95/r75 candidate

- Fixed a local-scope ordering defect in the voucher-update POST handler: shared bounded integer and price validators are now imported before request handlers execute.
- Fixed batch voucher creation so daily/monthly upload/download quotas are parsed, checked for a required timezone, and passed as actual numeric values instead of uninitialized variables.
- Unified recurring-quota form validation across voucher update, single creation and batch creation; added Lua 5.1 unit coverage and static handler-wiring regression checks.
- Bumped LuCI to r95 and the convenience meta-package to r75; backend stays r99. The prior r99/r94/r74 artifact is superseded for this candidate.
- Updated the host signer and router offline forward-solver helper to validate r99/r95/r75 filenames and metadata. Actual signing, router normal-trust verification, solver execution and MIR3 runtime acceptance remain uncompleted.
- Current source, payment-broker and SDK build checks are being rerun for this candidate revision; do not mark this release accepted until all three latest-head workflows and live hardware/provider gates pass.

## 2026-12-16 — r98/r93/r73 X-WRT package build and deployment preparation

- Built and inspected the exact backend r98, LuCI r93 and convenience meta-package r73 with the X-WRT 26.10 ramips/mt7620 SDK. The experimental artifact is #16947804975; all three packages passed APK 3.0.5-r4 and rebuilt APK 3.0.2-r5 metadata/extraction, payload checksums/modes and dependency-floor checks.
- Confirmed backend ELF32 little-endian MIPS, static linking and embedded Go 1.27.4 linux/mipsle soft-float build info.
- Added read-only MIR3 inventory collection for both possible installed APK database locations and public-key directories, including effective key precedence and public-key SHA-256 fingerprints.
- Added a maintainer-host-only APK signing helper that signs copies of the three exact packages and requires normal-trust verification against a current router public-key snapshot. The private signing key is read in place and never copied to the output.
- Added mock success/failure tests for signing helper behavior, private-key non-disclosure and cleanup when trusted verification fails. These mocks do not replace real cryptographic signing.
- Added `scripts/mir3-offline-solver-preflight.sh` for router-side normal-trust signature checks and a read-only forward solver plan using no network, no cache, an empty repositories file and APK simulation. It verifies installed database and world hashes are unchanged. Static shell/safety checks passed in run #49766820362; actual router execution and the separately grounded rollback simulation remain pending.
- Extended the read-only MIR3 audit to inventory already-staged OpenLink APKs from `/tmp` and the resolved `/etc/apk/cache` directory. It records the package path, file size, SHA-256, APK metadata identity hashes and normal-trust verification status without modifying any package file.
- Reconciled the December 7 MIR3 installed baseline (backend r23 / LuCI r28 / meta r4) against the older December 1 r19/r23 rollback pair. The latter is not a matching rollback baseline; exact r23/r28/r4 signed archives still need to be recovered from the PVE/X-WRT archive and matched against the fresh device `world` pins.
- Fixed a stale manual-payment lifecycle test fixture that used a fixed date and therefore expired after its 24-hour TTL in later CI runs. Production payment logic was unchanged.
- Updated generic shell syntax validation to use Bash or POSIX sh based on each script's declared interpreter.
- Source validation/MIPSLE smoke build and payment-broker unit/security checks passed on the updated code checkpoint. The PR remains draft; packages are unsigned and router/provider acceptance remain pending.

## 2026-12-15 — LuCI Music Theme MP3 upload and r90/r71 recipes

- Added a Music Theme audio manager to the LuCI General tab. Administrators can upload, replace or remove the portal's custom MP3 without editing files over SSH.
- The upload streams to a temporary file, accepts one MP3 up to 5 MiB, checks the filename and MPEG/ID3 frame header, sets mode 0644 and atomically replaces `/www/voucher/music.mp3`. Invalid uploads leave an existing track untouched.
- Uploading is separate from UCI Save & Apply and does not restart OpenNDS or the OpenLink backend. Visitors start playback after pressing Connect, subject to browser audio policy.
- No default soundtrack is bundled; the administrator supplies the MP3. Bumped LuCI to r90 (requires backend r97) and the convenience meta-package to r71 (requires LuCI r90/backend r97).

## 2026-12-15 — Next-session per-device rate caps and r97/r89/r70 recipes

- Added optional per-device upload/download maximums to saved Connected Devices records, matched against the MAC reported by OpenNDS.
- Applies the lower of a saved device cap and an inherited nonzero voucher/global/OpenNDS rate on the next voucher, Free Trial or Provider Pass authorization. Zero inherits the baseline. Already-authenticated sessions are not changed or disconnected.
- Optional fields preserve existing values when older API clients omit them during a device-label update; explicitly submitting zero clears that direction.
- Corrupt/unreadable saved device data fails closed for new authorization rather than silently bypassing a saved device policy.
- Added tests for rate precedence, independent directions, quotas remaining unchanged, unknown devices inheriting the baseline, corrupt registry handling and API round-trip.
- Bumped backend to r97, LuCI to r89 (requires backend r97), and convenience meta-package to r70 (requires LuCI r89/backend r97). Source validation and the new X-WRT package build are pending. Existing r96/r88/r69 artifact is historical.

## 2026-12-15 — Rocket Bill Pay credential URL hardening and r96/r88/r69 recipes

- Rejected Rocket Bill Pay GET contract profiles. The previous GET path placed API user/password fields in the URL query, where reverse-proxy and server access logs can retain them.
- Rocket Bill Pay now requires POST with an explicitly configured JSON or form body and the existing Basic/body/custom-header authentication mapping. If the official DBBL guide requires GET or another protocol, add a separately reviewed credential transport before use.
- Replaced the regression test that expected credentials in the query string with a test asserting GET profiles are rejected.
- Bumped backend to r96, LuCI to r88 (requires backend r96), and the convenience meta-package to r69 (requires LuCI r88/backend r96).
- Exact r96/r88/r69 source/MIPSLE validation passed in [PR run #49376401822](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376401822), and broker unit/security checks passed in [PR run #49376400841](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376400841). The current X-WRT r96/r88/r69 build completed in job #151963529889 and uploaded artifact #16803477316; both APK reader inspections and all checksum checks passed. ZIP SHA-256: `a404f3675437c7c28f95ac0b9ac568441f123baa9c0a063bd53090f085946fe0`.

## 2026-12-15 — Manual-payment notification hardening and superseded r95/r87/r68 package set

- Manual bKash/Nagad/Rocket request submission, review, rejection and operator-confirmed approval now write generic local notification events. Customer transaction references, payer phone, client IP and MAC are not copied into notification records.
- Notification persistence failures are logged rather than silently discarded; payment state transitions continue without pretending a notification was stored.
- Added regression coverage for privacy-minimized notification presence across manual-payment submission, review, rejection and confirmed approval.
- Bumped backend to r95, LuCI to r87 (requires backend r95), and the convenience meta-package to r68 (requires LuCI r87/backend r95).
- The complete Go/source, regression, vet, vulnerability, frontend/LuCI and MIPSLE smoke validation passed for the r95/r87/r68 intermediate recipe head in [PR run #49372301726](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49372301726); payment-broker unit/security checks passed in [PR run #49372301330](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49372301330). The X-WRT SDK package build also passed for r95/r87/r68 in [run #49374359343](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49374359343), producing [artifact #16802323245](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49374359343/artifacts/16802323245). Its dual-reader extraction and checksum checks passed. This unsigned bundle is superseded by r96/r88/r69 after the Rocket credential-URL hardening.


## 2026-12-15 — Rocket Bill Pay admin reconciliation and r94/r86/r67 candidate

- Added the administrator-side **Reconcile TrxID** action for Rocket Bill Pay orders still awaiting payment. The action requests the broker's authenticated order status and refreshes the order/voucher view; it does not trust a customer-provided TrxID, SMS or screenshot.
- Kept the shared per-order Rocket status-query throttle across customer submission and administrator reconciliation, and kept customer checkout POSTs same-origin protected.
- Corrected the static admin regression assertion to match the actual `o.provider` renderer predicate and added checks for the admin status handler and broker reconciliation call.
- Bumped backend to r94, LuCI to r86 and the convenience meta-package to r67, with dependency floors aligned to those revisions.
- Exact-source validation and MIPSLE smoke checks passed in [push run #49361004353](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361004353) and [PR run #49361022326](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361022326); broker unit/security checks passed in [PR run #49361022338](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361022338). The full X-WRT 26.10 `ramips/mt7620` r94/r86/r67 package build and dual-reader APK inspection passed in [run #49361004353](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361004353); the three unsigned experimental APKs are in [artifact #16795169987](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361004353/artifacts/16795169987), uploaded digest `6a03714ca73f0063a26324ad38161384c1ca1aaa32f8e779b6fbf8b7c49f407d`.
- Rocket Bill Pay remains unverified against DBBL: its bank-issued wire profile and genuine merchant sandbox acceptance are still required. No live credentials or transactions have been configured. Public CI APKs remain unsigned and are not installation-approved.

## 2026-12-14 — PortPos v2 and aamarPay hosted adapters, six-provider regression coverage and r90/r82/r63

- Added PortPos v2 hosted-invoice support with per-environment encrypted app key/secret, timestamped Bearer authentication, authenticated invoice lookup, stored OpenLink reference/BDT amount/currency matching, gateway-approval validation and an IPN handler that only triggers a fresh server-side invoice read.
- Added aamarPay JSON hosted checkout and Search Transaction API verification with separately encrypted sandbox/live store ID/signature key, exact merchant transaction ID, store ID, BDT amount/currency and documented status-code mapping (0 pending, 2 successful, 3 expired and 7 failed). Its setup probe checks API reachability only; live activation still requires a provider-verified sandbox order.
- Added adapter tests for checkout creation, exact order and amount binding, provider status handling, read-only credential probes, and manual refund boundaries. Added credential-isolation/fingerprint and plan-provider regression tests.
- PortPos refund initiation is documented by the provider, but OpenLink keeps it manual because the published invoice-read response does not provide a sufficiently clear final refund amount/status contract. aamarPay refunds also remain manual.
- Bumped backend to r90, LuCI to r82 and meta-package to r63; LuCI and meta dependency floors now match those revisions.
- Merchant credentials and genuine sandbox/production transactions have not been configured. Provider channels remain merchant-account-dependent; direct Nagad/Rocket APIs remain unimplemented pending their own provider-issued contracts.

## 2026-12-14 — shurjoPay regression tests, nftables dependency audit and r89/r81/r62

- Added dedicated shurjoPay broker tests for token acquisition, hosted checkout fields, bearer-authenticated server verification, provider/OpenLink order binding, BDT amount checks, full payable/received equality and manual-refund boundaries.
- Audited OpenLink nftables commands: all quota operations use the `inet openlink_quota` table and no bridge-family rules are installed. Removed the unused direct `kmod-nft-bridge` dependency; the SDK workflow now asserts that the backend APK does not pull this module.
- Bumped backend to r89, LuCI to r81 and meta-package to r62; dependency floors require backend r89 and LuCI r81.
- Broker unit/security and source/MIPSLE validation passed after the shurjoPay test addition. The r89/r81/r62 SDK package build is pending.
- PayStation and shurjoPay wallet/card availability is merchant-account-dependent. No merchant credentials or live transactions were configured; direct Nagad/Rocket APIs, Bangla QR automation and Google/Apple Pay remain subject to provider/acquirer/PSP contracts and eligibility.

## 2026-12-14 — PayStation hosted aggregator, broker verification and r88/r80/r61

- Added the PayStation merchant-configuration form in LuCI with separately stored sandbox/live merchant ID and password, provider status display, provider selection for plans and whole-BDT plan validation.
- Added PayStation broker coverage for hosted session creation, official-host checkout URL allowlisting, amount and order binding, merchant-ID status requests, pending/failed states, unsupported channels and untrusted IPN notifications. An IPN body is only a lookup hint; the broker fetches authoritative transaction status before changing an order.
- Added a broker-side whole-BDT amount check so clients cannot bypass the PayStation currency-unit constraint.
- Documented the PayStation merchant password limitation: the status endpoint probe checks reachability; the password is exercised at hosted session initiation. Live mode still requires an actual sandbox payment verified against the exact credential version.
- PayStation's public status response exposes a generic refund state but no documented refund-initiation endpoint or confirmed refund amount. Refund initiation and confirmation remain merchant-portal/manual; no automatic voucher revocation is triggered from an ambiguous status.
- PayStation aggregator methods (bKash, Nagad, Rocket, Upay and cards) are distinct from direct wallet adapters. Direct Nagad and direct DBBL/Rocket still require provider-issued merchant contracts.
- Bumped backend to r88, LuCI to r80 and convenience meta-package to r61; dependency floors now require backend r88 and LuCI r80. No merchant credentials, real transactions, router operations or package installs were performed.

## 2026-12-13 — SSLCOMMERZ channel-filter reset and package r87/r79/r60

- Fixed clearing the hosted-channel multi-select so the UI sends the broker's explicit `default` reset sentinel; an empty value previously meant “leave the old filter unchanged.”
- Extended the admin frontend regression gate to assert multi-select handling and the explicit reset sentinel.
- Bumped LuCI to r79 and the convenience meta-package to r60; the backend remains r87. Meta dependency floors now require LuCI r79 and backend r87.
- These package revisions do not change payment acceptance status: real merchant sandbox checkout, settlement/reversal testing and authorized broker provisioning remain outstanding.

## 2026-12-13 — SSLCOMMERZ hosted channel filtering and r87

- Added allowlisted SSLCOMMERZ `multi_card_name` selection for mobile-banking/MFS, internet-banking, card groups and selected named channels. Sandbox and live filters are stored independently in the encrypted merchant credential record.
- The filter is part of credential-version fingerprints and immutable order routing. A changed sandbox selector invalidates prior sandbox acceptance, and live activation requires the selected filter to match the provider-verified sandbox filter.
- Added regression coverage for allowlist validation, cross-provider rejection, credential-version restoration, live/sandbox filter matching and outbound hosted-session parameters.
- Backend package release advances to r87; LuCI and meta-package backend minimum dependencies advance to r87. Real merchant availability and sandbox settlement tests remain open; no router package was installed.

## 2026-12-13 — Telegram remote-administration hardening and r86 package checkpoint

- Corrected LuCI and convenience-package minimum backend dependencies to require `openlink-portal >=1.0-r86`; the LuCI floor remains r78.
- Telegram voucher creation replies now return the voucher ID without echoing the voucher code. Final success, rejection and cancellation audit-write failures are surfaced instead of being silently ignored.
- Added regression tests for voucher-code non-disclosure and audit failure reporting. Documented that same-account Telegram confirmation is an execution confirmation, not an independent authentication factor.
- Backend package release advances to r86 for these source changes. The exact-head source, MIPSLE smoke and X-WRT dual-reader APK inspection must pass before the r86/r78/r59 bundle is considered validated. No package installation or MIR3 change is authorized by this source update.

## 2026-12-13 — identity verification, payment review, and r79 backend package checkpoint

- Added default-off Risk-based Hybrid identity factors: hosted Twilio Verify SMS OTP, Google OIDC, Meta/Facebook Login, guest-consented bounded DHCP signal collection and coarse consent-based browser environment signals. Provider proofs are bound to the active OpenNDS FAS session, client IP and OpenNDS-observed MAC. Weak DHCP/browser signals remain review evidence only and cannot authenticate, grant/deny access or merge identities.
- Added the administrator Identity Review queue, manual inspection/dismissal workflow, pending-count indicator and popup. Uncertain/conflicting identity outcomes are not silently resolved.
- Fixed a duplicate HTML ID in the guest privacy panel: weak-signal collection now uses one universal withdrawal button and one event handler. Added a regression test for unique DOM ID and handler lookup. Backend package release advanced from r78 to r79.
- Added reversible, explicit helpers for the optional DHCP observation hook and OAuth FQDN walled-garden entries; neither is activated by package installation. Google/Meta login fails closed if dnsmasq nftset and the OpenNDS walled garden are not ready.
- Refreshed the payment roadmap: SSLCOMMERZ hosted checkout and direct bKash source adapters have mocked tests but no genuine merchant sandbox acceptance. Direct Nagad/Rocket remain blocked on provider-issued merchant contracts. Bangla QR automatic fulfillment requires an acquiring institution's merchant API/transaction confirmation contract. Manual payment approval remains operator-verified.
- Corrected the release documentation after independently verifying the prior r78/r78/r59 X-WRT APK artifact. Package workflow #2210 built and inspected all three packages with APK 3.0.5-r4 and APK 3.0.2-r5 readers. Artifact #16644237407 was downloaded; the outer ZIP, inner tar.gz and top-level SHA256SUMS manifest passed independent checks. The r78 package is a historical baseline only; current backend r79 requires a fresh package build. CI packages are unsigned and not approved for installation.
- Source validation passed on the renderer-fix checkpoint in run #2226; exact-head source validation including the duplicate-ID regression test and r79 Makefile was running in #2228 at the last check. Hosted broker checks passed in #787. The previously built r78/r78/r59 artifact is superseded for the backend; a new r79/r78/r59 package build must pass before a current package bundle can be claimed.
- No router, package, UCI, firewall, network, wireless, OpenNDS, service, feed, reboot or sysupgrade operation was performed. Preserve all existing MIR3 backups and rollback archives; signing, normal-trust solver, kernel-module compatibility, resource measurements, merchant sandbox and hardware acceptance remain open.

## 2026-12-07 — recurring directional voucher quotas and recovery hardening

- Added separate per-voucher daily upload/download and monthly upload/download limits with an explicit IANA timezone. LuCI exposes the fields on single creation, batch creation and voucher editing; zero remains disabled/unlimited.
- Added a durable mode-0600 ledger at /data/voucher_period_quotas.json, schema v2, with an atomic fail-closed migration path for pre-release v1 reservations.
- Added independent per-direction/per-period session reservations, OpenNDS 11.2 KiB quota conversion, BinAuth byte-counter settlement, idempotent callbacks, one-shot local-calendar boundary deauthentication and conservative restart recovery.
- Confirmed OpenNDS 11.2 counter mapping: bytes_outgoing is upload; bytes_incoming is download. Direct ndsctl custom data is raw; FAS base64 custom data is also accepted.
- Recovery now checks the exact token first, and when OpenNDS returns an empty list, validates the entire ndsctl JSON client list—including count, client IP/MAC, token and all four OpenNDS client states—before declaring the session absent and charging the outstanding reservation conservatively. An incomplete or ambiguous list remains fail-closed.
- Added regression coverage for mixed daily/monthly directions, concurrent sessions, duplicate settlement, lost callbacks, schema migration, absent-token confirmation and known unrelated OpenNDS states.
- Full-client-list absence confirmation is now shared by both recurring-ledger and lifetime nftables startup recovery. A verified absent token is conservatively settled and finalized without retrying an expected-to-fail deauth command; ambiguous results remain fail-closed. Source regression coverage passed in run 47799506837.
- Startup ordering was corrected so v1-to-v2 recurring-ledger migration and recurring session recovery complete before the lifetime nftables reconciler can finalize absent sessions. This prevents legacy reservations from being cleared before their allowance is conservatively settled.
- Candidate package revisions advance to backend r52, LuCI r58 and meta r37. The r51/r57/r36 build predates this startup-order correction and is intermediate only.
- Candidate package revisions advance to backend r51, LuCI r57 and meta r36. The in-progress r50/r56/r35 build is an intermediate artifact and must not be treated as the latest source build.
- Source validation and X-WRT package build passed in run 47801810891; artifact 16053371362 contains backend r52, LuCI r58 and meta r37. Public CI signing is disabled, so signatures, offline solver checks and MIR3 acceptance remain release gates. The live router remains untouched.

## 2026-12-07 — recurring directional voucher quotas and recovery hardening

- Added separate per-voucher daily upload/download and monthly upload/download limits with an explicit IANA timezone. LuCI exposes the fields on single creation, batch creation and voucher editing; zero remains disabled/unlimited.
- Added a durable mode-0600 ledger at /data/voucher_period_quotas.json, schema v2, with an atomic fail-closed migration path for pre-release v1 reservations.
- Added independent per-direction/per-period session reservations, OpenNDS 11.2 KiB quota conversion, BinAuth byte-counter settlement, idempotent callbacks, one-shot local-calendar boundary deauthentication and conservative restart recovery.
- Confirmed OpenNDS 11.2 counter mapping: bytes_outgoing is upload; bytes_incoming is download. Direct ndsctl custom data is raw; FAS base64 custom data is also accepted.
- Recovery now checks the exact token first, and when OpenNDS returns {}, validates the entire ndsctl json client list—including count, client IP/MAC, token and all four OpenNDS client states—before declaring the session absent and charging the outstanding reservation conservatively. An incomplete or ambiguous list remains fail-closed.
- Added regression coverage for mixed daily/monthly directions, concurrent sessions, duplicate settlement, lost callbacks, schema migration, absent-token confirmation and known unrelated OpenNDS states.
- Full-client-list absence confirmation is now shared by both recurring-ledger and lifetime nftables startup recovery. A verified absent token is conservatively settled and finalized without retrying an expected-to-fail deauth command; ambiguous results remain fail-closed. Source regression coverage passed in run 47799506837.
- Startup ordering was corrected so v1-to-v2 recurring-ledger migration and recurring session recovery complete before the lifetime nftables reconciler can finalize absent sessions. This prevents legacy reservations from being cleared before their allowance is conservatively settled.
- Candidate package revisions advance to backend r52, LuCI r58 and meta r37. The r51/r57/r36 build predates this startup-order correction and is intermediate only.
- Candidate package revisions advance to backend r51, LuCI r57 and meta r36. The in-progress r50/r56/r35 build is an intermediate artifact and must not be treated as the latest source build.
- Source validation and X-WRT package build passed in run 47801810891; artifact 16053371362 contains backend r52, LuCI r58 and meta r37. Public CI signing is disabled, so signatures, offline solver checks and MIR3 acceptance remain release gates. The live router remains untouched.

## 2026-12-07 — per-client idle timeout and current MIR3 package candidate

- OpenLink source adds per-voucher authenticated idle-timeout policy, defaulting to 0/inherit, through voucher persistence, admin API, single/batch LuCI management, payment-plan voucher snapshots, audit snapshots, and regression tests.
- The authorization path passes the optional ninth `ndsctl auth` argument supported by openNDS 12.0.0beta. Upstream openNDS issue #778 was closed as implemented in commit `b70fdc9`. The live MIR3 remains on openNDS 11.2.0-r1, which does not enforce the new argument; no OpenNDS upgrade is included.
- Corrected package dependency floors: backend `openlink-portal 1.0-r49`, LuCI `luci-app-openlink 1.0-r55` requiring backend r49, and meta-package `luci-app-openlink-captive-portal 1.0-r34` requiring LuCI r55/backend r49.
- X-WRT 26.10 `ramips/mt7620` package run [47760716497](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47760716497) built all three APKs; package metadata, dependency floors, APK 3.0.5-r4 and 3.0.2-r5 extraction, payload manifests, MIPSLE ELF and bounds checks passed. Artifact is unsigned experimental output.
- Build-report refresh on head `ef128580...` updates the supplied MIR3 inventory and records signing/solver/resource gates. X-WRT package run [47765133683](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47765133683) passed source validation and every package-build step; refreshed artifact `16037360516` outer ZIP SHA-256 `f8063e872454b3c7058cedb45e35598f417f538ba5689ce6a5d6b26d879bf845`, inner tar.gz SHA-256 `e90cab939a027d5520a5bebcb198ad38c1fa0581d3cf0908578a0d92a315dc08`. Its complete internal manifest and all three package payload hash manifests passed independent verification.
- Added a current December 7 implementation status, refreshed README/release checklist/compatibility/recovery/known-issue documentation, and aligned daily/monthly quota architecture with openNDS issue #779 maintainer guidance. Native recurring quota accounting is not planned upstream; OpenLink ledger + OpenNDS per-session quotas is the recommended design. It is not implemented.
- SSLCOMMERZ and direct bKash adapters exist in candidate source with mocked tests; no genuine merchant sandbox transaction or broker deployment is accepted. Direct Nagad/Rocket adapters remain blocked on official merchant contracts.
- No router configuration, package, firewall, network, service, reboot or sysupgrade operation was performed. Keep PR #1 draft/open/unmerged and `main` unchanged. Preserve backups and rollback archives.

## Historical changelog entries

## 2026-12-04 — business-class foundations (experimental; acceptance pending)

- Backend package revision r30 adds an optional, disabled-by-default separate HTTPS management listener; HTTP captive portal and OpenNDS FAS remain on port 7891, and plaintext /admin/ is blocked when HTTPS management is enabled.
- Voucher audit records now carry schema version, event ID, previous-record hash and SHA-256 hash; authenticated verify and JSONL export endpoints were added. Legacy audit records remain readable as an unverified prefix.
- Provider Pass claims now persist a claim sequence and append privacy-minimized claim/renewal history records.
- Added a provider-neutral BDT payment-order foundation with idempotency, strict amount/currency validation, provider-event replay protection, and verified/failed/refunded/reversed state transitions. Provider callbacks reject plaintext HTTP. No provider adapter, merchant credential, public webhook listener, or automatic voucher fulfillment is enabled yet.
- Reusable voucher concurrent-device accounting now counts active session bindings so a deauthenticated session can release its slot while retaining historical device records.
- LuCI package revision r36 raises its backend dependency floor to r30; convenience package revision r13 raises its floors to LuCI r36/backend r30.
- These changes are still experimental. The last source-validation run before the latest formatting fixes failed only the gofmt gate; a fresh validation and package build for the current branch head are required. Daily/monthly quota enforcement, per-voucher idle-timeout and configurable concurrency policies, provider-specific integration and automatic fulfillment, audit replication/retention, and MIR3 runtime acceptance remain open.
- No router changes were made. Keep PR #1 open/draft/unmerged and keep main untouched.

## 2026-12-03 — current experimental release candidate

- Candidate package set: backend openlink-portal 1.0-r25, LuCI luci-app-openlink 1.0-r29, convenience meta-package luci-app-openlink-captive-portal 1.0-r6.
- Source validation workflow run #656 passed, including Go format/tests/vet/govulncheck, shell syntax, OpenNDS BinAuth checks, theme allowlists, sysupgrade keep-file checks, Lua 5.1 syntax, LuCI transaction tests, JSON validation and a MIPSLE soft-float smoke compile.
- Focused X-WRT 26.10 ramips/mt7620 package workflow run #159 passed all three APK package builds and the artifact inspection/collection stage.
- Independent download audit verified the GitHub artifact ZIP digest, ZIP integrity, inner tar integrity and every entry in the inner SHA256SUMS manifest. The three unsigned APK hashes are recorded in docs/STATUS-2026-12-03.md.
- Candidate adds optional local portal hostname configuration (off by default), per-field Provider Information copy controls, and guest-subnet filtering for OpenLink administrator routes.
- Administrator transport remains HTTP on the shared port 7891; guest-subnet filtering is not encryption. The broad guest-zone firewall policy still requires runtime reachability testing and a least-privilege design.
- The r25/r29/r6 CI APKs are unsigned. Earlier signed r23/r28/r4 package copies are superseded and must not be reused.
- No package has been installed on the MIR3. Private credential-key backup, fresh read-only router inventory, PVE signing of this exact package set, router trusted-key verification, forward/reverse solver plans, storage checks and the complete runtime acceptance matrix remain outstanding.

## Historical candidate notes (r22/r26/r3 and earlier)

## Historical notes — superseded candidate snapshot

- Current release candidate package revisions are backend `openlink-portal 1.0-r22`, LuCI `luci-app-openlink 1.0-r26`, and meta-package `luci-app-openlink-captive-portal 1.0-r3`. The prior r21/r25 candidate package files are superseded and must not be installed.
- Fixed a Bangla Business theme allowlist regression in both LuCI theme synchronization and backend service-start validation; regression tests cover all five themes and invalid names.
- Restricted `/tmp/voucher.log` to mode `0600`, including when an existing log has broader permissions; a regression test verifies hardening.
- Added an OpenWrt/X-WRT sysupgrade keep rule for `/data` and `/etc/openlink/credential.key`, preserving runtime records and the key needed to decrypt the administrator credential in future sysupgrade backups. The existing November 30 backup still requires a direct archive-member check for the key.
- Updated CI to Go 1.27.4, added `govulncheck` (the reviewed source head reported “No vulnerabilities found”), and enabled weekly Dependabot checks for Go modules and GitHub Actions.
- Added a source-based feature-parity review: all nine LuCI tabs, all pre-existing setting identifiers, all registered route paths, and the four original themes remain; Bangla Business is added. Two legacy MAC authentication endpoints intentionally return HTTP 410/no-store.
- Admin UI transport remains HTTP on port 7891 unless an external trusted HTTPS layer is configured. Do not claim end-to-end transport encryption; see the feature-parity/security review.

- Added configurable Provider Contact Pass renewal intervals (minutes, hours, days, weeks, months, years), while preserving legacy once/daily/monthly/yearly policies. The feature has unit/regression coverage and passed candidate CI.
- Added optional combined upload+download data allowances in decimal MB for Free Trial and Provider Contact Pass. Each limited claim uses one identity/renewal-cycle nftables quota counter; no traffic-accounting polling daemon is introduced.
- Added quota/session lifecycle handling: map the verified OpenNDS client before authorization, persist the kernel counter on deauthentication, preserve counters on renewal/restart, and fail closed when an active quota counter has disappeared.
- Added bounded 3-second ndsctl command execution for Trial and Provider Pass handlers.
- Corrected the admin dashboard live-client statistic to query OpenNDS once per authenticated dashboard request, count actual `Authenticated` clients (including Trial and Provider Pass sessions), and display unavailable rather than a fabricated count on query failure; regression tests cover parsing and API behavior.
- Candidate package revisions are now backend 1.0-r21, LuCI 1.0-r25, and convenience meta-package 1.0-r3. Source CI passes for the current candidate; the r21/r25/r3 APK rebuild and APK 3.0.2-r5 compatibility-reader check are pending. Earlier experimental APKs contain superseded revisions. No candidate packages are approved for installation on the reported r33269 firmware.
- Data quota exhaustion drops further client traffic at nftables. It does not guarantee immediate OpenNDS deauthentication or an instant portal re-prompt.
- Voucher database writes now force private `0600` permissions, including when an existing file was more permissive; a regression test covers that path.
- Package metadata now declares project URLs, license identifiers and maintainer fields; the convenience meta-package sets `PKGARCH:=all` after the package framework include so the setting is retained.
- Added a Bangla Business customer portal theme with editable business name, tagline, address, opening hours, and HTML-escaped service list; the existing voucher, trial, and provider-pass FAS flows are retained.

- Expanded repository documentation and added explicit runtime issue triage and release acceptance gates.
- Expanded GitHub Actions validation to include shell syntax checks, JSON validation, and a MIPSLE Go backend cross-compile smoke artifact.
- The CI smoke artifact is not an OpenWrt package. No APK/IPK package release or stable GitHub Release is claimed by this section.
- Removed superseded, uninstalled NoDogSplash-era assets, temporary LuCI source backups, the unused polling data daemon, and obsolete duplicate helpers from the release-candidate tree; the original backup branch is unchanged.
- The invalid placeholder MP3 was removed. The package Makefile now installs an audio file only when a real optional asset is supplied.
- The source manifest is explicitly marked as a historical snapshot; it is not misrepresented as the candidate-tree checksum manifest.
- No runtime bug fix is claimed for Free Trial expiry/CPU behavior or duplicate firewall entries.


## Verified source baseline — backend 1.0-r19 / LuCI 1.0-r23

This publication captures the current package source revisions previously built and installed on the maintainer's X-WRT Xiaomi Mi Router 3 (`ramips/mt7620`, `mipsel_24kc`) environment.

### Backend r19

- OpenNDS 11.2.0 FAS/client integration and custom BinAuth/deauthentication integration.
- Voucher persistence, authentication, update/delete safety and session handling.
- nftables-backed per-voucher data quota implementation.
- OpenNDS upload/download rate handling, including voucher-specific overrides.
- Optional Free Internet Trial and Provider Pass claim/authorization paths.
- Admin password hashing, session protection, login-failure guard and credential recovery/migration.
- Theme reload via the backend runtime reload signal, avoiding an unnecessary backend or OpenNDS restart.

### LuCI r23

- Native LuCI configuration and management interface.
- Transactional validation/apply/confirmation/rollback handling for managed router settings.
- Ucode/rpcd worker and ACL-based management integration.
- Voucher management helpers, local QR generation and integrated portal status view.

### Meta-package r1

- Optional convenience package depending on the backend, LuCI application and OpenNDS.

## Multi-architecture work

Multi-architecture packaging, SDK matrix and per-target package installation validation are tracked separately. The r19 backend Makefile in this verified baseline is MIPSLE-specific. Do not infer support for other architectures from generic static binary bundles.
