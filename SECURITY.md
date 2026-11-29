# Security policy

Report vulnerabilities privately to the repository maintainer rather than posting credentials, FAS keys, voucher databases, or exploit details publicly.

Never commit:

- `/data/voucher.json`, `/data/settings.json`, Free Trial or Provider Pass claim databases;
- `/etc/openlink/credential.key`, FAS keys, passwords, cookies, session tokens or router backups;
- private APK/IPK signing keys, access tokens or `.env` files;
- logs containing client IP/MAC addresses or other personal data.

Use a unique administrator password, restrict LuCI/backend management access to a trusted network, keep OpenNDS and OpenWrt security updates current, and protect backups containing the credential-recovery key.
