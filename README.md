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
  - [Provider information and manual payments](#5-provider-information-and-manual-payment-instructions)
  - [Guest network and wireless configuration](#6-guest-network-wireless-dhcp-and-firewall-configuration)
  - [LuCI management](#7-luci-management-and-service-health)
  - [Web administrator panel](#8-browser-based-administrator-panel)
- [Architecture](#architecture)
- [Using OpenLink](#using-openlink)
- [Build from source](#build-from-source)
- [Release checklist](docs/RELEASE_CHECKLIST.md)
- [Current candidate r22/r26 release notes](docs/releases/CANDIDATE-r22-r26-DRAFT.md)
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

The release-candidate branch remains **open, draft and unmerged**. The latest source-validation and X-WRT SDK package-build run completed successfully on 6 December 2026 (GitHub Actions run [#47610252477](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47610252477)). The package build produced and audited all three candidate APKs.

| Component | Candidate package revision | Target |
|---|---:|---|
| Go backend and portal assets — openlink-portal | 1.0-r45 | `mipsel_24kc` |
| LuCI application — luci-app-openlink | 1.0-r52 | `mipsel_24kc` |
| Convenience meta-package — luci-app-openlink-captive-portal | 1.0-r29 | `noarch` |

**Build evidence:** X-WRT 26.10 `ramips/mt7620` SDK, GCC 15.3.0, musl and MIPSLE soft-float. APK metadata and dependency floors, payload/mode manifests, hashes, MIPS ELF architecture and bounds checks passed. Both APK 3.0.5-r4 and the rebuilt APK 3.0.2-r5 compatibility reader extracted and inspected the packages. Artifact `openlink-xwrt-26.10-ramips-mt7620-apk-packages-experimental` is attached to run #47610252477. The artifact is unsigned experimental output, not installation approval.

**Payments remain optional and disabled by default.** Implemented adapters are SSLCOMMERZ hosted checkout and direct bKash v1.2.0-beta Tokenized Checkout without-agreement (mode 0011). The broker is not deployed, no merchant credentials are configured, and neither provider has passed a genuine merchant sandbox end-to-end test.

**Nagad:** no direct adapter is implemented or selectable. Nagad's current merchant integration guide is not publicly published; third-party implementations report a merchant-issued guide (v3.3) for initialize/place-order/status-check flows, but that material is not a substitute for the exact guide and sandbox contract issued to the authorized merchant. Refund support is not to be assumed.

**Rocket:** no direct DBBL/Rocket adapter is implemented or selectable. DBBL's public Rocket merchant-payment flow is merchant-initiated and does not document an automated server-to-server e-commerce API. SSLCOMMERZ's official hosted-checkout docs list a `dbblmobilebanking` channel, labelled “DBBL Mobile Banking”; this is a possible aggregator route to investigate, **not proof that Rocket is enabled for a particular merchant**. The merchant must confirm the precise wallet/channel mapping with SSLCOMMERZ and test it in that merchant's sandbox. Any such transaction remains an SSLCOMMERZ order, not a direct Rocket integration.

**MIR3 installation remains blocked.** The last supplied router inventory is dated 2026-11-30. A fresh read-only inventory, trusted package-signing-key verification, offline dependency/upgrade/rollback solver checks, storage headroom and controlled MIR3 acceptance are still required. No candidate package has been transferred or installed; no router configuration, network, Wi-Fi, firewall, service, reboot or sysupgrade operation has been performed. Existing backups and rollback archives remain protected until the previously agreed r8 portal and voucher-authentication acceptance tests pass.

PR #1 remains draft/open/unmerged, `main` is unchanged, and the live MIR3 remains untouched. See the payment [integration roadmap](docs/PAYMENT-INTEGRATION-ROADMAP.md), [broker deployment and security notes](payment-broker/README.md), and [MIR3 recovery runbook](docs/MIR3-UPGRADE-RECOVERY.md).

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
- Set an optional per-voucher data allowance in decimal MB. A value of **0** means unlimited.

Per-voucher data allowances are enforced using OpenLink's nftables quota table and kernel quota counters; they do not require a separate traffic-accounting polling daemon. The upload and download directions use OpenNDS authorization limits. A rate limit affects the next authorization; changing it does not automatically reconfigure an already active session.

### 3. Optional Free Internet Trial

The customer portal can display a Free Internet Trial action when it is enabled by the administrator.

- Disabled by default.
- Configurable trial duration in minutes.
- Independent upload and download rate settings in kbit/s; **0** means no OpenLink-specific rate cap.
- A browser identity can claim one trial under the current claim policy.
- Optional combined upload + download data allowance in decimal MB; **0** means unlimited.
- The data cap uses one nftables quota counter and does not require a polling daemon.
- The feature can be enabled or disabled in LuCI without removing the portal or voucher functionality.

When the data cap is exhausted, nftables drops further traffic for that client. OpenNDS may keep the session authenticated until its normal deauthentication/timeout event, so an immediate portal re-prompt is not guaranteed.

**Identity limitation:** the current browser identity is a random value stored in that browser profile and hashed by the backend. It is not a hardware ID or tamper-proof device identity. Clearing browser storage, using another browser profile, or switching devices can create a different identity.

### 4. Provider Contact Pass

Provider Contact Pass is a separate optional way to grant general internet access without redeeming a voucher.

- Independent of voucher redemption and Free Internet Trial.
- Configurable duration in minutes.
- Renewal choices include **Once (lifetime)**, **daily**, **monthly**, and **yearly** calendar policies, plus a configurable rolling interval of **1–10,000 minutes, hours, days, weeks, months, or years**.
- Separate upload and download speed limits; both must be positive before the pass can be enabled.
- Optional combined upload + download data allowance per successful renewal period in decimal MB; **0** means unlimited.
- Claim tracking uses the same browser-profile identity model described above.

Each successful renewal cycle receives a separate nftables quota counter. On exhaustion, traffic is dropped; OpenNDS may not immediately redirect the client to the portal until its normal session cleanup occurs.

Legacy daily/monthly/yearly choices use router-local calendar boundaries. Custom intervals run from the previous successful claim; months and years use calendar arithmetic with month-end dates clamped to the final day of the target month.

### 5. Provider information and manual payment instructions

Administrators can optionally display provider information on the customer portal:

- Business/provider name.
- Contact email and phone.
- WhatsApp contact.
- bKash, Nagad, and Rocket payment details.
- Free-text payment instructions displayed as plain text.\n- Each public provider/payment field has an individual Copy control; this does not verify or process a payment.

Payment details are **manual information only**. This release does not initiate MFS transactions, receive payment callbacks, or automatically verify payments ([issue #4](https://github.com/arafatrahmanzami/luci-app-openlink/issues/4)).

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
- Five portal themes are selectable on the candidate branch: Default, Modern, Corporate, Music (visual theme; no audio asset), and Bangla Business. The Bangla Business theme supports editable business name, tagline, address, opening hours, and one-service-per-line lists.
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

The GitHub Actions workflow runs backend tests, Go vet, shell syntax checks, JSON validation, and a MIPSLE cross-compile smoke build. It uploads a short-lived CI artifact for inspection. **That artifact is only the Go backend executable; it is not an APK/IPK package and is not a complete router installation.** Installable packages still have to be built and checked using the matching X-WRT SDK/build tree.

### Run backend tests

The Go module is in **openlink-portal/backend/**. Use Go 1.26 or newer as required by go.mod; the verified X-WRT package build used Go 1.27.x.

~~~sh
cd openlink-portal/backend
gofmt -l *.go
go test ./...
go vet ./...
~~~

See [Building](docs/BUILDING.md), [Installation and upgrade](docs/INSTALLATION.md), and [Compatibility](docs/COMPATIBILITY.md) for the detailed procedures and verification requirements. The [release checklist](docs/RELEASE_CHECKLIST.md) defines the package and router tests required before publishing a release. The candidate has [draft r21/r25 release notes](docs/releases/CANDIDATE-r21-r25-DRAFT.md); the earlier [r19/r23 notes](docs/releases/BASELINE-r19-r23-DRAFT.md) describe the previously installed baseline. Neither is a published release.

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

- **No router certification yet:** the r25/r29/r6 APKs build successfully for X-WRT 26.10 ramips/mt7620, but the current router has not had a fresh inventory, router-side trust verification, transaction simulation or installation test for this package set.
- **Free Trial behavior:** reported slow Save/prolonged CPU and duration/re-prompt behavior remain open until measured with timestamps, CPU snapshots and OpenNDS state on the MIR3.
- **Firewall and guest isolation:** duplicate firewall entries have been reported. The current source also stages broad ACCEPT zone policies and a portal access rule; exact guest reachability must be verified against OpenNDS and fw4/nftables before tightening.
- **Administrator transport:** OpenLink admin routes deny direct guest-subnet requests, but the Go app still serves admin over the shared HTTP listener on port 7891. HTTP does not encrypt the password or cookies. A separate management-only HTTPS design is an outstanding security gate.
- **Trial/pass quotas:** nftables drops traffic after quota exhaustion, but immediate OpenNDS deauthentication or portal re-prompt is not guaranteed.
- **Device identity:** Trial/Pass claim identity is browser-profile based, not a tamper-proof hardware identity.
- **MFS payments:** bKash/Nagad/Rocket values are manual provider information only. There is no merchant callback verification, payment reconciliation or automatic voucher issuance.
- **Music theme audio:** the visual theme exists, but no playable licensed MP3 is included.
- **Other targets:** only the MIPSLE ramips/mt7620 SDK package build is covered by this candidate. Other targets require their own SDK build and device tests.

These limitations remain visible because source tests and a clean APK build do not replace real-device acceptance. See [the current status and acceptance plan](docs/STATUS-2026-12-03.md), [Known-issue diagnosis](docs/KNOWN-ISSUES.md), and [the security review](docs/FEATURE-PARITY-AND-SECURITY-REVIEW.md).

## Project lineage

OpenLink acknowledges the OpenNDS captive-portal foundation and project work in [RoseNet Captive Portal](https://github.com/nhAsif/RoseNet-Captive-Portal). The earlier [OpenLink-Captive-Portal repository](https://github.com/arafatrahmanzami/OpenLink-Captive-Portal) documents a predecessor standalone deployment and its historical UI and installer work. The package architecture and installation instructions in this repository are the current source of truth.

## Contributing

Contributions, bug reports, and suggestions are welcome. Please read [CONTRIBUTING.md](CONTRIBUTING.md) before submitting changes. Preserve existing authentication/session contracts, keep optional features lightweight by default, prefer native OpenNDS/nftables enforcement, and include tests for backend behavior.

## Security

For vulnerability reports, follow [SECURITY.md](SECURITY.md). Do not post real voucher records, passwords, credential-recovery keys, FAS secrets, cookies, session tokens, or unredacted router logs in public issues.

## License

OpenLink is distributed under [GPL-3.0](LICENSE). The bundled QR-code generator retains its separate MIT license in **luci-app-openlink/files/licenses/**.
