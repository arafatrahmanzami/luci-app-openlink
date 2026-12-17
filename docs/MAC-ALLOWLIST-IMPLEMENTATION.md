# Optional persistent MAC allowlist

Date: 2026-12-11

## Design decision

OpenLink uses OpenNDS **pre-emptive clients** (`preemptivemac`) for this feature. It does not write to or enable OpenNDS `trustedmac`.

This is an opt-in convenience path for devices administered by the network owner. It is not a voucher, payment, subscriber identity, or proof-of-ownership mechanism. A matching device can receive network access without entering a voucher, but its traffic remains subject to OpenNDS monitoring and per-client session limits. Unlisted devices continue through the existing OpenLink captive portal and voucher flow.

The OpenNDS 11.2.0 documentation states that pre-emptive clients have their data usage monitored, their configured quotas and timeouts are applied, and the same local/remote FAS logging behavior as validated clients is used. It documents these per-entry parameters: `mac`, `sessiontimeout`, `uploadrate`, `downloadrate`, `uploadquota`, `downloadquota`, and optional `custom`; the semicolon is the parameter separator. Zero or omitted policy values inherit the OpenNDS global/default value. See:

- https://opennds.readthedocs.io/en/stable/config_clients.html
- https://opennds.readthedocs.io/en/stable/config.html
- https://opennds.readthedocs.io/en/stable/customize.html

By contrast, OpenNDS documents `trustedmac` as unconditional access with no usage accounting and no quota or timeout enforcement. That option is deliberately excluded from this implementation.

## Default and persistence

- The feature defaults to disabled when no allowlist state file exists.
- Saved policy and device records live in `/data/mac_allowlist.json`, written atomically with mode `0600`.
- Existing sysupgrade keep rules already preserve `/data`; no new top-level backup exception is needed.
- The first implementation caps the list at 32 devices to keep configuration and admin payloads bounded.
- Devices are added by explicit administrator entry; OpenLink does not scan the LAN or auto-discover client MAC addresses.
- Device names are 1–64 bytes and reject control characters.
- MAC addresses must be six-byte unicast, non-zero addresses. Locally administered/private MACs are accepted because phones and tablets commonly use per-network randomized addresses.
- Duplicate addresses are rejected after normalization.
- Session timeout is in minutes (0 = OpenNDS global/default); rates are in kbit/s (0 = global/default); upload/download quotas are in kB per OpenNDS session (0 = global/default).
- MAC addresses are not strong identity. Randomized addresses can change and MACs can be spoofed; this allowlist must not replace voucher device binding or other security controls.

## Save versus Apply

The administrator UI saves desired policy to the private OpenLink state file first. Saving does not touch OpenNDS configuration or restart the hotspot.

A separate explicit **Apply changes and restart OpenNDS** operation:

1. Rejects any pending, unrelated UCI changes in the OpenNDS configuration package rather than committing another administrator's staged work.
2. Requires exactly one OpenNDS main configuration section.
3. Refuses to add entries when `allow_preemptive_authentication=0`.
4. Respects `enabled` and OpenNDS 11.2 `auto_run`; if the daemon is disabled or configured dormant, the setting is saved but the service is not started.
5. Removes only the exact `preemptivemac` values previously recorded as OpenLink-owned, and adds the new canonical OpenLink entries.
6. Preserves unrelated manually configured `preemptivemac` entries. If a manually managed entry has the same MAC as an OpenLink device, Apply refuses the conflict instead of deciding which policy should win.
7. Commits and reads back the UCI configuration before reporting success. If read-back verification fails, it attempts to restore the previous OpenLink-owned list and reports an error.
8. Restarts OpenNDS only when its configuration indicates that it is enabled and not dormant. An unchanged list produces no UCI writes and no restart.
9. Persists a retry marker and the exact MAC addresses requiring session reset before requesting the restart. If restart fails or OpenNDS is dormant, Apply remains pending and can be retried later without losing the deauthentication work.
10. After a successful restart, requests deauthentication for MAC addresses whose OpenLink allowlist entry was added, removed or changed, so a connected device must re-enter under the updated policy. A device that is not currently connected may naturally have no session to disconnect. The pending marker is cleared only after the restart and deauthentication requests have been attempted.

OpenNDS configuration changes require a daemon restart. The UI warns that the restart can briefly interrupt guest sessions and requires a separate confirmation before Apply. OpenNDS's existing BinAuth/session-recovery behavior remains in place; no new polling daemon or background accounting process is introduced.

## Accounting boundaries

A pre-emptively authenticated device is **not a voucher redemption**. Its session is not linked to a voucher code and must not create a paid voucher, a payment order or voucher revenue. OpenNDS enforces the pre-emptive client's own session timeout, directional rate settings and upload/download quotas. These native per-session quota values are separate from OpenLink's existing cumulative voucher quota ledger.

The Live Sessions page marks a session as allowlisted only when its MAC appears in OpenLink's last successfully applied ownership metadata and no restart is pending. It does not infer a voucher or show a redeemable code for that session. OpenLink logs allowlist save/apply outcomes without writing voucher records.

## Validation and tests

The Go regression tests cover:

- MAC normalization, randomized/private unicast acceptance, and rejection of invalid, multicast, zero, duplicate and over-limit addresses.
- Policy field bounds and conversion to the documented OpenNDS pre-emptive entry syntax.
- Safe handling of OpenNDS configuration, manual entries, duplicate list entries, conflicting manual MACs, disabled pre-emptive authentication, ambiguous main sections and dormant `auto_run`.
- Strict validation of persisted OpenLink-owned UCI metadata before it can be passed to UCI commands.
- Private file permissions, exclusion of internal UCI ownership metadata from the admin API and session labeling based only on applied entries.

The static admin UI test checks both allowlist routes and the separate Apply control. CI still needs to pass on the final branch head. A successful source test run does not prove that the exact X-WRT APK package is compatible with the live MIR3 image.

## Deployment boundary

This change is confined to `release-candidate/mipsle-20261129` and PR #1. It does not modify `main`, the router, Wi-Fi settings, firewall rules, or the live OpenNDS configuration.

Before any router deployment, build and inspect the current X-WRT 26.10 MIPSLE APKs, verify package signatures/trust and dependency solving, prepare and test rollback, and conduct a controlled MIR3 acceptance test. Test at least: ordinary voucher login remains unchanged; an allowlisted device receives pre-emptive access with the expected OpenNDS limits; a non-listed device still sees the voucher portal; removing/disabling an entry ends its active session and restores voucher flow; and a service restart does not damage voucher binding or usage settlement.
