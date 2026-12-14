package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func useTemporaryNotificationDirectory(t *testing.T) {
	t.Helper()
	previous := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = previous })
}

func notificationClient(mac, ip, state string) adminOpenNDSClientRecord {
	return adminOpenNDSClientRecord{MAC: mac, IP: ip, State: state}
}

func TestBuildOpenNDSNotificationsTracksTransitions(t *testing.T) {
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	previous := map[string]adminNotificationClient{
		"02:00:00:00:00:01": {MAC: "02:00:00:00:00:01", IP: "192.168.254.10", State: ndsStatePreauthenticated},
		"02:00:00:00:00:02": {MAC: "02:00:00:00:00:02", IP: "192.168.254.11", State: ndsStateAuthenticated},
	}
	current := map[string]adminNotificationClient{
		"02:00:00:00:00:01": {MAC: "02:00:00:00:00:01", IP: "192.168.254.10", State: ndsStateAuthenticated},
		"02:00:00:00:00:03": {MAC: "02:00:00:00:00:03", IP: "192.168.254.12", State: ndsStatePreauthenticated},
	}
	events := buildOpenNDSNotifications(previous, current, now)
	if len(events) != 3 {
		t.Fatalf("got %d events, want 3: %#v", len(events), events)
	}
	types := map[string]int{}
	for _, event := range events {
		types[event.Type]++
		if !event.CreatedAt.Equal(now) || event.Source != "opennds_snapshot" {
			t.Errorf("event metadata = %#v", event)
		}
	}
	if types["guest_device_state_changed"] != 1 ||
		types["guest_device_connected"] != 1 ||
		types["guest_device_disconnected"] != 1 {
		t.Fatalf("transition types = %#v", types)
	}
}

func TestBuildOpenNDSNotificationSnapshotValidatesClients(t *testing.T) {
	clients := []adminOpenNDSClientRecord{
		notificationClient("02:AA:BB:CC:DD:EE", "192.168.254.10", ndsStateAuthenticated),
	}
	got, err := buildAdminNotificationClientSnapshot(clients)
	if err != nil {
		t.Fatal(err)
	}
	if got["02:aa:bb:cc:dd:ee"].MAC != "02:aa:bb:cc:dd:ee" {
		t.Fatalf("snapshot = %#v", got)
	}
	duplicate := append(clients, notificationClient("02:aa:bb:cc:dd:ee", "192.168.254.11", ndsStateAuthenticated))
	if _, err := buildAdminNotificationClientSnapshot(duplicate); err == nil {
		t.Fatal("duplicate MAC was accepted")
	}
	invalidState := []adminOpenNDSClientRecord{
		notificationClient("02:00:00:00:00:01", "192.168.254.10", "unknown"),
	}
	if _, err := buildAdminNotificationClientSnapshot(invalidState); err == nil {
		t.Fatal("unknown OpenNDS state was accepted")
	}
}

func TestObserveAdminOpenNDSClientSnapshotBaselineAndDedup(t *testing.T) {
	useTemporaryNotificationDirectory(t)
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	baseline := []adminOpenNDSClientRecord{
		notificationClient("02:00:00:00:00:01", "192.168.254.10", ndsStateAuthenticated),
	}
	if err := observeAdminOpenNDSClientSnapshot(baseline, now); err != nil {
		t.Fatal(err)
	}
	adminNotificationsMu.Lock()
	state, err := loadAdminNotificationStateLocked()
	adminNotificationsMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if !state.SnapshotInitialized || len(state.Items) != 0 {
		t.Fatalf("first snapshot should establish a quiet baseline: %#v", state)
	}

	updated := append(append([]adminOpenNDSClientRecord(nil), baseline...),
		notificationClient("02:00:00:00:00:02", "192.168.254.11", ndsStatePreauthenticated))
	if err := observeAdminOpenNDSClientSnapshot(updated, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := observeAdminOpenNDSClientSnapshot(updated, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	adminNotificationsMu.Lock()
	state, err = loadAdminNotificationStateLocked()
	adminNotificationsMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Items) != 1 || state.Items[0].Type != "guest_device_connected" ||
		state.Items[0].MAC != "02:00:00:00:00:02" {
		t.Fatalf("repeated identical snapshots must not duplicate events: %#v", state.Items)
	}
}

func TestAdminNotificationStorageIsPrivateAndBounded(t *testing.T) {
	useTemporaryNotificationDirectory(t)
	now := time.Now().UTC()
	for i := 0; i < maxAdminNotifications+5; i++ {
		if err := recordAdminNotification(adminNotification{
			Type: "test_event", Severity: "info", Message: "Test notification",
			Source: "unit_test", CreatedAt: now.Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(adminNotificationsPath())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("notification file mode = %o, want 600", info.Mode().Perm())
	}
	adminNotificationsMu.Lock()
	state, err := loadAdminNotificationStateLocked()
	adminNotificationsMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Items) != maxAdminNotifications {
		t.Fatalf("stored notifications = %d, want %d", len(state.Items), maxAdminNotifications)
	}
}

func TestAdminNotificationsHandlerAcknowledgeAndClear(t *testing.T) {
	useTemporaryNotificationDirectory(t)
	for _, message := range []string{"First event", "Second event"} {
		if err := recordAdminNotification(adminNotification{
			Type: "test_event", Severity: "info", Message: message, Source: "unit_test",
		}); err != nil {
			t.Fatal(err)
		}
	}

	get := httptest.NewRecorder()
	adminNotificationsHandler(get, httptest.NewRequest("GET", "/admin/notifications", nil))
	var response adminNotificationsResponse
	if err := json.Unmarshal(get.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if get.Code != 200 || response.UnreadCount != 2 || len(response.Notifications) != 2 {
		t.Fatalf("initial feed = %#v status=%d", response, get.Code)
	}
	id := response.Notifications[0].ID
	body, _ := json.Marshal(adminNotificationActionRequest{Action: "ack", ID: id})
	ack := httptest.NewRecorder()
	adminNotificationsHandler(ack, httptest.NewRequest("POST", "/admin/notifications", strings.NewReader(string(body))))
	if ack.Code != 200 {
		t.Fatalf("ack response = %d %s", ack.Code, ack.Body.String())
	}

	ackAllBody, _ := json.Marshal(adminNotificationActionRequest{Action: "ack_all"})
	ackAll := httptest.NewRecorder()
	adminNotificationsHandler(ackAll, httptest.NewRequest("POST", "/admin/notifications", strings.NewReader(string(ackAllBody))))
	if ackAll.Code != 200 {
		t.Fatalf("ack_all response = %d %s", ackAll.Code, ackAll.Body.String())
	}
	clearBody, _ := json.Marshal(adminNotificationActionRequest{Action: "clear"})
	clear := httptest.NewRecorder()
	adminNotificationsHandler(clear, httptest.NewRequest("POST", "/admin/notifications", strings.NewReader(string(clearBody))))
	if clear.Code != 200 {
		t.Fatalf("clear response = %d %s", clear.Code, clear.Body.String())
	}
	final := httptest.NewRecorder()
	adminNotificationsHandler(final, httptest.NewRequest("GET", "/admin/notifications", nil))
	if err := json.Unmarshal(final.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.UnreadCount != 0 || len(response.Notifications) != 0 {
		t.Fatalf("clear should empty only the notification feed: %#v", response)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "admin_notifications.json")); err != nil {
		t.Fatalf("notification state file should remain present: %v", err)
	}
}

func TestManualPaymentLifecycleNotificationsContainNoCustomerIdentifiers(t *testing.T) {
	isolateManualPaymentTest(t)
	isolateVoucherDatabase(t)
	now := time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)
	request, _ := createManualPaymentTestRequest(t, "PRIVATE-REF-20261215", now)

	if _, err := reviewManualPaymentRequest(request.ID, "review", "Checking merchant-side payment", false, nil); err != nil {
		t.Fatalf("move request to review: %v", err)
	}
	if _, err := reviewManualPaymentRequest(request.ID, "reject", "No matching merchant payment found", false, nil); err != nil {
		t.Fatalf("reject unverified request: %v", err)
	}

	approvedRequest, _ := createManualPaymentTestRequest(t, "PRIVATE-APPROVE-20261215", now.Add(time.Minute))
	dataMutex.Lock()
	vouchersCache = []Voucher{{
		ID: 78, Code: "MANUAL78", Name: "Day pass",
		Duration: 1440, Price: 50,
		ManualPaymentRequestID: approvedRequest.ID,
	}}
	dataMutex.Unlock()
	if _, err := reviewManualPaymentRequest(
		approvedRequest.ID, "approve", "Verified against merchant-side transaction statement", true, nil,
	); err != nil {
		t.Fatalf("approve independently verified request: %v", err)
	}

	adminNotificationsMu.Lock()
	state, err := loadAdminNotificationStateLocked()
	adminNotificationsMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"manual_payment_request":  false,
		"manual_payment_review":   false,
		"manual_payment_reject":   false,
		"manual_payment_approved": false,
	}
	for _, item := range state.Items {
		if _, tracked := want[item.Type]; !tracked {
			continue
		}
		want[item.Type] = true
		if item.Source != "manual_payment" || item.MAC != "" || item.IP != "" {
			t.Errorf("payment notification contains unexpected source or client identifiers: %#v", item)
		}
		for _, privateValue := range []string{
			"PRIVATE-REF-20261215", "PRIVATE-APPROVE-20261215", "01700000111", "192.0.2.40", "02:00:00:00:00:40",
		} {
			if strings.Contains(item.Message, privateValue) {
				t.Errorf("payment notification leaked customer data %q: %q", privateValue, item.Message)
			}
		}
	}
	for eventType, found := range want {
		if !found {
			t.Errorf("missing %s notification; events=%#v", eventType, state.Items)
		}
	}
}
