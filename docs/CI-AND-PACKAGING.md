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
- The r89/r81/r62 SDK artifact from [run #2362](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49156508072/artifacts/16694348540) is a verified historical bundle and predates PortPos/aamarPay. The current six-provider r90/r82/r63 bundle completed successfully in [run #2410 / artifact #16728162072](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49236176427/artifacts/16728162072). SHA-256 of the downloaded ZIP: `2ea4acc0e6b3137c8d7427d5dcccf17b60eb81e8527d4f8ba2a2ab0dff26f8b3`. The three APKs passed APK 3.0.5-r4 and rebuilt APK 3.0.2-r5 `adbdump`/extract; their metadata dumps are identical across readers, package revisions/architectures/dependency floors were asserted, the MIPSLE ELF and loadable/section bounds were checked, and the archive SHA256 manifest verified. Outputs are unsigned and experimental.

### Kernel-module compatibility evidence

The historical pinned SDK build [#2309](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49090481194) recorded `kernel.version=6.18.64~3184648b45779bbd00eb79855ba7b3a3-r1` and `kmod-nft-bridge 6.18.64-r1`; the `.vermagic` string was not exposed. The current r90 package report records the generic SDK line `LINUX_VERSION-6.18=.64`, but `staging_dir/target-*/kernel.version` was not shipped. It also confirms no `kmod-nft-bridge` APK/module was built or required: OpenLink's quota table is `inet`, and CI asserts the backend APK has no direct bridge-module dependency. The backend still depends on `nftables-json`; the complete live MIR3 APK database/world and trusted keyring are required for a normal-trust offline solver/rollback simulation that proves the existing `kmod-nft-core` dependency is satisfied without replacing kernel modules. The last supplied MIR3 inventory is 6.18.55. Do not install SDK kernel modules or unsigned APKs on that router.

Official release references: [2026-11-05](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611050153), [2026-11-20 pinned SDK release](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611201234), and [2026-11-29](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611291019).

The three package outputs are experimental and unsigned. A successful package
build does not certify compatibility with the maintainer's older router
firmware and is not permission to install.

## Manual multi-architecture build

`.github/workflows/xwrt-multiarch-package-build.yml` is also manual-dispatch
only. Run it only when broader architecture coverage is deliberately required.
