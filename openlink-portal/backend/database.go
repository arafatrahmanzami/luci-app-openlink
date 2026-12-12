package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var (
	voucherDBPath          = "data/voucher.json"
	settingsPath           = "data/settings.json"
	freeTrialClaimsPath    = "data/free_trials.json"
	providerPassClaimsPath = "data/provider_pass_claims.json"
	voucherIDSequencePath  = "data/voucher_id_sequence.json"
	dataDir                = "data"
)

func init() {
	if _, err := os.Stat("/data"); err == nil {
		dataDir = "/data"
		voucherDBPath = "/data/voucher.json"
		settingsPath = "/data/settings.json"
		freeTrialClaimsPath = "/data/free_trials.json"
		providerPassClaimsPath = "/data/provider_pass_claims.json"
		voucherIDSequencePath = "/data/voucher_id_sequence.json"
	}
}

// dataMutex protects both in-memory caches and serializes their persistence.
var dataMutex sync.RWMutex

var vouchersCache []Voucher
var settingsCache map[string]string
var freeTrialClaimsCache []FreeTrialClaim
var providerPassClaimsCache []ProviderPassClaim

type DeviceBinding struct {
	DeviceHash   string    `json:"device_hash"`
	IP           string    `json:"ip,omitempty"`
	MAC          string    `json:"mac,omitempty"`
	SessionToken string    `json:"session_token,omitempty"`
	UpdatedAt    time.Time `json:"updated_at,omitempty"`
}

type Voucher struct {
	ID                     int             `json:"id"`
	Code                   string          `json:"code"`
	Name                   string          `json:"name"`
	Duration               int             `json:"duration"`
	Price                  float64         `json:"price,omitempty"`
	CreatedAt              time.Time       `json:"created_at,omitempty"`
	Expiration             time.Time       `json:"expiration,omitempty"`
	DataLimit              int             `json:"data_limit,omitempty"`
	UploadLimit            int             `json:"upload_limit,omitempty"`
	DownloadLimit          int             `json:"download_limit,omitempty"`
	DailyUploadLimitMB     int             `json:"daily_upload_limit_mb,omitempty"`
	DailyDownloadLimitMB   int             `json:"daily_download_limit_mb,omitempty"`
	MonthlyUploadLimitMB   int             `json:"monthly_upload_limit_mb,omitempty"`
	MonthlyDownloadLimitMB int             `json:"monthly_download_limit_mb,omitempty"`
	QuotaTimezone          string          `json:"quota_timezone,omitempty"`
	IdleTimeout            int             `json:"idle_timeout,omitempty"`
	DataUsedBytes          uint64          `json:"data_used_bytes,omitempty"`
	IsReusable             bool            `json:"is_reusable"`
	MaxDevices             int             `json:"max_devices,omitempty"`
	PaymentOrderID         string          `json:"payment_order_id,omitempty"`
	ManualPaymentRequestID string          `json:"manual_payment_request_id,omitempty"`
	IsUsed                 bool            `json:"is_used"`
	StartTime              time.Time       `json:"start_time,omitempty"`
	UserIP                 string          `json:"user_ip,omitempty"`
	UserMAC                string          `json:"user_mac,omitempty"`
	DeviceHashes           []string        `json:"device_hashes,omitempty"`
	DeviceBindings         []DeviceBinding `json:"device_bindings,omitempty"`
}

// redeemVoucher serializes voucher validation, openNDS authorization, and
// persistence. deviceHash must be a SHA-256 hex digest, never the raw ID.
func redeemVoucher(
	code, deviceHash, ip, mac string,
	maxDevices int,
	authorize func(Voucher) error,
) (Voucher, error) {
	return redeemVoucherWithSession(
		code, deviceHash, ip, mac, "", maxDevices, authorize,
	)
}

func activeVoucherDeviceCount(voucher Voucher, now time.Time) int {
	if len(voucher.DeviceBindings) == 0 {
		// Legacy records have no session tokens. Treat an unexpired redeemed
		// voucher as active rather than allowing an untracked parallel session.
		if voucher.IsUsed && !voucher.StartTime.IsZero() &&
			(voucher.Duration <= 0 || now.Before(voucher.StartTime.Add(time.Duration(voucher.Duration)*time.Minute))) {
			return 1
		}
		return 0
	}
	active := 0
	seen := make(map[string]struct{}, len(voucher.DeviceBindings))
	for _, binding := range voucher.DeviceBindings {
		if binding.SessionToken == "" || binding.DeviceHash == "" {
			continue
		}
		if _, exists := seen[binding.DeviceHash]; exists {
			continue
		}
		seen[binding.DeviceHash] = struct{}{}
		active++
	}
	return active
}

func redeemVoucherWithSession(
	code, deviceHash, ip, mac, sessionToken string,
	maxDevices int,
	authorize func(Voucher) error,
) (Voucher, error) {
	if len(deviceHash) != 64 {
		return Voucher{}, errors.New("invalid device identifier")
	}
	if _, err := hex.DecodeString(deviceHash); err != nil {
		return Voucher{}, errors.New("invalid device identifier")
	}
	if maxDevices < 1 {
		return Voucher{}, errors.New("maximum devices must be at least one")
	}
	if authorize == nil {
		return Voucher{}, errors.New("authorization callback is required")
	}

	dataMutex.Lock()
	defer dataMutex.Unlock()

	index := -1
	for i := range vouchersCache {
		if vouchersCache[i].Code == code {
			index = i
			break
		}
	}
	if index < 0 {
		return Voucher{}, errors.New("voucher not found")
	}

	old := vouchersCache[index]
	now := time.Now()
	if old.MaxDevices > 0 {
		if err := validateVoucherDevicePolicy(old.IsReusable, old.MaxDevices); err != nil {
			return Voucher{}, fmt.Errorf("voucher has an invalid concurrent-device policy: %w", err)
		}
		maxDevices = old.MaxDevices
	} else if maxDevices < 1 {
		maxDevices = 1
	}

	if !old.Expiration.IsZero() && now.After(old.Expiration) {
		return Voucher{}, errors.New("voucher has expired")
	}
	if old.IsUsed && !old.StartTime.IsZero() {
		if _, err := voucherSessionMinutesRemaining(old, now); err != nil {
			return Voucher{}, err
		}
	}

	deviceKnown := false
	for _, hash := range old.DeviceHashes {
		if hash == deviceHash {
			deviceKnown = true
			break
		}
	}

	// Allow a legacy voucher's previously recorded MAC to claim its first
	// browser ID. This is a migration bridge, not hardware identification.
	legacySameDevice := old.IsUsed &&
		len(old.DeviceHashes) == 0 &&
		old.UserMAC != "" &&
		old.UserMAC == mac

	if old.IsUsed && !deviceKnown && !legacySameDevice {
		if !old.IsReusable {
			return Voucher{}, errors.New("voucher is already used by another device")
		}
		deviceCount := len(old.DeviceHashes)
		if sessionToken != "" {
			deviceCount = activeVoucherDeviceCount(old, now)
		}
		if deviceCount >= maxDevices {
			return Voucher{}, errors.New("voucher device limit reached")
		}
	}

	// Do not consume a voucher when authorization is definitively rejected.
	// An unknown outcome is different: retain a durable browser/session binding
	// so startup recovery can restore or safely finalize its prepared quota.
	authorizationErr := authorize(old)
	if authorizationErr != nil && !errors.Is(authorizationErr, errNDSAuthOutcomeUnknown) {
		return Voucher{}, fmt.Errorf("openNDS authorization failed: %w", authorizationErr)
	}

	updated := old
	updated.DeviceHashes = append([]string(nil), old.DeviceHashes...)
	updated.DeviceBindings = append([]DeviceBinding(nil), old.DeviceBindings...)

	if !deviceKnown {
		updated.DeviceHashes = append(updated.DeviceHashes, deviceHash)
	}

	// Keep the current address for this browser identity separately from
	// UserIP/UserMAC, which remain the immutable first-redemption history.
	bindingFound := false
	bindingChanged := false
	for i := range updated.DeviceBindings {
		if updated.DeviceBindings[i].DeviceHash != deviceHash {
			continue
		}

		bindingFound = true
		if ip != "" && updated.DeviceBindings[i].IP != ip {
			updated.DeviceBindings[i].IP = ip
			bindingChanged = true
		}
		if mac != "" && updated.DeviceBindings[i].MAC != mac {
			updated.DeviceBindings[i].MAC = mac
			bindingChanged = true
		}
		if sessionToken != "" && updated.DeviceBindings[i].SessionToken != sessionToken {
			updated.DeviceBindings[i].SessionToken = sessionToken
			bindingChanged = true
		}
		if bindingChanged {
			updated.DeviceBindings[i].UpdatedAt = now
		}
		break
	}

	if !bindingFound {
		updated.DeviceBindings = append(updated.DeviceBindings, DeviceBinding{
			DeviceHash:   deviceHash,
			IP:           ip,
			MAC:          mac,
			SessionToken: sessionToken,
			UpdatedAt:    now,
		})
		bindingChanged = true
	}

	if !old.IsUsed {
		updated.IsUsed = true
		updated.StartTime = now
		updated.UserIP = ip
		updated.UserMAC = mac
	}

	// Avoid flash writes when the same browser reconnects from the same
	// address. Never reset the original redemption history on reconnect.
	if updated.IsUsed != old.IsUsed ||
		len(updated.DeviceHashes) != len(old.DeviceHashes) ||
		bindingChanged {
		vouchersCache[index] = updated
		if err := saveVouchersLocked(); err != nil {
			vouchersCache[index] = old
			return Voucher{}, fmt.Errorf("persist voucher redemption: %w", err)
		}
		auditAction := ""
		if !old.IsUsed {
			if authorizationErr != nil {
				auditAction = "redemption_pending"
			} else {
				auditAction = "redeemed"
			}
		} else if !deviceKnown {
			auditAction = "device_added"
		}
		if auditAction != "" {
			if err := appendVoucherAuditLocked(auditAction, updated, &old); err != nil {
				if errors.Is(authorizationErr, errNDSAuthOutcomeUnknown) {
					// An unknown OpenNDS result must retain the binding and quota
					// reservation for recovery even if the audit medium failed.
					return updated, fmt.Errorf("%w: voucher audit write failed: %v", errNDSAuthOutcomeUnknown, err)
				}
				vouchersCache[index] = old
				if rollbackErr := saveVouchersLocked(); rollbackErr != nil {
					return Voucher{}, fmt.Errorf("append redemption audit event: %v; roll back voucher state: %w", err, rollbackErr)
				}
				return Voucher{}, fmt.Errorf("append redemption audit event: %w", err)
			}
		}
	}

	if authorizationErr != nil {
		return updated, fmt.Errorf("voucher redemption reserved for OpenNDS reconciliation: %w", authorizationErr)
	}
	return updated, nil
}

// recordVoucherQuotaUsage stores an observation from the named nftables
// quota object. observedBytes must be the combined kernel quota counter,
// not client-supplied data or openNDS's per-session directional counters.
//
// Usage is monotonic: duplicate or delayed observations cannot reduce it.
// A stale deauthentication event may update the shared quota total, but
// it cannot clear a newer openNDS session binding.
func recordVoucherQuotaUsage(
	voucherID int,
	deviceHash, sessionToken string,
	observedBytes uint64,
) error {
	if voucherID <= 0 {
		return errors.New("invalid voucher ID")
	}
	if len(deviceHash) != 64 {
		return errors.New("invalid device hash")
	}
	if _, err := hex.DecodeString(deviceHash); err != nil {
		return errors.New("invalid device hash")
	}
	if len(sessionToken) <= 6 || len(sessionToken) > 256 {
		return errors.New("invalid openNDS session token")
	}
	for _, c := range sessionToken {
		if c == ',' || c == ':' || c == '&' || c == '=' ||
			c == '%' || c == '+' || c == ' ' ||
			c == '\r' || c == '\n' || c == '\t' {
			return errors.New("invalid openNDS session token")
		}
	}

	dataMutex.Lock()
	defer dataMutex.Unlock()

	voucherIndex := -1
	for i := range vouchersCache {
		if vouchersCache[i].ID == voucherID {
			voucherIndex = i
			break
		}
	}
	if voucherIndex < 0 {
		return errors.New("voucher not found")
	}

	old := vouchersCache[voucherIndex]
	updated := old
	updated.DeviceBindings = append([]DeviceBinding(nil), old.DeviceBindings...)

	bindingIndex := -1
	for i := range updated.DeviceBindings {
		if updated.DeviceBindings[i].DeviceHash == deviceHash {
			bindingIndex = i
			break
		}
	}
	if bindingIndex < 0 {
		return errors.New("voucher device binding not found")
	}

	changed := false

	// Never roll back usage when an event is repeated or arrives late.
	if observedBytes > updated.DataUsedBytes {
		updated.DataUsedBytes = observedBytes
		changed = true
	}

	binding := &updated.DeviceBindings[bindingIndex]
	if binding.SessionToken == sessionToken {
		binding.SessionToken = ""
		binding.IP = ""
		binding.MAC = ""
		binding.UpdatedAt = time.Now()
		changed = true
	}

	if !changed {
		return nil
	}

	quotaExhausted := false
	if old.DataLimit > 0 {
		if limitBytes, limitErr := voucherQuotaLimitBytes(old); limitErr == nil &&
			old.DataUsedBytes < limitBytes && updated.DataUsedBytes >= limitBytes {
			quotaExhausted = true
		}
	}

	vouchersCache[voucherIndex] = updated
	if err := saveVouchersLocked(); err != nil {
		vouchersCache[voucherIndex] = old
		return fmt.Errorf("persist nftables voucher quota usage: %w", err)
	}
	if quotaExhausted {
		// Save the kernel-observed high-water mark before recording the event.
		// A failed audit write is surfaced; it must never roll back real usage.
		if err := appendVoucherAuditLocked("quota_exhausted", updated, &old); err != nil {
			return fmt.Errorf("persist quota exhaustion state; audit write failed: %w", err)
		}
	}
	return nil
}

func loadData() error {
	dataMutex.Lock()
	defer dataMutex.Unlock()

	loadedVouchers := []Voucher{}
	voucherData, err := os.ReadFile(voucherDBPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
	} else if err := json.Unmarshal(voucherData, &loadedVouchers); err != nil {
		return err
	}

	loadedSettings := make(map[string]string)
	settingsData, err := os.ReadFile(settingsPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
	} else if err := json.Unmarshal(settingsData, &loadedSettings); err != nil {
		return err
	}

	loadedTrialClaims, err := loadFreeTrialClaims(freeTrialClaimsPath)
	if err != nil {
		return fmt.Errorf("load free-trial claims: %w", err)
	}

	loadedProviderPassClaims, err := loadProviderPassClaims(providerPassClaimsPath)
	if err != nil {
		return fmt.Errorf("load provider-pass claims: %w", err)
	}

	seenPaymentOrders := make(map[string]struct{})
	seenManualPaymentRequests := make(map[string]struct{})
	for i, voucher := range loadedVouchers {
		if err := validateVoucherPeriodQuotaPolicy(voucher); err != nil {
			return fmt.Errorf("voucher %d has an invalid recurring quota policy: %w", voucher.ID, err)
		}
		if voucher.PaymentOrderID == "" {
			continue
		}
		if !validPaymentOrderID(voucher.PaymentOrderID) {
			return fmt.Errorf("voucher %d has an invalid payment order link", i)
		}
		if _, exists := seenPaymentOrders[voucher.PaymentOrderID]; exists {
			return errors.New("multiple vouchers reference the same payment order")
		}
		seenPaymentOrders[voucher.PaymentOrderID] = struct{}{}
	}
		if voucher.ManualPaymentRequestID != "" {
			if !validPaymentOrderID(voucher.ManualPaymentRequestID) {
				return fmt.Errorf("voucher %d has an invalid manual payment request link", i)
			}
			if _, exists := seenManualPaymentRequests[voucher.ManualPaymentRequestID]; exists {
				return errors.New("multiple vouchers reference the same manual payment request")
			}
			seenManualPaymentRequests[voucher.ManualPaymentRequestID] = struct{}{}
		}

	// Publish caches only after every database file has parsed successfully.
	vouchersCache = loadedVouchers
	settingsCache = loadedSettings
	freeTrialClaimsCache = loadedTrialClaims
	providerPassClaimsCache = loadedProviderPassClaims
	return nil
}

// writeJSONAtomic writes a complete JSON document beside the destination,
// fsyncs it, then atomically renames it over the destination.
func writeJSONAtomic(path string, value interface{}, forcedMode ...os.FileMode) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	mode := os.FileMode(0644)
	if info, statErr := os.Stat(path); statErr == nil {
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(statErr) {
		return statErr
	}
	if len(forcedMode) > 0 {
		mode = forcedMode[0].Perm()
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".openlink-json-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)

	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	// Directory fsync makes the rename durable on filesystems that support it.
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// The following persistence helpers require the caller to hold dataMutex.
func saveVouchersLocked() error {
	// Voucher records contain redeemable codes and device/session metadata.
	// Keep them private from unprivileged local users on every write or migration.
	return writeJSONAtomic(voucherDBPath, vouchersCache, 0600)
}

func saveSettingsLocked() error {
	return writeJSONAtomic(settingsPath, settingsCache, 0600)
}

func saveDataLocked() error {
	if err := saveVouchersLocked(); err != nil {
		return err
	}
	return saveSettingsLocked()
}

func saveData() error {
	dataMutex.Lock()
	defer dataMutex.Unlock()
	return saveDataLocked()
}

func setupDatabase() error {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return err
	}
	return loadData()
}

func addVoucher(voucher Voucher) error {
	if err := validateVoucherBDTPrice(voucher.Price); err != nil {
		return err
	}
	if err := validateVoucherIdleTimeout(voucher.IdleTimeout); err != nil {
		return err
	}
	dataMutex.Lock()
	defer dataMutex.Unlock()

	nextID, err := nextVoucherIDLocked()
	if err != nil {
		return fmt.Errorf("allocate voucher ID: %w", err)
	}
	voucher.ID = nextID
	voucher.CreatedAt = time.Now()
	oldCache := append([]Voucher(nil), vouchersCache...)
	vouchersCache = append(vouchersCache, voucher)
	if err := saveVouchersLocked(); err != nil {
		vouchersCache = oldCache
		return fmt.Errorf("persist new voucher: %w", err)
	}
	if err := appendVoucherAuditLocked("created", voucher, nil); err != nil {
		vouchersCache = oldCache
		if rollbackErr := saveVouchersLocked(); rollbackErr != nil {
			return fmt.Errorf("append voucher audit event: %v; roll back voucher database: %w", err, rollbackErr)
		}
		return fmt.Errorf("append voucher audit event: %w", err)
	}
	return nil
}

// getVoucherByCode returns a copy, never a pointer into the shared cache.
func getVoucherByCode(code string) (*Voucher, error) {
	dataMutex.RLock()
	defer dataMutex.RUnlock()
	for i := range vouchersCache {
		if vouchersCache[i].Code == code {
			v := vouchersCache[i]
			return &v, nil
		}
	}
	return nil, errors.New("voucher not found")
}

func getVouchers() ([]Voucher, error) {
	dataMutex.RLock()
	defer dataMutex.RUnlock()
	copyOfVouchers := make([]Voucher, len(vouchersCache))
	copy(copyOfVouchers, vouchersCache)
	for i, j := 0, len(copyOfVouchers)-1; i < j; i, j = i+1, j-1 {
		copyOfVouchers[i], copyOfVouchers[j] = copyOfVouchers[j], copyOfVouchers[i]
	}
	return copyOfVouchers, nil
}

// updateVoucher changes only editable fields. ID, timestamps, and usage history
// are retained exactly. Empty code/name means leave that field unchanged.
func updateVoucher(id int, code, name string, duration int, price float64, dataLimit int, reusable bool) (Voucher, error) {
	dataMutex.Lock()
	defer dataMutex.Unlock()

	if duration <= 0 {
		return Voucher{}, errors.New("duration must be greater than zero")
	}
	if dataLimit < 0 {
		return Voucher{}, errors.New("data limit cannot be negative")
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
		return Voucher{}, errors.New("voucher not found")
	}
	if code != "" {
		for i := range vouchersCache {
			if i != index && vouchersCache[i].Code == code {
				return Voucher{}, errors.New("voucher code already exists")
			}
		}
	}

	old := vouchersCache[index]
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
	updated.IsReusable = reusable
	updated.MaxDevices = old.MaxDevices
	if updated.MaxDevices < 1 || !reusable {
		updated.MaxDevices = 1
	}

	vouchersCache[index] = updated
	if err := saveVouchersLocked(); err != nil {
		vouchersCache[index] = old
		return Voucher{}, fmt.Errorf("persist voucher update: %w", err)
	}
	if err := appendVoucherAuditLocked("updated", updated, &old); err != nil {
		vouchersCache[index] = old
		if rollbackErr := saveVouchersLocked(); rollbackErr != nil {
			return Voucher{}, fmt.Errorf("append voucher audit event: %v; roll back voucher update: %w", err, rollbackErr)
		}
		return Voucher{}, fmt.Errorf("append voucher audit event: %w", err)
	}
	return updated, nil
}

func getSetting(key string) (string, error) {
	dataMutex.RLock()
	defer dataMutex.RUnlock()
	value, ok := settingsCache[key]
	if !ok {
		return "", errors.New("setting not found")
	}
	return value, nil
}

func setSetting(key, value string) error {
	dataMutex.Lock()
	defer dataMutex.Unlock()
	old, existed := settingsCache[key]
	settingsCache[key] = value
	if err := saveSettingsLocked(); err != nil {
		if existed {
			settingsCache[key] = old
		} else {
			delete(settingsCache, key)
		}
		return fmt.Errorf("persist setting %q: %w", key, err)
	}
	return nil
}

// setSettings updates multiple settings with one durable file replacement.
// On failure, the in-memory cache is restored to its exact previous value.
func setSettings(updates map[string]string) error {
	if len(updates) == 0 {
		return errors.New("no settings to update")
	}

	dataMutex.Lock()
	defer dataMutex.Unlock()

	previous := settingsCache
	updated := make(map[string]string, len(previous)+len(updates))
	for key, value := range previous {
		updated[key] = value
	}
	for key, value := range updates {
		updated[key] = value
	}

	settingsCache = updated
	if err := saveSettingsLocked(); err != nil {
		settingsCache = previous
		return fmt.Errorf("persist settings: %w", err)
	}
	return nil
}
