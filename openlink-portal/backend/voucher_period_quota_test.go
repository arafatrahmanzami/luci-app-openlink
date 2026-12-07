package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func isolateVoucherPeriodQuotaLedger(t *testing.T) {
	t.Helper()
	oldPath, oldLoaded, oldLedger := voucherPeriodQuotaLedgerPath, voucherPeriodQuotaLedgerLoaded, voucherPeriodQuotaLedger
	oldTimers := voucherPeriodQuotaTimers
	voucherPeriodQuotaLedgerPath = filepath.Join(t.TempDir(), "period-quota.json")
	voucherPeriodQuotaLedgerLoaded = false
	voucherPeriodQuotaLedger = nil
	voucherPeriodQuotaTimersMu.Lock()
	voucherPeriodQuotaTimers = map[string]*time.Timer{}
	voucherPeriodQuotaTimersMu.Unlock()
	t.Cleanup(func() {
		voucherPeriodQuotaLedgerPath, voucherPeriodQuotaLedgerLoaded, voucherPeriodQuotaLedger = oldPath, oldLoaded, oldLedger
		voucherPeriodQuotaTimersMu.Lock()
		for _, timer := range voucherPeriodQuotaTimers {
			timer.Stop()
		}
		voucherPeriodQuotaTimers = oldTimers
		voucherPeriodQuotaTimersMu.Unlock()
	})
}

func testPeriodVoucher() Voucher {
	return Voucher{
		ID: 81, DailyUploadLimitMB: 10, DailyDownloadLimitMB: 20,
		MonthlyUploadLimitMB: 100, MonthlyDownloadLimitMB: 200, MaxDevices: 2,
		QuotaTimezone: "Asia/Dhaka",
	}
}

func TestVoucherPeriodQuotaPolicyValidation(t *testing.T) {
	tests := []struct {
		name    string
		voucher Voucher
		wantErr bool
	}{
		{"disabled without timezone", Voucher{ID: 1}, false},
		{"enabled without timezone", Voucher{DailyUploadLimitMB: 1}, true},
		{"invalid timezone", Voucher{DailyUploadLimitMB: 1, QuotaTimezone: "Mars/Olympus"}, true},
		{"negative limit", Voucher{DailyUploadLimitMB: -1, QuotaTimezone: "UTC"}, true},
		{"valid daily monthly", testPeriodVoucher(), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateVoucherPeriodQuotaPolicy(tt.voucher)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error=%v wantErr=%v", err, tt.wantErr)
			}
		})
	}
}

func TestVoucherPeriodQuotaGrantUsesSmallestEnabledAllowance(t *testing.T) {
	got, reserved, err := quotaGrantForDirection(10, 50, 2_000_000, 1_000_000, 8_000_000, 0, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got != 6835 || reserved != 6_999_040 {
		t.Fatalf("grant=%d KiB, reserved=%d bytes", got, reserved)
	}

	got, reserved, err = quotaGrantForDirection(0, 50, 0, 0, 8_000_000, 0, 2000, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got != 2000 || reserved != 2_048_000 {
		t.Fatalf("inherited cap grant=%d KiB reserved=%d bytes", got, reserved)
	}
}

func TestVoucherPeriodQuotaReservationsPreventConcurrentOvergrant(t *testing.T) {
	isolateVoucherPeriodQuotaLedger(t)
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	v := testPeriodVoucher()
	first, releaseFirst, err := reserveVoucherPeriodQuotaForDevice(v, strings.Repeat("a", 64), "session-token-0001", ndsAuthLimits{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if first.UploadQuota != 4882 || first.DownloadQuota != 9765 {
		t.Fatalf("first quotas: %#v", first)
	}

	second, releaseSecond, err := reserveVoucherPeriodQuotaForDevice(v, strings.Repeat("b", 64), "session-token-0002", ndsAuthLimits{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if second.UploadQuota != 4883 || second.DownloadQuota != 9766 {
		t.Fatalf("second quotas should receive the remaining half: %#v", second)
	}
	if err := releaseFirst(); err != nil {
		t.Fatal(err)
	}
	if err := releaseSecond(); err != nil {
		t.Fatal(err)
	}

	third, releaseThird, err := reserveVoucherPeriodQuotaForDevice(v, strings.Repeat("c", 64), "session-token-0003", ndsAuthLimits{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if third.UploadQuota != 4882 {
		t.Fatalf("released reservation not restored: %#v", third)
	}
	if err := releaseThird(); err != nil {
		t.Fatal(err)
	}
}

func TestVoucherPeriodQuotaSettlementIsIdempotentAndUsesOpenNDSCounters(t *testing.T) {
	isolateVoucherPeriodQuotaLedger(t)
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	v := testPeriodVoucher()
	token := "session-token-settlement-01"
	device := strings.Repeat("d", 64)
	_, _, err := reserveVoucherPeriodQuotaForDevice(v, device, token, ndsAuthLimits{}, now)
	if err != nil {
		t.Fatal(err)
	}
	custom := "ol1:81:" + device
	if err := settleVoucherPeriodQuotaDeauth(token, 1_250_000, 2_500_000, true, custom); err != nil {
		t.Fatal(err)
	}
	if err := settleVoucherPeriodQuotaDeauth(token, 1_250_000, 2_500_000, true, custom); err != nil {
		t.Fatal(err)
	}

	voucherPeriodQuotaMu.Lock()
	account := voucherPeriodQuotaLedger.Accounts["81"]
	voucherPeriodQuotaMu.Unlock()
	if account.DailyUploadUsed != 2_500_000 || account.DailyDownloadUsed != 1_250_000 ||
		account.MonthlyUploadUsed != 2_500_000 || account.MonthlyDownloadUsed != 1_250_000 {
		t.Fatalf("incorrect settled usage: %#v", account)
	}
	if len(account.Reservations) != 0 || len(account.Settled) != 1 {
		t.Fatalf("reservation/settlement state: %#v", account)
	}
}

func TestVoucherPeriodQuotaRolloverWaitsForActiveSession(t *testing.T) {
	isolateVoucherPeriodQuotaLedger(t)
	v := testPeriodVoucher()
	day1 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	_, _, err := reserveVoucherPeriodQuotaForDevice(v, strings.Repeat("e", 64), "session-token-rollover", ndsAuthLimits{}, day1)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = reserveVoucherPeriodQuotaForDevice(v, strings.Repeat("f", 64), "session-token-next", ndsAuthLimits{}, day1.Add(24*time.Hour))
	if err == nil || !strings.Contains(err.Error(), "rollover") {
		t.Fatalf("expected rollover block, got %v", err)
	}
}

func TestVoucherPeriodQuotaUnknownCounterAndWrongCustomDataFailClosed(t *testing.T) {
	isolateVoucherPeriodQuotaLedger(t)
	v := testPeriodVoucher()
	token := "session-token-failclosed"
	device := strings.Repeat("9", 64)
	_, _, err := reserveVoucherPeriodQuotaForDevice(v, device, token, ndsAuthLimits{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := settleVoucherPeriodQuotaDeauth(token, 0, 0, false, ""); err == nil {
		t.Fatal("missing counters accepted")
	}
	if err := settleVoucherPeriodQuotaDeauth(token, 0, 0, true, base64.StdEncoding.EncodeToString([]byte("ol1:82:"+device))); err == nil {
		t.Fatal("wrong voucher custom data accepted")
	}
	if !voucherPeriodQuotaReservationExists(token) {
		t.Fatal("failed settlement released reservation")
	}
}

func TestVoucherPeriodQuotaKiBRoundingNeverOvergrants(t *testing.T) {
	got, reserved, err := quotaGrantForDirection(0, 0, 0, 0, 0, 0, 77, 1)
	if err != nil || got != 77 || reserved != 0 {
		t.Fatalf("unconstrained quota should inherit 77 KiB: got=%d KiB reserved=%d bytes err=%v", got, reserved, err)
	}
	got, reserved, err = quotaGrantForDirection(0, 1, 0, 0, 0, 0, 0, 16)
	if err != nil || got != 61 || reserved != 62_464 {
		t.Fatalf("enforceable allowance should round down to 61 KiB: got=%d reserved=%d err=%v", got, reserved, err)
	}
}

func TestVoucherPeriodQuotaSettlementIgnoresUnreservedTrialCustomData(t *testing.T) {
	isolateVoucherPeriodQuotaLedger(t)
	if err := settleVoucherPeriodQuotaDeauth("trial-session-token", 0, 0, false, "not-a-voucher-custom-value"); err != nil {
		t.Fatalf("unreserved Trial/Provider Pass callback should be ignored: %v", err)
	}
}

func TestVoucherPeriodQuotaDailyAndMonthlyCountersRemainIndependent(t *testing.T) {
	for _, tc := range []struct {
		name        string
		voucher     Voucher
		wantDaily   bool
		wantMonthly bool
	}{
		{
			name:      "daily only",
			voucher:   Voucher{ID: 91, DailyUploadLimitMB: 5, QuotaTimezone: "Asia/Dhaka"},
			wantDaily: true,
		},
		{
			name:        "monthly only",
			voucher:     Voucher{ID: 92, MonthlyDownloadLimitMB: 5, QuotaTimezone: "Asia/Dhaka"},
			wantMonthly: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateVoucherPeriodQuotaLedger(t)
			tc.voucher.MaxDevices = 1
			device := strings.Repeat("a", 64)
			token := "session-token-" + strings.ReplaceAll(tc.name, " ", "-")
			_, _, err := reserveVoucherPeriodQuotaForDevice(tc.voucher, device, token, ndsAuthLimits{}, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			custom := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("ol1:%d:%s", tc.voucher.ID, device)))
			if err := settleVoucherPeriodQuotaDeauth(token, 1024, 2048, true, custom); err != nil {
				t.Fatal(err)
			}

			voucherPeriodQuotaMu.Lock()
			account := voucherPeriodQuotaLedger.Accounts[strconv.Itoa(tc.voucher.ID)]
			voucherPeriodQuotaMu.Unlock()
			if (account.DailyUploadUsed > 0 || account.DailyDownloadUsed > 0) != tc.wantDaily {
				t.Fatalf("daily usage changed unexpectedly: %#v", account)
			}
			if (account.MonthlyUploadUsed > 0 || account.MonthlyDownloadUsed > 0) != tc.wantMonthly {
				t.Fatalf("monthly usage changed unexpectedly: %#v", account)
			}
			if tc.name == "daily only" && (account.DailyUploadUsed != 2048 || account.DailyDownloadUsed != 0) {
				t.Fatalf("daily directional counters are wrong: %#v", account)
			}
			if tc.name == "monthly only" && (account.MonthlyUploadUsed != 0 || account.MonthlyDownloadUsed != 1024) {
				t.Fatalf("monthly directional counters are wrong: %#v", account)
			}
		})
	}
}

func TestVoucherPeriodQuotaMixedPeriodsKeepDirectionsIndependent(t *testing.T) {
	isolateVoucherPeriodQuotaLedger(t)
	v := Voucher{
		ID:                   84,
		DailyDownloadLimitMB: 5,
		MonthlyUploadLimitMB: 10,
		MaxDevices:           1,
		QuotaTimezone:        "Asia/Dhaka",
	}
	device := strings.Repeat("8", 64)
	token := "session-token-mixed-direction-periods"
	limits, release, err := reserveVoucherPeriodQuotaForDevice(v, device, token, ndsAuthLimits{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if limits.UploadQuota != 9765 || limits.DownloadQuota != 4882 {
		t.Fatalf("mixed-direction limits are wrong: %#v", limits)
	}
	_ = release

	voucherPeriodQuotaMu.Lock()
	account := voucherPeriodQuotaLedger.Accounts["84"]
	reservation := account.Reservations[mustVoucherPeriodQuotaTokenHash(t, token)]
	voucherPeriodQuotaMu.Unlock()
	if reservation.DailyUploadReserved != 0 || reservation.DailyDownloadReserved != 4_999_168 ||
		reservation.MonthlyUploadReserved != 9_999_360 || reservation.MonthlyDownloadReserved != 0 {
		t.Fatalf("reservation was not separated by direction and period: %#v", reservation)
	}

	dailyUp, dailyDown := reservationTotals(account, reservation.DailyPeriod, true)
	monthlyUp, monthlyDown := reservationTotals(account, reservation.MonthlyPeriod, false)
	if dailyUp != 0 || dailyDown != reservation.DailyDownloadReserved ||
		monthlyUp != reservation.MonthlyUploadReserved || monthlyDown != 0 {
		t.Fatalf("reservation totals mixed period/direction dimensions: daily=(%d,%d), monthly=(%d,%d)", dailyUp, dailyDown, monthlyUp, monthlyDown)
	}
	custom := "ol1:84:" + device
	if err := settleVoucherPeriodQuotaDeauth(token, 1024, 2048, true, custom); err != nil {
		t.Fatal(err)
	}

	voucherPeriodQuotaMu.Lock()
	account = voucherPeriodQuotaLedger.Accounts["84"]
	voucherPeriodQuotaMu.Unlock()
	if account.DailyUploadUsed != 0 || account.DailyDownloadUsed != 1024 ||
		account.MonthlyUploadUsed != 2048 || account.MonthlyDownloadUsed != 0 {
		t.Fatalf("usage was attributed to the wrong period/direction: %#v", account)
	}
}

func mustVoucherPeriodQuotaTokenHash(t *testing.T, token string) string {
	t.Helper()
	hash, err := voucherPeriodQuotaTokenHash(token)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestVoucherPeriodQuotaConservativeRecoveryPreservesDirections(t *testing.T) {
	isolateVoucherPeriodQuotaLedger(t)
	v := Voucher{
		ID:                   86,
		DailyDownloadLimitMB: 5,
		MonthlyUploadLimitMB: 10,
		MaxDevices:           1,
		QuotaTimezone:        "Asia/Dhaka",
	}
	device := strings.Repeat("6", 64)
	token := "session-token-recovery-directional"
	limits, _, err := reserveVoucherPeriodQuotaForDevice(v, device, token, ndsAuthLimits{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := settleVoucherPeriodQuotaReservationAsSpent(token); err != nil {
		t.Fatal(err)
	}

	voucherPeriodQuotaMu.Lock()
	account := voucherPeriodQuotaLedger.Accounts["86"]
	voucherPeriodQuotaMu.Unlock()
	if account.DailyUploadUsed != 0 || account.DailyDownloadUsed != uint64(limits.DownloadQuota)*1024 ||
		account.MonthlyUploadUsed != uint64(limits.UploadQuota)*1024 || account.MonthlyDownloadUsed != 0 {
		t.Fatalf("conservative recovery charged the wrong period/direction: %#v", account)
	}
}

func TestVoucherPeriodQuotaLegacyLedgerMigrationSeparatesDimensions(t *testing.T) {
	isolateVoucherPeriodQuotaLedger(t)
	v := Voucher{
		ID:                   85,
		DailyDownloadLimitMB: 5,
		MonthlyUploadLimitMB: 10,
		MaxDevices:           1,
		QuotaTimezone:        "Asia/Dhaka",
	}
	token := "session-token-legacy-migration"
	hash := mustVoucherPeriodQuotaTokenHash(t, token)
	account := newVoucherPeriodQuotaAccount()
	account.DailyPeriod = "2026-12-07"
	account.MonthlyPeriod = "2026-12"
	account.Reservations[hash] = voucherPeriodQuotaReservation{
		DeviceHash:       strings.Repeat("7", 64),
		DailyPeriod:      account.DailyPeriod,
		MonthlyPeriod:    account.MonthlyPeriod,
		UploadReserved:   9_999_360,
		DownloadReserved: 4_999_168,
		CreatedAt:        time.Now().UTC(),
	}
	legacy := voucherPeriodQuotaLedgerData{Version: 1, Accounts: map[string]*voucherPeriodQuotaAccount{"85": account}}
	if err := writeJSONAtomic(voucherPeriodQuotaPath(), legacy, 0600); err != nil {
		t.Fatal(err)
	}

	voucherPeriodQuotaMu.Lock()
	voucherPeriodQuotaLedgerLoaded = false
	voucherPeriodQuotaLedger = nil
	if err := loadVoucherPeriodQuotaLedgerLocked(); err != nil {
		voucherPeriodQuotaMu.Unlock()
		t.Fatal(err)
	}
	if err := migrateVoucherPeriodQuotaLedgerLocked(map[int]Voucher{85: v}); err != nil {
		voucherPeriodQuotaMu.Unlock()
		t.Fatal(err)
	}
	migrated := voucherPeriodQuotaLedger.Accounts["85"].Reservations[hash]
	version := voucherPeriodQuotaLedger.Version
	voucherPeriodQuotaMu.Unlock()

	if version != voucherPeriodQuotaLedgerVersion ||
		migrated.DailyUploadReserved != 0 || migrated.DailyDownloadReserved != 4_999_168 ||
		migrated.MonthlyUploadReserved != 9_999_360 || migrated.MonthlyDownloadReserved != 0 ||
		migrated.UploadReserved != 0 || migrated.DownloadReserved != 0 {
		t.Fatalf("legacy recurring quota migration is incorrect: version=%d reservation=%#v", version, migrated)
	}
}

func TestVoucherPeriodQuotaLedgerReloadRetainsReservations(t *testing.T) {
	isolateVoucherPeriodQuotaLedger(t)
	v := testPeriodVoucher()
	_, _, err := reserveVoucherPeriodQuotaForDevice(v, strings.Repeat("b", 64), "session-token-persist", ndsAuthLimits{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	voucherPeriodQuotaMu.Lock()
	voucherPeriodQuotaLedgerLoaded = false
	voucherPeriodQuotaLedger = nil
	voucherPeriodQuotaMu.Unlock()
	if !voucherPeriodQuotaReservationExists("session-token-persist") {
		t.Fatal("reservation was not recovered from the durable ledger")
	}
}
func TestVoucherPeriodQuotaCustomAcceptsRawNDSCTLAndBase64FASValues(t *testing.T) {
	device := strings.Repeat("a", 64)
	raw := "ol1:83:" + device
	id, hash, err := parseVoucherPeriodQuotaCustom(raw)
	if err != nil || id != 83 || hash != device {
		t.Fatalf("raw ndsctl custom data parsed as id=%d hash=%q err=%v", id, hash, err)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(raw))
	id, hash, err = parseVoucherPeriodQuotaCustom(encoded)
	if err != nil || id != 83 || hash != device {
		t.Fatalf("base64 FAS custom data parsed as id=%d hash=%q err=%v", id, hash, err)
	}
}

func TestVoucherPeriodQuotaRecoveryChargesUnsettledReservationConservatively(t *testing.T) {
	isolateVoucherPeriodQuotaLedger(t)
	v := testPeriodVoucher()
	token := "session-token-recovery-spent"
	device := strings.Repeat("c", 64)
	limits, _, err := reserveVoucherPeriodQuotaForDevice(v, device, token, ndsAuthLimits{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := settleVoucherPeriodQuotaReservationAsSpent(token); err != nil {
		t.Fatal(err)
	}

	voucherPeriodQuotaMu.Lock()
	account := voucherPeriodQuotaLedger.Accounts[strconv.Itoa(v.ID)]
	voucherPeriodQuotaMu.Unlock()
	wantUpload := uint64(limits.UploadQuota) * 1024
	wantDownload := uint64(limits.DownloadQuota) * 1024
	if account.DailyUploadUsed != wantUpload || account.MonthlyUploadUsed != wantUpload ||
		account.DailyDownloadUsed != wantDownload || account.MonthlyDownloadUsed != wantDownload {
		t.Fatalf("unsettled reservation was not charged in full: %#v want upload=%d download=%d", account, wantUpload, wantDownload)
	}
	if len(account.Reservations) != 0 || len(account.Settled) != 1 {
		t.Fatalf("recovered reservation state is not settled: %#v", account)
	}
	if err := settleVoucherPeriodQuotaReservationAsSpent(token); err != nil {
		t.Fatalf("duplicate recovery settlement: %v", err)
	}
	voucherPeriodQuotaMu.Lock()
	account = voucherPeriodQuotaLedger.Accounts[strconv.Itoa(v.ID)]
	voucherPeriodQuotaMu.Unlock()
	if account.DailyUploadUsed != wantUpload || account.DailyDownloadUsed != wantDownload {
		t.Fatalf("duplicate recovery settlement double charged quota: %#v", account)
	}
}

func TestVoucherPeriodQuotaTimezoneChangeRequiresNoReservationOrCurrentUse(t *testing.T) {
	isolateVoucherPeriodQuotaLedger(t)
	v := testPeriodVoucher()
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	token := "session-token-timezone-change"
	_, _, err := reserveVoucherPeriodQuotaForDevice(v, strings.Repeat("d", 64), token, ndsAuthLimits{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateVoucherPeriodQuotaTimezoneChange(v.ID, v, "UTC", now); !errors.Is(err, errVoucherHasActiveClients) {
		t.Fatalf("timezone change with active reservation should conflict, got %v", err)
	}
	if err := settleVoucherPeriodQuotaReservationAsSpent(token); err != nil {
		t.Fatal(err)
	}
	if err := validateVoucherPeriodQuotaTimezoneChange(v.ID, v, "UTC", now); !errors.Is(err, errVoucherHasActiveClients) {
		t.Fatalf("timezone change during a used quota period should conflict, got %v", err)
	}
}

func TestVoucherPeriodQuotaOverflowSaturates(t *testing.T) {
	if got := saturatingQuotaAdd(math.MaxUint64-1, 2); got != math.MaxUint64 {
		t.Fatalf("got %d", got)
	}
}
