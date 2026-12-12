package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"time"
)

const maxAccessDataLimitMB int64 = 2147483647

var errProviderPassSessionCleanupPending = errors.New("previous provider-pass session cleanup is still pending")

func validateAccessQuotaClaim(claim AccessQuotaClaim) error {
	if claim.DataLimitMB < 0 || claim.DataLimitMB > maxAccessDataLimitMB {
		return errors.New("access data limit is outside the supported range")
	}
	if claim.DataLimitMB == 0 {
		if claim.DataUsedBytes != 0 || claim.IP != "" ||
			claim.SessionToken != "" || claim.QuotaName != "" {
			return errors.New("unlimited access claim must not contain quota or session state")
		}
		// MAC is retained as a secondary logical-device alias even when no
		// nft quota is configured. It is not quota enforcement state.
		if claim.MAC != "" {
			mac, err := canonicalOpenLinkClientMAC(claim.MAC)
			if err != nil || mac != claim.MAC {
				return errors.New("unlimited access claim has an invalid MAC identity alias")
			}
		}
		return nil
	}
	limitBytes, err := accessQuotaLimitBytes(claim.DataLimitMB)
	if err != nil {
		return err
	}
	if claim.DataUsedBytes > limitBytes {
		return errors.New("access quota usage exceeds its configured limit")
	}
	if claim.SessionToken == "" {
		if claim.IP != "" || claim.MAC != "" || claim.QuotaName != "" {
			return errors.New("inactive access quota claim contains session binding data")
		}
		return nil
	}
	if err := validateOpenLinkQuotaName(claim.QuotaName); err != nil {
		return err
	}
	if !strings.HasPrefix(claim.QuotaName, "olt_") &&
		!strings.HasPrefix(claim.QuotaName, "olp_") {
		return errors.New("access quota name has the wrong prefix")
	}
	ip, err := normalizeNftClientIPv4(claim.IP)
	if err != nil || ip != claim.IP {
		return errors.New("access quota claim has an invalid IPv4 address")
	}
	mac, err := net.ParseMAC(claim.MAC)
	if err != nil || len(mac) != 6 || strings.ToLower(mac.String()) != claim.MAC {
		return errors.New("access quota claim has an invalid MAC address")
	}
	if _, err := validateNDSClientToken(claim.SessionToken); err != nil {
		return err
	}
	return nil
}

// prepareAccessQuotaMapping installs a combined upload+download nftables
// quota before the client is authorized by OpenNDS. Its rollback removes both
// the IP mapping and the new quota if authorization or persistence fails.
func prepareAccessQuotaMapping(
	deviceHash string,
	client ndsClientInfo,
	quotaName string,
	limitMB int64,
) (AccessQuotaClaim, func() error, error) {
	if limitMB < 1 || limitMB > maxAccessDataLimitMB {
		return AccessQuotaClaim{}, nil, errors.New("access data limit must be between 1 and 2147483647 MB")
	}
	if err := validateFreeTrialDeviceHash(deviceHash); err != nil {
		return AccessQuotaClaim{}, nil, err
	}
	if err := validateOpenLinkQuotaName(quotaName); err != nil {
		return AccessQuotaClaim{}, nil, err
	}
	if _, err := validateNDSClientToken(client.Token); err != nil {
		return AccessQuotaClaim{}, nil, err
	}
	ip, err := normalizeNftClientIPv4(client.IP)
	if err != nil {
		return AccessQuotaClaim{}, nil, err
	}
	mac, err := net.ParseMAC(client.MAC)
	if err != nil || len(mac) != 6 {
		return AccessQuotaClaim{}, nil, errors.New("invalid OpenNDS client MAC")
	}
	limitBytes, err := accessQuotaLimitBytes(limitMB)
	if err != nil {
		return AccessQuotaClaim{}, nil, err
	}

	bridge, err := readOpenLinkVoucherBridge()
	if err != nil {
		return AccessQuotaClaim{}, nil, err
	}
	runtime := newNftRuntime()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := runtime.ensureAccessQuota(ctx, bridge, quotaName, limitBytes, 0); err != nil {
		return AccessQuotaClaim{}, nil, err
	}
	if err := runtime.ensureClientMappingForQuota(ctx, ip, quotaName); err != nil {
		_ = runtime.deleteAccessQuota(context.Background(), quotaName)
		return AccessQuotaClaim{}, nil, err
	}

	claim := AccessQuotaClaim{
		DataLimitMB:  limitMB,
		IP:           ip,
		MAC:          strings.ToLower(mac.String()),
		SessionToken: client.Token,
		QuotaName:    quotaName,
	}
	rollback := func() error {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		if err := runtime.removeClientMappingForQuota(cleanupCtx, ip, quotaName); err != nil {
			// Do not delete a quota or mapping if this IP has already been
			// reassigned to a different OpenLink session.
			return fmt.Errorf("remove access quota mapping (ownership check): %w", err)
		}
		if err := runtime.deleteAccessQuota(cleanupCtx, quotaName); err != nil {
			return fmt.Errorf("delete access quota: %w", err)
		}
		return nil
	}
	return claim, rollback, nil
}

// finalizeAccessNDSDeauth snapshots the combined nftables counter, removes
// its runtime mapping/quota, then clears the durable session binding. Keeping
// the binding until cleanup succeeds makes failed cleanup retryable. Missing
// counters fail closed.

// updateAccessQuotaSessionBinding records the authoritative current address
// for a still-authenticated OpenNDS token. It keeps the quota identity and
// counter unchanged while allowing DHCP address changes to be reconciled.
func updateAccessQuotaSessionBinding(
	kind string,
	index int,
	sessionToken string,
	client ndsClientInfo,
) (string, error) {
	if client.State != ndsStateAuthenticated {
		return "", errors.New("only an authenticated OpenNDS client can update an access quota binding")
	}
	if _, err := validateNDSClientToken(sessionToken); err != nil || client.Token != sessionToken {
		return "", errors.New("OpenNDS session token does not match the access quota binding")
	}
	ip, err := normalizeNftClientIPv4(client.IP)
	if err != nil {
		return "", err
	}
	mac, err := net.ParseMAC(client.MAC)
	if err != nil || len(mac) != 6 {
		return "", errors.New("OpenNDS returned an invalid MAC for access quota reconciliation")
	}
	macText := strings.ToLower(mac.String())

	dataMutex.Lock()
	defer dataMutex.Unlock()

	switch kind {
	case "trial":
		if index < 0 || index >= len(freeTrialClaimsCache) {
			return "", errors.New("Free Trial claim index is no longer valid")
		}
		previous := freeTrialClaimsCache[index]
		claim := &freeTrialClaimsCache[index]
		if claim.SessionToken != sessionToken {
			return "", errors.New("Free Trial session changed during startup reconciliation")
		}
		oldIP := claim.IP
		claim.IP = ip
		claim.MAC = macText
		if err := saveFreeTrialClaimsLocked(); err != nil {
			freeTrialClaimsCache[index] = previous
			return "", fmt.Errorf("persist reconciled Free Trial client address: %w", err)
		}
		return oldIP, nil
	case "provider-pass":
		if index < 0 || index >= len(providerPassClaimsCache) {
			return "", errors.New("Provider Pass claim index is no longer valid")
		}
		previous := providerPassClaimsCache[index]
		claim := &providerPassClaimsCache[index]
		if claim.SessionToken != sessionToken {
			return "", errors.New("Provider Pass session changed during startup reconciliation")
		}
		oldIP := claim.IP
		claim.IP = ip
		claim.MAC = macText
		if err := saveProviderPassClaimsLocked(); err != nil {
			providerPassClaimsCache[index] = previous
			return "", fmt.Errorf("persist reconciled Provider Pass client address: %w", err)
		}
		return oldIP, nil
	default:
		return "", errors.New("unknown access quota claim type")
	}
}

func initializeAccessQuotaRuntime() error {
	collectActive := func() []struct {
		kind  string
		index int
		claim AccessQuotaClaim
	} {
		dataMutex.RLock()
		defer dataMutex.RUnlock()
		var result []struct {
			kind  string
			index int
			claim AccessQuotaClaim
		}
		for i, claim := range freeTrialClaimsCache {
			if claim.DataLimitMB > 0 && claim.SessionToken != "" {
				result = append(result, struct {
					kind  string
					index int
					claim AccessQuotaClaim
				}{kind: "trial", index: i, claim: claim.AccessQuotaClaim})
			}
		}
		for i, claim := range providerPassClaimsCache {
			if claim.DataLimitMB > 0 && claim.SessionToken != "" {
				result = append(result, struct {
					kind  string
					index int
					claim AccessQuotaClaim
				}{kind: "provider-pass", index: i, claim: claim.AccessQuotaClaim})
			}
		}
		return result
	}

	active := collectActive()
	if len(active) == 0 {
		return nil
	}

	bridge, err := readOpenLinkVoucherBridge()
	if err != nil {
		return err
	}
	runtime := newNftRuntime()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	snapshot, err := runtime.inspect(ctx)
	if err != nil {
		return fmt.Errorf("inspect OpenLink access quota table at startup: %w", err)
	}

	// A mismatched counter cannot safely be edited in place. Deauthenticate
	// that session, persist its allowance as exhausted, and delete the old
	// identity quota through the same deauthentication finalizer.
	for _, item := range active {
		limit, limitErr := accessQuotaLimitBytes(item.claim.DataLimitMB)
		if limitErr != nil {
			return limitErr
		}
		if !snapshot.TableExists {
			continue
		}
		quota, exists := snapshot.Quotas[item.claim.QuotaName]
		if !exists || quota.LimitBytes == limit {
			continue
		}
		deauthOutput, deauthErr := runNDSCommand("/usr/bin/ndsctl", "deauth", item.claim.SessionToken)
		if deauthErr != nil || !ndsctlDeauthSucceeded(deauthOutput) {
			return fmt.Errorf(
				"could not confirm deauthentication for session with mismatched quota %s (output=%q, error=%v); retaining its durable quota binding",
				item.claim.QuotaName, strings.TrimSpace(string(deauthOutput)), deauthErr,
			)
		}
		if finalizeErr := finalizeAccessNDSDeauth(item.claim.SessionToken, runtime); finalizeErr != nil {
			return fmt.Errorf("finalize mismatched access quota %s: %w", item.claim.QuotaName, finalizeErr)
		}
	}

	active = collectActive()
	if len(active) == 0 {
		return nil
	}

	snapshot, err = runtime.inspect(ctx)
	if err != nil {
		return fmt.Errorf("reinspect OpenLink access quota table: %w", err)
	}

	// If a counter vanished while its OpenNDS session remained active, the
	// missing bytes cannot be reconstructed. Exhaust the allowance before
	// recreating its quota object and restoring the client mapping.
	changedTrial := false
	changedPass := false
	dataMutex.Lock()
	oldTrial := append([]FreeTrialClaim(nil), freeTrialClaimsCache...)
	oldPass := append([]ProviderPassClaim(nil), providerPassClaimsCache...)
	for i := range freeTrialClaimsCache {
		claim := &freeTrialClaimsCache[i]
		if claim.DataLimitMB <= 0 || claim.SessionToken == "" {
			continue
		}
		limit, limitErr := accessQuotaLimitBytes(claim.DataLimitMB)
		if limitErr != nil {
			dataMutex.Unlock()
			return limitErr
		}
		missing := !snapshot.TableExists
		if snapshot.TableExists {
			_, missing = snapshot.Quotas[claim.QuotaName]
		}
		if missing && claim.DataUsedBytes < limit {
			claim.DataUsedBytes = limit
			changedTrial = true
		}
	}
	for i := range providerPassClaimsCache {
		claim := &providerPassClaimsCache[i]
		if claim.DataLimitMB <= 0 || claim.SessionToken == "" {
			continue
		}
		limit, limitErr := accessQuotaLimitBytes(claim.DataLimitMB)
		if limitErr != nil {
			dataMutex.Unlock()
			return limitErr
		}
		missing := !snapshot.TableExists
		if snapshot.TableExists {
			_, missing = snapshot.Quotas[claim.QuotaName]
		}
		if missing && claim.DataUsedBytes < limit {
			claim.DataUsedBytes = limit
			changedPass = true
		}
	}
	if changedTrial {
		if err := saveFreeTrialClaimsLocked(); err != nil {
			freeTrialClaimsCache = oldTrial
			dataMutex.Unlock()
			return fmt.Errorf("persist fail-closed Free Trial quota recovery: %w", err)
		}
	}
	if changedPass {
		if err := saveProviderPassClaimsLocked(); err != nil {
			freeTrialClaimsCache = oldTrial
			providerPassClaimsCache = oldPass
			if changedTrial {
				_ = saveFreeTrialClaimsLocked()
			}
			dataMutex.Unlock()
			return fmt.Errorf("persist fail-closed Provider Pass quota recovery: %w", err)
		}
	}
	dataMutex.Unlock()

	active = collectActive()
	for _, item := range active {
		limit, limitErr := accessQuotaLimitBytes(item.claim.DataLimitMB)
		if limitErr != nil {
			return limitErr
		}
		if err := runtime.ensureAccessQuota(
			ctx, bridge, item.claim.QuotaName, limit, item.claim.DataUsedBytes,
		); err != nil {
			return fmt.Errorf("restore access quota %s: %w", item.claim.QuotaName, err)
		}

		client, resolveErr := resolveNDSClientAnyState(item.claim.SessionToken)
		if resolveErr == nil && client.Token == item.claim.SessionToken &&
			client.State == ndsStatePreauthenticated {
			// A preauthenticated session cannot access the Internet. Clear the
			// reservation only after this authoritative state has been observed.
			if err := finalizeAccessNDSDeauth(item.claim.SessionToken, runtime); err != nil {
				return fmt.Errorf("finalize preauthenticated access quota session: %w", err)
			}
			continue
		}

		if resolveErr == nil && client.Token == item.claim.SessionToken &&
			client.State == ndsStateAuthenticated {
			// The token is authoritative even if DHCP changed the client's IP.
			// Reconcile the map atomically to the address OpenNDS reports, then
			// persist that address before removing the previous mapping.
			if err := runtime.ensureClientMappingForQuota(
				ctx, client.IP, item.claim.QuotaName,
			); err != nil {
				deauthOutput, deauthErr := runNDSCommand(
					"/usr/bin/ndsctl", "deauth", item.claim.SessionToken,
				)
				if deauthErr == nil && ndsctlDeauthSucceeded(deauthOutput) {
					if finalizeErr := finalizeAccessNDSDeauth(item.claim.SessionToken, runtime); finalizeErr != nil {
						return fmt.Errorf("finalize access quota after mapping failure: %w", finalizeErr)
					}
					continue
				}
				return fmt.Errorf(
					"restore authenticated access quota mapping %s failed (%v); deauthentication was not confirmed (output=%q, error=%v), so the durable binding was retained",
					item.claim.QuotaName, err, strings.TrimSpace(string(deauthOutput)), deauthErr,
				)
			}

			oldIP, bindingErr := updateAccessQuotaSessionBinding(
				item.kind, item.index, item.claim.SessionToken, client,
			)
			if bindingErr != nil {
				return fmt.Errorf("persist current access quota session address: %w", bindingErr)
			}
			if oldIP != "" && oldIP != client.IP {
				if err := runtime.removeClientMappingForQuota(ctx, oldIP, item.claim.QuotaName); err != nil {
					// The new mapping and durable binding are already active. Keep
					// the stale old-IP element rather than risking quota loss.
					log.Printf("Could not remove stale access quota mapping for old IP %s: %v", oldIP, err)
				}
			}
			continue
		}

		// A failed json lookup is not proof that a session is gone (OpenNDS
		// may simply be busy or restarting). Deauthenticate by the exact stored
		// token and clear the record only after its affirmative response.
		deauthOutput, deauthErr := runNDSCommand(
			"/usr/bin/ndsctl", "deauth", item.claim.SessionToken,
		)
		if deauthErr == nil && ndsctlDeauthSucceeded(deauthOutput) {
			if err := finalizeAccessNDSDeauth(item.claim.SessionToken, runtime); err != nil {
				return fmt.Errorf("finalize deauthenticated access quota session: %w", err)
			}
			continue
		}

		// Deauth was inconclusive. Keep the durable token/quota binding and
		// install the saved-IP mapping idempotently as a best-effort guard.
		if err := runtime.ensureClientMappingForQuota(
			ctx, item.claim.IP, item.claim.QuotaName,
		); err != nil {
			return fmt.Errorf(
				"access quota session %s remains unresolved (json=%v, deauth output=%q error=%v) and its saved-IP mapping could not be restored: %w",
				item.claim.QuotaName, resolveErr, strings.TrimSpace(string(deauthOutput)), deauthErr, err,
			)
		}
		log.Printf(
			"Access quota session %s remains pending: OpenNDS state/deauthentication could not be confirmed; durable claim and saved-IP mapping retained",
			item.claim.QuotaName,
		)
	}
	return nil
}

func finalizeAccessNDSDeauth(sessionToken string, runtime *nftRuntime) error {
	if _, err := validateNDSClientToken(sessionToken); err != nil {
		return err
	}
	if runtime == nil {
		return errors.New("missing nft runtime")
	}

	dataMutex.Lock()
	defer dataMutex.Unlock()

	type match struct {
		kind  string
		index int
		claim AccessQuotaClaim
	}
	var found *match
	matches := 0

	for i, claim := range freeTrialClaimsCache {
		if claim.SessionToken == sessionToken {
			matches++
			found = &match{kind: "trial", index: i, claim: claim.AccessQuotaClaim}
		}
	}
	for i, claim := range providerPassClaimsCache {
		if claim.SessionToken == sessionToken {
			matches++
			found = &match{kind: "provider-pass", index: i, claim: claim.AccessQuotaClaim}
		}
	}
	if matches == 0 {
		return nil
	}
	if matches != 1 || found == nil {
		return errors.New("OpenLink session token matches multiple access quota claims")
	}

	old := found.claim
	updated := old
	quotaTableExists := false
	quotaExists := false
	if old.DataLimitMB > 0 {
		limitBytes, err := accessQuotaLimitBytes(old.DataLimitMB)
		if err != nil {
			return err
		}
		snapshot, inspectErr := runtime.inspect(context.Background())
		if inspectErr != nil {
			return fmt.Errorf("inspect access quota during deauthentication: %w", inspectErr)
		}
		quotaTableExists = snapshot.TableExists
		if !snapshot.TableExists {
			updated.DataUsedBytes = limitBytes
		} else if quota, ok := snapshot.Quotas[old.QuotaName]; !ok {
			updated.DataUsedBytes = limitBytes
		} else {
			quotaExists = true
			if quota.LimitBytes != limitBytes {
				updated.DataUsedBytes = limitBytes
			} else if quota.UsedBytes > updated.DataUsedBytes {
				updated.DataUsedBytes = quota.UsedBytes
			}
		}
		if updated.DataUsedBytes > limitBytes {
			updated.DataUsedBytes = limitBytes
		}
	}

	// Remove runtime state before clearing the durable binding. If either nft
	// operation fails, the persisted IP/token/quota fields remain available for
	// the next callback or startup recovery to retry safely.
	if old.DataLimitMB > 0 && quotaTableExists {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if old.IP != "" {
			if err := runtime.removeClientMappingForQuota(cleanupCtx, old.IP, old.QuotaName); err != nil {
				return fmt.Errorf("remove access quota mapping (ownership check): %w", err)
			}
		}
		if old.QuotaName != "" && quotaExists {
			if err := runtime.deleteAccessQuota(cleanupCtx, old.QuotaName); err != nil {
				return fmt.Errorf("delete completed access quota: %w", err)
			}
		}
	}

	updated.IP = ""
	updated.MAC = ""
	updated.SessionToken = ""
	updated.QuotaName = ""

	if found.kind == "trial" {
		previous := freeTrialClaimsCache[found.index]
		freeTrialClaimsCache[found.index].AccessQuotaClaim = updated
		if err := saveFreeTrialClaimsLocked(); err != nil {
			freeTrialClaimsCache[found.index] = previous
			return fmt.Errorf("persist Free Trial quota usage after nft cleanup: %w", err)
		}
	} else {
		previous := providerPassClaimsCache[found.index]
		providerPassClaimsCache[found.index].AccessQuotaClaim = updated
		if err := saveProviderPassClaimsLocked(); err != nil {
			providerPassClaimsCache[found.index] = previous
			return fmt.Errorf("persist Provider Pass quota usage after nft cleanup: %w", err)
		}
	}

	return nil
}
