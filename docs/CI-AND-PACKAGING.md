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

`.github/workflows/xwrt-sdk-package-build.yml` is manual-dispatch only.
It downloads and prepares the pinned X-WRT 26.10 SDK, builds the pinned
packages feed host tools, compiles all three OpenLink APKs, and inspects them
with the firmware-era APK reader and ELF checks.

Run this workflow after a group of package-affecting candidate changes has
passed source validation. Do not start a new SDK build for each small
intermediate commit: the SDK and host-tool preparation is repeated on a fresh
runner, and an obsolete run may consume minutes before a later commit cancels
it.

The three package outputs are experimental and unsigned. A successful package
build does not certify compatibility with the maintainer's older router
firmware and is not permission to install.

## Manual multi-architecture build

`.github/workflows/xwrt-multiarch-package-build.yml` is also manual-dispatch
only. Run it only when broader architecture coverage is deliberately required.
