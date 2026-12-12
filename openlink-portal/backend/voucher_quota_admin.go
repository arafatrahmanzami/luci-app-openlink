package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	errVoucherHasActiveClients = errors.New("voucher has active client bindings or NFT mappings")
	errVoucherCodeExists       = errors.New("voucher code already exists")
	errVoucherCodeGeneration   = errors.New("could not generate a unique voucher code")
)

const voucherCodeGenerationAttempts = 10
const maxVoucherConcurrentDevices = 16

func validateVoucherIdleTimeout(minutes int) error {
	if minutes < 0 || minutes > maxNDSIdleTimeoutMinutes {
		return fmt.Errorf("voucher idle timeout must be between 0 and %d minutes", maxNDSIdleTimeoutMinutes)
	}
	return nil
}

func validateVoucherDevicePolicy(reusable bool, maxDevices int) error {
	if maxDevices < 1 || maxDevices > maxVoucherConcurrentDevices {
		return fmt.Errorf("voucher concurrent device limit must be between 1 and %d", maxVoucherConcurrentDevices)
	}
	if !reusable && maxDevices != 1 {
		return errors.New("single-use vouchers must have a concurrent device limit of 1")
	}
	return nil
}

// voucherCodeExistsLocked must only be called while dataMutex is held.
func voucherCodeExistsLocked(code string) bool {
	for _, existing := range vouchersCache {
		if existing.Code == code {
			return true
		}
	}
	return false
}

// generateUniqueVoucherCodeLocked must only be called while dataMutex is held.
func generateUniqueVoucherCodeLocked(generate func() (string, error)) (string, error) {
	if generate == nil {
		return "", errVoucherCodeGeneration
	}
	for attempt := 0; attempt < voucherCodeGenerationAttempts; attempt++ {
		code, err := generate()
		if err != nil {
			return "", fmt.Errorf("generate voucher code: %w", err)
		}
		if strings.TrimSpace(code) == "" || voucherCodeExistsLocked(code) {
			continue
		}
		return code, nil
	}
	return "", errVoucherCodeGeneration
}

// voucherHasLiveBinding treats either field as evidence that a client may
// still be authorized. Requiring both fields to be populated would miss
// partially persisted session state and could reset an active quota.
func voucherHasLiveBinding(v Voucher) bool {
	for _, binding := range v.DeviceBindings {
		if strings.TrimSpace(binding.IP) != "" || strings.TrimSpace(binding.SessionToken) != "" {
			return true
		}
	}
	return false
}

// quotaMapReferences checks the actual kernel map, rather than assuming the
// database binding list is complete. A quota must not be replaced or removed
// while any IP still references it.
func (r *nftRuntime) quotaMapReferences(ctx context.Context, quotaName string) (bool, error) {
	if quotaName == "" || !strings.HasPrefix(quotaName, "olq_") {
		return false, errors.New("invalid OpenLink quota name")
	}
	data, err := r.run(ctx, []string{
		"-j", "list", "map", openLinkQuotaFamily,
		openLinkQuotaTable, openLinkQuotaMap,
	}, nil)
	if err != nil {
		return false, fmt.Errorf("inspect OpenLink client quota map: %w", err)
	}

	var document struct {
		Nftables []map[string]json.RawMessage `json:"nftables"`
	}
	if len(data) == 0 || len(data) > nftRuntimeMaxOutput {
		return false, errors.New("invalid OpenLink client quota map JSON size")
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return false, fmt.Errorf("decode OpenLink client quota map: %w", err)
	}
	if document.Nftables == nil {
		return false, errors.New("OpenLink client quota map response has no nftables array")
	}

	found := false
	for _, item := range document.Nftables {
		raw, ok := item["map"]
		if !ok {
			continue
		}
		var record struct {
			Family string            `json:"family"`
			Table  string            `json:"table"`
			Name   string            `json:"name"`
			Elem   []json.RawMessage `json:"elem"`
		}
		if err := json.Unmarshal(raw, &record); err != nil {
			return false, fmt.Errorf("decode OpenLink client quota map record: %w", err)
		}
		if record.Family != openLinkQuotaFamily ||
			record.Table != openLinkQuotaTable ||
			record.Name != openLinkQuotaMap {
			continue
		}
		if found {
			return false, errors.New("duplicate OpenLink client quota map records")
		}
		found = true
		for _, element := range record.Elem {
			var pair []json.RawMessage
			if err := json.Unmarshal(element, &pair); err != nil || len(pair) != 2 {
				return false, fmt.Errorf("invalid OpenLink client quota map element: %s", string(element))
			}
			var value string
			if err := json.Unmarshal(pair[1], &value); err != nil {
				// Some nft JSON versions wrap set/map values in an elem.val object.
				var wrapped struct {
					Elem struct {
						Value string `json:"val"`
					} `json:"elem"`
				}
				if wrappedErr := json.Unmarshal(pair[1], &wrapped); wrappedErr != nil || wrapped.Elem.Value == "" {
					return false, fmt.Errorf("invalid quota value in OpenLink client map: %s", string(pair[1]))
				}
				value = wrapped.Elem.Value
			}
			if value == quotaName {
				return true, nil
			}
		}
	}
	if !found {
		return false, errors.New("OpenLink client quota map was not found")
	}
	return false, nil
}

// syncVoucherQuota changes only one named quota. Existing usage is treated as
// a high-water mark: max(database usage, current kernel usage). Because nft
// has no in-place named-quota limit update, replacement is permitted only
// after proving that neither the database nor the kernel map has live clients
// attached to this voucher.
func (r *nftRuntime) syncVoucherQuota(
	ctx context.Context,
	voucher Voucher,
	allVouchers []Voucher,
	bridge string,
) (uint64, error) {
	if r == nil {
		return 0, errors.New("missing nft runtime")
	}
	if voucher.ID <= 0 {
		return 0, errors.New("voucher ID must be positive")
	}
	limit, err := voucherQuotaLimitBytes(voucher)
	if err != nil {
		return 0, err
	}
	name, err := nftQuotaName(voucher.ID)
	if err != nil {
		return 0, err
	}
	used := voucher.DataUsedBytes

	snapshot, err := r.inspect(ctx)
	if err != nil {
		return used, err
	}
	if !snapshot.TableExists {
		if limit == 0 {
			return used, nil
		}
		for _, candidate := range allVouchers {
			if candidate.DataLimit > 0 && voucherHasLiveBinding(candidate) {
				return used, fmt.Errorf("%w: cannot rebuild missing OpenLink quota table while voucher %d has active client state", errVoucherHasActiveClients, candidate.ID)
			}
		}
		if bridge == "" {
			bridge, err = readOpenLinkVoucherBridge()
			if err != nil {
				return used, fmt.Errorf("read voucher interface for quota bootstrap: %w", err)
			}
		}
		if err := validateNftBridgeName(bridge); err != nil {
			return used, err
		}
		script, err := buildNftQuotaBootstrap(allVouchers, bridge)
		if err != nil {
			return used, err
		}
		if script == "" {
			return used, errors.New("limited vouchers produced an empty nft bootstrap")
		}
		if _, err := r.run(ctx, []string{"-f", "-"}, []byte(script)); err != nil {
			return used, fmt.Errorf("create OpenLink quota table: %w", err)
		}
		verified, err := r.inspect(ctx)
		if err != nil {
			return used, fmt.Errorf("verify created OpenLink quota table: %w", err)
		}
		if !verified.TableExists {
			return used, errors.New("OpenLink quota table was not created")
		}
		quota, ok := verified.Quotas[name]
		if !ok || quota.LimitBytes != limit {
			return used, fmt.Errorf("new OpenLink quota %s failed verification", name)
		}
		if quota.UsedBytes > used {
			used = quota.UsedBytes
		}
		return used, nil
	}

	mapped, err := r.quotaMapReferences(ctx, name)
	if err != nil {
		return used, err
	}
	if mapped {
		return used, fmt.Errorf("%w: quota %s is still referenced by client IP mappings", errVoucherHasActiveClients, name)
	}

	current, exists := snapshot.Quotas[name]
	if exists && current.UsedBytes > used {
		used = current.UsedBytes
	}

	var script strings.Builder
	if limit == 0 {
		if exists {
			fmt.Fprintf(&script, "destroy quota %s %s %s\n",
				openLinkQuotaFamily, openLinkQuotaTable, name)
		}
	} else {
		needsReplace := !exists || current.LimitBytes != limit || current.UsedBytes < used
		if needsReplace {
			if exists {
				fmt.Fprintf(&script, "destroy quota %s %s %s\n",
					openLinkQuotaFamily, openLinkQuotaTable, name)
			}
			fmt.Fprintf(&script,
				"add quota %s %s %s { until %d bytes used %d bytes; }\n",
				openLinkQuotaFamily, openLinkQuotaTable, name, limit, used,
			)
		}
	}

	if script.Len() != 0 {
		if _, err := r.run(ctx, []string{"-f", "-"}, []byte(script.String())); err != nil {
			return used, fmt.Errorf("synchronize OpenLink voucher quota %s: %w", name, err)
		}
	}

	verified, err := r.inspect(ctx)
	if err != nil {
		return used, fmt.Errorf("verify OpenLink voucher quota %s: %w", name, err)
	}
	actual, exists := verified.Quotas[name]
	if limit == 0 {
		if exists {
			return used, fmt.Errorf("OpenLink quota %s still exists after removal", name)
		}
		return used, nil
	}
	if !exists || actual.LimitBytes != limit {
		return used, fmt.Errorf("OpenLink quota %s does not match requested limit", name)
	}
	if actual.UsedBytes > used {
		used = actual.UsedBytes
	}
	return used, nil
}

// addVoucherWithQuota creates the kernel quota before making a limited
// voucher visible in the database. If persistence fails, any quota object
// remains unreferenced by clients; a retry preserves its current counter.
func addVoucherWithQuota(voucher Voucher, runtime *nftRuntime, bridge string) (Voucher, error) {
	// Redemption trims submitted codes, so store custom codes in the same canonical form.
	voucher.Code = strings.TrimSpace(voucher.Code)
	if voucher.Duration <= 0 {
		return Voucher{}, errors.New("duration must be greater than zero")
	}
	if err := validateVoucherBDTPrice(voucher.Price); err != nil {
		return Voucher{}, err
	}
	if voucher.DataLimit < 0 {
		return Voucher{}, errors.New("data limit cannot be negative")
	}
	if voucher.MaxDevices == 0 {
		voucher.MaxDevices = 1
	}
	if err := validateVoucherDevicePolicy(voucher.IsReusable, voucher.MaxDevices); err != nil {
		return Voucher{}, err
	}
	if err := validateVoucherSpeedLimits(voucher); err != nil {
		return Voucher{}, err
	}
	if err := validateVoucherIdleTimeout(voucher.IdleTimeout); err != nil {
		return Voucher{}, err
	}
	if err := validateVoucherPeriodQuotaPolicy(voucher); err != nil {
		return Voucher{}, err
	}
	if voucher.PaymentOrderID != "" && !validPaymentOrderID(voucher.PaymentOrderID) {
		return Voucher{}, errors.New("invalid payment order link")
	}
	if voucher.ManualPaymentRequestID != "" && !validPaymentOrderID(voucher.ManualPaymentRequestID) {
		return Voucher{}, errors.New("invalid manual payment request link")
	}

	dataMutex.Lock()
	defer dataMutex.Unlock()

	if voucher.ManualPaymentRequestID != "" {
		for _, existing := range vouchersCache {
			if existing.ManualPaymentRequestID == voucher.ManualPaymentRequestID {
				return Voucher{}, errors.New("manual payment request already has a voucher")
			}
		}
	}

	// Code generation and duplicate checking share the database lock.
	if strings.TrimSpace(voucher.Code) == "" {
		code, err := generateUniqueVoucherCodeLocked(generateVoucherCode)
		if err != nil {
			return Voucher{}, err
		}
		voucher.Code = code
	}
	if voucherCodeExistsLocked(voucher.Code) {
		return Voucher{}, errVoucherCodeExists
	}
	if voucher.PaymentOrderID != "" {
		for _, existing := range vouchersCache {
			if existing.PaymentOrderID == voucher.PaymentOrderID {
				return Voucher{}, errors.New("payment order already has a voucher")
			}
		}
	}
	if voucher.Name == "" {
		voucher.Name = voucher.Code
	}
	if runtime == nil {
		return Voucher{}, errors.New("missing nft runtime")
	}

	nextID, err := nextVoucherIDLocked()
	if err != nil {
		return Voucher{}, fmt.Errorf("allocate voucher ID: %w", err)
	}
	voucher.ID = nextID
	if voucher.CreatedAt.IsZero() {
		voucher.CreatedAt = time.Now().UTC()
	}

	if voucher.DataLimit > 0 {
		all := append(append([]Voucher(nil), vouchersCache...), voucher)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		used, err := runtime.syncVoucherQuota(ctx, voucher, all, bridge)
		if err != nil {
			return Voucher{}, fmt.Errorf("prepare data quota for new voucher: %w", err)
		}
		voucher.DataUsedBytes = used
	}

	oldCache := append([]Voucher(nil), vouchersCache...)
	vouchersCache = append(vouchersCache, voucher)
	if err := saveVouchersLocked(); err != nil {
		vouchersCache = oldCache
		return Voucher{}, fmt.Errorf("persist new voucher: %w", err)
	}
	if err := appendVoucherAuditLocked("created", voucher, nil); err != nil {
		vouchersCache = oldCache
		if rollbackErr := saveVouchersLocked(); rollbackErr != nil {
			return Voucher{}, fmt.Errorf("append voucher audit event: %v; roll back voucher database: %w", err, rollbackErr)
		}
		if voucher.DataLimit > 0 {
			orphan := voucher
			orphan.DataLimit = 0
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			_, cleanupErr := runtime.syncVoucherQuota(cleanupCtx, orphan, oldCache, bridge)
			cancel()
			if cleanupErr != nil {
				return Voucher{}, fmt.Errorf("append voucher audit event: %v; roll back voucher quota: %w", err, cleanupErr)
			}
		}
		return Voucher{}, fmt.Errorf("append voucher audit event: %w", err)
	}
	return voucher, nil
}

// updateVoucherWithQuota keeps the database and kernel quota in step. A
// limit change is rejected while the voucher has tracked session state or
// mapped client IPs; callers can retry after those sessions are disconnected.
func updateVoucherWithQuota(
	id int,
	code, name string,
	duration int,
	price float64,
	dataLimit int,
	reusable bool,
	runtime *nftRuntime,
	bridge string,
) (Voucher, error) {
	uploadLimit, downloadLimit := 0, 0
	dataMutex.RLock()
	for _, current := range vouchersCache {
		if current.ID == id {
			uploadLimit = current.UploadLimit
			downloadLimit = current.DownloadLimit
			break
		}
	}
	dataMutex.RUnlock()
	return updateVoucherWithQuotaAndRates(
		id, code, name, duration, price, dataLimit,
		uploadLimit, downloadLimit, reusable, runtime, bridge,
	)
}

func updateVoucherWithQuotaAndRates(
	id int,
	code, name string,
	duration int,
	price float64,
	dataLimit int,
	uploadLimit, downloadLimit int,
	reusable bool,
	runtime *nftRuntime,
	bridge string,
) (Voucher, error) {
	return updateVoucherWithQuotaRatesAndDevices(
		id, code, name, duration, price, dataLimit, uploadLimit, downloadLimit,
		reusable, 0, runtime, bridge,
	)
}

func updateVoucherWithQuotaRatesAndDevices(
	id int,
	code, name string,
	duration int,
	price float64,
	dataLimit int,
	uploadLimit, downloadLimit int,
	reusable bool,
	maxDevices int,
	runtime *nftRuntime,
	bridge string,
) (Voucher, error) {
	return updateVoucherWithQuotaRatesDevicesAndIdleTimeout(
		id, code, name, duration, price, dataLimit, uploadLimit, downloadLimit,
		reusable, maxDevices, -1, runtime, bridge,
	)
}

// updateVoucherWithQuotaRatesDevicesAndIdleTimeout changes the timeout policy
// in the existing database, nft-quota and audit transaction. -1 preserves it.
func updateVoucherWithQuotaRatesDevicesAndIdleTimeout(
	id int,
	code, name string,
	duration int,
	price float64,
	dataLimit int,
	uploadLimit, downloadLimit int,
	reusable bool,
	maxDevices int,
	idleTimeout int,
	runtime *nftRuntime,
	bridge string,
) (Voucher, error) {
	return updateVoucherWithQuotaRatesDevicesIdleAndRecurring(
		id, code, name, duration, price, dataLimit, uploadLimit, downloadLimit,
		reusable, maxDevices, idleTimeout, -1, -1, -1, -1, nil, runtime, bridge,
	)
}

func updateVoucherWithQuotaRatesDevicesIdleAndRecurring(
	id int,
	code, name string,
	duration int,
	price float64,
	dataLimit int,
	uploadLimit, downloadLimit int,
	reusable bool,
	maxDevices int,
	idleTimeout int,
	dailyUploadLimitMB, dailyDownloadLimitMB, monthlyUploadLimitMB, monthlyDownloadLimitMB int,
	quotaTimezone *string,
	runtime *nftRuntime,
	bridge string,
) (Voucher, error) {
	code = strings.TrimSpace(code)
	dataMutex.Lock()
	defer dataMutex.Unlock()

	if duration <= 0 {
		return Voucher{}, errors.New("duration must be greater than zero")
	}
	if dataLimit < 0 {
		return Voucher{}, errors.New("data limit cannot be negative")
	}
	if err := validateVoucherSpeedLimits(Voucher{
		UploadLimit:   uploadLimit,
		DownloadLimit: downloadLimit,
	}); err != nil {
		return Voucher{}, err
	}
	if idleTimeout < -1 || idleTimeout > maxNDSIdleTimeoutMinutes {
		return Voucher{}, fmt.Errorf("voucher idle timeout must be between 0 and %d minutes", maxNDSIdleTimeoutMinutes)
	}
	if err := validateVoucherBDTPrice(price); err != nil {
		return Voucher{}, err
	}
	index := -1
	for i := range vouchersCache {
		if vouchersCache[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return Voucher{}, errVoucherNotFound
	}
	if code != "" {
		for i := range vouchersCache {
			if i != index && vouchersCache[i].Code == code {
				return Voucher{}, errors.New("voucher code already exists")
			}
		}
	}

	old := vouchersCache[index]
	if maxDevices == 0 {
		if !reusable {
			maxDevices = 1
		} else if old.MaxDevices > 0 {
			maxDevices = old.MaxDevices
		} else {
			maxDevices = 1
		}
	}
	if err := validateVoucherDevicePolicy(reusable, maxDevices); err != nil {
		return Voucher{}, err
	}
	if maxDevices < activeVoucherDeviceCount(old, time.Now()) {
		return Voucher{}, fmt.Errorf("%w: disconnect excess voucher devices before reducing the concurrent-device limit", errVoucherHasActiveClients)
	}
	if maxDevices != old.MaxDevices {
		hasReservations, reservationErr := voucherPeriodQuotaHasReservations(id)
		if reservationErr != nil {
			return Voucher{}, fmt.Errorf("inspect recurring quota reservations before changing device limit: %w", reservationErr)
		}
		if hasReservations {
			return Voucher{}, fmt.Errorf("%w: recurring quota sessions must be settled before changing the concurrent-device limit", errVoucherHasActiveClients)
		}
	}
	updated := old
	if code != "" {
		updated.Code = code
	}
	if name != "" {
		updated.Name = name
	}
	updated.Duration = duration
	updated.Price = price
	updated.DataLimit = dataLimit
	updated.UploadLimit = uploadLimit
	updated.DownloadLimit = downloadLimit
	if idleTimeout >= 0 {
		updated.IdleTimeout = idleTimeout
	}
	if dailyUploadLimitMB >= 0 {
		updated.DailyUploadLimitMB = dailyUploadLimitMB
	}
	if dailyDownloadLimitMB >= 0 {
		updated.DailyDownloadLimitMB = dailyDownloadLimitMB
	}
	if monthlyUploadLimitMB >= 0 {
		updated.MonthlyUploadLimitMB = monthlyUploadLimitMB
	}
	if monthlyDownloadLimitMB >= 0 {
		updated.MonthlyDownloadLimitMB = monthlyDownloadLimitMB
	}
	if quotaTimezone != nil {
		updated.QuotaTimezone = *quotaTimezone
	}
	if err := validateVoucherPeriodQuotaPolicy(updated); err != nil {
		return Voucher{}, err
	}
	if old.QuotaTimezone != updated.QuotaTimezone {
		if err := validateVoucherPeriodQuotaTimezoneChange(id, old, updated.QuotaTimezone, time.Now()); err != nil {
			return Voucher{}, err
		}
	}
	periodQuotaPolicyChanged := old.DailyUploadLimitMB != updated.DailyUploadLimitMB ||
		old.DailyDownloadLimitMB != updated.DailyDownloadLimitMB ||
		old.MonthlyUploadLimitMB != updated.MonthlyUploadLimitMB ||
		old.MonthlyDownloadLimitMB != updated.MonthlyDownloadLimitMB ||
		old.QuotaTimezone != updated.QuotaTimezone
	if periodQuotaPolicyChanged {
		if voucherHasLiveBinding(old) {
			return Voucher{}, fmt.Errorf("%w: disconnect voucher clients before changing recurring quota policy", errVoucherHasActiveClients)
		}
		hasReservations, reservationErr := voucherPeriodQuotaHasReservations(id)
		if reservationErr != nil {
			return Voucher{}, fmt.Errorf("inspect recurring quota reservations: %w", reservationErr)
		}
		if hasReservations {
			return Voucher{}, fmt.Errorf("%w: recurring quota sessions must be settled before changing the policy", errVoucherHasActiveClients)
		}
	}
	updated.IsReusable = reusable
	updated.MaxDevices = maxDevices

	if old.DataLimit != updated.DataLimit {
		if voucherHasLiveBinding(old) {
			return Voucher{}, fmt.Errorf("%w: disconnect voucher clients before changing its data limit", errVoucherHasActiveClients)
		}
		if runtime == nil {
			return Voucher{}, errors.New("missing nft runtime")
		}
		all := append([]Voucher(nil), vouchersCache...)
		all[index] = updated
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		used, err := runtime.syncVoucherQuota(ctx, updated, all, bridge)
		if err != nil {
			return Voucher{}, err
		}
		updated.DataUsedBytes = used
	}

	vouchersCache[index] = updated
	if err := saveVouchersLocked(); err != nil {
		vouchersCache[index] = old
		// The NFT transition succeeded but the JSON write failed. Attempt to
		// restore the previous limit with the captured high-water mark.
		if old.DataLimit != updated.DataLimit && runtime != nil {
			rollback := old
			rollback.DataUsedBytes = updated.DataUsedBytes
			all := append([]Voucher(nil), vouchersCache...)
			all[index] = rollback
			rollbackCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if _, rollbackErr := runtime.syncVoucherQuota(rollbackCtx, rollback, all, bridge); rollbackErr != nil {
				return Voucher{}, fmt.Errorf("persist voucher update: %v; quota rollback also failed: %w", err, rollbackErr)
			}
		}
		return Voucher{}, fmt.Errorf("persist voucher update: %w", err)
	}
	if err := appendVoucherAuditLocked("updated", updated, &old); err != nil {
		vouchersCache[index] = old
		if rollbackErr := saveVouchersLocked(); rollbackErr != nil {
			return Voucher{}, fmt.Errorf("append voucher audit event: %v; restore voucher database: %w", err, rollbackErr)
		}
		if old.DataLimit != updated.DataLimit && runtime != nil {
			rollback := old
			rollback.DataUsedBytes = updated.DataUsedBytes
			all := append([]Voucher(nil), vouchersCache...)
			all[index] = rollback
			rollbackCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if _, rollbackErr := runtime.syncVoucherQuota(rollbackCtx, rollback, all, bridge); rollbackErr != nil {
				return Voucher{}, fmt.Errorf("append voucher audit event: %v; restore voucher quota: %w", err, rollbackErr)
			}
		}
		return Voucher{}, fmt.Errorf("append voucher audit event: %w", err)
	}
	return updated, nil
}
