# Installation and upgrade notes

## Current candidate safety notice — 2026-12-07

The last fully inspected experimental artifact contains backend r52, LuCI r58 and meta r37, but it predates the current payment-admin page wording. The candidate source has since advanced to backend r53, LuCI r58 and meta r38; a fresh X-WRT SDK build and static inspection for those revisions are still pending (see [the current status record](IMPLEMENTATION-STATUS-2026-12-07.md)). The earlier public CI APKs are unsigned and have not passed exact MIR3 trusted-key verification, offline forward/reverse solver simulations, transaction-space assessment or hardware acceptance. These generic installation instructions are not permission to install anything. Keep the live MIR3 unchanged until a current, signed package set passes all release gates and one exact transaction is separately authorized.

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
