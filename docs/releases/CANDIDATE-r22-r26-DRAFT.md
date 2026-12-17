# Superseded candidate record — backend r22 / LuCI r26 / meta r3

> **SUPERSEDED. DO NOT INSTALL THE r26 PACKAGE.** This historical candidate was replaced after a source audit found that the checked-Apply confirmation controller did not accept the Bangla Business theme. The controller allowlist and regression test have now been corrected, and the LuCI package revision was incremented to r27 so the fix is included in a newly built APK.

The authoritative current draft is [CANDIDATE-r22-r27-DRAFT.md](CANDIDATE-r22-r27-DRAFT.md). The MIR3 remains untouched; no package operation is authorized.

## Preserved historical evidence

The r22/r26/r3 source build was produced by the successful X-WRT 26.10 run-15 matrix. All 18 target jobs succeeded, including `ramips-mt7620`. The original MIR3 artifact was `openlink-xwrt-26.10-ramips-mt7620-apk-packages-experimental`, artifact ID `15548571115`, outer SHA-256 `c2732a3841006776bfe622f9398b84c61eedf3b7bbd0b4acb68bad869333b4e0`. The artifact records source commit `f076c7f2234776aa465051b25cff41e8eda90619`.

Its APK package metadata reported backend `openlink-portal 1.0-r22` (`mipsel_24kc`), LuCI `luci-app-openlink 1.0-r26` (`mipsel_24kc`) and convenience meta-package `1.0-r3` (`noarch`). The backend was compiled for Linux MIPS little-endian with soft-float and CGO disabled. These are historical build/package inspection results, not current r27 build evidence or runtime certification.

The old local signed-test copies had these SHA-256 values:

- backend r22: `03c0f128e1b5a96c50f2d288f4b23f58e224b1a09f9a07f21ef256bce58e8e06`
- LuCI r26: `30cdacc915839a48de6308ba4a298c2619347a4657577acaa94c850f092dc082` (see the run-15 audit manifest for the full value)
- meta r3: `cf38e695a714eba7e3fb19e86aa7d9cc7b3aca542ebab0ceca4db3751aa36fc0`

Those files belong to the superseded r22/r26/r3 set and must not be used for the current candidate. Retain the original run-15 artifact and audit directory unchanged as historical evidence.

## Why r26 was superseded

The backend theme renderer and LuCI settings model accepted `bangla-business`, and the backend migration/start helper also accepted it. However, the post-confirmation theme allowlist in `luci-app-openlink/luasrc/controller/openlink.lua` omitted that theme. A theme change combined with a structural checked-Apply transaction could therefore be rejected during confirmation even though the theme was selectable.

The existing `tests/theme-allowlists.sh` checked the settings page and backend helper but not the confirmation controller, so CI did not detect the mismatch. The controller now includes `["bangla-business"] = true`; the regression test checks all three boundaries. LuCI package release is now r27 so a fresh package build will contain the fix.

## Explicit limitations retained

- Backend quota exhaustion does not guarantee immediate OpenNDS deauthentication or an instant captive-portal re-prompt.
- The administrator panel uses HTTP on port 7891 unless a trusted HTTPS termination layer is configured.
- Payment fields are informational/manual; no live merchant API or signed payment callback integration is claimed.
- Free Trial identity is browser-profile based, not hardware-secure.
- Router Trial/Provider Pass save latency, prolonged CPU use, expiry, re-prompt, duplicate firewall rules, voucher lifecycle, quota accounting and resource use remain runtime acceptance tests.

Do not install r26. The r27 build, signing, router trust verification, fresh package simulation, backup/credential-key check and all runtime tests remain separate gates.
