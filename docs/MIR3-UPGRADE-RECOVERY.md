# MIR3 candidate package audit and recovery runbook

> **STATUS: PREPARED FOR FURTHER VERIFICATION — NOT AUTHORIZED FOR INSTALLATION.**
>
> This is the authoritative runbook for the current candidate. Do not execute an install, upgrade, downgrade, feed refresh, service restart, UCI edit, firewall reload, network change, or firmware operation from this document. The MIR3 must remain unchanged until all gates below are closed and the user separately authorizes a specific transaction.

## 1. Current candidate identity

- Repository: `arafatrahmanzami/luci-app-openlink`
- Candidate branch: `release-candidate/mipsle-20261129`
- Pull request: [#1 — draft/open; base `main`](https://github.com/arafatrahmanzami/luci-app-openlink/pull/1)
- `main` remains the base and must not be changed.
- Current source package set: backend `openlink-portal 1.0-r22`, LuCI `luci-app-openlink 1.0-r27`, convenience meta-package `luci-app-openlink-captive-portal 1.0-r3`.
- Source-only correction: the checked-Apply confirmation controller now accepts `bangla-business`; the theme regression script now checks that controller boundary; LuCI package release was incremented from r26 to r27 because the controller is packaged.
- Current source commit chain includes:
  - `bd9fdd8b0143d4ef98bfb3c20a719407cdb08505` — controller allowlist fix.
  - `ab89c7a9bf5ce5f2e6786665eae3802438311c57` — regression test covering confirmation allowlist.
  - `0092d012105647c3d09f0994111dce18da5c34cf` — LuCI package release bump to r27.
- Re-read the branch head before any future package build or router operation.

## 2. Build evidence and superseded artifacts

The successful run-15 X-WRT 26.10 matrix built 18/18 target jobs, including `ramips-mt7620`, from source commit `f076c7f2234776aa465051b25cff41e8eda90619`. Its MIR3 artifact was:

- Artifact: `openlink-xwrt-26.10-ramips-mt7620-apk-packages-experimental`
- Artifact ID: `15548571115`
- Outer ZIP SHA-256: `c2732a3841006776bfe622f9398b84c61eedf3b7bbd0b4acb68bad869333b4e0`
- Build toolchain: X-WRT 26.10, `ramips-mt7620`, APK 3.0.5-r4 host packager, Go 1.27.4, CGO disabled.
- The run-15 backend was built with SDK-derived target settings; build records and workflow inspection report Linux/MIPS little-endian, `GOARCH=mipsle`, `GOMIPS=softfloat`, static MIPS32, matching the reported MIR3 `mipsel_24kc` target.

**Important:** run 15 produced backend r22 / LuCI r26 / meta r3. The r26 LuCI package is now **superseded** because the post-build source audit found and fixed the missing Bangla Business entry in the checked-Apply controller. The corrected LuCI source is r27. Run 15 remains valid historical evidence for the backend r22 and meta-package build process, but its three-package set is not the current installation candidate.

The r27 source change has not yet been rebuilt into an APK. Its PR validation has not yet been observed after the fix. Do not use the r22/r26/r3 files in `openlink-sign-audit-run15/signed-test` as an installation set.

Public CI artifacts are unsigned. Any future signed candidate must be produced using the MIR3's firmware trust domain, checked locally, and verified by the actual router's normal `/etc/apk/keys` trust store without an untrusted override. Do not share the private signing key or its contents.

## 3. Last reported MIR3 baseline — must be rechecked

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

The November 30 configuration backup predates the r22 sysupgrade keep rule. Do **not** assume it contains `/etc/openlink/credential.key`. Before any future package or sysupgrade operation, perform a read-only archive-member check that prints only whether the path is present; never print or paste the key bytes.

If the key is absent from the old archive, create a separate root-only backup, copy it to the private desktop backup location, and verify its checksum there. Do not attach it to chat or upload it to GitHub. Keep the separate `/data` archive as well.

### Last-known-good package pair

The earlier r19/r23 rollback archives were reported as staged on the router and accepted by its normal trust store:

- backend r19 SHA-256: `a221b925882ff31ba039c30f292b43a936f546a0616506acb4e7bd48b42b9095`
- LuCI r23 SHA-256: `86b6228324e8da0b4154a893f09ce95a9b785383c5a2b4d20b4d69bac89624a3`

Preserve those packages and independently recheck their hashes/signatures during any future maintenance session. The previous r21/r25 forward candidate packages and their old commands are historical only and must not be reused.

## 6. Outstanding verification gates

No current r22/r27/r3 package set is approved for installation. The following gates remain:

1. **Build:** obtain the new focused MIR3 APK build for backend r22 / LuCI r27 / meta r3, built from the corrected release-candidate source; confirm successful source CI including the updated theme-allowlist script.
2. **Artifact integrity:** verify the exact downloaded bundle digest, ZIP/gzip integrity, inner package checksums and all extracted payload checksums. Keep the original artifact and previous run-15 files unchanged.
3. **Package metadata and ABI:** inspect all three new APK control records, versions, architecture, dependencies, installed-size data, conffile metadata and package scripts. Inspect the backend ELF header/attributes and exact Go build variables; do not infer the complete ABI from the `file` description alone.
4. **Signing and trust:** sign the exact r22/r27/r3 files with the matching MIR3 key, verify them with the host tool, transfer only after that check, and verify each exact file on the router using its normal trusted key directory. Never bypass signature verification.
5. **Fresh router inventory:** recheck board/release, target, architecture priority, APK variant/version, installed OpenLink/OpenNDS/dependency packages, trusted key fingerprints, current service state, conffile hashes and free overlay/tmpfs.
6. **Backups:** reconfirm off-device configuration and `/data` archives by hash; resolve and separately protect the credential key if it is absent from the November 30 archive.
7. **Forward simulation:** run a network-disabled, simulation-only transaction on the router with the exact three signed r22/r27/r3 files. The plan must show only the intended backend/LuCI upgrades and meta-package installation, with no unexpected removals, changes or conflicts.
8. **Rollback plan:** validate that the r19/r23 package files match the installed package family and trust domain. The reverse downgrade path and recovery from a failed/partial transaction are not yet proven by the previous forward simulation.
9. **Storage:** the earlier reported free-space numbers are not peak transaction-space measurements. Assess the new package installed-size delta and conservative working-space requirement before any transaction.
10. **Explicit authorization:** only after the preceding evidence is reviewed may a separate, explicit approval for one exact router transaction be considered.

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
