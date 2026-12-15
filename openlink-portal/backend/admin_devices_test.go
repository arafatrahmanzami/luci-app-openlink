package main

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func useTemporaryAdminDeviceDirectory(t *testing.T) {
	t.Helper()
	previous := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = previous })
}

func testAdminDeviceRecord(mac, name string, now time.Time) adminDeviceRecord {
	return adminDeviceRecord{
		MAC: mac, Name: name, FirstSeenAt: now, CreatedAt: now, UpdatedAt: now,
	}
}

func TestCanonicalAdminDeviceMAC(t *testing.T) {
	got, err := canonicalAdminDeviceMAC("02:AA:BB:CC:DD:EE")
	if err != nil || got != "02:aa:bb:cc:dd:ee" {
		t.Fatalf("canonicalAdminDeviceMAC() = %q, %v", got, err)
	}
	for _, invalid := range []string{
		"not-a-mac",
		"01:00:5e:00:00:01",
		"00:00:00:00:00:00",
		"02:00:00:00:00:01:02",
	} {
		if _, err := canonicalAdminDeviceMAC(invalid); err == nil {
			t.Errorf("invalid MAC %q was accepted", invalid)
		}
	}
}

func TestNormalizeAdminDeviceRecords(t *testing.T) {
	now := time.Now().UTC()
	got, err := normalizeAdminDeviceRecords([]adminDeviceRecord{
		testAdminDeviceRecord("02:AA:BB:CC:DD:EE", "  Living room phone  ", now),
	})
	if err != nil {
		t.Fatalf("valid randomized/private unicast MAC rejected: %v", err)
	}
	if len(got) != 1 || got[0].MAC != "02:aa:bb:cc:dd:ee" || got[0].Name != "Living room phone" {
		t.Fatalf("normalized device = %#v", got)
	}

	tests := []struct {
		name    string
		records []adminDeviceRecord
	}{
		{name: "duplicate after normalization", records: []adminDeviceRecord{
			testAdminDeviceRecord("02:AA:BB:CC:DD:EE", "Phone", now),
			testAdminDeviceRecord("02:aa:bb:cc:dd:ee", "Tablet", now),
		}},
		{name: "empty name", records: []adminDeviceRecord{testAdminDeviceRecord("02:00:00:00:00:01", " ", now)}},
		{name: "multicast MAC", records: []adminDeviceRecord{testAdminDeviceRecord("01:00:5e:00:00:01", "Invalid", now)}},
		{name: "control character in name", records: []adminDeviceRecord{testAdminDeviceRecord("02:00:00:00:00:01", "Bad\nName", now)}},
		{name: "oversized notes", records: []adminDeviceRecord{func() adminDeviceRecord {
			record := testAdminDeviceRecord("02:00:00:00:00:01", "Phone", now)
			record.Notes = strings.Repeat("x", maxAdminDeviceNotesBytes+1)
			return record
		}()}},
		{name: "invalid last known IP", records: []adminDeviceRecord{func() adminDeviceRecord {
			record := testAdminDeviceRecord("02:00:00:00:00:01", "Phone", now)
			record.LastKnownIP = "not-an-ip"
			return record
		}()}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := normalizeAdminDeviceRecords(test.records); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestAdminDeviceRegistryPersistsPrivately(t *testing.T) {
	useTemporaryAdminDeviceDirectory(t)
	now := time.Now().UTC()
	registry := adminDeviceRegistry{
		Version: 1,
		Devices: []adminDeviceRecord{testAdminDeviceRecord("02:00:00:00:00:01", "Phone", now)},
	}
	adminDevicesMu.Lock()
	err := saveAdminDeviceRegistryLocked(registry)
	loaded, loadErr := loadAdminDeviceRegistryLocked()
	adminDevicesMu.Unlock()
	if err != nil || loadErr != nil {
		t.Fatalf("save/load device directory: save=%v load=%v", err, loadErr)
	}
	if len(loaded.Devices) != 1 || loaded.Devices[0].Name != "Phone" {
		t.Fatalf("loaded registry = %#v", loaded)
	}
	info, err := os.Stat(adminDevicesPath())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("device directory permissions = %o, want 600", info.Mode().Perm())
	}
	if filepath.Dir(adminDevicesPath()) != dataDir {
		t.Fatal("device directory must remain under the configured persistent data directory")
	}
}

func TestRefreshAdminDeviceLastSeenIsBounded(t *testing.T) {
	now := time.Now().UTC()
	record := testAdminDeviceRecord("02:00:00:00:00:01", "Phone", now.Add(-10*time.Minute))
	clients := []adminOpenNDSClientRecord{{
		MAC: record.MAC, IP: "192.168.254.20", State: ndsStateAuthenticated,
	}}
	updated, changed := refreshAdminDeviceLastSeen([]adminDeviceRecord{record}, clients, now)
	if !changed || updated[0].LastKnownIP != clients[0].IP || !updated[0].LastSeenAt.Equal(now) {
		t.Fatalf("last-seen refresh = %#v, changed=%v", updated, changed)
	}
	_, changed = refreshAdminDeviceLastSeen(updated, clients, now.Add(time.Minute))
	if changed {
		t.Fatal("repeated page refresh must not write last-seen metadata more often than the five-minute interval")
	}
}

func TestBuildAdminDevicesResponseJoinsLiveAndOfflineRecords(t *testing.T) {
	now := time.Now().UTC()
	offline := testAdminDeviceRecord("02:00:00:00:00:01", "Offline tablet", now)
	offline.LastKnownIP = "192.168.254.15"
	online := testAdminDeviceRecord("02:00:00:00:00:02", "Known phone", now)
	clients := []adminOpenNDSClientRecord{
		{MAC: online.MAC, IP: "192.168.254.20", State: ndsStateAuthenticated},
		{MAC: "02:00:00:00:00:03", IP: "192.168.254.21", State: ndsStatePreauthenticated},
	}
	response := buildAdminDevicesResponse([]adminDeviceRecord{offline, online}, clients, true)
	if !response.OnlineStatusAvailable || response.OnlineCount != 2 || response.OfflineCount != 1 ||
		response.UnknownCount != 0 || response.RegisteredCount != 2 || len(response.Devices) != 3 {
		t.Fatalf("device response counts = %#v", response)
	}
	foundUnregistered := false
	foundOffline := false
	for _, device := range response.Devices {
		if device.MAC == "02:00:00:00:00:03" {
			foundUnregistered = !device.Registered && device.OnlineState == "online"
		}
		if device.MAC == offline.MAC {
			foundOffline = device.Registered && device.OnlineState == "offline" && device.IP == "" &&
				device.LastKnownIP == offline.LastKnownIP
		}
	}
	if !foundUnregistered || !foundOffline {
		t.Fatalf("response must include transient online clients and saved offline devices: %#v", response.Devices)
	}

	unavailable := buildAdminDevicesResponse([]adminDeviceRecord{offline}, nil, false)
	if unavailable.UnknownCount != 1 || unavailable.OfflineCount != 0 || unavailable.Devices[0].OnlineState != "unknown" {
		t.Fatalf("OpenNDS failure must not be presented as offline: %#v", unavailable)
	}
}

func TestAdminDevicesHandlerSaveListAndRemoveLabel(t *testing.T) {
	useTemporaryAdminDeviceDirectory(t)
	readClients := func() ([]adminOpenNDSClientRecord, error) {
		return []adminOpenNDSClientRecord{{
			MAC: "02:00:00:00:00:01", IP: "192.168.254.30", State: ndsStateAuthenticated,
		}}, nil
	}

	post := httptest.NewRequest("POST", "/admin/devices",
		strings.NewReader(`{"mac":"02:00:00:00:00:01","name":"Router test phone","notes":"Living room","next_session_upload_rate_kbps":1200,"next_session_download_rate_kbps":6400}`))
	postResult := httptest.NewRecorder()
	adminDevicesHandlerWithDeps(postResult, post, readClients)
	if postResult.Code != 200 || !strings.Contains(postResult.Body.String(), `"access_policy_changed":false`) {
		t.Fatalf("save status = %d body=%s", postResult.Code, postResult.Body.String())
	}

	get := httptest.NewRequest("GET", "/admin/devices", nil)
	getResult := httptest.NewRecorder()
	adminDevicesHandlerWithDeps(getResult, get, readClients)
	var response adminDevicesResponse
	if err := json.Unmarshal(getResult.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if getResult.Code != 200 || response.RegisteredCount != 1 || response.OnlineCount != 1 ||
		response.Devices[0].Name != "Router test phone" || response.Devices[0].Notes != "Living room" || response.Devices[0].NextSessionUploadRateKbps != 1200 || response.Devices[0].NextSessionDownloadRateKbps != 6400 {
		t.Fatalf("listed device = %#v, status=%d", response, getResult.Code)
	}

	remove := httptest.NewRequest("DELETE", "/admin/devices",
		strings.NewReader(`{"mac":"02:00:00:00:00:01"}`))
	removeResult := httptest.NewRecorder()
	adminDevicesHandlerWithDeps(removeResult, remove, readClients)
	if removeResult.Code != 200 || !strings.Contains(removeResult.Body.String(), `"access_policy_changed":false`) {
		t.Fatalf("remove status = %d body=%s", removeResult.Code, removeResult.Body.String())
	}

	adminDevicesMu.Lock()
	loaded, err := loadAdminDeviceRegistryLocked()
	adminDevicesMu.Unlock()
	if err != nil || len(loaded.Devices) != 0 {
		t.Fatalf("removed label remains in registry: %#v err=%v", loaded, err)
	}
}

func TestAdminDevicesHandlerShowsUnknownWhenOpenNDSUnavailable(t *testing.T) {
	useTemporaryAdminDeviceDirectory(t)
	now := time.Now().UTC()
	registry := adminDeviceRegistry{
		Version: 1, Devices: []adminDeviceRecord{testAdminDeviceRecord("02:00:00:00:00:01", "Saved phone", now)},
	}
	adminDevicesMu.Lock()
	err := saveAdminDeviceRegistryLocked(registry)
	adminDevicesMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest("GET", "/admin/devices", nil)
	result := httptest.NewRecorder()
	adminDevicesHandlerWithDeps(result, request, func() ([]adminOpenNDSClientRecord, error) {
		return nil, errors.New("OpenNDS unavailable")
	})
	var response adminDevicesResponse
	if err := json.Unmarshal(result.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if result.Code != 200 || response.OnlineStatusAvailable || response.UnknownCount != 1 ||
		response.OfflineCount != 0 || response.Devices[0].OnlineState != "unknown" {
		t.Fatalf("unavailable OpenNDS state = %#v, status=%d", response, result.Code)
	}
}

func TestAdminDevicesHandlerRejectsUnknownFieldsAndUnsupportedMethods(t *testing.T) {
	useTemporaryAdminDeviceDirectory(t)
	unknownField := httptest.NewRequest("POST", "/admin/devices",
		strings.NewReader(`{"mac":"02:00:00:00:00:01","name":"Phone","enabled":true}`))
	unknownResult := httptest.NewRecorder()
	adminDevicesHandlerWithDeps(unknownResult, unknownField, nil)
	if unknownResult.Code != 400 {
		t.Fatalf("unknown fields status = %d, want 400", unknownResult.Code)
	}

	method := httptest.NewRequest("PATCH", "/admin/devices", nil)
	methodResult := httptest.NewRecorder()
	adminDevicesHandlerWithDeps(methodResult, method, nil)
	if methodResult.Code != 405 {
		t.Fatalf("PATCH status = %d, want 405", methodResult.Code)
	}
}

func TestApplyAdminDeviceSpeedCapsOnlyRestrictsNextAuthorization(t *testing.T) {
	useTemporaryAdminDeviceDirectory(t)
	now := time.Now().UTC()
	record := testAdminDeviceRecord("02:00:00:00:00:01", "Test phone", now)
	record.NextSessionUploadRateKbps = 1200
	record.NextSessionDownloadRateKbps = 6400
	adminDevicesMu.Lock()
	err := saveAdminDeviceRegistryLocked(adminDeviceRegistry{Version: 1, Devices: []adminDeviceRecord{record}})
	adminDevicesMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name         string
		in           ndsAuthLimits
		wantUpload   int64
		wantDownload int64
	}{
		{name: "caps unlimited baseline", in: ndsAuthLimits{}, wantUpload: 1200, wantDownload: 6400},
		{name: "preserves stricter inherited rates", in: ndsAuthLimits{UploadRate: 500, DownloadRate: 3000, UploadQuota: 99}, wantUpload: 500, wantDownload: 3000},
		{name: "applies both directions", in: ndsAuthLimits{UploadRate: 4000, DownloadRate: 8000}, wantUpload: 1200, wantDownload: 6400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, applyErr := applyAdminDeviceSpeedCaps("02:00:00:00:00:01", tt.in)
			if applyErr != nil {
				t.Fatal(applyErr)
			}
			if got.UploadRate != tt.wantUpload || got.DownloadRate != tt.wantDownload {
				t.Fatalf("rates = %d/%d want %d/%d", got.UploadRate, got.DownloadRate, tt.wantUpload, tt.wantDownload)
			}
			if got.UploadQuota != tt.in.UploadQuota || got.DownloadQuota != tt.in.DownloadQuota {
				t.Fatalf("device rate caps changed quotas: got %#v want %#v", got, tt.in)
			}
		})
	}
	unknown, err := applyAdminDeviceSpeedCaps("02:00:00:00:00:99", ndsAuthLimits{UploadRate: 700, DownloadRate: 900})
	if err != nil || unknown.UploadRate != 700 || unknown.DownloadRate != 900 {
		t.Fatalf("unknown device did not inherit base rates: got %#v err=%v", unknown, err)
	}
	if err := os.WriteFile(adminDevicesPath(), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := applyAdminDeviceSpeedCaps("02:00:00:00:00:01", ndsAuthLimits{}); err == nil {
		t.Fatal("corrupt saved device registry must fail closed")
	}
}

func TestBuildAdminDevicesResponseIncludesSafeSessionTelemetry(t *testing.T) {
	now := time.Now().UTC()
	started := now.Add(-5 * time.Minute)
	ends := now.Add(55 * time.Minute)
	lastActive := now.Add(-10 * time.Second)
	downloadAverage := 120.5
	uploadAverage := 10.25
	downloadLimit := uint64(15000)
	uploadLimit := uint64(5000)
	downloadQuota := uint64(204800)
	uploadQuota := uint64(102400)
	record := testAdminDeviceRecord("02:00:00:00:00:01", "Named phone", now)
	client := adminOpenNDSClientRecord{
		MAC: record.MAC, IP: "192.168.254.25", Token: "private-session-token",
		State: ndsStateAuthenticated, ClientInterface: "wlan1-2", ClientType: "cpd_can",
		SessionStartedAt: &started, SessionEndsAt: &ends, LastActiveAt: &lastActive,
		SessionUsageAvailable: true, SessionDownloadKB: 12345, SessionUploadKB: 6789,
		SessionDownloadAverageKbps: &downloadAverage, SessionUploadAverageKbps: &uploadAverage,
		DownloadRateLimitKbps: &downloadLimit, UploadRateLimitKbps: &uploadLimit,
		DownloadQuotaKB: &downloadQuota, UploadQuotaKB: &uploadQuota,
	}
	response := buildAdminDevicesResponse([]adminDeviceRecord{record}, []adminOpenNDSClientRecord{client}, true)
	if response.OnlineCount != 1 || response.RegisteredCount != 1 || len(response.Devices) != 1 {
		t.Fatalf("device counts = %#v", response)
	}
	device := response.Devices[0]
	if device.Name != "Named phone" || device.OnlineState != "online" ||
		device.ClientInterface != "wlan1-2" || device.ClientType != "cpd_can" ||
		!device.SessionUsageAvailable || device.SessionDownloadKB != 12345 ||
		device.SessionUploadKB != 6789 || device.SessionStartedAt == nil ||
		!device.SessionStartedAt.Equal(started) || device.SessionEndsAt == nil ||
		!device.SessionEndsAt.Equal(ends) || device.LastActiveAt == nil ||
		!device.LastActiveAt.Equal(lastActive) {
		t.Fatalf("device telemetry = %#v", device)
	}
	if device.DownloadRateLimitKbps == nil || *device.DownloadRateLimitKbps != 15000 ||
		device.UploadRateLimitKbps == nil || *device.UploadRateLimitKbps != 5000 ||
		device.DownloadQuotaKB == nil || *device.DownloadQuotaKB != 204800 ||
		device.UploadQuotaKB == nil || *device.UploadQuotaKB != 102400 {
		t.Fatalf("device applied rate/quota values = %#v", device)
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "private-session-token") {
		t.Fatal("device telemetry response exposed the OpenNDS session token")
	}
}

func TestBuildAdminDevicesResponseDoesNotShowOfflineSessionUsage(t *testing.T) {
	now := time.Now().UTC()
	record := testAdminDeviceRecord("02:00:00:00:00:01", "Offline phone", now)
	response := buildAdminDevicesResponse([]adminDeviceRecord{record}, nil, true)
	if len(response.Devices) != 1 || response.Devices[0].OnlineState != "offline" ||
		response.Devices[0].SessionUsageAvailable || response.Devices[0].SessionUploadKB != 0 ||
		response.Devices[0].SessionDownloadKB != 0 {
		t.Fatalf("offline device must not carry stale session counters: %#v", response.Devices)
	}
}
