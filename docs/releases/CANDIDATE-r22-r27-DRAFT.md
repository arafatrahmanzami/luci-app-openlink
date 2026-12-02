# OpenLink Captive Portal — candidate backend r22 / LuCI r27 / meta r3

> **Release-candidate status only. Not a stable release. Not approved for router installation.** The MIR3 router must remain unchanged until a fresh package build, signing/trust checks, transaction simulation, backup review and runtime acceptance plan are complete.

## Candidate identity

- Repository: `arafatrahmanzami/luci-app-openlink`
- Branch: `release-candidate/mipsle-20261129`
- Pull request: [#1](https://github.com/arafatrahmanzami/luci-app-openlink/pull/1), draft/open, base `main`.
- Candidate packages: backend `openlink-portal 1.0-r22`, LuCI `luci-app-openlink 1.0-r27`, meta-package `luci-app-openlink-captive-portal 1.0-r3`.
- The r27 package revision supersedes r26 because the checked-Apply confirmation controller needed a theme allowlist correction after the successful r22/r26 build.

## Verified source correction

The backend renderer and LuCI settings model accepted `bangla-business`, and the backend migration/start helper accepted it. The post-confirmation controller allowlist did not. Therefore, when a theme change was combined with a structural change requiring checked Apply, the controller could report the selected theme as invalid after confirmation and skip synchronizing it to the backend.

The controller now includes `["bangla-business"] = true`. The theme regression script now checks:
1. the LuCI settings theme allowlist;
2. the checked-Apply confirmation controller allowlist;
3. the backend migration/start helper allowlist.

The LuCI package release was incremented from r26 to r27 so the controller fix is included in a newly built APK. The prior r26 APK must not be installed. This correction does not change backend r22 or meta r3 source.

## Build and validation status

The previous X-WRT 26.10 run-15 matrix completed successfully for 18/18 target jobs, including `ramips-mt7620`. Its MIR3 artifact (backend r22 / LuCI r26 / meta r3) is preserved as historical evidence:

- Artifact ID: `15548571115`
- Outer SHA-256: `c2732a3841006776bfe622f9398b84c61eedf3b7bbd0b4acb68bad869333b4e0`
- Source commit: `f076c7f2234776aa465051b25cff41e8eda90619`

The artifact verified package control metadata for backend r22, LuCI r26 and meta r3. The backend ELF was inspected as ELF32 little-endian MIPS, MIPS/o32 soft-float, static; build variables were recorded as `GOOS=linux`, `GOARCH=mipsle`, `GOMIPS=softfloat`, `CGO_ENABLED=0`. The SDK used the X-WRT 26.10 `ramips-mt7620` profile, musl and APK 3.0.5-r4 packager. These results do not certify the corrected r27 package.

**Outstanding for r27:** a fresh focused MIR3 build, successful PR source validation including the expanded theme test, fresh artifact checksum/payload audit, fresh package metadata/ELF inspection, and signing of the exact resulting package files. Do not reuse r26 signed-test APKs or its hashes. The public CI package artifacts are unsigned.

## Package expectations

Expected control metadata for the current build should be checked directly from the resulting APKs rather than assumed:

- Backend r22: architecture `mipsel_24kc`; depends on libc, OpenNDS (minimum `11.2.0-r1`), curl, ca-bundle and nftables-json.
- LuCI r27: architecture `mipsel_24kc`; depends on the OpenLink backend at least r22 and the LuCI, JSON, UCI, rpcd and ucode modules it uses.
- Meta r3: architecture-independent `noarch`; provides a convenience dependency install for backend, LuCI, OpenNDS and curl.

## MIR3 compatibility evidence — last reported inventory

The Xiaomi Mi Router 3 inventory previously supplied reported X-WRT/OpenWrt `r0-d4ebb18`, kernel `6.18.55`, target `ramips/mt7620`, package ABI `mipsel_24kc`, APK 3.0.5-r4 OpenSSL and OpenNDS 11.2.0-r1. The candidate SDK used the corresponding ramips/mt7620 X-WRT 26.10 SDK and matching APK 3.0.5-r4 packager source/patch set.

That is strong toolchain/metadata compatibility evidence, not certification of the router's current package DB, dependencies, free space, trusted signatures, install scripts or runtime behavior. Repeat the full read-only router inventory immediately before any future maintenance decision.

## Package lifecycle effects

Source review shows that the backend's post-install hook restarts the voucher service only if the backend process is already running. The LuCI post-install hook removes a superseded helper, reloads rpcd and clears the LuCI route cache. The meta-package has no application-specific service action. These effects can interrupt management/portal activity and must be planned; they have not been run on the MIR3.

Backend r22 includes a sysupgrade keep rule for `/data` and `/etc/openlink/credential.key`. This does not retroactively add those paths to the older November 30 backup. The credential-key archive membership still needs a read-only check; if absent, it needs a separate private, off-device backup.

## Security and product limitations

- The administrator interface is served over HTTP on port 7891 unless a trusted HTTPS termination layer is configured. Cookie attributes do not encrypt HTTP transport.
- Payment details are manual/informational; no live bKash/Rocket/Nagad merchant API or signed callback verification is implemented.
- Trial identity is browser-profile based, not hardware-secure.
- Quota exhaustion does not yet guarantee immediate OpenNDS deauthentication or instant captive-portal re-prompt.
- Go vulnerability scanning, where passed, only checks known Go vulnerabilities in scanned dependencies/reachable code; it is not a penetration test.

## Runtime acceptance remains open

Free Trial and Provider Pass save latency and sustained CPU use; Trial expiry/re-prompt; firewall rule duplication/idempotency; voucher CRUD, expiry and device binding; quota persistence/accounting/exhaustion; dashboard client count against OpenNDS; guest Wi-Fi, DHCP/DNS, LAN isolation, WAN and IPv6; reboot/service recovery; mobile theme behavior; and MIR3 CPU/RAM/flash/concurrency all remain to be verified on the router.

**No package has been installed. No feed refresh, service restart, UCI/network/firewall change or firmware upgrade is authorized. Keep PR #1 draft/open/unmerged and leave `main` untouched.**
