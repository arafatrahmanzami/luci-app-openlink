# Changelog

## Verified source baseline — backend 1.0-r19 / LuCI 1.0-r23

This publication captures the current package source revisions previously built and installed on the maintainer's X-WRT Xiaomi Mi Router 3 (`ramips/mt7620`, `mipsel_24kc`) environment.

### Backend r19

- OpenNDS 11.2.0 FAS/client integration and custom BinAuth/deauthentication integration.
- Voucher persistence, authentication, update/delete safety and session handling.
- nftables-backed per-voucher data quota implementation.
- OpenNDS upload/download rate handling, including voucher-specific overrides.
- Optional Free Internet Trial and Provider Pass claim/authorization paths.
- Admin password hashing, session protection, login-failure guard and credential recovery/migration.
- Theme reload via the backend runtime reload signal, avoiding an unnecessary backend or OpenNDS restart.

### LuCI r23

- Native LuCI configuration and management interface.
- Transactional validation/apply/confirmation/rollback handling for managed router settings.
- Ucode/rpcd worker and ACL-based management integration.
- Voucher management helpers, local QR generation and integrated portal status view.

### Meta-package r1

- Optional convenience package depending on the backend, LuCI application and OpenNDS.

## Multi-architecture work

Multi-architecture packaging, SDK matrix and per-target package installation validation are tracked separately. The r19 backend Makefile in this verified baseline is MIPSLE-specific. Do not infer support for other architectures from generic static binary bundles.
