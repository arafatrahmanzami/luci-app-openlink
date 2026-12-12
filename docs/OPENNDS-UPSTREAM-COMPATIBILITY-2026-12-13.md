# OpenNDS upstream compatibility review — 2026-12-13

## Purpose

This note records the upstream feature requests relevant to OpenLink's current openNDS integration. It distinguishes features that are already implemented upstream, features maintainers have declined to add to the core, and requests that do not apply to the current OpenLink FAS configuration.

This is an evidence and compatibility review, not an instruction to upgrade the live MIR3 or change its OpenNDS configuration.

## Issue #778 — per-client authenticated idle timeout

Upstream issue: https://github.com/openNDS/openNDS/issues/778

- The issue was closed on 6 December 2026.
- The implementation is commit `b70fdc9427c1d37e314a6791e11c17581c38ddc7`, authored 6 December 2026.
- The commit adds an optional per-client idle timeout through the BinAuth response, the optional final `ndsctl auth` argument, Level 3/4 FAS auth list entries, preemptive-MAC UCI and ThemeSpec.
- The effective timeout is visible in OpenNDS status/client output; existing global `authidletimeout` remains the fallback.

**Version boundary:** the public openNDS `v11.2.0` release was published on 21 November 2026, before this implementation commit. The feature is present in the `12.0.0beta` development line. The last supplied MIR3 inventory reports `opennds 11.2.0-r1`; the exact vendor package source/backports were not supplied. Therefore OpenLink must not assume that the installed build has the override. Treat it as unsupported until a read-only check on the router or exact X-WRT package source proves otherwise.

OpenLink may continue storing and displaying a per-voucher idle-timeout policy, but its runtime enforcement must fall back safely to the gateway-wide timeout when the installed OpenNDS does not implement the optional argument. Do not install or upgrade OpenNDS as part of this review.

References:
- Upstream issue: https://github.com/openNDS/openNDS/issues/778
- Implementation commit: https://github.com/openNDS/openNDS/commit/b70fdc9427c1d37e314a6791e11c17581c38ddc7
- openNDS 11.2.0 FAS/config documentation: https://opennds.readthedocs.io/en/stable/config_fas.html

## Issue #779 — recurring daily/monthly upload/download quotas

Upstream issue: https://github.com/openNDS/openNDS/issues/779

The issue remains open. The maintainer's 6 December response says native recurring calendar accounting is not planned: persistent usage across sessions/restarts, timezone/calendar rules and blocked-until-reset state are accounting responsibilities better kept in FAS or BinAuth. The recommended integration is to retain each client's daily/monthly usage externally, grant only the remaining upload/download quota to the next OpenNDS session, and settle usage from the session-end callback.

OpenLink's candidate follows that boundary:
- a protected local ledger persists daily/monthly directional usage and session reservations;
- the FAS/auth path grants only the remaining per-session upload/download allowance;
- openNDS performs session enforcement;
- custom BinAuth settles final counters idempotently;
- no continuous quota-polling daemon is added;
- combined lifetime nftables caps remain separate from recurring directional quotas.

The remaining uncertainty is not a request for a duplicate recurring-accounting engine in openNDS. It is device-level verification of OpenNDS 11.2 session-restore behaviour, quota deauthentication counters and BinAuth callback delivery (including duplicate, delayed and missing end events). Those checks require a controlled MIR3 acceptance run.

A clarification comment was attempted through the connected repository integration but the integration returned HTTP 403. No comment was posted and no permission boundary was bypassed.

References:
- Upstream issue and maintainer response: https://github.com/openNDS/openNDS/issues/779
- openNDS 11.2 FAS/BinAuth documentation: https://opennds.readthedocs.io/en/stable/fas.html

## Issue #748 — local HTTPS FAS and authmon polling

Upstream issue: https://github.com/openNDS/openNDS/issues/748

This issue proposes a new secure FAS level (or explicit option) to retain Level 4's Base64 metadata while suppressing `authmon` polling for a local HTTPS FAS. In the discussion, the maintainer raised local-FAS detection and immediate local authentication as a cleaner design direction and asked the reporter to develop a concrete contribution.

This request is **not currently an OpenLink blocker**:
- OpenLink's packaged OpenNDS configuration sets `fas_secure_enabled=1`, not Level 3 or 4.
- OpenLink uses a local FAS endpoint and performs authentication through the existing local OpenNDS authentication path.
- It does not rely on the Level 3/4 remote HTTPS `authmon` NAT-traversal polling workflow.

Do not add a new level-5 request or change OpenLink to Level 3/4 merely to address issue #748. Revisit only if a separately approved design moves OpenLink to local HTTPS FAS at Level 3/4 or a remote hosted FAS architecture.

References:
- Upstream issue and discussion: https://github.com/openNDS/openNDS/issues/748
- openNDS 11.2 FAS security levels: https://opennds.readthedocs.io/en/stable/config_fas.html

## Current upstream action

No new duplicate feature request has been filed. Issues #778 and #779 already cover the two relevant functional gaps. #778 has an upstream implementation in the v12 development line; #779 received a clear maintainer design decision. Issue #748 describes a different FAS architecture and is not applicable to the current OpenLink level-1 local FAS.

OpenLink should next validate its integration against the exact installed openNDS build and preserve the v11.2-compatible FAS/BinAuth path. Any proposed change to FAS security level, OpenNDS package version, quota contract or session timeout behavior requires a separate evidence-backed design review before implementation or router deployment.
