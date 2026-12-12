# Building OpenLink

## Current MIR3 candidate and package evidence

The latest completed experimental package set is backend `openlink-portal 1.0-r49`, LuCI `luci-app-openlink 1.0-r55`, and convenience meta-package `luci-app-openlink-captive-portal 1.0-r34`. The candidate branch remains draft/unmerged. The matching X-WRT 26.10 `ramips/mt7620` build [run 47760716497](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47760716497) passed package construction and static inspection; its APKs are unsigned experimental outputs, not installation approval.

The report-refresh source validation [run 47765133683](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47765133683) passed. Its package build was still in progress at the last checkpoint. Consult [the authoritative December 7 status](IMPLEMENTATION-STATUS-2026-12-07.md) for artifact digests, current router inventory, signing gates and exact outstanding acceptance work.

The supplied live Xiaomi Mi Router 3 inventory reports firmware snapshot `r0-d4ebb18`, `ramips/mt7620`, `mipsel_24kc`, musl, APK 3.0.5-r4 and openNDS 11.2.0-r1. The build uses X-WRT 26.10 SDK. Target/architecture align, but the exact package transaction, trusted signature and runtime behavior remain unverified. Do not install based on build success.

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
