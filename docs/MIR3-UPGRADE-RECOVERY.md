# MIR3 candidate package audit and recovery runbook — current checkpoint 2026-12-03

> **STATUS: r25/r29/r6 package build and independent archive audit passed; packages are unsigned. The live router remains untouched and installation is not authorized.**
>
> The historical r23/r28/r4 signing results recorded below are superseded. Do not transfer or install those older package files as a substitute for the current r25/r29/r6 candidate.
>
> No installation, upgrade, downgrade, feed refresh, package transfer, service restart, UCI edit, firewall reload, network change or firmware operation is authorized by this runbook. A separate explicit approval is required for any exact router transaction.

## 1. Current candidate identity

- Repository: arafatrahmanzami/luci-app-openlink
- Branch: release-candidate/mipsle-20261129
- Package source commit: b91226e8348dbd08045cdadce7db15311ca2a2f9
- PR #1: draft/open, base main, unmerged. Keep main unchanged.
- Source validation run #656 (47152976453): success.
- X-WRT package build run #159 (47152976465): success.
- Artifact ID: 15751965533.
- Outer ZIP SHA-256: 33031ea329b463caee4e14dd265eebf7618949d35affd23eb0547bbbe34ed239.
- Inner tar SHA-256: 097bfb84389962da33690e4ece207742a76a49b70b8da217d3810238bef21a50.
- Every entry in the inner SHA256SUMS manifest passed; the three package APK hashes are independently listed below.

| Package | Version | Architecture | SHA-256 |
|---|---|---|---|
| openlink-portal | 1.0-r25 | mipsel_24kc | a943599168eedd324df21847102fbe45dcfae3825d02a97b9fe878be8629e60f |
| luci-app-openlink | 1.0-r29 | mipsel_24kc | 511a0d70b89bb35e8c024b178b4498783ee888d2ddd7d9b422bca37cf39072fc |
| luci-app-openlink-captive-portal | 1.0-r6 | noarch | 4fee381a83a6666cb70936a9ad4e600424f0ea1f628ef60d2bbc69df8f3bcfea |

The package build uses X-WRT 26.10 SDK ramips/mt7620, mipsel_24kc, MIPSLE soft-float, musl, GCC 15.3.0 and APK 3.0.5-r4 OpenSSL. The CI packages are unsigned. The older signed r23/r28/r4 copies are not valid substitutes.

## 2. Mandatory gates before any router transaction

1. **Private credential backup:** from the PVE host, make a separate read-only copy of /etc/openlink/credential.key into a private directory; directory 0700, file 0600. Compare the router and local file hashes privately. The November 30 configuration archive does not contain this file. Do not print/paste/upload the key bytes or checksum. Preserve the config and /data archives unchanged.
2. **Fresh read-only inventory:** collect current board/release/source, kernel, target/profile, architecture priority, libc, APK version/variant, installed OpenLink/OpenNDS/dependencies, trusted-key filenames/fingerprint, service state, conffile hashes, overlay and tmpfs space. Do not infer current state from November 30 output.
3. **PVE signing:** sign separate copies of the exact r25/r29/r6 APKs with the firmware-matched key. Verify with the matching public key using normal apk verify. Keep unsigned originals and older signed/failed attempts.
4. **Router trust verification:** transfer only the newly PVE-verified signed copies after the backup and fresh inventory; verify each exact file on the router with its normal trusted-key store and compare exact hashes. No untrusted override.
5. **Rollback verification:** recheck the existing backend r19 and LuCI r23 rollback package hashes, metadata and signatures; preserve them.
6. **Forward and reverse simulation:** with the router's own APK version, confirm the exact offline-only simulation command syntax first. Simulate the planned upgrade using the exact signed r25/r29/r6 files and separately simulate downgrade to the preserved r19/r23 packages. Reject unexpected removals, package changes or dependency conflicts.
7. **Storage:** measure current overlay and tmpfs and assess actual package replacement plus transaction scratch needs. Old free-space figures are historical.
8. **Explicit transaction approval:** only after all evidence above is reviewed should a separate approval for one exact package transaction be considered.

## 3. Current runtime/security blockers

The LuCI transaction currently stages the OpenLink zone with input/output/forward ACCEPT policies and an explicit router-access rule for TCP/UDP 53, 67, 80, 443, 2050 and 7891. The first-boot setup also configures OpenNDS users-to-router access to local FAS TCP 7891. OpenNDS has its own client-to-router enforcement; inspect the actual installed v11.2 UCI and active fw4/nftables chains before deciding which policies can be narrowed. Do not enable users_to_router_passthrough as a shortcut.

The admin UI and APIs reject direct peers in the configured guest subnet, but they still use the shared Go HTTP listener on port 7891. HTTP does not encrypt login requests or session cookies. A separate management-only HTTPS endpoint/interface with an understood certificate trust path remains a release security gate. The guest-subnet filter does not block other router services such as LuCI or SSH.

The remaining live acceptance tests include voucher lifecycle and device binding, Trial/Provider Pass save CPU and expiry/re-prompt behavior, quota persistence/exhaustion/deauthentication, repeated-save firewall idempotency, DHCP/DNS/guest isolation/WAN/IPv6, dashboard counts, all five themes on mobile captive assistants, reboot recovery and CPU/RAM/flash/concurrency on the 128 MB MIR3. See docs/STATUS-2026-12-03.md.

## 4. Router status

The last reported router baseline is historical: Xiaomi Mi Router 3 xiaomi,miwifi-r3; X-WRT snapshot r0-d4ebb18; kernel 6.18.55; ramips/mt7620; mipsel_24kc; musl; APK 3.0.5-r4 OpenSSL; OpenNDS 11.2.0-r1; last reported OpenLink backend r19 / LuCI r23. No fresh router inventory has been collected for the current package set. No router changes were made during this audit.

The existing config backup SHA-256 is 96b739d93152a2db69ac479dc62d261dc6e62dcc9af517e390d2cc162de54384. The separate OpenLink /data archive SHA-256 is 4a25daf89247969642e0e5f58f2a4659dd5f515867246b8204676cc275861746. Both must remain untouched. The config archive lacks /etc/openlink/credential.key; the separate private copy is still required. Previously reported rollback package hashes: backend r19 a221b925882ff31ba039c30f292b43a936f546a0616506acb4e7bd48b42b9095; LuCI r23 86b6228324e8da0b4154a893f09ce95a9b785383c5a2b4d20b4d69bac89624a3. Recheck them before use.

## 5. Operational rule

Until all gates are closed and a specific action is separately authorized:
- Keep the MIR3 untouched.
- Keep main untouched and PR #1 draft/open/unmerged.
- Do not install, downgrade, transfer packages, refresh feeds, restart services, edit UCI, reload firewall or change network/wireless configuration.
- Preserve every backup, rollback package, diagnostic archive, old CI artifact and private signing key.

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
