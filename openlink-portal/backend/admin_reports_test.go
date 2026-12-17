package main

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBuildAdminDataReportUsesOnlyVoucherQuotaCounters(t *testing.T) {
	now := time.Date(2026, 12, 12, 6, 0, 0, 0, time.UTC)
	vouchers := []Voucher{
		{
			ID: 1, Code: "DO-NOT-RETURN-THIS-CODE", Name: "Daily Plan",
			DataLimit: 100, DataUsedBytes: 40_000_000, IsUsed: true,
			DailyUploadLimitMB: 20, DailyDownloadLimitMB: 30,
			MonthlyUploadLimitMB: 100, MonthlyDownloadLimitMB: 200,
			QuotaTimezone: "Asia/Dhaka",
		},
		{
			ID: 2, Code: "SECOND-SECRET", Name: "Recurring Only",
			DataUsedBytes: 900_000_000, DailyUploadLimitMB: 10,
			DailyDownloadLimitMB: 0, QuotaTimezone: "Asia/Dhaka",
		},
		{
			ID: 3, Code: "UNTRACKED-SECRET", Name: "Unlimited Plan",
			DataUsedBytes: 999_999_999,
		},
	}
	ledger := &voucherPeriodQuotaLedgerData{
		Version: voucherPeriodQuotaLedgerVersion,
		Accounts: map[string]*voucherPeriodQuotaAccount{
			"1": {
				DailyPeriod: "2026-12-12", MonthlyPeriod: "2026-12",
				DailyUploadUsed: 8_000_000, DailyDownloadUsed: 12_000_000,
				MonthlyUploadUsed: 30_000_000, MonthlyDownloadUsed: 50_000_000,
				Reservations: map[string]voucherPeriodQuotaReservation{
					"session-a": {
						DailyPeriod: "2026-12-12", MonthlyPeriod: "2026-12",
						DailyUploadReserved: 1_000_000, DailyDownloadReserved: 2_000_000,
						MonthlyUploadReserved: 1_000_000, MonthlyDownloadReserved: 2_000_000,
					},
				},
			},
			"2": {
				DailyPeriod:     "2026-12-12",
				DailyUploadUsed: 4_000_000,
				Reservations:    map[string]voucherPeriodQuotaReservation{},
			},
		},
	}
	report := buildAdminDataReport(vouchers, ledger, nil, now)
	if report.VoucherRecordCount != 3 || report.LifetimeTrackedVoucherCount != 1 ||
		report.LifetimeTrackedBytes != 40_000_000 {
		t.Fatalf("lifetime report must include only vouchers with a configured lifetime quota: %#v", report)
	}
	if len(report.TopLifetimeVoucherUsage) != 1 {
		t.Fatalf("top lifetime rows = %#v", report.TopLifetimeVoucherUsage)
	}
	top := report.TopLifetimeVoucherUsage[0]
	if top.VoucherID != 1 || top.UsageBytes != 40_000_000 || top.LimitBytes == 0 || top.UsagePercent <= 0 {
		t.Fatalf("top lifetime voucher usage = %#v", top)
	}
	if !report.PeriodUsageAvailable || report.DailyTrackedVoucherCount != 2 ||
		report.MonthlyTrackedVoucherCount != 1 || len(report.CurrentPeriodVoucherUsage) != 2 {
		t.Fatalf("current period report = %#v", report)
	}
	var first adminVoucherPeriodUsage
	for _, row := range report.CurrentPeriodVoucherUsage {
		if row.VoucherID == 1 {
			first = row
		}
	}
	if first.DailyPeriod != "2026-12-12" || first.MonthlyPeriod != "2026-12" ||
		first.DailyUploadUsedBytes != 8_000_000 || first.DailyDownloadUsedBytes != 12_000_000 ||
		first.DailyUploadReservedBytes != 1_000_000 || first.DailyDownloadReservedBytes != 2_000_000 ||
		first.MonthlyUploadUsedBytes != 30_000_000 || first.MonthlyDownloadUsedBytes != 50_000_000 {
		t.Fatalf("voucher directional period usage = %#v", first)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "DO-NOT-RETURN-THIS-CODE") ||
		strings.Contains(string(encoded), "SECOND-SECRET") ||
		strings.Contains(string(encoded), "UNTRACKED-SECRET") {
		t.Fatal("data report must never expose voucher redemption codes")
	}
}

func TestBuildAdminDataReportSeparatesLedgerFailureFromLifetimeUsage(t *testing.T) {
	vouchers := []Voucher{
		{ID: 1, Code: "SECRET", Name: "Quota Plan", DataLimit: 50, DataUsedBytes: 12_000_000,
			DailyUploadLimitMB: 5, QuotaTimezone: "Asia/Dhaka"},
	}
	report := buildAdminDataReport(vouchers, nil, errors.New("quota ledger unavailable"), time.Now().UTC())
	if report.LifetimeTrackedBytes != 12_000_000 || len(report.TopLifetimeVoucherUsage) != 1 {
		t.Fatalf("lifetime quota data should remain available: %#v", report)
	}
	if report.PeriodUsageAvailable || report.PeriodUsageReason == "" ||
		report.DailyTrackedVoucherCount != 0 || len(report.CurrentPeriodVoucherUsage) != 0 {
		t.Fatalf("unavailable period ledger was reported as zero usage: %#v", report)
	}
}

func TestBuildAdminDataReportDoesNotReuseStalePeriodCounters(t *testing.T) {
	now := time.Date(2026, 12, 12, 6, 0, 0, 0, time.UTC)
	vouchers := []Voucher{{
		ID: 7, Name: "Daily", DailyUploadLimitMB: 10, QuotaTimezone: "Asia/Dhaka",
	}}
	ledger := &voucherPeriodQuotaLedgerData{
		Version: voucherPeriodQuotaLedgerVersion,
		Accounts: map[string]*voucherPeriodQuotaAccount{
			"7": {DailyPeriod: "2026-12-11", DailyUploadUsed: 9_000_000},
		},
	}
	report := buildAdminDataReport(vouchers, ledger, nil, now)
	if !report.PeriodUsageAvailable || len(report.CurrentPeriodVoucherUsage) != 1 {
		t.Fatalf("period report unavailable: %#v", report)
	}
	if report.CurrentPeriodVoucherUsage[0].DailyPeriod != "2026-12-12" ||
		report.CurrentPeriodVoucherUsage[0].DailyUploadUsedBytes != 0 {
		t.Fatalf("stale prior-day usage was carried forward: %#v", report.CurrentPeriodVoucherUsage[0])
	}
}

func TestBuildAdminDataReportWithholdsAllPeriodRowsForInvalidTimezone(t *testing.T) {
	vouchers := []Voucher{
		{ID: 1, Name: "Good", DailyUploadLimitMB: 10, QuotaTimezone: "Asia/Dhaka"},
		{ID: 2, Name: "Bad", MonthlyDownloadLimitMB: 10, QuotaTimezone: "Not/A_Zone"},
	}
	ledger := &voucherPeriodQuotaLedgerData{Version: voucherPeriodQuotaLedgerVersion, Accounts: map[string]*voucherPeriodQuotaAccount{}}
	report := buildAdminDataReport(vouchers, ledger, nil, time.Now().UTC())
	if report.PeriodUsageAvailable || report.PeriodUsageReason == "" ||
		len(report.CurrentPeriodVoucherUsage) != 0 || report.DailyTrackedVoucherCount != 0 ||
		report.MonthlyTrackedVoucherCount != 0 {
		t.Fatalf("invalid timezone must withhold period totals: %#v", report)
	}
}

func TestAdminDataReportHandlerRequiresGET(t *testing.T) {
	request := httptest.NewRequest("POST", "/admin/reports", strings.NewReader("{}"))
	result := httptest.NewRecorder()
	adminDataReportHandler(result, request)
	if result.Code != 405 || result.Header().Get("Allow") != "GET" {
		t.Fatalf("POST response = %d Allow=%q", result.Code, result.Header().Get("Allow"))
	}
}
