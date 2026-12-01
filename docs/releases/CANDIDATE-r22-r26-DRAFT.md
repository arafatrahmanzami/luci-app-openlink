# OpenLink Captive Portal — candidate backend r22 / LuCI r26

> Release-candidate notes only. These packages have not been published as a stable release. The r22/r26/r3 package builds are still in progress and must be signed by the target firmware's trusted key before installation.

## Package revisions

| Package | Current candidate version |
|---|---|
| Go backend and portal assets | openlink-portal 1.0-r22 |
| LuCI management application | luci-app-openlink 1.0-r26 |
| Convenience meta-package | luci-app-openlink-captive-portal 1.0-r3 |

The live MIR3 remains on backend r19 and LuCI r23. The previous r21/r25 signed candidates are superseded and must not be used for the next upgrade because they do not include the newer security, theme and backup fixes.

## Changes since r21/r25

- Backend logging now creates and hardens /tmp/voucher.log to mode 0600, including an existing file with a broader mode.
- Backend package installs a sysupgrade keep.d rule for /data and /etc/openlink/credential.key, so future firmware configuration backups include OpenLink runtime data and the key required to decrypt administrator credentials.
- LuCI and backend-start validation now both accept the Bangla Business theme. Regression coverage checks all five supported themes and rejects invalid theme names.
- CI uses Go 1.27.4, runs go test, go vet, and govulncheck, and enables weekly Dependabot checks for Go modules and GitHub Actions.

## Retained user-facing features

Source parity review against main 55e34ff0f2193a8b8fb3c88b6217ae50243ce3ec found:
- All nine existing LuCI tabs remain.
- No existing settings option identifier was removed; eight Trial, Provider Pass and provider-information options were added.
- No registered backend route path was removed.
- Existing visual themes Default, Modern, Corporate and Music remain; Bangla Business is added.
- Voucher, Free Trial, Provider Pass, guest network/wireless/DHCP/firewall configuration, admin panel, local QR generation, help, dashboard and checked apply/confirm/rollback source paths remain.

Two retired MAC-based authentication endpoints, /auth and /binauth-check, deliberately return HTTP 410 Gone with Cache-Control: no-store; the supported OpenNDS FAS and /binauth-stage voucher flow remains. The old 31-byte music asset was a text placeholder, not a working MP3; the Music visual theme remains without invalid audio.

See the feature parity and security review at ../FEATURE-PARITY-AND-SECURITY-REVIEW.md for the detailed source comparison and explicit limitations.

## CI and package build status

- The prior r21/r25 candidate passed Go formatting, unit/regression tests, vet and source checks. The Go vulnerability scan explicitly reported No vulnerabilities found for that code head.
- The fresh focused X-WRT 26.10 ramips/mt7620 package build for r22/r26/r3 is in progress: https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/46678214858
- The refreshed X-WRT 26.10 18-target package matrix for r22/r26/r3 is queued: https://github.com/arafatrahmanzami/luci-app-openlink/actions/runs/46678214623
- The source workflow also includes the sysupgrade keep-path regression check. Latest source validation for the current docs head is pending.

The earlier 18-target r21/r25/r3 matrix completed 18/18; this historical result does not establish that the new r22/r26 packages have already completed their matrix. All public CI APKs are unsigned. Per-firmware signing and strict trust verification remain separate.

## Security limitations

- The administrator panel is still served over HTTP on port 7891 unless a trusted HTTPS termination layer is configured. Cookie flags do not encrypt the transport. Do not treat the admin session as transport-protected on an untrusted network.
- The Go vulnerability scan covers known Go vulnerabilities in reachable code, not unknown vulnerabilities or a full penetration test.
- Administrator password at-rest encryption uses AES-256-GCM with the key at /etc/openlink/credential.key; the credential key must be included in private recovery backups. The November 30 configuration backup predates the new package keep rule and requires an explicit archive-member check.
- MFS payment data remains informational/manual; there is no merchant API or signed callback verification.
- Trial device identity is browser-profile based, not hardware-secure.

## Router and release status

No package has been installed or downgraded on the MIR3. Candidate r22/r26 packages must be built, inspected, locally signed with the MIR3 firmware key, transferred, checksum-verified and strictly verified by the router. Then repeat the no-network APK solver simulation with the exact new files. Do not infer successful installation from build or simulation results.

Runtime validation remains open for Trial settings-save latency/CPU/expiry, duplicate firewall entries, voucher lifecycle, Trial/Provider Pass quota persistence and exhaustion, deauthentication/re-prompt behavior, dashboard count, portal mobile themes, guest isolation, reboot persistence and CPU/RAM. See issues #2–#5 and the MIR3 upgrade/recovery runbook at ../MIR3-UPGRADE-RECOVERY.md.

This document is a release-candidate record, not installation instructions or a stable release announcement.