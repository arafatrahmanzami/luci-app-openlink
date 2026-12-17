# MIR3 read-only diagnostics and controlled Free Trial observation

This runbook covers the evidence needed for OpenLink issues #2, #3 and #5 and for the pre-install package compatibility gate. The scripts are passive collectors: they do not write UCI, alter firewall rules, restart services, install packages, run `ndsctl auth/deauth`, or reboot.

## Refresh package, keyring, firewall and OpenNDS inventory

Copy `scripts/mir3-readonly-audit.sh` to `/tmp/mir3-readonly-audit.sh` on the router and run it as root:

```sh
chmod 700 /tmp/mir3-readonly-audit.sh
/tmp/mir3-readonly-audit.sh
```

It creates a mode-0600 archive under `/tmp`. It records firmware/kernel, APK version/architecture, the complete installed APK database and world file, public APK keys, relevant installed package versions, overlay and memory, redacted OpenLink/OpenNDS/firewall/network UCI output, rendered `fw4 print`, active `nft -a list ruleset`, bridge/link state, and sanitized OpenNDS status.

The collector calls `ndsctl json` once, extracts only aggregate state counts, and deletes the raw JSON containing client MAC/IP/session tokens before packaging. It does not collect Wi-Fi configuration, router logs, voucher codes, private keys or provider credentials. The archive may still contain LAN/WAN addresses and firewall topology; keep it private and review before sharing.

## Measure one Free Trial Save and expiry

Copy `scripts/mir3-trial-save-observer.sh` to the router and run:

```sh
chmod 700 /tmp/mir3-trial-save-observer.sh
/tmp/mir3-trial-save-observer.sh 600
```

At the first prompt, press Enter immediately before clicking Save once in LuCI. After LuCI reports success or failure, return to the terminal and press Enter again. The script records elapsed time, system load, memory, relevant process snapshots and sanitized OpenNDS status before/after. Sampling is every few seconds; it does not call `ndsctl json` repeatedly in the sampling loop.

The elapsed interval includes the time to return to the terminal and press Enter. Record the browser's actual Save start/end times separately if that delay is significant. For the separate expiry test, record the configured trial duration, successful authorization time, expected expiry, authenticated state after expiry and whether the captive portal re-prompts. Use one controlled test client and avoid changing unrelated router settings during the test.

## Evidence required by each open MIR3 issue

- **#2 — Free Trial Save latency, CPU and session expiry:** provide the audit archive and observer archive, exact browser Save timings, configured trial duration, authorization/expiry times and whether the test client was re-prompted.
- **#3 — duplicate firewall entries:** the audit archive provides UCI sections, fw4 output, nftables handles and bridge/link details. Use them to identify whether the duplicate is a UCI zone/forward/rule, a generated chain or an OpenNDS runtime object before changing anything.
- **#5 — dashboard live-client count:** compare the aggregate `ndsctl-client-counts.txt` report with the dashboard at the same time. Repeat the observation with voucher, Free Trial and Provider Pass clients, then after deauthentication and with OpenNDS unavailable. The report deliberately excludes raw client identifiers.

## Package trust and compatibility

The archive includes the current `/etc/apk/db/installed`, `/etc/apk/world`, `/etc/apk/arch` and public keys. Use one consistent snapshot for normal-trust offline forward and rollback solver tests. Sign the exact r96/r88/r69 APKs on the authorized build host with the private key already trusted by the router, then verify them against the router's public keyring. Do not upload the private key. Do not install the unsigned CI bundle or SDK kernel modules.

The SDK did not ship `staging_dir/target-*/kernel.version`; generic kernel version metadata is not a substitute for the exact live firmware module ABI. The MIR3 inventory must establish current kernel/package provenance and whether existing `nftables-json` / `kmod-nft-core` dependencies are satisfied. Transaction scratch-space, candidate RSS/CPU and rollback still require a controlled MIR3 measurement.