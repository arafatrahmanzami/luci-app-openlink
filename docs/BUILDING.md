# Building OpenLink

## Current r98/r93/r73 MIR3 candidate build evidence — 2026-12-16

The exact experimental candidate package set was successfully built with the X-WRT 26.10 ramips/mt7620 SDK in [run #49683464084](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49683464084), producing [artifact #16947804975](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49683464084/artifacts/16947804975).

| Package | Version | Architecture | Installed-size metadata |
|---|---:|---|---:|
| openlink-portal | 1.0-r98 | mipsel_24kc | 13,565,847 bytes |
| luci-app-openlink | 1.0-r93 | mipsel_24kc | 359,007 bytes |
| luci-app-openlink-captive-portal | 1.0-r73 | noarch | 1 byte |

The combined installed-size metadata is 13,924,855 bytes (~13.28 MiB). This does not measure package extraction/journal headroom or runtime RSS. The backend is a 13,215,892-byte static ELF32 little-endian MIPS binary; its embedded Go build info confirms linux/mipsle and GOMIPS=softfloat.

The full package collector checked package names/versions/architectures and dependency floors, extracted the packages with X-WRT APK 3.0.5-r4 and rebuilt APK 3.0.2-r5, and validated payload file modes, checksums and ELF bounds/build info. The bundle's outer SHA-256 is d529a9406840333b8a31e6acbfa02ec24fe19897c2e90f06e10f03e4149b45a2. It expires 2026-12-30.

Current source validation and MIPSLE smoke checks passed in [run #49720033151](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49720033151) and [PR run #49720039672](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49720039672). Payment-broker unit/security tests passed in [run #49720039669](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49720039669).

**The three CI APKs are unsigned experimental outputs.** The CI untrusted option was used only for local inspection/extraction, not signature verification or installation. Use the PVE-local procedure in [EXACT-APK-SIGNING.md](EXACT-APK-SIGNING.md) with the existing private key trusted by the target MIR3. Do not place signing keys in Git, CI, artifacts or chat.

The SDK did not ship staging_dir/target-mipsel_24kc_musl/kernel.version. Its generic kernel metadata says 6.18.64; the last supplied MIR3 inventory (2026-12-07) says 6.18.55. The three OpenLink packages contain no kernel modules, but whole-firmware/feed provenance and normal-trust solver compatibility are still unverified. The last known router architecture discrepancy (configured mipsel_24kc vs apk --print-arch mipsel), package DB/world, public-key trust, dependency set and current resource headroom all require a fresh read-only MIR3 audit.

Do not install any candidate package yet. Complete trusted signing, router verification, network-disabled simulation-only forward/rollback solving, transaction headroom and explicit controlled MIR3 acceptance first. Keep all prior backups and archives until r8 captive-portal and voucher-auth acceptance tests pass. See [current implementation status](IMPLEMENTATION-STATUS-2026-12-16.md), [release checklist](RELEASE_CHECKLIST.md), and [exact signing steps](EXACT-APK-SIGNING.md).

---
## SDK-local single-target build

The backend uses the SDK-staged Go 1.27 host compiler. Populate and verify the Go module cache before the final offline package build:

```sh
GO_BIN="$STAGING_DIR_HOSTPKG/lib/go-1.27/bin/go"
test -x "$GO_BIN"
(
    cd package/openlink-portal/backend
    GOTOOLCHAIN=local GOPROXY=https://proxy.golang.org,direct "$GO_BIN" mod download
    GOTOOLCHAIN=local GOPROXY=off "$GO_BIN" mod verify
)
```

Then build all three packages:

```sh
make package/openlink-portal/clean
make package/openlink-portal/compile V=s
make package/luci-app-openlink/compile V=s
make package/luci-app-openlink-captive-portal/compile V=s
```

Inspect generated packages under `bin/packages/`. Confirm package format, architecture/ABI, dependencies, scripts, conffiles, file modes, payload manifests and checksums. Keep generated packages and build logs outside the source tree. Do not publish router-specific configuration or private signing keys.

## SDK-derived Go architecture and ABI

The backend Makefile imports the X-WRT packages feed's `lang/golang/golang-values.mk`. It derives the Go target variables from the active SDK's `ARCH` and Kconfig settings instead of hard-coding `GOARCH=mipsle`. The mapping includes `GOOS`, `GOARCH`, `GO386`, `GOAMD64`, `GOARM`, `GOARM64`, `GOMIPS`, `GOMIPS64`, and `GOPPC64`; in particular, the MIPS float ABI follows the target's `CONFIG_HAS_FPU` setting. The backend remains `CGO_ENABLED=0` to preserve the pure-Go build.

The package dependency uses the feed's `GO_ARCH_DEPENDS` architecture guard. A target outside the Go architectures supported by that feed must fail or be excluded, not silently receive a package built for another ABI.

## Multi-architecture X-WRT package workflow

The candidate branch now includes `.github/workflows/xwrt-multiarch-package-build.yml`. It builds the backend, LuCI application, and convenience meta-package separately with the corresponding X-WRT 26.10 SDK. The matrix currently covers the 18 SDK archives published for build `b202611201234`:

- `armsr-armv8`
- `ath79-generic`
- `bcm27xx-bcm2709`, `bcm27xx-bcm2710`, `bcm27xx-bcm2711`, `bcm27xx-bcm2712`
- `bcm53xx-generic`
- `ipq40xx-generic`, `ipq806x-generic`
- `mediatek-filogic`, `mediatek-mt7622`
- `qualcommax-ipq50xx`, `qualcommax-ipq60xx`, `qualcommax-ipq807x`
- `ramips-mt7620`, `ramips-mt7621`, `ramips-mt76x8`
- `rockchip-armv8`

The matrix uses no more than three concurrent SDK jobs. Each target produces a separate 14-day experimental artifact containing the three packages, APK metadata dumps, extracted payload inventories, file modes, payload SHA-256 manifests, SDK checksum, Go compiler version and build logs. The official [X-WRT SDK download index](https://downloads.x-wrt.com/rom/sdk/) is the source of the pinned target SDK archive names.

The workflow pins the X-WRT host-build source revision and packages feed commit. The SDK's APK 3.0.5-r4 host packager is restored from the pinned source recipe and used to inspect the generated APKs. Public CI package signing is intentionally disabled: the artifacts are **not installable until signed by a key trusted by the intended firmware**. Each target/firmware may have a different trust domain. A signature made with the MIR3 key is not a universal multi-architecture signing solution.

A successful package job proves that the packages were produced and inspected for that SDK. It does not certify runtime behavior on every device, firmware revision, OpenNDS build, wireless driver, or firewall implementation. The multi-architecture matrix is an experimental build baseline, not a blanket compatibility promise.

## Go tests

The backend module is under `openlink-portal/backend/`. Use Go 1.26 or newer as required by `go.mod`; the pinned X-WRT SDK host compiler is Go 1.27.x:

```sh
cd openlink-portal/backend
gofmt -l .
go test ./...
go vet ./...
```

Do not allow automatic toolchain downloads in reproducible/offline builds; use the SDK's staged host Go compiler and a verified module cache.

## Experimental MIR3-specific package build

The separate `.github/workflows/xwrt-sdk-package-build.yml` continues to build the MIR3-specific `ramips/mt7620` APK set. It is retained as a focused regression build for the current router ABI. The multi-architecture workflow builds a broader matrix but does not replace target-specific validation for the MIR3.

Before installation on the MIR3, use its matching firmware baseline, strict APK trust verification, offline resolver simulation, checked backup, and an explicit service-interruption/recovery plan. Never use `--allow-untrusted` for installation.
