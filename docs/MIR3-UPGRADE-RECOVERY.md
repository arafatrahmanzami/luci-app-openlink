# MIR3 candidate package audit and recovery runbook

> **STATUS: FINAL BUILD AND PVE SIGNATURE VERIFICATION PASSED; ROUTER TRUST, FRESH INVENTORY AND TRANSACTION PREFLIGHT PENDING — NOT AUTHORIZED FOR INSTALLATION.**
>
> Keep the MIR3 unchanged. No installation, upgrade, downgrade, feed refresh, service restart, UCI edit, firewall reload, network change or firmware operation is authorized by this runbook. A separate explicit approval is required for any router package transaction.

## 1. Active candidate and branch controls

- Repository: `arafatrahmanzami/luci-app-openlink`
- Candidate branch: `release-candidate/mipsle-20261129`
- Candidate source commit: `08529588eae6dd4b6a9484e1dfcd1e6a20a243d8`
- PR #1: [draft/open, base `main`, unmerged](https://github.com/arafatrahmanzami/luci-app-openlink/pull/1). Keep it draft/open/unmerged; do not modify `main`.
- Source validation run #47009802424 passed.
- Final MIR3 package run [#47009802425](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47009802425) completed successfully; all build and collection steps passed.

## 2. Final CI artifact and PVE-signed copies — verified

- GitHub artifact ID: `15674197372`; artifact name: `openlink-xwrt-26.10-ramips-mt7620-apk-packages-experimental`.
- Outer ZIP SHA-256: `e1bfb1213f5f927a115c151d085135c835b333f9b9e204f47a0cea9e87c13580`; it matches GitHub's artifact digest and passed ZIP integrity testing.
- Inner tar SHA-256: `6ed5818b22b89f45126e3743bcf73220ae9cc07b8aed3bc40663729dd7f2f039`; all entries in its `SHA256SUMS` file passed.
- Toolchain: X-WRT 26.10 `ramips/mt7620`, `mipsel_24kc`, MIPSLE soft-float, musl, GCC 15.3.0, APK 3.0.5-r4 OpenSSL packager, Go 1.27.4. SDK archive SHA-256: `dd9bbe793e011ca17d5e534757cf5815cd0df53bd842d6c48fc0cac670584806`.
- APK 3.0.2-r5 was used only as a compatibility reader for metadata/extraction inspection. It did not sign or install packages.

| Package | Version | Architecture | SHA-256 |
|---|---:|---|---|
| `openlink-portal` | `1.0-r23` | `mipsel_24kc` | `5f5125ff06cad4b798be3e474013e15abee153adbb133cc6313915aff7f90f4c` |
| `luci-app-openlink` | `1.0-r28` | `mipsel_24kc` | `e0eb15a65cb9903b2e67b71732b4cdf387228976264b66c81ae04625fa43f663` |
| `luci-app-openlink-captive-portal` | `1.0-r4` | `noarch` | `171a494a22ae9c467afba4cd2077a374e7f19ed14799a97601da30f7cc225b14` |

Required version floors are present in APK metadata: LuCI r28 requires backend `>=1.0-r23`; meta r4 requires LuCI `>=1.0-r28` and backend `>=1.0-r23`. The backend requires OpenNDS `>=11.2.0-r1`.

The backend ELF is 8,231,156 bytes, SHA-256 `759bbbee09975c6db031aca4f247897add743a077b86f8cb288363bf1b4038d8`; readelf confirms ELF32 LSB MIPS32 and soft-float. The strict build gate confirms executable type/machine, PT_LOAD bounds, section-table bounds and string-table bounds; the report has no readelf warnings/errors. The build log confirms `STRIP="mipsel-openwrt-linux-musl-strip --strip-all"` was active for `voucher_server`, avoiding the defective `sstrip -z` path.

The backend r22 artifact from run #137 is rejected for an out-of-bounds section-name table. The r23/r27/r3 run-138 artifact is superseded because the dependency metadata was too permissive. Do not sign or install those earlier sets.

### PVE signature verification — passed

The user signed separate copies of the three exact run-139 APKs on PVE using the private key whose DER public fingerprint matches the previously recorded MIR3 trust anchor. All three normal `apk verify` checks returned `OK` with an isolated key directory containing the matching public key. No `--allow-untrusted` override was used during verification. `adbdump` confirmed a signature block for each package. The unsigned originals remain unchanged.

PVE output directory:
`~/openlink-release-candidate/run139-20261203/signed-retry-20261203/`

| Signed package | SHA-256 |
|---|---|
| `openlink-portal 1.0-r23` | `408b56b247f11e29921cdfeb3d6e3838af5ec21e9cfec48a070a556f8adb48a5` |
| `luci-app-openlink 1.0-r28` | `5e7b58593d76b1afcbd78a4516cce22fc2f2015abb4c435b938debd7af77168a` |
| `luci-app-openlink-captive-portal 1.0-r4` | `6e1baee1c8da4ed21cca49705a8d9d339aa320a890fa7f4065dac1d899daeca8` |

The earlier failed signing attempt under `signed/` is retained for audit only; do not use those files. The public-key file used for PVE verification was copied to a dedicated directory as `public-key.pem`. Private-key bytes were not shared.

## 3. Signing identity and signature status

The user supplied read-only PVE output on 2026-12-03:
- Local `private-key.pem` permissions: `600`; `public-key.pem`: `644`.
- Both the private-key-derived public key and the public-key file have DER SHA-256 fingerprint `28b3a1efc5a2c56428dce0d5057c11a2f4ca8bbf623f6d0fa92415278139e7c6`, matching the previously recorded MIR3 firmware trust fingerprint.
- PVE signer reports `apk-tools 3.0.5`.

This validates the key-pair identity only. The final r23/r28/r4 candidate files have **not yet been signed** or verified. Never upload or display the private key. Verify signed output with normal trusted-key verification; do not use an untrusted override for signature verification or installation.

## 4. Required gates before any router transaction

1. **Completed on PVE:** the three exact packages were signed into a separate output directory; unsigned originals were preserved; signed SHA-256 values were recorded; normal signature verification and signature-block inspection passed.
2. Obtain a fresh read-only MIR3 inventory: board/release/source, kernel, target/profile, ABI/architecture priority, libc, APK tool version/variant, installed packages, OpenNDS and dependencies, trusted-key filenames/fingerprint, service state, conffile hashes, overlay and tmpfs capacity.
3. **Backup hashes rechecked on PVE:** configuration archive `96b739d93152a2db69ac479dc62d261dc6e62dcc9af517e390d2cc162de54384` and OpenLink `/data` archive `4a25daf89247969642e0e5f58f2a4659dd5f515867246b8204676cc275861746` both match. The configuration archive membership check returned **MISSING** for `/etc/openlink/credential.key`. Copy that existing file separately from the router to a private PVE directory using a read-only transfer; enforce local directory/file permissions `0700`/`0600`; compare its checksum locally against the router without printing or sharing key bytes; preserve both original archives unchanged.
4. Recheck the exact r19/r23 rollback APK files, hashes and normal signature trust. Preserve every existing backup, rollback package, diagnostic archive and old CI artifact.
5. After the fresh inventory and backup checks, stage only the exact PVE-verified signed r23/r28/r4 files and verify each with the router's normal trusted-key store. Then use the router's native APK 3.0.5-r4 in offline/simulation-only mode to prove the forward upgrade plan and reverse rollback plan. Confirm there are no unexpected package removals, unrelated changes or dependency conflicts. Confirm the exact simulation syntax from the device's `apk --help`; do not guess it.
6. Compare candidate installed-size delta and scratch-space requirements with a fresh read-only storage report. Old overlay/tmpfs readings are historical, not current.
7. Review all evidence and obtain separate explicit approval for one exact transaction. Signing and successful simulation are not installation authorization.

### Preserved recovery material

- Configuration backup SHA-256: `96b739d93152a2db69ac479dc62d261dc6e62dcc9af517e390d2cc162de54384`.
- Separate OpenLink `/data` backup SHA-256: `4a25daf89247969642e0e5f58f2a4659dd5f515867246b8204676cc275861746`.
- Historical rollback backend r19 SHA-256: `a221b925882ff31ba039c30f292b43a936f546a0616506acb4e7bd48b42b9095`.
- Historical rollback LuCI r23 SHA-256: `86b6228324e8da0b4154a893f09ce95a9b785383c5a2b4d20b4d69bac89624a3`.

The PVE check confirmed `/etc/openlink/credential.key` is **absent** from the November 30 configuration archive. That gap is not yet closed: a separate read-only copy from the router to private PVE storage is required, followed by a local checksum comparison. Do not print, paste, attach or upload the key. The backups are sensitive; keep all copies private and retain them until the release candidate's portal and voucher acceptance tests pass.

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
