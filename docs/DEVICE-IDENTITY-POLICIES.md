# OpenLink device identity policies

This document defines the selectable identity policies used by voucher redemption, Free Trial and Provider Pass.

## Available policies

| Policy | Primary identity | Browser storage cleared | MAC changes |
|---|---|---|---|
| Browser only | SHA-256 of the random browser-profile identifier | A new identity is presented | Same browser profile keeps its identity |
| MAC only | SHA-256 of the unicast MAC resolved by OpenNDS | Same MAC retains its identity | A changed MAC is a new identity unless an existing saved alias can be reused |
| Hybrid | One logical identity linked to browser and OpenNDS MAC aliases | The saved MAC can recover the logical identity | The browser identifier can recover the logical identity |

The CBI setting is **General Settings → Device Identity Policy**. The shipped default is **Browser only**, preserving the pre-existing behavior for upgrades and existing installations. Selecting another mode is an explicit operator decision.

## Hybrid resolution

Hybrid mode does not concatenate the two identifiers. It keeps the existing logical device hash and links the independently observed identifiers to it.

1. OpenNDS resolves the active client and supplies the client MAC to the backend. The FAS session remains IP-bound and the backend resolves the RHID locally.
2. The browser identifier, when available, is validated and hashed. The MAC is canonicalized and checked as a six-byte unicast address.
3. OpenLink looks for either identifier in the existing voucher, Free Trial and Provider Pass records. If either alias identifies one existing logical record, that record's existing device hash is reused.
4. A successful voucher redemption or access claim stores the current OpenNDS-observed MAC alongside the logical device hash. For an older access claim created without a MAC, the first Hybrid request with the matching browser identifier backfills the MAC.
5. If the browser alias and MAC alias point to different stored records, or one MAC maps to multiple existing hashes, OpenLink rejects the automatic association. It does not silently merge those records.
6. When both aliases are unavailable, Hybrid mode rejects the request. When only one is available, it can use that one.

The same resolver is used for voucher redemption, Free Trial and Provider Pass so their quotas and one-time claim policies use a shared logical identity.

## Limits and privacy/security caveats

- A MAC address is not a permanent hardware identity or proof of a physical device. Private/randomized MAC behavior can change it, and a MAC can be spoofed.
- A browser identifier identifies a browser profile, not a physical device. It can be cleared, reset or copied to another browser profile.
- Hybrid mode improves continuity when one identifier changes; it does not make either identifier unforgeable. Voucher credentials and OpenNDS authorization remain the access-control boundary.
- A copied browser token or spoofed MAC can still cause identity conflicts. Conflicting aliases are rejected rather than automatically combined.
- Device hashes are stored instead of the raw browser token. The OpenNDS-observed MAC remains available in the existing device/voucher metadata so the operator can identify the network client.

## Upgrade and migration behavior

- Existing installations that do not yet have `device_identity_mode` are interpreted as Browser only. The default UCI configuration also sets Browser only.
- Existing voucher bindings already retain the OpenNDS-reported MAC; Hybrid mode can use that alias to recover the previous browser-derived voucher hash after browser storage is cleared.
- Older Free Trial and Provider Pass records made without a data quota may contain only the browser-derived hash and no MAC. When the old browser identifier is still present, the first Hybrid request attaches the current OpenNDS MAC to that existing claim before returning the duplicate-claim result.
- If a legacy browser-only Free Trial or Provider Pass claim has no MAC and its browser storage was already cleared before any Hybrid backfill, there is no reliable evidence to associate that old record with a current MAC. OpenLink will not guess or silently merge it. The old identity cannot be reconstructed from data that was never stored.
- Switching modes can change which identity aliases are considered. For a controlled migration, keep Browser only until the updated package is installed, then select Hybrid while the existing browser profiles are still available. Test with non-production vouchers before relying on the new policy.
- The setting is an OpenLink UCI policy setting. It does not require restarting OpenNDS, changing the firewall, restarting the guest network or starting another daemon.

## Validation

Source tests cover the three policies, recovery after browser-storage loss, recovery after MAC changes, single-signal fallback, conflicting aliases, multiple stored MAC aliases and backfilling MACs into legacy browser-only access claims. CI and MIR3 acceptance must pass before treating this source change as release-ready.

## Additional identity signals: feasibility and privacy boundary

The captive portal must not attempt to collect identifiers that the browser or OpenNDS cannot legitimately provide. The following signals were assessed separately from the three selectable policies above.

| Signal | Can the router portal obtain it? | What it actually proves | OpenLink decision |
|---|---|---|---|
| IMEI / MEID / cellular device serial | No, not from a browser captive portal. Modern Android restricts non-resettable identifiers such as IMEI and serial number to privileged/system-level access. | A carrier/device identifier, if obtained by an appropriately privileged native application; not available to this web portal. | Not collected; no root, privileged-app or permission bypass. |
| Bluetooth hardware MAC | No. The Wi-Fi router does not receive Bluetooth radio addresses. Web Bluetooth is a permission-gated BLE interaction API, not an API for reading a phone's Bluetooth MAC. It also requires a secure context and explicit user interaction, and browser support is not universal. | At most, permission to interact with a selected BLE peripheral; not a reliable phone hardware identity. | Not collected; do not prompt users to pair a Bluetooth device for hotspot access. |
| Google / Gmail account | Through the explicit Google OpenID Connect flow on the hosted HTTPS identity broker, with registered OAuth client and callback. | A Google account, not a physical device. The verified OIDC `sub` is used as the stable account key; email is not requested. | Implemented as an optional, default-off provider factor under Risk-based Hybrid. Each enabled factor is required before access; verified account subjects are bound to the logical device and conflicting bindings require administrator review. |
| Facebook account | Through the explicit Meta/Facebook Login flow on the hosted HTTPS identity broker, with registered app and callback. | A Meta account, not a physical device. Only the verified account subject is retained as a keyed digest. | Implemented as an optional, default-off provider factor under Risk-based Hybrid. Each enabled factor is required before access; conflicting account/device bindings require administrator review. |
| Phone number / SMS OTP | Through the hosted broker's Twilio Verify adapter after the guest voluntarily submits an international-format number and code. | Temporary control of a phone number at verification time, not ownership of a physical device. Numbers can be shared or reassigned. | Implemented as an optional, default-off required factor under Risk-based Hybrid. The phone number is held only during a bounded in-memory broker flow; only a keyed subject digest is returned to the router. |
| DHCP fingerprint (for example, DHCP Option 55) | Visible to dnsmasq when its optional event hook is explicitly enabled and the relevant lease data is present. | A rough client implementation / OS-family clue. It can overlap, change or be spoofed; it is not a unique device ID. | Implemented as a default-off, guest-consented weak review signal. Raw values stay in a capped ten-minute RAM-only buffer until consent; only a keyed digest is then retained for up to seven days. It never authenticates or decides access. |
| Browser fingerprint (Canvas, WebGL, AudioContext, fonts, screen and similar attributes) | The portal can sample a small set of coarse browser characteristics only after an explicit guest action. | A probabilistic environment signal, not an authenticated or immutable device identity. | Implemented as a default-off, consent-based weak review signal limited to browser family, OS family, language bucket, screen class and CPU class. No Canvas, WebGL, AudioContext, fonts, exact screen dimensions or covert fingerprinting. Only a keyed digest is stored for up to seven days. |
| OpenNDS-observed Wi-Fi MAC | Yes. OpenNDS resolves the active guest client and passes its network MAC to OpenLink. | A network-interface address on this SSID, not hardware attestation. It can be randomized or spoofed. | Supported by MAC-only and Hybrid policies, with the limitations described above. |

### Account sign-in is not device identity

Google and Facebook sign-in can help a service recognize a returning account across more than one device. They cannot prove that the same physical device is being used, and users can use different accounts. They never replace the selected Browser, MAC or Hybrid device policy.

OpenLink now implements separate, optional Google OIDC and Meta/Facebook Login factors through the hosted HTTPS broker. The broker verifies provider responses server-side (Google signature, issuer, audience, expiry, nonce and state; Meta token app/user identity and expiry). The router receives only a site-keyed subject digest. Email, contact lists, photos, social graphs and unrelated profile fields are not requested or retained. These factors are off by default and become required checks only when individually enabled under Risk-based Hybrid. They are not a device scan or hardware attestation.

### Privacy and legal safeguards

OpenLink's default remains Browser only, and the portal must not silently turn on extra identity collection. Before any account, phone or additional personal-data factor is enabled, the hotspot operator must establish and document the lawful purpose, data fields, necessity, proportionality, retention period, recipients/transfers, security controls and a practical way to withdraw consent or request deletion. A user must be told what is collected and why.

The official Bangladesh Personal Data Protection Act, 2026 states in section 5(2) that consent must be voluntary, specific, clear and revocable, and that the data subject must be informed about purpose, retention period, transfers and withdrawal. Section 9 requires a parent or legal guardian's consent for processing a child's personal data and requires the child's rights and interests to be protected. This repository note is an engineering safeguard, not a legal opinion; an operator should obtain qualified local legal review before enabling optional account or phone identity features.

### Implementation boundary

The base device resolver still uses only the selected Browser profile token and/or OpenNDS-observed guest MAC. Risk-based Hybrid keeps that same conflict-safe resolver; it adds separate provider proofs and optional weak signals without pretending they are hardware identifiers:

1. Browser profile token (Browser-only baseline).
2. OpenNDS-observed guest MAC (MAC-only alternative).
3. Browser + MAC aliases linked by the Hybrid resolver.
4. Optional, individually enabled SMS, Google and Facebook proofs, each required before voucher, Free Trial and Provider Pass access.
5. Optional, explicitly guest-consented DHCP and coarse browser-environment digests for manual risk review only.

IMEI, MEID, Bluetooth MAC and other restricted hardware identifiers remain out of scope. Provider account/phone proofs do not replace device identity. Weak DHCP/browser signals never authenticate, grant, deny or merge. All added factor flags remain default-off.


## Administrator review queue

Identity resolution failures after a trusted OpenNDS FAS session has been resolved (missing/invalid required signal, multiple matching saved aliases, or conflicting browser/MAC aliases) are placed in a bounded local queue at `/data/device_identity_reviews.json`. The authenticated admin UI exposes **Device identity review**, a pending-count badge and an alert popup. While the authenticated admin panel is open and visible, the browser checks the bounded queue every 30 seconds; a newly pending item opens the popup without adding a router-side daemon. The panel lets the operator record a manual inspection note or dismiss the item.

The queue stores the selected policy, factor-presence flag, failure category, OpenNDS-observed MAC/IP and timestamps. It does not store raw browser IDs, OTPs, phone numbers, OAuth tokens or browser-fingerprint attributes. Duplicate failures are coalesced for 15 minutes. Pending work is retained; resolved history is bounded. Inspection is not an automatic merge, approval or access grant. Linking identities later must be a separate explicit audited action with independent verification and conflict checks.


## Risk-based Hybrid mode — implemented source behavior

The LuCI selector offers `risk_hybrid`, which retains the conflict-safe Browser + OpenNDS MAC resolver as its device-linking baseline. The additional factors are now implemented as separate, default-off controls. They are not silently enabled by selecting Risk-based Hybrid.

### Verified account and phone factors

When the hotspot operator enables one or more provider factors, each enabled factor is required before voucher redemption, Free Trial or Provider Pass authorization:

- **SMS OTP:** Twilio Verify sends and checks a one-time code. The guest enters an international-format phone number. The broker holds the number only in a bounded, ten-minute in-memory flow; the router receives a site-keyed subject digest, not the phone number. Rate limits and a five-attempt code limit apply.
- **Google account:** Google OpenID Connect requests only the `openid` scope. The hosted broker exchanges the authorization code and validates the ID-token signature, issuer, audience, expiry, nonce and state. It uses the verified `sub` claim, not email.
- **Facebook account:** Meta/Facebook Login requests only `public_profile`. The broker validates the access token against the app, checks its expiry and user ID, and confirms that the Graph API subject matches. It does not request email, friends, pages or unrelated profile data.

The router ties each flow to the current opaque OpenNDS FAS session, client IP and OpenNDS-observed MAC. A proof expires with that session flow, cannot be transferred to another client, and is consumed after successful authorization. Verified Google/Facebook subjects are represented by site-keyed HMAC digests. Their local bindings are stored in `/data/device_identity_bindings.json` with mode `0600` and a bounded expiry. A verified account already bound to another logical device is rejected and sent to manual identity review; OpenLink does not auto-merge devices or transfer the account binding.

The hosted broker requires operator-managed provider credentials and callback registration. It reads them only from its protected deployment environment:

- Twilio Verify: API Key SID, API Key secret and Verify Service SID.
- Google: OAuth web client ID and secret; callback `https://<broker-host>/identity/google/callback`.
- Meta: app ID and app secret; callback `https://<broker-host>/identity/facebook/callback`.

The broker must be publicly reachable over HTTPS for provider callbacks. Before a preauthenticated guest can use Google or Meta Login, the router must also allow TCP/443 to the provider login assets and broker callback hostname through an OpenNDS FQDN walled garden. OpenNDS 11.2 documents the walledgarden_fqdn_list and walledgarden_port_list settings and requires dnsmasq-full with nftset support for autonomous FQDN handling. The helper /usr/libexec/openlink-identity-walledgarden enable|disable|status adds only missing list entries, records its additions in /etc/openlink/identity-walledgarden.added, and removes only those recorded additions on disable. It refuses to enable if dnsmasq lacks nftset, the broker origin is invalid, or the OpenNDS section is unavailable. The Go backend independently checks the live dnsmasq feature output and required FQDNs/ports whenever Google/Facebook sign-in starts, so setting a UI flag cannot silently launch a blocked OAuth attempt. No provider secret belongs on the router, in the repository, in CI artifacts or in chat. The features remain off until the authorized operator configures and tests the broker and, for OAuth, the walled garden.

### Weak device-environment signals

- **DHCP fingerprint:** The optional dnsmasq hook captures bounded vendor-class, user-class and requested-option data on lease add/renew events into a capped RAM-only pending buffer (maximum 128 clients, maximum ten minutes). It writes no raw DHCP values or digest to disk before the guest explicitly consents in the portal. After consent, the router stores only a keyed digest with a seven-day expiry; without consent, the RAM-only observation expires and is discarded. The helper `/usr/libexec/openlink-dhcp-fingerprint-hook enable|disable|status` explicitly installs or removes the hook. On enable it saves the existing `dhcp.@dnsmasq[0].dhcpscript`, chains that executable first, and refuses to overwrite unexpected or changed hook state. Package installation does not change DHCP configuration.
- **Browser fingerprint signal:** A guest must actively tick the consent box. OpenLink collects only coarse browser family, OS family, language bucket, screen class and CPU class. It does not inspect Canvas, WebGL, AudioContext, fonts or exact screen dimensions. The router stores only a purpose-separated keyed digest with a seven-day expiry.

DHCP and browser signals are weak, spoofable risk evidence only. They never authenticate a guest, grant access, deny access or merge logical devices. A changed recent signal can create an administrator review item. Guests may skip collection; consent is not preselected. The portal's collapsed Privacy choices panel keeps a withdrawal control visible even when optional factors are later disabled or the identity mode changes. Withdrawal clears the per-device consent, pending RAM-only observations and saved weak-signal digests for that device.

### Defaults, privacy and operator review

All five factor flags remain default-off in UCI. The required provider-factor set is exactly the subset enabled by the operator while `device_identity_mode=risk_hybrid`. If an enabled provider factor is not configured or unavailable, authorization fails closed instead of silently skipping it. SMS proves temporary control of a phone number; Google/Facebook prove account control; none proves immutable physical-device identity.

The authenticated administrator review queue remains the escalation path for missing proofs, conflicting saved account/device bindings and changed weak signals. It records the category and OpenNDS session context, never raw OTPs, phone numbers, OAuth tokens, account subjects or fingerprint values. Inspection never automatically merges identities or grants access.

Account and phone verification are personal-data processing. Before enabling these factors, the hotspot operator must provide a clear, voluntary notice, limit the purpose and retention, and obtain any consent legally required for the person using the hotspot. Obtain parent/guardian consent where law requires it for a child. The deployment operator must configure provider credentials and test their sandbox/callback registrations before enabling the factors in production.


## Candidate implementation checkpoint — December 13, 2026

The release-candidate source now contains working integration code for the following opt-in factors:

- Twilio Verify SMS one-time-code delivery and verification through the hosted HTTPS broker.
- Google OpenID Connect account verification through the hosted HTTPS broker.
- Meta/Facebook Login account verification through the hosted HTTPS broker.
- A reversible, explicit dnsmasq DHCP fingerprint hook that chains the previously configured script and stores only a keyed, short-lived digest.
- A guest-consented, coarse browser-environment signal that stores only a keyed, short-lived digest.

The selected SMS/Google/Facebook flags are required checks when enabled. The verified proofs are ephemeral, bound to the current OpenNDS FAS handle, guest IP and OpenNDS-observed MAC, and consumed after successful authorization. Google/Facebook account bindings are stored as site-keyed digests and cannot be silently transferred to a second device. Conflicts are sent to the administrator identity-review queue. If a mandatory provider factor remains enabled while the administrator changes away from Risk-based Hybrid, access stays blocked until the mode is restored or that factor is explicitly disabled; the system does not silently waive it. DHCP and browser signals are not authentication factors and never grant or deny access.

All additional factor flags remain off by default. SMS requires an authorized Twilio Verify service and API key on the hosted broker. Google and Facebook require registered OAuth apps and exact broker callback URLs. These provider credentials must be provisioned by the authorized service operator on the hosted broker only; they are not stored on the MIR3, in UCI, in the repository or in CI. The live provider flows have not been exercised against merchant/production accounts.

The DHCP helper is installed but not activated by package installation. The operator must first review the current dnsmasq DHCP script, then explicitly enable it with `/usr/libexec/openlink-dhcp-fingerprint-hook enable`. Its original script path is retained in the sysupgrade keep list and can be restored with `disable`.

Candidate package revisions are backend openlink-portal 1.0-r78, LuCI luci-app-openlink 1.0-r78, and meta-package luci-app-openlink-captive-portal 1.0-r59. CI validation and experimental package creation are not installation approval. The most recently supplied MIR3 inventory reports kernel 6.18.55, while the previously used experimental X-WRT SDK was built against 6.18.64. Candidate packages must be rebuilt, signed with a key trusted by the router, inspected against the actual router package database/world file and compatibility state, and reviewed for storage/RAM headroom before any installation is considered.


## OAuth captive-network prerequisite

Google and Meta/Facebook redirects run in the unauthenticated guest's browser. The hosted broker's server-side ability to contact a provider does not make the browser's redirect reachable through OpenNDS. Therefore Google/Facebook factors are hard-gated until the current router reports dnsmasq nftset support and the OpenNDS walledgarden_fqdn_list/walledgarden_port_list contain the selected provider domains and broker hostname on TCP 443 (plus a non-standard broker HTTPS port where configured).

The operator helper is separate from package installation and does not run automatically. Review existing OpenNDS entries first, then use /usr/libexec/openlink-identity-walledgarden enable; use status to inspect the helper's own additions and disable to remove only the entries recorded by this helper. Existing walled-garden entries are not replaced. The backend repeats the feature and list checks when an OAuth flow starts and refuses to create the provider flow if readiness is missing. This avoids presenting Google/Facebook as working on a router whose dnsmasq lacks the required nftset capability. SMS OTP does not use this browser redirect path and is not subject to this FQDN gate.


## Package recipe rebuild checkpoint — December 13, 2026

The current experimental X-WRT package recipe targets are:

- `openlink-portal 1.0-r78`
- `luci-app-openlink 1.0-r78`, requiring `openlink-portal >=1.0-r78`
- `luci-app-openlink-captive-portal 1.0-r59`, requiring both r77 packages

The package-build workflow must validate this exact aligned set. An unsigned experimental bundle, even with successful source and SDK checks, is not authorization to install on the MIR3; router trust-key, installed package database/world, kernel dependency, rollback and memory/storage checks remain separate acceptance gates.


### Guest withdrawal and misconfigured required factors

The portal now keeps a collapsed Privacy choices panel available even when all optional factors are disabled. Its withdrawal action remains available after a mode change or administrator disablement: the backend first validates the current FAS session, then removes the device's optional DHCP consent, pending RAM-only DHCP observation, and saved browser/DHCP weak-signal digests before considering whether new collection is enabled. New weak-signal collection remains available only under Risk-based Hybrid and only after the separate guest consent checkbox is explicitly selected.

If an SMS, Google or Facebook factor remains enabled while the administrator changes the base identity mode away from Risk-based Hybrid, the required-factor set is not silently cleared. Access stays blocked until the administrator restores Risk-based Hybrid or explicitly disables the mandatory provider factor. The portal warns the guest that the configuration is blocked and the LuCI status field warns the operator.

The dnsmasq wrapper executes the previous configured DHCP hook in an isolated nested shell. A legacy hook that calls `exit`, changes positional parameters, or changes shell options cannot terminate the OpenLink observation callback or alter dnsmasq's parent shell. Regression tests cover ordinary events, legacy `exit`, legacy shell-option/argument changes and dnsmasq startup replay.
