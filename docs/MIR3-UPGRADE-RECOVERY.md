# MIR3 candidate upgrade and recovery runbook

> **SUPERSEDED CANDIDATE PACKAGE SET:** The r21/r25/r3 hashes and commands below are historical. The active source candidate is now backend r22 / LuCI r26 / meta r3. The refreshed package builds and new signing are not complete yet. **Do not run any install command in this document until its package table and commands are replaced with the exact r22/r26 hashes and router-side verification has passed.** The earlier authorization referred to r21/r25; confirm the final r22/r26 set before its live transaction.

**Status: PREPARED — NOT AUTHORIZED FOR EXECUTION**  
**Device:** Xiaomi Mi Router 3, `xiaomi,miwifi-r3`  
**Firmware snapshot:** X-WRT/OpenWrt `r0-d4ebb18`, source `d4ebb18563a339494615984509e9a149fb320090`  
**Target / ABI:** `ramips/mt7620`, `mipsel_24kc`, musl  
**Package manager:** APK 3.0.5-r4 (OpenSSL variant)

This document is a guarded operational plan. The previous user go-ahead covered the then-current r21/r25 candidate; the active package set has since changed to r22/r26. The new exact packages must be built, signed, staged, hash-verified and solver-simulated before the updated package set is ready for a live transaction. No install or downgrade has been performed.

## 1. Staged package set

### Candidate set

Directory: `/tmp/openlink-candidate-signed-20261201/`

| File | SHA-256 |
|---|---|
| `openlink-portal-1.0-r21.apk` | `bcf98f54adc168af7066c79cf38b043495121430ab7badcc30a833ca1eb7c5c4` |
| `luci-app-openlink-1.0-r25.apk` | `db5acb46bd9aa682b19463967a1e9ada44a7a65fd6e7b041816c9927a61a9a31` |
| `luci-app-openlink-captive-portal-1.0-r3.apk` | `cf38e695a714eba7e3fb19e86aa7d9cc7b3aca542ebab0ceca4db3751aa36fc0` |

### Rollback pair

Directory: `/tmp/openlink-rollback-20261201/`

| File | SHA-256 |
|---|---|
| `openlink-portal-1.0-r19.apk` | `a221b925882ff31ba039c30f292b43a936f546a0616506acb4e7bd48b42b9095` |
| `luci-app-openlink-1.0-r23.apk` | `86b6228324e8da0b4154a893f09ce95a9b785383c5a2b4d20b4d69bac89624a3` |

All five files have already matched these hashes on the router and passed strict `apk verify --keys-dir /etc/apk/keys`. Re-run both checks immediately before any authorized transaction; never use `--allow-untrusted`.

## 2. Credential-key backup verification

The credential encryption key is stored at /etc/openlink/credential.key. The verified November 30 configuration archive predates the new backend r22 sysupgrade keep.d rule, so its contents must be checked explicitly; do not assume that the archive contains this key.

Read-only check on the MIR3:

```sh
BACKUP=/tmp/openwrt-config-backup-20261130.tar.gz
KEY=/etc/openlink/credential.key

echo "===== CREDENTIAL KEY PRESENCE (NO CONTENT) ====="
if [ -s "$KEY" ]; then
    ls -l "$KEY"
    sha256sum "$KEY"
else
    echo "MISSING: $KEY"
fi

echo "===== CHECK OLD CONFIG BACKUP MEMBER ====="
if tar -tzf "$BACKUP" | grep -Eq '(^|/?)etc/openlink/credential\.key
Do not remove or overwrite:

- Desktop copy of `openwrt-config-backup-20261130.tar.gz`, SHA-256 `96b739d93152a2db69ac479dc62d261dc6e62dcc9af517e390d2cc162de54384`.
- Desktop copy of `openlink-data-backup-20261130.tar.gz`, SHA-256 `4a25daf89247969642e0e5f58f2a4659dd5f515867246b8204676cc275861746`.
- Router-side backup copies under `/tmp`.
- Both staged candidate and rollback package directories.
- Original unsigned CI artifacts and all 18 matrix artifacts on the desktop.

The backups contain sensitive configuration and live OpenLink records. Keep them private; do not upload them to GitHub or paste their contents into chat.

## 3. Preflight immediately before any authorized upgrade

These are read-only checks. They should be repeated in the same maintenance session as an approved operation so that the package state and storage numbers are current.

```sh
echo "===== DEVICE / RELEASE ====="
ubus call system board
cat /etc/openwrt_release
cat /etc/apk/arch
apk --version

echo "===== CURRENT OPENLINK PACKAGES ====="
apk info -v openlink-portal luci-app-openlink luci-app-openlink-captive-portal

echo "===== SERVICES ====="
pidof voucher_server || true
pidof rpcd || true
/etc/init.d/voucher status
/etc/init.d/rpcd status

echo "===== STORAGE ====="
df -k /overlay /tmp

echo "===== LIVE CONFIG / CONFFILE STATE ====="
ls -l /etc/config/openlink /etc/config/openlink.apk-new /etc/config/openlink.bak
sha256sum /etc/config/openlink /etc/config/openlink.apk-new

echo "===== CANDIDATE AND ROLLBACK PACKAGE HASHES ====="
sha256sum /tmp/openlink-candidate-signed-20261201/*.apk
sha256sum /tmp/openlink-rollback-20261201/*.apk

echo "===== SIGNATURE VERIFICATION ====="
for f in /tmp/openlink-candidate-signed-20261201/*.apk /tmp/openlink-rollback-20261201/*.apk; do
    apk verify --keys-dir /etc/apk/keys "$f" || exit 1
done
```

Expected current package baseline before upgrade: backend r19 and LuCI r23. The convenience meta-package is not installed. Expected live `/etc/config/openlink` SHA-256 before upgrade is `5577fd1b7a3ca7ca0acba4d1dda7fad427837a038c154797130769a2ff471f58`; record the newly observed value rather than blindly assuming it is unchanged.

Stop if any package is missing, hashes differ, signature verification fails, available space is materially lower, or the router identity/ABI/package-manager version differs from this record.

## 4. Forward transaction plan

The router previously completed this **simulation-only** command successfully, with network disabled and no trust override:

```sh
apk --no-network --keys-dir /etc/apk/keys add --simulate --upgrade \
  /tmp/openlink-candidate-signed-20261201/openlink-portal-1.0-r21.apk \
  /tmp/openlink-candidate-signed-20261201/luci-app-openlink-1.0-r25.apk \
  /tmp/openlink-candidate-signed-20261201/luci-app-openlink-captive-portal-1.0-r3.apk
```

The observed plan was backend r19→r21, LuCI r23→r25, and installation of meta r3, with no other package changes, removals, or conflicts. Re-run this simulation as part of preflight and inspect the full output. It must produce the same limited plan.

Only after a separate explicit user authorization may the same command be run with `--simulate` removed. Do not add `--allow-untrusted`, do not refresh repositories, and do not substitute package files from another artifact or SDK.

### Expected service and configuration effects

Source review of the package Makefiles shows:

- Backend r21 restarts `voucher_server` only if it was running before the transaction. Since it was observed running, expect a brief backend interruption/restart.
- LuCI r25 removes the legacy `/usr/libexec/rpcd/openlink` helper (already absent at audit time), reloads rpcd, and removes `/tmp/luci-indexcache`.
- The hooks do not explicitly restart OpenNDS or reload/rebuild the firewall.
- The customized live `/etc/config/openlink` should remain protected by APK's `/etc` conffile handling. The r25 packaged default is expected at `/etc/config/openlink.apk-new`; this is a source-based prediction, not an observed transaction result.
- The old placeholder `/www/voucher/music.mp3` belongs to r19 and is omitted from r21; APK old-package cleanup is expected to remove it. Do not delete it manually.

Do not run unrelated firewall reloads or network restarts as part of the package upgrade.

## 5. Post-upgrade verification

Only after an authorized successful transaction, capture and compare:

1. `apk info -v openlink-portal luci-app-openlink luci-app-openlink-captive-portal` should show r21/r25/r3.
2. `apk info -W /opt/voucher/voucher_server` and package file ownership should reflect the new backend.
3. The live `/etc/config/openlink` must retain its pre-upgrade SHA-256 unless the user explicitly chooses a later config reconciliation.
4. `/etc/config/openlink.apk-new` is expected to match candidate r25 default SHA-256 `f828df61f06ede5c1ed7a9a2c7480e3e8f52c33360194b4d03406a7648c8f6ea`. Do not overwrite the live config with it automatically.
5. Confirm voucher and rpcd process state, inspect relevant logs, and compare `ndsctl json` with the LuCI dashboard count.
6. Check storage again and preserve all logs/output.
7. Do not declare runtime certification from package version checks alone. Continue the separately documented voucher, trial, Provider Pass, quota, expiry, firewall idempotency, themes, payment and load tests.

If the voucher process or rpcd is unhealthy, collect status and logs first. Do not issue blanket restarts, reconfigure OpenNDS, or reload firewall rules without isolating the failure.

## 6. Rollback decision and limitations

Rollback files are staged and verified by the router, but **a rollback has not been executed and a downgrade transaction has not yet been simulated from an r21/r25-installed state**. The previous successful APK simulation was the forward upgrade from r19/r23; it cannot certify the reverse path.

If a future authorized upgrade fails:

1. Preserve the exact package-manager output, logs, current package database state, process status, config hashes and storage readings.
2. Do not delete `/data`, modify the live UCI file, refresh feeds, or reinstall from network repositories.
3. Re-verify the staged r19/r23 hashes and signatures.
4. Inspect the MIR3's own `apk add --help` and run a no-network, no-write simulation for the exact two rollback APK files while r21/r25 are installed. The output must explicitly show backend r21→r19 and LuCI r25→r23, with no unrelated package removals or changes.
5. If APK refuses the downgrade, proposes unrelated changes, or the output is ambiguous, stop. Do not add undocumented force flags or bypass signature verification. Reassess the exact APK 3.0.5 behavior before attempting anything.
6. A real downgrade is a state-changing operation and requires separate explicit authorization. After any approved downgrade, re-check package versions, conffile hashes, service state, OpenNDS, firewall state and the persistent `/data` records.

The configuration and `/data` archives are additional recovery material, not a substitute for proving the package downgrade path. Firmware-level recovery is a separate procedure and is not certified by this runbook.

## 7. Release gates that remain open

- A real package upgrade and real rollback are not tested.
- Peak transaction-space use has not been measured.
- Live runtime bugs #2–#5 and the remaining quota, portal, voucher and network cases remain open.
- The 18 SDK matrix targets have package-build evidence only; the non-MIR3 targets are not device-certified.
- PR #1 remains draft/open/unmerged; `main` must remain unchanged.
- No stable tag or release is authorized.

**Final rule:** keep the MIR3 unchanged until explicit upgrade authorization. Keep rollback APKs and both off-device backups intact through runtime acceptance.
; then
    echo "Credential key is present in the November 30 config archive."
else
    echo "Credential key is NOT present in the November 30 config archive."
fi

echo "===== CHECK CURRENT FIRMWARE KEEP RULES ====="
grep -F -l '/etc/openlink/credential.key' /etc/sysupgrade.conf /lib/upgrade/keep.d/* 2>/dev/null || true
```

If the key exists but is absent from the old archive, make a separate root-only archive and copy it to the private desktop backup location using legacy SCP mode. Do not display or paste the key bytes:

```sh
umask 077
tar -czpf /tmp/openlink-credential-key-backup.tar.gz -C / etc/openlink/credential.key
chmod 600 /tmp/openlink-credential-key-backup.tar.gz
gzip -t /tmp/openlink-credential-key-backup.tar.gz
sha256sum /tmp/openlink-credential-key-backup.tar.gz
```

Then transfer that archive to the desktop with scp -O and compare its checksum there. Store it with the other private recovery archives. Do not upload it to GitHub or attach it to chat.

The backend r22 package adds /lib/upgrade/keep.d/openlink, which lists /data and /etc/openlink/credential.key for future sysupgrade configuration backups. This rule does not retroactively modify the November 30 archive.

## 2. Recovery material that must be retained

Do not remove or overwrite:

- Desktop copy of `openwrt-config-backup-20261130.tar.gz`, SHA-256 `96b739d93152a2db69ac479dc62d261dc6e62dcc9af517e390d2cc162de54384`.
- Desktop copy of `openlink-data-backup-20261130.tar.gz`, SHA-256 `4a25daf89247969642e0e5f58f2a4659dd5f515867246b8204676cc275861746`.
- Router-side backup copies under `/tmp`.
- Both staged candidate and rollback package directories.
- Original unsigned CI artifacts and all 18 matrix artifacts on the desktop.

The backups contain sensitive configuration and live OpenLink records. Keep them private; do not upload them to GitHub or paste their contents into chat.

## 3. Preflight immediately before any authorized upgrade

These are read-only checks. They should be repeated in the same maintenance session as an approved operation so that the package state and storage numbers are current.

```sh
echo "===== DEVICE / RELEASE ====="
ubus call system board
cat /etc/openwrt_release
cat /etc/apk/arch
apk --version

echo "===== CURRENT OPENLINK PACKAGES ====="
apk info -v openlink-portal luci-app-openlink luci-app-openlink-captive-portal

echo "===== SERVICES ====="
pidof voucher_server || true
pidof rpcd || true
/etc/init.d/voucher status
/etc/init.d/rpcd status

echo "===== STORAGE ====="
df -k /overlay /tmp

echo "===== LIVE CONFIG / CONFFILE STATE ====="
ls -l /etc/config/openlink /etc/config/openlink.apk-new /etc/config/openlink.bak
sha256sum /etc/config/openlink /etc/config/openlink.apk-new

echo "===== CANDIDATE AND ROLLBACK PACKAGE HASHES ====="
sha256sum /tmp/openlink-candidate-signed-20261201/*.apk
sha256sum /tmp/openlink-rollback-20261201/*.apk

echo "===== SIGNATURE VERIFICATION ====="
for f in /tmp/openlink-candidate-signed-20261201/*.apk /tmp/openlink-rollback-20261201/*.apk; do
    apk verify --keys-dir /etc/apk/keys "$f" || exit 1
done
```

Expected current package baseline before upgrade: backend r19 and LuCI r23. The convenience meta-package is not installed. Expected live `/etc/config/openlink` SHA-256 before upgrade is `5577fd1b7a3ca7ca0acba4d1dda7fad427837a038c154797130769a2ff471f58`; record the newly observed value rather than blindly assuming it is unchanged.

Stop if any package is missing, hashes differ, signature verification fails, available space is materially lower, or the router identity/ABI/package-manager version differs from this record.

## 4. Forward transaction plan

The router previously completed this **simulation-only** command successfully, with network disabled and no trust override:

```sh
apk --no-network --keys-dir /etc/apk/keys add --simulate --upgrade \
  /tmp/openlink-candidate-signed-20261201/openlink-portal-1.0-r21.apk \
  /tmp/openlink-candidate-signed-20261201/luci-app-openlink-1.0-r25.apk \
  /tmp/openlink-candidate-signed-20261201/luci-app-openlink-captive-portal-1.0-r3.apk
```

The observed plan was backend r19→r21, LuCI r23→r25, and installation of meta r3, with no other package changes, removals, or conflicts. Re-run this simulation as part of preflight and inspect the full output. It must produce the same limited plan.

Only after a separate explicit user authorization may the same command be run with `--simulate` removed. Do not add `--allow-untrusted`, do not refresh repositories, and do not substitute package files from another artifact or SDK.

### Expected service and configuration effects

Source review of the package Makefiles shows:

- Backend r21 restarts `voucher_server` only if it was running before the transaction. Since it was observed running, expect a brief backend interruption/restart.
- LuCI r25 removes the legacy `/usr/libexec/rpcd/openlink` helper (already absent at audit time), reloads rpcd, and removes `/tmp/luci-indexcache`.
- The hooks do not explicitly restart OpenNDS or reload/rebuild the firewall.
- The customized live `/etc/config/openlink` should remain protected by APK's `/etc` conffile handling. The r25 packaged default is expected at `/etc/config/openlink.apk-new`; this is a source-based prediction, not an observed transaction result.
- The old placeholder `/www/voucher/music.mp3` belongs to r19 and is omitted from r21; APK old-package cleanup is expected to remove it. Do not delete it manually.

Do not run unrelated firewall reloads or network restarts as part of the package upgrade.

## 5. Post-upgrade verification

Only after an authorized successful transaction, capture and compare:

1. `apk info -v openlink-portal luci-app-openlink luci-app-openlink-captive-portal` should show r21/r25/r3.
2. `apk info -W /opt/voucher/voucher_server` and package file ownership should reflect the new backend.
3. The live `/etc/config/openlink` must retain its pre-upgrade SHA-256 unless the user explicitly chooses a later config reconciliation.
4. `/etc/config/openlink.apk-new` is expected to match candidate r25 default SHA-256 `f828df61f06ede5c1ed7a9a2c7480e3e8f52c33360194b4d03406a7648c8f6ea`. Do not overwrite the live config with it automatically.
5. Confirm voucher and rpcd process state, inspect relevant logs, and compare `ndsctl json` with the LuCI dashboard count.
6. Check storage again and preserve all logs/output.
7. Do not declare runtime certification from package version checks alone. Continue the separately documented voucher, trial, Provider Pass, quota, expiry, firewall idempotency, themes, payment and load tests.

If the voucher process or rpcd is unhealthy, collect status and logs first. Do not issue blanket restarts, reconfigure OpenNDS, or reload firewall rules without isolating the failure.

## 6. Rollback decision and limitations

Rollback files are staged and verified by the router, but **a rollback has not been executed and a downgrade transaction has not yet been simulated from an r21/r25-installed state**. The previous successful APK simulation was the forward upgrade from r19/r23; it cannot certify the reverse path.

If a future authorized upgrade fails:

1. Preserve the exact package-manager output, logs, current package database state, process status, config hashes and storage readings.
2. Do not delete `/data`, modify the live UCI file, refresh feeds, or reinstall from network repositories.
3. Re-verify the staged r19/r23 hashes and signatures.
4. Inspect the MIR3's own `apk add --help` and run a no-network, no-write simulation for the exact two rollback APK files while r21/r25 are installed. The output must explicitly show backend r21→r19 and LuCI r25→r23, with no unrelated package removals or changes.
5. If APK refuses the downgrade, proposes unrelated changes, or the output is ambiguous, stop. Do not add undocumented force flags or bypass signature verification. Reassess the exact APK 3.0.5 behavior before attempting anything.
6. A real downgrade is a state-changing operation and requires separate explicit authorization. After any approved downgrade, re-check package versions, conffile hashes, service state, OpenNDS, firewall state and the persistent `/data` records.

The configuration and `/data` archives are additional recovery material, not a substitute for proving the package downgrade path. Firmware-level recovery is a separate procedure and is not certified by this runbook.

## 7. Release gates that remain open

- A real package upgrade and real rollback are not tested.
- Peak transaction-space use has not been measured.
- Live runtime bugs #2–#5 and the remaining quota, portal, voucher and network cases remain open.
- The 18 SDK matrix targets have package-build evidence only; the non-MIR3 targets are not device-certified.
- PR #1 remains draft/open/unmerged; `main` must remain unchanged.
- No stable tag or release is authorized.

**Final rule:** keep the MIR3 unchanged until explicit upgrade authorization. Keep rollback APKs and both off-device backups intact through runtime acceptance.
