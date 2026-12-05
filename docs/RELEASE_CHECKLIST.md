# OpenLink package and release checklist

## Current candidate checkpoint — 2026-12-04

This checkpoint records the r35/r41/r18 verified baseline, r36/r42/r19 payment fulfilment source update and the pending r37/r43/r20 failed-payment/reconciliation correction.

### Completed baseline

- [x] Baseline source commit `75897cb2a9b92a2ab37fb61d0da3568b7622fbe7` passed source validation run `47469937612`.
- [x] Baseline X-WRT 26.10 package build run `47469937562` produced artifact `15912355021` with backend r35, LuCI r41 and meta r18 APKs; APK 3.0.2-r5 compatibility, dependency, MIPS ELF/bounds and payload checksum checks passed.
- [x] Provider Pass bounded history and export, payment provider status timeout, and management HTTPS LuCI/fail-closed follow-up are included in that verified baseline.
- [x] Artifact `15912355021` is retained as unsigned historical baseline material and is superseded by r36/r42/r19.

### Current source follow-up — pending CI

- [ ] Validate r37/r43/r20 failed-payment terminal acknowledgement (no voucher issuance), plus the already implemented voucher-term snapshot, idempotent verified-payment issuance, crash recovery, refund/reversal retry and admin-only reconciliation.
- [ ] Build and inspect all three matching r37/r43/r20 APKs with the X-WRT 26.10 ramips/mt7620 SDK and firmware-era APK 3.0.2-r5 reader.

### Still blocking signing, device install and stable publication
- [ ] Copy /etc/openlink/credential.key separately from the router to private PVE storage; the November 30 config archive lacks it. Keep directory/file permissions 0700/0600 and compare hashes privately without exposing the key or its hash.
- [ ] Capture a fresh read-only MIR3 inventory and confirm exact firmware/source, kernel, target/ABI/libc, APK variant/version, dependencies, trusted keys, services, conffiles and storage.
- [ ] Sign separate copies of this exact package set on PVE and verify with normal host key verification.
- [ ] Verify the exact signed files on the router using its normal trusted-key store.
- [ ] Recheck r19/r23 rollback packages and hashes.
- [ ] Complete exact offline forward and reverse APK solver simulations with no unexpected removals.
- [ ] Confirm conservative transaction peak-space headroom.
- [ ] Resolve the broad guest-zone firewall policy and prove management-service isolation with OpenNDS/fw4/nftables active.
- [x] Optional management-only HTTPS listener and LuCI TLS settings controls are implemented in source; [ ] certificate issuance/trust lifecycle, narrow firewall reachability and MIR3 runtime acceptance remain open.
- [ ] Obtain separate explicit authorization for a single exact router package transaction.
- [ ] Complete the full MIR3 runtime acceptance matrix: voucher lifecycle/device binding, Trial/Provider Pass save CPU and expiry, quotas/deauthentication, dashboard, all themes, DHCP/DNS/guest isolation/WAN/IPv6, reboot, rollback and 128 MB resource/concurrency tests.
- [ ] Update final release notes and publish stable assets only after all release/security/runtime gates pass.

No package is approved for router installation. Keep PR #1 draft/open/unmerged and main untouched. Preserve all existing backups, diagnostics, rollback packages and signing keys.

See docs/IMPLEMENTATION-STATUS-2026-12-04.md, docs/KNOWN-ISSUES.md, docs/MIR3-UPGRADE-RECOVERY.md and docs/QUOTA-ARCHITECTURE.md for the controlling current record.

Do not create a public stable release simply because the Go tests pass. The release must include the matching OpenWrt/X-WRT package build and router verification.

## A. Source and CI gate

- [ ] Confirm the candidate commit and branch are based on the current OpenNDS package source baseline, not the older standalone NoDogSplash prototype.
- [ ] Confirm Go formatting, unit/regression tests, and go vet pass.
- [ ] Confirm shell scripts pass syntax checks and tracked JSON files parse successfully.
- [ ] Confirm the backend cross-compiles for the documented target ABI.
- [ ] Review changes to package Makefiles, UCI defaults, init scripts, rpcd/ACL permissions, and persistent-data migrations.
- [ ] Verify that no credentials, router backups, runtime databases, private FAS keys, client records, or signing keys entered the commit.

## B. Matching X-WRT SDK package build

For the currently documented baseline, use the matching X-WRT build tree/SDK and its staged Go toolchain. Do not substitute a generic Go binary smoke build for an OpenWrt package build.

- [ ] Build openlink-portal, luci-app-openlink, and luci-app-openlink-captive-portal at r37/r43/r20 and verify dependency floors from the package Makefiles.
- [ ] Record the exact X-WRT commit, target, subtarget, profile, architecture/ABI, libc, package-manager format, OpenNDS version, Go host-toolchain version, package revisions, and build date.
- [ ] Inspect each APK/IPK package's control metadata, dependencies, file list, permissions, scripts, and architecture.
- [ ] Confirm the package contains all required Go executable, theme, admin assets, UCI defaults, init scripts, LuCI controller/model/view, Ucode provider/worker, helpers, and ACL files.
- [ ] Confirm no development-only backups, uninstalled legacy helpers, credentials, test databases, or placeholder media are accidentally shipped.
- [ ] Run archive integrity checks and produce SHA-256 checksums for every package.
- [ ] Preserve the exact package build logs and generated package files outside the Git source tree.

## C. Router installation and upgrade gate

Use a recoverable test router and keep a known-good matching firmware/package set plus private data backup.

- [ ] Fresh installation and first-boot defaults complete without LuCI lockout.
- [ ] Upgrade preserves /etc/config/openlink, vouchers, settings, trial/pass claims, administrator credential state, and the OpenNDS FAS key.
- [ ] OpenLink and OpenNDS start/stop/enable/disable behavior is correct and remains consistent after reboot.
- [ ] Customer portal, administrator login, password update/recovery, and all five candidate themes (including Bangla Business) work.
- [ ] Voucher create, batch create, edit, print/QR, delete, reusable/single-use, expiry, and deauthentication paths pass.
- [ ] Do not expose daily/monthly controls until the full architecture and acceptance gates in docs/QUOTA-ARCHITECTURE.md pass.
- [ ] Per-voucher concurrent-device policy (1-16 for reusable vouchers, 1 for single-use) is verified for create, edit, batch create, slot exhaustion, deauthentication slot release and reboot recovery.
- [ ] Per-voucher upload/download rates and nftables data quota are verified in both directions, including exhaustion and cleanup.
- [ ] Free Trial combined upload+download data allowance is checked on the MIR3; usage persists across backend restart and is finalized on OpenNDS deauthentication.
- [ ] Provider Pass combined upload+download allowance is checked for each renewal cycle; previous kernel counters are never reset by renewal.
- [ ] Missing/mismatched nft quota counters fail closed; they do not silently restore a full allowance to an active session.
- [ ] Quota exhaustion blocks subsequent traffic, and the actual OpenNDS portal re-prompt/deauthentication behavior is measured and documented (do not assume immediate deauth).
- [ ] Custom Provider Pass interval settings work for minutes/hours/days/weeks/months/years, including month-end and leap-year boundaries.
- [ ] Bangla Business theme is visually checked on mobile and desktop browser clients; provider/business values are escaped and existing voucher/Trial/Pass forms work.
- [ ] Dashboard live-client statistic is checked against `ndsctl json` and reflects actual OpenNDS sessions, not voucher records alone ([issue #5](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5)).
- [ ] MFS payment verification remains disabled until a server-owned plan catalogue, official merchant/aggregator API contract, real signature/replay validation, authoritative status lookup, public HTTPS callback listener and signed sandbox callbacks are validated. Source-level voucher fulfilment/revocation is not proof of a live provider integration ([issue #4](https://github.com/arafatrahmanzami/luci-app-openlink/issues/4)).
- [ ] Free Trial setting saves do not trigger unrelated network restarts; trial duration/expiry and re-prompt behavior are verified with timestamps and OpenNDS state.
- [ ] Provider Contact Pass renewal and rate limits are verified.
- [ ] Guest network isolation, DHCP, DNS, firewall forwarding, captive interception, and recovery after network/firewall reload are verified.
- [ ] Repeated configuration saves do not create duplicate UCI zones, forwarding sections, firewall rules, or runtime nftables objects.
- [ ] CPU/RAM use and service behavior are measured at idle and during voucher/trial operations.
- [ ] Uninstall/rollback behavior and preservation of administrator data are checked.

## D. Publication gate

- [ ] Update CHANGELOG.md with changes for the exact release candidate.
- [ ] Finalize versioned release notes with supported targets, dependencies, known issues, upgrade notes, checksums, and artifact filenames.
- [ ] Create a version tag only after the package and router gates pass.
- [ ] Attach only validated APK/IPK packages, checksums, build metadata, and any explicitly labelled auxiliary files to the GitHub Release.
- [ ] Mark a release as prerelease when any required verification remains incomplete.
- [ ] Verify the published release page and download every asset once to confirm integrity.
- [ ] Keep generated packages out of normal source commits. CI artifacts are temporary build outputs; they are not substitutes for stable release assets.

## Artifact naming and status

The current CI workflow's MIPSLE Go binary, when produced, is a **cross-compile smoke-test artifact only**. It is not an APK/IPK package and must not be installed as a replacement for the package built by the matching X-WRT SDK.

The experimental X-WRT 26.10 18-target APK build matrix has passed all 18 SDK jobs and uploaded per-target experimental artifacts. The MIR3 ramips/mt7620 focused package build also passed. These are package-build/inspection results only; all 18 targets remain without device runtime certification, and unsigned CI artifacts require target-firmware signing.

## Latest MIR3 pre-install evidence checkpoint (2026-12-01)

The following preparation checks are complete for the Xiaomi Mi Router 3. They do not constitute installation or runtime certification.

### Completed

- [x] Source validation push and pull-request checks passed on the recorded candidate head `9759f75a8769e1bc2b7e22bf0127afc97a4873c7`.
- [x] X-WRT 26.10 experimental multi-architecture package matrix: 18/18 SDK jobs passed; all artifact archives, manifests and extracted payload hashes were independently checked and preserved.
- [x] Focused X-WRT `ramips/mt7620` package build passed.
- [x] MIR3 candidate backend r21, LuCI r25 and meta r3 APKs signed with the firmware-matching local key; strict router-side signature verification and exact SHA-256 checks passed.
- [x] Last-known-good rollback backend r19 and LuCI r23 APKs located; package names, versions, architecture and dependencies inspected; strict signature verification and exact SHA-256 checks passed on the actual router.
- [x] Both off-device backup archives (`sysupgrade` configuration and separate `/data`) previously passed archive tests and desktop/router checksum comparison.
- [x] Router offline simulation of the forward candidate upgrade completed without network or trust bypass; only backend r19→r21, LuCI r23→r25 and meta r3 were planned.
- [x] Candidate and rollback APK files are staged in private router `/tmp` directories, all five files returned `OK` from `apk verify --keys-dir /etc/apk/keys`.
- [x] Latest point-in-time space reading after staging: overlay 27,720 KiB available; tmpfs 30,304 KiB available.
- [x] Firmware-matched APK 3.0.5 conffile handling and both candidate package postinst hooks reviewed from source.

### Still incomplete / must remain blocked

- [ ] Measure transaction peak storage safely; free-space readings and installed-size metadata are not a substitute.
- [ ] Execute a real upgrade only after the user explicitly authorizes it.
- [ ] Verify the live config hash, candidate `.apk-new` hash, package database, service state, logs and OpenNDS state after any authorized upgrade.
- [ ] Test the exact downgrade solver plan from r21/r25 to the staged r19/r23 files. The current simulation covered the forward upgrade only.
- [ ] Exercise rollback only with separate explicit authorization and after a no-change simulation proves the exact intended downgrade plan.
- [ ] Complete all voucher, trial, Provider Pass quota, expiry/re-prompt, firewall idempotency, dashboard count, portal/theme, MFS payment-verification, guest isolation, CPU/RAM and reboot-persistence tests on a representative live router.
- [ ] Complete firmware-level recovery planning independently of APK package rollback.
- [ ] Do not tag, publish stable assets or merge PR #1 until the release and runtime gates are approved and complete.

The latest router check made no package, service, UCI, network or firewall changes. The staged APKs and both verified off-device archives must remain intact. PR #1 must remain draft/open/unmerged and `main` unchanged until explicitly authorized.

## Current candidate r22/r26/r3 and security gate (2026-12-01)

- [x] Source-parity comparison: all nine prior LuCI tabs, all previous option identifiers, all registered backend route paths and the four prior visual themes retained; Bangla Business added. The two retired MAC-authentication endpoints return 410 by design.
- [x] Bangla Business theme allowlist regression fixed in LuCI sync and backend start checks; CI regression coverage added.
- [x] Backend log files are created/hardened to mode 0600; regression test covers an existing 0644 log.
- [x] Go 1.27.4 toolchain and govulncheck added; the scan on source head 5f91f221 completed with explicit output No vulnerabilities found.
- [x] Backend r22 now packages a sysupgrade keep.d rule for /data and /etc/openlink/credential.key; CI checks both paths.
- [x] Feature parity and security review documented in docs/FEATURE-PARITY-AND-SECURITY-REVIEW.md.
- [ ] Check whether the November 30 sysupgrade configuration archive contains etc/openlink/credential.key. If absent, preserve a separate private copy of that key off-device before any future firmware reflash. Never paste or upload the key.
- [ ] Focused X-WRT 26.10 MIR3 r22/r26/r3 package build: https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/46678214858
- [ ] Refreshed 18-target X-WRT 26.10 r22/r26/r3 package matrix: https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/46678214623
- [ ] Locally sign the exact r22/r26/r3 outputs with the MIR3 firmware key; verify signatures and checksums on desktop and router; do not reuse r21/r25 signatures.
- [ ] Re-run the router's offline solver simulation using the exact r22/r26/r3 APK files.
- [ ] Resolve the administrator HTTP transport limitation or explicitly restrict admin use to a trusted network with a documented HTTPS termination layer. Cookie flags alone do not encrypt HTTP.
- [ ] Complete the live runtime, upgrade, downgrade and recovery tests already listed above. No router package transaction has been performed.

The old signed r21/r25 candidate files are superseded. The router remains on r19/r23 and untouched.
