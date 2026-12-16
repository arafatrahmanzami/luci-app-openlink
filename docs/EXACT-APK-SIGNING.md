# Exact OpenLink APK signing and local trust verification

**Current unsigned build:** X-WRT 26.10 ramips/mt7620 SDK, candidate source commit 334f9c717293a58a6f57a7efd53dfd393a89a796.

**Purpose:** Sign copies of the exact experimental APKs on the authorized maintainer host using the pre-existing private key trusted by the MIR3. This procedure does not install packages, modify the router, or upload key material.

## 1. Exact unsigned input set

Download artifact [#16947804975](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49683464084/artifacts/16947804975). GitHub's artifact ZIP contains one inner file, openlink-xwrt-26.10-mt7620-apk-packages.tar.gz. Extract both layers; SOURCE_ROOT must point to the resulting directory containing SHA256SUMS, packages/ and BUILD-INFO.txt. Example:

    d529a9406840333b8a31e6acbfa02ec24fe19897c2e90f06e10f03e4149b45a2

\n    mkdir -m 700 -p "$HOME/openlink-r98-r93-r73/outer" "$HOME/openlink-r98-r93-r73/bundle"\n    unzip openlink-xwrt-26.10-ramips-mt7620-apk-packages-experimental.zip -d "$HOME/openlink-r98-r93-r73/outer"\n    tar -xzf "$HOME/openlink-r98-r93-r73/outer/openlink-xwrt-26.10-mt7620-apk-packages.tar.gz" -C "$HOME/openlink-r98-r93-r73/bundle"\n\nThe bundle contains these exact input APKs:

| Package | Version | Architecture | SHA-256 |
|---|---|---|---|
| openlink-portal | 1.0-r98 | mipsel_24kc | 3fbb782d9db4f38df773a78c6bbc003a059c0b50f413a5aa5eabb6452a89c35d |
| luci-app-openlink | 1.0-r93 | mipsel_24kc | ca6875d05b57346c35b8b0edf0aa2d534fc4fba0270afe45c46ca2aa1a10025b |
| luci-app-openlink-captive-portal | 1.0-r73 | noarch | fd678b7fec9aea8780a20cd3aa5c70c1f05261beb118e3646ac06d1ae338b6cd |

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
    export SOURCE_ROOT="/absolute/path/to/extracted/openlink-experimental-apks-r98-r93-r73"
    export SIGNING_KEY="/absolute/private/path/to/the-existing-router-trusted-apk-key.pem"
    export ROUTER_KEYS_DIR="/absolute/path/to/extracted-router-audit/keyring/effective"
    export OUTPUT_DIR="$HOME/openlink-signed-r98-r93-r73-20261216"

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

    apk verify /tmp/openlink-staged/openlink-portal-1.0-r98.apk
    apk verify /tmp/openlink-staged/luci-app-openlink-1.0-r93.apk
    apk verify /tmp/openlink-staged/luci-app-openlink-captive-portal-1.0-r73.apk

These are verification-only commands. Do not run apk add, apk upgrade, apk fix, or any command that changes the package database as part of this stage. Record the signed-file SHA-256 values and compare them against the PVE output manifest.

## 5. Still required before any installation decision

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
