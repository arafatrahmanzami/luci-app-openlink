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
- [Current implementation and MIR3 status](docs/IMPLEMENTATION-STATUS-2026-12-07.md)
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

The release-candidate branch remains **open, draft and unmerged**. Source validation and the X-WRT 26.10 MIPSLE package build passed in [run #47801810891](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47801810891). The source job passed Go format/tests/vet/govulncheck, shell/BinAuth/theme/sysupgrade checks, Lua syntax, LuCI transaction/voucher-list tests, JSON validation and the MIPSLE smoke build. The package job built all three APKs, ran the APK 3.0.5-r4 and 3.0.2-r5 readers, inspected package metadata/modes/hashes and uploaded artifact [#16053371362](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/47801810891/artifacts/16053371362). The package build source checkpoint was 3c60c1e6da88dec85a9e27b56f3880da63114902; current branch head 2d71e3cbce13966d12e33fe1c8af57f9b5e0bdbd only removes one blank line from main.go after that build. The bundle remains unsigned experimental output, not installation approval.

| Component | Candidate package revision | Target |
|---|---:|---|
| Go backend and portal assets — openlink-portal | 1.0-r52 | `mipsel_24kc` |
| LuCI application — luci-app-openlink | 1.0-r58 | `mipsel_24kc` |
| Convenience meta-package — luci-app-openlink-captive-portal | 1.0-r37 | `noarch` |

**Artifact and package hashes:** outer ZIP SHA-256 `2fbc87bb590f97070c1c7b6fc41548df3b908ad5d15419dd669672b8c57ad49d`; inner tar.gz SHA-256 `2b768c59d63761bae260e867d6a4eae56ffb5026a472dc582d871aef2710f5ab`. Backend APK SHA-256 `b38bf4a5bafb7a0262d87c1897bc7c5898342b49aebad00dc8f306aad97ed632`; LuCI APK SHA-256 `cf2a0b38345c863c90bbbc4b78673ca46c5838ff465f691559005a11991124c2`; meta APK SHA-256 `6016d754e28d96372b73446136aaffab30f95abc99f4de327dde26b14816174a`. The backend installed-size metadata is 12,782,493 bytes; its executable is 12,231,348 bytes. The outer archive and every top-level archive SHA256SUMS entry passed independent local verification.

**Payments are optional.** Candidate source includes SSLCOMMERZ hosted checkout and direct bKash v1.2.0-beta Tokenized Checkout without-agreement (mode 0011). The broker is not deployed with merchant credentials and neither adapter has completed a genuine merchant sandbox end-to-end transaction. Direct Nagad and Rocket adapters are not implemented or selectable. See the [payment integration roadmap](docs/PAYMENT-INTEGRATION-ROADMAP.md).

**Per-client idle timeout:** openNDS upstream issue [#778](https://github.com/openNDS/openNDS/issues/778) is completed on the openNDS 12.0.0beta branch. OpenLink stores a per-voucher idle-timeout policy and passes the optional ninth `ndsctl auth` argument. The live MIR3 runs openNDS 11.2.0-r1, which ignores that new argument and continues to use the global timeout. A compatible openNDS v12 build must be separately validated before this policy is enforced on the MIR3.

**Recurring daily/monthly quotas (candidate source):** upstream issue [#779](https://github.com/openNDS/openNDS/issues/779) remains open; the maintainer does not plan native recurring accounting. OpenLink now implements a durable per-voucher ledger, separate daily/monthly upload/download accounting, concurrent-session reservations, timezone-aware calendar boundaries, BinAuth settlement and startup recovery. LuCI exposes the controls for single, batch and edit flows; all four limits default to zero (disabled). OpenNDS enforces the remaining per-session directional allowance. Startup recovery now distinguishes a confirmed missing token from an ambiguous query by validating OpenNDS's full client list in both the recurring-ledger and lifetime-quota recovery paths. The r52/r58/r37 APK build is complete and source-level tests pass. Signing/solver checks and MIR3 runtime/re-prompt acceptance remain pending. See [QUOTA-ARCHITECTURE.md](docs/QUOTA-ARCHITECTURE.md).

**MIR3 installation remains blocked.** A read-only router inventory was supplied on 2026-12-07. The r52/r58/r37 APK set is unsigned and still requires signing with the firmware-trusted private key, strict signature verification, offline upgrade and rollback solver simulations against the exact installed database/world file, and measured storage/RAM headroom. The candidate backend binary is larger than the installed one, and candidate runtime RSS is not yet measured. The package post-upgrade hook restarts the voucher service. No candidate package has been transferred or installed; no router configuration, network, Wi-Fi, firewall, service, feed, reboot or sysupgrade operation has been performed. Existing backups and rollback archives remain protected until the previously agreed r8 portal and voucher-authentication acceptance tests pass.

PR #1 remains draft/open/unmerged, `main` is unchanged, and the live MIR3 remains untouched. See [the current implementation and MIR3 status](docs/IMPLEMENTATION-STATUS-2026-12-07.md), [the release checklist](docs/RELEASE_CHECKLIST.md), [broker deployment and security notes](payment-broker/README.md), and [the MIR3 recovery runbook](docs/MIR3-UPGRADE-RECOVERY.md).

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

The separate hosted-checkout feature supports SSLCOMMERZ and direct bKash adapters in candidate source. It is available only when a separately hosted payment broker, an enabled plan and merchant configuration are present. Provider callbacks are not trusted by themselves; the broker must verify the transaction with the provider, and the router must reconcile the authoritative order state before voucher issuance.

**Payment acceptance is incomplete:** no genuine merchant sandbox end-to-end transaction has been completed for SSLCOMMERZ or bKash, and the broker is not deployed with merchant credentials. Direct Nagad and Rocket adapters are not implemented. A possible Rocket wallet channel through SSLCOMMERZ requires confirmation for the actual merchant account. Manual provider information can still be displayed independently of online checkout.

**Manual payment requests are implemented in the release-candidate source:** when an administrator enables manual payment for a plan, a customer with a valid OpenNDS/FAS session can submit the selected plan/channel, transaction reference and payer phone. OpenLink creates a pending request, displays a request ID and one-time cancellation code, and provides a separate track-later page. The customer can check status and cancel only while the request is still pending. The authenticated admin Requests page can move a request to review, reject it with a note, or approve it only after the operator records a verification note and explicitly confirms that the merchant-side amount, channel and reference were independently checked. Voucher issuance is tied to the request ID to make approval retries idempotent.

**This is not automatic payment verification:** OpenLink does not query bKash, Nagad, Rocket or a bank for these manual requests. A customer-supplied transaction reference or screenshot is not settlement proof. Do not approve a request until the authorized merchant account confirms the exact transfer. This manual workflow is separate from the still-unaccepted SSLCOMMERZ and bKash online adapters.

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

The GitHub Actions workflows run backend tests, Go vet, vulnerability checks, shell/Lua/JSON validation, LuCI transaction tests and a MIPSLE cross-compile smoke build. A separate X-WRT SDK workflow builds the backend, LuCI and convenience APKs, inspects package metadata/payloads with current and compatibility APK readers, and uploads a short-lived experimental bundle. The MIPSLE smoke binary is not an APK. Neither artifact is firmware certification or installation approval; unsigned APKs must be signed and verified against the target firmware's trusted keys.

### Run backend tests

The Go module is in **openlink-portal/backend/**. Use Go 1.26 or newer as required by go.mod; the verified X-WRT package build used Go 1.27.x.

~~~sh
cd openlink-portal/backend
gofmt -l *.go
go test ./...
go vet ./...
~~~

See [Building](docs/BUILDING.md), [Installation and upgrade](docs/INSTALLATION.md), and [Compatibility](docs/COMPATIBILITY.md) for the detailed procedures and verification requirements. The [release checklist](docs/RELEASE_CHECKLIST.md) defines the package and router tests required before publishing a release. The current package, signing, solver and MIR3 status is recorded in [IMPLEMENTATION-STATUS-2026-12-07.md](docs/IMPLEMENTATION-STATUS-2026-12-07.md). Historical r21/r25 and r19/r23 drafts are not the current package set and are not published releases.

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

- **MIR3 install gate:** the latest completed experimental APKs are backend r49, LuCI r55 and meta r34. They build and pass static APK inspection, but remain unsigned and have not passed exact router-trust verification, normal-trust offline solver simulation, transaction headroom or hardware acceptance.
- **Resource headroom:** the supplied MIR3 inventory reports about 27,656 KiB free overlay and 8,480 KiB MemAvailable in one sample. The candidate backend is about 11.7 MB versus an installed executable around 8.0 MiB; candidate runtime RSS and peak package transaction storage are not measured. Do not assume suitability from package-build success.
- **Firmware provenance:** the candidate is built with X-WRT 26.10 SDK for ramips/mt7620, MIPSLE, musl and APK. Those target properties align with the supplied MIR3 inventory, but identical firmware/feed provenance and APK solver behaviour have not been proved.
- **OpenNDS per-client idle timeout:** implemented upstream on openNDS 12.0.0beta and integrated in OpenLink source. Current MIR3 openNDS 11.2.0-r1 does not enforce the new per-client argument; global timeout behavior remains until a compatible OpenNDS v12 build is separately validated.
- **Daily/monthly directional quotas:** not implemented. The current voucher data cap is a combined lifetime nftables quota. The proposed recurring ledger, concurrent-session reservation, session settlement and calendar-boundary recovery are documented in [QUOTA-ARCHITECTURE.md](docs/QUOTA-ARCHITECTURE.md).
- **Free Trial behavior:** reported slow Save/prolonged CPU and duration/re-prompt behavior remain open until measured with timestamps, CPU snapshots and OpenNDS state on the MIR3.
- **Firewall and guest isolation:** duplicate firewall entries have been reported. Exact guest reachability, rule idempotency and least-privilege isolation still require runtime verification against OpenNDS/fw4/nftables.
- **Administrator transport:** an optional separate management-only HTTPS listener is implemented and disabled by default. Certificate issuance/trust, narrow firewall reachability and MIR3 runtime acceptance remain open; HTTP does not encrypt administrator credentials or cookies.
- **Quota exhaustion and portal re-prompt:** nftables can block traffic after the combined quota is exhausted, but this alone does not prove immediate OpenNDS deauthentication or a captive-portal re-prompt.
- **Payments:** SSLCOMMERZ and direct bKash adapters exist in source with mocked tests, but neither has completed a genuine merchant sandbox acceptance test. Direct Nagad and Rocket adapters are not implemented. Manual provider information is not payment verification.
- **Device identity:** Browser-only remains the default Trial/Pass identity policy. Risk-based Hybrid adds OpenNDS MAC aliasing and separately configured required phone/account proofs; none is hardware attestation. Optional DHCP/browser signals are review-only, explicitly consented and revocable.
- **Music theme audio:** the visual theme exists, but no playable licensed MP3 is included.
- **Other targets:** only the MIPSLE ramips/mt7620 SDK package build is covered by this candidate. Other targets require their own SDK builds and device tests.

These limitations remain visible because source tests and a clean APK build do not replace real-device acceptance. See [the current implementation and MIR3 status](docs/IMPLEMENTATION-STATUS-2026-12-07.md), [Known-issue diagnosis](docs/KNOWN-ISSUES.md), [the security review](docs/FEATURE-PARITY-AND-SECURITY-REVIEW.md), and [the quota architecture decision record](docs/QUOTA-ARCHITECTURE.md).

## Project lineage

OpenLink acknowledges the OpenNDS captive-portal foundation and project work in [RoseNet Captive Portal](https://github.com/nhAsif/RoseNet-Captive-Portal). The earlier [OpenLink-Captive-Portal repository](https://github.com/arafatrahmanzami/OpenLink-Captive-Portal) documents a predecessor standalone deployment and its historical UI and installer work. The package architecture and installation instructions in this repository are the current source of truth.

## Contributing

Contributions, bug reports, and suggestions are welcome. Please read [CONTRIBUTING.md](CONTRIBUTING.md) before submitting changes. Preserve existing authentication/session contracts, keep optional features lightweight by default, prefer native OpenNDS/nftables enforcement, and include tests for backend behavior.

## Security

For vulnerability reports, follow [SECURITY.md](SECURITY.md). Do not post real voucher records, passwords, credential-recovery keys, FAS secrets, cookies, session tokens, or unredacted router logs in public issues.

## License

OpenLink is distributed under [GPL-3.0](LICENSE). The bundled QR-code generator retains its separate MIT license in **luci-app-openlink/files/licenses/**.
