# Building OpenLink

## Verified X-WRT baseline

The current verified source baseline uses backend `1.0-r19`, LuCI `1.0-r23`, and meta-package `1.0-r1`. The backend Makefile uses the X-WRT-staged Go 1.27 toolchain and explicitly targets `mipsle` with soft-float. This build recipe is for the maintainer's tested X-WRT `ramips/mt7620` / `mipsel_24kc` environment only.

Copy the three package directories into the `package/` directory of the matching X-WRT build tree, then run:

```sh
make package/openlink-portal/clean
make package/openlink-portal/compile V=s
make package/luci-app-openlink/compile V=s
make package/luci-app-openlink-captive-portal/compile V=s
```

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
