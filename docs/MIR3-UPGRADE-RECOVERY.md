# MIR3 candidate package audit and recovery runbook — current checkpoint 2026-12-04

> **STATUS: source validation for r32/r38/r15 passed. The matching X-WRT 26.10 APK build is still running. No r32/r38/r15 package artifact or hashes are confirmed. All CI packages are unsigned. The live MIR3 router is untouched and installation is not authorized.**

> The last complete, independently inspected APK baseline is r31/r37/r14, artifact 15847289934. It is unsigned and superseded as source contents advance. Do not use an older artifact to certify later source.

> This runbook is an inventory/recovery gate, not permission to modify a router. No package transfer/install, feed refresh, service restart, UCI edit, firewall reload, network change or firmware operation is authorized here. A separate explicit approval is required for one exact transaction.

## 1. Current candidate identity

- Repository: arafatrahmanzami/luci-app-openlink
- Branch: release-candidate/mipsle-20261129
- Last branch commit checked: e0bc478b76cf1d046273327557c3e91cfbbe5126
- PR #1: draft/open, base main, unmerged. Keep main unchanged.
- Package revisions on that branch commit: backend r32, LuCI r38, convenience meta r15.
- Source validation run 47377416471: passed (Go tests/vet, govulncheck, shell/BinAuth/theme/sysupgrade, Lua 5.1 syntax, LuCI transaction tests, tracked JSON, MIPSLE smoke build).
- Focused X-WRT 26.10 APK build run 47377416573: still in progress at last verification. SDK download and target/ABI checks passed; pinned feed/host-tool preparation was active. There is no artifact for r32/r38/r15 yet.
- Last built/inspected baseline: backend r31, LuCI r37, meta r14; artifact 15847289934, 3,319,642 bytes, bundle SHA-256 7fb6b157954a6e31b42209cc9e664191cae912c463eac8c1d72c5a103b7d895d. This artifact is unsigned and does not certify r32/r38/r15.

The build target is X-WRT 26.10 ramips/mt7620, mipsel_24kc, MIPSLE soft-float, musl and APK packaging. Do not use IPK tooling for this build or substitute a different ABI. Public CI packages are unsigned.

## 2. Mandatory gates before any router transaction

1. **Keep recovery material intact.** Preserve the two existing off-device archives, old rollback packages, historical CI artifacts, diagnostics and signing material. Do not overwrite, clean or repackage them.
2. **Private credential backup.** The configuration archive does not include /etc/openlink/credential.key. Before a future transaction, make a separate read-only copy of this key into private PVE storage; directory mode 0700, file mode 0600. Compare hashes privately without printing or sharing the key or its hash.
3. **Fresh read-only inventory.** Collect current board/release/source, kernel, target/profile, architecture priority, libc, APK version/variant, installed OpenLink/OpenNDS/dependencies, trusted-key filenames/fingerprint, service state, conffile hashes, overlay and tmpfs space. Do not infer current state from November 30 output.
4. **Complete the matching package build.** Require all three r32/r38/r15 APKs, archive integrity, APK 3.0.2-r5 compatibility-reader success, metadata/dependency floor checks, MIPS soft-float ELF bounds, payload manifests and checksums.
5. **PVE signing and host verification.** Sign separate copies of the exact current APKs with the firmware-matched key. Verify those exact copies with normal host verification. Preserve unsigned originals.
6. **Router trust verification.** Transfer only the newly verified signed copies after all earlier gates; verify each exact file on the router with its normal trusted-key store. Never use an untrusted-verification override.
7. **Rollback verification.** Recheck the existing backend r19 and LuCI r23 rollback package hashes, metadata and signatures; preserve them.
8. **Forward and reverse simulation.** Confirm the exact offline-only simulation command syntax using the router's own APK version. Simulate upgrade and downgrade with the exact files. Reject unexpected removals, package changes or dependency conflicts.
9. **Storage and recovery.** Measure current overlay and tmpfs and estimate package replacement plus transaction scratch space. Prepare an independent recovery path and interruption plan.
10. **Separate explicit authorization.** Only after all evidence above is reviewed should one exact package transaction be considered.

## 3. Current runtime/security blockers

The current LuCI transaction source stages the OpenLink zone with ACCEPT policies and an explicit router-access rule for DNS/DHCP/web/FAS ports. OpenNDS has its own client-to-router enforcement. Inspect actual installed OpenNDS 11.2 UCI and fw4/nftables chains before deciding which policies can be narrowed. Do not enable users_to_router_passthrough as a shortcut.

The optional management-only HTTPS listener is implemented but disabled by default and manually configured through UCI. When enabled, HTTP /admin/ routes are blocked while FAS/portal routes remain on HTTP port 7891. The listener has no LuCI configuration form and its certificate trust/lifecycle and MIR3 runtime behavior are not yet accepted. When disabled, management is still HTTP and has no transport encryption.

Additional source/runtime boundaries:
- The current nftables quota table maps each active IPv4 client to one named quota. Data exhaustion blocks traffic but does not guarantee immediate OpenNDS deauthentication or portal re-prompt.
- Daily/monthly customer quotas are not implemented; do not treat stored fields or kernel packet drops as a period-reset/accounting design.
- OpenNDS 11.2 exposes a global authenticated idle timeout; voucher Duration is maximum session duration, not a per-voucher idle timeout.
- The payment order layer has no registered provider adapter, public callback listener, customer checkout or automatic voucher fulfillment. Orders must not be described as settled from an unverified callback.

The remaining MIR3 acceptance matrix includes voucher lifecycle/device binding, Trial/Provider Pass expiry and quota/re-prompt behavior, save latency/CPU, firewall idempotency, DHCP/DNS/guest isolation/WAN/IPv6, dashboard counts, all themes on mobile captive assistants, reboot recovery and CPU/RAM/flash/concurrency on the 128 MB MIR3.

## 4. Protected router and data state

The last reported router baseline is historical: Xiaomi Mi Router 3 xiaomi,miwifi-r3; X-WRT snapshot r0-d4ebb18; kernel 6.18.55; ramips/mt7620; mipsel_24kc; musl; APK 3.0.5-r4 OpenSSL; OpenNDS 11.2.0-r1; last reported OpenLink backend r19 / LuCI r23. No fresh router inventory has been collected for this candidate. No changes have been made to the live router.

The existing backups must remain unchanged:
- openwrt-config-backup-20261130.tar.gz — recorded SHA-256 96b739d93152a2db69ac479dc62d261dc6e62dcc9af517e390d2cc162de54384
- openlink-data-backup-20261130.tar.gz — recorded SHA-256 4a25daf89247969642e0e5f58f2a4659dd5f515867246b8204676cc275861746

The config archive lacks /etc/openlink/credential.key. Keep a separate private copy before any future operation. Do not print its contents or hash.

## 5. Operational rule

Until all gates are closed and one exact action is separately authorized:
- Keep the MIR3 untouched.
- Keep main untouched and PR #1 draft/open/unmerged.
- Do not install/downgrade/transfer packages, refresh feeds, restart services, edit UCI, reload firewall or change network/wireless configuration.
- Preserve every backup, rollback package, diagnostic archive, old artifact and private signing key.

**Build evidence is not runtime certification; a signature is not router trust verification; solver simulation is not installation; installation is not acceptance.**

## Historical audit trail


The sections below preserve previous router snapshots, package sets and testing notes. Package revisions, hashes, storage figures and readiness statements in those sections are historical and must not override the current r23/r28/r4 status above.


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
