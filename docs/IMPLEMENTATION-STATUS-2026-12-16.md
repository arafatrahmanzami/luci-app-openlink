# OpenLink implementation and MIR3 status — 2026-12-16

This status supersedes the package/CI readiness statements in earlier dated implementation snapshots. Older snapshots remain in the repository as historical records.

## Repository and validation

- Repository: arafatrahmanzami/luci-app-openlink.
- Candidate branch: release-candidate/mipsle-20261129.
- The last completed source/payment validation checkpoint before the current documentation refresh was PR head `4c7cab916b2771d5747a4f8ac8d20fe64ca571c6`; source/MIPSLE validation passed in [run #49771057602](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49771057602) and payment-broker unit/security checks passed in [run #49771057656](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49771057656).
- The subsequent branch updates to this status, the release checklist and the full handoff are documentation-only; they do not modify production source or package Makefiles. Their own source and payment checks are re-run by CI. The last production-code checkpoint is `29ad3042c04d2d34156740035e34c1f7f9f41a94`.
- The SDK package-build job was intentionally skipped on the documentation-only PR update; the full r98/r93/r73 package build passed separately in run #49683464084 below. Payment-broker CI is unit/mock acceptance, not a real merchant sandbox transaction.
- PR #1 remains open, draft and unmerged against main. The PR base SHA is `73297e567a113397b43ff02d10fb7844c695c23b`; main remains unchanged.
- Current source checks include Go unit/regression tests, go vet, govulncheck, shell syntax with interpreter selection from shebang, frontend tests, OpenNDS BinAuth checks, theme allowlists, sysupgrade keep rules, MIR3 diagnostics, signer helper mock tests, Lua syntax, LuCI UCI/voucher-list tests, JSON validation and MIPSLE smoke cross-compilation.
- The manual-payment lifecycle regression fixture now derives its timestamp from current UTC rather than a fixed December 15, 2026 timestamp. This is a test-only fix; production payment behavior did not change.
- Generic CI shell syntax validation now invokes bash -n for Bash scripts and sh -n for POSIX shell scripts. The new local APK signer mock tests passed both successful-verification and failed-verification/cleanup cases. Mock tests do not constitute cryptographic signature verification.

## Exact X-WRT SDK package build

The exact r98/r93/r73 packages were built with the X-WRT 26.10 ramips/mt7620 SDK and inspected in [workflow run #49683464084](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49683464084). The build:
- verified X-WRT target ramips/mt7620, MIPSLE soft-float mipsel_24kc and musl;
- prepared the pinned X-WRT packages feed and host tools;
- built backend, LuCI and convenience meta packages;
- built APK 3.0.2-r5 compatibility reader;
- inspected every package with APK 3.0.5-r4 and APK 3.0.2-r5;
- checked package metadata/dependencies, file inventories/modes, payload manifests, backend ELF/Go build info, and bundle SHA-256 manifest;
- uploaded experimental artifact [#16947804975](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49683464084/artifacts/16947804975).

Outer GitHub artifact ZIP:
- size: 4,577,762 bytes
- SHA-256: d529a9406840333b8a31e6acbfa02ec24fe19897c2e90f06e10f03e4149b45a2
- expiration: 2026-12-30

| Package | Version | Architecture | Installed-size metadata | APK SHA-256 |
|---|---|---|---:|---|
| openlink-portal | 1.0-r98 | mipsel_24kc | 13,565,847 bytes | 3fbb782d9db4f38df773a78c6bbc003a059c0b50f413a5aa5eabb6452a89c35d |
| luci-app-openlink | 1.0-r93 | mipsel_24kc | 359,007 bytes | ca6875d05b57346c35b8b0edf0aa2d534fc4fba0270afe45c46ca2aa1a10025b |
| luci-app-openlink-captive-portal | 1.0-r73 | noarch | 1 byte | fd678b7fec9aea8780a20cd3aa5c70c1f05261beb118e3646ac06d1ae338b6cd |

Total package installed-size metadata: 13,924,855 bytes (~13.28 MiB). This value does not represent peak extraction/journal space or runtime memory. Backend ELF is 13,215,892 bytes.

The backend is a static ELF32 little-endian MIPS executable. Embedded Go build information confirms Go 1.27.4, GOOS=linux, GOARCH=mipsle, GOMIPS=softfloat and CGO_ENABLED=0. Both APK readers parsed and extracted all three packages. Package dependency floors:
- LuCI requires openlink-portal >=1.0-r98.
- Meta requires luci-app-openlink >=1.0-r93 and openlink-portal >=1.0-r98.

The package build used source head 334f9c717293a58a6f57a7efd53dfd393a89a796. Subsequent changes before the latest green source tests were confined to a Go test fixture, CI workflow, diagnostics/signing scripts and tests; production runtime source and package Makefiles did not change. The test-only Go fixture is excluded from the backend binary.

## Candidate functionality status

The release candidate includes:
- OpenNDS captive FAS portal and BinAuth integration;
- voucher lifecycle/batch administration, expiry, device concurrency and per-voucher rate/quota controls;
- Free Trial and Provider Pass, with configurable/default-off policies;
- durable lifetime and daily/monthly directional quota accounting and restart recovery;
- five portal themes including Bangla Business and Music;
- LuCI admin app and web admin panel;
- constrained 2.4 GHz/5 GHz voucher SSID binding for compatible AP sections;
- optional guest isolation, diagnostics and scoped IPv4 TTL / IPv6 Hop Limit controls;
- Browser, OpenNDS-observed MAC and Hybrid identity policies, optional consented account proof factors and manual identity review;
- per-device upload/download rate caps for next authorization;
- seven payment source routes and separate manual MFS request/reconciliation workflow;
- a limited, confirmation-based Telegram remote-admin subset.

These are source/package implementation claims, not a statement that every policy has passed on the live MIR3. Optional controls should remain disabled or unlimited until their specific router acceptance test passes. Telegram remote administration is not arbitrary shell or general router administration.

Payment limitations:
- No genuine end-to-end merchant sandbox transaction has been accepted through OpenLink.
- Rocket Bill Pay requires the official DBBL biller API guide, approved merchant/sandbox and verified wire-profile acceptance.
- Direct Nagad requires its own provider-issued merchant contract and sandbox; aggregator wallet channels are not direct APIs.
- Automatic Bangla QR fulfillment requires an acquirer/PSP/PSO merchant API and authoritative order-bound status lookup.
- Keep online payment plans disabled until genuine provider acceptance and secure broker deployment.

## Signing and current router trust

The CI APKs are unsigned. The build's --allow-untrusted flag appeared only in CI's local package extraction/inspection step; it was not used to verify signatures and does not approve installation.

Candidate branch now includes:
- scripts/mir3-readonly-audit.sh: read-only inventory of both possible APK installed DB locations, world/arch, public keys from both standard key directories, effective key precedence and SHA-256 fingerprints, redacted UCI, fw4/nftables, OpenNDS aggregate counts and process/resource data. It also inventories only already-staged OpenLink APKs in `/tmp` and the resolved `/etc/apk/cache` location, recording paths, sizes, hashes, package metadata and normal-trust verification results.
- scripts/sign-openlink-apks.sh: local signing helper that signs copies of the exact three packages, checks the original SHA256SUMS, enforces package versions/architectures and verifies each output with the captured router public-key set using normal trust. It never copies the private key.
- tests/sign-openlink-apks-mock.sh: mock success/failure, no-key-copy and failure-cleanup tests.
- docs/EXACT-APK-SIGNING.md: exact two-layer artifact extraction, hashes, signing procedure and verification commands.
- scripts/mir3-offline-solver-preflight.sh: router-side, normal-trust verification plus a no-network/no-cache/empty-repository forward solver simulation; checks installed database and world hashes before/after. Static shell/safety checks passed in current PR-head source validation run #49771057602; actual execution on the MIR3 is still outstanding. Rollback simulation must wait until the fresh inventory identifies exact trusted rollback APKs.

No real signature operation has been run because the firmware-trusted private key and fresh router public-key snapshot are available only in the user's private PVE/MIR3 environment. Do not put a signing key in Git, CI or chat.

## Newly reconciled historical MIR3 inventory — 2026-12-07

A saved, user-supplied router terminal capture dated December 7 was found and reviewed. It confirms the last recorded installed OpenLink set was backend `openlink-portal 1.0-r23`, LuCI `luci-app-openlink 1.0-r28`, and meta-package `luci-app-openlink-captive-portal 1.0-r4`. The package-manager version was APK 3.0.5 (OpenSSL flavor `apk-openssl 3.0.5-r4`); `apk --print-arch` reported `mipsel`, while `/etc/apk/arch` contained `mipsel_24kc`. The capture shows exact identity-hash pins for all three OpenLink entries in `/etc/apk/world`.

The same captured device state reports X-WRT/OpenWrt snapshot `r0-d4ebb18`, kernel `6.18.55`, OpenNDS `11.2.0-r1`, `nftables-json`, and `kmod-nft-bridge 6.18.55-r1` installed. This is historical December 7 evidence, not a December 16 refresh. Resource samples from that capture show overlay available 27,656 KiB, /tmp available 27,112 KiB, MemAvailable 9,520 KiB, no swap, and MemTotal 120,876 KiB. These values must be refreshed before any package decision.

A separate December 1 record confirms that backend r19 and LuCI r23 rollback APKs were staged and verified with the router's own keyring on that date. That older pair does **not** match the later December 7 installed state r23/r28/r4. The r19/r23 files are historical older fallback media, not the identified current rollback baseline. The exact r23/r28/r4 package files matching the world identity pins have not yet been located in this session, and no rollback simulation should be run using a guessed package set.
The untouched `main` branch currently builds backend r19, LuCI r23 and meta r1; those recipes also do not reproduce the December 7 r23/r28/r4 installed set. Do not use a newly built `main` package as a substitute for the exact installed baseline media.

## Outstanding deployment gates

1. Run scripts/mir3-readonly-audit.sh on the actual MIR3 and collect its mode-0600 archive. Refresh current /etc/apk/world, installed DB location, package architecture/priority, APK flavor/version, public-key trust, installed package set, OpenNDS/dependency versions, service state, overlay and memory.
2. On the PVE host, use the existing firmware-trusted private key to run scripts/sign-openlink-apks.sh against the exact bundle and fresh public-key snapshot. Verify these exact signed copies on the router with normal apk verify. Do not use an untrusted override for verification.
3. Run normal-trust, network-disabled, simulation-only forward and rollback solver checks against the exact same-snapshot installed DB/world and exact signed APKs. Do not refresh feeds, alter package DB/world or commit the proposed transaction. Confirm no unrelated packages, kernel or modules change.
4. Check last-known-good rollback package identity, signature and hashes.
5. Measure free overlay/tmpfs and peak transaction extraction/journal headroom; candidate backend RSS/CPU under representative load. The last supplied measurements are historical.
6. Prepare for the backend post-upgrade voucher service restart and LuCI rpcd reload/cache invalidation.
7. Obtain explicit authorization before any package transaction. Then perform controlled MIR3 acceptance for voucher/FAS, Trial/Pass, quotas/re-prompt, BinAuth callbacks, identity review, Wi-Fi/firewall isolation, TTL/Hop Limit, LuCI/themes, dashboard counts and rollback.
8. Preserve every existing backup and archive until r8 captive portal and voucher authentication acceptance tests pass.
9. Complete merchant sandbox/provider-contract work separately; keep payment plans disabled.

## Compatibility evidence caveat

The last supplied MIR3 inventory, dated 2026-12-07, reported X-WRT snapshot r0-d4ebb18, kernel 6.18.55, APK 3.0.5-r4 and OpenNDS 11.2.0-r1. The SDK generic kernel metadata reports 6.18.64 but did not ship staging_dir/target-mipsel_24kc_musl/kernel.version. The three OpenLink APKs contain no kernel modules. This does not establish exact whole-firmware/feed/package compatibility. Another reported discrepancy remains to recheck: /etc/apk/arch reported mipsel_24kc while apk --print-arch reported mipsel.

## Protected state

No candidate APK has been signed with the actual router-trusted private key, verified on the live router, installed or acceptance-tested. No live router setting or package database was changed. main remains untouched; PR #1 remains open/draft/unmerged. Preserve backups and rollback archives.
