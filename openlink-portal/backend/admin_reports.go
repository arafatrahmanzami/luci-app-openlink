package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sort"
	"strconv"
	"time"
)

const maxAdminDataReportRows = 20

type adminVoucherLifetimeUsage struct {
	VoucherID        int    `json:"voucher_id"`
	PlanName         string `json:"plan_name,omitempty"`
	Used             bool   `json:"used"`
	UsageBytes       uint64 `json:"usage_bytes"`
	LimitBytes       uint64 `json:"limit_bytes"`
	UsagePercent     float64 `json:"usage_percent"`
}

type adminVoucherPeriodUsage struct {
	VoucherID                int    `json:"voucher_id"`
	PlanName                 string `json:"plan_name,omitempty"`
	Timezone                 string `json:"timezone"`
	DailyPeriod              string `json:"daily_period,omitempty"`
	DailyUploadUsedBytes     uint64 `json:"daily_upload_used_bytes,omitempty"`
	DailyDownloadUsedBytes   uint64 `json:"daily_download_used_bytes,omitempty"`
	DailyUploadReservedBytes uint64 `json:"daily_upload_reserved_bytes,omitempty"`
	DailyDownloadReservedBytes uint64 `json:"daily_download_reserved_bytes,omitempty"`
	DailyUploadLimitBytes    uint64 `json:"daily_upload_limit_bytes,omitempty"`
	DailyDownloadLimitBytes  uint64 `json:"daily_download_limit_bytes,omitempty"`
	MonthlyPeriod            string `json:"monthly_period,omitempty"`
	MonthlyUploadUsedBytes   uint64 `json:"monthly_upload_used_bytes,omitempty"`
	MonthlyDownloadUsedBytes uint64 `json:"monthly_download_used_bytes,omitempty"`
	MonthlyUploadReservedBytes uint64 `json:"monthly_upload_reserved_bytes,omitempty"`
	MonthlyDownloadReservedBytes uint64 `json:"monthly_download_reserved_bytes,omitempty"`
	MonthlyUploadLimitBytes  uint64 `json:"monthly_upload_limit_bytes,omitempty"`
	MonthlyDownloadLimitBytes uint64 `json:"monthly_download_limit_bytes,omitempty"`
}

type adminDataReportResponse struct {
	Source                         string                      `json:"source"`
	CapturedAt                     time.Time                   `json:"captured_at"`
	VoucherRecordCount             int                         `json:"voucher_record_count"`
	LifetimeTrackedVoucherCount    int                         `json:"lifetime_tracked_voucher_count"`
	LifetimeTrackedBytes           uint64                      `json:"lifetime_tracked_bytes"`
	TopLifetimeVoucherUsage        []adminVoucherLifetimeUsage `json:"top_lifetime_voucher_usage"`
	PeriodUsageAvailable           bool                        `json:"period_usage_available"`
	PeriodUsageReason              string                      `json:"period_usage_reason,omitempty"`
	DailyTrackedVoucherCount       int                         `json:"daily_tracked_voucher_count"`
	MonthlyTrackedVoucherCount     int                         `json:"monthly_tracked_voucher_count"`
	CurrentPeriodVoucherUsage      []adminVoucherPeriodUsage   `json:"current_period_voucher_usage"`
	TopDailyVoucherUsage           []adminVoucherPeriodUsage   `json:"top_daily_voucher_usage"`
	TopMonthlyVoucherUsage         []adminVoucherPeriodUsage   `json:"top_monthly_voucher_usage"`
}

func sumAdminDailyVoucherUsage(row adminVoucherPeriodUsage) uint64 {
	return saturatingQuotaAdd(row.DailyUploadUsedBytes, row.DailyDownloadUsedBytes)
}

func sumAdminMonthlyVoucherUsage(row adminVoucherPeriodUsage) uint64 {
	return saturatingQuotaAdd(row.MonthlyUploadUsedBytes, row.MonthlyDownloadUsedBytes)
}

func sortAdminLifetimeUsage(rows []adminVoucherLifetimeUsage) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].UsageBytes != rows[j].UsageBytes {
			return rows[i].UsageBytes > rows[j].UsageBytes
		}
		return rows[i].VoucherID < rows[j].VoucherID
	})
}

func sortAdminPeriodUsage(rows []adminVoucherPeriodUsage, daily bool) {
	sort.Slice(rows, func(i, j int) bool {
		left, right := sumAdminMonthlyVoucherUsage(rows[i]), sumAdminMonthlyVoucherUsage(rows[j])
		if daily {
			left, right = sumAdminDailyVoucherUsage(rows[i]), sumAdminDailyVoucherUsage(rows[j])
		}
		if left != right {
			return left > right
		}
		return rows[i].VoucherID < rows[j].VoucherID
	})
}

func buildAdminDataReport(
	vouchers []Voucher,
	ledger *voucherPeriodQuotaLedgerData,
	ledgerErr error,
	now time.Time,
) adminDataReportResponse {
	response := adminDataReportResponse{
		Source:                    "openlink_voucher_nft_quota_and_period_ledger",
		CapturedAt:                now.UTC(),
		VoucherRecordCount:        len(vouchers),
		PeriodUsageAvailable:      ledgerErr == nil && ledger != nil,
		TopLifetimeVoucherUsage:   []adminVoucherLifetimeUsage{},
		CurrentPeriodVoucherUsage: []adminVoucherPeriodUsage{},
		TopDailyVoucherUsage:      []adminVoucherPeriodUsage{},
		TopMonthlyVoucherUsage:    []adminVoucherPeriodUsage{},
	}
	if ledgerErr != nil || ledger == nil {
		response.PeriodUsageReason = "The recurring quota ledger is unavailable; daily/monthly usage is not reported."
	}

	for _, voucher := range vouchers {
		if voucher.DataLimit > 0 {
			limit, err := voucherQuotaLimitBytes(voucher)
			if err == nil {
				response.LifetimeTrackedVoucherCount++
				response.LifetimeTrackedBytes = saturatingQuotaAdd(response.LifetimeTrackedBytes, voucher.DataUsedBytes)
				percent := 0.0
				if limit > 0 {
					percent = float64(voucher.DataUsedBytes) * 100 / float64(limit)
					if percent > 100 {
						percent = 100
					}
				}
				response.TopLifetimeVoucherUsage = append(response.TopLifetimeVoucherUsage, adminVoucherLifetimeUsage{
					VoucherID: voucher.ID, PlanName: voucher.Name, Used: voucher.IsUsed,
					UsageBytes: voucher.DataUsedBytes, LimitBytes: limit, UsagePercent: percent,
				})
			}
		}

		hasDaily := voucher.DailyUploadLimitMB > 0 || voucher.DailyDownloadLimitMB > 0
		hasMonthly := voucher.MonthlyUploadLimitMB > 0 || voucher.MonthlyDownloadLimitMB > 0
		if !hasDaily && !hasMonthly {
			continue
		}
		if !response.PeriodUsageAvailable {
			continue
		}
		dailyPeriod, monthlyPeriod, err := voucherPeriodQuotaPeriodIDs(voucher, now)
		if err != nil {
			response.PeriodUsageAvailable = false
			response.PeriodUsageReason = "At least one voucher has an invalid quota timezone or period policy; daily/monthly totals are withheld."
			response.CurrentPeriodVoucherUsage = []adminVoucherPeriodUsage{}
			response.TopDailyVoucherUsage = []adminVoucherPeriodUsage{}
			response.TopMonthlyVoucherUsage = []adminVoucherPeriodUsage{}
			response.DailyTrackedVoucherCount = 0
			response.MonthlyTrackedVoucherCount = 0
			break
		}

		row := adminVoucherPeriodUsage{
			VoucherID: voucher.ID,
			PlanName: voucher.Name,
			Timezone: voucher.QuotaTimezone,
		}
		if hasDaily {
			response.DailyTrackedVoucherCount++
			row.DailyPeriod = dailyPeriod
			row.DailyUploadLimitBytes = voucherPeriodQuotaMBBytes(voucher.DailyUploadLimitMB)
			row.DailyDownloadLimitBytes = voucherPeriodQuotaMBBytes(voucher.DailyDownloadLimitMB)
		}
		if hasMonthly {
			response.MonthlyTrackedVoucherCount++
			row.MonthlyPeriod = monthlyPeriod
			row.MonthlyUploadLimitBytes = voucherPeriodQuotaMBBytes(voucher.MonthlyUploadLimitMB)
			row.MonthlyDownloadLimitBytes = voucherPeriodQuotaMBBytes(voucher.MonthlyDownloadLimitMB)
		}

		account := ledger.Accounts[strconv.Itoa(voucher.ID)]
		if account != nil {
			if hasDaily && account.DailyPeriod == dailyPeriod {
				row.DailyUploadUsedBytes = account.DailyUploadUsed
				row.DailyDownloadUsedBytes = account.DailyDownloadUsed
			}
			if hasMonthly && account.MonthlyPeriod == monthlyPeriod {
				row.MonthlyUploadUsedBytes = account.MonthlyUploadUsed
				row.MonthlyDownloadUsedBytes = account.MonthlyDownloadUsed
			}
			for _, reservation := range account.Reservations {
				if hasDaily && reservation.DailyPeriod == dailyPeriod {
					row.DailyUploadReservedBytes = saturatingQuotaAdd(row.DailyUploadReservedBytes, reservation.DailyUploadReserved)
					row.DailyDownloadReservedBytes = saturatingQuotaAdd(row.DailyDownloadReservedBytes, reservation.DailyDownloadReserved)
				}
				if hasMonthly && reservation.MonthlyPeriod == monthlyPeriod {
					row.MonthlyUploadReservedBytes = saturatingQuotaAdd(row.MonthlyUploadReservedBytes, reservation.MonthlyUploadReserved)
					row.MonthlyDownloadReservedBytes = saturatingQuotaAdd(row.MonthlyDownloadReservedBytes, reservation.MonthlyDownloadReserved)
				}
			}
		}
		response.CurrentPeriodVoucherUsage = append(response.CurrentPeriodVoucherUsage, row)
		if hasDaily {
			response.TopDailyVoucherUsage = append(response.TopDailyVoucherUsage, row)
		}
		if hasMonthly {
			response.TopMonthlyVoucherUsage = append(response.TopMonthlyVoucherUsage, row)
		}
	}

	sortAdminLifetimeUsage(response.TopLifetimeVoucherUsage)
	sortAdminPeriodUsage(response.TopDailyVoucherUsage, true)
	sortAdminPeriodUsage(response.TopMonthlyVoucherUsage, false)
	if len(response.TopLifetimeVoucherUsage) > maxAdminDataReportRows {
		response.TopLifetimeVoucherUsage = response.TopLifetimeVoucherUsage[:maxAdminDataReportRows]
	}
	if len(response.CurrentPeriodVoucherUsage) > maxAdminDataReportRows {
		response.CurrentPeriodVoucherUsage = response.CurrentPeriodVoucherUsage[:maxAdminDataReportRows]
	}
	if len(response.TopDailyVoucherUsage) > maxAdminDataReportRows {
		response.TopDailyVoucherUsage = response.TopDailyVoucherUsage[:maxAdminDataReportRows]
	}
	if len(response.TopMonthlyVoucherUsage) > maxAdminDataReportRows {
		response.TopMonthlyVoucherUsage = response.TopMonthlyVoucherUsage[:maxAdminDataReportRows]
	}
	return response
}

func readAdminDataReport(now time.Time) (adminDataReportResponse, error) {
	vouchers, err := getVouchers()
	if err != nil {
		return adminDataReportResponse{}, err
	}
	voucherPeriodQuotaMu.Lock()
	defer voucherPeriodQuotaMu.Unlock()
	ledgerErr := loadVoucherPeriodQuotaLedgerLocked()
	if ledgerErr != nil {
		return buildAdminDataReport(vouchers, nil, ledgerErr, now), nil
	}
	return buildAdminDataReport(vouchers, voucherPeriodQuotaLedger, nil, now), nil
}

func adminDataReportHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"GET required"}`, http.StatusMethodNotAllowed)
		return
	}
	report, err := readAdminDataReport(time.Now())
	if err != nil {
		log.Printf("OpenLink data report unavailable: %v", err)
		http.Error(w, `{"error":"Data report is unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	_ = json.NewEncoder(w).Encode(report)
}
