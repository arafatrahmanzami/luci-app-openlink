# Current signing instructions — 17 December 2026

## Verified current candidate bundle — 17 December 2026

**Candidate source:** `04ad2d7e5a8c6cbb0c89c44a7feebb6a9f92797e` on `release-candidate/mipsle-20261129`; PR #1 remains draft/open/unmerged against `main`.

**Current package versions:**
- `openlink-portal 1.0-r100` — `mipsel_24kc`
- `luci-app-openlink 1.0-r96` — `mipsel_24kc`
- `luci-app-openlink-captive-portal 1.0-r76` — `noarch`

**Exact X-WRT build:** [workflow #50014972529](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/50014972529) completed successfully on this exact candidate head. The job completed all steps: SDK/ABI verification, backend/LuCI/meta package builds, APK 3.0.2-r5 compatibility-reader build, package inspection, and artifact upload.

**Artifact:** [#17099191808](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/50014972529/artifacts/17099191808), `openlink-xwrt-26.10-ramips-mt7620-apk-packages-experimental`, 4,593,994 bytes; expires 31 December 2026.
- Outer ZIP SHA-256: `aacba7ccce4a8bd5348bc6a2eed0098db9da7a9b7ae924d2c89c03eda5f2c97c`
- Inner `openlink-xwrt-26.10-mt7620-apk-packages.tar.gz` SHA-256: `62d7c40b520583bd5824dfeeeff50ee2a4031f0a256028def51658ecd7debfff`
- Backend r100 APK SHA-256: `2a1a98155c8d56e9d81ff166d7b5e430963e81062433cdbfae69d89eb521d67a`
- LuCI r96 APK SHA-256: `8b80af6de32178c293d83806ef019921a735feb87546daf98a39a6cb038a1aa9`
- Meta r76 APK SHA-256: `0a007c9b5936ab362671cdaef09cd12a2019361e5b283deb18a2ec1961dcd7a4`

The downloaded ZIP digest matched GitHub's artifact digest, and every entry in the inner `SHA256SUMS` passed. Both the X-WRT APK 3.0.5-r4 reader and the rebuilt APK 3.0.2-r5 compatibility reader inspected/extracted the three packages. The backend is a statically linked ELF32 little-endian MIPS executable built with Go 1.27.4, `linux/mipsle`, `GOMIPS=softfloat`, and `CGO_ENABLED=0`.

**Important:** the public-CI packages are unsigned. This artifact is experimental and is not install approval. Do not use the older r99/r95/r75 artifact #17081280546 for this candidate.

The SDK's generic metadata says Linux 6.18.64 and did not include `kernel.version`; the last user-supplied MIR3 inventory (7 December 2026) reported kernel 6.18.55. OpenLink adds no kernel modules, but a fresh live-router audit and normal-trust package solver simulation are still mandatory. The historical architecture discrepancy (`/etc/apk/arch=mipsel_24kc` versus `apk --print-arch=mipsel`) must also be rechecked.

### Validation on the exact candidate head
- [Source validation and MIPSLE smoke #50014979328](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/50014979328): passed.
- [Payment-broker tests #50014979396](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/50014979396): passed.
- [X-WRT SDK package build #50014972529](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/50014972529): passed.

### Still required before installation
1. Sign copies of these exact APKs on the authorized PVE host with the existing firmware-trusted private key; keep that private key local and out of GitHub, CI, chat, and the bundle.
2. Capture a fresh read-only MIR3 inventory and public-key snapshot.
3. Verify the signed files on the router with normal trust, then run forward and exact-baseline rollback simulations with networking/cache/logging disabled and `--simulate` only. Do not run an install, upgrade, downgrade, or transaction.
4. Review package changes and real free-space/RAM headroom; run controlled LuCI/Payments iframe, Telegram bot, portal/voucher/quota, resource, and rollback acceptance.
5. Keep online payment plans disabled until real provider-authorized sandbox, status/reconciliation, duplicate/replay handling, and exactly-once voucher fulfillment pass. DBBL Rocket and direct Nagad still require official merchant contracts/sandbox access.
6. Preserve every router backup/archive until the r8 captive-portal and voucher-authentication acceptance milestone passes.


The signing sequence remains: obtain a fresh read-only MIR3 public-key trust snapshot; use the existing trusted private key only on the authorized PVE maintainer host; run `scripts/sign-openlink-apks.sh` against the exact r100/r96/r76 artifact; verify with normal trust; then run the router-side forward and rollback solver helpers in simulation-only mode. A successful CI build or checksum does not sign a package and does not authorize installation.

---

## Historical r99/r95/r75 artifact record — superseded; do not use for current signing

The following section records the previous r99/r95/r75 experimental bundle for traceability only. Its hashes and example paths are historical and must not be used with the current r100/r96/r76 signer or preflight helper.

# Previous signing run — historical r99/r95/r75 details

**Current unsigned build:** X-WRT 26.10 ramips/mt7620 SDK, package payload source commit `019c23b3ad9063cdb3095ceba8c53767394eaf33`. The current PR head is `826cf9ab9160a41538f4f1937d2367cf904db5f6`; a GitHub compare confirms the 19 commits after the package-build source changed only docs, scripts, tests and test fixtures—not package payload files or Makefiles.

**Purpose:** Sign copies of the exact experimental APKs on the authorized maintainer host using the pre-existing private key trusted by the MIR3. This procedure does not install packages, modify the router, or upload key material.

## 1. Exact unsigned input set

Download the current [r99/r95/r75 artifact #17081280546](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49973837490/artifacts/17081280546). It is 4,579,975 bytes and expires 31 December 2026. Outer ZIP SHA-256:

    a58724e042c645514c2e708faf6be1f50d3427549ba133d0bdafec953f863ed9

The GitHub ZIP contains one inner file, `openlink-xwrt-26.10-mt7620-apk-packages.tar.gz`; its SHA-256 is:

    a7a844554fdb27bb141d3831c9f381070ac4a414433ad2110ba8334602993f5c

Extract both layers; SOURCE_ROOT must point to the resulting directory containing SHA256SUMS, packages/ and BUILD-INFO.txt. Example:

    mkdir -m 700 -p "$HOME/openlink-r99-r95-r75/outer" "$HOME/openlink-r99-r95-r75/bundle"
    unzip openlink-xwrt-26.10-ramips-mt7620-apk-packages-experimental.zip -d "$HOME/openlink-r99-r95-r75/outer"
    sha256sum "$HOME/openlink-r99-r95-r75/outer/openlink-xwrt-26.10-mt7620-apk-packages.tar.gz"
    tar -xzf "$HOME/openlink-r99-r95-r75/outer/openlink-xwrt-26.10-mt7620-apk-packages.tar.gz" -C "$HOME/openlink-r99-r95-r75/bundle"

The downloaded archive's outer digest and the inner bundle SHA256SUMS were independently verified. The bundle contains these exact unsigned inputs:

| Package | Version | Architecture | Installed size | APK SHA-256 |
|---|---|---|---:|---|
| openlink-portal | 1.0-r99 | mipsel_24kc | 13,571,416 bytes | 000c6aa0338da95a35b829e5f3b9b02e103d7288a964e1d4a68b916a5a528a21 |
| luci-app-openlink | 1.0-r95 | mipsel_24kc | 361,106 bytes | 47e85ddd118eebc64c764390bce2f79f694fab9f1b0cbf88eab4f8429252932c |
| luci-app-openlink-captive-portal | 1.0-r75 | noarch | 1 byte | 6aa724e204a9221c48a0d4c8b35a8fd7ce141a7e11838ecd937e4813fb40d9ec |

Combined declared installed-size metadata is 13,932,523 bytes (~13.29 MiB); it is not peak transaction scratch space or runtime RSS. Both X-WRT APK 3.0.5-r4 and the rebuilt APK 3.0.2-r5 readers parsed/extracted the three APKs. The backend is a statically linked ELF32 little-endian MIPS binary with Go 1.27.4, `GOOS=linux`, `GOARCH=mipsle`, `GOMIPS=softfloat` and `CGO_ENABLED=0`.

Verify the bundle's inner SHA256SUMS before doing anything else. The signer script repeats this check.

## 2. Capture a fresh router trust/inventory snapshot

On the MIR3, run the repository's read-only collector:

    sh /path/to/openlink/scripts/mir3-readonly-audit.sh

It writes a mode-0600 archive under /tmp/openlink-mir3-audit-*.tar.gz. Copy that archive to the PVE maintainer host using the normal private administration channel. Extract it into a new private directory (mode 0700).

The audit now captures:
- /etc/apk/db/installed if present;
- /lib/apk/db/installed if present;
- /etc/apk/world and /etc/apk/arch;
- public keys from both /etc/apk/keys and /lib/apk/keys;
- an effective public-key directory that applies /etc key-name precedence over /lib;
- SHA-256 fingerprints for captured public keys;
- already-staged OpenLink APK files found under `/tmp` and the resolved `/etc/apk/cache` location, with file paths, sizes, SHA-256, package metadata and normal-trust verification results;
- current kernel, APK version/architectures, package versions, free space and memory.

Inspect the summary and confirm that the snapshot is current. The archive contains configuration/topology metadata and should be reviewed before sharing. It does not collect private keys or raw OpenNDS client/session lists.

Use the extracted keyring/effective directory as the host verification trust source. It contains only public .pub files. Do not copy the private key from the router, chat, repository, or CI.

## 3. Sign copies on PVE

Use:
- the verified extracted bundle root (the directory containing SHA256SUMS and packages/);
- the exact X-WRT staged host APK 3.0.5 executable;
- the existing private key corresponding to a key in the fresh router trust snapshot;
- the snapshot's keyring/effective directory;
- a new output directory that does not already exist.

Example environment setup (replace only the path values with the real paths on the PVE host):

    export APK_BIN="$HOME/openwrt-build/x-wrt/staging_dir/host/bin/apk"
    export SOURCE_ROOT="/absolute/path/to/extracted/openlink-experimental-apks-r99-r95-r75"
    export SIGNING_KEY="/absolute/private/path/to/the-existing-router-trusted-apk-key.pem"
    export ROUTER_KEYS_DIR="/absolute/path/to/extracted-router-audit/keyring/effective"
    export OUTPUT_DIR="$HOME/openlink-signed-r99-r95-r75-20261216"

    chmod 600 "$SIGNING_KEY"
    bash /path/to/openlink/scripts/sign-openlink-apks.sh

The helper:
1. requires APK 3.0.5 and the exact three filenames;
2. verifies the original unsigned package manifest;
3. requires the private key to be a non-symlink and inaccessible to group/other users;
4. signs temporary copies only;
5. verifies each signed package using apk --keys-dir <router-keyring> verify without --allow-untrusted;
6. verifies each package name, version and architecture;
7. writes signed package hashes and reports to a new mode-0700 output directory;
8. never copies or prints the private key.

The only permitted --allow-untrusted use is the signing step for these locally produced unsigned inputs. APK's adbsign command modifies APKv3 files and --sign-key is a package-generation option; apk verify checks integrity and cryptographic signatures and must return success. See the upstream [apk command reference](https://github.com/alpinelinux/apk-tools/blob/master/doc/apk.8.scd), [adbsign reference](https://github.com/alpinelinux/apk-tools/blob/master/doc/apk-adbsign.8.scd), and [verify reference](https://github.com/alpinelinux/apk-tools/blob/master/doc/apk-verify.8.scd).

**Do not use --allow-untrusted for verify, solver simulations, or router operations.** A successful signing command exit status alone is insufficient; the script uses normal-trust apk verify for each file and refuses to publish output if verification fails.

## 4. Verify the same signed copies on the router

After copying only the three signed APKs to a temporary staging directory on the router, run normal-trust verification using the router's default configured key directories:

    apk verify /tmp/openlink-staged/openlink-portal-1.0-r99.apk
    apk verify /tmp/openlink-staged/luci-app-openlink-1.0-r95.apk
    apk verify /tmp/openlink-staged/luci-app-openlink-captive-portal-1.0-r75.apk

These are verification-only commands. Do not run apk add, apk upgrade, apk fix, or any command that changes the package database as part of this stage. Record the signed-file SHA-256 values and compare them against the PVE output manifest.

## 5. Router-side offline forward-solver preflight

After the three signed files have passed normal-trust verification, copy the entire signed output directory created by the PVE signer to a private temporary directory on the MIR3. Keep its `packages/`, `reports/`, and `SHA256SUMS` structure intact. Also copy `scripts/mir3-offline-solver-preflight.sh` to the router.

Run only this simulation:

    SIGNED_DIR="/tmp/openlink-signed-r99-r95-r75" \
      sh /tmp/mir3-offline-solver-preflight.sh

The script:
- checks the signed-output SHA-256 manifest;
- verifies all three APKs with the router's default trusted keys (no key override and no untrusted flag);
- confirms package names, exact versions and architectures;
- records current APK version, installed `apk-openssl` package version, architecture settings, OpenNDS package, overlay/tmpfs and memory;
- records SHA-256 hashes of the installed package DB and /etc/apk/world before and after;
- runs the forward resolver with the exact local APK paths in no-network, no-cache, no-logfile, empty-repository and simulation-only mode.

The underlying APK 3.0.5 global options are documented by upstream: `--simulate` opens the installed database read-only, `--network=no` disables network access, `--cache=no` disables cache paths, `--logfile=no` disables APK logfile writes, and `--repositories-file` replaces normal repository configuration. [APK 3.0.5 command reference](https://github.com/alpinelinux/apk-tools/blob/v3.0.5/doc/apk.8.scd). Global options must precede the `add` command. In APK 3.0.5, the `apk add` manual specifies that adding a local APK file constrains the package identity hash to that exact file; therefore the script uses the actual signed file paths, not only package names. See the [APK 3.0.5 add reference](https://github.com/alpinelinux/apk-tools/blob/v3.0.5/doc/apk-add.8.scd).

**Expected effect:** no package, service, configuration, database, world file, feed, or firewall changes. The script fails closed when a dependency is not already installed or the three exact packages cannot be solved from the current installed state plus the local files. It records the solver plan and report in a mode-0700 directory under `/tmp`, retaining diagnostics on failure.

A successful forward simulation is only one gate. It does not prove runtime behavior, disk transaction headroom or rollback. The earlier `/etc/apk/arch` versus `apk --print-arch` discrepancy is recorded for review; do not infer that an architecture mismatch is harmless. Stop and inspect the plan if it proposes any unrelated package changes/removals, kernel/module action or base-system replacement.

The separate rollback simulation is documented in Section 5A. It requires the exact complete retry-signed r23/r28/r4 set, pinned by all three recorded hashes and verified by the live router trust store; the helper never applies a downgrade.

## 5A. Archived MIR3 baseline and rollback simulation

The December 7 inventory records the installed OpenLink baseline as backend r23, LuCI r28 and meta-package r4. The retained Library archive `openlink-run139-mir3.zip` contains the unsigned r23/r28/r4 package bundle and its metadata only; it does not contain the signed PVE copies.

The PVE audit records two separate signing-output directories. The first-pass file hashes are:

| Package | First-pass recorded hash |
|---|---|
| Backend r23 | `cb29ea6281beea6e8b46b5d1ef65c51596ecb9529f8a90a922238d736d6fc161` |
| LuCI r28 | `2767f267fc69ce765ed173079d05be2d8f3950cd8994b06779c2a48827a0a290` |
| Meta r4 | `171a494a22ae9c467afba4cd2077a374e7f19ed14799a97601da30f7cc225b14` |

**Do not use the first-pass set as the verified rollback set:** its meta r4 hash is identical to the unsigned APK in the retained run139 bundle, so the audit does not establish that the meta package was actually signed.

The audit separately records a full retry-output set:

| Package | Retry-output recorded SHA-256 |
|---|---|
| Backend r23 | `408b56b247f11e29921cdfeb3d6e3838af5ec21e9cfec48a070a556f8adb48a5` |
| LuCI r28 | `5e7b58593d76b1afcbd78a4516cce22fc2f2015abb4c435b938debd7af77168a` |
| Meta r4 | `6e1baee1c8da4ed21cca49705a8d9d339aa320a890fa7f4065dac1d899daeca8` |

Recover **all three retry-output files from the same PVE directory** `run139-20261203/signed-retry-20261203/`. Compare exact SHA-256 values to the retry table, verify each file with the MIR3's current normal-trust keyring, then create a manifest for those exact files. The hashes identify expected copies; they are not themselves cryptographic signature verification.

The candidate branch now includes `scripts/mir3-rollback-solver-preflight.sh`. Prepare a private directory containing the three exact signed filenames under `packages/` and `SHA256SUMS`, copy the helper to the MIR3, and run:

```sh
ROLLBACK_DIR="/tmp/openlink-rollback-r23-r28-r4" \
  sh /tmp/mir3-rollback-solver-preflight.sh
```

The helper checks the manifest, the exact three retry-output SHA-256 values recorded above, package names, versions, architectures and normal-trust signatures, then requests a no-network/no-cache/no-logfile/empty-repository `--simulate` solver plan. It compares installed database and `/etc/apk/world` hashes before and after. It rejects the first-pass set and any mixed signing attempts, and it never applies the downgrade.

**This rollback helper has not been run on the router.** The recorded package hashes and December 7 world values are historical evidence only. Capture a fresh live-router inventory and trust snapshot before use; verify that the current package pins and intended recovery target still match. A successful simulation does not authorize a package transaction.

### Historical rollback media is not the December 7 baseline

The December 7, 2026 user-supplied MIR3 inventory records the installed OpenLink package state as:
- backend `openlink-portal 1.0-r23`;
- LuCI `luci-app-openlink 1.0-r28`;
- meta-package `luci-app-openlink-captive-portal 1.0-r4`.

That same inventory records the APK world entries as local-identity-hash pins. The exact installed package database and those package files have not yet been provided in this session.

A December 1, 2026 audit separately documents an older rollback pair:
- backend r19, SHA-256 `a221b925882ff31ba039c30f292b43a936f546a0616506acb4e7bd48b42b9095`;
- LuCI r23, SHA-256 `86b6228324e8da0b4154a893f09ce95a9b785383c5a2b4d20b4d69bac89624a3`.

The r19/r23 pair was staged and signature/hash-verified on the router on December 1, but it is **not** a package-for-package match for the later r23/r28/r4 installed state. Treat it only as historical older fallback media, not as the identified December 7 rollback baseline. Do not run the reverse solver with it or call it a tested recovery path. First capture the current installed DB/world/keyring, then locate the exact signed r23/r28/r4 package files that match the current world identity pins. If those originals cannot be recovered, the authorized operator must explicitly choose and assess an older rollback target before any reverse simulation.
The untouched `main` branch currently builds backend r19, LuCI r23 and meta r1, so those recipes also do not reproduce the router's December 7 r23/r28/r4 package identity pins. Do not substitute a newly built `main` package for the exact installed baseline archive.


## 6. Still required before any installation decision

Signing and successful signature verification are necessary but not sufficient. The following remain separate gates:

- Obtain current same-snapshot installed database and world; verify the right APK database path was captured.
- Reconcile installed architecture priority, apk --print-arch, /etc/apk/arch, package variant/version, package dependencies and exact feed provenance.
- Run network-disabled, normal-trust, simulation-only forward and rollback solver checks using the exact signed files and exact current package DB/world. Do not refresh feeds or permit network access during these checks.
- Confirm the intended transaction changes only the three OpenLink packages and does not remove or replace unrelated dependencies, kernel packages or firmware.
- Recheck last-known-good rollback APKs, signatures and hashes.
- Measure fresh overlay and /tmp headroom, package extraction/journal needs, and candidate voucher_server RSS/CPU under representative activity.
- Prepare for the backend post-upgrade service restart and LuCI rpcd/cache reload.
- Obtain explicit authorization before any package transaction.
- Complete MIR3 captive-portal/voucher, identity, quota, firewall/isolation, service recovery and UI acceptance. Keep all backups and archives unchanged until the r8 portal and voucher-auth acceptance tests pass.

The SDK did not include staging_dir/target-mipsel_24kc_musl/kernel.version; its generic kernel metadata says 6.18.64, while the last supplied router inventory from 2026-12-07 says 6.18.55. No kernel module is included in these three APKs, but that does not replace the required current firmware/package provenance and solver checks.

**This document and helper do not authorize installation, stable release publication, PR merge or tag creation.**
