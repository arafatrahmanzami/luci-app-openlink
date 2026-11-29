# Building OpenLink

## Verified X-WRT baseline

The current verified source baseline uses backend `1.0-r19`, LuCI `1.0-r23`, and meta-package `1.0-r1`. The backend Makefile uses the X-WRT-staged Go 1.27 toolchain and explicitly targets `mipsle` with soft-float. This build recipe is for the maintainer's tested X-WRT `ramips/mt7620` / `mipsel_24kc` environment only.

Copy the three package directories into the `package/` directory of the matching X-WRT build tree.

The backend Makefile uses the SDK-staged Go 1.27 host compiler and sets `GOPROXY=off` during the final compile. Populate the same Go module cache first (the initial download requires network access unless the modules are already cached):

```sh
GO_BIN="$STAGING_DIR_HOSTPKG/lib/go-1.27/bin/go"
test -x "$GO_BIN"
(
    cd package/openlink-portal/backend
    GOTOOLCHAIN=local GOPROXY=https://proxy.golang.org,direct "$GO_BIN" mod download
    GOTOOLCHAIN=local GOPROXY=off "$GO_BIN" mod verify
)
```

Then run:

```sh
make package/openlink-portal/clean
make package/openlink-portal/compile V=s
make package/luci-app-openlink/compile V=s
make package/luci-app-openlink-captive-portal/compile V=s
```

For a disconnected build machine, pre-populate and preserve the Go module cache for the same SDK host compiler before building. Do not switch to an unrelated system Go version or allow automatic toolchain downloads.

Inspect generated packages under `bin/packages/` and confirm the package manager format and architecture match the target. Keep package signatures and checksums alongside the build artifacts. Do not publish router-specific configuration or private signing keys.

## Release-candidate package revisions

The release-candidate branch now sets backend `1.0-r20`, LuCI `1.0-r24`, and keeps the unchanged convenience meta-package at `1.0-r1`. These revisions are not yet router-certified. Build all three packages from the exact matching X-WRT tree/SDK before installation and inspect the produced APK/IPK metadata.

The backend includes the optional Trial/Provider Pass combined nftables data quota implementation and a bounded OpenNDS command runner. The LuCI package exposes the matching data-limit controls, configurable Provider Pass renewal interval, and editable Bangla Business profile/theme controls. Do not copy package revision numbers from the verified r19/r23 installation row and assume the candidate has already been installed.

## Go tests

The backend module is under `openlink-portal/backend/`. Use Go 1.26 or newer as required by its `go.mod` (the verified X-WRT host compiler was Go 1.27.x):

```sh
cd openlink-portal/backend
gofmt -l *.go
go test ./...
go vet ./...
```

Use the SDK's staged compiler and module cache where appropriate. Do not allow automatic toolchain download in reproducible/offline builds; use a matching local Go host toolchain.

## Multi-architecture build work

Do not just change `GOARCH` manually in the current r19 Makefile. A proper multi-architecture Makefile must obtain GOOS/GOARCH/GOARM/GOARM64/GOMIPS/GOAMD64 and CPU/float ABI values from the target SDK's OpenWrt Go build framework. Each target needs a separate build using that target's SDK, toolchain and package feeds. The new package build revisions must be tested before they replace this verified baseline in a release.

## Automated experimental SDK build

The candidate branch includes `.github/workflows/xwrt-sdk-package-build.yml`. It downloads the official X-WRT 26.10 `ramips/mt7620` SDK, builds all three packages, inspects the APK/IPK archives, calculates checksums, and uploads a 14-day CI artifact.

That workflow is deliberately labelled **experimental**. It targets X-WRT 26.10 build `b202611201234`; it is not proof of compatibility with the previously installed X-WRT r33269 snapshot. The generated packages must not be installed on the older firmware until the exact firmware/package ABI compatibility is established. Use a matching r33269 SDK/build tree for that installation target.
