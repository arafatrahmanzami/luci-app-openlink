# MIR3 candidate package audit and recovery runbook

> **Current authoritative status — 13 December 2026:** Candidate branch `release-candidate/mipsle-20261129`, current docs head `05634b141056ec1b6b1c711d5b7ea6080a2e73cd`, PR #1 open/draft/unmerged. `main` remains `73297e567a113397b43ff02d10fb7844c695c23b`. Package targets: backend r79, LuCI r78, meta r59.

> **Current package status:** SDK run [#2230](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49040604738) downloaded the official X-WRT 26.10 SDK and passed target/ABI checks. Pinned feed and host-tool preparation is still in progress. The three package compile steps, APK 3.0.2-r5 compatibility reader, package metadata/payload inspection and artifact upload have not completed. The prior unsigned r78/r78/r59 artifact #16644237407 is a historical baseline and does not contain the backend r79 privacy-withdrawal fix.

> **Router status:** No candidate package has been transferred to or installed on the live MIR3. No UCI, firewall, network, DHCP, wireless, OpenNDS, service, feed, reboot or sysupgrade change has been made for this candidate. Do not install unsigned packages or bypass APK trust.

> Preserve all existing backups, known-good packages, diagnostics and rollback archives. A separate explicit review and authorization is required before any exact future router transaction.

## Current candidate and CI evidence

- Repository: `arafatrahmanzami/luci-app-openlink`.
- Branch: `release-candidate/mipsle-20261129`.
- PR #1: open, draft, unmerged; base `main` SHA `73297e567a113397b43ff02d10fb7844c695c23b`.
- Source/MIPSLE validation passed on code/package-marker checkpoint in #2230/#2231. Exact latest docs head validation is running in [#2237](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49041811588); broker validation passed in [#794](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49041811598).
- Current package targets: `openlink-portal 1.0-r79`, `luci-app-openlink 1.0-r78`, `luci-app-openlink-captive-portal 1.0-r59`. Existing LuCI/meta dependency floors accept backend r79.
- The backend r79 revision includes the guest privacy-withdrawal duplicate-ID fix and a rendering regression test. The old r78 artifact is not a replacement for it.
- SDK target verified: X-WRT 26.10 `ramips/mt7620`, `mipsel_24kc`, MIPSLE soft-float, musl, GCC 15.3.0, APK. Feed/host-tool preparation is still active; no current APK bundle is claimed.
- The pinned SDK archive is `x-wrt-sdk-26.10_b202611201234-ramips-mt7620` (2026-11-20). Public X-WRT release notes show the kernel moving to 6.18.60 on 2026-11-05 and 6.18.64 on 2026-11-29; they do not establish this earlier SDK archive's exact kernel package ABI. The last supplied MIR3 inventory reports kernel 6.18.55. Since the backend depends on `kmod-nft-bridge`, inspect the actual SDK package kernel dependency and module vermagic before any installation. The earlier assertion that this SDK is 6.18.64 is withdrawn.
- All public CI packages are unsigned and are not approved for installation. Keep firmware-trusted signing material private and outside GitHub/chat.

## Required gates before any MIR3 transaction

1. Complete the exact r79/r78/r59 SDK build and inspect package versions, architecture, dependency floors, file lists, modes/ownership, scripts, APK 3.0.5-r4 and APK 3.0.2-r5 reader results, ELF bounds and archive checksums.
2. Refresh a same-session router inventory read-only: board/model, firmware source/release, kernel, target/profile, libc, `/etc/apk/arch`, `apk --print-arch`, APK version/variant, exact OpenNDS package/build, installed OpenLink packages, `/etc/apk/db/installed`, `/etc/apk/world`, available overlay/tmpfs, memory and bridge-filter module/features.
3. Inspect trusted APK key names/fingerprints without sharing key bytes. Keep the firmware-trusted private key on its authorized build host; do not upload, print or paste it.
4. Only after the exact bundle is built and inspected may an authorized adult operator sign separate copies of the exact r79/r78/r59 packages with the firmware-trusted key. Verify normally with host and router trust stores; never bypass signature checks.
5. Use `/etc/apk/db/installed` and `/etc/apk/world` from the same exact inventory to run normal-trust offline forward and reverse/rollback solver simulations. Disable networking and do not refresh feeds. Resolve the `/etc/apk/arch` versus `apk --print-arch` discrepancy.
6. Compare the SDK's actual `kmod-nft-bridge` package dependency and module vermagic with the router's fresh kernel/module inventory. Do not infer the module ABI from a later X-WRT release or install it without an exact match.
7. Measure net installed-size delta, peak extraction/journal temporary space, candidate runtime RSS/CPU and transaction headroom. Historical measurements are not current evidence.
8. Complete controlled MIR3 tests for vouchers, Browser/MAC/Hybrid identity, Free Trial/Provider Pass, lifetime and recurring quotas, BinAuth settlement/recovery, DNS/DHCP/WAN isolation, firewall idempotency, mobile LuCI/themes, reboot/recovery and rollback.
9. Review all evidence and require separate explicit authorization for one exact install/rollback transaction. Keep every backup and rollback archive until captive-portal and voucher-auth acceptance tests pass.

## OpenNDS compatibility boundaries

- Upstream [#778](https://github.com/openNDS/openNDS/issues/778) was implemented by commit `b70fdc9` after the v11.2.0 release and appears in the 12.0.0beta development line. The last supplied MIR3 inventory reports 11.2.0-r1; exact X-WRT backport status is unverified. Check the installed binary or vendor package source before relying on per-client idle-timeout. When unsupported, the global idle timeout remains effective.
- Upstream [#779](https://github.com/openNDS/openNDS/issues/779) recommends keeping recurring calendar accounting in FAS/BinAuth and granting OpenNDS only the remaining per-session directional quotas. OpenLink follows that design; restart/restore, final counters, duplicate/missing callbacks and captive re-prompt still require device acceptance.
- Upstream [#748](https://github.com/openNDS/openNDS/issues/748) concerns secure FAS levels 3/4 and authmon polling. OpenLink uses FAS level 1/local FAS, so #748 is not a current blocker. See [the upstream compatibility review](OPENNDS-UPSTREAM-COMPATIBILITY-2026-12-13.md).

## Backups and rollback

Keep all existing router-state backups, voucher/settings exports, credential-key backups, known-good packages, diagnostics archives and rollback archives intact. Do not overwrite, delete, clean or repackage them during source/package work. Confirm current router-side locations and checksums privately during a future read-only inventory; historical paths below are traceability only.

## Historical audit trail

The remaining sections preserve prior inventory, package and recovery findings. Their older package revisions and snapshots are historical and must not override the authoritative state above.

> **STATUS: package build/static inspection passed for backend r49, LuCI r55 and meta r34. The public CI APKs are unsigned. No package has been transferred to or installed on the live MIR3. Installation is not authorized.**

> The latest completed APK artifact is run 47765133683, artifact 16037360516, outer ZIP SHA-256 `f8063e872454b3c7058cedb45e35598f417f538ba5689ce6a5d6b26d879bf845`. Its inner tar.gz SHA-256 is `e90cab939a027d5520a5bebcb198ad38c1fa0581d3cf0908578a0d92a315dc08`; see [the current status record](IMPLEMENTATION-STATUS-2026-12-07.md) for package hashes and the full inventory.

> This runbook is an inventory/recovery gate, not permission to modify a router. No package transfer/install, feed refresh, service restart, UCI edit, firewall reload, network change or firmware operation is authorized here. A separate explicit approval is required for one exact transaction.

## 1. Current candidate identity

- Repository: `arafatrahmanzami/luci-app-openlink`
- Branch: `release-candidate/mipsle-20261129`
- Application package checkpoint: backend r49, LuCI r55, meta r34; LuCI dependency floor r49; meta dependency floors r55/r49.
- PR #1 remains draft/open/unmerged; `main` remains `55e34ff0f2193a8b8fb3c88b6217ae50243ce3ec`.
- Source validation and package build run [47760716497](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47760716497) passed. The refreshed report/build run [47765133683](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47765133683) also passed every package-build and upload step; artifact `16037360516`, outer SHA-256 `f8063e872454b3c7058cedb45e35598f417f538ba5689ce6a5d6b26d879bf845`.
- X-WRT 26.10 `ramips/mt7620`, `mipsel_24kc`, MIPSLE soft-float, musl, GCC 15.3.0, APK 3.0.5-r4.

## 2. Mandatory gates before any router transaction

1. **Keep recovery material intact.** Preserve the December 7 `mir3-apk-state-20261207.tar.gz` backup, older off-device archives, rollback packages, diagnostics and signing material. Do not overwrite, clean or repackage them.
2. **Private credential backup.** Confirm the separate private PVE copy of `/etc/openlink/credential.key` and preserve it. Keep the directory/file modes restrictive; compare checksums privately without printing or sharing the key or its hash.
3. **Fresh read-only inventory.** Collect current board/release/source, kernel, target/profile, architecture priority, libc, APK version/variant, installed OpenLink/OpenNDS/dependencies, trusted-key filenames/fingerprint, service state, conffile hashes, overlay and tmpfs space. Do not infer current state from the December 7 snapshot on a later operation.
4. **PVE signing and host verification.** Sign separate copies of the exact r49/r55/r34 APKs with the firmware-trusted private key on the authorized host. Verify normally on that host; preserve unsigned originals; never expose the private key.
5. **Router trust verification.** Only after all earlier gates are complete, verify the exact signed copies using the router's normal `/etc/apk/keys` trust store. Never use an untrusted-verification override.
6. **Exact offline database and solver.** Obtain `/etc/apk/db/installed` and `/etc/apk/world` from the same current snapshot. Account for exact local-file identity-hash pins. Simulate forward upgrade and reverse rollback using local files, normal trust, networking disabled and no feed refresh.
7. **Rollback verification.** Recheck last-known-good package names, versions, architecture, hashes, signatures and the reverse dependency plan; preserve every rollback package.
8. **Storage and memory.** Measure overlay/tmpfs and peak extraction/journal headroom for the exact signed files; measure candidate backend RSS and CPU on representative hardware. Current samples show limited RAM and a larger binary, so do not infer suitability from installed-size metadata alone.
9. **Package lifecycle effects.** The backend post-upgrade hook restarts `voucher` if already running; LuCI reloads RPCD and invalidates the LuCI route cache. Prepare a short portal interruption window and independent recovery path.
10. **Separate explicit authorization.** Only after every evidence item above is reviewed should one exact package transaction be considered.

## 3. Current firmware and policy boundaries

The supplied 2026-12-07 inventory reports Xiaomi Mi Router 3 `xiaomi,miwifi-r3`, X-WRT/OpenWrt snapshot `r0-d4ebb18`, kernel 6.18.55, `ramips/mt7620`, `mipsel_24kc`, musl, APK 3.0.5-r4 OpenSSL variant and openNDS 11.2.0-r1. Installed OpenLink packages are backend r23, LuCI r28 and meta r4. The architecture discrepancy remains: `/etc/apk/arch` reports `mipsel_24kc`, while `apk --print-arch` reports `mipsel`.

- Candidate build uses X-WRT 26.10 SDK. Target and package architecture align, but exact whole-firmware/feed provenance and APK solver behavior are not yet proven.
- `/etc/apk/world` reportedly pins all three installed OpenLink packages by exact local-file identity hashes. The solver must account for them.
- overlay free was 27,656 KiB; MemAvailable samples were 12,488 KiB and 8,480 KiB, no swap. Existing `voucher_server` was 8,040 KiB on disk and RSS 5,012 KiB. Candidate ELF is 11,706,996 bytes; candidate runtime RSS is unknown.
- The candidate depends on OpenNDS >=11.2.0-r1. The pinned package feed provides openNDS 11.2.0-r1. Per-client idle timeout was implemented upstream on openNDS 12.0.0beta (#778), but the current router's 11.2.0 does not enforce the optional new argument.
- Daily/monthly upload/download quota accounting is not implemented in OpenLink. Upstream #779 recommends FAS/BinAuth ledger accounting and existing OpenNDS per-session directional quotas; see [QUOTA-ARCHITECTURE.md](QUOTA-ARCHITECTURE.md).
- The current source stages OpenLink firewall ACCEPT policies and explicit router-access ports. Inspect installed OpenNDS 11.2 UCI and fw4/nftables chains before any future firewall change. Do not enable passthrough as a shortcut.
- Optional management-only HTTPS exists but is disabled by default; certificate trust/lifecycle and narrow firewall reachability remain unaccepted.

## 4. Acceptance matrix still required

Controlled MIR3 testing must verify voucher create/batch/edit/device binding and expiry; OpenNDS auth/deauth and per-session policy; existing lifetime quota both directions and re-prompt; Free Trial/Provider Pass save latency, CPU and expiry; firewall idempotency; DNS/DHCP/WAN/guest isolation; dashboard counts; all themes and captive-assistant behavior; reboot/recovery; memory/storage/CPU under concurrency; and exact package rollback. Do not treat a successful package build or solver simulation as runtime acceptance.

## Historical audit trail


The sections below preserve previous router snapshots, package sets and testing notes. Package revisions, hashes, storage figures and readiness statements in those sections are historical and must not override the current candidate checkpoint above.


## Historical MIR3 baseline — must be refreshed before any future transaction

The last reported live inventory (2026-11-30 / 2026-12-01) was:

| Property | Last reported value |
|---|---|
| Device | Xiaomi Mi Router 3, `xiaomi,miwifi-r3` |
| Firmware | X-WRT/OpenWrt snapshot `r0-d4ebb18` |
| Firmware source | `d4ebb18563a339494615984509e9a149fb320090` |
| Kernel | `6.18.55` |
| Target / package ABI | `ramips/mt7620`, `mipsel_24kc`, musl |
| Package manager | APK 3.0.5-r4, OpenSSL variant |
| OpenNDS | `11.2.0-r1` |
| Existing OpenLink packages | backend r19, LuCI r23 |
| Overlay free | 27,720 KiB at the recorded checkpoint |
| `/tmp` free | 30,304 KiB after the old r21/r25/r3 package set was staged |

These values are a historical snapshot, not proof of the router's current state on the day of any later operation. Repeat a read-only device, package, ABI, trusted-key, service, conffile and storage inventory immediately before making a decision. Do not assume that the currently installed package versions or free space are unchanged.

### Required dependency relationships

The run-15 package metadata recorded:

- Backend: architecture `mipsel_24kc`; dependencies include `ca-bundle`, `curl`, `libc`, `nftables-json`, and `opennds >= 11.2.0-r1`.
- LuCI: architecture `mipsel_24kc`; dependencies include LuCI base/compatibility, JSON/UCI helpers, rpcd file/Ucode modules and `openlink-portal >= 1.0-r22`.
- Meta-package: architecture `noarch`; depends on the backend, LuCI package, OpenNDS and curl.

The old router inventory showed these dependency providers installed, including OpenNDS 11.2.0-r1 and nftables-json 1.1.7-r1. That needs a fresh check against the actual device state and the newly built r27 metadata.

## 4. Package lifecycle effects to plan for

Source review of the current candidate package Makefiles shows:

- Backend r22's post-install hook restarts the voucher service only if the backend process is already running. It does not intentionally restart OpenNDS or reload the firewall in that hook.
- LuCI r27 will retain the r26 post-install behavior: remove the superseded `/usr/libexec/rpcd/openlink` helper, reload rpcd, and remove `/tmp/luci-indexcache`. It intentionally does not migrate UCI state or start/stop/restart the portal services.
- The convenience meta-package contains no application-specific service logic.
- The customized `/etc/config/openlink` is declared as a conffile. APK 3.0.5 source review previously indicated that a locally modified live conffile is preserved and the new packaged default is staged as `/etc/config/openlink.apk-new`. This is a source-based expectation; it must be verified after any separately authorized transaction.
- Backend r22 installs `/lib/upgrade/keep.d/openlink`, listing `/data` and `/etc/openlink/credential.key` for future sysupgrade backups. This package file does not retroactively add those paths to older backup archives.

No package hook has run on the live router as part of this audit.

## 5. Recovery material — preserve it

The following backup archives were created, copied off-device, and checksum-verified in the earlier audit. Keep them private and do not delete, overwrite, repackage, or upload them:

| Backup | Recorded SHA-256 |
|---|---|
| `openwrt-config-backup-20261130.tar.gz` | `96b739d93152a2db69ac479dc62d261dc6e62dcc9af517e390d2cc162de54384` |
| `openlink-data-backup-20261130.tar.gz` | `4a25daf89247969642e0e5f58f2a4659dd5f515867246b8204676cc275861746` |

The private desktop copies were reported under `~/Downloads/`; router-side temporary copies remain under `/tmp`. The archives contain sensitive configuration and live OpenLink records.

### Credential-key archive membership is still unresolved

The November 30 configuration backup predates the r22 sysupgrade keep rule. The PVE archive-member check has now confirmed `/etc/openlink/credential.key` is **MISSING**. Before any future package or sysupgrade operation, copy the existing file from the router into a separate private PVE directory using a read-only transfer. Keep the local directory mode `0700` and file mode `0600`; compare local and router checksums without echoing the hash into chat. Never print, paste, attach or upload the key bytes. Keep both original archives and the separate `/data` archive unchanged.

### Last-known-good package pair

The earlier r19/r23 rollback archives were reported as staged on the router and accepted by its normal trust store:

- backend r19 SHA-256: `a221b925882ff31ba039c30f292b43a936f546a0616506acb4e7bd48b42b9095`
- LuCI r23 SHA-256: `86b6228324e8da0b4154a893f09ce95a9b785383c5a2b4d20b4d69bac89624a3`

Preserve those packages and independently recheck their hashes/signatures during any future maintenance session. The previous r21/r25 forward candidate packages and their old commands are historical only and must not be reused.

## 6. Outstanding verification gates

The r22/r27/r3 package build, source validation, archive integrity, package metadata and payload inventory gates are **complete**. The following gates remain; no package set is approved for installation.

Completed evidence:
- Source validation #597 succeeded on current PR source head `d0f521f033a1e74d6bf073c1e1faf98b55ba571e`, including the expanded theme test.
- Focused MIR3 package run #137 succeeded using source commit `0092d012105647c3d09f0994111dce18da5c34cf`.
- Artifact ID `15632145336`, GitHub/downloaded ZIP SHA-256 `009c2e891c7c4eb69aa918cc0992d7b278f72989ef41f5c16cb786c8feb9658f`, inner tarball SHA-256 `ff83f006ceeedaad5a659aca665090d5ce4e01ddb8bc27299d94627ab28f3073`.
- Exact APK SHA-256: backend r22 `852920a70f36ec3a04d0242ae46aca237667c4940db5f22a053558d0345dc51a`; LuCI r27 `5177d7bdd29590240c83571492958722cbb20acc4fd37b626b39b1b426205529`; meta r3 `a1d8a0c0595df5b281333aae9d8c0e4ef2f28552257e2e56005e327f15ae2ed2`.
- Inner bundle manifest, package archives, metadata inventories, payload SHA-256 manifests and mode inventories all passed validation.
- Package architecture: backend/LuCI `mipsel_24kc`; meta `noarch`. The r22 builder log records `GOOS=linux`, `GOARCH=mipsle`, `GOMIPS=softfloat`, `CGO_ENABLED=0`, Go 1.27.4. Backend payload is byte-identical to the r22 package from run 15, whose extracted ELF was reported ELF32 LSB MIPS/MIPS32, statically linked.
- The r22/r27/r3 public CI APKs are unsigned. The CI's `--allow-untrusted` use was only for package extraction/inspection. No trust verification occurred.

Remaining gates:
1. **Signing and trust:** sign the exact r22/r27/r3 APKs with the matching MIR3 key; verify signatures on the host, then verify each exact package on the router using its normal trusted key directory. Never bypass signature verification. Keep the private key secret.
2. **Fresh router inventory:** recheck board/release, target, architecture priority, APK variant/version, installed OpenLink/OpenNDS/dependency packages, trusted key fingerprints, current service state, conffile hashes and free overlay/tmpfs.
3. **Backups:** reconfirm off-device configuration and `/data` archives by hash; check old archive membership for `/etc/openlink/credential.key` without displaying key contents. If absent, create and verify a separate private backup before any package operation.
4. **Forward simulation:** run a network-disabled, simulation-only transaction on the router with the exact three signed r22/r27/r3 files. The plan must show only the intended backend/LuCI upgrades and meta-package installation, with no unexpected removals, changes or conflicts.
5. **Rollback plan:** validate that the r19/r23 package files match the installed package family and trust domain. Prove the reverse downgrade path and recovery from a failed/partial transaction without applying it.
6. **Storage:** the earlier reported free-space numbers are historical, not current peak transaction-space measurements. Assess the exact new package installed-size delta and conservative working-space requirement from a fresh read-only measurement.
7. **Explicit authorization:** only after the preceding evidence is reviewed may a separate, explicit approval for one exact router transaction be considered.

## 7. Runtime acceptance remains separate

Even a successful package build, signature check, dependency plan or package installation does not certify the portal. The following previously reported runtime issues remain open until measured on the MIR3:

- Free Trial and Provider Pass save latency, prolonged CPU use and feature enable/disable correctness.
- Trial expiry, repeat access and correct captive-portal re-prompt.
- Duplicate firewall rule creation and idempotency.
- Voucher create/edit/delete, one-device binding, reconnect and expiry behavior.
- Trial/Provider Pass quota persistence, exhaustion, accounting and deauthentication behavior.
- Dashboard live-client count compared with OpenNDS authenticated clients.
- Guest 2.4/5 GHz Wi-Fi, DHCP/DNS, LAN isolation, WAN and IPv6 policy.
- Reboot recovery, service-state preservation, theme/mobile portal behavior, CPU/RAM/flash and concurrent-client testing.

The portal administrator UI uses HTTP on port 7891 unless a trusted HTTPS termination layer is configured. Payment information is currently manual/informational; there is no live bKash/Rocket/Nagad merchant API or signed payment callback. Trial identity is browser-profile based, not hardware-secure. Keep these limitations visible.

## 8. Operational rule

Until all gates are closed and a specific action is separately authorized:

- Keep the MIR3 untouched.
- Keep `main` untouched and PR #1 draft/open/unmerged.
- Do not install or downgrade any package.
- Do not refresh feeds, restart services, edit UCI, reload firewall, change wireless/network state or upgrade firmware.
- Preserve every backup, rollback package, diagnostic archive, original artifact and private signing key.

**Build evidence is not runtime certification; solver simulation is not installation; installation is not acceptance.**
