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

`.github/workflows/xwrt-sdk-package-build.yml` is callable by the main validation workflow and can also be dispatched manually. The main workflow calls it after source validation when a deliberately marked one-shot commit is pushed to the release-candidate branch with a message beginning `[package-build]`. Ordinary source and documentation commits do not start a full SDK build. The package workflow downloads and prepares the pinned X-WRT 26.10 SDK, builds the pinned packages feed host tools, compiles all three OpenLink APKs, and inspects them with the firmware-era APK reader and ELF checks.

Run the package workflow after a group of package-affecting candidate changes has passed source validation. Use the `[package-build]` prefix only for an intentional build checkpoint; avoid triggering a full SDK build for every small source or documentation commit. The SDK and host-tool preparation is repeated on a fresh runner and can take several minutes, primarily due to downloading/extracting the large SDK and building host tools.

Marked `[package-build]` pushes use a separate outer Actions concurrency group from ordinary source pushes. This prevents a later README/documentation push from replacing a queued SDK package build while it waits behind an older package run. SDK builds remain serialized per candidate branch by the called SDK workflow's own concurrency group.

The current candidate recipes are backend `openlink-portal 1.0-r90`, LuCI `luci-app-openlink 1.0-r82` (requires backend r90), and meta-package `luci-app-openlink-captive-portal 1.0-r63` (requires LuCI r82 and backend r90).
- The r89/r81/r62 SDK artifact from [run #2362](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49156508072/artifacts/16694348540) is a verified historical bundle (dual APK-reader, MIPSLE ELF bounds, dependency floors and checksums); it predates the PortPos/aamarPay adapters. The current r90/r82/r63 bundle is not built yet.

### Kernel-module compatibility evidence

The pinned SDK package build [#2309](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49090481194) recorded `kernel.version=6.18.64~3184648b45779bbd00eb79855ba7b3a3-r1` and an SDK `kmod-nft-bridge 6.18.64-r1` package with that exact kernel dependency. The `.vermagic` string was not exposed in captured module strings. OpenLink's quota code uses only nftables family `inet`; backend r89 removed the unused direct `kmod-nft-bridge` dependency, and r90 retains that dependency absent. CI asserts that the backend APK does not pull the bridge module. The backend still needs `nftables-json`; a fresh MIR3 inventory and offline APK solver must verify that its existing `kmod-nft-core` dependency is already satisfied, without any kernel-module upgrade or replacement. Do not install any 6.18.64 SDK kernel module on the supplied 6.18.55 router.

Official release references: [2026-11-05](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611050153), [2026-11-20 pinned SDK release](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611201234), and [2026-11-29](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611291019).

The three package outputs are experimental and unsigned. A successful package
build does not certify compatibility with the maintainer's older router
firmware and is not permission to install.

## Manual multi-architecture build

`.github/workflows/xwrt-multiarch-package-build.yml` is also manual-dispatch
only. Run it only when broader architecture coverage is deliberately required.
