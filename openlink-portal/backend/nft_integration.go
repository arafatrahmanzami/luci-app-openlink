package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

const defaultOpenLinkVoucherBridge = "br-voucher"

func cloneVoucherSlice(source []Voucher) []Voucher {
	result := make([]Voucher, len(source))
	copy(result, source)
	for i := range result {
		result[i].DeviceHashes = append([]string(nil), source[i].DeviceHashes...)
		result[i].DeviceBindings = append([]DeviceBinding(nil), source[i].DeviceBindings...)
	}
	return result
}

func readOpenLinkVoucherBridge() (string, error) {
	output, err := exec.Command(
		"uci", "-q", "get", "openlink.settings.interface",
	).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return defaultOpenLinkVoucherBridge, nil
		}
		return "", fmt.Errorf("read OpenLink voucher interface: %w", err)
	}

	bridge := strings.TrimSpace(string(output))
	if bridge == "" {
		return "", errors.New("OpenLink voucher interface is empty")
	}
	if err := validateNftBridgeName(bridge); err != nil {
		return "", err
	}
	return bridge, nil
}

var (
	voucherQuotaRecoveryErrMu sync.RWMutex
	voucherQuotaRecoveryErr   error
)

func setVoucherQuotaRecoveryError(err error) {
	voucherQuotaRecoveryErrMu.Lock()
	voucherQuotaRecoveryErr = err
	voucherQuotaRecoveryErrMu.Unlock()
}

func voucherQuotaRecoveryError() error {
	voucherQuotaRecoveryErrMu.RLock()
	defer voucherQuotaRecoveryErrMu.RUnlock()
	return voucherQuotaRecoveryErr
}

func initializeVoucherQuotaRuntime() error {
	bridge, err := readOpenLinkVoucherBridge()
	if err != nil {
		return err
	}

	dataMutex.RLock()
	vouchers := cloneVoucherSlice(vouchersCache)
	dataMutex.RUnlock()

	hasLimited := false
	for _, voucher := range vouchers {
		if voucher.DataLimit < 0 {
			return fmt.Errorf("voucher %d has a negative data limit", voucher.ID)
		}
		if voucher.DataLimit > 0 {
			hasLimited = true
		}
	}
	if !hasLimited {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	runtime := newNftRuntime()
	before, err := runtime.inspect(ctx)
	if err != nil {
		return fmt.Errorf("inspect OpenLink nft quota table at startup: %w", err)
	}

	// If a named kernel counter disappeared while a token or saved IP remains,
	// unknown usage cannot be reconstructed: exhaust that voucher.
	dataMutex.Lock()
	oldCache := cloneVoucherSlice(vouchersCache)
	changed := false
	for i := range vouchersCache {
		voucher := &vouchersCache[i]
		if voucher.DataLimit <= 0 {
			continue
		}

		active := false
		for _, binding := range voucher.DeviceBindings {
			if binding.SessionToken != "" || binding.IP != "" {
				active = true
				break
			}
		}
		if !active {
			continue
		}

		missing := !before.TableExists
		if before.TableExists {
			name, nameErr := nftQuotaName(voucher.ID)
			if nameErr != nil {
				vouchersCache = oldCache
				dataMutex.Unlock()
				return nameErr
			}
			_, exists := before.Quotas[name]
			missing = !exists
		}
		if !missing {
			continue
		}

		limit, limitErr := voucherQuotaLimitBytes(*voucher)
		if limitErr != nil {
			vouchersCache = oldCache
			dataMutex.Unlock()
			return limitErr
		}
		if voucher.DataUsedBytes < limit {
			voucher.DataUsedBytes = limit
			changed = true
		}
	}

	if changed {
		if err := saveVouchersLocked(); err != nil {
			vouchersCache = oldCache
			dataMutex.Unlock()
			return fmt.Errorf("persist fail-closed quota recovery: %w", err)
		}
	}
	vouchers = cloneVoucherSlice(vouchersCache)
	dataMutex.Unlock()

	if err := runtime.reconcileVoucherQuotas(ctx, vouchers, bridge); err != nil {
		return fmt.Errorf("reconcile OpenLink voucher quotas: %w", err)
	}

	return reconcileVoucherQuotaSessions(
		ctx,
		vouchers,
		runtime,
		resolveNDSClientAnyState,
		func(token string) ([]byte, error) {
			return runNDSCommand("/usr/bin/ndsctl", "deauth", token)
		},
		finalizeRecoveredVoucherNDSDeauth,
	)
}

// reconcileVoucherQuotaSessions restores a durable binding only after its
// exact OpenNDS token is confirmed. Mapping the current address precedes
// persisting a changed DHCP address; the old mapping is removed afterwards.
func reconcileVoucherQuotaSessions(
	ctx context.Context,
	vouchers []Voucher,
	runtime *nftRuntime,
	resolve func(string) (ndsClientInfo, error),
	deauth func(string) ([]byte, error),
	finalize func(string, *nftRuntime) error,
) error {
	if runtime == nil || resolve == nil || deauth == nil || finalize == nil {
		return errors.New("voucher quota recovery dependencies are incomplete")
	}

	hasLimited := false
	for _, voucher := range vouchers {
		if voucher.DataLimit < 0 {
			return fmt.Errorf("voucher %d has a negative data limit", voucher.ID)
		}
		if voucher.DataLimit > 0 {
			hasLimited = true
		}
	}
	if !hasLimited {
		return nil
	}

	snapshot, err := runtime.inspect(ctx)
	if err != nil {
		return fmt.Errorf("inspect voucher quotas before session recovery: %w", err)
	}
	if !snapshot.TableExists {
		return errors.New("OpenLink quota table is unavailable during session recovery")
	}

	for _, voucher := range vouchers {
		if voucher.DataLimit <= 0 {
			continue
		}

		name, err := nftQuotaName(voucher.ID)
		if err != nil {
			return err
		}
		quota, exists := snapshot.Quotas[name]
		limit, limitErr := voucherQuotaLimitBytes(voucher)
		if limitErr != nil {
			return limitErr
		}
		if !exists || quota.LimitBytes != limit {
			return fmt.Errorf("voucher %d quota is missing or mismatched after startup reconciliation", voucher.ID)
		}

		for _, binding := range voucher.DeviceBindings {
			token := strings.TrimSpace(binding.SessionToken)
			if token == "" {
				continue
			}

			client, resolveErr := resolve(token)
			if resolveErr != nil {
				if errors.Is(resolveErr, errNDSClientAbsent) {
					if err := finalize(token, runtime); err != nil {
						return fmt.Errorf("finalize confirmed-absent voucher session %d: %w", voucher.ID, err)
					}
					continue
				}
				output, deauthErr := deauth(token)
				if deauthErr == nil && ndsctlDeauthSucceeded(output) {
					if err := finalize(token, runtime); err != nil {
						return fmt.Errorf("finalize unresolved voucher session %d: %w", voucher.ID, err)
					}
					continue
				}
				if binding.IP == "" {
					return fmt.Errorf(
						"voucher %d session lookup and deauthentication failed without a saved IP (lookup=%v, deauth=%v)",
						voucher.ID, resolveErr, deauthErr,
					)
				}
				if err := runtime.ensureClientMappingForQuota(ctx, binding.IP, name); err != nil {
					return fmt.Errorf("voucher %d saved-IP mapping failed: %w", voucher.ID, err)
				}
				return fmt.Errorf(
					"voucher %d session state unknown; saved-IP mapping retained (lookup=%v, deauth=%v)",
					voucher.ID, resolveErr, deauthErr,
				)
			}

			if client.Token != token {
				return fmt.Errorf("voucher %d resolver returned a different session token", voucher.ID)
			}
			if client.State == ndsStatePreauthenticated {
				if err := finalize(token, runtime); err != nil {
					return fmt.Errorf("finalize captive voucher session %d: %w", voucher.ID, err)
				}
				continue
			}
			if client.State != ndsStateAuthenticated {
				return fmt.Errorf("voucher %d has unknown OpenNDS state %q", voucher.ID, client.State)
			}

			if err := runtime.ensureClientMappingForQuota(ctx, client.IP, name); err != nil {
				output, deauthErr := deauth(token)
				if deauthErr == nil && ndsctlDeauthSucceeded(output) {
					if err := finalize(token, runtime); err != nil {
						return fmt.Errorf("finalize voucher %d after mapping failure: %w", voucher.ID, err)
					}
					continue
				}
				if binding.IP != "" {
					if fallbackErr := runtime.ensureClientMappingForQuota(ctx, binding.IP, name); fallbackErr != nil {
						return fmt.Errorf("voucher %d current and saved-IP maps failed: %w", voucher.ID, fallbackErr)
					}
				}
				return fmt.Errorf(
					"voucher %d current-IP map failed (%v); deauth unconfirmed (output=%q, error=%v)",
					voucher.ID, err, strings.TrimSpace(string(output)), deauthErr,
				)
			}

			oldIP := binding.IP
			if oldIP != client.IP || (binding.MAC != "" && !strings.EqualFold(binding.MAC, client.MAC)) {
				dataMutex.Lock()
				voucherIndex, bindingIndex, matches := -1, -1, 0
				for i := range vouchersCache {
					for j := range vouchersCache[i].DeviceBindings {
						current := vouchersCache[i].DeviceBindings[j]
						if current.SessionToken == token {
							matches++
							if vouchersCache[i].ID == voucher.ID && current.DeviceHash == binding.DeviceHash {
								voucherIndex, bindingIndex = i, j
							}
						}
					}
				}
				if matches != 1 || voucherIndex < 0 || bindingIndex < 0 {
					dataMutex.Unlock()
					return fmt.Errorf("voucher %d token no longer identifies exactly one durable binding", voucher.ID)
				}

				previous := vouchersCache[voucherIndex]
				updated := previous
				updated.DeviceBindings = append([]DeviceBinding(nil), previous.DeviceBindings...)
				updated.DeviceBindings[bindingIndex].IP = client.IP
				updated.DeviceBindings[bindingIndex].MAC = strings.ToLower(client.MAC)
				updated.DeviceBindings[bindingIndex].UpdatedAt = time.Now().UTC()
				vouchersCache[voucherIndex] = updated

				if err := saveVouchersLocked(); err != nil {
					vouchersCache[voucherIndex] = previous
					dataMutex.Unlock()

					output, deauthErr := deauth(token)
					if deauthErr == nil && ndsctlDeauthSucceeded(output) {
						if client.IP != oldIP {
							if cleanupErr := runtime.removeClientMappingForQuota(ctx, client.IP, name); cleanupErr != nil {
								return fmt.Errorf("remove new IP map after deauth: %w", cleanupErr)
							}
						}
						if finalErr := finalize(token, runtime); finalErr != nil {
							return fmt.Errorf("finalize voucher %d after persistence failure: %w", voucher.ID, finalErr)
						}
						continue
					}
					return fmt.Errorf(
						"voucher %d new-IP map active but binding persistence failed; deauth unconfirmed: %v",
						voucher.ID, err,
					)
				}
				dataMutex.Unlock()

				if oldIP != "" && oldIP != client.IP {
					if err := runtime.removeClientMappingForQuota(ctx, oldIP, name); err != nil {
						return fmt.Errorf("remove stale voucher %d old-IP map: %w", voucher.ID, err)
					}
				}
			}

			if quota.Exceeded {
				output, deauthErr := deauth(token)
				if deauthErr != nil || !ndsctlDeauthSucceeded(output) {
					return fmt.Errorf(
						"voucher %d exhausted but deauth unconfirmed (output=%q, error=%v)",
						voucher.ID, strings.TrimSpace(string(output)), deauthErr,
					)
				}
				if err := finalize(token, runtime); err != nil {
					return fmt.Errorf("finalize exhausted voucher %d session: %w", voucher.ID, err)
				}
			}
		}
	}
	return nil
}

func requireVoucherQuotaAvailable(
	voucher Voucher,
	runtime *nftRuntime,
) error {
	limit, err := voucherQuotaLimitBytes(voucher)
	if err != nil {
		return err
	}
	if limit == 0 {
		return nil
	}

	snapshot, err := runtime.inspect(context.Background())
	if err != nil {
		return err
	}
	if !snapshot.TableExists {
		return errors.New("OpenLink nft quota table does not exist")
	}

	name, err := nftQuotaName(voucher.ID)
	if err != nil {
		return err
	}
	quota, ok := snapshot.Quotas[name]
	if !ok {
		return fmt.Errorf("OpenLink quota %s does not exist", name)
	}
	if quota.LimitBytes != limit {
		return fmt.Errorf(
			"OpenLink quota %s limit mismatch: kernel=%d, configured=%d; refusing authorization",
			name, quota.LimitBytes, limit,
		)
	}
	if quota.Exceeded {
		return fmt.Errorf("OpenLink quota %s is exhausted", name)
	}
	return nil
}

func prepareVoucherQuotaMapping(
	voucher Voucher,
	deviceHash string,
	newIP string,
) (func() error, error) {
	return prepareVoucherQuotaMappingWithRuntime(
		voucher, deviceHash, newIP, newNftRuntime(),
	)
}

func prepareVoucherQuotaMappingWithRuntime(
	voucher Voucher,
	deviceHash string,
	newIP string,
	runtime *nftRuntime,
) (func() error, error) {
	if voucher.DataLimit < 0 {
		return nil, errors.New("voucher data limit cannot be negative")
	}
	if voucher.DataLimit == 0 {
		return nil, nil
	}
	if runtime == nil {
		return nil, errors.New("missing nft runtime")
	}
	if err := requireVoucherQuotaAvailable(voucher, runtime); err != nil {
		return nil, err
	}

	oldIP := ""
	for _, binding := range voucher.DeviceBindings {
		if binding.DeviceHash == deviceHash &&
			binding.SessionToken != "" &&
			binding.IP != "" {
			oldIP = binding.IP
			break
		}
	}

	if oldIP == newIP {
		// The existing session mapping is retained. The startup recovery
		// path restores it if the kernel table had disappeared.
		return nil, nil
	}

	quotaName, err := nftQuotaName(voucher.ID)
	if err != nil {
		return nil, err
	}
	if oldIP != "" {
		if err := runtime.moveClientMappingForQuota(
			context.Background(), oldIP, newIP, quotaName,
		); err != nil {
			// The previous mapping may have disappeared while the portal
			// server was restarting. Restore only an unmapped address or one
			// already owned by this same voucher; never replace another quota.
			if addErr := runtime.ensureClientMappingForQuota(
				context.Background(), newIP, quotaName,
			); addErr != nil {
				return nil, fmt.Errorf("move mapping failed (%v); add/reconcile new mapping failed: %w",
					err, addErr)
			}
			return func() error {
				return runtime.removeClientMappingForQuota(context.Background(), newIP, quotaName)
			}, nil
		}
		return func() error {
			return runtime.moveClientMappingForQuota(
				context.Background(), newIP, oldIP, quotaName,
			)
		}, nil
	}

	if err := runtime.ensureClientMappingForQuota(
		context.Background(), newIP, quotaName,
	); err != nil {
		return nil, err
	}
	return func() error {
		return runtime.removeClientMappingForQuota(context.Background(), newIP, quotaName)
	}, nil
}

func finalizeVoucherNDSDeauth(
	sessionToken string,
	runtime *nftRuntime,
) error {
	if _, err := validateNDSClientToken(sessionToken); err != nil {
		return err
	}
	if runtime == nil {
		return errors.New("missing nft runtime")
	}

	dataMutex.Lock()
	defer dataMutex.Unlock()

	voucherIndex, bindingIndex := -1, -1
	matches := 0
	for i := range vouchersCache {
		for j := range vouchersCache[i].DeviceBindings {
			if vouchersCache[i].DeviceBindings[j].SessionToken == sessionToken {
				voucherIndex, bindingIndex = i, j
				matches++
			}
		}
	}
	if matches == 0 {
		return nil
	}
	if matches != 1 {
		return errors.New("OpenNDS session token matches multiple voucher bindings")
	}

	old := vouchersCache[voucherIndex]
	binding := old.DeviceBindings[bindingIndex]
	updated := old
	updated.DeviceBindings = append([]DeviceBinding(nil), old.DeviceBindings...)

	// Only data-limited vouchers receive NFT client mappings. Keep the
	// unlimited-voucher deauthentication path free of nft subprocesses.
	var snapshot nftRuntimeSnapshot
	if old.DataLimit > 0 {
		var err error
		snapshot, err = runtime.inspect(context.Background())
		if err != nil {
			return fmt.Errorf("inspect voucher quota state during deauthentication: %w", err)
		}
	}

	if old.DataLimit > 0 {
		limit, err := voucherQuotaLimitBytes(old)
		if err != nil {
			return err
		}

		if !snapshot.TableExists {
			// Preserve the existing fail-closed recovery policy when the
			// kernel counter disappeared while this session was active.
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

	if old.DataLimit > 0 && snapshot.TableExists && binding.IP != "" {
		quotaName, err := nftQuotaName(old.ID)
		if err != nil {
			return err
		}
		if err := runtime.removeClientMappingForQuota(
			context.Background(), binding.IP, quotaName,
		); err != nil {
			return fmt.Errorf("remove owned deauthenticated voucher IP mapping: %w", err)
		}
	}

	updated.DeviceBindings[bindingIndex].IP = ""
	updated.DeviceBindings[bindingIndex].MAC = ""
	updated.DeviceBindings[bindingIndex].SessionToken = ""
	updated.DeviceBindings[bindingIndex].UpdatedAt = time.Now().UTC()

	vouchersCache[voucherIndex] = updated
	if err := saveVouchersLocked(); err != nil {
		vouchersCache[voucherIndex] = old
		return fmt.Errorf("persist deauthenticated voucher session: %w", err)
	}
	return nil
}

func isLoopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func ndsDeauthHandler(w http.ResponseWriter, r *http.Request) {
	ndsDeauthHandlerWithFinalize(w, r, func(token string) error {
		incomingText := strings.TrimSpace(r.PostFormValue("incoming"))
		outgoingText := strings.TrimSpace(r.PostFormValue("outgoing"))
		hasCounters := incomingText != "" && outgoingText != ""
		var incoming, outgoing uint64
		if (incomingText == "") != (outgoingText == "") {
			return errors.New("OpenNDS deauthentication callback supplied only one byte counter")
		}
		if hasCounters {
			var err error
			incoming, err = strconv.ParseUint(incomingText, 10, 64)
			if err != nil {
				return errors.New("invalid OpenNDS incoming byte counter")
			}
			outgoing, err = strconv.ParseUint(outgoingText, 10, 64)
			if err != nil {
				return errors.New("invalid OpenNDS outgoing byte counter")
			}
		}
		custom := strings.TrimSpace(r.PostFormValue("custom"))
		mac := strings.TrimSpace(r.PostFormValue("mac"))
		reason := strings.TrimSpace(r.PostFormValue("method"))
		sessionStart := strings.TrimSpace(r.PostFormValue("session_start"))
		sessionEnd := strings.TrimSpace(r.PostFormValue("session_end"))
		if err := recordOpenNDSDeauthUsage(
			token, mac, incomingText, outgoingText, sessionStart, sessionEnd,
			reason, custom, time.Now().UTC(),
		); err != nil {
			// Device history is observational, not an access-control ledger.
			// Preserve the callback data even when recurring quota settlement
			// later needs recovery; never block deauthentication cleanup.
			log.Printf("OpenLink device usage history unavailable for deauthenticated session: %v", err)
		}
		if err := settleVoucherPeriodQuotaDeauth(token, incoming, outgoing, hasCounters, custom); err != nil {
			// Preserve the voucher binding and lifetime nft mapping when recurring
			// accounting is uncertain. Access-pass cleanup is independent and safe.
			if accessErr := finalizeAccessNDSDeauth(token, newNftRuntime()); accessErr != nil {
				return fmt.Errorf("settle recurring voucher quota: %v; finalize access quota: %w", err, accessErr)
			}
			return fmt.Errorf("settle recurring voucher quota: %w", err)
		}
		runtime := newNftRuntime()
		if err := finalizeVoucherNDSDeauth(token, runtime); err != nil {
			return err
		}
		if err := finalizeAccessNDSDeauth(token, runtime); err != nil {
			return err
		}
		if voucherPeriodQuotaRecoveryError() != nil {
			vouchers, err := getVouchers()
			if err != nil {
				setVoucherPeriodQuotaRecoveryError(fmt.Errorf("reload vouchers after deauthentication recovery: %w", err))
			} else {
				setVoucherPeriodQuotaRecoveryError(recoverVoucherPeriodQuotaSessions(vouchers))
			}
		}
		return nil
	})
}

func ndsDeauthHandlerWithFinalize(
	w http.ResponseWriter,
	r *http.Request,
	finalize func(string) error,
) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if !isLoopbackRequest(r) {
		http.Error(w, "loopback only", http.StatusForbidden)
		return
	}
	if finalize == nil {
		http.Error(w, "cleanup unavailable", http.StatusInternalServerError)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	// Accept the token only from the POST body, never from a URL query.
	token := strings.TrimSpace(r.PostFormValue("token"))
	if _, err := validateNDSClientToken(token); err != nil {
		http.Error(w, "invalid session token", http.StatusBadRequest)
		return
	}
	if err := finalize(token); err != nil {
		log.Printf("OpenLink voucher deauthentication cleanup failed: %v", err)
		http.Error(w, "session cleanup failed", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
