# OpenLink implementation and MIR3 status — 2026-12-15

> **Historical snapshot.** This document predates the successful r98/r93/r73 X-WRT SDK package build and the completed signing/inventory preparation. Do not use its pending-build/package-version statements as current status. See the [current 2026-12-16 implementation and MIR3 status](IMPLEMENTATION-STATUS-2026-12-16.md), [release checklist](RELEASE_CHECKLIST.md), and [complete project handoff](HANDOFF-2026-12-16.md).

This is the current status snapshot for the release candidate. The earlier [2026-12-07 status record](IMPLEMENTATION-STATUS-2026-12-07.md) is retained as historical evidence and is not the current package or payment checkpoint.

## Repository and candidate

- Repository: `arafatrahmanzami/luci-app-openlink`.
- Candidate branch: `release-candidate/mipsle-20261129`.
- The r97 backend and per-device speed-cap source passed source/MIPSLE validation and the X-WRT SDK package build in [run #49455015130](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49455015130). That build produced [artifact #16841815309](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49455015130/artifacts/16841815309), SHA-256 `a587f79a411f5506f80db53aedd01e1f5e2bcd50b5b846e55507302a4f64265d`; it contains backend r97 / LuCI r89 / meta r70 and predates the new LuCI audio uploader. The latest candidate adds the Music Theme upload endpoint/UI and r90/r71 package recipes. Exact r97/r90/r71 source validation passed in [run #49460734979](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49460734979); the dependent X-WRT SDK job in that run is currently downloading the pinned SDK, with compilation, dual-reader inspection and artifact upload not yet complete.
- Rocket Bill Pay POST-only credential-URL restriction is in code commit `ea41f3d91ade26fda02ef4d99d169f359f01289e`; its GET-rejection regression test is in `fe24d48708f93e0bf0f0f8f1725a8a8dad013b0e`. Exact current-head source/MIPSLE validation passed in [PR run #49376401822](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376401822); broker tests passed in [PR run #49376400841](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376400841).
- Current source recipes are backend r97, LuCI r90 and meta-package r71. LuCI r90 adds the Music Theme MP3 manager; meta r71 depends on LuCI r90 and backend r97. The completed r97/r89/r70 artifact is historical with respect to this new UI change. The r96/r88/r69 bundle is also historical and does not contain per-device speed caps.
- PR #1 remains open, draft and unmerged; base branch is `main`.
- Main baseline at this checkpoint: `73297e567a113397b43ff02d10fb7844c695c23b`.
- The live Xiaomi Mi Router 3 has not been changed by this source work. Existing backups and rollback archives remain preserved.
- Read-only MIR3 audit and Free Trial Save observer scripts are now included in the candidate branch. They passed static shell/read-only checks in run #49451504384. They prepare evidence collection only; no real-router measurements have yet been collected.

## Current source and package validation

| Component | Candidate version | Package architecture |
|---|---:|---|
| `openlink-portal` | 1.0-r97 | `mipsel_24kc` |
| `luci-app-openlink` | 1.0-r90 | `mipsel_24kc` |
| `luci-app-openlink-captive-portal` | 1.0-r71 | `noarch` |

Historical SDK package-build validation for the prior r94/r86/r67 source checkpoint:

- [Push run #49361004353](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361004353): source validation, MIPSLE smoke build and full X-WRT 26.10 `ramips/mt7620` package build passed.
- [PR validation run #49361022326](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361022326): source validation and MIPSLE smoke build passed.
- [Broker run #49361022338](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49361022338): broker unit/security validation passed.

Source validation includes Go tests, `go vet`, vulnerability scan, frontend build/static checks, shell and Lua 5.1 syntax, LuCI UCI transaction tests, OpenNDS BinAuth reason tests, theme allowlist tests, sysupgrade keep-file tests, JSON validation and MIPSLE soft-float compilation.

The current r96/r88/r69 package build completed in [PR run #49376401822](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376401822), producing [artifact #16803477316](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/49376401822/artifacts/16803477316). The 4,565,422-byte ZIP SHA-256 is `a404f3675437c7c28f95ac0b9ac568441f123baa9c0a063bd53090f085946fe0`. The downloaded bundle and every entry in its inner `SHA256SUMS` manifest were independently verified. The three packages are backend r96 (`mipsel_24kc`, SHA-256 `8f3be486c975cd7ad38d991ab234b1e9ffa0e6e63f1af5bdf1b9684b533dcd8c`), LuCI r88 (`mipsel_24kc`, SHA-256 `8fc743624c5b7b11d076a88047cf6968cf35dbaf136337f51b4e48a106ef0636`) and meta r69 (`noarch`, SHA-256 `38b4c9c7fc8591e8f00fc43539ba29b3c7bc5b1d0e3cf6f72cddf77466082b55`). CI extracted and inspected all three with X-WRT APK 3.0.5-r4 and the rebuilt APK 3.0.2-r5 reader; metadata, dependencies, payload/modes, MIPSLE ELF and package/payload checksums passed. The backend APK reports installed size 13,564,326 bytes and contains a 13,215,892-byte statically linked MIPSLE soft-float ELF. This bundle remains unsigned and experimental, not installation-approved.

The prior r95/r87/r68 bundle, artifact #16802323245, is historical and superseded because it predates the r96 Rocket credential-URL restriction. The exact r96/r88/r69 build also confirms that the SDK did not ship `staging_dir/target-*/kernel.version`; its generic kernel metadata says 6.18.64 only. The last supplied MIR3 inventory reports kernel 6.18.55, so module/kernel compatibility is still unproven.

**Important:** the APKs are unsigned experimental CI artifacts. The `--allow-untrusted` option was used only for local package extraction/inspection. It is not a signature check and does not make the packages safe or approved to install.

## Music Theme audio upload

The LuCI General tab now includes a Music Theme audio manager. An administrator can upload, replace or remove one MP3 file (maximum 5 MiB). The controller streams the upload to a temporary file, checks the extension and MPEG/ID3 frame header, restricts file permissions to 0644, and atomically replaces `/www/voucher/music.mp3`. Failed validation leaves the previous file untouched. The upload does not modify UCI, restart OpenNDS or restart the OpenLink backend. New Music Theme portal loads use the installed track; visitors start playback with the existing Connect action.

No audio file is bundled by default. The administrator supplies an MP3 they are entitled to use. This is source-level implementation only until current LuCI r90/meta r71 source validation, matching X-WRT APK build and live LuCI upload acceptance pass. The previously built r97/r89/r70 artifact does not contain this feature and must not be presented as containing it.

## Trusted LAN and guest network boundary

The current configuration identifies `br-voucher` (`192.168.254.1`) as the captive-portal/guest interface. Trusted-LAN classification means identifying which separate interface, bridge, VLAN and subnet the owner uses to reach LuCI/SSH. Guest clients should be able to reach only the captive portal and internet, not the administrator interface, SSH, home LAN or private devices. The current voucher-interface setting alone does not identify the administrator's actual management path. Do not create automatic trusted-zone firewall rules until a read-only inventory verifies the physical/Wi-Fi/VLAN topology and current management route; incorrect rules could either expose administration to guests or lock the owner out.

## Implemented source capabilities

### Captive portal and voucher administration
### Per-device speed caps

The saved Connected Devices directory supports optional upload/download caps in kbit/s. Voucher, Free Trial and Provider Pass paths apply them during the next OpenNDS authorization. A zero value inherits the baseline and the lower of a device cap and an inherited nonzero rate is used. Existing authenticated sessions are not modified. The detailed policy is in [PER-DEVICE-SPEED-CAPS.md](PER-DEVICE-SPEED-CAPS.md); the real MIR3 still needs a fresh-session throughput acceptance test.


The candidate includes the OpenNDS-backed captive portal, voucher lifecycle and batch operations, Free Trial and Provider Contact Pass, per-voucher rate/quota/session policies, durable usage state, LuCI settings, web admin UI, themes, backup/restore and sysupgrade preservation. Optional policies remain configurable and should remain disabled/unlimited until measured on the target router.

### Identity and review

The candidate includes Browser/MAC/Hybrid/Risk-based Hybrid identity policies, optional SMS and Google/Meta proofs, verified account binding, guest-consented DHCP/coarse browser review signals, a fail-closed identity resolver, an administrator review queue and manual inspection workflow. Browser storage, MAC addresses, DHCP characteristics and browser environment signals are not immutable device identity. Additional factors remain off by default until provider callbacks and router acceptance are completed.

### Payments

Seven provider routes are implemented in source:

1. SSLCOMMERZ hosted checkout, including the merchant-enabled channel filter.
2. Direct bKash v1.2.0-beta Tokenized Checkout without-agreement.
3. PayStation hosted aggregation.
4. shurjoPay hosted checkout.
5. PortPos v2 hosted invoices.
6. aamarPay hosted checkout.
7. A separate contract-mapped Rocket Bill Pay bill-reference/TrxID verification workflow.

The shared order system uses durable orders, immutable voucher-term snapshots, integer-paisa BDT amounts, authenticated broker requests, idempotency and order-to-voucher reconciliation. The broker, not the router or browser, holds payment provider credentials and performs authoritative provider verification.

Rocket Bill Pay has encrypted sandbox/live credential slots, bank-profiled bill-number generation, durable bill orders, customer TrxID submission, authenticated order-bound status lookup, exact Biller ID/bill number/TrxID/amount matching, replay protection and an admin reconciliation action. Its wire mapping must be filled from the actual DBBL-issued merchant guide. The current mapping profile supports HTTPS DBBL-owned hosts, JSON/form requests, JSON responses and explicit authentication placement. If the actual guide specifies another protocol, it needs reviewed implementation and tests. Mock tests are not DBBL certification.

A separate manual bKash/Nagad/Rocket request workflow supports customer submissions, pending/review/reject/operator-confirmed approval, duplicate-safe voucher fulfilment, audit history and encrypted off-router archive backup/preview restore. A customer-provided transaction reference, screenshot, SMS or IVR message is not authoritative payment proof. The operator must independently verify the merchant-side transfer before approval.
Manual-payment lifecycle events are also written to the local notification feed using generic messages with no customer transaction reference, payer phone, client IP or MAC. Notification persistence errors are now logged instead of silently discarded, with a regression test for event coverage and privacy.

**Payment acceptance is not complete:** no genuine provider-hosted sandbox end-to-end transaction has been completed through OpenLink, and no production merchant credentials or transactions are configured. Direct Nagad remains unimplemented pending its provider-issued merchant contract. Rocket Bill Pay source support exists, but DBBL contract review and real sandbox acceptance remain pending. SSLCOMMERZ/PayStation wallet channels are aggregator routes, not direct Nagad/Rocket APIs. Automatic Bangla QR fulfillment requires a merchant-specific acquiring bank/PSP/PSO API and authenticated order-bound transaction status. Automatic refunds/reversals remain manual where a provider contract does not expose a complete authoritative lifecycle.

Merchant onboarding, contracts, eligibility/KYC and any real payment credentials must be handled by an appropriately authorized adult/business representative. Merchant secrets and personal payment data must not be put in chat, Git, router UCI or CI artifacts. Keep online payment plans disabled until the intended provider routes pass genuine acceptance.

### Telegram remote administration

Telegram controls a limited, allowlisted subset of OpenLink administrator functions. Remote writes are opt-in, confirmation-bound and audited; arbitrary shell, SSH, Wi-Fi/WAN/LAN/DHCP/DNS/firewall configuration, firmware/reboot and merchant-payment mutations are excluded. Full guest IP addresses are intentionally retained in private messages to configured allowlisted administrators under the documented operator-approved data-sharing policy. Voucher redemption codes, FAS/session tokens and credentials remain withheld.

## Outstanding release and MIR3 acceptance gates

### Package trust and compatibility

- Refresh the read-only MIR3 inventory. The last supplied inventory is dated 2026-12-07 and reported kernel 6.18.55.
- Obtain the complete current `/etc/apk/db/installed`, `/etc/apk/world`, trusted keys, `/etc/apk/arch`, `apk --print-arch` and exact installed package versions.
- The current SDK job reports generic `LINUX_VERSION-6.18=.64` but does not ship `staging_dir/target-*/kernel.version`; do not infer a full kernel build hash or module vermagic from that value.
- The r94 package build emitted no `kmod-nft-bridge` APK/module, and OpenLink has no direct dependency on that module because the quota table uses nftables family `inet`. This does not prove the live router's dependency state: the backend still depends on `nftables-json`; verify the existing `kmod-nft-core` chain against the exact installed package database/world without replacing or upgrading kernel modules.
- Sign the exact APKs with a private key trusted by the router and verify them with the router keyring. Then run normal-trust offline forward/rollback solver checks. Measure transaction scratch space, free overlay after transaction and rollback behavior. Do not install the unsigned CI artifacts.

### Router runtime acceptance

- [Issue #2 — Free Trial save latency, CPU and session expiry](https://github.com/arafatrahmanzami/luci-app-openlink/issues/2) remains open pending timestamped save measurements, CPU/process snapshots, OpenNDS state and actual expiry/re-prompt evidence.
- [Issue #3 — duplicate firewall entries](https://github.com/arafatrahmanzami/luci-app-openlink/issues/3) remains open pending sanitized live `uci show firewall`, relevant `fw4 print`, nftables and LuCI screenshot evidence that identifies the actual duplicate object.
- [Issue #5 — dashboard live-client count](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5) remains open pending comparison with `ndsctl json` for voucher, Free Trial, Provider Pass, deauthentication and OpenNDS-unavailable states.
- Complete controlled checks for guest isolation, DNS/DHCP, OpenNDS callbacks, quotas/re-prompt, identity conflicts/manual review, LuCI operation, runtime RSS/CPU, uninstall/rollback and retention of existing administrator data.

### Merchant acceptance

- [Issue #4 — MFS payment verification and voucher issuance](https://github.com/arafatrahmanzami/luci-app-openlink/issues/4) remains open until genuine provider-side sandbox tests and deployment gates pass.
- Obtain the official DBBL Bill Pay Biller API guide and approved sandbox through the authorized merchant representative; verify the actual protocol and complete a real bill payment plus authoritative TrxID status lookup.
- Obtain Nagad's provider-issued merchant contract before implementing a direct Nagad adapter.
- Obtain the acquiring bank/PSP/PSO Bangla QR merchant API before implementing automatic QR fulfillment.
- Complete provider-specific callback, duplicate/late notification, timeout, reconciliation, refund/reversal and exactly-once voucher acceptance tests.

### Remaining source hygiene

The current source workflow reports a non-blocking Go formatting cleanup warning for `manual_payment_requests_test.go`. The workflow's review artifact contains a formatted copy; Go tests, vet and the source validation workflow passed. This is cleanup debt, not a live-payment or router acceptance result.

## No installation or live-router change

No candidate APK has been installed. No router configuration, network, firewall, DHCP, wireless, OpenNDS service, feed, reboot or sysupgrade operation was performed by this source work. PR #1 remains draft/open/unmerged; `main` remains unchanged. Preserve all existing backup and rollback archives until the agreed captive-portal and voucher-auth acceptance tests pass.
