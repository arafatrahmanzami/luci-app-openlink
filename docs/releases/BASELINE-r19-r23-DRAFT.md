# OpenLink Captive Portal — backend r19 / LuCI r23

<sup>Release notes draft — not a published GitHub Release. No installable package assets are attached to this draft.</sup>

## Package versions

| Package | Version |
|---|---|
| Go backend and portal assets | openlink-portal 1.0-r19 |
| LuCI management application | luci-app-openlink 1.0-r23 |
| Convenience meta-package | luci-app-openlink-captive-portal 1.0-r1 |

## Verified baseline

The maintainer reports this package set installed and running on:

- X-WRT snapshot build: r33269+216-89f57d48f94
- Device: Xiaomi Mi Router 3 (xiaomi,miwifi-r3)
- Target: ramips/mt7620
- Go ABI: mipsel_24kc / MIPSLE soft-float
- Captive portal: OpenNDS 11.2.0
- Go host toolchain used for the X-WRT build: 1.27.x

This is a single-target verification statement. Other OpenWrt/X-WRT targets and firmware families are not certified by this baseline.

## Highlights

### Captive portal and authentication

- OpenNDS FAS integration with router-side RHID/client validation.
- Browser receives an opaque short-lived FAS session handle rather than raw OpenNDS identity tokens or the FAS key.
- Go backend handles voucher, Free Trial, Provider Contact Pass, portal rendering, and administrator API requests.
- Custom BinAuth callback supports deauthentication cleanup while retaining OpenNDS's normal recovery behavior.

### Voucher operations

- Single and batch voucher creation.
- Custom or generated codes, labels/names, duration, price, reusable/single-use policy.
- Voucher edit, list, deletion, and print/QR workflow in LuCI.
- Per-voucher upload/download rate overrides.
- Per-voucher data allowance enforced by nftables quota counters.

### Optional access methods and provider display

- Optional Free Internet Trial with configurable duration and separate upload/download rate settings.
- Optional Provider Contact Pass with legacy once/daily/monthly/yearly policies and candidate custom rolling renewal intervals (minutes, hours, days, weeks, months, years), plus separate upload/download rates.
- Optional provider contact details and manual bKash, Nagad, and Rocket payment instructions.

Provider payment information is display-only. There is no automatic MFS transaction creation, callback handling, or payment verification in this baseline.

### LuCI and administration

- Native LuCI settings, service health/status, explicit start/stop actions, and checked apply/confirm/rollback for structural settings.
- ACL-protected rpcd/Ucode integration.
- Administrator password hashing, session protection, login-failure protection, and credential migration/recovery.
- Five candidate theme selections: Default, Modern, Corporate, Music (visual theme; no bundled audio), and Bangla Business (editable business identity and services). The Bangla Business theme is new in this candidate and has not yet passed router/browser visual verification.
- Local QR-code generation for portal/admin addresses and vouchers.

## Important limitations

- The backend package Makefile is MIPSLE soft-float-specific. Do not install its output on ARM, MIPSBE, x86-64, or another ABI.
- No prebuilt APK/IPK packages are published by this draft. Build using the matching X-WRT SDK/build tree and inspect the package metadata before installation.
- Free Trial latency/CPU reports and unexpected session-expiry/re-prompt behavior remain under investigation.
- Duplicate OpenLink firewall entries have been reported and remain under investigation.
- Free Trial and Provider Contact Pass do not yet have separate cumulative per-browser data allowance controls.
- Custom Provider Pass renewal interval support is added on the release-candidate branch and requires final CI plus router validation before release.
- The Music theme markup exists, but no valid licensed MP3 asset is included in the verified source baseline.
- Browser identity is a browser-profile identifier, not a hardware ID or tamper-proof device identity.

## Installation and upgrade

Use only APK or IPK packages built for the exact firmware release, target, architecture/ABI, and package manager. Install the backend and LuCI packages together; the meta-package is optional. Back up /etc/config/openlink, all persistent /data records, and the protected credential/FAS material before upgrading. Follow [Installation and upgrade](../INSTALLATION.md), [Building](../BUILDING.md), and [Compatibility](../COMPATIBILITY.md).

## Publication status

This file is a draft record of the existing source baseline. It is not a release tag and does not certify a downloadable package build. Final release notes must be updated with the exact build commit, SDK/toolchain details, generated package filenames, checksums, and router test results after the release checklist is complete.
