# OpenLink CI and package-build policy

## Automatic source validation

`.github/workflows/backend-tests.yml` runs on pushes to `main` and
`release-candidate/mipsle-20261129`, and on pull requests targeting `main`.
It runs Go tests/vet/vulnerability checks, shell and Lua validation, LuCI
transaction tests, JSON checks, and a MIPSLE soft-float smoke cross-compile.

Path filters exclude documentation-only changes. Changes to production source,
tests, package recipes, packaging workflows, or validation workflows continue
to trigger the relevant checks.

The MIPSLE smoke artifact is **not** an installable router package.

## Manual MIPSLE APK package build

`.github/workflows/xwrt-sdk-package-build.yml` supports manual dispatch and reusable-workflow calls. The main validation workflow invokes it after source validation for (a) a deliberately marked one-shot candidate push with a commit message beginning `[package-build]`, or (b) the candidate PR when its title begins `[package-build]`. The PR-title path is intentionally restricted to `release-candidate/mipsle-20261129`; ordinary source/PR commits do not start a full SDK build. The package workflow downloads and prepares the pinned X-WRT 26.10 SDK, builds the pinned packages feed host tools, compiles all three OpenLink APKs, and inspects them with the firmware-era APK reader and ELF checks.

Run the package workflow after a group of package-affecting candidate changes has passed source validation. Use the `[package-build]` prefix only for an intentional build checkpoint; avoid triggering a full SDK build for every small source or documentation commit. The SDK and host-tool preparation is repeated on a fresh runner and can take several minutes, primarily due to downloading/extracting the large SDK and building host tools.

Marked `[package-build]` pushes and explicitly marked candidate PRs use a dedicated Actions concurrency scope for the SDK build, separate from ordinary source validation. This prevents a later README/documentation push from replacing a queued SDK package build while it waits behind an older package run. SDK builds remain serialized per candidate branch by the called SDK workflow's own concurrency group.

The current candidate recipes are backend `openlink-portal 1.0-r96`, LuCI `luci-app-openlink 1.0-r88` (requires backend r96), and meta-package `luci-app-openlink-captive-portal 1.0-r69` (requires LuCI r88 and backend r96). The Rocket adapter is POST-only so API credentials cannot leak into URL query/access logs. Exact current-head source/MIPSLE validation passed in [PR run #49376401822](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376401822); broker tests passed in [#49376400841](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376400841). The current r96/r88/r69 SDK job completed successfully in PR run #49376401822, including all three package builds, APK 3.0.5-r4 and APK 3.0.2-r5 reader inspection, metadata/ELF/dependency checks and checksum verification. The uploaded bundle is [artifact #16803477316](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376401822/artifacts/16803477316); ZIP SHA-256: `a404f3675437c7c28f95ac0b9ac568441f123baa9c0a063bd53090f085946fe0`.

The earlier r92/r84/r65 source, broker and APK artifact remain historical and predate Rocket Bill Pay. The previous r95/r87/r68 source/MIPSLE checks passed for branch head `398e43dbceb60fee2826c6c59f1902d5e2a4e70c` in [push run #49373127243](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49373127243) and [PR run #49373144024](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49373144024); current broker unit/security checks passed in [PR run #49373143797](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49373143797). The most recent completed X-WRT 26.10 `ramips/mt7620` SDK build before the current security fix passed for r95/r87/r68 in [run #49374359343](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49374359343), with all three packages published as [artifact #16802323245](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49374359343/artifacts/16802323245). Its `BUILD-INFO.txt` confirms `openlink-portal 1.0-r95`, `luci-app-openlink 1.0-r87` and `luci-app-openlink-captive-portal 1.0-r68`; both the X-WRT APK 3.0.5-r4 reader and rebuilt APK 3.0.2-r5 compatibility reader extracted all three packages and package/payload checksum manifests passed. The artifact ZIP SHA-256 is `2c89f1b0f37c591b943d1a9dfd49ef851b0a60d8e902466a98cc89109861d0f9`. Do not reuse this unsigned superseded bundle as the current r96/r88/r69 candidate. All outputs remain unsigned experimental packages. The r96/r88/r69 source adds a POST-only Rocket Bill Pay profile restriction to avoid sending API credentials in query strings. Exact-head source/MIPSLE and broker checks have passed; the SDK APK build remains in progress in PR run #49376401822.

### Kernel-module compatibility evidence

The current SDK job reports generic `LINUX_VERSION-6.18=.64`, but does not ship `staging_dir/target-*/kernel.version`; do not infer a complete kernel build hash or module vermagic from that value. The historical r94 package build did not produce a `kmod-nft-bridge` package/module, and the backend has no direct bridge-module dependency because OpenLink's quota table uses nftables family `inet`. This does not prove the router's transitive dependency state: the backend still depends on `nftables-json`, and the exact live `kmod-nft-core` satisfaction must be checked against the complete current MIR3 APK database/world and trusted keyring. The last supplied MIR3 inventory is dated 2026-12-07 and reports kernel 6.18.55. Do not install SDK kernel modules or unsigned APKs on that router. A fresh read-only inventory, normal-trust offline forward/rollback solver simulation, transaction-scratch-space measurement and runtime RSS/CPU test remain mandatory.

Official release references: [2026-11-05](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611050153), [2026-11-20 pinned SDK release](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611201234), and [2026-11-29](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611291019).

The three package outputs are experimental and unsigned. A successful package
build does not certify compatibility with the maintainer's older router
firmware and is not permission to install.

## Manual multi-architecture build

`.github/workflows/xwrt-multiarch-package-build.yml` is also manual-dispatch
only. Run it only when broader architecture coverage is deliberately required.
