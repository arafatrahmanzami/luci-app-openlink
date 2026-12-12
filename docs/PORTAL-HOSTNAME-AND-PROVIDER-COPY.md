# Local portal hostname and provider copy controls

## Optional customer portal hostname

The existing IP address remains supported:

    http://192.168.254.1:7891/

The optional local alias uses this suggested address:

    http://hotspot.home.arpa:7891/

It is disabled by default. When enabled from LuCI, OpenLink:

- Creates or updates its uniquely named DHCP domain record and maps the FQDN to the existing guest gateway IP.
- Retains the numeric IP in OpenNDS fasremoteip and sets fasremotefqdn to the selected hostname.
- Adds both the IP and alias to the OpenNDS walled-garden FQDN list.
- Advertises the router as DNS to guest clients so the alias resolves. The existing DNS1/DNS2 values are not advertised to guest clients while alias mode is enabled; the router's own upstream resolver still serves ordinary Internet DNS.
- Shows the customer-facing alias in portal/print QR links while keeping administrator links on the existing numeric IP.
- Uses the existing LuCI checked-Apply rollback mechanism and restarts OpenNDS only after the administrator confirms the network transaction.

Use home.arpa for a private local alias. The implementation keeps home.arpa queries local in dnsmasq. Do not use .local: it is reserved for multicast DNS and conflicts with normal unicast DNS behavior. Custom fully qualified names are allowed, but the operator must control that DNS namespace and ensure guest devices use the router's resolver. Private DNS or DNS-over-HTTPS settings on a client can bypass local router DNS; the numeric IP remains the fallback.

OpenNDS requires fasremotefqdn to resolve to the same address as fasremoteip. The FQDN is a hostname only, without a scheme or path. See the [OpenNDS FAS documentation](https://opennds.readthedocs.io/en/latest/config_fas.html).

**This option does not enable HTTPS.** The existing FAS and Go listener use HTTP on port 7891. OpenNDS FAS secure level 1 protects the FAS payload, not the administrator's HTTP transport. Do not use the administrator login over an untrusted network. A separately trusted HTTPS and management-network design remains a security requirement.

## Provider Information & Payments copy controls

Each displayed provider/contact and manual-payment value has its own Copy / কপি button. This includes the provider/business name, tagline, address, opening hours, bounded services list, email, phone, WhatsApp, bKash, Nagad, Rocket account details and multi-line payment instructions.

The renderer HTML-escapes provider-supplied data. Copying uses the browser Clipboard API when a secure context supports it and a short-lived textarea fallback on HTTP captive-portal pages. If the browser blocks clipboard access, the user receives a message and can manually select the text.

These values are public customer-facing information. Never enter payment PINs, passwords, private API keys, one-time codes or other secrets in Provider Information & Payments. Payment details remain manual instructions; this does not add merchant API verification or automatic voucher issuance.

## Not included in this change

This work does not yet add the full paid-package catalogue/order checkout, verified merchant callbacks, payment reconciliation, automated voucher issuance, camera-based QR scanning, or complete sales/order management. These remain separate features requiring backend/security design, tests and resource measurements for the MIR3.
