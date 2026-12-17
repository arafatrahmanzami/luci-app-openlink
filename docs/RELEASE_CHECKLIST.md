# Live continuation addendum — 17 December 2026

**Candidate branch:** `release-candidate/mipsle-20261129`  
**Current branch head:** `43eeda1c5918721b7d1746a32491021ae09b9c5c` (latest commits after the successful source check are documentation/handoff updates).  
**Package recipes:** backend `openlink-portal 1.0-r100`, LuCI `luci-app-openlink 1.0-r96`, meta `luci-app-openlink-captive-portal 1.0-r76`. PR #1 remains draft/open/unmerged, based on `main`; `main` is not modified.

### Newly addressed UI and Telegram scope

- [x] Added a dedicated LuCI Services → OpenLink → Payments & Providers route which embeds the existing authenticated manager rather than duplicating the provider credential forms.
- [x] Both the CBI Payments & Providers tab and the Provider Info shortcut now point to the integrated LuCI route. The manager retains its existing session authentication, hosted-broker requests and write-only secret fields; provider secrets are not stored in UCI.
- [x] Added `admin_https_luci_origin`, constrained to the OpenLink HTTPS listener's same LAN IPv4 address, and validated it in the backend. The admin response emits a narrowly scoped `frame-ancestors` CSP allowing only that LuCI HTTPS origin. The manager refuses to embed when LuCI is HTTP or the browser origin does not exactly match.
- [x] Documented the prerequisites: the optional OpenLink Administrator HTTPS listener must be enabled with a valid IP-SAN certificate/key, and LuCI itself must independently be served over trusted HTTPS. This is not auto-provisioned and has not yet been smoke-tested on the live router.
- [x] Expanded Telegram remote administration with read-only network-interface, wireless-status (no Wi-Fi keys), DHCP lease, firewall-configuration and selected-service views.
- [x] Added a Telegram `/post router-service` operation protected by the existing user-bound one-time confirmation. Only `opennds`, `dnsmasq`, `odhcpd`, `uhttpd` and `rpcd` may be restarted; the action is restricted to `restart`, uses fixed init-script paths and has a timeout.
- [x] Deliberately retained the boundary against arbitrary shell/UCI, Wi-Fi/WAN/LAN/firewall edits, reboot, firmware and sysupgrade through Telegram. The new Telegram surface provides router inspection and a small restart allowlist, not unrestricted router-root administration.
- [x] Corrected the theme regression test's stale package pins from r95/r99/r75 to r96/r100/r76.
- [x] Updated `scripts/sign-openlink-apks.sh` and `scripts/mir3-offline-solver-preflight.sh` to require the exact r100/r96/r76 package filenames and versions; updated the signer mock and MIR3 static diagnostic assertions. The rollback solver remains pinned to the separate, exact signed r23/r28/r4 set.

### Validation for this continuation

- [x] Source validation/MIPSLE smoke passed on candidate code/docs head `5952487bddc38906a977d9668f67dc2889f4e9b4`: [run #50013174442](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/50013174442). All steps passed, including Go formatting, unit/regression tests, vet, vulnerability scan, shell checks, admin frontend, BinAuth, theme allowlists, Lua 5.1, LuCI transaction/form tests, JSON validation and MIPSLE smoke compilation.
- [x] Payment-broker checks passed on the current marker head `ea3aa814f993907f0fc9835ba556b7a476354110`: [run #50013329726](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/50013329726).
- [x] Source validation/MIPSLE smoke passed on marker head `ea3aa814f993907f0fc9835ba556b7a476354110`: [run #50013329857](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/50013329857). The branch's later commits through `43eeda1` only update release/handoff documentation.
- [ ] The final X-WRT r100/r96/r76 package build for the exact current marker head is queued at [run #50013317105](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/50013317105). The earlier #50012183678 build was launched before the final CBI tab routing update and is superseded; use the latest artifact only after collection/hash/metadata inspection.

### Remaining acceptance gates

- [ ] Fresh live MIR3 inventory, PVE signing with the existing router-trusted private key, normal-trust `apk verify`, offline forward/rollback `apk --simulate` and package-plan review. No router transaction has been run.
- [ ] Controlled live-router acceptance of LuCI/Payments embed, captive portal/FAS, voucher authentication, quotas, identity review, guest isolation, resource use and rollback. The new LuCI page has source and CI coverage only; it has not been browser-tested on the MIR3.
- [ ] Telegram bot acceptance against the real router and configured private-chat/control-admin allowlists. The router restart commands have unit/static coverage only. No bot token or Telegram user IDs have been put into the repository.
- [ ] Real provider sandbox and merchant acceptance remain outstanding. Direct Nagad and DBBL Rocket biller API still require official merchant contracts and sandbox onboarding; other adapters also require genuine provider-hosted transactions and authoritative status/reconciliation tests. Keep all paid plans disabled until those checks pass.
- [ ] Do not remove any existing backup/archive until r8 captive portal and voucher authentication acceptance tests pass.

**Release position:** this is still an experimental, unsigned candidate. The UI source limitation is addressed in code, and Telegram now supports broader inspection plus a fixed restart allowlist, but it is not unrestricted full-router configuration. Do not sign, install, enable paid plans, merge PR #1, or change the live MIR3 as part of this source-only work.

---

# OpenLink package and release checklist

## Current candidate checkpoint — 2026-12-17 (verified)

**Candidate branch:** `release-candidate/mipsle-20261129`  
**Current PR head:** `826cf9ab9160a41538f4f1937d2367cf904db5f6`  
**PR #1:** draft/open/unmerged; base `main` is untouched.  
**Package recipes:** backend `openlink-portal 1.0-r99`, LuCI `luci-app-openlink 1.0-r95`, meta `luci-app-openlink-captive-portal 1.0-r75`.

### Candidate implementation and regression fixes

- [x] Fixed the LuCI voucher-update handler's validator lexical-scope defect by importing a shared validator module before any POST handler.
- [x] Fixed batch voucher creation to parse and forward real daily/monthly upload/download quota values; update, single-create and batch-create now share the same bounded parser and timezone rules.
- [x] Added Lua 5.1 unit tests for integer and price bounds, recurring quotas, timezone validation and malformed inputs; added static checks that update/create/batch handlers are wired to the shared validator.
- [x] Source/MIPSLE validation passed on the exact current PR head `826cf9ab9160a41538f4f1937d2367cf904db5f6` in [run #49975812234](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49975812234).
- [x] Payment-broker unit/security checks passed on the exact current PR head in [run #49975812364](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49975812364).
- [x] X-WRT 26.10 SDK package build passed in [run #49973837490](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49973837490). It built all three r99/r95/r75 packages, the APK 3.0.2-r5 compatibility reader, and inspected package metadata, ELF, modes and payload hashes.
- [x] GitHub compare `019c23b3ad9063cdb3095ceba8c53767394eaf33...826cf9ab9160a41538f4f1937d2367cf904db5f6` shows the 19 commits after the SDK package-build source changed only docs, scripts and tests/fixtures; no production package payload file or Makefile changed. The SDK package payloads therefore correspond to current production code.

### Exact unsigned package artifact

- [x] Downloaded and independently verified artifact [#17081280546](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49973837490/artifacts/17081280546), `openlink-xwrt-26.10-ramips-mt7620-apk-packages-experimental`, 4,579,975 bytes; expires 31 December 2026.
- [x] Outer artifact SHA-256: `a58724e042c645514c2e708faf6be1f50d3427549ba133d0bdafec953f863ed9`.
- [x] Inner `openlink-xwrt-26.10-mt7620-apk-packages.tar.gz` SHA-256: `a7a844554fdb27bb141d3831c9f381070ac4a414433ad2110ba8334602993f5c`; every entry in the inner `SHA256SUMS` passed verification.
- [x] Exact packages and individual SHA-256:
  - Backend `openlink-portal 1.0-r99`, `mipsel_24kc`, installed-size 13,571,416 bytes; `000c6aa0338da95a35b829e5f3b9b02e103d7288a964e1d4a68b916a5a528a21`.
  - LuCI `luci-app-openlink 1.0-r95`, `mipsel_24kc`, installed-size 361,106 bytes; `47e85ddd118eebc64c764390bce2f79f694fab9f1b0cbf88eab4f8429252932c`.
  - Meta `luci-app-openlink-captive-portal 1.0-r75`, `noarch`, installed-size 1 byte; `6aa724e204a9221c48a0d4c8b35a8fd7ce141a7e11838ecd937e4813fb40d9ec`.
- [x] Combined declared installed-size metadata is 13,932,523 bytes (~13.29 MiB). This is not extraction/journal peak space or runtime RSS.
- [x] X-WRT APK 3.0.5-r4 and rebuilt APK 3.0.2-r5 readers both parsed/extracted all packages; metadata, file modes, payload hashes and bundle manifest passed.
- [x] Backend is a statically linked ELF32 little-endian MIPS executable; embedded Go 1.27.4 build information confirms `linux/mipsle`, `GOMIPS=softfloat`, `CGO_ENABLED=0`; ELF size 13,215,892 bytes.
- [ ] **Signing remains outstanding.** All packages are unsigned. Sign copies only on the authorized PVE maintainer host using the existing private key, which must never enter GitHub, CI or chat. Use a fresh MIR3 trust snapshot and the updated [signing guide](EXACT-APK-SIGNING.md).
- [ ] Verify the exact signed outputs on the MIR3 using normal `apk verify`; no untrusted override.

### Remaining MIR3 verification and acceptance

- [ ] Run a fresh read-only MIR3 audit. The last supplied capture is dated 7 December 2026; it is not current.
- [ ] Reconcile `/etc/apk/arch=mipsel_24kc` versus historical `apk --print-arch=mipsel`; capture the current APK variant/version, both installed DB candidate paths, `/etc/apk/world`, public-key trust, OpenNDS/dependency versions, service state, overlay, /tmp and memory.
- [ ] Review the SDK's generic Linux kernel metadata (`6.18.64`) against the historical firmware kernel (`6.18.55`). The SDK omitted `kernel.version`; the OpenLink APKs have no kernel-module dependency and the direct `kmod-nft-bridge` dependency is absent by design, but this does not replace the current router package solver check.
- [ ] Run normal-trust forward and rollback solver simulations on the live MIR3 using the exact signed local files, freshly captured DB/world and no network/cache/logfile/repositories. Review the whole plan and confirm installed DB/world hashes are unchanged.
- [ ] Rollback package recovery: the PVE audit's first-pass meta r4 hash equals the unsigned APK, so reject that set. Recover the three same-attempt retry outputs from `run139-20261203/signed-retry-20261203/`: backend `408b56b247f11e29921cdfeb3d6e3838af5ec21e9cfec48a070a556f8adb48a5`, LuCI `5e7b58593d76b1afcbd78a4516cce22fc2f2015abb4c435b938debd7af77168a`, meta `6e1baee1c8da4ed21cca49705a8d9d339aa320a890fa7f4065dac1d899daeca8`. The candidate rollback helper pins all three hashes and performs simulation only; no router run has occurred.
- [ ] Confirm no unrelated base-system, kernel, module package change or removal is proposed.
- [ ] Measure real extraction/journal headroom and candidate backend RSS/CPU. Previous ~27 MiB overlay and ~9.5 MiB MemAvailable readings are historical.
- [ ] Run separately authorized controlled MIR3 acceptance for portal/FAS, vouchers, Free Trial/Provider Pass, quota persistence/recovery/re-prompt, identity/manual review, firewall/Wi-Fi/DHCP/DNS, LuCI, themes, CPU/RAM and rollback. Keep every backup/archive until r8 captive-portal and voucher-auth acceptance passes.

### Remaining payment and product gates

- [ ] No genuine merchant sandbox checkout has passed end-to-end through OpenLink. Complete provider-hosted checkout, authoritative server-side status, callback/IPN, replay/duplicate/late event, amount/currency binding, reconciliation and exactly-once voucher fulfillment tests before enabling a plan.
- [ ] Direct Nagad needs the official merchant API guide and sandbox credentials; public customer Merchant Pay information is not an API contract.
- [ ] Rocket Bill Pay needs DBBL's official biller API contract, approved biller account and sandbox credentials. Mock contract mapping is not DBBL acceptance.
- [ ] Direct acquirer Bangla QR requires the acquiring PSP/PSO contract and authoritative payment-status interface. SSLCOMMERZ Invoice QR source support exists, but production QR requires Business KAM activation.
- [ ] bKash, PayStation, shurjoPay, PortPos and aamarPay routes still need their genuine merchant sandbox acceptance; aggregator wallet channels must not be described as direct wallet integrations.
- [ ] LuCI Payments & Providers is a secure deep link into the authenticated hosted Payment Manager, not a native CBI credentials editor. Router HTTPS administration is **disabled by default**; configure a valid local HTTPS bind/certificate before using provider-secret forms. Merchant secrets remain off UCI and are encrypted at the hosted broker.
- [ ] Google Pay requires an eligible PSP/acquirer and merchant approval. Do not mark Apple Pay as a Bangladesh-ready route based on this candidate.

### Release safeguards

No candidate package has been signed or installed. No live MIR3 configuration, `main`, or recovery archive was changed. Keep all online payment plans disabled. Keep PR #1 draft/unmerged. Do not delete backups before the stated r8 captive-portal and voucher-auth acceptance milestone.

---

## Reconciled MIR3 baseline and rollback gate — evidence dated 2026-12-07

A saved user-supplied read-only router capture was reviewed after the original checklist was written. It records:
- Installed backend `openlink-portal 1.0-r23`.
- Installed LuCI `luci-app-openlink 1.0-r28`.
- Installed convenience package `luci-app-openlink-captive-portal 1.0-r4`.
- APK 3.0.5 (reported `apk-openssl 3.0.5-r4)); `apk --print-arch` reported `mipsel`, while `/etc/apk/arch` contained `mipsel_24kc`.
- OpenNDS 11.2.0-r1, kernel 6.18.55, and `/etc/apk/world` entries containing exact identity-hash pins for the three installed OpenLink packages.
- Historical resource samples: overlay available 27,656 KiB, /tmp available 27,112 KiB, MemAvailable 9,520 KiB, no swap. These figures are not current measurements.

The December 1 r19 backend / r23 LuCI rollback files were hash- and signature-verified on the router at that earlier date. They do not match the later December 7 r23/r28/r4 installed set and remain only an older fallback. The later run139 PVE audit names a signed r23/r28/r4 set with hashes, while the archived bundle itself contains unsigned APKs only. The signed file bytes must be recovered from PVE/verified private backup, then compared to a fresh live inventory and checked by the router's normal keyring. Candidate helper `scripts/mir3-rollback-solver-preflight.sh` performs only normal-trust verification plus a no-network, empty-repository, simulation-only local-file solver request and verifies DB/world hashes are unchanged. It has not been run on the MIR3.

The new router audit must capture the fresh installed database, world, keyring and live resource state. Then recover the exact matching baseline APK files from the authorized PVE archive/build tree, compare their identity metadata to the captured database/world, and verify them with the router's normal trust store. If those original packages are unavailable, document and separately approve an older rollback target before simulating it. No rollback simulation may be described as complete using guessed versions.

---
## Historical r98/r93/r73 candidate package checkpoint — 2026-12-16

This is the current package-build checkpoint. Historical sections below are retained for audit history and must not override this section.

- [x] Candidate branch is release-candidate/mipsle-20261129; source validation/MIPSLE smoke and payment-broker unit/security checks passed on pre-refresh candidate head `97baafe90c9e592e94c3913bab05b2917a37fcd8` in [source run #49820789546](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49820789546) and [payment run #49820789523](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49820789523). This head was a documentation-only update after the application-code checkpoint; PR #1 remains open, draft and unmerged against main.
- [x] Source validation and MIPSLE smoke build passed, including Go tests/vet/vulnerability scan, interpreter-aware shell syntax, frontend/LuCI/JSON checks, MIR3 diagnostic-script tests and the MIPSLE backend smoke cross-compile, in [run #49820789546](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49820789546).
- [x] Payment-broker unit/security checks passed in [run #49820789523](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49820789523). This is mocked/unit acceptance, not live merchant sandbox acceptance.
- [x] The 24-hour manual-payment lifecycle test now derives its fixture from `time.Now().UTC()` instead of a fixed date, preventing calendar-time expiry from breaking CI.
- [x] Generic shell syntax CI now selects `bash -n` or `sh -n` based on each script's shebang. The new mock signer tests exercise both successful normal-trust verification and rejected verification; the private key is not copied into output.
- [x] Candidate-only deployment-preparation changes after package build do not change package runtime payloads or Makefiles: the diff since the package build base is limited to CI, documentation, scripts/tests and one `_test.go` fixture.
- [x] Exact X-WRT 26.10 ramips/mt7620 SDK package build and collection/inspection passed in [run #49683464084](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49683464084).
- [x] Uploaded package artifact [#16947804975](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49683464084/artifacts/16947804975), size 4,577,762 bytes; outer artifact SHA-256 d529a9406840333b8a31e6acbfa02ec24fe19897c2e90f06e10f03e4149b45a2. The artifact expires 2026-12-30.
- [x] Exact packages:
  - Backend openlink-portal 1.0-r98, mipsel_24kc; APK SHA-256 3fbb782d9db4f38df773a78c6bbc003a059c0b50f413a5aa5eabb6452a89c35d; installed-size metadata 13,565,847 bytes.
  - LuCI luci-app-openlink 1.0-r93, mipsel_24kc; APK SHA-256 ca6875d05b57346c35b8b0edf0aa2d534fc4fba0270afe45c46ca2aa1a10025b; installed-size metadata 359,007 bytes; dependency floor openlink-portal >=1.0-r98.
  - Meta luci-app-openlink-captive-portal 1.0-r73, noarch; APK SHA-256 fd678b7fec9aea8780a20cd3aa5c70c1f05261beb118e3646ac06d1ae338b6cd; installed-size metadata 1 byte; dependency floors luci-app-openlink >=1.0-r93 and openlink-portal >=1.0-r98.
- [x] Both X-WRT APK 3.0.5-r4 and rebuilt APK 3.0.2-r5 readers parsed and extracted all three packages; package metadata and payload mode/hash inventories passed. Bundle SHA256SUMS passed.
- [x] Backend ELF inspection passed: statically linked ELF32 little-endian MIPS; embedded Go 1.27.4 build info confirms linux/mipsle, GOMIPS=softfloat and CGO_ENABLED=0. Backend ELF size 13,215,892 bytes.
- [x] Total candidate package installed-size metadata is 13,924,855 bytes (about 13.28 MiB). This is metadata, not peak transaction scratch-space or runtime RSS.
- [x] Source-level signing preparation added: `scripts/sign-openlink-apks.sh` signs copies only, requires APK 3.0.5, checks the exact source manifest and architectures, and verifies each signed copy against the captured router public-key trust set without `--allow-untrusted`. The private key is read in place and is never copied into the output. Mock success/failure tests passed; actual signing with the router-trusted private key remains outstanding.
- [x] MIR3 read-only inventory now captures both /etc/apk/db/installed and /lib/apk/db/installed when present, both /etc/apk/keys and /lib/apk/keys public-key directories, effective key precedence and public-key SHA-256 fingerprints.
- [x] The read-only MIR3 audit now inventories already-staged OpenLink APKs in `/tmp` and the resolved `/etc/apk/cache` path, recording file paths, sizes, SHA-256, metadata identity hashes and normal-trust verification status. It does not extract, delete or change package files.
- [x] Added router-side read-only forward solver helper `scripts/mir3-offline-solver-preflight.sh`. It verifies the exact signed bundle with the router's default keyring, validates r98/r93/r73 names/versions/architectures, and runs the APK solver with `--no-network --no-cache --simulate --repositories-file /dev/null`. It checks installed DB/world hashes before and after. Static shell and safety checks pass in current source run #49820789546; no MIR3 execution has been performed yet.
- [ ] Run the new local signer on the authorized PVE host with the pre-existing private key corresponding to the current router trust store. No signing key is in Git, CI or chat. Verify these same signed files on the router with its normal keyring. See [exact APK signing procedure](EXACT-APK-SIGNING.md).
- [ ] Obtain a fresh MIR3 audit archive and confirm the effective installed DB location, world file, package architecture, apk variant, trusted keys, OpenNDS/dependency versions, service state, overlay and memory. The last user-supplied inventory is dated 2026-12-07 and is not current deployment evidence.
- [ ] Run the new forward preflight on the MIR3 against the exact signed APKs and freshly captured package DB/world. It uses no network, no cache, no logfile, no configured repositories and simulation-only mode. Review the plan for unrelated changes/removals and verify the DB/world hashes remain unchanged. Then recover exact signed r23/r28/r4 baseline APKs matching the December 7 world identity pins (or explicitly assess an older fallback) and run a separate normal-trust rollback simulation. No feed refresh, untrusted override or transaction commit.
- [ ] Confirm no unrelated dependency, base-system, kernel or module change/removal is proposed. Validate the last-known-good rollback package set and signatures.
- [ ] Measure net installed-space delta, /tmp/journal/extraction headroom and candidate backend RSS/CPU using current router measurements. The prior overlay/MemAvailable samples are historical.
- [ ] After all evidence has been reviewed, obtain explicit authorization before any package transaction. Then perform controlled MIR3 acceptance for voucher/FAS, trial/provider pass, quotas, OpenNDS callbacks, identity review, firewall/Wi-Fi isolation, TTL/Hop Limit, LuCI and rollback. Keep all prior backups/archives until r8 captive-portal and voucher-auth acceptance tests pass.
- [ ] Complete genuine merchant sandbox acceptance and external contract validation separately. Keep all online payment plans disabled; unit/mocked tests do not certify a provider connection.

**ABI evidence limitation:** The SDK did not ship staging_dir/target-mipsel_24kc_musl/kernel.version. Generic SDK metadata reports kernel 6.18.64; the last supplied router inventory reported 6.18.55. The three OpenLink APKs contain no kernel modules, but this missing evidence does not establish whole-firmware/feed/package compatibility.

**Signing and installation status:** The CI packages are unsigned. The CI --allow-untrusted flag was used only for local package inspection/extraction. No package has been signed with the router's private key, verified on the live router, installed, or acceptance-tested. No router setting or backup was changed.

---

## Current identity, payments and package checkpoint — 2026-12-15

This checkpoint records the Rocket Bill Pay source integration, the latest manual-payment notification hardening and the last successful X-WRT package build. It does not authorize live payments or router installation.

- [x] Candidate identity factors implemented at source level: hosted Twilio Verify SMS, Google OIDC and Meta/Facebook Login required proofs; guest-consented DHCP and coarse browser-environment review signals; fail-closed Risk-based Hybrid policy; administrator identity review queue and popup.
- [x] Privacy safeguards: default-off factors, separate provider/weak-signal consent, revocable weak-signal consent after admin disable/mode change, bounded RAM-only DHCP pre-consent buffer, keyed-digest storage/expiry, fail-closed OAuth walled-garden check and mode-mismatch warning.
- [x] Seven independently selectable payment routes are implemented in source: SSLCOMMERZ hosted checkout, direct bKash v1.2.0-beta, PayStation hosted aggregation, shurjoPay hosted checkout, PortPos v2, aamarPay hosted checkout and the separate contract-mapped Rocket Bill Pay TrxID workflow.
- [x] Rocket Bill Pay source workflow: encrypted sandbox/live credential slots, bank-profiled bill-number generation, durable order-bound bill reference, customer TrxID submission, server-side status verification, exact biller/bill/TrxID/BDT amount binding, replay protection and admin reconciliation. The exact DBBL wire profile and merchant sandbox acceptance are still external prerequisites; mocked tests are not DBBL certification.
- [x] Manual bKash/Nagad/Rocket payment requests support request IDs, pending/review/reject/operator-confirmed approval, duplicate-safe voucher fulfillment, terminal-only archive, redacted export and encrypted off-router archive backup/preview restore. A customer TrxID, screenshot or SMS is not payment proof.
- [x] Added provider-specific mocked broker tests for all seven adapters and credential isolation/fingerprint and plan-provider tests. No genuine merchant sandbox end-to-end transaction has yet been accepted through OpenLink.
- [x] Removed the unused direct `kmod-nft-bridge` dependency after auditing quota code: OpenLink uses nftables family `inet` table `openlink_quota`.
- [x] Historical package recipes r96/r88/r69, r97/r89/r70 and r97/r90/r71 source checkpoints were built or validated as recorded in their linked runs; those artifacts do not represent the current source. Current recipes are backend `openlink-portal 1.0-r98`, LuCI `luci-app-openlink 1.0-r93` (requires backend r98), and meta-package `luci-app-openlink-captive-portal 1.0-r73` (requires LuCI r93/backend r98). Exact r98/r93/r73 source checks, Go tests/vet/vulnerability scan, LuCI tests and MIPSLE backend smoke build passed on candidate code commit `a5ef168bdcef1ab0c330c0f98e48ce1c5d8dc2f4` in [run #49606352383](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49606352383). The full X-WRT 26.10 SDK three-APK build and dual-reader inspection for these exact revisions remain pending.
- [x] Manual MFS submission/review/reject/operator-confirmed approval notifications now use generic, privacy-minimized messages; notification-store failures are logged, not silently ignored. Regression tests verify submission/review/reject/confirmed-approval events and ensure customer references, payer phone, IP and MAC are absent. Final PR source/MIPSLE validation passed in [run #49372301726](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49372301726).
- [x] Rocket Bill Pay now rejects GET contract profiles so merchant API credentials cannot be exposed in URL query strings; JSON/form request bodies use POST. A regression test asserts GET rejection. If DBBL's actual contract requires another protocol, review and implement a dedicated safe transport before enabling the route. Current-head source validation is green in #49376401822 and broker tests are green in #49376400841.
- [x] Built and inspected the current r96/r88/r69 X-WRT 26.10 APK set in [PR run #49376401822](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376401822/artifacts/16803477316); downloaded [artifact #16803477316](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376401822/artifacts/16803477316) and independently verified its 4,565,422-byte ZIP SHA-256 `a404f3675437c7c28f95ac0b9ac568441f123baa9c0a063bd53090f085946fe0`, inner archive manifest, all three APK hashes, package metadata and dual-reader inspection. The older r95/r87/r68 artifact #16802323245 and r94/r86/r67 artifact #16795169987 are superseded.
- [x] Current r96/r88/r69 source/MIPSLE validation and payment-broker unit/security checks passed in PR runs #49376401822 and #49376400841. The final source/MIPSLE validation checkpoint passed in #49381262335 and broker checks passed in #49381262277; subsequent branch commits changed documentation only. The matching three-APK SDK build and dual-reader artifact inspection completed successfully in #49376401822.
- [x] Full X-WRT 26.10 `ramips/mt7620` SDK build and three-APK inspection passed for historical r95/r87/r68 in [run #49374359343](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49374359343). The bundle is [artifact #16802323245](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49374359343/artifacts/16802323245); `BUILD-INFO.txt` confirms r95/r87/r68, APK 3.0.5-r4 and rebuilt APK 3.0.2-r5 readers both extracted all three packages, and the package/payload SHA-256 manifest passed. This bundle is unsigned and superseded by r96/r88/r69.
- [ ] Obtain the current DBBL-issued Bill Pay Biller API guide, registered biller approval and sandbox credentials through the authorized business representative. Review the exact protocol; add and test XML/signature/encryption support only if required by the real contract. Perform a genuine bill payment and authoritative TrxID query before enabling the route.
- [ ] Obtain Nagad's current merchant-issued API contract and sandbox credentials before implementing a direct Nagad adapter. Aggregator-hosted Nagad channels are separate and require their own merchant-account eligibility and transaction acceptance.
- [ ] Obtain a Bangla QR acquirer/PSP/PSO merchant API contract for order-bound QR creation and authenticated status/reconciliation before implementing automatic QR fulfillment. Do not invent QR payloads or treat screenshots/receipts as proof.
- [ ] Complete genuine sandbox end-to-end acceptance for each provider/channel intended for activation, including callbacks, amount/currency binding, timeout, duplicate/late event, reconciliation, refund/reversal and exactly-once voucher fulfillment. No merchant credentials or genuine transactions have been provisioned by this source work.
- [ ] Deploy and provision the hosted broker securely; keep merchant secrets and the provider master key off-router, out of source control, CI and chat. Keep online payment plans disabled until provider-specific acceptance is complete.
- [ ] Build and dual-reader inspect the exact r98/r93/r73 APKs; verify package metadata, dependencies, file modes, ELF ABI and all checksums. The available r97/r89/r70 artifact #16841815309 predates the Music Theme upload UI and is not a substitute.
- [ ] Sign the exact r98/r93/r73 APKs with a private key trusted by the current router and verify with the router keyring. The published CI APKs are unsigned experimental outputs; local `--allow-untrusted` use was for extraction/inspection only, not signature verification.
- [ ] Refresh the MIR3 inventory, including complete `/etc/apk/db/installed`, `/etc/apk/world`, trusted keys, installed package versions and current kernel/package provenance. Confirm the existing `nftables-json` dependency chain and `kmod-nft-core` satisfaction without any kernel-module upgrade or replacement.
- [x] Add passive read-only MIR3 evidence collectors for issues #2/#3/#5 and package inventory; documented in [MIR3 acceptance diagnostics](MIR3-ACCEPTANCE-DIAGNOSTICS.md) and covered by static shell checks. Static diagnostic test passed as part of source/MIPSLE run #49451504384; actual router output and measurements remain pending.
- [x] Implement per-device upload/download speed caps for the next voucher, Free Trial or Provider Pass authorization. Zero inherits the baseline; the lower of a device cap and an inherited nonzero rate is applied. Active sessions remain unchanged. Backend tests and the fresh-session MIR3 throughput test are still being validated.
- [ ] Run normal-trust offline forward and rollback solver simulations against that exact router state; measure package transaction scratch space, candidate runtime RSS/CPU and rollback behavior.
- [ ] Complete controlled MIR3 acceptance for voucher login, Free Trial/Provider Pass, quotas/re-prompt, OpenNDS callbacks, identity conflicts/manual review, LuCI, dashboard/session counts and recovery. Preserve every existing backup and rollback archive until captive-portal and voucher-auth acceptance tests pass. No candidate package has been installed; main and the live router remain untouched.

## Older package checkpoint and history

### Latest recurring-quota package evidence — 2026-12-07

- [x] Source validation and X-WRT package build passed in [run 47801810891](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47801810891).
- [x] Built backend r52, LuCI r58 and meta r37 for `ramips/mt7620`; APK dependency floors inspected.
- [x] APK 3.0.5-r4 and rebuilt APK 3.0.2-r5 readers parsed/extracted package metadata and payloads.
- [x] Artifact [16053371362](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47801810891/artifacts/16053371362) downloaded independently; outer ZIP and inner tar integrity passed; all archive SHA256SUMS entries passed.
- [x] Outer ZIP SHA-256: `2fbc87bb590f97070c1c7b6fc41548df3b908ad5d15419dd669672b8c57ad49d`; inner tar.gz SHA-256: `2b768c59d63761bae260e867d6a4eae56ffb5026a472dc582d871aef2710f5ab`.
- [x] Backend APK SHA-256: `b38bf4a5bafb7a0262d87c1897bc7c5898342b49aebad00dc8f306aad97ed632`; LuCI APK SHA-256: `cf2a0b38345c863c90bbbc4b78673ca46c5838ff465f691559005a11991124c2`; meta APK SHA-256: `6016d754e28d96372b73446136aaffab30f95abc99f4de327dde26b14816174a`.
- [x] Backend installed-size metadata 12,782,493 bytes; backend ELF file 12,231,348 bytes.
- [ ] All three APKs remain unsigned; signing, strict trust verification, offline forward/rollback solver tests, storage/RSS measurement and MIR3 runtime acceptance remain incomplete.

### Completed source and package evidence

- [x] Candidate branch: `release-candidate/mipsle-20261129`; PR #1 remains draft/open/unmerged; `main` remains `55e34ff0f2193a8b8fb3c88b6217ae50243ce3ec`.
- [x] Source and backend MIPSLE validation passed on application source head `be89ea020d107634d528a79944983ba6387d23f9` in run [47760716497](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47760716497).
- [x] X-WRT 26.10 `ramips/mt7620` package build run [47760716497](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47760716497) built all three APKs and completed collection/inspection/upload.
- [x] Verified package revisions are backend r49, LuCI r55, meta r34. LuCI requires backend >=r49; meta requires LuCI >=r55 and backend >=r49.
- [x] Artifact `16034447403` was independently downloaded; outer ZIP digest, internal tar, all `SHA256SUMS` entries, package payload manifests, architecture, dependency floors and two APK reader extraction checks passed.
- [x] Backend ELF is MIPS32 little-endian, statically linked and stripped; MIPS soft-float and ELF bounds checks passed.
- [x] Current source contains per-voucher authenticated idle-timeout policy and OpenNDS optional ninth auth argument. Upstream issue #778 is completed on openNDS 12.0.0beta.
- [x] The PR description and README now describe the r49/r55/r34 candidate, current payment limitations, OpenNDS #778/#779 status and the December 7 MIR3 evidence.
- [x] Metadata-refresh run [47765133683](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47765133683) completed source validation, all three package builds, compatibility-reader inspection, package collection and upload. Refreshed artifact `16037360516` outer SHA-256 `f8063e872454b3c7058cedb45e35598f417f538ba5689ce6a5d6b26d879bf845`; see [current status](IMPLEMENTATION-STATUS-2026-12-07.md).

### Current device/signing gate — not complete

- [ ] Sign the exact final r78/r78/r59 APK files on the authorized PVE/build host using the existing firmware-trusted private key. Do not expose or upload the private key.
- [ ] Verify those exact signed files with the host key store and actual router `/etc/apk/keys`; record exact signed-file hashes. The previous r21/r25/r3 and unsigned r49/r55/r34 artifacts do not authenticate r52/r58/r37.
- [ ] Obtain the exact same-snapshot `/etc/apk/db/installed` and `/etc/apk/world`; run forward and reverse/rollback APK solver simulations offline with networking disabled and no mutable feed refresh.
- [ ] Verify exact SDK/firmware feed provenance. The candidate uses X-WRT 26.10 SDK; the live device is reported as X-WRT/OpenWrt SNAPSHOT r0-d4ebb18. Matching target/architecture/APK version is necessary but not sufficient.
- [ ] Assess net installed-space and peak temporary extraction/journal headroom. Measure candidate backend runtime RSS and CPU under representative operation; the current point-in-time MemAvailable is low and candidate binary is larger.
- [ ] Account for the backend post-upgrade voucher service restart and LuCI RPCD/cache reload; prepare an explicit interruption and rollback plan.
- [ ] Validate openNDS v12 separately before expecting per-client idle-timeout enforcement. Current live openNDS is 11.2.0-r1.
- [x] Build the daily/monthly quota candidate packages (backend r52, LuCI r58, meta r37); source and package checks passed in run 47801810891. Signing and device acceptance remain incomplete.
- [ ] Verify schema migration, independent daily/monthly directional accounting, concurrent reservations, BinAuth settlement, timezone/calendar rollover and startup recovery on a controlled MIR3; see [QUOTA-ARCHITECTURE.md](QUOTA-ARCHITECTURE.md). The candidate controls are present but default to zero and must remain disabled on the live router until these gates pass.
- [ ] Complete the full MIR3 runtime acceptance matrix before any installation decision. The live router is untouched and no installation is authorized by this checklist.

## A. Source and CI gate

- [ ] Confirm the candidate commit and branch are based on the current OpenNDS package source baseline, not the older standalone NoDogSplash prototype.
- [ ] Confirm Go formatting, unit/regression tests, and go vet pass.
- [ ] Confirm shell scripts pass syntax checks and tracked JSON files parse successfully.
- [ ] Confirm the backend cross-compiles for the documented target ABI.
- [ ] Review changes to package Makefiles, UCI defaults, init scripts, rpcd/ACL permissions, and persistent-data migrations.
- [ ] Verify that no credentials, router backups, runtime databases, private FAS keys, client records, or signing keys entered the commit.

## B. Matching X-WRT SDK package build

For the currently documented baseline, use the matching X-WRT build tree/SDK and its staged Go toolchain. Do not substitute a generic Go binary smoke build for an OpenWrt package build.

- [x] Build openlink-portal r49, luci-app-openlink r55, and luci-app-openlink-captive-portal r34; the December 7 metadata-refresh run 47765133683 passed. This artifact predates recurring quota code.
- [x] Build openlink-portal r52, luci-app-openlink r58 and luci-app-openlink-captive-portal r37 from the latest full-list recovery source in run 47801810891. Previous r49/r55/r34 packages are historical and do not contain recurring quotas.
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
- [ ] Verify daily/monthly quota create, edit, batch, exhaustion, calendar rollover, duplicate/missing BinAuth callback, restart recovery and captive re-prompt paths before enabling any non-zero limits.
- [ ] Per-voucher concurrent-device policy (1-16 for reusable vouchers, 1 for single-use) is verified for create, edit, batch create, slot exhaustion, deauthentication slot release and reboot recovery.
- [ ] Per-voucher upload/download rates and nftables data quota are verified in both directions, including exhaustion and cleanup.
- [ ] Free Trial combined upload+download data allowance is checked on the MIR3; usage persists across backend restart and is finalized on OpenNDS deauthentication.
- [ ] Provider Pass combined upload+download allowance is checked for each renewal cycle; previous kernel counters are never reset by renewal.
- [ ] Missing/mismatched nft quota counters fail closed; they do not silently restore a full allowance to an active session.
- [ ] Quota exhaustion blocks subsequent traffic, and the actual OpenNDS portal re-prompt/deauthentication behavior is measured and documented (do not assume immediate deauth).
- [ ] Custom Provider Pass interval settings work for minutes/hours/days/weeks/months/years, including month-end and leap-year boundaries.
- [ ] Bangla Business theme is visually checked on mobile and desktop browser clients; provider/business values are escaped and existing voucher/Trial/Pass forms work.
- [ ] Dashboard live-client statistic is checked against `ndsctl json` and reflects actual OpenNDS sessions, not voucher records alone ([issue #5](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5)).
- [ ] Keep online payment plans disabled until the broker is deployed securely, SSLCOMMERZ and bKash pass genuine provider sandbox end-to-end acceptance, merchant callbacks and authoritative status/reconciliation are verified, and rollback/duplicate-event cases pass. Current source adapters and mocked tests are not proof of a live provider integration. Direct Nagad/Rocket remain blocked on official merchant-issued contracts.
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

Historical experimental X-WRT 26.10 18-target matrix results are retained as build evidence only. The older MIR3 ramips/mt7620 r49/r55/r34 package build in run 47760716497 is historical and superseded by the current r98/r93/r73 candidate recorded at the top of this checklist. All artifacts remain experimental until signed and verified against the target firmware; no target has runtime certification from these CI builds.

## Historical MIR3 pre-install evidence checkpoint (2026-12-01)

> **Historical-only caution:** the December 1 notes below record an earlier r19/r23 installed state and r21/r25/r3 upgrade trial. A later user-supplied December 7 router capture records backend r23, LuCI r28 and meta r4 installed. Therefore the r19/r23 pair below is not a matching rollback baseline for the later state. See the current December 16 MIR3 baseline section above and do not reuse the December 1 solver plan as current evidence.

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

## Historical candidate r22/r26/r3 and security gate (2026-12-01)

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
