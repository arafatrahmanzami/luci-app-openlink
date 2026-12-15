# OpenLink Captive Portal

[![OpenLink CI](https://github.com/arafatrahmanzami/luci-app-openlink/actions/workflows/backend-tests.yml/badge.svg?branch=main)](https://github.com/arafatrahmanzami/luci-app-openlink/actions/workflows/backend-tests.yml)

**OpenLink Captive Portal** is an OpenWrt/X-WRT guest Wi-Fi and voucher-management system built around **OpenNDS**, a lightweight Go backend, a browser-based portal, and a native **LuCI** management application.

It is designed for routers and small network deployments where voucher access, controlled guest Wi-Fi, simple administration, and low resource consumption matter. The project combines the captive-portal and authentication lineage of [RoseNet Captive Portal](https://github.com/nhAsif/RoseNet-Captive-Portal) with OpenLink's voucher, quota, optional-access, security, and LuCI integration work.

> [!IMPORTANT]
> This repository contains the current **OpenNDS + LuCI package implementation**. It is not the old standalone NoDogSplash installer described in earlier OpenLink-Captive-Portal documentation. Do not use the old NoDogSplash one-line installer or assume its configuration, package layout, default credentials, or installation steps apply here.


## Contents

- [Project status](#project-status)
- [Features](#features)
  - [OpenNDS captive portal and authentication](#1-opennds-captive-portal-and-authentication)
  - [Voucher management](#2-voucher-management)
  - [Free Internet Trial](#3-optional-free-internet-trial)
  - [Provider Contact Pass](#4-provider-contact-pass)
  - [Provider information and optional online checkout](#5-provider-information-and-optional-online-checkout)
  - [Guest network and wireless configuration](#6-guest-network-wireless-dhcp-and-firewall-configuration)
  - [LuCI management](#7-luci-management-and-service-health)
  - [Web administrator panel](#8-browser-based-administrator-panel)
- [Architecture](#architecture)
- [Using OpenLink](#using-openlink)
- [Build from source](#build-from-source)
- [Release checklist](docs/RELEASE_CHECKLIST.md)
- [Current implementation and MIR3 status](docs/IMPLEMENTATION-STATUS-2026-12-15.md)
- [Admin UI reconstruction and build process](docs/ADMIN-UI-RECONSTRUCTION-2026-12-11.md)
- [Optional persistent MAC allowlist](docs/MAC-ALLOWLIST-IMPLEMENTATION.md)
- [Historical candidate r22/r26 notes](docs/releases/CANDIDATE-r22-r26-DRAFT.md)
- [Feature parity and security review](docs/FEATURE-PARITY-AND-SECURITY-REVIEW.md)
- [Historical r19/r23 baseline notes](docs/releases/BASELINE-r19-r23-DRAFT.md)
- [Package dependencies and runtime locations](#package-dependencies-and-runtime-locations)
- [Backend HTTP endpoints](#backend-http-endpoints)
- [Diagnostics](#diagnostics)
- [Known limitations and active work](#known-limitations-and-active-work)
- [Known-issue diagnosis](docs/KNOWN-ISSUES.md)
- [Project lineage](#project-lineage)
- [Contributing](#contributing)
- [Security](#security)
- [License](#license)

## Project status

The release candidate is maintained on `release-candidate/mipsle-20261129`; PR #1 remains **open, draft and unmerged**, `main` is unchanged, and the live MIR3 has not been modified. Current source recipes are backend r97, LuCI r89 and meta-package r70; the matching r97/r89/r70 source validation and package build are pending. Exact r96/r88/r69 source/MIPSLE validation passed in [PR run #49376401822](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376401822), and payment-broker unit/security checks passed in [PR run #49376400841](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376400841). The current r96/r88/r69 X-WRT build completed successfully in PR run #49376401822 and is published as [artifact #16803477316](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376401822/artifacts/16803477316) (4,565,422 bytes; ZIP SHA-256 `a404f3675437c7c28f95ac0b9ac568441f123baa9c0a063bd53090f085946fe0`). Its inner checksum manifest passed independent verification and CI extracted all three APKs with both the X-WRT APK 3.0.5-r4 reader and the rebuilt APK 3.0.2-r5 reader. The old r95/r87/r68 set is superseded.

The one-shot candidate package-build trigger has completed and the marker was removed from the PR title. No repeated SDK build is queued.

### Current experimental package set

| Component | Candidate revision | Architecture |
|---|---:|---|
| Go backend and portal assets — `openlink-portal` | 1.0-r97 | `mipsel_24kc` |
| LuCI application — `luci-app-openlink` | 1.0-r89 | `mipsel_24kc` |
| Convenience meta-package — `luci-app-openlink-captive-portal` | 1.0-r70 | `noarch` |

The r89/r81/r62, r90/r82/r63, r92/r84/r65 and r94/r86/r67 bundles are historical. The most recent successful X-WRT 26.10 SDK build before the current security fix was r95/r87/r68 in [run #49374359343](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49374359343), producing [artifact #16802323245](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49374359343/artifacts/16802323245). Its `BUILD-INFO.txt` confirms the r95/r87/r68 revisions; both APK 3.0.5-r4 and rebuilt APK 3.0.2-r5 readers extracted all three packages and the SHA-256 manifest passed. It is unsigned and superseded because it predates the r96 Rocket GET/query credential restriction. The previously built r96/r88/r69 bundle is historical and does not include the r97 per-device speed-cap changes. The new r97/r89/r70 recipes need their own source validation and SDK package build.

**All CI APKs are unsigned experimental outputs, not installation-approved packages.** They have not been verified with the router's trusted keyring or tested by the router's normal-trust APK solver.

### Connected-device speed policy

Connected Devices can save optional per-device upload/download caps in kbit/s. They apply at the next OpenNDS authorization for voucher, Free Trial or Provider Pass. Zero inherits existing rates; the lower of a saved cap and an inherited nonzero rate is used. Already-authenticated sessions are not changed or disconnected. See [the detailed policy](docs/PER-DEVICE-SPEED-CAPS.md).

### Identity and privacy

The default identity policy remains Browser only for upgrade compatibility. Selectable policies include OpenNDS-observed MAC, conflict-safe Browser + MAC Hybrid, and Risk-based Hybrid. Risk-based Hybrid can require Twilio SMS OTP, Google OIDC and Meta/Facebook account proofs. Optional DHCP characteristics and coarse browser environment signals are guest-consented review evidence only; they cannot authenticate, grant/deny access or auto-merge identities. The authenticated admin panel has a bounded identity-review queue, manual inspect/dismiss workflow and pending-review popup. Additional factors are default-off and live provider flows still require hosted-broker configuration and sandbox acceptance. See [device identity policies](docs/DEVICE-IDENTITY-POLICIES.md) and [privacy/retention](docs/PRIVACY-AND-RETENTION.md).

### Payments

Candidate payment source now includes seven provider routes: SSLCOMMERZ, direct bKash v1.2.0-beta Tokenized Checkout without-agreement, PayStation hosted aggregation, shurjoPay hosted checkout, PortPos v2 hosted invoices, aamarPay hosted checkout and a separate Rocket Bill Pay bill-reference/TrxID verification workflow. Rocket Bill Pay has a contract-mapped hosted-broker adapter, a DBBL biller configuration form, bank-profiled bill-number generation, order-bound TrxID submission, durable duplicate/replay protection and provider-status verification tests. Its contract parser rejects GET profiles to prevent API credentials from leaking into URL query/access logs; only POST with a configured JSON/form body is currently supported. This is **source implementation only**: the DBBL wire profile still must be populated from the bank-issued merchant guide, and no genuine DBBL merchant sandbox payment has been accepted yet. The six earlier hosted adapters have mocked contract tests, not full merchant sandbox acceptance through OpenLink. No production credentials or transactions are configured. PortPos IPN and aamarPay browser returns are lookup triggers, not payment proof. Refunds for PayStation, shurjoPay, PortPos, aamarPay and Rocket Bill Pay remain manual where the reviewed contracts do not establish a complete final-refund confirmation lifecycle. Direct Nagad remains unimplemented pending its provider-issued contract; aggregator MFS channels are not direct MFS APIs. See the [payment integration roadmap](docs/PAYMENT-INTEGRATION-ROADMAP.md).

The historical r95/r87/r68 recipes include the administrator-side Rocket TrxID reconciliation action and passed X-WRT build/dual-reader inspection; see artifact #16802323245. The earlier r94/r86/r67 bundle predates Rocket Bill Pay. The current r96/r88/r69 recipes include manual-payment notification and Rocket credential-URL hardening; their SDK package bundle is built and dual-reader inspected as artifact #16803477316. All CI APKs remain unsigned and not installation-approved. The backend omits the unnecessary direct `kmod-nft-bridge` dependency; `nftables-json` remains required.

### OpenNDS compatibility and recurring quotas

OpenNDS upstream issue [#778](https://github.com/openNDS/openNDS/issues/778) was implemented by commit `b70fdc9` after the v11.2.0 release and is present on the 12.0.0beta development line. OpenLink stores per-voucher idle-timeout policy and passes the optional ninth `ndsctl auth` argument. The last supplied MIR3 inventory reports openNDS 11.2.0-r1; exact X-WRT backport status is unverified, so check the installed binary or exact vendor source before relying on this override. When unsupported, the global idle timeout remains effective.

For recurring daily/monthly quotas, upstream issue [#779](https://github.com/openNDS/openNDS/issues/779) remains open; maintainers do not plan native calendar accounting and recommend keeping the ledger in FAS/BinAuth while using openNDS's per-session directional quotas. OpenLink's candidate implements a durable voucher-wide ledger, independent daily/monthly upload/download accounting, concurrent-session reservations, BinAuth settlement, calendar boundary handling and startup recovery. The controls default to zero/disabled. Reboot, boundary and actual captive re-prompt behavior remain hardware acceptance tasks. See [quota architecture](docs/QUOTA-ARCHITECTURE.md).

### MIR3 installation remains blocked

The last supplied read-only MIR3 inventory (2026-12-07) reported kernel 6.18.55. The r92 SDK artifact records generic `LINUX_VERSION-6.18=.64`, but the SDK did not ship `staging_dir/target-*/kernel.version`; do not infer an exact kernel build hash or matching module vermagic from that value. The r92 package build emitted no `kmod-nft-bridge` APK or module, and the backend has no direct dependency on it because OpenLink uses only the nftables `inet` family. The backend still depends on `nftables-json`; a fresh MIR3 inventory plus the complete installed APK database/world and trusted keyring are required to prove that the existing `kmod-nft-core` stack satisfies the dependency without any kernel-module replacement. The backend package metadata reports 13,554,582 bytes installed, including a 13,215,892-byte backend ELF; the last router inventory reported only 27,656 KiB free overlay, so peak transaction scratch space and post-upgrade headroom still need a normal-trust offline simulation. **Do not install SDK kernel modules or these unsigned APKs on the router.** Refresh inventory, verify normal-trust forward/rollback solving, measure transaction headroom and candidate runtime RSS/CPU, and perform controlled acceptance before any installation decision; see [CI and package evidence](docs/CI-AND-PACKAGING.md).

No candidate package has been transferred to or installed on the MIR3. No router UCI, network, firewall, DHCP, wireless, OpenNDS, service, feed, reboot or sysupgrade change has been made. Keep all existing backups and rollback archives until the agreed captive-portal and voucher-auth acceptance tests pass.

PR #1 remains draft/open/unmerged, `main` remains unchanged, and the live MIR3 remains untouched. See [current compatibility and installation gates](docs/COMPATIBILITY.md), [installation notes](docs/INSTALLATION.md), [release checklist](docs/RELEASE_CHECKLIST.md), [known issues](docs/KNOWN-ISSUES.md), [broker deployment/security notes](payment-broker/README.md), and [the MIR3 recovery runbook](docs/MIR3-UPGRADE-RECOVERY.md).

## Features

### 1. OpenNDS captive portal and authentication

- OpenNDS provides captive interception and owns the router-side client authorization/session lifecycle.
- The Go backend provides the FAS portal, voucher validation, access-method handlers, and administration API.
- The FAS handler validates the OpenNDS request, derives and checks the RHID using the router-side FAS key, and verifies the requesting client's IP and MAC against OpenNDS client state.
- The browser receives an opaque, short-lived OpenLink FAS session handle. The raw OpenNDS token, HID, RHID, and FAS key are not sent to the portal JavaScript.
- Voucher/trial/pass requests are bound to that validated FAS session before the backend asks OpenNDS to authorize the client.
- A custom BinAuth integration informs the backend about deauthentication and cleanup events while retaining OpenNDS's normal BinAuth lifecycle.

### 2. Voucher management

Manage vouchers from the LuCI **Voucher Management** and **Vouchers List** tabs.

- Create one voucher or generate a batch of vouchers.
- Automatically generate a unique code or supply a custom code.
- Set a voucher name/plan, duration, and price.
- Choose duration in minutes, hours, days, months, or years.
- Choose **single-use** or **reusable** vouchers.
- Edit existing voucher information and limits.
- Delete a voucher or delete a selected ID range.
- View voucher records and print selected vouchers in a compact, low-ink layout with locally generated QR codes.
- Apply a per-voucher upload and download speed limit independently. A value of **0** inherits the global OpenLink/OpenNDS policy.
- Set an optional per-voucher authenticated idle timeout in minutes. A value of **0** inherits the global OpenNDS timeout. Enforcement requires openNDS 12; openNDS 11.2 ignores the optional per-client argument.
- Set an optional per-voucher data allowance in decimal MB. A value of **0** means unlimited.
- Set separate daily and monthly upload/download quotas per voucher, with an explicit IANA timezone (for example Asia/Dhaka). A value of 0 leaves that direction/period unlimited. These controls are present on the release-candidate source; they are disabled unless configured.

Per-voucher lifetime data allowances continue to use OpenLink's nftables quota table and kernel quota counters. Daily/monthly limits use a durable voucher-wide ledger plus OpenNDS per-session upload/download quotas; session reservations prevent concurrent devices from receiving the same remaining allowance. BinAuth settles final byte totals, and a one-shot calendar timer deauthenticates active sessions at local day/month boundaries. Upload/download rates and quota policy changes apply on the next authorization; active sessions are not silently reconfigured. This implementation remains candidate-only until the new packages and actual MIR3 re-prompt/resource behavior are validated.

### 3. Optional Free Internet Trial

The customer portal can display a Free Internet Trial action when it is enabled by the administrator.

- Disabled by default.
- Configurable trial duration in minutes.
- Independent upload and download rate settings in kbit/s; **0** means no OpenLink-specific rate cap.
- By default, a browser-profile identity can claim one trial under the current claim policy. The optional Risk-based Hybrid policy can additionally link the browser profile to the OpenNDS-observed MAC and require selected phone/account proofs.
- Optional combined upload + download data allowance in decimal MB; **0** means unlimited.
- The data cap uses one nftables quota counter and does not require a polling daemon.
- The feature can be enabled or disabled in LuCI without removing the portal or voucher functionality.

When the data cap is exhausted, nftables drops further traffic for that client. OpenNDS may keep the session authenticated until its normal deauthentication/timeout event, so an immediate portal re-prompt is not guaranteed.

**Identity limitation:** the default browser identity is a random value stored in that browser profile and hashed by the backend; it is not a hardware ID or tamper-proof device identity. Risk-based Hybrid can use the OpenNDS-observed MAC as a second device alias and can require selected SMS/Google/Facebook proofs. Phone/account proofs establish control of that phone/account, not a physical device. Optional DHCP and coarse browser-environment signals are weak, guest-consented review evidence only.

### 4. Provider Contact Pass

Provider Contact Pass is a separate optional way to grant general internet access without redeeming a voucher.

- Independent of voucher redemption and Free Internet Trial.
- Configurable duration in minutes.
- Renewal choices include **Once (lifetime)**, **daily**, **monthly**, and **yearly** calendar policies, plus a configurable rolling interval of **1–10,000 minutes, hours, days, weeks, months, or years**.
- Separate upload and download speed limits; both must be positive before the pass can be enabled.
- Optional combined upload + download data allowance per successful renewal period in decimal MB; **0** means unlimited.
- By default, claim tracking uses the browser-profile identity model described above. Risk-based Hybrid can also use OpenNDS MAC aliases and the configured required-provider proofs before a claim is accepted.

Each successful renewal cycle receives a separate nftables quota counter. On exhaustion, traffic is dropped; OpenNDS may not immediately redirect the client to the portal until its normal session cleanup occurs.

Legacy daily/monthly/yearly choices use router-local calendar boundaries. Custom intervals run from the previous successful claim; months and years use calendar arithmetic with month-end dates clamped to the final day of the target month.

### 5. Provider information and optional online checkout

Administrators can optionally display provider information on the customer portal:

- Business/provider name.
- Contact email and phone.
- WhatsApp contact.
- bKash, Nagad, and Rocket payment details.
- Free-text payment instructions displayed as plain text.
- Each public provider/payment field has an individual Copy control. Copying these details is informational and does not verify a payment.

The separate broker-backed online-payment feature includes seven source routes: SSLCOMMERZ, direct bKash, PayStation, shurjoPay, PortPos, aamarPay and contract-mapped Rocket Bill Pay. It is available only when a separately hosted HTTPS payment broker, an enabled plan and merchant configuration are present. Provider callbacks and customer returns are triggers only; the broker must verify the order with the provider, and the router must reconcile authoritative order state before voucher issuance. Rocket Bill Pay uses a customer bill-reference/TrxID flow rather than a hosted wallet session. See the [payment integration roadmap](docs/PAYMENT-INTEGRATION-ROADMAP.md) for provider-specific acceptance boundaries.

**Payment acceptance is incomplete:** no genuine provider-hosted sandbox end-to-end transaction has been completed for any of the six previously supported hosted/direct adapters, and the new Rocket Bill Pay TrxID flow has mocked contract tests only. The Rocket customer/order path, generated bill reference, encrypted configuration slots, bank-profile mapping, authenticated status query and duplicate-TrxID reservation are implemented in source, but the DBBL wire profile and a genuine provider-verified sandbox payment remain outstanding. Public sandboxes are documented for several providers, but OpenLink has not provisioned the broker with test configuration, callback/status-reachable deployment or run the full checkout, authoritative lookup, reconciliation and voucher-fulfilment sequence. Live merchant credentials are not configured. Direct Nagad remains unimplemented pending provider-issued merchant specifications. A Rocket channel offered by an aggregator is not the direct DBBL Bill Pay adapter.

**Manual payment requests and archive are implemented in candidate source:** a customer with a valid OpenNDS/FAS session can submit a plan/channel, transaction reference and payer phone; the request remains pending until merchant-side verification by an operator. The authenticated admin Requests page supports review, rejection, explicitly confirmed approval and archiving of terminal requests. Pending, under-review and approval-in-progress requests cannot be archived. Archive writes are atomic and retry-reconcilable; archived references remain on a digest index so duplicates are blocked after PII redaction. The authenticated archive view and full JSON export are provided. A startup pass and low-frequency daily worker redact the payer phone, IP/MAC, raw reference, cancellation-token hash and review note 90 days after archival; archive view/export and customer status lookup also perform catch-up redaction. The payment/voucher/audit summary remains. When the hosted broker is configured, the router encrypts a complete archive snapshot with AES-256-GCM before off-router replication. The admin Payments page provides manual backup and preview-first, snapshot-pinned restore of validated terminal history only; it never restores pending requests, payment orders, cancellation credentials or voucher entitlements. Active queue capacity is 2,000 records / 4 MiB; archive capacity is 10,000 records / 16 MiB. Both fail closed rather than silently deleting history. The 90-day period is a project default and must be reviewed against applicable accounting, dispute and privacy obligations before customer deployment. JSON export may include personal and transaction details until the cutoff; protect downloaded copies. The local event log is best-effort and not tamper-proof. The local archive is not automatically pruned when full.
Manual request submission, review, rejection and operator-confirmed approval now also emit privacy-minimized local notification events. Persistence failures are logged; regression coverage checks that customer references, phone, IP and MAC do not appear in those notifications.

**This is not automatic payment verification:** OpenLink does not query bKash, Nagad, Rocket or a bank for these manual requests. A customer-supplied transaction reference or screenshot is not settlement proof. Do not approve a request until an authorized merchant representative confirms the exact transfer through the appropriate merchant account. The archive export can contain personal/transaction details during its 90-day detail window; download it only over the authenticated admin session and store it in an encrypted, access-controlled business records location. The local archive is not automatically pruned when full; the encrypted off-router backup/restore path protects recovery but does not authorize deleting the local archive or overriding the business retention policy.

Merchant onboarding, identity checks, business contracts and provider credentials must be managed by an authorized adult/business representative. Never place merchant secrets in this repository, chat, screenshots or CI artifacts.

### 6. Guest network, wireless, DHCP, and firewall configuration

The LuCI **Network & Wireless** and **General Settings** tabs expose the main guest-network controls, including:

- Optional automatic creation/configuration of the voucher bridge interface and portal gateway IP/subnet.
- Separate 2.4 GHz and 5 GHz voucher SSID enable switches and SSID names.
- Wireless security choices: open, WPA2-PSK, or WPA3-SAE, with separate band passwords where applicable.
- Global upload and download limits in kbit/s.
- DHCP server enablement, pool start address, pool size, and lease time.
- Primary and secondary DNS settings.
- Portal-interface IPv6 disable option.
- WAN forwarding control and guest-network firewall setup.
- OpenNDS client/session limits and pre-authentication, inactivity, and session timeout settings.

Network changes are applied through the LuCI configuration workflow. Review the selected gateway interface, subnet, firewall, DHCP, and wireless settings before confirming changes, especially when administering the router remotely.

### Optional local portal hostname\n\nAn optional local DNS hostname can be configured instead of displaying only the numeric portal IP. It is disabled by default and does not change the transport security level: the current local FAS uses OpenNDS secure level 1 over HTTP.\n\n### 7. LuCI management and service health

The native LuCI application includes:

- Portal Status view for overall portal, voucher-server, OpenNDS, voucher-database, and configuration health.
- Explicit Start Portal and Stop Portal actions.
- General, network/wireless, trial, provider pass, provider information/payment, voucher-list, voucher-management, and help tabs.
- Authenticated administrator password update.
- ACL-protected rpcd/Ucode integration.
- Validated configuration changes with a checked apply/confirm/rollback workflow.
- Five portal themes are selectable on the candidate branch: Default, Modern, Corporate, Music (optional administrator-uploaded MP3; no default soundtrack is bundled), and Bangla Business. The LuCI General tab includes an MP3 upload/replace/remove control for the Music Theme (maximum 5 MiB). The Bangla Business theme supports editable business name, tagline, address, opening hours, and one-service-per-line lists.
- Locally generated QR codes for the customer portal URL and administrator URL.

The status view reads the current state when the tab is rendered; it does not run a continuous status-polling daemon.

### 8. Browser-based administrator panel

The Go backend serves the bundled web administrator panel at **/admin/**. Its backend API supports protected voucher operations, dashboard statistics, and portal display settings such as brand name, currency symbol, and active theme. The administrator password is managed separately from the ordinary UCI settings.

## Architecture

OpenLink runs on the router and is made up of three principal layers:

| Layer | Responsibility |
|---|---|
| OpenNDS | Captive interception, FAS hand-off, client authorization, session lifecycle |
| Go backend (**voucher_server**) | FAS validation, voucher/trial/provider-pass logic, persistence, combined nftables voucher/Trial/Pass quotas, admin API |
| LuCI + browser UI | Router configuration and service management in LuCI; customer portal and web administration in the browser |

### Authentication flow

~~~mermaid
sequenceDiagram
    participant C as Wi-Fi client
    participant N as OpenNDS
    participant B as OpenLink Go backend
    participant L as LuCI / Admin

    C->>N: Connects and requests internet
    N->>C: Redirects to OpenLink FAS portal
    C->>B: Opens /portal with OpenNDS FAS data
    B->>N: Validates RHID against local OpenNDS client state
    B->>C: Renders selected theme with opaque FAS session handle
    C->>B: Submits voucher, trial, or provider-pass request
    B->>B: Validates claim and access policy
    B->>N: Requests client authorization through ndsctl
    N-->>C: Grants access under the selected limits
    L->>B: Protected administration and voucher operations
~~~

OpenNDS is responsible for the captive gateway and authorization state. OpenLink supplies the portal experience, business rules, voucher records, claim records, and its voucher quota integration.

## Using OpenLink

### Router management

After installing the packages, sign in to LuCI and open **Services → OpenLink** (the exact menu placement can depend on the LuCI build).

Start with the **Portal Status** tab. Confirm that the voucher server, OpenNDS, database, and OpenLink configuration are healthy. Review **Network & Wireless** and **General Settings** before enabling the portal. Configure a reachable guest gateway interface, IP/subnet, SSIDs, DHCP pool, firewall forwarding, and any required bandwidth/time limits.

### Customer portal

The portal is served on TCP port **7891**:

- Customer portal: **http://ROUTER_IP:7891/**
- Web administrator: **http://ROUTER_IP:7891/admin/**

The LuCI Help tab also displays the portal and administrator addresses and generates local QR codes for them. Use the actual portal gateway IP configured on your router; **192.168.254.1** is only the default example.

### First administrator login

Follow the router-local first-login or recovery instructions for the installed package revision. Change the initial administrator credential immediately. Do not copy passwords, recovery keys, session cookies, or credential files into issues, screenshots, or this public repository.

## Build from source

The package directories can be copied into the **package/** directory of a matching OpenWrt/X-WRT build tree or added to a local feed:

~~~text
openlink-portal/
luci-app-openlink/
luci-app-openlink-captive-portal/
~~~

For the verified X-WRT MIPSLE baseline, from the matching X-WRT build tree:

~~~sh
make package/openlink-portal/clean
make package/openlink-portal/compile V=s
make package/luci-app-openlink/compile V=s
make package/luci-app-openlink-captive-portal/compile V=s
~~~

Inspect the generated package files under **bin/packages/**. Confirm their architecture, ABI, dependencies, package-manager format, and firmware compatibility before installation. Install the backend and LuCI application together; the convenience meta-package is optional.

Use the package manager belonging to the firmware image:

- Use **apk** for APK-based firmware.
- Use **opkg** for OPKG/IPK-based firmware.
- Never mix APK and IPK packages or install packages built for a different release, target, subtarget, architecture, or ABI.

The backend is compiled for the target architecture by the build system; no Go compiler is needed on the router. The current backend Makefile expects the X-WRT-staged Go 1.27 host toolchain and builds MIPSLE soft-float.

The GitHub Actions workflows run backend tests, Go vet, vulnerability checks, shell/Lua/JSON validation, LuCI transaction tests and a MIPSLE cross-compile smoke build. A separate X-WRT SDK workflow builds the backend, LuCI and convenience APKs, inspects package metadata/payloads with current and compatibility APK readers, and uploads a short-lived experimental bundle. The MIPSLE smoke binary is not an APK. Neither artifact is firmware certification or installation approval; unsigned APKs must be signed and verified against the target firmware's trusted keys.

### Run backend tests

The Go module is in **openlink-portal/backend/**. Use Go 1.26 or newer as required by go.mod; the verified X-WRT package build used Go 1.27.x.

~~~sh
cd openlink-portal/backend
gofmt -l *.go
go test ./...
go vet ./...
~~~

See [Building](docs/BUILDING.md), [Installation and upgrade](docs/INSTALLATION.md), and [Compatibility](docs/COMPATIBILITY.md) for the detailed procedures and verification requirements. The [release checklist](docs/RELEASE_CHECKLIST.md) defines the package and router tests required before publishing a release. The current package, signing, solver and MIR3 status is recorded in [IMPLEMENTATION-STATUS-2026-12-15.md](docs/IMPLEMENTATION-STATUS-2026-12-15.md). Historical r21/r25 and r19/r23 drafts are not the current package set and are not published releases.

## Package dependencies and runtime locations

The backend package depends on OpenNDS, curl, CA certificates, and nftables JSON support. The LuCI package depends on LuCI, rpcd, Ucode, and the required UCI/JSON modules.

Important router-side paths include:

| Path | Purpose |
|---|---|
| **/opt/voucher/voucher_server** | Go backend executable |
| **/etc/init.d/voucher** | procd service controller |
| **/www/voucher/** | Customer portal, themes, and admin web assets |
| **/etc/config/openlink** | OpenLink LuCI/UCI settings |
| **/data/voucher.json** | Persistent voucher records |
| **/data/settings.json** | Portal display/admin settings |
| **/tmp/voucher.log** | Backend log |
| **/etc/openlink/credential.key** | Credential-recovery key; keep private |

Back up the OpenLink configuration and the complete persistent **/data** content before upgrading. Also protect the credential key and any OpenNDS FAS secret. Never publish voucher databases, claim records, session data, router backups, logs containing client information, passwords, or keys.

## Backend HTTP endpoints

These endpoints describe the current Go backend routes. Internal integration endpoints are for the router/OpenNDS and should not be exposed as public management APIs.

| Endpoint | Method | Purpose / access |
|---|---|---|
| **/portal** | GET | OpenNDS FAS entry point; validates FAS data and renders the selected portal theme |
| **/binauth-stage** | POST | Validates and stages voucher redemption |
| **/trial-stage** | POST | Requests a Free Internet Trial, if enabled |
| **/provider-pass-stage** | POST | Requests a Provider Contact Pass, if enabled |
| **/binauth-check** | Internal | BinAuth callback used to check staged authorization state |
| **/nds-deauth** | Internal | Router-local deauthentication and cleanup callback |
| **/admin/** | GET | Serves the web administrator assets |
| **/admin/login** | POST | Administrator login |
| **/admin/logout** | POST | Ends the administrator session |
| **/admin/vouchers** | GET | Lists voucher records; requires administrator session |
| **/admin/add** | POST | Creates a voucher; requires administrator session |
| **/admin/update** | POST | Updates a voucher; requires administrator session |
| **/admin/delete** | POST | Deletes/revokes a voucher; requires administrator session |
| **/admin/stats** | GET | Returns dashboard statistics; requires administrator session |
| **/admin/settings** | GET | Reads portal display settings; requires administrator session |
| **/admin/update-settings** | POST | Updates supported portal display settings; requires administrator session |
| **/admin/change-password** | POST | Changes administrator password; requires administrator session |

The legacy **/auth** endpoint is retired and returns HTTP 410. New portal flows use the FAS session-based endpoints.

## Diagnostics

Run these commands over SSH as root when diagnosing installation or runtime problems:

~~~sh
# OpenNDS status and current clients
ndsctl status
ndsctl json

# OpenLink service and process
/etc/init.d/voucher status
pgrep -af voucher_server

# OpenLink and OpenNDS logs
tail -n 100 /tmp/voucher.log
logread | grep -E 'opennds|openlink|voucher'

# Current OpenLink/OpenNDS configuration
uci show openlink
uci show opennds

# Voucher quota table (present when quota-limited vouchers are active)
nft list table inet openlink_quota
~~~

Remove or redact voucher codes, client IP/MAC addresses, session tokens, and other private information before sharing diagnostic output.

## Known limitations and active work

- **MIR3 install gate:** the historical r95/r87/r68 bundle passed X-WRT SDK build, dual-reader APK extraction and checksum validation in run #49374359343 / artifact #16802323245. It is unsigned and predates r96 credential-URL hardening. The current r96/r88/r69 SDK build completed in PR run #49376401822; artifact #16803477316 passed dual-reader extraction and checksum inspection. All candidate APKs remain unsigned and have not been tested by the router's normal-trust solver. Trusted-key signing, offline forward/rollback simulation, exact dependency verification, transaction headroom and MIR3 runtime acceptance remain open.
- **Resource headroom:** the last supplied MIR3 snapshot (2026-12-07) reported 27,656 KiB free overlay, separate MemAvailable samples of 12,488 KiB and 8,480 KiB, and an existing `voucher_server` file of 8,040 KiB. The r96 backend package reports a 13,564,326-byte installed size and 13,215,892-byte backend ELF. These values are not peak transaction scratch usage; the complete offline APK solver and candidate runtime RSS/CPU remain unmeasured on the 128 MiB MIR3.
- **Firmware provenance:** the r92 baseline used X-WRT 26.10 `ramips/mt7620`, `mipsel_24kc`, musl and APK. Its generic SDK kernel line is 6.18.64; the last router inventory says 6.18.55. The SDK did not ship the exact `kernel.version` file or expose module vermagic. No bridge-family module is directly required, but the backend depends on `nftables-json`; the live package database/world and trusted keyring must prove its transitive kernel-module dependencies already exist on the router.
- **OpenNDS per-client idle timeout:** upstream #778 implemented the optional override after openNDS 11.2.0 and placed it in the 12.0.0beta development line. The last MIR3 inventory reports 11.2.0-r1; verify exact vendor backports before relying on per-client enforcement. The global timeout remains the safe fallback.
- **Daily/monthly directional quotas:** implemented in candidate source with a persistent ledger, per-session allowances and BinAuth settlement, but not MIR3-accepted. Test duplicate/delayed/missing BinAuth end events, session restore, quota exhaustion and actual portal re-prompt on the exact installed openNDS build.
- **Free Trial behavior:** reported slow Save/prolonged CPU and duration/re-prompt behavior remain open until measured with timestamps, CPU snapshots and OpenNDS state on the MIR3.
- **Firewall and guest isolation:** duplicate firewall entries have been reported. Exact guest reachability, rule idempotency and least-privilege isolation still require runtime verification against OpenNDS/fw4/nftables.
- **Administrator transport:** an optional separate management-only HTTPS listener is implemented and disabled by default. Certificate issuance/trust, narrow firewall reachability and MIR3 runtime acceptance remain open; HTTP does not encrypt administrator credentials or cookies.
- **Quota exhaustion and portal re-prompt:** nftables can block traffic after a combined quota is exhausted, but this alone does not prove immediate OpenNDS deauthentication or a captive-portal re-prompt.
- **Payments:** six hosted/direct provider adapters are implemented with mocked tests, and Rocket Bill Pay now has a separate contract-mapped bill-reference/TrxID workflow with mocked tests. No genuine merchant sandbox transaction has been accepted through OpenLink. Direct Nagad still requires its provider-issued contract; the Rocket Bill Pay flow remains unverified until a real DBBL guide and sandbox acceptance are supplied. Aggregator wallet channels are not direct APIs. PayStation, shurjoPay, PortPos, aamarPay and Rocket refunds/reversals remain manual without a documented authoritative final-refund lifecycle.
- **Manual wallet requests:** separate bKash/Nagad/Rocket request channels support customer submission, status tracking/cancellation, admin review/rejection and voucher issuance only after explicit operator confirmation. A reference or screenshot is not payment proof; merchant-side transfer verification remains a human/business operation.
- **Device identity:** Browser-only remains the default Trial/Pass identity policy. MAC and Hybrid aliases reject conflicting records instead of auto-merging. Optional SMS/OIDC/account proofs are fail-closed when enabled; DHCP/browser signals are consented risk/review evidence, not hardware attestation.
- **Music theme audio:** no default MP3 is bundled. The candidate LuCI r90 UI lets an administrator upload, replace or remove a custom MP3 (up to 5 MiB); package validation and live-router upload/playback acceptance remain pending.
- **Other targets:** only the MIPSLE ramips/mt7620 SDK package build is covered by this candidate. Other targets require their own SDK builds and device tests.

These limitations remain visible because source tests and a clean APK build do not replace merchant acceptance or real-device acceptance. See [the current implementation and MIR3 status](docs/IMPLEMENTATION-STATUS-2026-12-15.md), [Known-issue diagnosis](docs/KNOWN-ISSUES.md), [the security review](docs/FEATURE-PARITY-AND-SECURITY-REVIEW.md), and [the quota architecture decision record](docs/QUOTA-ARCHITECTURE.md).

## Project lineage

OpenLink acknowledges the OpenNDS captive-portal foundation and project work in [RoseNet Captive Portal](https://github.com/nhAsif/RoseNet-Captive-Portal). The earlier [OpenLink-Captive-Portal repository](https://github.com/arafatrahmanzami/OpenLink-Captive-Portal) documents a predecessor standalone deployment and its historical UI and installer work. The package architecture and installation instructions in this repository are the current source of truth.

## Contributing

Contributions, bug reports, and suggestions are welcome. Please read [CONTRIBUTING.md](CONTRIBUTING.md) before submitting changes. Preserve existing authentication/session contracts, keep optional features lightweight by default, prefer native OpenNDS/nftables enforcement, and include tests for backend behavior.

## Security

For vulnerability reports, follow [SECURITY.md](SECURITY.md). Do not post real voucher records, passwords, credential-recovery keys, FAS secrets, cookies, session tokens, or unredacted router logs in public issues.

## License

OpenLink is distributed under [GPL-3.0](LICENSE). The bundled QR-code generator retains its separate MIT license in **luci-app-openlink/files/licenses/**.


## Payment integration status

Candidate source includes six previously implemented hosted/direct provider adapters and a separate Rocket Bill Pay biller/TrxID workflow. Rocket Bill Pay creates a bill number using the bank profile, accepts the customer TrxID and uses an authenticated server-side status lookup. It requires the DBBL-issued Biller ID, bill-number rules and the exact wire mapping; a TrxID or screenshot is never payment proof. The implementation includes replay protection and mocked tests, but DBBL sandbox acceptance and the official wire guide remain outstanding. Direct Nagad still requires its own authoritative merchant contract. PortPos and aamarPay callbacks are lookup triggers only; their broker verifies the original invoice/reference and exact BDT amount. Refund automation remains disabled where final refund status/amount cannot be established through the reviewed provider contract. No merchant credentials or genuine transactions have been provisioned.
