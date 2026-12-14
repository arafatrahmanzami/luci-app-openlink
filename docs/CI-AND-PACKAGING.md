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

The current candidate recipes are backend `openlink-portal 1.0-r94`, LuCI `luci-app-openlink 1.0-r86` (requires backend r94), and meta-package `luci-app-openlink-captive-portal 1.0-r67` (requires LuCI r86 and backend r94). The Rocket-inclusive revisions add the DBBL Bill Pay biller/TrxID workflow, bank-profiled bill-number rules, encrypted sandbox/live merchant configuration and replay protection. The r92 baseline had already added owner-fillable write-only provider credentials, same-origin HTTPS broker setup, scheduled archive PII redaction, AES-256-GCM off-router archive snapshots, and preview-pinned history-only restore.

The r92/r84/r65 source passed MIPSLE/source validation in [run #2497](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49256412785) and broker unit/security checks in [run #988](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49256412767). The marked X-WRT 26.10 package build and dual-reader inspection passed in [run #2496](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49256403914); all three APKs were uploaded as [artifact #16738380918](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49256403914/artifacts/16738380918). Artifact ZIP SHA-256: `91d8f1ae52bb52603f4c4a2b05af07425c9a2462b551431e41dfd9e8f32270f2`. These checks cover the six-provider r92/r84/r65 baseline only; the artifact does not contain Rocket Bill Pay. For the current r94/r86/r67 source, source/MIPSLE validation passed in [run #49360190327](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49360190327), and broker unit/security validation passed in [run #49360204893](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49360204893). Those runs include the Rocket admin reconciliation path and corrected static assertion. The r94/r86/r67 X-WRT SDK build and APK inspection remain pending. Do not reuse the historical ZIP as the current package. All outputs remain unsigned experimental packages.
- The r89/r81/r62, r90/r82/r63 and r92/r84/r65 SDK bundles are historical artifacts. The r92/r84/r65 artifact contains package payloads sized 4,477,461 bytes (backend), 73,333 bytes (LuCI) and 747 bytes (meta-package); the backend metadata reports 13,554,582 installed bytes, including a 13,215,892-byte ELF. This does not describe r94 and is not a peak upgrade-scratch-space measurement. r94/r86/r67 package payload sizes and metadata remain to be measured by the current SDK build.

### Kernel-module compatibility evidence

The historical pinned SDK build [#2309](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49090481194) recorded `kernel.version=6.18.64~3184648b45779bbd00eb79855ba7b3a3-r1` and `kmod-nft-bridge 6.18.64-r1`; the `.vermagic` string was not exposed. The historical r92 SDK package report records generic `LINUX_VERSION-6.18=.64`, but `staging_dir/target-*/kernel.version` was not shipped. The r92 package build produced no `kmod-nft-bridge` APK/module; OpenLink's quota table is `inet`, so CI asserts the backend has no direct bridge-module dependency. The current r94/r86/r67 package build has not yet re-established package metadata or firmware-ABI evidence. The backend still depends on `nftables-json`; the complete live MIR3 APK database/world and trusted keyring are required for a normal-trust offline solver/rollback simulation that proves the existing `kmod-nft-core` dependency is satisfied without replacing kernel modules. The last supplied MIR3 inventory is 6.18.55. Do not install SDK kernel modules or unsigned APKs on that router. The live MIR3 still needs a fresh solver/dependency check against its complete APK database and world file.

Official release references: [2026-11-05](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611050153), [2026-11-20 pinned SDK release](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611201234), and [2026-11-29](https://github.com/x-wrt/build-release/releases/tag/v26.10_b202611291019).

The three package outputs are experimental and unsigned. A successful package
build does not certify compatibility with the maintainer's older router
firmware and is not permission to install.

## Manual multi-architecture build

`.github/workflows/xwrt-multiarch-package-build.yml` is also manual-dispatch
only. Run it only when broader architecture coverage is deliberately required.
