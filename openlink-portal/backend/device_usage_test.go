package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func isolateDeviceUsageStorage(t *testing.T, vouchers []Voucher) {
	t.Helper()
	oldDir := dataDir
	dataDir = t.TempDir()
	dataMutex.Lock()
	oldVouchers := vouchersCache
	vouchersCache = append([]Voucher(nil), vouchers...)
	dataMutex.Unlock()
	t.Cleanup(func() {
		dataMutex.Lock()
		vouchersCache = oldVouchers
		dataMutex.Unlock()
		dataDir = oldDir
	})
}

func deviceUsageTestVoucher(token string, updated time.Time) Voucher {
	return Voucher{
		ID: 71,
		DeviceBindings: []DeviceBinding{{
			DeviceHash:   strings.Repeat("a", 64),
			IP:           "192.0.2.71",
			MAC:          "02:00:00:00:00:71",
			SessionToken: token,
			UpdatedAt:    updated,
		}},
	}
}

func readDeviceUsageForTest(t *testing.T) deviceUsageLedger {
	t.Helper()
	deviceUsageMu.Lock()
	defer deviceUsageMu.Unlock()
	ledger, err := loadDeviceUsageLedgerLocked()
	if err != nil {
		t.Fatal(err)
	}
	return ledger
}

func TestRecordOpenNDSDeauthUsagePersistsAndDeduplicates(t *testing.T) {
	const token = "usage-session-token-71"
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	started := now.Add(-5 * time.Minute)
	isolateDeviceUsageStorage(t, []Voucher{deviceUsageTestVoucher(token, started)})

	custom := "ol1:71:" + strings.Repeat("a", 64)
	args := []string{
		token, "02:00:00:00:00:71", "1234", "5678",
		strconv.FormatInt(started.Unix(), 10), strconv.FormatInt(now.Unix(), 10),
		"client_deauth", custom,
	}
	record := func() error {
		return recordOpenNDSDeauthUsage(
			args[0], args[1], args[2], args[3], args[4], args[5],
			args[6], args[7], now,
		)
	}
	if err := record(); err != nil {
		t.Fatalf("record session: %v", err)
	}
	if err := record(); err != nil {
		t.Fatalf("retry duplicate callback: %v", err)
	}

	ledger := readDeviceUsageForTest(t)
	if len(ledger.Devices) != 1 {
		t.Fatalf("device records = %d, want 1", len(ledger.Devices))
	}
	got := ledger.Devices[0]
	if got.MAC != "02:00:00:00:00:71" || got.SessionCount != 1 {
		t.Fatalf("unexpected device/session identity: %#v", got)
	}
	if got.TotalDownloadBytes != 1234 || got.TotalUploadBytes != 5678 {
		t.Fatalf("totals download=%d upload=%d", got.TotalDownloadBytes, got.TotalUploadBytes)
	}
	if len(got.RecentSessions) != 1 || !got.RecentSessions[0].CountersAvailable ||
		!got.RecentSessions[0].TimesAvailable || got.RecentSessions[0].DeauthReason != "client_deauth" {
		t.Fatalf("recent session metadata is incomplete: %#v", got.RecentSessions)
	}
	if got.RecentSessions[0].StartedAt.Unix() != started.Unix() ||
		got.RecentSessions[0].EndedAt.Unix() != now.Unix() {
		t.Fatalf("unexpected session times: %#v", got.RecentSessions[0])
	}

	data, err := os.ReadFile(filepath.Join(dataDir, "device_usage.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), token) {
		t.Fatal("raw OpenNDS session token was persisted")
	}
	if len(got.SeenSessionHashes) != 1 || !validDeviceUsageHash(got.SeenSessionHashes[0]) {
		t.Fatalf("session token digest is missing or invalid: %#v", got.SeenSessionHashes)
	}
}

func TestRecordOpenNDSDeauthUsageDoesNotInventMissingCounters(t *testing.T) {
	const token = "usage-session-token-no-counters"
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	started := now.Add(-time.Minute)
	isolateDeviceUsageStorage(t, nil)

	if err := recordOpenNDSDeauthUsage(
		token, "02:00:00:00:00:72", "", "",
		strconv.FormatInt(started.Unix(), 10), strconv.FormatInt(now.Unix(), 10),
		"idle_deauth", "ZW1wdHk=", now,
	); err != nil {
		t.Fatalf("record counterless session: %v", err)
	}
	ledger := readDeviceUsageForTest(t)
	got := ledger.Devices[0]
	if got.SessionCount != 1 || got.TotalUploadBytes != 0 || got.TotalDownloadBytes != 0 {
		t.Fatalf("counterless event changed totals: %#v", got)
	}
	if len(got.RecentSessions) != 1 || got.RecentSessions[0].CountersAvailable {
		t.Fatalf("counterless event was incorrectly marked as measured: %#v", got.RecentSessions)
	}
}

func TestRecordOpenNDSDeauthUsageRejectsVoucherIdentityMismatch(t *testing.T) {
	const token = "usage-session-token-mismatch"
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	started := now.Add(-time.Minute)
	isolateDeviceUsageStorage(t, []Voucher{deviceUsageTestVoucher(token, started)})

	tests := []struct {
		name   string
		mac    string
		custom string
	}{
		{
			name:   "MAC mismatch",
			mac:    "02:00:00:00:00:99",
			custom: "ol1:71:" + strings.Repeat("a", 64),
		},
		{
			name:   "voucher device hash mismatch",
			mac:    "02:00:00:00:00:71",
			custom: "ol1:71:" + strings.Repeat("b", 64),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := recordOpenNDSDeauthUsage(
				token, tt.mac, "100", "200",
				strconv.FormatInt(started.Unix(), 10), strconv.FormatInt(now.Unix(), 10),
				"client_deauth", tt.custom, now,
			)
			if err == nil {
				t.Fatal("identity mismatch was accepted")
			}
		})
	}
	if _, err := os.Stat(deviceUsageLedgerPath()); !os.IsNotExist(err) {
		t.Fatalf("mismatched callback created a ledger: %v", err)
	}
}

func TestRecordOpenNDSDeauthUsageRejectsPartialCounters(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	isolateDeviceUsageStorage(t, nil)
	err := recordOpenNDSDeauthUsage(
		"usage-session-token-partial", "02:00:00:00:00:73",
		"123", "", strconv.FormatInt(now.Add(-time.Minute).Unix(), 10),
		strconv.FormatInt(now.Unix(), 10), "timeout_deauth", "ZW1wdHk=", now,
	)
	if err == nil {
		t.Fatal("partial counters were accepted")
	}
	if _, statErr := os.Stat(deviceUsageLedgerPath()); !os.IsNotExist(statErr) {
		t.Fatalf("partial callback created a ledger: %v", statErr)
	}
}

func TestReadAdminDeviceUsageSummariesPreservesExactByteTotals(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	isolateDeviceUsageStorage(t, nil)
	if err := recordOpenNDSDeauthUsage(
		"usage-session-summary", "02:00:00:00:00:74", "1024", "2048",
		strconv.FormatInt(now.Add(-time.Minute).Unix(), 10),
		strconv.FormatInt(now.Unix(), 10), "ndsctl_deauth", "ZW1wdHk=", now,
	); err != nil {
		t.Fatal(err)
	}
	summaries, err := readAdminDeviceUsageSummaries()
	if err != nil {
		t.Fatal(err)
	}
	got, ok := summaries["02:00:00:00:00:74"]
	if !ok {
		t.Fatal("device usage summary missing")
	}
	if got.LifetimeDownloadBytes != "1024" || got.LifetimeUploadBytes != "2048" || got.RecordedSessions != 1 {
		t.Fatalf("unexpected summary: %#v", got)
	}
	if got.LifetimeDownloadLabel != "1.0 KiB" || got.LifetimeUploadLabel != "2.0 KiB" {
		t.Fatalf("unexpected byte labels: %#v", got)
	}
	if got.LastRecordedSessionAt.IsZero() {
		t.Fatal("last recorded session timestamp is missing")
	}
	if formatted := formatDeviceUsageBytes(^uint64(0)); formatted == "" {
		t.Fatal("large uint64 byte total was not formatted")
	}
}

func TestAttachAdminDeviceUsageSummariesIncludesRecentSessionsWithoutTokenDigests(t *testing.T) {
	const token = "usage-session-token-admin-view"
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	started := now.Add(-2 * time.Minute)
	isolateDeviceUsageStorage(t, nil)
	if err := recordOpenNDSDeauthUsage(
		token, "02:00:00:00:00:75", "3072", "4096",
		strconv.FormatInt(started.Unix(), 10), strconv.FormatInt(now.Unix(), 10),
		"client_deauth", "", now,
	); err != nil {
		t.Fatal(err)
	}
	response := adminDevicesResponse{Devices: []adminDeviceView{{MAC: "02:00:00:00:00:75"}}}
	attachAdminDeviceUsageSummaries(&response)
	if !response.UsageHistoryAvailable || len(response.Devices) != 1 {
		t.Fatalf("device usage history unavailable: %#v", response)
	}
	device := response.Devices[0]
	if !device.LifetimeUsageAvailable || device.LifetimeDownloadBytes != "3072" ||
		device.LifetimeUploadBytes != "4096" || device.RecordedSessions != 1 {
		t.Fatalf("device lifetime usage = %#v", device)
	}
	if len(device.RecentUsageSessions) != 1 {
		t.Fatalf("recent usage sessions = %#v", device.RecentUsageSessions)
	}
	session := device.RecentUsageSessions[0]
	if !session.CountersAvailable || !session.TimesAvailable ||
		session.DownloadBytes != "3072" || session.UploadBytes != "4096" ||
		session.DeauthReason != "client_deauth" {
		t.Fatalf("recent usage session = %#v", session)
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), token) {
		t.Fatal("admin device usage response exposed the raw OpenNDS session token")
	}
	deviceUsageMu.Lock()
	ledger, err := loadDeviceUsageLedgerLocked()
	deviceUsageMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger.Devices) != 1 || len(ledger.Devices[0].SeenSessionHashes) != 1 {
		t.Fatalf("usage ledger deduplication metadata = %#v", ledger.Devices)
	}
	if strings.Contains(string(encoded), ledger.Devices[0].SeenSessionHashes[0]) {
		t.Fatal("admin device usage response exposed a session token digest")
	}
}

func TestAttachAdminDeviceUsageSummariesKeepsUnlabelledOfflineDevicesVisible(t *testing.T) {
	const token = "usage-session-token-offline-unlabelled"
	now := time.Date(2026, 12, 12, 11, 0, 0, 0, time.UTC)
	started := now.Add(-3 * time.Minute)
	deviceHash := strings.Repeat("c", 64)
	isolateDeviceUsageStorage(t, []Voucher{{
		ID: 75,
		DeviceBindings: []DeviceBinding{{
			DeviceHash: deviceHash, IP: "192.0.2.75",
			MAC: "02:00:00:00:00:75", SessionToken: token, UpdatedAt: started,
		}},
	}})
	if err := recordOpenNDSDeauthUsage(
		token, "02:00:00:00:00:75", "3072", "4096",
		strconv.FormatInt(started.Unix(), 10), strconv.FormatInt(now.Unix(), 10),
		"client_deauth", "ol1:75:"+deviceHash, now,
	); err != nil {
		t.Fatal(err)
	}
	response := adminDevicesResponse{OnlineStatusAvailable: true, Devices: []adminDeviceView{}}
	attachAdminDeviceUsageSummaries(&response)
	if !response.UsageHistoryAvailable || len(response.Devices) != 1 ||
		response.OfflineCount != 1 || response.UnknownCount != 0 {
		t.Fatalf("offline usage-only device not included: %#v", response)
	}
	device := response.Devices[0]
	if device.MAC != "02:00:00:00:00:75" || device.Registered || device.OnlineState != "offline" ||
		device.LastKnownIP != "192.0.2.75" || device.LifetimeDownloadBytes != "3072" ||
		device.LifetimeUploadBytes != "4096" || device.RecordedSessions != 1 ||
		len(device.RecentUsageSessions) != 1 {
		t.Fatalf("offline usage-only device record = %#v", device)
	}
}
