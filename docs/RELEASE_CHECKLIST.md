# OpenLink package and release checklist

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

- [ ] Build openlink-portal, luci-app-openlink, and luci-app-openlink-captive-portal.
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
- [ ] Per-voucher upload/download rates and nftables data quota are verified in both directions, including exhaustion and cleanup.
- [ ] Free Trial combined upload+download data allowance is checked on the MIR3; usage persists across backend restart and is finalized on OpenNDS deauthentication.
- [ ] Provider Pass combined upload+download allowance is checked for each renewal cycle; previous kernel counters are never reset by renewal.
- [ ] Missing/mismatched nft quota counters fail closed; they do not silently restore a full allowance to an active session.
- [ ] Quota exhaustion blocks subsequent traffic, and the actual OpenNDS portal re-prompt/deauthentication behavior is measured and documented (do not assume immediate deauth).
- [ ] Custom Provider Pass interval settings work for minutes/hours/days/weeks/months/years, including month-end and leap-year boundaries.
- [ ] Bangla Business theme is visually checked on mobile and desktop browser clients; provider/business values are escaped and existing voucher/Trial/Pass forms work.
- [ ] Dashboard live-client statistic is checked against `ndsctl json` and reflects actual OpenNDS sessions, not voucher records alone ([issue #5](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5)).
- [ ] MFS payment verification remains disabled until official merchant/aggregator APIs and signed sandbox callbacks are validated; no unverified payment may issue a voucher ([issue #4](https://github.com/arafatrahmanzami/luci-app-openlink/issues/4)).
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
