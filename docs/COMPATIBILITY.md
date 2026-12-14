# Current authoritative status — 2026-12-14

> This section is the current release/install checkpoint. Historical sections below retain earlier package hashes, signatures and inventories for audit only. Do not reuse old package files or signatures.

## Current candidate source and CI evidence

- Repository/branch: `arafatrahmanzami/luci-app-openlink`, `release-candidate/mipsle-20261129`.
- Payment source/test checkpoint: `14d683b6c71b2aa118bb822c321c9d57bb51129e`. PR #1 remains open/draft/unmerged; `main` remains `73297e567a113397b43ff02d10fb7844c695c23b`.
- Exact-head source/MIPSLE validation passed in [run #2390](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49215627079). Payment-broker unit/security tests, including PortPos and aamarPay checkout/status regressions, passed in [run #923](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49215627203).
- Current package recipes: backend r90, LuCI r82, meta-package r63. LuCI requires backend `>=1.0-r90`; meta requires LuCI `>=1.0-r82` and backend `>=1.0-r90`.
- The r89/r81/r62 artifact [#16694348540](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49156508072/artifacts/16694348540) passed APK 3.0.5-r4 and APK 3.0.2-r5 metadata/extraction, MIPSLE ELF bounds, dependency floors and internal checksums, but predates PortPos and aamarPay. The matching r90/r82/r63 bundle must now be built and independently inspected. Public CI APKs remain unsigned experimental outputs.
- Historical r78 baseline hashes: backend `5d2119381adc9f072f7809d7f4434f8f4d4678f141e560ece0362a9f9bf0e2c8`; LuCI `bcde50fe6bad2cd758d891552a6480890d8460e5b8c01f991aff0d59a2db97f0`; meta-package `9146fb18cb738d12f284da497ebdea021d56aaca4221833407ed02ec58595697`. Historical outer ZIP SHA-256: `c1ef6547b32da7c07dee3f5d4c57ce98541d86cafdc5fd2776f03d7b982d7d2d`; inner tar.gz SHA-256: `d4ae1e4334032b5dbce0d6b4b829cbd87698755d9101a7ff94513bb987fe9c87`. These digests identify the r78 baseline only.
- Public CI package signing is disabled. CI APKs are unsigned experimental outputs, not approved for installation.

## Current identity and privacy implementation

- Browser only remains the default device-identity policy; OpenNDS-observed MAC and conflict-safe Browser + MAC resolution are selectable alternatives.
- Risk-based Hybrid supports separately configured, default-off required SMS OTP, Google OIDC and Meta/Facebook Login proofs for voucher, Free Trial and Provider Pass access. Provider proofs are bound to the current FAS session, IP and OpenNDS-observed MAC. Google/Facebook bindings are site-keyed digests, not raw account details.
- Optional DHCP and coarse browser-environment signals require guest consent and are weak administrator-review evidence only. They never authenticate, grant/deny access or auto-merge device records. DHCP data stays RAM-only for at most ten minutes before consent; saved weak digests expire after seven days.
- The guest can withdraw weak-signal consent and delete per-device weak-signal records even after the operator disables collection or changes mode. Required provider factors are not silently waived if the operator changes away from Risk-based Hybrid; access stays blocked until corrected.
- Google/Facebook OAuth fails closed unless the installed dnsmasq has nftset support and the OpenNDS FQDN/port walled garden includes provider assets and the hosted broker origin. The helper that adds/removes only its own entries is explicit and reversible, never run during package installation.
- Provider credentials and callback URLs are not provisioned. Live Twilio, Google and Meta account flows have not been exercised; these factors remain off by default until the authorized deployment operator configures and tests the hosted broker. Phone/account verification proves control of that phone/account, not immutable physical-device identity.

## MIR3 inventory and compatibility

The last supplied read-only router inventory was dated 2026-12-07. It reported Xiaomi Mi Router 3 (`xiaomi,miwifi-r3`), X-WRT/OpenWrt snapshot `r0-d4ebb18`, target `ramips/mt7620`, kernel `6.18.55`, musl, `/etc/apk/arch=mipsel_24kc`, APK 3.0.5 and installed variant `apk-openssl 3.0.5-r4`; `apk --print-arch` reported `mipsel`, a discrepancy that remains recorded. Installed OpenNDS was 11.2.0-r1. Refresh this inventory read-only before any install decision.

The pinned SDK is `x-wrt-sdk-26.10_b202611201234-ramips-mt7620`. The successful r87 build [#2309](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49090481194) recorded `kernel.version=6.18.64~3184648b45779bbd00eb79855ba7b3a3-r1` and an SDK `kmod-nft-bridge 6.18.64-r1` package with the exact matching kernel dependency. Its `.vermagic` string was not exposed in captured module strings. OpenLink's quota implementation uses only `inet openlink_quota`; no bridge-family rules are installed. The direct `kmod-nft-bridge` dependency was removed in backend r89 and remains absent from r90; the package workflow asserts the backend APK does not pull it. The backend still requires `nftables-json`; its `kmod-nft-core` dependency must already be satisfied by the MIR3's installed kernel-matched stack. A fresh router inventory and offline solver must prove no kernel-module upgrade/replacement is proposed. Do not install 6.18.64 SDK kernel modules on the supplied 6.18.55 router.

Release references: [X-WRT 2026-11-05](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611050153), [pinned X-WRT 2026-11-20 release](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611201234), and [X-WRT 2026-11-29](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611291019).

Current recipe dependency summary:
- Backend: `ca-bundle`, `curl`, `jsonfilter`, `libc`, `nftables-json`, `opennds>=11.2.0-r1`.
- LuCI: `jshn`, `jsonfilter`, `libc`, `luci-base`, `luci-compat`, `openlink-portal>=1.0-r90`, `rpcd-mod-file`, `rpcd-mod-ucode`, `uci`, `ucode-mod-fs`, `ucode-mod-ubus`, `ucode-mod-uci`.
- Meta-package: `luci-app-openlink>=1.0-r82`, `openlink-portal>=1.0-r90`, `curl`, `libc`, `opennds`.

The last supplied inventory reported 27,656 KiB free overlay; `MemAvailable` samples of 12,488 KiB and 8,480 KiB in separate observations; no swap; and an existing `voucher_server` of 8,040 KiB on disk and RSS 5,012 KiB. These are dated observations, not current measurements. Candidate runtime RSS and peak transaction scratch space remain unmeasured.

## Signing, solver and deployment status

Before any installation decision:
1. After building and inspecting the r90/r82/r63 bundle, an appropriately authorized adult business representative must sign those exact APKs on the approved build host with the firmware-trusted key. Never upload, print or commit private-key material.
2. Verify the signed files with the host key store and actual router `/etc/apk/keys`; record signed-file hashes.
3. Use the exact current `/etc/apk/db/installed` and `/etc/apk/world` to run normal-trust offline forward and reverse solver simulations with networking disabled and no feed refresh.
4. Confirm the installed `nftables-json`/`kmod-nft-core` stack satisfies the backend dependency and the solver proposes no kernel-module upgrades or replacements. Do not install any SDK 6.18.64 kernel module on the supplied 6.18.55 router.
5. Measure transaction temporary space, net installed-space delta and candidate runtime RSS/CPU on the MIR3.
6. Prepare an explicit service interruption, recovery and rollback plan. Keep all backups and rollback archives intact.

No candidate package has been transferred to or installed on the live router. No router UCI, firewall, network, wireless, feed, service, reboot or sysupgrade change has been made.

## OpenNDS policy compatibility

- Issue [#778](https://github.com/openNDS/openNDS/issues/778) was implemented by commit `b70fdc9` after the v11.2.0 release and is present in the 12.0.0beta line. The last supplied MIR3 inventory reports 11.2.0-r1; exact X-WRT backport status is unverified. Check the installed binary or exact vendor package source before relying on per-client idle timeout; when unsupported, the global timeout applies.
- Issue [#779](https://github.com/openNDS/openNDS/issues/779) remains open; maintainers do not plan native calendar-aware daily/monthly accounting. OpenLink's recurring quota ledger/reservation/settlement implementation is present in candidate source, but actual restart, boundary and captive re-prompt behavior still require controlled MIR3 acceptance.

## Remaining runtime/business acceptance blockers

Free Trial Save latency/CPU and duration/re-prompt behavior, duplicate firewall entries and guest isolation, full voucher/trial/pass runtime behavior, mobile portal/theme behavior, CPU/RAM/flash headroom, reboot recovery and rollback all require controlled MIR3 testing. SSLCOMMERZ and direct bKash adapters have source/mock tests but no genuine merchant sandbox acceptance; the hosted broker is not provisioned with merchant credentials. SSLCOMMERZ hosted filtering now exposes documented mobile-banking, internet-banking, card-group and named-channel options; account-level activation and settlement remain unverified. Direct Nagad/Rocket adapters are not implemented. Bangla QR automation requires an acquirer/PSP/PSO-issued merchant API. Google Pay requires an enabled PSP and merchant/domain approval; Apple's published country list does not include Bangladesh. Merchant contracts, credentials and onboarding remain outside the public repository.

See [current implementation status](IMPLEMENTATION-STATUS-2026-12-07.md), [release checklist](RELEASE_CHECKLIST.md), [MIR3 recovery runbook](MIR3-UPGRADE-RECOVERY.md), [quota architecture](QUOTA-ARCHITECTURE.md), and [device identity policies](DEVICE-IDENTITY-POLICIES.md).


# Historical checkpoint — 2026-12-03 (superseded)

> This dated section is retained for traceability. It is not the current package, CI or installation-readiness checkpoint. Historical artifacts and router checkpoints are retained for traceability; do not reuse old package paths, hashes, or commands as current instructions.

## Current source and build

- Candidate repository: `arafatrahmanzami/luci-app-openlink`; branch: `release-candidate/mipsle-20261129`; source commit: `08529588eae6dd4b6a9484e1dfcd1e6a20a243d8`.
- Source validation run #47009802424 passed. It includes Go format/test/vet, govulncheck, shell/BinAuth/theme/sysupgrade checks, Lua 5.1 syntax, LuCI transaction tests, JSON validation and MIPSLE smoke compilation.
- Final MIR3 package workflow run [#47009802425](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47009802425) completed successfully. All 13 build/collection steps passed.
- Artifact ID: `15674197372`; name: `openlink-xwrt-26.10-ramips-mt7620-apk-packages-experimental`; size: 3,153,166 bytes.
- Downloaded outer ZIP SHA-256: `e1bfb1213f5f927a115c151d085135c835b333f9b9e204f47a0cea9e87c13580` (matches GitHub artifact digest). Inner tar SHA-256: `6ed5818b22b89f45126e3743bcf73220ae9cc07b8aed3bc40663729dd7f2f039`. ZIP integrity and all entries in the inner `SHA256SUMS` manifest passed.
- Build SDK: X-WRT 26.10 `ramips/mt7620`, `mipsel_24kc`, MIPSLE soft-float, musl, GCC 15.3.0, APK 3.0.5-r4 OpenSSL packager; Go 1.27.4. SDK archive SHA-256: `dd9bbe793e011ca17d5e534757cf5815cd0df53bd842d6c48fc0cac670584806`. The APK 3.0.2-r5 binary was used only as a compatibility reader for metadata/extraction checks; it did not sign or install anything.

## Final unsigned CI package set

| Package | Version | Architecture | SHA-256 |
|---|---:|---|---|
| `openlink-portal` | `1.0-r23` | `mipsel_24kc` | `5f5125ff06cad4b798be3e474013e15abee153adbb133cc6313915aff7f90f4c` |
| `luci-app-openlink` | `1.0-r28` | `mipsel_24kc` | `e0eb15a65cb9903b2e67b71732b4cdf387228976264b66c81ae04625fa43f663` |
| `luci-app-openlink-captive-portal` | `1.0-r4` | `noarch` | `171a494a22ae9c467afba4cd2077a374e7f19ed14799a97601da30f7cc225b14` |

Dependency metadata is now constrained as intended: backend r23 requires OpenNDS `>=11.2.0-r1`; LuCI r28 requires backend `>=1.0-r23`; meta r4 requires LuCI `>=1.0-r28` and backend `>=1.0-r23`. The CI workflow checks these floors before publishing the bundle.

The extracted backend `/opt/voucher/voucher_server` is 8,231,156 bytes, SHA-256 `759bbbee09975c6db031aca4f247897add743a077b86f8cb288363bf1b4038d8`. ELF inspection reports ELF32 little-endian MIPS32, static, `Tag_GNU_MIPS_ABI_FP: Soft float`; strict checks passed for executable type/machine, all PT_LOAD file bounds, section-table bounds and section-name-string-table bounds. The ELF report has no readelf warnings/errors. The actual rstrip invocation used `STRIP="mipsel-openwrt-linux-musl-strip --strip-all"` for this backend executable; the broken `sstrip -z` path was not used on it.

The earlier run-137 backend r22 artifact is rejected because its section-name string table extended beyond EOF. The run-138 r23/r27/r3 artifact is superseded because its LuCI/meta dependency floors were too weak. Do not sign or install either prior package set.

## Signing-key identity checkpoint

The read-only PVE output supplied on 2026-12-03 shows:
- `private-key.pem` mode `600`, `public-key.pem` mode `644`.
- DER SHA-256 derived from the private key and from the public-key file both equal `28b3a1efc5a2c56428dce0d5057c11a2f4ca8bbf623f6d0fa92415278139e7c6`, the previously recorded MIR3 firmware-key fingerprint.
- PVE host signer: `apk-tools 3.0.5`.

This confirms the local key pair matches the previously recorded trust anchor. The three final r23/r28/r4 packages were signed as separate copies on PVE. All three passed normal `apk verify` using an isolated key directory containing the matching public key; no untrusted-verification override was used. `adbdump` also confirmed a valid signature block for each package. The unsigned originals remain unchanged, and private-key bytes were not shared.

The PVE-verified signed copies are stored at:
`~/openlink-release-candidate/run139-20261203/signed-retry-20261203/`

| Signed package | SHA-256 |
|---|---|
| `openlink-portal 1.0-r23` | `408b56b247f11e29921cdfeb3d6e3838af5ec21e9cfec48a070a556f8adb48a5` |
| `luci-app-openlink 1.0-r28` | `5e7b58593d76b1afcbd78a4516cce22fc2f2015abb4c435b938debd7af77168a` |
| `luci-app-openlink-captive-portal 1.0-r4` | `6e1baee1c8da4ed21cca49705a8d9d339aa320a890fa7f4065dac1d899daeca8` |

The initial failed signing attempt under `signed/` is preserved as failed audit evidence and must not be used. Router-side trusted-key verification has not yet been performed.

## Router and recovery gates

- The last reported MIR3 baseline is historical and must be refreshed read-only immediately before any package decision: Xiaomi Mi Router 3 `xiaomi,miwifi-r3`, X-WRT snapshot `r0-d4ebb18`, kernel `6.18.55`, target `ramips/mt7620`, ABI `mipsel_24kc`, musl, APK 3.0.5-r4 OpenSSL, OpenNDS 11.2.0-r1; last reported OpenLink versions backend r19 and LuCI r23.
- Off-device configuration backup SHA-256: `96b739d93152a2db69ac479dc62d261dc6e62dcc9af517e390d2cc162de54384`. Separate OpenLink `/data` backup SHA-256: `4a25daf89247969642e0e5f58f2a4659dd5f515867246b8204676cc275861746`. Preserve both.
- The November 30 configuration archive was checked on PVE: `/etc/openlink/credential.key` is **MISSING**. The configuration and separate `/data` archives both pass their previously recorded SHA-256 checks. The credential key must be copied separately from the router into a private mode-0700 PVE directory, with the local key file mode 0600 and its checksum compared locally against the router without printing or sharing the key bytes. This separate credential-key backup is still pending.
- Previously reported rollback APK hashes, to be rechecked before any transaction: backend r19 `a221b925882ff31ba039c30f292b43a936f546a0616506acb4e7bd48b42b9095`; LuCI r23 `86b6228324e8da0b4154a893f09ce95a9b785383c5a2b4d20b4d69bac89624a3`.

**Status: PVE signing and signature verification complete; credential-key backup and router preflight incomplete; not authorized for installation.** The router has not been changed. The old configuration archive lacks `/etc/openlink/credential.key`; create and verify a separate private PVE copy before proceeding. Then obtain a fresh read-only MIR3 inventory, verify the signed copies with the router's own normal trusted-key store, recheck rollback packages, and validate exact forward/reverse offline solver simulations and storage headroom. Obtain separate explicit authorization for any specific router transaction. Keep PR #1 draft/open/unmerged and leave `main` unchanged.

---

# Compatibility and verification matrix

## Latest live MIR3 inventory (read-only, supplied 2026-11-30)

| Item | Observed value |
|---|---|
| Model / board | Xiaomi Mi Router R3 / `xiaomi,miwifi-r3` |
| Reported distribution / release | OpenWrt SNAPSHOT `r0-d4ebb18` |
| Source revision resolved from release suffix | [X-WRT source commit `d4ebb18563a339494615984509e9a149fb320090`](https://github.com/x-wrt/x-wrt/commit/d4ebb18563a339494615984509e9a149fb320090) |
| Kernel | `6.18.55` |
| Target | `ramips/mt7620` |
| Target package ABI in release and installed package records | `mipsel_24kc` |
| `apk --version` | `apk-tools 3.0.5` |
| `apk --print-arch` | `mipsel` (differs from `/etc/apk/arch` and installed package architecture metadata) |
| APK architecture priority | `/etc/apk/arch`: `mipsel_24kc` |
| Installed APK package variant | `apk-openssl 3.0.5-r4` |
| Installed keyring package | `openwrt-keyring 2025.12.10~f0670054-r1` |
| Configured repositories | OpenWrt snapshot feeds at `downloads.openwrt.org`, target `ramips/mt7620`, package architecture `mipsel_24kc` |
| Currently installed OpenLink packages | backend `1.0-r19`, LuCI `1.0-r23` |
| Installed OpenNDS | `11.2.0-r1` |
| Installed nftables JSON package | `nftables-json 1.1.7-r1` |
| Overlay | 82.1 MiB total, 50.8 MiB used, 27.1 MiB available at inventory time |

The live inventory supersedes the earlier assumed r33269 / source `89f57d48f94…` baseline for this router. Preserve that older compatibility work as historical evidence only; do not use it as the current device fingerprint.

### APK toolchain source comparison

The live firmware source revision `d4ebb18563a339494615984509e9a149fb320090` and the X-WRT 26.10 SDK source revision `8b34d6283fc51dc3d5235d4ea3c97c72cd8ed506` have identical Git blob/tree identifiers for `package/system/apk`'s Makefile and patches directory:

- APK package Makefile blob: `14f3a41a7f5c3e3cd9070a68baccfbd812af4175`
- APK patches directory tree: `72b110cbd88698c7668a05a904bc88c3c33112eb`
- Both recipes specify APK `3.0.5-r4` and upstream source revision `b5a31c0d865342ad80be10d68f1bb3d3ad9b0866`.
- The identical patch directory contains six patches; its tree identifier is the same at both commits.

Therefore the candidate SDK's APK 3.0.5-r4 packager uses the same pinned APK source and X-WRT patch set as the reported live firmware source. The candidate package artifacts were also successfully parsed and extracted using the separately reconstructed older APK 3.0.2-r5 reader. This is strong archive-format evidence, but it is not a live-router install or signature-trust test.

## Dependency compatibility from the live package database

The current inventory shows the candidate's required dependency providers already installed:

| Candidate requirement | Observed installed package |
|---|---|
| `opennds >= 11.2.0-r1` | `opennds 11.2.0-r1` |
| `nftables-json` | `nftables-json 1.1.7-r1` |
| `curl` | installed |
| `ca-bundle` | installed |
| `libc` | `libc 1.2.6-r5` |
| `luci-base` | installed |
| `luci-compat` | installed |
| `jshn`, `jsonfilter`, `uci` | installed |
| `rpcd-mod-file`, `rpcd-mod-ucode` | installed |
| `ucode-mod-fs`, `ucode-mod-ubus`, `ucode-mod-uci` | installed |

The candidate LuCI APK requires backend `openlink-portal >= 1.0-r21`; the router currently has backend r19 and LuCI r23. These two OpenLink packages must be upgraded together so the new LuCI dependency is satisfied. The convenience meta-package is architecture-independent (`noarch`); the backend and LuCI app are `mipsel_24kc`.

The candidate packages' reported installed sizes total about 8.58 MiB. The router showed 27.1 MiB free in overlay at inventory time. Because the router already has older OpenLink versions installed, the net storage increase should be smaller than the full candidate installed-size total, but package-manager transaction headroom and actual file replacement have not yet been tested. `/etc/apk/arch` matches `mipsel_24kc`; `apk --print-arch` nevertheless outputs `mipsel`, a discrepancy retained for follow-up.

## Verified historical baseline

| Firmware/build | Target | Architecture/ABI | Package revisions | Runtime verification |
|---|---|---|---|---|
| Earlier maintainer-reported X-WRT snapshot `r33269+216-89f57d48f94` | `ramips/mt7620`, Xiaomi Mi Router 3 | `mipsel_24kc` | backend r19, LuCI r23 | Historical report only; superseded by the live inventory above |

## Release-candidate build

| Firmware/build | Target | Architecture/ABI | Package revisions | Runtime verification |
|---|---|---|---|---|
| X-WRT 26.10 SDK `x-wrt-sdk-26.10_b202611201234`; package build run #119 | `ramips/mt7620` | `mipsel_24kc`, musl, MIPSLE soft-float | backend r21, LuCI r25, meta r3 (`noarch`) | All packages built; APK metadata inspected; all payloads extracted by APK 3.0.2-r5 reader; checksums verified. No router installation test. |

The current candidate source head is `b67cf0b95d6a3f594850655d4ecab0be0f0212bf`. Source validation runs #484 and #485 and package build run #119 passed. The backend Makefile builds `GOARCH=mipsle` with soft-float.

## APK trust and backup coverage (read-only follow-up)

- `/etc/apk/arch` contains `mipsel_24kc`; `apk --print-arch` still prints `mipsel`. Installed package records and the candidate package metadata use `mipsel_24kc`, which matches the configured architecture-priority entry.
- Installed variants include `apk-openssl 3.0.5-r4` and `openwrt-keyring 2025.12.10~f0670054-r1`. `apk-mbedtls` does not appear in the installed-package listing; an `apk info -a` metadata lookup is not evidence it is installed.
- `/etc/apk/keys` exists. The earlier `find ... -printf` output was empty, but that is not a reliable directory inventory on this BusyBox shell because `-printf` is not supported by all BusyBox `find` builds and errors were suppressed. Key filenames and keyring package file ownership still need a portable `ls` / `apk info -L` inspection.
- `/etc/apk/repositories.d/distfeeds.list` points to OpenWrt snapshot feeds at `downloads.openwrt.org`: the `ramips/mt7620` target feed and `mipsel_24kc` base, LuCI, packages, routing, telephony and video feeds. `customfeeds.list` contains only its example comment. No feed refresh or package transaction was performed.
- `/data` contains live OpenLink state files (voucher database, trial claims, provider-pass claims, settings and historical backup/pre-test files); `du` reports 52.0 KiB. `/data` is on the root overlay and is not a separate mount.
- The prior `find ... -printf` output must not be interpreted as an empty `/data` directory. `ls -la /data` and `du -ah /data` confirm files are present. The supplied `sysupgrade -l` output includes `/etc/config/openlink` and `/etc/config/opennds`, but does not list `/data`; archive `/data` separately from the sysupgrade configuration backup.
- Existing `voucher.json` and some `.bak` files are mode `0644`; the other live JSON files shown are mode `0600`. Candidate code forces private mode on JSON writes, but no router file has been changed as part of this audit.
- Created `/tmp/openwrt-config-backup-20261130.tar.gz` (30.5 KiB) with `sysupgrade -b` and `/tmp/openlink-data-backup-20261130.tar.gz` (3.0 KiB) with `tar -czpf`, using `umask 077`. Both files are mode `0600`. `gzip -t` and `tar -tzf` completed successfully for both archives. Router SHA-256 values: configuration `96b739d93152a2db69ac479dc62d261dc6e62dcc9af517e390d2cc162de54384`; OpenLink data `4a25daf89247969642e0e5f58f2a4659dd5f515867246b8204676cc275861746`.
- The first desktop transfer attempt using default `scp` failed because the router lacks `/usr/libexec/sftp-server`; retry with legacy SCP (`scp -O`) succeeded for both archives. The two copies are present in `~/Downloads/` on the Linux desktop. Desktop SHA-256 values exactly match the router-generated values: configuration `96b739d93152a2db69ac479dc62d261dc6e62dcc9af517e390d2cc162de54384`; OpenLink data `4a25daf89247969642e0e5f58f2a4659dd5f515867246b8204676cc275861746`. **Off-device backup and checksum verification are complete.** Keep the local copies private because the configuration archive contains credential-bearing settings and SSH host keys. Router-side temporary copies remain in place pending any later cleanup decision.

## Not yet approved for installation

- The public CI artifact is **unsigned**. The local extraction test used `--allow-untrusted` only for inspection. No trusted signature was created or verified against this router's APK key store.
- The architecture-priority entry, installed APK variant, installed keyring package and repository sources have been inventoried. Actual key filenames and keyring file ownership still need a portable listing; no trusted candidate signature has been verified.
- No dependency solver transaction/dry-run has been executed against the router.
- No complete backup of configuration and persistent OpenLink/OpenNDS data has yet been created, copied off-device and verified. `/data` contains the live state files and is absent from the reported `sysupgrade -l` list, so it needs a separate archive.
- The router has not been modified by this audit. No candidate package has been installed.

Before any installation, record the exact firmware, target/profile, ABI, libc, APK package variant/revision, repository configuration, trusted keys, OpenNDS version and available overlay. Back up configuration and persistent data, transfer the backups off-device, and verify their checksums. Then validate package trust and the actual dependency resolution. Only after those gates should fresh-install/upgrade/rollback/recovery and runtime testing be considered.

## Other targets

| Target family | Architecture | Status |
|---|---|---|
| OpenWrt `ramips/mt7620` | MIPSLE | Candidate build exists; only the current MIR3 source/ABI/package metadata are assessed. Installation and runtime tests remain. |
| OpenWrt `ath79/generic` | MIPSBE | Not certified |
| OpenWrt/ImmortalWrt `mediatek/filogic` | ARM64 | Not certified |
| OpenWrt/ImmortalWrt `x86/64` | AMD64 | Not certified |
| ARMv6 / ARMv7 | ARM with correct GOARM and ABI | Not certified |
| Other targets | Target-dependent | Not certified |

A cross-compiled Go binary alone does not make a working OpenWrt package. Each target needs a matching SDK build, archive/dependency inspection, trusted signing and representative installation/runtime tests.


## Latest verified MIR3 trust and backup checkpoint (2026-11-30 18:42 +06)

The following read-only inventory and backup results supersede the earlier pending/unknown notes above.

### APK trusted-key files

| Path | Owning package | SHA-256 of PEM file bytes |
|---|---|---|
| `/etc/apk/keys/openwrt-snapshots.pem` | `openwrt-keyring 2025.12.10~f0670054-r1` | `ec0b8a34856a67c124dcc3bfc6717b4c0b7e60c237028f26b5daf0eb489f4bae` |
| `/etc/apk/keys/public-key.pem` | `base-files 1~d4ebb18` | `a60b95e073a145d1dd67ddc2f9cd3948d5a527bc45d25a6c9bce9dea44af6abf` |

Both files exist and have been verified with `apk info -W`; `apk info -L openwrt-keyring` lists `openwrt-snapshots.pem`. The router does not have the OpenSSL command-line utility, so DER-encoded public-key fingerprints have not yet been computed. The hashes above are only SHA-256 digests of the PEM file bytes and must not be represented as public-key fingerprints. The available output does not establish possession of either matching private key.

The candidate CI package artifacts remain unsigned. No signature has been produced or verified against either trusted public key. Do not bypass APK signature verification for installation.

### Off-device backup — verified complete

- Configuration archive: `/tmp/openwrt-config-backup-20261130.tar.gz`, 30.5 KiB, mode `0600`; created with `sysupgrade -b`; passed `gzip -t` and `tar -tzf`.
- Separate persistent-data archive: `/tmp/openlink-data-backup-20261130.tar.gz`, 3.0 KiB, mode `0600`; created from `/data` with `tar -czpf`; passed `gzip -t` and `tar -tzf`.
- Both archives were copied to the user's Linux desktop under `~/Downloads/` using legacy SCP mode because the router has no SFTP server.
- Desktop checksums exactly match the router-generated SHA-256 values:
  - Configuration: `96b739d93152a2db69ac479dc62d261dc6e62dcc9af517e390d2cc162de54384`
  - OpenLink data: `4a25daf89247969642e0e5f58f2a4659dd5f515867246b8204676cc275861746`
- The backup gate is complete. Both desktop archives are sensitive and must remain private. Router-side temporary copies remain in place.

### Candidate and router state

- The source-validation push run #494 and pull-request run #495 both completed successfully for head `8188fb3a3c2cdf216e8d4a05eef3b6ee4f974946`.
- The draft PR remains open and unmerged; `main` remains unchanged.
- The MIR3 was not modified by this audit. No candidate package was installed, no feed was refreshed, and no service was restarted.
- Remaining pre-install blockers include a verified signing-key procedure, trusted signature verification, target-router dependency/space transaction validation, and a documented rollback/recovery procedure. Runtime feature validation remains separate and outstanding.


### Interpretation of the two APK trust keys

OpenWrt's APK build configuration distinguishes the firmware build's own key pair from the official snapshot-feed key: `BUILD_KEY_APK_SEC` is `$(TOPDIR)/private-key.pem`, `BUILD_KEY_APK_PUB` is `$(TOPDIR)/public-key.pem`, and the latter is copied into `/etc/apk/keys/` by `base-files`. Separately, `openwrt-keyring` installs `openwrt-snapshots.pem`. See the upstream OpenWrt explanation and source references in [issue #17001](https://github.com/openwrt/openwrt/issues/17001#issuecomment-2483374933).

This explains why the two router files have different owners and purposes. It does **not** yet prove that either local X-WRT source tree on the desktop retains the matching private key, or that the candidate packages are signed by it. The safe next check is to compute the DER public-key fingerprint from the router's `public-key.pem` and compare it with the public key derived locally from the candidate build tree's `private-key.pem`; only hashes should be reported. Never disclose or upload the private key. If no matching key is available, stop and plan a controlled new-key trust bootstrap rather than bypassing APK verification.


## Local firmware signing-key match verified (2026-11-30)

A read-only check on the user's Linux desktop compared DER-encoded public-key SHA-256 fingerprints:

- Router `/etc/apk/keys/public-key.pem`: `28b3a1efc5a2c56428dce0d5057c11a2f4ca8bbf623f6d0fa92415278139e7c6`.
- Local X-WRT source-tree `public-key.pem`: same fingerprint.
- Public key derived from local X-WRT `private-key.pem`: same fingerprint.

This confirms the local `x-wrt/private-key.pem` is the private half corresponding to the firmware public key installed on the MIR3, to the extent established by the supplied OpenSSL outputs. The separate `openwrt-snapshots.pem` fingerprint is `2f413374b99d15fe953313802bd410cadeb34288a0470f2ffc217727bb45434f` and is the official snapshot-feed key, not the local firmware build key.

No private-key bytes were shared or committed. The `x-wrt-master` directory has neither local key file. The CI-built candidate APK artifacts remain unsigned: the package workflow explicitly disables per-package signing and uses `--allow-untrusted` solely for payload inspection. Matching key material therefore establishes a viable local signing identity, **not** that the existing candidate artifacts are already signed or verified.

Next release preparation should use the pinned APK 3.0.5-r4 host tool to sign the three exact candidate APKs offline with the local private key, then strictly verify each package against the matching public key. Signing must occur only after extraction/checksum validation and before any installation proposal. Do not transfer the private key to GitHub Actions, upload it, or bypass signature verification. No package has been signed or installed yet.


## Candidate APK bundle independently verified on desktop (2026-11-30)

The user verified the original artifact on the Linux desktop without modifying it:

- Outer ZIP path: `~/Downloads/openlink-xwrt-26.10-ramips-mt7620-apk-packages-experimental.zip`.
- Outer SHA-256 matched the recorded GitHub artifact digest: `ce8fb76f0ef4d913605ebb5346b72c6886960a3086e3cf320fc74c6ae7beaf51`.
- `unzip -t` passed. The ZIP contains the expected inner archive `openlink-xwrt-26.10-mt7620-apk-packages.tar.gz`.
- Inner archive passed `gzip -t`; extraction completed.
- Every entry in the inner `SHA256SUMS` manifest passed on the desktop.
- All three extracted package hashes independently matched the build-audit values:
  - backend r21: `84d7f2006feb2690148b458f699d6dfbc1112dec5ed15f942f336991e26c9186`
  - LuCI r25: `f6fdf7b956b4acbe6fc49a3bb6191b567ff69a68ec9fd655bb3863883618cf92`
  - meta r3: `a1d8a0c0595df5b281333aae9d8c0e4ef2f28552257e2e56005e327f15ae2ed2`
- The extracted unsigned working copy is under `~/Downloads/openlink-candidate-unsigned-audit-20261130/unpacked/packages/`. The original ZIP and extracted unsigned APKs are preserved.
- No APK was signed or installed in this step. The router remains untouched.

The next local-only operation is to create separate signed copies using the matched X-WRT firmware key, then verify each signature with an isolated key directory containing only the matching public key. Because `apk adbsign` may report an error without a meaningful nonzero exit status when input is untrusted, success must be determined from strict `apk verify` results and signature metadata, not solely from the signing command's exit status. The global `--allow-untrusted` option is limited to processing the known unsigned input copies during signing; it must not be used for final verification or installation.


## Offline candidate package signing and strict verification passed (2026-11-30)

The user locally signed separate copies of the three independently checksum-verified candidate APKs with the X-WRT firmware private key. The originals remain unchanged in the unsigned audit directory; the original downloaded ZIP is preserved.

Pre-sign checks repeated successfully:
- Inner bundle `SHA256SUMS`: every entry passed.
- Local X-WRT public key and public key derived from local private key both matched the router's DER public-key fingerprint `28b3a1efc5a2c56428dce0d5057c11a2f4ca8bbf623f6d0fa92415278139e7c6`.
- All three original package hashes matched their audited values.
- All three original APKs had zero signature blocks before signing.
- Private key remained mode `0600`, not tracked by Git, and ignored by Git.

Signing and verification:
- Signed separate copies in `~/Downloads/openlink-candidate-unsigned-audit-20261130/signed/`.
- Used X-WRT host `apk-tools 3.0.5`; `apk adbsign --sign-key ...` processed each copy. `--allow-untrusted` was used only to process the known unsigned input APKs during signing.
- Strict `apk verify` was then run without `--allow-untrusted`, using a dedicated `--keys-dir` containing only the matching router `public-key.pem`.
- All three strict verifications returned `OK`, and `adbdump` reported exactly one signature block in each package.

Signed APK SHA-256 values:
- `openlink-portal-1.0-r21.apk`: `bcf98f54adc168af7066c79cf38b043495121430ab7badcc30a833ca1eb7c5c4`
- `luci-app-openlink-1.0-r25.apk`: `db5acb46bd9aa682b19463967a1e9ada44a7a65fd6e7b041816c9927a61a9a31`
- `luci-app-openlink-captive-portal-1.0-r3.apk`: `cf38e695a714eba7e3fb19e86aa7d9cc7b3aca542ebab0ceca4db3751aa36fc0`

This establishes that the three signed candidate files are cryptographically verifiable using the exact public key installed on the MIR3. It does not yet establish dependency solver success, correct package replacement/removal behavior, free-space safety under a real transaction, or application runtime correctness. No signed package has been installed or copied to the router. No router feed was refreshed; no service was restarted.


## Signed package copies: exact hashes and signature verification (2026-11-30 21:21 +06)

The three candidate APK copies were signed locally by the user on the Linux desktop using X-WRT host apk-tools 3.0.5 and the private key whose public half matches the MIR3's installed `/etc/apk/keys/public-key.pem`.

The signing script:
- Revalidated the complete internal unsigned-bundle manifest.
- Revalidated all three unsigned APK input SHA-256 digests against the independently audited artifact values.
- Rechecked local public/private key correspondence against router fingerprint `28b3a1efc5a2c56428dce0d5057c11a2f4ca8bbf623f6d0fa92415278139e7c6`.
- Confirmed all original candidate APKs had zero signature blocks before signing.
- Copied originals into a separate `signed/` directory and signed those copies; the unsigned originals and outer ZIP were preserved.
- Verified each signed APK using strict `apk verify`, with `--keys-dir` pointing to an isolated directory containing only the router-matching public key. No `--allow-untrusted` was used for verification.
- Confirmed exactly one signature block in each signed APK.

All three signature verifications returned `OK`.

| Signed candidate | SHA-256 |
|---|---|
| `openlink-portal-1.0-r21.apk` | `bcf98f54adc168af7066c79cf38b043495121430ab7badcc30a833ca1eb7c5c4` |
| `luci-app-openlink-1.0-r25.apk` | `db5acb46bd9aa682b19463967a1e9ada44a7a65fd6e7b041816c9927a61a9a31` |
| `luci-app-openlink-captive-portal-1.0-r3.apk` | `cf38e695a714eba7e3fb19e86aa7d9cc7b3aca542ebab0ceca4db3751aa36fc0` |

Signed copies are stored locally under `~/Downloads/openlink-candidate-unsigned-audit-20261130/signed/`. The signed copies have not been transferred to the router. This is offline cryptographic verification, not an APK dependency transaction test or runtime installation test.


## Router APK simulation capability confirmed (2026-12-01)

Read-only command output from the MIR3 confirms:
- Installed APK tools: `apk-tools 3.0.5`, compiled for MIPS little-endian.
- `apk add --help` exposes `--simulate[=BOOL]` / `-s`; it was not listed by the global-help grep because this is an add/commit option.
- The installed packages remain backend `openlink-portal 1.0-r19` and LuCI `luci-app-openlink 1.0-r23`; the convenience meta-package does not appear in the installed package listing.
- `/tmp` has 35.6 MiB free; overlay has 27.1 MiB free at this check.
- This output was help, `df`, and installed-package inventory only. No feed refresh, add/upgrade, installation simulation, package transfer, or service restart occurred.

The next proposed step is to stage only the three desktop-signed APK copies under a root-only temporary directory in router `/tmp`, verify their SHA-256 on-device, then run `apk add --simulate` with network disabled and normal trusted-key verification. This would not install packages or change the persistent overlay. The simulation will show dependency/upgrade planning but is not a substitute for real extraction-space measurement or runtime/rollback testing.


## Signed APKs staged and hash-verified on MIR3 (2026-12-01)

The user transferred the three signed APK copies from the Linux desktop to `/tmp/openlink-candidate-signed-20261201/` on the router using legacy SCP. The destination directory is under tmpfs, mode `0700`; all three staged APKs are mode `0600`.

On-router SHA-256 values match the desktop signed-file digests exactly:
- backend r21: `bcf98f54adc168af7066c79cf38b043495121430ab7badcc30a833ca1eb7c5c4`
- LuCI r25: `db5acb46bd9aa682b19463967a1e9ada44a7a65fd6e7b041816c9927a61a9a31`
- meta r3: `cf38e695a714eba7e3fb19e86aa7d9cc7b3aca542ebab0ceca4db3751aa36fc0`

After staging, `/tmp` reported 32.6 MiB free (59.0 MiB total). The candidate packages have not been installed. No feed refresh, upgrade, or service restart has run. The next step is to run `apk verify` on each staged local file against the router's default trusted key directory, then a simulation-only `apk add --simulate --upgrade` for all three local APKs with `--network=false` and no untrusted override. The simulation must be treated as dependency/transaction-plan evidence only, not runtime or actual extraction-space proof.


## Router-side signature verification passed; simulation flag syntax corrected (2026-12-01)

The MIR3 verified all three staged signed APKs using its normal `/etc/apk/keys` trust directory. Each returned `OK`:
- `luci-app-openlink-1.0-r25.apk`
- `luci-app-openlink-captive-portal-1.0-r3.apk`
- `openlink-portal-1.0-r21.apk`

The first attempted offline simulation used `--network=false` and `--cache=false`; APK 3.0.5 rejected `false` as an invalid BOOL argument during command-line parsing. No simulation or package transaction began. This did not modify the router.

APK boolean arguments require `yes` or `no`; `--no-network` is the documented alias for `--network=no`. The corrected simulation-only command omits the unnecessary cache toggle and uses:
`apk --no-network --keys-dir /etc/apk/keys add --simulate --upgrade <three local APK files>`.
It retains strict signature checking, does not permit untrusted packages, and does not access the network. No package installation has been performed.


## MIR3 offline APK transaction simulation passed (2026-12-01)

The user ran the following transaction simulation on the MIR3:

```sh
apk --no-network --keys-dir /etc/apk/keys add --simulate --upgrade \
  /tmp/openlink-candidate-signed-20261201/openlink-portal-1.0-r21.apk \
  /tmp/openlink-candidate-signed-20261201/luci-app-openlink-1.0-r25.apk \
  /tmp/openlink-candidate-signed-20261201/luci-app-openlink-captive-portal-1.0-r3.apk
```

The command completed successfully with normal trust verification, network disabled, and simulation enabled. Resolver plan:
- Upgrade `openlink-portal 1.0-r19 -> 1.0-r21`
- Upgrade `luci-app-openlink 1.0-r23 -> 1.0-r25`
- Install `luci-app-openlink-captive-portal 1.0-r3`
- Summary: `OK: 68.9 MiB in 395 packages`

No additional dependency package changes, removals, or conflicts appeared in the reported plan. The earlier parse-error invocation using `--network=false` did not start a simulation; the corrected invocation uses `--no-network`.

This is transaction-plan/dependency-resolution evidence only. The 68.9 MiB is the package manager's reported resulting installed-package total, not free overlay space or the amount of temporary transaction storage. Actual extraction-space behavior, protected configuration handling, pre/post install scripts, rollback/recovery, and runtime behavior remain unverified. No package has been installed or upgraded; no feed refresh or service restart occurred. The next gate is read-only storage and installed-size comparison, followed by review of package file ownership/config migration and rollback risk before any installation discussion.


## MIR3 storage and package lifecycle review (2026-12-01)

Latest router report:
- Overlay: 84,064 KiB total, 52,012 KiB used, 27,720 KiB free.
- /tmp: 60,436 KiB total, 27,096 KiB used, 33,340 KiB free.
- Existing backend r19 installed size: 8,398 KiB.
- Existing LuCI r23 installed size: 252 KiB.
- Candidate backend r21 installed size from previously inspected APK metadata: 8,733,613 bytes (about 8,528.9 KiB).
- Candidate LuCI r25 installed size: 263,990 bytes (about 257.8 KiB).
- Candidate meta r3 installed size: 1 byte / effectively empty.
- Candidate total about 8,786.7 KiB versus current backend+LuCI total 8,650 KiB; estimated installed-size delta about +136.7 KiB. This is metadata arithmetic, not a measured peak overlay transaction requirement. With 27,720 KiB currently free, coarse storage headroom looks favorable, but real extraction/commit space has not been tested.

Current r19 backend owns www/voucher/music.mp3; candidate source Makefile intentionally ships no MP3 unless a licensed files/music.mp3 is supplied. The candidate removes the invalid placeholder asset; exact old-file cleanup behavior during APK upgrade must be checked. Candidate LuCI r25 declares /etc/config/openlink as a conffile.

Candidate upgrade-time actions inspected from source Makefiles:
- Backend r21 post-install: if pidof voucher_server succeeds, it runs /etc/init.d/voucher restart; if backend is not running, this action leaves it stopped. It does not alter firewall or OpenNDS in this post-install snippet.
- LuCI r25 post-install: removes /usr/libexec/rpcd/openlink, runs /etc/init.d/rpcd reload, and removes /tmp/luci-indexcache. It does not migrate UCI state or explicitly start/stop/restart portal services in this snippet.
- Both candidate first-boot UCI-defaults scripts contain PKG_UPGRADE=1 guards, to avoid replaying initial network/portal defaults during the upgrade context.
- The backend migration helper is installed but not called directly by these package post-install snippets; source comments say it is invoked during explicit state reconciliation/start paths.

Therefore package/dependency compatibility and metadata storage comparison are encouraging, but there is a known conditional voucher-server restart and an rpcd reload/cache invalidation if the candidate is installed. Before any installation, inspect current voucher_server/rpcd process state, existing OpenLink conffile/.apk-new paths without reading their contents, and ownership of the legacy RPCD helper that the LuCI post-install removes. Actual package installation remains unapproved; rollback/runtime testing has not been done.


## MIR3 customized conffile and service-state inspection (2026-12-01)

Read-only router output:
- \`voucher_server\` is running (PID 22441); \`/etc/init.d/voucher enabled\` returned enabled.
- \`rpcd\` is running (PID 2973).
- \`/etc/config/openlink\` exists, 2,001 bytes, mode 0600, SHA-256 \`5577fd1b7a3ca7ca0acba4d1dda7fad427837a038c154797130769a2ff471f58\`; owned by installed \`luci-app-openlink 1.0-r23\`.
- Existing installed conffile declaration is \`/etc/config/openlink\`; static recorded default hash from \`/lib/apk/packages/luci-app-openlink.conffiles_static\` is \`e3f8c6eaf771359889b1aa09a6883d7cd060264765b19afb057892e61e112060\`. This differs from the live file hash, proving the live configuration is locally modified relative to the installed package's recorded default.
- Existing \`/etc/config/openlink.apk-new\` exists, 1,541 bytes, mode 0644; \`/etc/config/openlink.bak\` exists, 908 bytes, mode 0600. Their contents were not displayed. The configuration sysupgrade backup was already copied off-device and verified; the include list contains these paths.
- \`/usr/libexec/rpcd/openlink\` is already absent and has no installed package owner; LuCI r25's post-install removal will therefore be a no-op in this inventory state.
- \`/www/voucher/music.mp3\` exists, 31 bytes, and is owned by \`openlink-portal 1.0-r19\`. Candidate r21 omits this placeholder audio asset; the file is not declared as a conffile.
- The router lacks the \`stat\` utility; attempted stat commands failed harmlessly. Other metadata came from \`ls -l\`, \`sha256sum\`, \`apk info\` and \`pidof\`.

Upgrade implications:
- The live \`/etc/config/openlink\` must be preserved; do not overwrite, delete or manually replace it with the package default.
- The existing \`openlink.apk-new\` is also a separate pre-existing file and must not be assumed disposable. Its SHA-256 should be compared to the r25 candidate package's shipped config payload hash before any installation.
- Backend r21 will restart the running voucher server after package file replacement. LuCI r25 will reload rpcd and clear the LuCI route cache. This is a known service interruption, not a no-op.
- No installation or modification has occurred. The next read-only step is to compare the existing \`.apk-new\` hash with the candidate r25 shipped \`/etc/config/openlink\` hash, and inspect the candidate's conffile metadata and package file list. Do not run a real APK transaction until the existing config preservation and rollback plan are settled.


### MIR3 conffile comparison and APK 3.0.5 upgrade-path review (2026-12-01)

The user completed the read-only hash comparison. The three configuration versions are distinct:
- Live `/etc/config/openlink`: 2,001 bytes, mode 0600, SHA-256 `5577fd1b7a3ca7ca0acba4d1dda7fad427837a038c154797130769a2ff471f58`.
- Installed r23 static conffile default, as recorded in `/lib/apk/packages/luci-app-openlink.conffiles_static`: SHA-256 `e3f8c6eaf771359889b1aa09a6883d7cd060264765b19afb057892e61e112060`.
- Existing `/etc/config/openlink.apk-new`: 1,541 bytes, mode 0644, SHA-256 `e3f8c6eaf771359889b1aa09a6883d7cd060264765b19afb057892e61e112060`; this is the same old r23 default, not the r25 default.
- Candidate r25 package's shipped `./etc/config/openlink`: SHA-256 `f828df61f06ede5c1ed7a9a2c7480e3e8f52c33360194b4d03406a7648c8f6ea`.
- Existing `/etc/config/openlink.bak`: 908 bytes, mode 0600. Its contents were not read.

The live config differs from both the installed default and candidate r25 default. It is customized and must remain untouched. The off-device configuration backup already contains `openlink`, `openlink.apk-new`, and `openlink.bak`; the backup was transferred and SHA-256-verified earlier.

#### APK 3.0.5 conffile behavior verified from the firmware-matched source

The current firmware and candidate SDK were previously confirmed to use the same X-WRT APK 3.0.5-r4 source recipe and APK patches directory, with upstream source revision `b5a31c0d865342ad80be10d68f1bb3d3ad9b0866`. A direct source comparison confirms that the revision's `src/database.c` and `src/fs_fsys.c` are text-identical to the corresponding upstream apk-tools `v3.0.5` tag files.

The relevant source flow shows:
- The default protected path includes `/etc`. When the existing protected config differs from the previous package's recorded file, APK keeps the live file rather than replacing it.
- The new package's config payload is staged as `/etc/config/openlink.apk-new`. The filesystem implementation uses `renameat` to place the candidate sidecar; with the current regular-file sidecar, normal rename replacement semantics replace the old r23 `.apk-new` with the r25 candidate default.
- During package upgrade, the old-package cleanup skips a file already migrated to the new package. Thus it does not subsequently remove the newly placed conffile sidecar.

**Expected result if the upgrade completes normally:** the live `/etc/config/openlink` remains byte-for-byte unchanged (current SHA-256 `5577fd1b...`), and `/etc/config/openlink.apk-new` becomes the candidate r25 default (SHA-256 `f828df61...`). This is a source-based prediction, not a result from an actual package transaction. Do not manually delete, rename, or edit either file. After any future explicitly approved upgrade, verify both hashes again before deciding whether to reconcile the new defaults.

The current `/etc/config/openlink.bak` is also retained; its contents have not been inspected or changed. No conffile has been overwritten or reconciled.

#### Remaining package-lifecycle checks and status

- Candidate backend r21 still has a conditional post-upgrade restart of the currently running `voucher_server`; LuCI r25 reloads rpcd and clears the LuCI route cache. The potential interruption must be planned before any install.
- The previous 31-byte `/www/voucher/music.mp3` is owned by backend r19 and absent from candidate r21. It must not be removed manually. Whether any router-specific APK protected-path rule affects cleanup under `/www` has not yet been checked.
- No real APK transaction, package installation, feed refresh, service restart, config migration, or router modification has occurred. The candidate remains unapproved for installation; the remaining checks and an explicit user approval are required before any package operation.


### MIR3 APK protected-path check and final source/CI audit update (2026-12-01)

The user checked `/etc/apk/protected_paths.d` on the MIR3. The directory either is absent or contains no additional regular rule files; no local entries were emitted. The firmware-matched APK 3.0.5 database source sets the default protected path to `+etc`, with explicit handling for `@etc/init.d` and `!etc/apk`. There is no observed local custom rule extending protected-path behavior to `/www`.

Candidate backend r21 does not ship `/www/voucher/music.mp3`, while installed backend r19 owns the existing 31-byte placeholder at that path. Based on the default protection policy and APK's old-package file cleanup path, the obsolete file is expected to be removed during a successful r19-to-r21 upgrade. It is not a conffile. No manual deletion is appropriate or needed. This is source-level expectation; actual upgrade cleanup has not been observed on the router.

**CI result:** PR validation run [#518 / run 46489655479](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/46489655479) completed successfully for commit `101ecabcf6c43dc28bc8e01e59fd66103a8c5b74` (event `pull_request`). This confirms the repository's configured source-validation and MIPSLE backend smoke checks for the documentation-updated head; it does not constitute a fresh SDK package build or router runtime validation.

At this point, evidence gates completed without modifying the router:
- verified target/ABI and matching APK 3.0.5 source recipe/patch set;
- candidate APK signatures strictly verified on the router against its installed trust keys;
- offline dependency transaction simulation passed with no extra package changes;
- off-device configuration and persistent-data backups verified against router hashes;
- storage and installed-size metadata reviewed, with favorable estimated net installed-size delta but no measured peak extraction requirement;
- candidate post-upgrade service effects reviewed;
- customized conffile preservation behavior inspected in the firmware-matched APK source;
- local protected-path rules checked;
- PR source-validation run passed.

Still **not verified**: an actual package transaction, exact peak overlay usage, package script execution on the live router, runtime behavior, rollback/recovery after a partial or failed transaction, and the outstanding live Trial/Pass quota, firewall, dashboard and MFS investigations. Installing remains a separate, service-affecting action and is not authorized by these audit results. No package operation, feed refresh, service restart, configuration edit, or router modification has occurred. PR #1 remains draft/open/unmerged; `main` is unchanged.


### CI passed and last-known-good rollback package prerequisite (2026-12-01)

PR validation run [46490016251](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/46490016251) completed successfully for head `2eb8f33e50b2b1800950c4fefc96b1851ca92b16`. All job steps passed: Go formatting, unit/regression tests, Go vet, shell syntax, OpenNDS BinAuth reason matching, Lua 5.1 syntax, LuCI UCI transaction tests, tracked JSON validation, and MIPSLE backend smoke cross-compilation. This is source validation and backend cross-build evidence; it is not a new X-WRT APK package build or router runtime test.

The unchanged `main` branch at base commit `55e34ff0f2193a8b8fb3c88b6217ae50243ce3ec` contains the package Makefiles at backend `1.0-r19` and LuCI `1.0-r23`. The user subsequently located matching-version local APK files in the X-WRT build output; their exact paths and hashes are recorded in the later multi-architecture checkpoint. Those files are located, but strict signature verification, metadata comparison and router-side staging/checksum verification remain pending. Version labels alone do not prove byte-for-byte equivalence to the installed packages.

**Rollback gate remains open:** before a real candidate installation, locate or produce the matching r19/r23 APKs, verify their package metadata, ABI, dependencies and signature with the router's trusted key, and stage/checksum them on the router. Also retain the verified off-device configuration and `/data` archives. If old packages cannot be prepared, do not treat the existing data backups alone as a complete rollback plan.

No real package transaction has occurred. The router remains untouched. The candidate upgrade would restart the running `voucher_server` and reload `rpcd`; installation is a separate service-affecting step requiring an explicit go-ahead after rollback readiness is demonstrated. PR #1 remains draft/open/unmerged; `main` is unchanged.


### Multi-architecture X-WRT package matrix started (2026-12-01)

The user identified local last-known-good package files in the X-WRT build tree:
- backend r19: `/home/zamimondol/openwrt-build/x-wrt/bin/packages/mipsel_24kc/base/openlink-portal-1.0-r19.apk`, SHA-256 `a221b925882ff31ba039c30f292b43a936f546a0616506acb4e7bd48b42b9095`.
- LuCI r23: `/home/zamimondol/openwrt-build/x-wrt/bin/packages/mipsel_24kc/base/luci-app-openlink-1.0-r23.apk`, SHA-256 `86b6228324e8da0b4154a893f09ce95a9b785383c5a2b4d20b4d69bac89624a3`.

These filenames and hashes were supplied from the user's desktop search. This corrects the previous note that the r19/r23 archives had not been located. They are now **located but not yet validated as rollback packages**: package metadata, signature verification against the MIR3 trusted key, and router-side hash verification/staging have not yet been reported. Do not assume version labels alone prove that they exactly reproduce the installed builds.

#### SDK-derived target compilation

Candidate commit `84bb6fc80f23dd0feabd7a0252e3636cf4e5625f` changes `openlink-portal/Makefile` to import X-WRT's pinned packages-feed Go target values file `lang/golang/golang-values.mk`. It derives target `GOOS/GOARCH` and CPU/float ABI knobs (`GO386`, `GOAMD64`, `GOARM`, `GOARM64`, `GOMIPS`, `GOMIPS64`, `GOPPC64`) from each SDK's `ARCH` and Kconfig values. The package remains `CGO_ENABLED=0`. It also restricts the package to the feed's supported Go architecture set. This removes the previous MIPSLE-only hardcoding from the package Makefile; the first target-specific build is the validation gate for this change.

#### Multi-architecture matrix completed successfully

The 18-target X-WRT 26.10 APK matrix [run #1 / 46568614812](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/46568614812) completed successfully. All 18 target jobs succeeded and each uploaded its own experimental bundle:
- `armsr-armv8` — artifact 15450206847
- `ath79-generic` — artifact 15449951743
- `bcm27xx-bcm2709` — artifact 15449542776
- `bcm27xx-bcm2710` — artifact 15449768921
- `bcm27xx-bcm2711` — artifact 15450319795
- `bcm27xx-bcm2712` — artifact 15451173229
- `bcm53xx-generic` — artifact 15450824412
- `ipq40xx-generic` — artifact 15450834535
- `ipq806x-generic` — artifact 15451453374
- `mediatek-filogic` — artifact 15453095860
- `mediatek-mt7622` — artifact 15452404567
- `qualcommax-ipq50xx` — artifact 15453371813
- `qualcommax-ipq60xx` — artifact 15454056170
- `qualcommax-ipq807x` — artifact 15453742621
- `ramips-mt7620` — artifact 15453554312
- `ramips-mt7621` — artifact 15455125725
- `ramips-mt76x8` — artifact 15455100705
- `rockchip-armv8` — artifact 15454632374

Each job downloaded its matching SDK, prepared the pinned package feed and APK host toolchain, downloaded/verified Go modules, built the backend and both LuCI/meta APKs, inspected package metadata, extracted payloads, inventoried file modes and calculated checksums. The backend ELF was classified with `file` and the exact build log was retained in the artifact. The focused MIR3-specific package workflow [run #120 / 46568510816](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/46568510816) also completed successfully for `ramips/mt7620` after the Go target-derivation change.

These are **successful experimental per-SDK package builds**, not runtime certification. Public CI leaves package signing disabled; each package set still requires a key trusted by its target firmware. Do not install an artifact merely because its build job passed. Review target ABI/control metadata and ELF classification for the intended device, sign it in that device's trust domain, then complete dependency, storage, upgrade/rollback and runtime checks. The MIR3's own r21/r25 APKs were separately signed with its matched local key and passed strict on-router verification; this does not authorize other target artifacts.

The matrix includes the 18 SDK targets currently listed in the selected X-WRT 26.10 SDK index. It does not cover every X-WRT/OpenWrt architecture, vendor firmware, device profile or ABI. No universal cross-architecture compatibility claim is made.

This work remains on the release-candidate branch. PR #1 is draft/open/unmerged, `main` is unchanged, and the MIR3 router remains untouched.

## Latest MIR3 candidate and rollback media staging check (2026-12-01 17:00 +06)

The user completed a read-only check on the actual Xiaomi Mi Router 3 after staging the three signed candidate APKs and the two rollback APKs.

### Device storage at this checkpoint

Output from `df -k /overlay /tmp`:

| Filesystem | Total KiB | Used KiB | Available KiB | Use |
|---|---:|---:|---:|---:|
| `/overlay` | 84,064 | 52,012 | 27,720 | 65% |
| `/tmp` | 60,436 | 30,132 | 30,304 | 50% |

All five APKs are under `/tmp`; the staged package files therefore do not consume persistent overlay capacity. Available tmpfs capacity after staging was 30,304 KiB. These figures are a point-in-time capacity reading, not a measurement of peak APK transaction scratch space or extraction needs.

### Exact candidate package files on the router

Directory: `/tmp/openlink-candidate-signed-20261201/`

| Package | Version | SHA-256 | Router `apk verify` |
|---|---:|---|---|
| `openlink-portal` | r21 | `bcf98f54adc168af7066c79cf38b043495121430ab7badcc30a833ca1eb7c5c4` | OK |
| `luci-app-openlink` | r25 | `db5acb46bd9aa682b19463967a1e9ada44a7a65fd6e7b041816c9927a61a9a31` | OK |
| `luci-app-openlink-captive-portal` | r3 | `cf38e695a714eba7e3fb19e86aa7d9cc7b3aca542ebab0ceca4db3751aa36fc0` | OK |

Candidate package files were previously staged mode `0600` in a private mode-`0700` directory.

### Exact rollback package files on the router

Directory: `/tmp/openlink-rollback-20261201/`

| Package | Version | SHA-256 | Router `apk verify` |
|---|---:|---|---|
| `openlink-portal` | r19 | `a221b925882ff31ba039c30f292b43a936f546a0616506acb4e7bd48b42b9095` | OK |
| `luci-app-openlink` | r23 | `86b6228324e8da0b4154a893f09ce95a9b785383c5a2b4d20b4d69bac89624a3` | OK |

The user set the rollback APK files to mode `0600`. The exact SHA-256 values match the already verified local copies. Both rollback signatures were independently accepted by the live router's `/etc/apk/keys` trust store. The matching firmware public-key DER SHA-256 fingerprint is `28b3a1efc5a2c56428dce0d5057c11a2f4ca8bbf623f6d0fa92415278139e7c6`.

### Combined pre-install evidence

- The live firmware identity and package ABI match the MIR3 build target: `ramips/mt7620`, `mipsel_24kc`, musl, APK 3.0.5-r4.
- Required backend and LuCI dependency providers were observed installed, including OpenNDS 11.2.0-r1 and nftables-json 1.1.7-r1.
- The router's offline candidate transaction simulation previously completed successfully with network disabled and strict trusted signatures. It planned exactly backend r19→r21, LuCI r23→r25, and meta r3 installation; no unrelated package changes, removals or conflicts were reported.
- The customized live `/etc/config/openlink` is expected to remain protected; the r25 default is expected to become `/etc/config/openlink.apk-new`. This is a source-based APK 3.0.5 behavior prediction, not an observed install result.
- Backend r21's postinst will restart `voucher_server` only if it is running. LuCI r25 reloads rpcd and removes `/tmp/luci-indexcache`. These service effects are expected on a real successful upgrade.
- The previous 31-byte placeholder `/www/voucher/music.mp3` is owned by r19 and omitted from r21; APK old-package cleanup is expected to remove it. It has not been manually deleted.
- The off-device sysupgrade configuration archive and separate `/data` archive remain verified and must be retained privately.

**Status:** candidate and rollback APK media are staged, hash-verified, and signature-verified by the actual router. This is stronger than local-only package verification. It does not prove that installation, extraction, package scripts, runtime behavior, or a downgrade will complete successfully.

### What is still not tested

- Peak overlay and tmpfs use during a real transaction.
- A real r21/r25/r3 upgrade.
- The actual post-upgrade voucher/rpcd service state and conffile behavior.
- A real r21→r19 / r25→r23 downgrade transaction. The current successful simulation tested the forward upgrade while the device still has r19/r23 installed; it is not a rollback simulation.
- Any of the outstanding live runtime tests recorded below.
- Firmware-level recovery if APK/database state becomes unusable.

No package operation, feed refresh, service restart, UCI edit, firewall change, or configuration change has occurred. Installation remains unauthorized and must not be inferred from the successful preflight checks.

## Current candidate source changes — r22/r26/r3 (2026-12-01)

The current candidate source revision advances package releases to backend r22 and LuCI r26. The convenience meta-package remains r3. The earlier r21/r25 package set is superseded.

- Backend r22 includes private log-file mode enforcement and a package-installed sysupgrade keep.d file listing /data and /etc/openlink/credential.key.
- LuCI r26 includes the Bangla Business theme allowlist correction; the backend-start helper was corrected in the candidate source as well.
- A Go logging-permission test and theme allowlist regression checks are in the candidate CI workflow. A sysupgrade keep-path regression check is also added.
- The candidate validation run for head 5f91f221 completed with source checks, go test, go vet, the Go vulnerability scanner and MIPSLE smoke compilation. The vulnerability scan output explicitly said: No vulnerabilities found.
- The fresh focused r22/r26/r3 MIR3 APK build is run 131: https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/46678214858
- The updated 18-target r22/r26/r3 matrix is run 12: https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/46678214623. At this checkpoint both are still in progress/queued. Do not use the earlier r21/r25 candidate APK hashes for r22/r26.
- The source parity review found all nine existing CBI tabs, all existing option identifiers, all route paths and all four previous visual themes retained; it adds eight configuration options and Bangla Business. The two old MAC-based authentication endpoints return 410 intentionally.
- /tmp/voucher.log is now opened and chmodded 0600, including pre-existing log files.
- The new sysupgrade keep rule will include /data and /etc/openlink/credential.key in future sysupgrade backups. The verified November 30 configuration archive was created before this rule was packaged; its archive membership for the credential key must still be checked. Keep the separate /data backup too.
- The administrator UI still uses plain HTTP on port 7891 unless the deployment supplies a trusted HTTPS termination layer. This remains an explicit transport-security limitation.
