# Optional HTTPS management listener

The OpenLink backend keeps its captive-portal and OpenNDS FAS endpoints on HTTP port 7891. HTTPS management is a separate optional listener and is disabled by default.

## Configuration

Open LuCI Services → OpenLink → General Settings → Administrator HTTPS Management. The UI exposes the same options in the existing `openlink.settings` section. Configure them only after a certificate has been provisioned and its IP Subject Alternative Name matches the bind address:

```sh
uci set openlink.settings.admin_https_enabled='1'
uci set openlink.settings.admin_https_bind='192.168.5.1:8443'
uci set openlink.settings.admin_https_cert='/etc/openlink/management.crt'
uci set openlink.settings.admin_https_key='/etc/openlink/management.key'
# Optional; default is https://192.168.5.1 when LuCI HTTPS uses port 443.
# Specify the actual LuCI origin if LuCI uses a non-standard HTTPS port:
uci set openlink.settings.admin_https_luci_origin='https://192.168.5.1:4433'
uci commit openlink
```

The example address is illustrative. Use the IPv4 address configured in `network.lan.ipaddr`, and ensure it is actually assigned to the router's LAN interface. The backend requires an exact match with that trusted LAN address, checks that it is locally assigned, rejects loopback/unspecified/multicast addresses, and requires an explicit port. It will not bind the HTTPS admin listener to the guest voucher bridge.

The private key must be a regular file with permissions that grant no group or other access (normally mode 0600). The certificate must be a regular file, currently valid, and contain the bind IP as an IP SAN. The certificate and key must match. OpenLink does not generate certificates, install trust roots, or change firewall rules.

When enabled:
- Administrative pages, login, APIs, and static assets are served only on the configured HTTPS listener.
- Plain HTTP requests under `/admin/` return 404.
- The portal, FAS, BinAuth staging, Trial, Provider Pass, and deauthentication endpoints remain on HTTP port 7891 for OpenNDS compatibility.
- The admin session cookie is marked Secure because login is performed over TLS.
- If the TLS configuration is invalid or the listener cannot bind during startup, the backend does not fall back to plaintext administrative access.

When disabled (the default), existing management routing remains on HTTP port 7891 and remains subject to the existing guest-subnet restriction. That mode does not provide transport encryption; use a trusted management network or enable HTTPS after provisioning a certificate.

## LuCI Payments & Providers

The OpenLink CBI page includes a **Payments & Providers** tab and a dedicated Services → OpenLink → Payments & Providers route. Both open the existing authenticated Payments Manager inside LuCI; the separate-tab link remains available. The manager continues to own its provider forms, sandbox/live state, plan management and broker API validation. This avoids duplicating the seven provider credential forms in the CBI model.

The embedded manager is gated by two HTTPS endpoints:

- OpenLink's optional Administrator HTTPS listener must be enabled with a valid certificate/key. Its certificate must contain the management LAN IPv4 bind address as an IP SAN.
- LuCI itself must already be served over HTTPS using the same LAN IPv4 address. `admin_https_luci_origin` must match the exact LuCI browser origin (scheme, IP and port). Leave it blank when LuCI uses the default HTTPS origin `https://<LAN-IP>`; set the port explicitly if LuCI HTTPS uses a non-standard port.

The backend sends a restrictive Content-Security-Policy `frame-ancestors` value containing only `'self'` and the configured LuCI HTTPS origin. The embedded manager's API remains same-origin with the OpenLink backend; no general CORS trust is added. If the LuCI origin does not match, the page refuses to embed the manager and displays the configuration requirement.

Merchant credentials are still submitted by the authenticated manager over HTTPS to the owner-operated hosted broker, where provider secrets are encrypted. They are never written to OpenLink UCI or the customer portal. Keep all live payment plans disabled until genuine provider-authorized sandbox checkout, authoritative status, callback/reconciliation and voucher fulfillment tests pass. This UI change does not provide merchant approval or payment acceptance.

The payments frame does not make LuCI HTTPS appear automatically. Provision and test LuCI's own certificate/listener separately, and use the browser's trusted HTTPS address rather than accepting certificate warnings.

## Operational notes

1. Back up `/etc/config/openlink`, `/etc/openlink/management.crt`, and `/etc/openlink/management.key` securely.
2. Keep the private key outside Git and outside diagnostic archives.
3. Test the certificate trust chain on the administrator's device before enabling the listener.
4. Confirm access through the trusted management LAN and confirm that guest clients cannot access the admin UI.
5. Changes are not hot-reloaded. After checked Save & Apply completes, restart only the OpenLink backend from a trusted SSH session with `/etc/init.d/voucher restart`. This briefly interrupts backend/FAS/portal requests but does not restart OpenNDS.
6. Disable through the LuCI flag and repeat the controlled backend-only restart. If HTTPS settings are invalid, the portal stays online and HTTP admin remains blocked; repair the settings/certificate over SSH.

This feature is not enabled by the package defaults. Do not enable it on the live MIR3 until the certificate, bind address, firewall reachability, and rollback plan have been checked.
