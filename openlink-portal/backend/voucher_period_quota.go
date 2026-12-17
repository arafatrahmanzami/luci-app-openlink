package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

const (
	voucherPeriodQuotaLedgerVersion = 2
	voucherPeriodQuotaMaxMB         = 2147483647
	voucherPeriodQuotaSettledKeep   = 512
)

var (
	voucherPeriodQuotaRecoveryMu   sync.RWMutex
	voucherPeriodQuotaRecoveryErr  error
	voucherPeriodQuotaMu           sync.Mutex
	voucherPeriodQuotaLedgerPath   string
	voucherPeriodQuotaLedgerLoaded bool
	voucherPeriodQuotaLedger       *voucherPeriodQuotaLedgerData
	voucherPeriodQuotaTimersMu     sync.Mutex
	voucherPeriodQuotaTimers       = map[string]*time.Timer{}
)

type voucherPeriodQuotaLedgerData struct {
	Version  int                                   `json:"version"`
	Accounts map[string]*voucherPeriodQuotaAccount `json:"accounts"`
}

type voucherPeriodQuotaAccount struct {
	DailyPeriod         string                                   `json:"daily_period,omitempty"`
	MonthlyPeriod       string                                   `json:"monthly_period,omitempty"`
	DailyUploadUsed     uint64                                   `json:"daily_upload_used,omitempty"`
	DailyDownloadUsed   uint64                                   `json:"daily_download_used,omitempty"`
	MonthlyUploadUsed   uint64                                   `json:"monthly_upload_used,omitempty"`
	MonthlyDownloadUsed uint64                                   `json:"monthly_download_used,omitempty"`
	Reservations        map[string]voucherPeriodQuotaReservation `json:"reservations,omitempty"`
	Settled             map[string]time.Time                     `json:"settled,omitempty"`
}

type voucherPeriodQuotaReservation struct {
	DeviceHash              string `json:"device_hash"`
	DailyPeriod             string `json:"daily_period,omitempty"`
	MonthlyPeriod           string `json:"monthly_period,omitempty"`
	DailyUploadReserved     uint64 `json:"daily_upload_reserved,omitempty"`
	DailyDownloadReserved   uint64 `json:"daily_download_reserved,omitempty"`
	MonthlyUploadReserved   uint64 `json:"monthly_upload_reserved,omitempty"`
	MonthlyDownloadReserved uint64 `json:"monthly_download_reserved,omitempty"`
	// Legacy v1 fields are read only for safe startup migration.
	UploadReserved   uint64    `json:"upload_reserved,omitempty"`
	DownloadReserved uint64    `json:"download_reserved,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

func setVoucherPeriodQuotaRecoveryError(err error) {
	voucherPeriodQuotaRecoveryMu.Lock()
	voucherPeriodQuotaRecoveryErr = err
	voucherPeriodQuotaRecoveryMu.Unlock()
}

func voucherPeriodQuotaRecoveryError() error {
	voucherPeriodQuotaRecoveryMu.RLock()
	defer voucherPeriodQuotaRecoveryMu.RUnlock()
	return voucherPeriodQuotaRecoveryErr
}

func voucherPeriodQuotaPath() string {
	if voucherPeriodQuotaLedgerPath != "" {
		return voucherPeriodQuotaLedgerPath
	}
	return filepath.Join(dataDir, "voucher_period_quotas.json")
}

func voucherHasRecurringQuota(v Voucher) bool {
	return v.DailyUploadLimitMB > 0 || v.DailyDownloadLimitMB > 0 ||
		v.MonthlyUploadLimitMB > 0 || v.MonthlyDownloadLimitMB > 0
}

func validateVoucherPeriodQuotaPolicy(v Voucher) error {
	limits := []int{
		v.DailyUploadLimitMB, v.DailyDownloadLimitMB,
		v.MonthlyUploadLimitMB, v.MonthlyDownloadLimitMB,
	}
	for _, limit := range limits {
		if limit < 0 || limit > voucherPeriodQuotaMaxMB {
			return errors.New("daily/monthly voucher quota must be between 0 and 2147483647 MB")
		}
	}
	if !voucherHasRecurringQuota(v) {
		if v.QuotaTimezone != "" {
			if len(v.QuotaTimezone) > 64 || strings.TrimSpace(v.QuotaTimezone) != v.QuotaTimezone {
				return errors.New("invalid voucher quota timezone")
			}
			if _, err := time.LoadLocation(v.QuotaTimezone); err != nil {
				return errors.New("voucher quota timezone must be a valid IANA timezone")
			}
		}
		return nil
	}
	if v.QuotaTimezone == "" || len(v.QuotaTimezone) > 64 ||
		strings.TrimSpace(v.QuotaTimezone) != v.QuotaTimezone ||
		strings.ContainsAny(v.QuotaTimezone, " \t\r\n") {
		return errors.New("a valid IANA timezone is required when daily/monthly quotas are enabled")
	}
	if _, err := time.LoadLocation(v.QuotaTimezone); err != nil {
		return errors.New("voucher quota timezone must be a valid IANA timezone")
	}
	return nil
}

func voucherPeriodQuotaPeriodIDs(v Voucher, now time.Time) (string, string, error) {
	if err := validateVoucherPeriodQuotaPolicy(v); err != nil {
		return "", "", err
	}
	loc, err := time.LoadLocation(v.QuotaTimezone)
	if err != nil {
		return "", "", err
	}
	local := now.In(loc)
	return local.Format("2006-01-02"), local.Format("2006-01"), nil
}

func voucherPeriodQuotaTokenHash(token string) (string, error) {
	if _, err := validateNDSClientToken(token); err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:]), nil
}

func newVoucherPeriodQuotaAccount() *voucherPeriodQuotaAccount {
	return &voucherPeriodQuotaAccount{
		Reservations: make(map[string]voucherPeriodQuotaReservation),
		Settled:      make(map[string]time.Time),
	}
}

func cloneVoucherPeriodQuotaAccount(a *voucherPeriodQuotaAccount) *voucherPeriodQuotaAccount {
	if a == nil {
		return nil
	}
	copyOf := *a
	copyOf.Reservations = make(map[string]voucherPeriodQuotaReservation, len(a.Reservations))
	for key, value := range a.Reservations {
		copyOf.Reservations[key] = value
	}
	copyOf.Settled = make(map[string]time.Time, len(a.Settled))
	for key, value := range a.Settled {
		copyOf.Settled[key] = value
	}
	return &copyOf
}

func loadVoucherPeriodQuotaLedgerLocked() error {
	if voucherPeriodQuotaLedgerLoaded {
		if voucherPeriodQuotaLedger == nil {
			return errors.New("voucher recurring quota ledger is unavailable")
		}
		return nil
	}
	path := voucherPeriodQuotaPath()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read voucher recurring quota ledger: %w", err)
	}
	ledger := &voucherPeriodQuotaLedgerData{
		Version:  voucherPeriodQuotaLedgerVersion,
		Accounts: make(map[string]*voucherPeriodQuotaAccount),
	}
	if err == nil {
		if len(data) == 0 || len(data) > 8*1024*1024 {
			return errors.New("voucher recurring quota ledger has an invalid size")
		}
		if err := json.Unmarshal(data, ledger); err != nil {
			return fmt.Errorf("decode voucher recurring quota ledger: %w", err)
		}
		if (ledger.Version != 1 && ledger.Version != voucherPeriodQuotaLedgerVersion) || ledger.Accounts == nil {
			return errors.New("voucher recurring quota ledger version or account map is invalid")
		}
		for voucherID, account := range ledger.Accounts {
			id, parseErr := strconv.Atoi(voucherID)
			if parseErr != nil || id <= 0 || account == nil {
				return errors.New("voucher recurring quota ledger contains an invalid account")
			}
			if account.Reservations == nil {
				account.Reservations = make(map[string]voucherPeriodQuotaReservation)
			}
			if account.Settled == nil {
				account.Settled = make(map[string]time.Time)
			}
			for tokenHash, reservation := range account.Reservations {
				if len(tokenHash) != 64 || reservation.DeviceHash == "" ||
					len(reservation.DeviceHash) != 64 || reservation.CreatedAt.IsZero() ||
					(reservation.DailyPeriod == "" && (reservation.DailyUploadReserved > 0 || reservation.DailyDownloadReserved > 0)) ||
					(reservation.MonthlyPeriod == "" && (reservation.MonthlyUploadReserved > 0 || reservation.MonthlyDownloadReserved > 0)) {
					return errors.New("voucher recurring quota ledger contains an invalid reservation")
				}
				if _, decodeErr := hex.DecodeString(tokenHash); decodeErr != nil {
					return errors.New("voucher recurring quota ledger contains an invalid session hash")
				}
				if _, decodeErr := hex.DecodeString(reservation.DeviceHash); decodeErr != nil {
					return errors.New("voucher recurring quota ledger contains an invalid device hash")
				}
			}
		}
	}
	voucherPeriodQuotaLedger = ledger
	voucherPeriodQuotaLedgerLoaded = true
	return nil
}

func saveVoucherPeriodQuotaLedgerLocked() error {
	if voucherPeriodQuotaLedger == nil {
		return errors.New("voucher recurring quota ledger is unavailable")
	}
	if err := writeJSONAtomic(voucherPeriodQuotaPath(), voucherPeriodQuotaLedger, 0600); err != nil {
		return fmt.Errorf("persist voucher recurring quota ledger: %w", err)
	}
	return nil
}

func saturatingQuotaAdd(a, b uint64) uint64 {
	if math.MaxUint64-a < b {
		return math.MaxUint64
	}
	return a + b
}

func voucherPeriodQuotaMBBytes(value int) uint64 {
	if value <= 0 {
		return 0
	}
	return uint64(value) * 1000000
}

func reservationTotals(account *voucherPeriodQuotaAccount, period string, daily bool) (uint64, uint64) {
	var upload, download uint64
	for _, reservation := range account.Reservations {
		reservationPeriod := reservation.MonthlyPeriod
		reservedUpload := reservation.MonthlyUploadReserved
		reservedDownload := reservation.MonthlyDownloadReserved
		if daily {
			reservationPeriod = reservation.DailyPeriod
			reservedUpload = reservation.DailyUploadReserved
			reservedDownload = reservation.DailyDownloadReserved
		}
		if period == "" || reservationPeriod != period {
			continue
		}
		upload = saturatingQuotaAdd(upload, reservedUpload)
		download = saturatingQuotaAdd(download, reservedDownload)
	}
	return upload, download
}

func ensureVoucherQuotaPeriod(account *voucherPeriodQuotaAccount, current string, daily bool) error {
	if current == "" {
		return nil
	}
	previous := account.MonthlyPeriod
	if daily {
		previous = account.DailyPeriod
	}
	if previous == current {
		return nil
	}
	for _, reservation := range account.Reservations {
		period := reservation.MonthlyPeriod
		if daily {
			period = reservation.DailyPeriod
		}
		if period != "" {
			return errors.New("voucher recurring quota period rollover is waiting for active sessions to be deauthenticated and settled")
		}
	}
	if daily {
		account.DailyPeriod = current
		account.DailyUploadUsed = 0
		account.DailyDownloadUsed = 0
	} else {
		account.MonthlyPeriod = current
		account.MonthlyUploadUsed = 0
		account.MonthlyDownloadUsed = 0
	}
	return nil
}

func quotaGrantForDirection(
	dailyLimitMB, monthlyLimitMB int,
	dailyUsed, dailyReserved, monthlyUsed, monthlyReserved uint64,
	inherited int64, sessionSlots int,
) (int64, uint64, error) {
	var grantBytes uint64
	constrained := false
	if dailyLimitMB > 0 {
		limit := voucherPeriodQuotaMBBytes(dailyLimitMB)
		if dailyUsed >= limit || dailyReserved >= limit-dailyUsed {
			return 0, 0, errors.New("daily voucher data allowance is exhausted")
		}
		grantBytes = limit - dailyUsed - dailyReserved
		constrained = true
	}
	if monthlyLimitMB > 0 {
		limit := voucherPeriodQuotaMBBytes(monthlyLimitMB)
		if monthlyUsed >= limit || monthlyReserved >= limit-monthlyUsed {
			return 0, 0, errors.New("monthly voucher data allowance is exhausted")
		}
		remaining := limit - monthlyUsed - monthlyReserved
		if !constrained || remaining < grantBytes {
			grantBytes = remaining
		}
		constrained = true
	}
	if !constrained {
		// OpenNDS ndsctl auth quota arguments are KiB, not bytes.
		return inherited, 0, nil
	}
	if inherited > 0 && uint64(inherited) <= math.MaxUint64/1024 {
		inheritedBytes := uint64(inherited) * 1024
		if inheritedBytes < grantBytes {
			grantBytes = inheritedBytes
		}
	}
	if sessionSlots < 1 {
		sessionSlots = 1
	}

	// OpenNDS enforces quota in KiB and compares against byte counters / 1024.
	// Round down to an enforceable KiB value. For a non-zero allowance smaller
	// than the per-slot quotient, reserve one KiB for this slot only when at
	// least one KiB remains; subsequent sessions see the reservation and cannot
	// spend the same bytes again.
	grantKiB := (grantBytes / 1024) / uint64(sessionSlots)
	if grantKiB == 0 && grantBytes >= 1024 {
		grantKiB = 1
	}
	if grantKiB == 0 || grantKiB > math.MaxInt64 {
		return 0, 0, errors.New("voucher recurring data allowance is exhausted or outside OpenNDS limits")
	}
	reservedBytes := grantKiB * 1024
	return int64(grantKiB), reservedBytes, nil
}

func reserveVoucherPeriodQuota(v Voucher, deviceHash, sessionToken string, inherited ndsAuthLimits, now time.Time) (ndsAuthLimits, func() error, error) {
	if err := validateVoucherPeriodQuotaPolicy(v); err != nil {
		return ndsAuthLimits{}, nil, err
	}
	if !voucherHasRecurringQuota(v) {
		return inherited, nil, nil
	}
	if len(deviceHash) != 64 {
		return ndsAuthLimits{}, nil, errors.New("invalid voucher device hash")
	}
	if _, err := hex.DecodeString(deviceHash); err != nil {
		return ndsAuthLimits{}, nil, errors.New("invalid voucher device hash")
	}
	tokenHash, err := voucherPeriodQuotaTokenHash(sessionToken)
	if err != nil {
		return ndsAuthLimits{}, nil, err
	}
	dailyPeriod, monthlyPeriod, err := voucherPeriodQuotaPeriodIDs(v, now)
	if err != nil {
		return ndsAuthLimits{}, nil, err
	}

	voucherPeriodQuotaMu.Lock()
	defer voucherPeriodQuotaMu.Unlock()
	if err := loadVoucherPeriodQuotaLedgerLocked(); err != nil {
		return ndsAuthLimits{}, nil, err
	}
	key := strconv.Itoa(v.ID)
	account := voucherPeriodQuotaLedger.Accounts[key]
	createdAccount := account == nil
	if account == nil {
		account = newVoucherPeriodQuotaAccount()
		voucherPeriodQuotaLedger.Accounts[key] = account
	}
	oldAccount := cloneVoucherPeriodQuotaAccount(account)

	if _, exists := account.Reservations[tokenHash]; exists {
		return ndsAuthLimits{}, nil, errors.New("voucher already has a reservation for this OpenNDS session")
	}
	if _, exists := account.Settled[tokenHash]; exists {
		return ndsAuthLimits{}, nil, errors.New("OpenNDS session was already settled and cannot be authorized again")
	}
	maxDevices := v.MaxDevices
	if maxDevices < 1 {
		maxDevices = 1
	}
	if len(account.Reservations) >= maxDevices {
		if createdAccount {
			delete(voucherPeriodQuotaLedger.Accounts, key)
		}
		return ndsAuthLimits{}, nil, errors.New("voucher concurrent session reservations are exhausted")
	}
	sessionSlots := maxDevices - len(account.Reservations)
	if v.DailyUploadLimitMB > 0 || v.DailyDownloadLimitMB > 0 {
		if err := ensureVoucherQuotaPeriod(account, dailyPeriod, true); err != nil {
			if createdAccount {
				delete(voucherPeriodQuotaLedger.Accounts, key)
			}
			return ndsAuthLimits{}, nil, err
		}
	}
	if v.MonthlyUploadLimitMB > 0 || v.MonthlyDownloadLimitMB > 0 {
		if err := ensureVoucherQuotaPeriod(account, monthlyPeriod, false); err != nil {
			*account = *oldAccount
			if createdAccount {
				delete(voucherPeriodQuotaLedger.Accounts, key)
			}
			return ndsAuthLimits{}, nil, err
		}
	}

	dailyUpReserved, dailyDownReserved := reservationTotals(account, dailyPeriod, true)
	monthlyUpReserved, monthlyDownReserved := reservationTotals(account, monthlyPeriod, false)
	limits := inherited
	var reservedUpload, reservedDownload uint64
	if v.DailyUploadLimitMB > 0 || v.MonthlyUploadLimitMB > 0 {
		limits.UploadQuota, reservedUpload, err = quotaGrantForDirection(
			v.DailyUploadLimitMB, v.MonthlyUploadLimitMB,
			account.DailyUploadUsed, dailyUpReserved,
			account.MonthlyUploadUsed, monthlyUpReserved,
			inherited.UploadQuota, sessionSlots,
		)
		if err != nil {
			*account = *oldAccount
			if createdAccount {
				delete(voucherPeriodQuotaLedger.Accounts, key)
			}
			return ndsAuthLimits{}, nil, err
		}
	}
	if v.DailyDownloadLimitMB > 0 || v.MonthlyDownloadLimitMB > 0 {
		limits.DownloadQuota, reservedDownload, err = quotaGrantForDirection(
			v.DailyDownloadLimitMB, v.MonthlyDownloadLimitMB,
			account.DailyDownloadUsed, dailyDownReserved,
			account.MonthlyDownloadUsed, monthlyDownReserved,
			inherited.DownloadQuota, sessionSlots,
		)
		if err != nil {
			*account = *oldAccount
			if createdAccount {
				delete(voucherPeriodQuotaLedger.Accounts, key)
			}
			return ndsAuthLimits{}, nil, err
		}
	}
	account.Reservations[tokenHash] = voucherPeriodQuotaReservation{
		DeviceHash:              strings.ToLower(deviceHash),
		DailyPeriod:             dailyPeriodIfEnabled(v, dailyPeriod),
		MonthlyPeriod:           monthlyPeriodIfEnabled(v, monthlyPeriod),
		DailyUploadReserved:     reservedForEnabledPeriod(v.DailyUploadLimitMB, reservedUpload),
		DailyDownloadReserved:   reservedForEnabledPeriod(v.DailyDownloadLimitMB, reservedDownload),
		MonthlyUploadReserved:   reservedForEnabledPeriod(v.MonthlyUploadLimitMB, reservedUpload),
		MonthlyDownloadReserved: reservedForEnabledPeriod(v.MonthlyDownloadLimitMB, reservedDownload),
		CreatedAt:               now.UTC(),
	}
	if err := saveVoucherPeriodQuotaLedgerLocked(); err != nil {
		*account = *oldAccount
		if createdAccount {
			delete(voucherPeriodQuotaLedger.Accounts, key)
		}
		return ndsAuthLimits{}, nil, err
	}
	rollback := func() error { return releaseVoucherPeriodQuotaReservation(sessionToken) }
	return limits, rollback, nil
}

func reservedForEnabledPeriod(limitMB int, reservedBytes uint64) uint64 {
	if limitMB <= 0 {
		return 0
	}
	return reservedBytes
}

func dailyPeriodIfEnabled(v Voucher, period string) string {
	if v.DailyUploadLimitMB > 0 || v.DailyDownloadLimitMB > 0 {
		return period
	}
	return ""
}

func monthlyPeriodIfEnabled(v Voucher, period string) string {
	if v.MonthlyUploadLimitMB > 0 || v.MonthlyDownloadLimitMB > 0 {
		return period
	}
	return ""
}

func reserveVoucherPeriodQuotaForDevice(v Voucher, deviceHash, sessionToken string, inherited ndsAuthLimits, now time.Time) (ndsAuthLimits, func() error, error) {
	return reserveVoucherPeriodQuota(v, deviceHash, sessionToken, inherited, now)
}

func releaseVoucherPeriodQuotaReservation(sessionToken string) error {
	tokenHash, err := voucherPeriodQuotaTokenHash(sessionToken)
	if err != nil {
		return err
	}
	voucherPeriodQuotaMu.Lock()
	defer voucherPeriodQuotaMu.Unlock()
	if err := loadVoucherPeriodQuotaLedgerLocked(); err != nil {
		return err
	}
	for _, account := range voucherPeriodQuotaLedger.Accounts {
		if _, exists := account.Reservations[tokenHash]; !exists {
			continue
		}
		old := cloneVoucherPeriodQuotaAccount(account)
		delete(account.Reservations, tokenHash)
		if err := saveVoucherPeriodQuotaLedgerLocked(); err != nil {
			*account = *old
			return err
		}
		return nil
	}
	return nil
}

func parseVoucherPeriodQuotaCustom(custom string) (int, string, error) {
	custom = strings.TrimSpace(custom)
	if custom == "" {
		return 0, "", errors.New("OpenNDS voucher custom data is missing")
	}

	// OpenLink's ndsctl auth path passes the comma-free custom string raw.
	// FAS-originated callbacks may instead carry OpenNDS's base64 form.
	decoded := custom
	if !strings.HasPrefix(decoded, "ol1:") {
		data, decodeErr := base64.StdEncoding.DecodeString(custom)
		if decodeErr != nil {
			data, decodeErr = base64.RawStdEncoding.DecodeString(custom)
			if decodeErr != nil {
				return 0, "", errors.New("invalid OpenNDS voucher custom data")
			}
		}
		decoded = string(data)
	}
	parts := strings.Split(decoded, ":")
	if len(parts) != 3 || parts[0] != "ol1" {
		return 0, "", errors.New("invalid OpenNDS voucher custom data")
	}
	id, err := strconv.Atoi(parts[1])
	if err != nil || id <= 0 || len(parts[2]) != 64 {
		return 0, "", errors.New("invalid OpenNDS voucher custom data")
	}
	if _, err := hex.DecodeString(parts[2]); err != nil {
		return 0, "", errors.New("invalid OpenNDS voucher device hash")
	}
	return id, strings.ToLower(parts[2]), nil
}

// settleVoucherPeriodQuotaReservationAsSpent is used only after OpenNDS
// confirms that a persisted session is no longer authenticated but its final
// counters are unavailable (for example, after a missed BinAuth callback or
// gateway restart). It conservatively charges the entire enforced reservation
// so recovery can never grant the missing traffic again.
func settleVoucherPeriodQuotaReservationAsSpent(sessionToken string) error {
	tokenHash, err := voucherPeriodQuotaTokenHash(sessionToken)
	if err != nil {
		return err
	}
	voucherPeriodQuotaMu.Lock()
	defer voucherPeriodQuotaMu.Unlock()
	if err := loadVoucherPeriodQuotaLedgerLocked(); err != nil {
		return err
	}
	var account *voucherPeriodQuotaAccount
	var reservation voucherPeriodQuotaReservation
	for _, candidate := range voucherPeriodQuotaLedger.Accounts {
		if found, ok := candidate.Reservations[tokenHash]; ok {
			if account != nil {
				return errors.New("OpenNDS session reservation matches multiple vouchers")
			}
			account, reservation = candidate, found
		}
	}
	if account == nil {
		return nil
	}
	old := cloneVoucherPeriodQuotaAccount(account)
	if reservation.DailyPeriod != "" {
		account.DailyUploadUsed = saturatingQuotaAdd(account.DailyUploadUsed, reservation.DailyUploadReserved)
		account.DailyDownloadUsed = saturatingQuotaAdd(account.DailyDownloadUsed, reservation.DailyDownloadReserved)
	}
	if reservation.MonthlyPeriod != "" {
		account.MonthlyUploadUsed = saturatingQuotaAdd(account.MonthlyUploadUsed, reservation.MonthlyUploadReserved)
		account.MonthlyDownloadUsed = saturatingQuotaAdd(account.MonthlyDownloadUsed, reservation.MonthlyDownloadReserved)
	}
	delete(account.Reservations, tokenHash)
	if account.Settled == nil {
		account.Settled = make(map[string]time.Time)
	}
	account.Settled[tokenHash] = time.Now().UTC()
	pruneVoucherPeriodSettlements(account, time.Now().UTC())
	if err := saveVoucherPeriodQuotaLedgerLocked(); err != nil {
		*account = *old
		return err
	}
	cancelVoucherPeriodQuotaBoundary(tokenHash)
	return nil
}

func finalizeRecoveredVoucherNDSDeauth(sessionToken string, runtime *nftRuntime) error {
	if err := settleVoucherPeriodQuotaReservationAsSpent(sessionToken); err != nil {
		return fmt.Errorf("conservatively settle recovered recurring quota: %w", err)
	}
	return finalizeVoucherNDSDeauth(sessionToken, runtime)
}

func settleVoucherPeriodQuotaDeauth(sessionToken string, incoming, outgoing uint64, hasCounters bool, custom string) error {
	tokenHash, err := voucherPeriodQuotaTokenHash(sessionToken)
	if err != nil {
		return err
	}

	voucherPeriodQuotaMu.Lock()
	defer voucherPeriodQuotaMu.Unlock()
	if err := loadVoucherPeriodQuotaLedgerLocked(); err != nil {
		return err
	}
	var accountKey string
	var account *voucherPeriodQuotaAccount
	var reservation voucherPeriodQuotaReservation
	for key, candidate := range voucherPeriodQuotaLedger.Accounts {
		if found, ok := candidate.Reservations[tokenHash]; ok {
			if account != nil {
				return errors.New("OpenNDS session reservation matches multiple vouchers")
			}
			accountKey, account, reservation = key, candidate, found
		}
	}
	if account == nil {
		// Trial/Provider Pass and ordinary lifetime-only voucher sessions have
		// no recurring reservation and may carry unrelated custom data.
		return nil
	}
	if !hasCounters {
		return errors.New("OpenNDS deauthentication callback omitted final byte counters")
	}
	customVoucherID, customDeviceHash, err := parseVoucherPeriodQuotaCustom(custom)
	if err != nil {
		return err
	}
	voucherID, parseErr := strconv.Atoi(accountKey)
	if parseErr != nil || voucherID <= 0 {
		return errors.New("voucher recurring quota ledger account ID is invalid")
	}
	if customVoucherID != voucherID {
		return errors.New("OpenNDS custom data does not match the reserved voucher")
	}
	if customDeviceHash != reservation.DeviceHash {
		return errors.New("OpenNDS custom data does not match the reserved device")
	}
	old := cloneVoucherPeriodQuotaAccount(account)
	if reservation.DailyPeriod != "" && account.DailyPeriod != reservation.DailyPeriod {
		return errors.New("daily quota period changed before session settlement")
	}
	if reservation.MonthlyPeriod != "" && account.MonthlyPeriod != reservation.MonthlyPeriod {
		return errors.New("monthly quota period changed before session settlement")
	}
	if reservation.DailyPeriod != "" {
		if reservation.DailyUploadReserved > 0 {
			account.DailyUploadUsed = saturatingQuotaAdd(account.DailyUploadUsed, outgoing)
		}
		if reservation.DailyDownloadReserved > 0 {
			account.DailyDownloadUsed = saturatingQuotaAdd(account.DailyDownloadUsed, incoming)
		}
	}
	if reservation.MonthlyPeriod != "" {
		if reservation.MonthlyUploadReserved > 0 {
			account.MonthlyUploadUsed = saturatingQuotaAdd(account.MonthlyUploadUsed, outgoing)
		}
		if reservation.MonthlyDownloadReserved > 0 {
			account.MonthlyDownloadUsed = saturatingQuotaAdd(account.MonthlyDownloadUsed, incoming)
		}
	}
	delete(account.Reservations, tokenHash)
	if account.Settled == nil {
		account.Settled = make(map[string]time.Time)
	}
	account.Settled[tokenHash] = time.Now().UTC()
	pruneVoucherPeriodSettlements(account, time.Now().UTC())
	if err := saveVoucherPeriodQuotaLedgerLocked(); err != nil {
		*account = *old
		return err
	}
	cancelVoucherPeriodQuotaBoundary(tokenHash)
	return nil
}

func pruneVoucherPeriodSettlements(account *voucherPeriodQuotaAccount, now time.Time) {
	cutoff := now.Add(-90 * 24 * time.Hour)
	for hash, settledAt := range account.Settled {
		if settledAt.Before(cutoff) {
			delete(account.Settled, hash)
		}
	}
	if len(account.Settled) <= voucherPeriodQuotaSettledKeep {
		return
	}
	type entry struct {
		hash string
		at   time.Time
	}
	entries := make([]entry, 0, len(account.Settled))
	for hash, at := range account.Settled {
		entries = append(entries, entry{hash, at})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].at.Before(entries[j].at) })
	for len(entries) > voucherPeriodQuotaSettledKeep {
		delete(account.Settled, entries[0].hash)
		entries = entries[1:]
	}
}

func validateVoucherPeriodQuotaTimezoneChange(voucherID int, previous Voucher, newTimezone string, now time.Time) error {
	if voucherID <= 0 || previous.QuotaTimezone == newTimezone {
		return nil
	}
	voucherPeriodQuotaMu.Lock()
	defer voucherPeriodQuotaMu.Unlock()
	if err := loadVoucherPeriodQuotaLedgerLocked(); err != nil {
		return fmt.Errorf("inspect recurring quota ledger before timezone change: %w", err)
	}
	account := voucherPeriodQuotaLedger.Accounts[strconv.Itoa(voucherID)]
	if account == nil {
		return nil
	}
	if len(account.Reservations) > 0 {
		return fmt.Errorf("%w: recurring quota timezone cannot change while sessions are active", errVoucherHasActiveClients)
	}
	if previous.QuotaTimezone == "" {
		return nil
	}
	location, err := time.LoadLocation(previous.QuotaTimezone)
	if err != nil {
		return errors.New("existing voucher quota timezone is invalid")
	}
	local := now.In(location)
	if previous.DailyUploadLimitMB > 0 || previous.DailyDownloadLimitMB > 0 {
		currentDaily := local.Format("2006-01-02")
		if account.DailyPeriod == currentDaily &&
			(account.DailyUploadUsed > 0 || account.DailyDownloadUsed > 0) {
			return fmt.Errorf("%w: quota timezone cannot change before the current daily quota period expires", errVoucherHasActiveClients)
		}
	}
	if previous.MonthlyUploadLimitMB > 0 || previous.MonthlyDownloadLimitMB > 0 {
		currentMonthly := local.Format("2006-01")
		if account.MonthlyPeriod == currentMonthly &&
			(account.MonthlyUploadUsed > 0 || account.MonthlyDownloadUsed > 0) {
			return fmt.Errorf("%w: quota timezone cannot change before the current monthly quota period expires", errVoucherHasActiveClients)
		}
	}
	return nil
}

func voucherPeriodQuotaHasReservations(voucherID int) (bool, error) {
	if voucherID <= 0 {
		return false, errors.New("invalid voucher ID")
	}
	voucherPeriodQuotaMu.Lock()
	defer voucherPeriodQuotaMu.Unlock()
	if err := loadVoucherPeriodQuotaLedgerLocked(); err != nil {
		return false, err
	}
	account := voucherPeriodQuotaLedger.Accounts[strconv.Itoa(voucherID)]
	return account != nil && len(account.Reservations) > 0, nil
}

func voucherPeriodQuotaReservationExists(sessionToken string) bool {
	tokenHash, err := voucherPeriodQuotaTokenHash(sessionToken)
	if err != nil {
		return false
	}
	voucherPeriodQuotaMu.Lock()
	defer voucherPeriodQuotaMu.Unlock()
	if loadVoucherPeriodQuotaLedgerLocked() != nil {
		return true
	}
	for _, account := range voucherPeriodQuotaLedger.Accounts {
		if _, ok := account.Reservations[tokenHash]; ok {
			return true
		}
	}
	return false
}

func nextVoucherPeriodBoundary(v Voucher, now time.Time) (time.Time, error) {
	if err := validateVoucherPeriodQuotaPolicy(v); err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(v.QuotaTimezone)
	if err != nil {
		return time.Time{}, err
	}
	local := now.In(loc)
	var next time.Time
	if v.DailyUploadLimitMB > 0 || v.DailyDownloadLimitMB > 0 {
		y, m, d := local.Date()
		candidate := time.Date(y, m, d+1, 0, 0, 0, 0, loc)
		next = candidate
	}
	if v.MonthlyUploadLimitMB > 0 || v.MonthlyDownloadLimitMB > 0 {
		y, m, _ := local.Date()
		candidate := time.Date(y, m+1, 1, 0, 0, 0, 0, loc)
		if next.IsZero() || candidate.Before(next) {
			next = candidate
		}
	}
	if next.IsZero() {
		return time.Time{}, errors.New("voucher has no recurring quota boundary")
	}
	return next, nil
}

func cancelVoucherPeriodQuotaBoundary(tokenHash string) {
	voucherPeriodQuotaTimersMu.Lock()
	if timer := voucherPeriodQuotaTimers[tokenHash]; timer != nil {
		timer.Stop()
		delete(voucherPeriodQuotaTimers, tokenHash)
	}
	voucherPeriodQuotaTimersMu.Unlock()
}

func scheduleVoucherPeriodQuotaBoundary(v Voucher, sessionToken string, immediate bool) {
	if !voucherHasRecurringQuota(v) {
		return
	}
	tokenHash, err := voucherPeriodQuotaTokenHash(sessionToken)
	if err != nil {
		log.Printf("OpenLink recurring quota timer skipped: %v", err)
		return
	}
	delay := time.Duration(0)
	if !immediate {
		boundary, boundaryErr := nextVoucherPeriodBoundary(v, time.Now())
		if boundaryErr != nil {
			log.Printf("OpenLink recurring quota boundary invalid for voucher %d: %v", v.ID, boundaryErr)
			return
		}
		delay = time.Until(boundary)
	}
	if delay < 0 {
		delay = 0
	}

	voucherPeriodQuotaTimersMu.Lock()
	if existing := voucherPeriodQuotaTimers[tokenHash]; existing != nil {
		existing.Stop()
	}
	attempt := 0
	var run func()
	run = func() {
		output, commandErr := runNDSCommandWithTimeout(5*time.Second, "/usr/bin/ndsctl", "deauth", sessionToken)
		if commandErr == nil && ndsctlDeauthSucceeded(output) {
			// ndsctl_deauth invokes BinAuth asynchronously to avoid its lock.
			// If that callback cannot reach the backend, keep the reservation
			// and fail closed rather than granting a fresh period.
			time.AfterFunc(15*time.Second, func() {
				if voucherPeriodQuotaReservationExists(sessionToken) {
					log.Printf("OpenLink recurring quota boundary settlement is still pending: voucher_id=%d", v.ID)
				}
				cancelVoucherPeriodQuotaBoundary(tokenHash)
			})
			return
		}
		attempt++
		if attempt < 3 {
			voucherPeriodQuotaTimersMu.Lock()
			voucherPeriodQuotaTimers[tokenHash] = time.AfterFunc(10*time.Second, run)
			voucherPeriodQuotaTimersMu.Unlock()
			return
		}
		log.Printf("OpenLink could not deauthenticate voucher %d at its quota boundary after retries: %s (%v)",
			v.ID, strings.TrimSpace(string(output)), commandErr)
		cancelVoucherPeriodQuotaBoundary(tokenHash)
	}
	voucherPeriodQuotaTimers[tokenHash] = time.AfterFunc(delay, run)
	voucherPeriodQuotaTimersMu.Unlock()
}

func migrateVoucherPeriodQuotaLedgerLocked(vouchers map[int]Voucher) error {
	if voucherPeriodQuotaLedger == nil {
		return errors.New("voucher recurring quota ledger is unavailable")
	}
	if voucherPeriodQuotaLedger.Version == voucherPeriodQuotaLedgerVersion {
		return nil
	}
	if voucherPeriodQuotaLedger.Version != 1 {
		return errors.New("voucher recurring quota ledger has an unsupported version")
	}

	// Migrate into a detached copy and publish it only after the atomic write
	// succeeds. A failed write must leave the loaded v1 ledger retryable.
	migrated := &voucherPeriodQuotaLedgerData{
		Version:  voucherPeriodQuotaLedgerVersion,
		Accounts: make(map[string]*voucherPeriodQuotaAccount, len(voucherPeriodQuotaLedger.Accounts)),
	}
	for key, oldAccount := range voucherPeriodQuotaLedger.Accounts {
		voucherID, err := strconv.Atoi(key)
		if err != nil || voucherID <= 0 || oldAccount == nil {
			return errors.New("legacy recurring quota ledger contains an invalid voucher account")
		}
		account := cloneVoucherPeriodQuotaAccount(oldAccount)
		voucher, exists := vouchers[voucherID]
		if len(account.Reservations) > 0 && (!exists || !voucherHasRecurringQuota(voucher)) {
			return fmt.Errorf("cannot migrate active recurring quota reservations for missing/non-recurring voucher %d", voucherID)
		}
		if exists {
			if voucher.DailyUploadLimitMB == 0 {
				account.DailyUploadUsed = 0
			}
			if voucher.DailyDownloadLimitMB == 0 {
				account.DailyDownloadUsed = 0
			}
			if voucher.MonthlyUploadLimitMB == 0 {
				account.MonthlyUploadUsed = 0
			}
			if voucher.MonthlyDownloadLimitMB == 0 {
				account.MonthlyDownloadUsed = 0
			}
		}
		for tokenHash, reservation := range account.Reservations {
			if reservation.UploadReserved == 0 && reservation.DownloadReserved == 0 {
				return fmt.Errorf("cannot safely migrate empty legacy quota reservation for voucher %d", voucherID)
			}
			if (voucher.DailyUploadLimitMB > 0 || voucher.DailyDownloadLimitMB > 0) != (reservation.DailyPeriod != "") {
				return fmt.Errorf("legacy voucher %d daily quota reservation does not match its current policy", voucherID)
			}
			if (voucher.MonthlyUploadLimitMB > 0 || voucher.MonthlyDownloadLimitMB > 0) != (reservation.MonthlyPeriod != "") {
				return fmt.Errorf("legacy voucher %d monthly quota reservation does not match its current policy", voucherID)
			}
			reservation.DailyUploadReserved = reservedForEnabledPeriod(voucher.DailyUploadLimitMB, reservation.UploadReserved)
			reservation.DailyDownloadReserved = reservedForEnabledPeriod(voucher.DailyDownloadLimitMB, reservation.DownloadReserved)
			reservation.MonthlyUploadReserved = reservedForEnabledPeriod(voucher.MonthlyUploadLimitMB, reservation.UploadReserved)
			reservation.MonthlyDownloadReserved = reservedForEnabledPeriod(voucher.MonthlyDownloadLimitMB, reservation.DownloadReserved)
			reservation.UploadReserved = 0
			reservation.DownloadReserved = 0
			account.Reservations[tokenHash] = reservation
		}
		migrated.Accounts[key] = account
	}

	previous := voucherPeriodQuotaLedger
	voucherPeriodQuotaLedger = migrated
	if err := saveVoucherPeriodQuotaLedgerLocked(); err != nil {
		voucherPeriodQuotaLedger = previous
		return fmt.Errorf("persist recurring quota ledger schema migration: %w", err)
	}
	return nil
}

func recoverVoucherPeriodQuotaSessions(vouchers []Voucher) error {
	voucherByID := make(map[int]Voucher, len(vouchers))
	for _, voucher := range vouchers {
		if err := validateVoucherPeriodQuotaPolicy(voucher); err != nil {
			return fmt.Errorf("voucher %d recurring quota policy is invalid: %w", voucher.ID, err)
		}
		voucherByID[voucher.ID] = voucher
	}

	voucherPeriodQuotaMu.Lock()
	if err := loadVoucherPeriodQuotaLedgerLocked(); err != nil {
		voucherPeriodQuotaMu.Unlock()
		return fmt.Errorf("load recurring quota ledger during startup recovery: %w", err)
	}
	if err := migrateVoucherPeriodQuotaLedgerLocked(voucherByID); err != nil {
		voucherPeriodQuotaMu.Unlock()
		return fmt.Errorf("migrate recurring quota ledger during startup recovery: %w", err)
	}

	// Every outstanding reservation must have one matching durable voucher
	// binding. Never discard an orphan reservation or infer that it is safe to
	// grant the same allowance again.
	for accountKey, account := range voucherPeriodQuotaLedger.Accounts {
		if len(account.Reservations) == 0 {
			continue
		}
		voucherID, err := strconv.Atoi(accountKey)
		if err != nil || voucherID <= 0 {
			voucherPeriodQuotaMu.Unlock()
			return errors.New("recurring quota ledger contains an invalid voucher account")
		}
		voucher, exists := voucherByID[voucherID]
		if !exists || !voucherHasRecurringQuota(voucher) {
			voucherPeriodQuotaMu.Unlock()
			return fmt.Errorf("recurring quota ledger contains reservations for missing or non-recurring voucher %d", voucherID)
		}
		for tokenHash, reservation := range account.Reservations {
			matches := 0
			for _, binding := range voucher.DeviceBindings {
				if binding.SessionToken == "" {
					continue
				}
				bindingHash, hashErr := voucherPeriodQuotaTokenHash(binding.SessionToken)
				if hashErr == nil && bindingHash == tokenHash &&
					strings.EqualFold(binding.DeviceHash, reservation.DeviceHash) {
					matches++
				}
			}
			if matches != 1 {
				voucherPeriodQuotaMu.Unlock()
				return fmt.Errorf("voucher %d recurring quota reservation does not match exactly one durable session binding", voucherID)
			}
		}
	}
	voucherPeriodQuotaMu.Unlock()

	for _, voucher := range vouchers {
		if !voucherHasRecurringQuota(voucher) {
			continue
		}
		for _, binding := range voucher.DeviceBindings {
			token := strings.TrimSpace(binding.SessionToken)
			if token == "" {
				continue
			}
			tokenHash, err := voucherPeriodQuotaTokenHash(token)
			if err != nil {
				return fmt.Errorf("voucher %d has an invalid OpenNDS session token during recurring quota recovery", voucher.ID)
			}

			voucherPeriodQuotaMu.Lock()
			account := voucherPeriodQuotaLedger.Accounts[strconv.Itoa(voucher.ID)]
			reservation, exists := voucherPeriodQuotaReservation{}, false
			settled := false
			if account != nil {
				reservation, exists = account.Reservations[tokenHash]
				settled = !account.Settled[tokenHash].IsZero()
			}
			voucherPeriodQuotaMu.Unlock()
			if !exists {
				// Accounting may have committed before a later voucher/nft
				// cleanup failed. The settled marker proves we must not charge
				// the session twice; retry only the remaining binding cleanup.
				if settled {
					if err := finalizeVoucherNDSDeauth(token, newNftRuntime()); err != nil {
						return fmt.Errorf("finish cleanup for already-settled voucher %d session: %w", voucher.ID, err)
					}
					continue
				}
				return fmt.Errorf("voucher %d has an active session binding without a durable recurring quota reservation", voucher.ID)
			}
			if !strings.EqualFold(binding.DeviceHash, reservation.DeviceHash) {
				return fmt.Errorf("voucher %d recurring quota reservation device does not match its active binding", voucher.ID)
			}

			client, present, resolveErr := resolveNDSClientPresence(token)
			if resolveErr != nil {
				output, deauthErr := runNDSCommand("/usr/bin/ndsctl", "deauth", token)
				if deauthErr == nil && ndsctlDeauthSucceeded(output) {
					if err := finalizeRecoveredVoucherNDSDeauth(token, newNftRuntime()); err != nil {
						return fmt.Errorf("settle and finalize unavailable voucher %d session: %w", voucher.ID, err)
					}
					continue
				}
				return fmt.Errorf(
					"voucher %d recurring quota session state is unknown; reservation retained (lookup=%v, deauth output=%q, deauth error=%v)",
					voucher.ID, resolveErr, strings.TrimSpace(string(output)), deauthErr,
				)
			}
			if !present {
				// The complete OpenNDS client list was validated and proves this
				// exact session token is gone. Charge the full grant conservatively.
				if err := finalizeRecoveredVoucherNDSDeauth(token, newNftRuntime()); err != nil {
					return fmt.Errorf("settle and finalize absent voucher %d session: %w", voucher.ID, err)
				}
				continue
			}
			if client.Token != token {
				return fmt.Errorf("voucher %d resolver returned a different OpenNDS session token", voucher.ID)
			}
			switch client.State {
			case ndsStateAuthenticated, ndsStateAuthBlocked:
				daily, monthly, periodErr := voucherPeriodQuotaPeriodIDs(voucher, time.Now())
				stale := periodErr != nil
				if periodErr == nil {
					stale = (reservation.DailyPeriod != "" && reservation.DailyPeriod != daily) ||
						(reservation.MonthlyPeriod != "" && reservation.MonthlyPeriod != monthly)
				}
				scheduleVoucherPeriodQuotaBoundary(voucher, token, stale)
			case ndsStatePreauthenticated:
				if err := finalizeRecoveredVoucherNDSDeauth(token, newNftRuntime()); err != nil {
					return fmt.Errorf("settle and finalize preauthenticated voucher %d session: %w", voucher.ID, err)
				}
			default:
				return fmt.Errorf("voucher %d has unknown OpenNDS state %q; recurring reservation retained", voucher.ID, client.State)
			}
		}
	}
	return nil
}
