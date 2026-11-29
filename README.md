# OpenLink Captive Portal

OpenLink is an OpenWrt captive-portal and voucher-management project built around **OpenNDS**. It combines a Go backend, a customer-facing portal, a bundled web administration interface, and a native LuCI application for router configuration and management.

This repository publishes the current verified source baseline from the maintainer's X-WRT build tree:

- `openlink-portal/` — Go backend, OpenNDS/FAS integration, portal themes and static admin assets.
- `luci-app-openlink/` — LuCI CBI interface, transactional configuration logic, Ucode/rpcd worker, ACLs and management helpers.
- `luci-app-openlink-captive-portal/` — optional convenience meta-package.

## Verified baseline and support status

| Item | Verified baseline |
|---|---|
| Backend package | `openlink-portal` 1.0-r19 |
| LuCI package | `luci-app-openlink` 1.0-r23 |
| Meta-package | `luci-app-openlink-captive-portal` 1.0-r1 |
| Tested target | X-WRT `ramips/mt7620`, `mipsel_24kc` |
| Test device | Xiaomi Mi Router 3 (`xiaomi,miwifi-r3`) |
| Captive engine | OpenNDS 11.2.0 |
| Go host toolchain used for the X-WRT build | Go 1.27.x |

The maintainer previously confirmed these package revisions installed and ran on the above X-WRT target. The theme reload path was also tested with the four portal themes, without restarting the Go backend or OpenNDS. This is **not** a claim that every optional feature has passed every possible scenario or that other architectures are already supported.

**Multi-architecture status:** the r19 backend Makefile in this baseline hardcodes `mipsle`. Other target architectures are not certified by this baseline. Multi-architecture build-system changes, SDK builds and installation tests must be completed and recorded before advertising additional targets as supported. Do not install a package built for a different architecture, ABI, OpenWrt release or package manager.

## Main features represented in the source

### Captive portal and authentication

- OpenNDS FAS integration and custom BinAuth/deauthentication integration.
- Client/session resolution and validation using OpenNDS client state and RHID/FAS data.
- Customer portal themes: Default, Modern, Corporate and Music.
- Bundled browser-based administration UI.

### Voucher management

- Create individual or batches of vouchers.
- Configure code/name, duration, price and reusable policy.
- List, edit/update, print and delete vouchers.
- Bind voucher use to browser-profile identity where configured. This is not hardware-level device identity.
- Per-voucher data allowance with nftables quota mapping and kernel-side usage tracking.
- Per-voucher upload/download rate overrides through OpenNDS authorization limits.
- Safer update/delete handling, cleanup and concurrency protection.

### Optional access methods

- Free Internet Trial with claim tracking, configurable duration and independent rate limits.
- Provider Pass with claim tracking, renewal policy and independent rate limits.
- Provider/contact/payment information presentation settings.

These capabilities are configurable and may be disabled. Their presence in source does not mean they are enabled by default or that every policy combination has been field-tested.

### Administration and router configuration

- Native LuCI configuration and service/status management.
- Network, wireless, DHCP, firewall and OpenNDS settings managed through validation and transactional apply/confirm/rollback logic.
- rpcd ACLs and Ucode RPC provider/worker.
- Password hashing, protected admin sessions, login-failure protection, credential migration and recovery support.
- Locally generated QR codes for management/portal workflows.

## Package layout and build

Each package is a normal OpenWrt package directory and can be copied into an OpenWrt/X-WRT build tree's `package/` directory or included in a local feed:

```text
luci-app-openlink/
openlink-portal/
luci-app-openlink-captive-portal/
```

For the verified X-WRT MIR3 baseline, use the same X-WRT tree and feeds/toolchain used to build the r19/r23 packages. From the X-WRT tree:

```sh
make package/openlink-portal/clean
make package/openlink-portal/compile V=s
make package/luci-app-openlink/compile V=s
make package/luci-app-openlink-captive-portal/compile V=s
```

The exact commands and output paths may vary by build tree. Inspect the generated package metadata and filename before installation. The backend is a native Go executable and must be compiled for the target architecture/ABI. The LuCI package is interpreted Lua/Ucode plus web assets; verify its dependency versions against the target firmware.

See [`docs/BUILDING.md`](docs/BUILDING.md), [`docs/INSTALLATION.md`](docs/INSTALLATION.md), and [`docs/COMPATIBILITY.md`](docs/COMPATIBILITY.md).

## Installation and upgrades

Install only packages produced by a matching firmware build or SDK. Install the backend and LuCI package together; the meta-package is optional. Use the router's native package manager (`apk` on APK-based builds or `opkg` on OPKG/IPK-based builds) and the exact package files emitted by that build. Do not mix APK and IPK packages.

Before upgrading, back up `/etc/config/openlink`, `/data/voucher.json`, `/data/settings.json`, Free Trial and Provider Pass claim data, and `/etc/openlink/credential.key`. Keep those backups private. The package's conffile and upgrade hooks are designed to preserve router configuration and avoid unnecessarily restarting OpenNDS/firewall; inspect the package scripts for the exact revision being installed.

See [`docs/INSTALLATION.md`](docs/INSTALLATION.md) for further instructions.

## Runtime data and security

Persistent runtime data belongs on the router and must never be committed to this repository. In particular, do not publish real voucher records, claim databases, admin passwords, session tokens, FAS keys, credential-encryption keys, router backups or signing private keys.

The first-login password/recovery flow is described in the installation guide. Change the initial administrator password immediately and restrict management access to a trusted network.

## Known issues and release limitations

- This repository baseline is verified on the listed X-WRT/MIR3 environment only. Other architectures and firmware families remain unverified until their own SDK build and router installation tests pass.
- Free Internet Trial enable/disable latency, prolonged CPU usage and unexpected portal re-prompt behavior have been reported and remain under investigation; this README does not claim those reports are fixed.
- Duplicate voucher-related firewall-rule display has been reported and remains under investigation.
- A successful compilation is not a substitute for runtime verification of vouchers, quotas, trials, Provider Pass, upgrades and service lifecycle.

See [`docs/COMPATIBILITY.md`](docs/COMPATIBILITY.md) and [`CHANGELOG.md`](CHANGELOG.md) for the current status.

## Upstream lineage

OpenLink builds on the OpenNDS-based RoseNet Captive Portal project by [nhAsif](https://github.com/nhAsif/RoseNet-Captive-Portal), with additional backend, quota, access-policy and LuCI management development.

## License

OpenLink is distributed under GPL-3.0. The QR-code generator retains its separate MIT license in `luci-app-openlink/files/licenses/`.
