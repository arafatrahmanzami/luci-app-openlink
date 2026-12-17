# OpenLink implementation status — 2026-12-07

> **Authoritative update for the current release-candidate work.** This section supersedes older package, payment and readiness statements below. Historical sections are retained for traceability.

## Latest code and CI checkpoint

- Candidate branch: `release-candidate/mipsle-20261129`; PR #1 remains draft/open/unmerged and targets `main`.
- `main` remains `55e34ff0f2193a8b8fb3c88b6217ae50243ce3ec`. No main-branch or live-router changes were made.
- Source-validation run [47830866521](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47830866521) passed on candidate source/package-metadata checkpoint `b584963b56a194502b8c43063dca0cc4d0aec7fd`: Go formatting/tests/vet/govulncheck, shell and Lua checks, BinAuth/theme/sysupgrade tests, LuCI transaction tests, JSON validation and MIPSLE backend smoke build. Its optional X-WRT SDK package-build job was skipped; the package builder is separately manual-dispatch only.
- Payment-broker run [47830877851](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47830877851) passed on the same candidate head: race-enabled Go tests, vet and Linux binary build/check, including sandbox proof success/rejection and legacy live-provider fail-closed migration tests.
- Added a fail-closed sandbox acceptance gate: an authenticated broker request can record acceptance only when the store contains a provider-verified sandbox order tied to the exact provider and keyed sandbox-credential version. The handler rechecks that exact order before enabling live mode. A client-supplied checkbox or proof-order field cannot create evidence.
- Legacy checkbox-only live provider records are loaded with acceptance invalidated and live checkout disabled. Their encrypted credentials and credential history are retained. Tests cover rejection without proof, successful proof binding, provider/credential isolation, and this legacy migration.
- The acceptance proof confirms one provider-verified sandbox order; it does not establish merchant approval, legal eligibility, refund/reversal acceptance, settlement readiness or a production transaction.

## Current package source and build state

- The previous verified artifact is backend r52 / LuCI r58 / meta r37 from [package run 47801810891](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47801810891), artifact [16053371362](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47801810891/artifacts/16053371362). It remains unsigned experimental output.
- The current branch includes a payment-admin page wording correction. Package source revisions have now been advanced to backend r53 and meta r38; LuCI remains r58. Meta now requires backend >=r53. **A new X-WRT SDK build and static inspection for r53/r58/r38 are still pending.** Do not use the older r52/r58/r37 artifact as a build of the current branch.
- Public CI does not sign release APKs. Exact signed-file verification against the MIR3 trusted key, offline forward/rollback solver tests, disk/RAM measurements and device acceptance remain incomplete.

## Payment production status

- Source adapters exist for SSLCOMMERZ hosted checkout and direct bKash v1.2.0-beta Tokenized Checkout without-agreement (mode 0011). CI tests are mocked; no genuine merchant sandbox checkout has been performed.
- Nagad and Rocket can appear only conditionally through SSLCOMMERZ hosted checkout when that exact merchant account has those channels enabled. Channel attribution is retained from the provider's validated response; this does not prove account eligibility or channel availability.
- Direct Nagad and Rocket adapters are not implemented. Do not create guessed endpoints or cryptography without official merchant-issued technical contracts, sandbox access and callback/status/refund specifications.
- Production payment enablement still requires account-specific merchant approval and written eligibility confirmation, actual authorized sandbox acceptance (including relevant refund/reversal and settlement checks), and a production verification run. Merchant onboarding, KYC, contracts and credentials must be handled by an authorized adult/business representative. Never place provider secrets in GitHub, chat, the router or CI.
- The broker is not yet deployed with merchant credentials. **No production-approved payment system exists yet.**

## MIR3 installation status

- No candidate package was transferred to or installed on the live MIR3; no router configuration, firewall, network, service, feed or firmware operation was performed.
- The prior r52/r58/r37 artifact is unsigned and predates the current payment-page wording. The current r53/r58/r38 APKs have not yet been built.
- Signing with the firmware-trusted private key, exact router trusted-key verification, current installed APK DB/world capture, offline normal-trust forward/rollback solver simulation, transaction-space/RSS/CPU measurements, architecture/feed provenance reconciliation and controlled MIR3 acceptance are all outstanding.
- The reported `/etc/apk/arch` versus `apk --print-arch` discrepancy remains unresolved. Current installed openNDS is 11.2.0-r1; per-voucher idle-timeout enforcement requiring openNDS 12 must not be assumed.
- Preserve all existing backup archives, previous known-good package sets and signing material until the agreed portal/voucher acceptance milestone passes.

---

This is the current status record for the release candidate. Older dated status files and historical release drafts are retained for audit traceability; they are not the current package/install instructions.

## Latest recurring-quota package build — 2026-12-07

- [x] Source-validation job and all X-WRT package-build steps passed in [run 47801810891](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47801810891).
- [x] Build source checkpoint: `3c60c1e6da88dec85a9e27b56f3880da63114902`. The current branch head `2d71e3cbce13966d12e33fe1c8af57f9b5e0bdbd` differs only by removal of one blank line in `openlink-portal/backend/main.go`.
- [x] Built backend `openlink-portal 1.0-r52`, LuCI `luci-app-openlink 1.0-r58`, and meta `luci-app-openlink-captive-portal 1.0-r37`.
- [x] LuCI dependency floor is backend `>=1.0-r52`; meta dependency floors are LuCI `>=1.0-r58` and backend `>=1.0-r52`.
- [x] Target `ramips/mt7620`, `mipsel_24kc`, MIPSLE soft-float, musl, APK; X-WRT 26.10 SDK archive SHA-256 is recorded in the artifact.
- [x] APK 3.0.5-r4 host reader and separately rebuilt APK 3.0.2-r5 compatibility reader completed package metadata/payload inspection.
- [x] Outer ZIP SHA-256: `2fbc87bb590f97070c1c7b6fc41548df3b908ad5d15419dd669672b8c57ad49d`; inner tar.gz SHA-256: `2b768c59d63761bae260e867d6a4eae56ffb5026a472dc582d871aef2710f5ab`.
- [x] Backend APK SHA-256: `b38bf4a5bafb7a0262d87c1897bc7c5898342b49aebad00dc8f306aad97ed632`; LuCI APK SHA-256: `cf2a0b38345c863c90bbbc4b78673ca46c5838ff465f691559005a11991124c2`; meta APK SHA-256: `6016d754e28d96372b73446136aaffab30f95abc99f4de327dde26b14816174a`.
- [x] Backend installed-size metadata: 12,782,493 bytes; `voucher_server` file size: 12,231,348 bytes.
- [x] Backend APK SHA-256: `b38bf4a5bafb7a0262d87c1897bc7c5898342b49aebad00dc8f306aad97ed632`; LuCI APK SHA-256: `cf2a0b38345c863c90bbbc4b78673ca46c5838ff465f691559005a11991124c2`; meta APK SHA-256: `6016d754e28d96372b73446136aaffab30f95abc99f4de327dde26b14816174a`.
- [ ] Package signing, strict normal-trust signature verification, exact router database/world solver simulation, storage/RSS measurement and MIR3 acceptance remain incomplete. Public CI signing remains disabled.

## Recurring daily/monthly voucher quotas — candidate implementation

- [x] Added four separate voucher fields: daily upload, daily download, monthly upload and monthly download, plus an explicit IANA timezone.
- [x] Exposed the controls for single creation, batch creation and voucher editing in the LuCI Voucher Management tab. Existing voucher defaults remain zero/unlimited.
- [x] Added a private durable /data/voucher_period_quotas.json ledger (mode 0600), schema version 2, with fail-closed migration from pre-release version 1 records.
- [x] Added per-session OpenNDS quota reservations; each of the four period/direction dimensions is tracked independently to prevent concurrent over-granting and cross-period attribution.
- [x] Confirmed the OpenNDS 11.2 contract: ndsctl auth upload/download quotas are KiB; BinAuth bytes_outgoing counts upload and bytes_incoming counts download. Byte grants are rounded down to enforceable KiB.
- [x] Added BinAuth deauthentication data and raw/base64 custom parsing. Settlements are idempotent and validated against the exact voucher/device/session. If a lost callback is recovered after confirmed deauthentication without final counters, the full granted reservation is conservatively charged.
- [x] Added one-shot local calendar boundary deauthentication and startup recovery; ambiguous reservations retain the fail-closed state.
- [x] Hardened restart reconciliation: when exact-token `ndsctl json TOKEN` returns `{}`, the backend validates the full OpenNDS client list (count, MAC/IP, token and Preauthenticated/Authenticated/AuthBlocked/Trusted state) before confirming token absence. A validated absence conservatively settles the outstanding grant; incomplete lists remain blocked.
- [x] Added regression tests for concurrency, idempotent settlement, counter direction, mixed daily/monthly dimensions, v1 ledger migration, period rollover and conservative recovery.
- [x] Source validation passed in [run 47799506837](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47799506837), including Go formatting/tests/vet/govulncheck, shell, Lua, LuCI, JSON, MIPSLE smoke build and the confirmed-absent reconciliation integration test.
- [x] Built backend r52, LuCI r58 and meta r37 in run 47801810891; the artifact is linked above and independently checksum-verified.

- [ ] Sign the exact new APKs, verify trust and run offline forward/rollback solver simulations against the exact current router package state.
- [ ] Validate upload/download counters, calendar boundaries, reboot recovery, captive re-prompt, concurrency, CPU/RAM and storage on a controlled MIR3. No router package/config/service operation has been performed.

## Latest source and package update

The source adds authoritative OpenNDS full-client-list confirmation before treating a token-specific `{}` response as a missing session. It validates list length, every client IP/MAC/token and all recognized OpenNDS 11.2 state strings. The lifetime nftables startup reconciler uses the same conservative recurring-quota settlement finalizer, preventing a stale binding from orphaning its reservation. Startup order now migrates the recurring ledger and reconciles recurring sessions before the lifetime nftables reconciler can finalize absent clients. Source validation and the r52/r58/r37 package build passed in run 47801810891.

## Candidate and CI

- Repository: `arafatrahmanzami/luci-app-openlink`
- Branch: `release-candidate/mipsle-20261129`
- Historical baseline source checkpoint: `be89ea020d107634d528a79944983ba6387d23f9`; historical build-report refresh: `ef128580fe464a72dd780bf62173cd23336a4e98`.
- Current recurring-quota application source built in run 47801810891: `3c60c1e6da88dec85a9e27b56f3880da63114902`. Current branch head `2d71e3cbce13966d12e33fe1c8af57f9b5e0bdbd` contains only a subsequent blank-line formatting change in `main.go`, followed by documentation-only commits.
- PR #1: [draft, open, unmerged](https://github.com/arafatrahmanzami/luci-app-openlink/pull/1)
- `main`: `55e34ff0f2193a8b8fb3c88b6217ae50243ce3ec` (unchanged)
- Source validation for `ef128580...`: [run 47765133683](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47765133683). Go formatting, unit/regression tests, Go vet, vulnerability scan, shell/BinAuth/theme/sysupgrade checks, Lua syntax, LuCI transaction tests, voucher serial tests, JSON validation, MIPSLE smoke build and smoke artifact upload passed.
- The latest recurring-quota package run [47801810891](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47801810891) built and inspected all three r52/r58/r37 APKs. Artifact `16053371362` (4,342,828 bytes) is [available here](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47801810891/artifacts/16053371362). Outer ZIP SHA-256: `2fbc87bb590f97070c1c7b6fc41548df3b908ad5d15419dd669672b8c57ad49d`; inner tar.gz SHA-256: `2b768c59d63761bae260e867d6a4eae56ffb5026a472dc582d871aef2710f5ab`.

## Previous APK build — historical baseline (application sources at be89ea0)

The previous experimental artifact is GitHub Actions artifact `16037360516`, named `openlink-xwrt-26.10-ramips-mt7620-apk-packages-experimental`. Download through [run 47765133683](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47765133683/artifacts/16037360516). It contains the same r49/r55/r34 application payloads as the previous package build, now with the corrected December 7 BUILD-INFO report.

- Outer ZIP SHA-256: `f8063e872454b3c7058cedb45e35598f417f538ba5689ce6a5d6b26d879bf845`.
- Inner tar.gz SHA-256: `e90cab939a027d5520a5bebcb198ad38c1fa0581d3cf0908578a0d92a315dc08`.
- Internal `SHA256SUMS` verification: all entries passed in the independent local audit.
- Backend APK `openlink-portal 1.0-r49`, `mipsel_24kc`, 4,128,456 bytes; SHA-256 `1adcc958a3dc89f10d2e0f23a331c1515018e378633fe93b9068f85872a3e483`.
- LuCI APK `luci-app-openlink 1.0-r55`, `mipsel_24kc`, 68,608 bytes; SHA-256 `0233e3d9f438fb972c7a7bfdc7f0d5a934e4781dd67bcdc36e74a5a68b5f7319`.
- Meta APK `luci-app-openlink-captive-portal 1.0-r34`, `noarch`, 747 bytes; SHA-256 `11cb1a13f9daeafdd2889832db852fa8d53d1c88572c3200634634233d390b18`.
- Dependency floors: LuCI requires `openlink-portal>=1.0-r49`; meta requires `luci-app-openlink>=1.0-r55` and `openlink-portal>=1.0-r49`.
- Runtime deps in the package metadata: backend `ca-bundle`, `curl`, `libc`, `nftables-json`, `opennds>=11.2.0-r1`; LuCI `jshn`, `jsonfilter`, `libc`, `luci-base`, `luci-compat`, backend r49+, `rpcd-mod-file`, `rpcd-mod-ucode`, `uci`, and the listed Ucode modules; meta also requires `curl`, `libc`, `opennds`.
- APK 3.0.5-r4 and a separately rebuilt APK 3.0.2-r5 reader parsed/extracted the package metadata and payloads. Payload manifests, modes and checksums passed.
- Backend ELF: stripped, statically linked ELF32 MIPS little-endian MIPS32; MIPS soft-float and program/section bounds checks passed.
- Backend APK installed-size metadata: 12,257,712 bytes. Backend executable: 11,706,996 bytes.
- The artifact is **unsigned experimental output**. Static build and package inspection are not firmware certification or installation approval.

The build-report workflow commit `ef128580...` corrected BUILD-INFO with the supplied December 7 inventory, point-in-time RAM readings, candidate binary/package sizes, `/etc/apk/world` pins and explicit signing/solver gates. The refreshed [artifact 16037360516](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47765133683/artifacts/16037360516) was independently downloaded and checked: outer ZIP and inner tar integrity passed; every internal `SHA256SUMS` entry and all three package payload hash manifests passed; the r49/r55/r34 metadata and dependency floors are correct.

## MIR3 inventory and resource evidence

A user-supplied read-only inventory dated 2026-12-07 reports:

- Xiaomi Mi Router 3, `xiaomi,miwifi-r3`; X-WRT/OpenWrt SNAPSHOT `r0-d4ebb18`; target `ramips/mt7620`; kernel `6.18.55`.
- `/etc/apk/arch` is `mipsel_24kc`; `apk --print-arch` reports `mipsel` (keep this discrepancy visible).
- APK 3.0.5; installed package variant reported as `apk-openssl 3.0.5-r4`.
- openNDS `11.2.0-r1`; installed OpenLink backend r23, LuCI r28, meta r4.
- The named runtime package dependencies from the candidate metadata were present in the supplied inventory. This is not a full ABI/provenance match.
- `/etc/apk/world` reportedly pins all three installed OpenLink packages by exact local-file identity hashes.
- Overlay free: 27,656 KiB. `MemAvailable` readings: 12,488 KiB and 8,480 KiB in separate observations, no swap.
- Existing `voucher_server`: file size 8,040 KiB, RSS 5,012 KiB, VmData 43,504 KiB. Virtual address-space figures are not resident RAM.
- Candidate backend file is about 11,432 KiB, materially larger than the existing executable; candidate runtime RSS has not been measured.
- Backend package metadata installed size is about 11,970 KiB. It cannot be treated as peak transaction scratch-space usage or net upgrade delta.
- The backend post-upgrade hook restarts the running voucher service; LuCI reloads RPCD and invalidates the LuCI route cache, so an authorized upgrade would interrupt portal service briefly.
- The router reports OpenWrt SNAPSHOT and snapshot feed URLs, while this package was built with the X-WRT 26.10 SDK. Target, CPU architecture and APK generation are aligned, but exact SDK/firmware/feed provenance and solver behavior are not proved.

## Signing and offline solver gates

- Older package revisions were previously signed and verified against the router's trusted key. The recorded public-key fingerprint was `28b3a1efc5a2c56428dce0d5057c11a2f4ca8bbf623f6d0fa92415278139e7c6`. That historic verification does not apply to the new r49/r55/r34 APK contents.
- Public CI signing is disabled. The new APKs must be signed on the authorized PVE/build host using the existing firmware-trusted private key; do not upload, print, commit or paste the private key.
- Verify the exact signed files with the host's trusted-key store and router `/etc/apk/keys`, then compare signed-file hashes.
- Offline upgrade and reverse/rollback solver simulations have not been run for r49/r55/r34 against the exact current router state. They require the complete `/etc/apk/db/installed` and `/etc/apk/world` from the same inventory plus the exact signed APKs. Do not refresh mutable feeds or contact repositories during the solver simulation.
- No evidence currently establishes peak temporary extraction/journal headroom or runtime memory of the candidate binary. Both must be measured before any install approval.

## OpenNDS integration

- [Issue #778](https://github.com/openNDS/openNDS/issues/778) is closed as completed. Maintainer commit [`b70fdc9`](https://github.com/openNDS/openNDS/commit/b70fdc9427c1d37e314a6791e11c17581c38ddc7) implements per-client authenticated idle timeout on `12.0.0beta`. Value 0/unset inherits global `authidletimeout`; `ndsctl auth` accepts the optional last argument and `opennds clients` shows the effective value and source.
- The pinned X-WRT package feed commit `8d42ff917a63640c9310083c504c94b58455b031` packages openNDS `11.2.0-r1`. The live MIR3 is also on 11.2.0-r1. Therefore OpenLink's optional ninth auth argument is backwards-compatible but not enforced by this installed version. This OpenLink package set does not upgrade OpenNDS.
- [Issue #779](https://github.com/openNDS/openNDS/issues/779) remains open. The maintainer does not plan native recurring daily/monthly accounting; recommends persistent accounting in FAS/BinAuth and using OpenNDS's existing per-client per-session upload/download quotas for enforcement.
- Implemented in the r52/r58/r37 candidate source and packages: preserve the separate combined lifetime nftables cap; maintain a durable mode-0600 per-voucher daily/monthly directional ledger; calculate and reserve each session's remaining upload/download allowance; pass OpenNDS's KiB per-session quotas; and settle BinAuth's upload/download byte counters idempotently. Four period/direction reservations are tracked independently. A one-shot local-calendar boundary handler and full-client-list startup recovery prevent missing or ambiguous sessions from restoring allowance. LuCI exposes the controls on single, batch and edit flows; zero remains disabled/unlimited. These are source/package features, not yet accepted on the MIR3.

## Payment capability

- SSLCOMMERZ hosted checkout and direct bKash v1.2.0-beta Tokenized Checkout without-agreement (mode 0011) adapters exist in candidate source with automated/mock tests.
- No genuine merchant sandbox end-to-end acceptance has been completed; broker is not deployed with merchant credentials.
- Direct Nagad and Rocket adapters are not implemented/selectable; the authoritative merchant-issued API contracts and sandbox tests are prerequisites.
- Any Rocket channel through SSLCOMMERZ must be confirmed for the actual merchant account; `dbblmobilebanking` alone does not prove Rocket wallet coverage.
- Provider merchant onboarding, KYC and secrets must be handled by an authorized adult/business representative. Never place merchant credentials in source, issues, chat, or CI.

## Outstanding acceptance gates

1. Sign the exact r52/r58/r37 packages on the authorized PVE/build host, verify them against the router's trusted key and record signed artifact hashes.
2. Collect exact current installed package database/world file and run normal-trust offline forward and reverse solver simulations with networking disabled and no feed update.
3. Measure temporary transaction storage, steady-state disk delta and candidate runtime RSS on representative hardware.
4. Validate openNDS v12-beta package/build availability and firmware compatibility separately before expecting the per-client idle override to be enforced.
5. Implement and test the recurring per-voucher quota ledger/reservation/settlement model before exposing daily/monthly controls.
6. Complete the previously agreed MIR3 acceptance matrix: voucher lifecycle and browser binding, rates/quotas, service-save CPU, Free Trial expiry/re-prompt, firewall idempotency, dashboard, themes, DHCP/DNS/WAN/guest isolation, reboot/recovery, resource/concurrency and rollback.
7. Only after all evidence is green, prepare an explicitly authorized maintenance window for a controlled router package transaction.
8. Only after all evidence is green, prepare an explicitly authorized maintenance window for a controlled router package transaction.

## Safety state

- No candidate r52/r58/r37 package has been installed or transferred to the live MIR3.
- No live router UCI, firewall, network, wireless, service, feed, reboot or sysupgrade change has been made.
- Keep PR #1 draft/open/unmerged and `main` unchanged.
- Preserve all existing backups, rollback archives and signing material until the agreed portal/voucher acceptance milestone passes.
