# Compatibility and verification matrix

## Verified baseline

| Firmware/build | Target | Architecture/ABI | Package revisions | Runtime verification |
|---|---|---|---|---|
| Maintainer's X-WRT build tree (reported snapshot r33269+216-89f57d48f94) | `ramips/mt7620`, Xiaomi Mi Router 3 | `mipsel_24kc` | backend r19, LuCI r23 | Installed and running; OpenNDS 11.2.0; portal theme reload and browser/captive-assistant checks reported passed |

## Release-candidate status

| Firmware/build | Target | Architecture/ABI | Package revisions | Runtime verification |
|---|---|---|---|---|
| Candidate source branch; MIPSLE Go smoke build only | Intended X-WRT `ramips/mt7620`, Xiaomi Mi Router 3 | `mipsel_24kc` | backend r20, LuCI r24, meta r1 | Go tests/vet and MIPSLE smoke cross-build pass; **no APK/IPK SDK build or router installation test yet** |

The r20/r24 source contains Trial/Provider Pass combined nftables data quotas, configurable Provider Pass renewal intervals, and the Bangla Business theme. These features are CI-validated at source level only; do not treat them as router-certified until the release checklist is complete.

## Not yet certified

| Target family | Architecture | Status |
|---|---|---|
| OpenWrt `ramips/mt7620` | MIPSLE | Needs separate matching OpenWrt SDK build and installation test |
| OpenWrt `ath79/generic` | MIPSBE | Not certified |
| OpenWrt/ImmortalWrt `mediatek/filogic` | ARM64 | Not certified |
| OpenWrt/ImmortalWrt `x86/64` | AMD64 | Not certified |
| ARMv6 / ARMv7 | ARM with the correct GOARM and ABI | Matching stable-release SDK/build and install tests not completed |
| Other targets | Target-dependent | Not certified |

The backend Makefile in this baseline explicitly builds `GOARCH=mipsle` with soft-float. It must not be reused unchanged for another architecture. A future multi-architecture release must derive Go target settings from each matching OpenWrt SDK, build APK/IPK for that firmware family, inspect package dependencies and contents, and install/test on representative hardware.

## What counts as verified

For every target, record the exact firmware release/commit, target/subtarget/profile, architecture/ABI, libc, package manager, OpenNDS version, Go toolchain, package revisions and checksums. Require:

1. Go tests and vet pass with the SDK's supported Go host toolchain.
2. All three packages compile and package metadata/dependencies are correct.
3. Package archives pass integrity checks and contain all required runtime assets.
4. Installation and upgrade preserve existing UCI and persistent data.
5. Service startup, FAS login, voucher lifecycle, quota enforcement, trial/pass behavior, portal rendering and service stop/start are tested.

A cross-compiled Go binary alone does not make a working OpenWrt package.
