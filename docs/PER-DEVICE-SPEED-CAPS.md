# Saved per-device speed caps

OpenLink's Connected Devices page can store separate upload and download maximums for a saved device MAC. Values are in kbit/s and are persisted in the existing private `/data/devices.json` device registry.

## Enforcement and precedence

The backend matches a saved policy to the MAC reported by OpenNDS for the current FAS/preauthenticated client. At the next OpenNDS `ndsctl auth` for voucher redemption, Free Trial or Provider Pass, each nonzero device cap is applied as a maximum:

- Zero means no device-specific cap; inherit the existing voucher/global/OpenNDS rate.
- If the inherited rate and the device cap are both nonzero, the lower rate wins.
- A device cap can limit an otherwise unlimited (zero) inherited rate.
- Upload and download are independent. Quotas and session durations are not changed.

The cap is passed only when OpenNDS is authorizing a preauthenticated client. It does not update an already-Authenticated session, disconnect a client, or restart OpenNDS. A connected device sees the new policy only after its current session ends and it authenticates again. The Sessions/Devices telemetry continues to show the rates currently reported by OpenNDS separately from the saved next-session caps.

The fields are optional in the admin API. Older clients that omit them when editing a device keep the existing saved cap values. Setting a field explicitly to zero clears that direction's device cap.

If the device registry cannot be read or validated, a new voucher, Trial or Provider Pass authorization fails closed rather than silently bypassing a saved cap. Repair the saved device directory before allowing new logins.

## Identity and acceptance limits

The policy is matched against the MAC reported by OpenNDS, not a browser-supplied MAC. MAC addresses can still be randomized or spoofed; this is a practical per-MAC control, not immutable device identity. A randomized MAC creates a different device record and will not inherit the previous record's cap.

OpenNDS 11.2 does not change the rate of an already-Authenticated record when `ndsctl auth` is called again. OpenLink therefore does not claim immediate live-session changes and does not add ad-hoc tc/nftables rate rules. Router-side acceptance, including a fresh-session rate measurement, is still required on the reference MIR3.
