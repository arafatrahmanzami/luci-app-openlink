package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

var errVoucherNotFound = errors.New("voucher not found")

const voucherDeleteCommandTimeout = 5 * time.Second

// deauthenticateVoucherSession removes one tracked OpenNDS session. The
// custom BinAuth callback is asynchronous, so it does not wait on dataMutex.
func deauthenticateVoucherSession(token string) error {
	if _, err := validateNDSClientToken(token); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), voucherDeleteCommandTimeout)
	defer cancel()

	output, err := exec.CommandContext(ctx, "/usr/bin/ndsctl", "deauth", token).CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(output))
		if detail != "" {
			return fmt.Errorf("ndsctl deauth: %w: %s", err, detail)
		}
		return fmt.Errorf("ndsctl deauth: %w", err)
	}
	return nil
}

// deleteVoucherWithCleanup revokes every recorded session and removes its
// nftables state before deleting the voucher record. It holds dataMutex while
// deauthenticating because custombinauth.sh deliberately dispatches the
// ndsctl_deauth cleanup callback asynchronously; that callback waits until
// this transaction finishes and then safely becomes a no-op.
//
// If deauthentication or nftables cleanup fails, the voucher record remains
// available for a retry. Session tokens are cleared only after every ndsctl
// deauth command succeeds; IPs are retained until nftables cleanup succeeds.
func deleteVoucherWithCleanup(
	id int,
	runtime *nftRuntime,
	deauth func(string) error,
) error {
	if id <= 0 {
		return errors.New("voucher ID must be positive")
	}
	if runtime == nil {
		return errors.New("missing nft runtime")
	}
	if deauth == nil {
		return errors.New("missing OpenNDS deauthentication function")
	}

	dataMutex.Lock()
	defer dataMutex.Unlock()

	index := -1
	for i := range vouchersCache {
		if vouchersCache[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return errVoucherNotFound
	}

	old := vouchersCache[index]
	if old.DataLimit < 0 {
		return errors.New("voucher data limit cannot be negative")
	}

	// Deauthenticate all tracked sessions first. On partial failure, keep the
	// original record intact; callbacks for sessions already revoked can
	// still finalize after this function releases dataMutex.
	seenTokens := make(map[string]bool)
	for _, binding := range old.DeviceBindings {
		token := strings.TrimSpace(binding.SessionToken)
		if token == "" || seenTokens[token] {
			continue
		}
		seenTokens[token] = true
		if err := deauth(token); err != nil {
			return fmt.Errorf("deauthenticate voucher session: %w", err)
		}
	}

	// Capture the kernel high-water mark before destroying the quota object.
	// If the object is unexpectedly missing, preserve the established
	// fail-closed policy instead of silently granting fresh usage later.
	// Always inspect, including unlimited vouchers, because a previous edit may
	// have left an orphaned per-voucher quota object behind.
	snapshot, err := runtime.inspect(context.Background())
	if err != nil {
		return fmt.Errorf("inspect voucher nftables state before deletion: %w", err)
	}

	updated := old
	updated.DeviceBindings = append([]DeviceBinding(nil), old.DeviceBindings...)
	if old.DataLimit > 0 {
		limit, err := voucherQuotaLimitBytes(old)
		if err != nil {
			return err
		}
		if !snapshot.TableExists {
			updated.DataUsedBytes = limit
		} else {
			name, err := nftQuotaName(old.ID)
			if err != nil {
				return err
			}
			quota, exists := snapshot.Quotas[name]
			if !exists {
				updated.DataUsedBytes = limit
			} else {
				if quota.UsedBytes > updated.DataUsedBytes {
					updated.DataUsedBytes = quota.UsedBytes
				}
				if quota.Exceeded && updated.DataUsedBytes < limit {
					updated.DataUsedBytes = limit
				}
			}
		}
	}

	if snapshot.TableExists {
		for _, binding := range updated.DeviceBindings {
			if strings.TrimSpace(binding.IP) == "" {
				continue
			}
			if _, err := normalizeNftClientIPv4(binding.IP); err != nil {
				return fmt.Errorf("voucher %d has invalid tracked client IP %q: %w", id, binding.IP, err)
			}
		}
	}

	for i := range updated.DeviceBindings {
		// Keep IP/MAC until the corresponding map/set elements are removed;
		// this also makes a failed cleanup safely retryable.
		updated.DeviceBindings[i].SessionToken = ""
		updated.DeviceBindings[i].UpdatedAt = time.Now().UTC()
	}

	// Persist the observed usage and revoked-session state before touching
	// nftables. If nftables cleanup fails, the record remains retryable.
	vouchersCache[index] = updated
	if err := saveVouchersLocked(); err != nil {
		vouchersCache[index] = old
		return fmt.Errorf("persist voucher deletion preparation: %w", err)
	}

	if snapshot.TableExists {
		name, err := nftQuotaName(old.ID)
		if err != nil {
			vouchersCache[index] = old
			return err
		}
		var commands strings.Builder
		seenIPs := make(map[string]bool)
		for _, binding := range updated.DeviceBindings {
			ip := strings.TrimSpace(binding.IP)
			if ip == "" || seenIPs[ip] {
				continue
			}
			seenIPs[ip] = true
			normalized, err := normalizeNftClientIPv4(ip)
			if err != nil {
				return fmt.Errorf("voucher %d has invalid tracked client IP %q: %w", id, ip, err)
			}
			fmt.Fprintf(&commands,
				"destroy element %s %s %s { %s }\n"+
					"destroy element %s %s %s { %s }\n",
				openLinkQuotaFamily, openLinkQuotaTable, openLinkQuotaMap, normalized,
				openLinkQuotaFamily, openLinkQuotaTable, openLinkClientSet, normalized,
			)
		}
		// Remove stale quota objects too, including those left by a previous
		// edit from a limited voucher to an unlimited voucher.
		fmt.Fprintf(&commands, "destroy quota %s %s %s\n",
			openLinkQuotaFamily, openLinkQuotaTable, name)
		if _, err := runtime.run(context.Background(), []string{"-f", "-"}, []byte(commands.String())); err != nil {
			return fmt.Errorf("remove voucher nftables state: %w", err)
		}
	}

	vouchersCache = append(vouchersCache[:index], vouchersCache[index+1:]...)
	if err := saveVouchersLocked(); err != nil {
		vouchersCache = append(vouchersCache, updated)
		// Restore the original ordering after appending the rollback record.
		for i := len(vouchersCache) - 1; i > index; i-- {
			vouchersCache[i], vouchersCache[i-1] = vouchersCache[i-1], vouchersCache[i]
		}
		return fmt.Errorf("persist voucher deletion: %w", err)
	}
	if err := appendVoucherAuditLocked("deleted", updated, &updated); err != nil {
		// Keep a retryable, revoked record if the permanent history could not
		// be written. Its session tokens are already cleared and quota removed.
		vouchersCache = append(vouchersCache, updated)
		for i := len(vouchersCache) - 1; i > index; i-- {
			vouchersCache[i], vouchersCache[i-1] = vouchersCache[i-1], vouchersCache[i]
		}
		if rollbackErr := saveVouchersLocked(); rollbackErr != nil {
			return fmt.Errorf("append voucher deletion audit event: %v; restore voucher record: %w", err, rollbackErr)
		}
		return fmt.Errorf("append voucher deletion audit event: %w", err)
	}
	return nil
}
