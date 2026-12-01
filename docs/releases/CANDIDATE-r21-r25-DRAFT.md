> **Superseded:** This document describes the previous r21/r25/r3 candidate. It is retained as historical context only. Do not install or re-sign the r21/r25 candidate from this note. The active candidate is backend r22 / LuCI r26 / meta r3; see the current r22/r26 notes at CANDIDATE-r22-r26-DRAFT.md.

# OpenLink Captive Portal — candidate backend r21 / LuCI r25

<sup>Release-candidate notes only. The experimental APKs are available as a GitHub Actions artifact, but are unsigned and not approved for installation on the previously reported r33269 firmware. This is not a published GitHub Release.</sup>

## Package revisions

| Package | Candidate version |
|---|---|
| Go backend and portal assets | `openlink-portal 1.0-r21` |
| LuCI management application | `luci-app-openlink 1.0-r25` |
| Convenience meta-package | `luci-app-openlink-captive-portal 1.0-r3` |

The convenience meta-package is r3 and now preserves its intended architecture-independent `all` setting after the package framework is loaded. The LuCI package now requires backend r21.

## Source/CI verification

The candidate has passed:
- Go formatting.
- Backend unit and regression tests.
- `go vet`.
- Shell script syntax validation.
- Tracked JSON validation.
- Linux MIPSLE soft-float Go backend cross-compilation.
- CI artifact upload.

An earlier experimental X-WRT 26.10 artifact exists for superseded backend r20 / LuCI r24 revisions; it does not contain the current r21 / r25 / r3 package set. GitHub Actions is rebuilding the exact current revisions with APK tools 3.0.5-r4 and will then attempt metadata inspection and extraction with a separately rebuilt APK 3.0.2-r5 reader from the reported X-WRT source commit `89f57d48f945579fd45566240113be04f9431467` and its eight target-specific patches. The current candidate artifact is not yet available. Even a passing parser test will not replace a signed package, exact repository/dependency verification, or router runtime testing.

## Highlights

### Combined Trial and Provider Pass data allowances

- Free Trial has an optional total data allowance in decimal MB; 0 means unlimited.
- Provider Contact Pass has an optional total data allowance in decimal MB for each successful renewal period; 0 means unlimited.
- Upload and download share one nftables quota counter per claim/renewal, rather than separate upload-only and download-only caps.
- Enforcement uses the existing OpenLink nftables quota table/map/set and does not add a traffic-accounting polling daemon.
- The quota is installed for the verified OpenNDS client IP before requesting authorization.
- The kernel counter is persisted on OpenNDS deauthentication, then its client mapping and quota object are removed.
- Active identity quota sessions are reconciled on backend startup. If an active counter is missing or mismatched and its usage cannot be reconstructed, the implementation fails closed by exhausting the persisted allowance rather than silently granting a fresh one.
- Provider Pass renewals use a distinct quota object for each new renewal period; a previous active limited session must finish cleanup before its next renewal is authorized.

**Exhaustion behavior:** nftables drops subsequent client traffic when the quota is reached. This does not itself send an immediate `ndsctl deauth` event to OpenNDS. The OpenNDS session can remain authenticated until its normal deauthentication or timeout event; an instant captive-portal re-prompt is therefore not guaranteed. Router testing must verify the actual behavior with OpenNDS 11.2.0.

### Provider Contact Pass renewal intervals

- Preserves legacy once, daily, monthly and yearly policies.
- Adds configurable rolling intervals from 1 to 10,000 minutes, hours, days, weeks, months or years.
- Custom intervals are anchored at the previous successful claim.
- Month/year arithmetic clamps month-end dates safely (for example, a January 31 claim advances to the last valid date of the target month).
- Backend tests cover interval boundaries and invalid settings.

### Bangla Business / Service Center theme

- Adds a fifth selectable customer-portal theme.
- Editable business name, tagline, address, opening hours, and one-service-per-line list.
- Business fields and service lines are HTML-escaped; service-list rendering is bounded.
- Reuses existing OpenNDS FAS voucher, Free Trial and Provider Pass flows.
- Browser/mobile visual validation on the reference router remains pending.

### Voucher database file permissions and package metadata

- Voucher database writes now force mode `0600`, even when an existing file was previously more permissive.
- A regression test exercises `saveVouchersLocked` against an existing `0644` file and asserts the resulting mode is `0600`.
- The package Makefiles now populate license, URL and maintainer metadata; the convenience meta-package applies `PKGARCH:=all` after `package.mk` so the framework does not overwrite it.
- The generated APK metadata and architecture still require direct inspection in the rebuilt artifact.

### OpenNDS command timeout

Trial and Provider Pass `ndsctl` subprocess calls now use a three-second execution deadline, preventing a single stuck command from hanging a portal request indefinitely. This does not by itself resolve the reported LuCI Free Trial settings-save delay or sustained CPU usage.

## Important limitations / release blockers

- The reported Free Trial LuCI save delay, prolonged CPU use, unexpected session-expiry and re-prompt behavior remain under investigation ([issue #2](https://github.com/arafatrahmanzami/luci-app-openlink/issues/2)).
- Duplicate OpenLink firewall entries remain under investigation ([issue #3](https://github.com/arafatrahmanzami/luci-app-openlink/issues/3)).
- Candidate r25 changes the admin `live_users` statistic to query OpenNDS `ndsctl json` per authenticated dashboard request and count `Authenticated` clients only. It includes voucher, Trial and Provider Pass sessions; errors render as unavailable, with no polling daemon. CI/MIR3 verification is pending; see [issue #5](https://github.com/arafatrahmanzami/luci-app-openlink/issues/5).
- Automatic MFS payment creation, trusted server-side payment verification and voucher issuance after a verified callback are not implemented. Current provider payment details remain manual display only. Official merchant/aggregator API access and sandbox credentials are prerequisites; see [issue #4](https://github.com/arafatrahmanzami/luci-app-openlink/issues/4).
- Music theme has no bundled licensed audio asset.
- Browser identity is a browser-profile identifier, not a hardware ID or tamper-proof device identity.
- Only MIPSLE soft-float has a backend smoke cross-build. Additional targets are not certified.

## Package and router validation still required

1. Build all three packages through the exact matching X-WRT SDK/build tree and Go host toolchain.
2. Inspect package metadata, target architecture, APK/IPK format, dependencies, scripts, file contents and permissions.
3. Generate SHA-256 checksums for the installable packages and preserve build logs/metadata.
4. Fresh-install and upgrade on a recoverable Xiaomi Mi Router 3 test router.
5. Verify existing vouchers, claims, credentials, FAS key, UCI settings and service state survive upgrade.
6. Verify Trial and Provider Pass quota enforcement in both directions using controlled traffic and real nftables counters.
7. Verify deauthentication persistence, counter cleanup, backend restart recovery, router reboot and the fail-closed missing-counter path.
8. Verify quota exhaustion behavior and record whether/when OpenNDS deauthenticates and re-prompts the client.
9. Verify custom renewal intervals on the router, including minute/hour intervals and month/year boundary cases.
10. Verify Bangla Business theme layout, Bengali text, all existing access forms and mobile captive-assistant/browser behavior.
11. Measure Free Trial save latency/CPU and identify the duplicate firewall object using sanitized router evidence.

## Publication status

This draft is not a stable release tag and does not certify a downloadable router package. Publish only after the matching SDK package build and router acceptance gates pass. Do not attach the Go CI smoke executable as if it were an APK/IPK package.
