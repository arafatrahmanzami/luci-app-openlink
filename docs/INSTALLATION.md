# Installation and upgrade notes

## Current candidate safety notice — 2026-12-13

The current candidate recipes target backend r78, LuCI r78 and meta-package r59. Source validation (run #2218) and hosted broker checks (run #782) passed on PR head `d05357382f042c5a250e40541e4b8fdc13ab5d7f`. The X-WRT SDK package job (run #2210) completed successfully on package-source commit `7fac0c5a1d8faad6b715da2fdac849948c47946c`, building and inspecting all three APKs and uploading artifact #16644237407. A fresh compare shows only six documentation files changed between that package-source commit and current PR head; package source and package Makefiles are unchanged. The outer ZIP, inner tar.gz and top-level SHA256SUMS manifest were independently verified. Exact package hashes are recorded in `docs/COMPATIBILITY.md`.

All CI APKs are unsigned. They have not passed exact MIR3 trusted-key verification, offline forward/reverse solver simulations, transaction-space assessment, runtime RSS measurement or hardware acceptance. The last supplied router inventory reports kernel 6.18.55 while the SDK kernel package metadata is 6.18.64; never install a 6.18.64 kernel module on that router. The backend depends on kmod-nft-bridge, whose correct live-router compatibility must be proven separately.

These generic installation instructions are not permission to install anything. No candidate package has been installed and the live MIR3 remains untouched. Preserve all existing backups and rollback archives until the captive-portal and voucher-auth acceptance tests have passed.

The supplied router runs openNDS 11.2.0-r1. OpenLink's per-voucher authenticated idle-timeout override uses the optional ninth `ndsctl auth` argument implemented upstream in openNDS 12.0.0beta; openNDS 11.2 ignores it and continues using the global idle timeout. Do not assume that policy is enforced on the current device.

## Before installing

- Build or obtain packages for the exact firmware release, target architecture/ABI and package manager.
- Ensure OpenNDS 11.2.0 or newer compatible with the package's declared dependency is present.
- Back up `/etc/config/openlink`, voucher/settings JSON files, Free Trial and Provider Pass claim data, and `/etc/openlink/credential.key`.
- Keep backups private; never attach them to a public issue or repository.

## Install

Copy the matching backend and LuCI package files to the router. Use `apk` only for APK-based firmware and `opkg` only for IPK-based firmware. Use the exact package filenames produced by the SDK. The convenience meta-package may be used when all dependencies are available from configured feeds.

Do not install packages from another architecture, ABI, release branch or package manager. Do not install the MIPSLE r19 backend on ARM, MIPSBE or x86-64 systems.

## First login and access

After package installation, verify the service status in LuCI and confirm OpenNDS is configured for the OpenLink FAS integration. The backend's administrator credential initialization/recovery mechanism is local to the router. Read any generated initial credential directly on the router as root, sign in, and change it immediately. Never put the initial password or credential key in this repository.

## Upgrade

Before upgrading, take a private backup of the persistent data and UCI settings. Review package conffile handling and post-install hooks for the exact revisions. The backend package upgrade is intended to replace/restart the Go backend only if it was already running; do not assume every vendor package manager handles conffiles identically.

After upgrading, verify the Go process, OpenNDS process, LuCI menu, portal page, voucher authentication and existing voucher/claim records. Check that service enable/disable state has not been unintentionally changed.

## Recovery

Keep a local copy of the last known-good matching APK/IPK packages and protected data backup. If an upgrade fails, restore the matching package set and data through the router's normal recovery procedure. Do not blindly overwrite `/etc/config/openlink` with package defaults.
