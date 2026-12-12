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

### Current source validation — passed

- [Source-validation run #597](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/46925541776)
- Validated branch head at run time: `d0f521f033a1e74d6bf073c1e1faf98b55ba571e`
- All source-validation steps completed successfully: Go formatting, Go unit/regression tests, `go vet`, govulncheck, shell syntax, BinAuth reason matching, the three-boundary Bangla Business theme allowlist test, sysupgrade keep-path test, Lua 5.1 syntax, LuCI UCI transaction tests, tracked JSON validation and MIPSLE smoke compilation.
- Govulncheck output: `No vulnerabilities found.`
- The smoke artifact is not an installable APK.

### Current focused MIR3 package build — passed

- [Focused X-WRT 26.10 MIR3 package run #137](https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/46924499551)
- Source/package build commit: `0092d012105647c3d09f0994111dce18da5c34cf`
- Artifact: `openlink-xwrt-26.10-ramips-mt7620-apk-packages-experimental`
- Artifact ID: `15632145336`
- GitHub artifact SHA-256: `009c2e891c7c4eb69aa918cc0992d7b278f72989ef41f5c16cb786c8feb9658f`
- Downloaded ZIP SHA-256 independently matched GitHub exactly.
- Inner tar.gz SHA-256: `ff83f006ceeedaad5a659aca665090d5ce4e01ddb8bc27299d94627ab28f3073`
- The inner `SHA256SUMS` manifest verified every metadata, payload manifest, file-mode inventory and all three APK archives.

### Exact current APK hashes

| Package | Architecture | SHA-256 |
|---|---|---|
| `openlink-portal 1.0-r22` | `mipsel_24kc` | `852920a70f36ec3a04d0242ae46aca237667c4940db5f22a053558d0345dc51a` |
| `luci-app-openlink 1.0-r27` | `mipsel_24kc` | `5177d7bdd29590240c83571492958722cbb20acc4fd37b626b39b1b426205529` |
| `luci-app-openlink-captive-portal 1.0-r3` | `noarch` | `a1d8a0c0595df5b281333aae9d8c0e4ef2f28552257e2e56005e327f15ae2ed2` |

Control metadata shows:
- Backend r22 depends on `ca-bundle`, `curl`, `libc`, `nftables-json` and `opennds >=11.2.0-r1`; recorded installed-size field `8733881`.
- LuCI r27 depends on `jshn`, `jsonfilter`, `libc`, `luci-base`, `luci-compat`, `openlink-portal >=1.0-r22`, `rpcd-mod-file`, `rpcd-mod-ucode`, `uci`, `ucode-mod-fs`, `ucode-mod-ubus`, `ucode-mod-uci`; recorded installed-size field `264082`.
- Meta r3 depends on `curl`, `libc`, `luci-app-openlink`, `openlink-portal` and `opennds`; recorded installed-size field `1`.

The LuCI r27 package payload manifest includes the controller file with SHA-256 `d9c8a189b4afb86798ce6e5b0441e00d149c2f897e3bb7619fcb8b522a42536a`. This is the corrected checked-Apply controller. Its file-mode inventory also confirms LuCI helper scripts are executable and source/config files have the expected non-executable modes.

The backend payload includes `/opt/voucher/voucher_server` (8,230,229 bytes), all five themes, the current admin web assets, init script, BinAuth setup and `/lib/upgrade/keep.d/openlink`. Its embedded binary payload hash is unchanged from the r22 run-15 artifact. The run-137 build log records the exact Go compile environment: `GOOS=linux`, `GOARCH=mipsle`, `GOMIPS=softfloat`, `CGO_ENABLED=0`, Go 1.27.4. The prior run-15 extraction of the identical backend binary reported ELF32 little-endian MIPS/MIPS32, statically linked. The package builder’s X-WRT SDK target is `ramips/mt7620`, `mipsel_24kc`, musl.

The run-137 bundle says package signing was disabled in public CI. The builder used `--allow-untrusted` only for local extraction/inspection; this is **not** a signature or trust verification. The packages are not approved for router installation until locally signed and verified using the actual MIR3 trust store.

### Package-source provenance

The package build used source commit `0092d012105647c3d09f0994111dce18da5c34cf`. Comparing this commit to the current PR head `d0f521f033a1e74d6bf073c1e1faf98b55ba571e` shows six later commits that modify only `.github/workflows/backend-tests.yml` and documentation. No backend, LuCI or meta-package source files changed after the package build commit. Thus, the built package sources match the package sources currently on the PR branch.

The current run-137 bundle supersedes the previous r22/r26/r3 package set. The earlier r26 package must not be installed.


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
