package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolateIdentityReviewStore(t *testing.T) {
	t.Helper()
	oldDir := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = oldDir })
}

func TestRecordIdentityReviewDisabledDoesNotWrite(t *testing.T) {
	isolateIdentityReviewStore(t)
	oldReader := openLinkIdentityReviewEnabledReader
	openLinkIdentityReviewEnabledReader = func() bool { return false }
	t.Cleanup(func() { openLinkIdentityReviewEnabledReader = oldReader })

	if err := recordIdentityReviewFailure(
		"voucher",
		errors.New("browser identity is required in Browser-only mode"),
		"",
		"02:11:22:33:44:55",
		"192.168.254.123",
	); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(identityReviewPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("disabled review capture created a store: %v", err)
	}
}

func TestRecordIdentityReviewFailureStoresMinimalPendingRecord(t *testing.T) {
	isolateIdentityReviewStore(t)
	setDeviceIdentityModeForTest(t, deviceIdentityHybrid)

	rawBrowserID := strings.Repeat("a", 64)
	err := recordIdentityReviewFailure(
		"free_trial",
		errors.New("browser and MAC identities refer to different saved access claims"),
		rawBrowserID,
		"02:11:22:33:44:55",
		"192.168.254.123",
	)
	if err != nil {
		t.Fatal(err)
	}

	path := identityReviewPath()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("identity review file mode = %o, want 600", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), rawBrowserID) {
		t.Fatal("raw browser identifier was persisted")
	}
	var state identityReviewState
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Items) != 1 {
		t.Fatalf("review item count = %d, want 1", len(state.Items))
	}
	item := state.Items[0]
	if item.Feature != "free_trial" || item.Reason != "conflicting_signals" ||
		item.Policy != deviceIdentityHybrid || !item.BrowserSignalPresent ||
		item.MAC != "02:11:22:33:44:55" || item.IP != "192.168.254.123" ||
		item.Status != "pending" {
		t.Fatalf("unexpected review item: %#v", item)
	}
}

func TestRecordIdentityReviewFailureCoalescesRepeatedFailures(t *testing.T) {
	isolateIdentityReviewStore(t)
	setDeviceIdentityModeForTest(t, deviceIdentityHybrid)
	for i := 0; i < 3; i++ {
		if err := recordIdentityReviewFailure(
			"voucher",
			errors.New("device identity aliases match multiple existing records"),
			strings.Repeat("b", 64),
			"02:11:22:33:44:56",
			"192.168.254.124",
		); err != nil {
			t.Fatal(err)
		}
	}
	identityReviewMu.Lock()
	state, err := loadIdentityReviewStateLocked()
	identityReviewMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Items) != 1 {
		t.Fatalf("duplicate failures created %d records, want one", len(state.Items))
	}
}

func TestIdentityReviewReasonClassification(t *testing.T) {
	cases := []struct {
		message string
		want    string
	}{
		{"browser and MAC identities refer to different saved voucher devices", "conflicting_signals"},
		{"device identity aliases match multiple existing records", "multiple_saved_matches"},
		{"browser identity is required in Browser-only mode", "missing_required_signal"},
		{"neither browser nor OpenNDS MAC identity is available", "missing_required_signal"},
		{"unexpected identity resolver failure", "identity_unavailable"},
	}
	for _, tc := range cases {
		if got := identityReviewReason(errors.New(tc.message)); got != tc.want {
			t.Errorf("identityReviewReason(%q) = %q, want %q", tc.message, got, tc.want)
		}
	}
}

func TestRecordVoucherDeviceConflictReviewQueuesOnlyTrustedFASConflicts(t *testing.T) {
    isolateIdentityReviewStore(t)
    setDeviceIdentityModeForTest(t, deviceIdentityHybrid)

    oldReader := openLinkIdentityReviewEnabledReader
    openLinkIdentityReviewEnabledReader = func() bool { return true }
    t.Cleanup(func() { openLinkIdentityReviewEnabledReader = oldReader })

    browserID := strings.Repeat("a", 64)
    mac := "02:11:22:33:44:55"
    ip := "192.168.254.123"

    // An invalid/missing FAS handle or an unrelated rejection is not an identity review.
    if err := recordVoucherDeviceConflictReview("", errors.New("voucher is already used by another device"), browserID, mac, ip); err != nil {
        t.Fatal(err)
    }
    if err := recordVoucherDeviceConflictReview(strings.Repeat("g", 64), errors.New("voucher is already used by another device"), browserID, mac, ip); err != nil {
        t.Fatal(err)
    }
    if err := recordVoucherDeviceConflictReview(strings.Repeat("a", 64), errors.New("voucher has expired"), browserID, mac, ip); err != nil {
        t.Fatal(err)
    }

    identityReviewMu.Lock()
    state, err := loadIdentityReviewStateLocked()
    identityReviewMu.Unlock()
    if err != nil || len(state.Items) != 0 {
        t.Fatalf("unexpected review records for untrusted/non-identity failures: count=%d err=%v", len(state.Items), err)
    }

    // A current, syntactically valid FAS handle plus a device conflict creates
    // a pending admin review without persisting the raw browser identifier.
    if err := recordVoucherDeviceConflictReview(strings.Repeat("b", 64),
        errors.New("voucher is already used by another device"), browserID, mac, ip); err != nil {
        t.Fatal(err)
    }

    identityReviewMu.Lock()
    state, err = loadIdentityReviewStateLocked()
    identityReviewMu.Unlock()
    if err != nil || len(state.Items) != 1 {
        t.Fatalf("device conflict review count=%d err=%v", len(state.Items), err)
    }
    item := state.Items[0]
    if item.Feature != "voucher" || item.Reason != "identity_unavailable" ||
        item.Policy != deviceIdentityHybrid || !item.BrowserSignalPresent ||
        item.MAC != mac || item.IP != ip || item.Status != "pending" {
        t.Fatalf("unexpected voucher conflict review item: %#v", item)
    }
    data, err := os.ReadFile(identityReviewPath())
    if err != nil {
        t.Fatal(err)
    }
    if strings.Contains(string(data), browserID) {
        t.Fatal("raw browser identifier was persisted")
    }
}

func TestAdminIdentityReviewHandlerRequiresManualInspectionNote(t *testing.T) {
	isolateIdentityReviewStore(t)
	setDeviceIdentityModeForTest(t, deviceIdentityHybrid)
	if err := recordIdentityReviewFailure(
		"provider_pass",
		errors.New("neither browser nor OpenNDS MAC identity is available"),
		"",
		"",
		"192.168.254.125",
	); err != nil {
		t.Fatal(err)
	}

	identityReviewMu.Lock()
	state, err := loadIdentityReviewStateLocked()
	identityReviewMu.Unlock()
	if err != nil || len(state.Items) != 1 {
		t.Fatalf("load review queue: items=%d err=%v", len(state.Items), err)
	}
	id := state.Items[0].ID

	request := httptest.NewRequest(http.MethodPost, "/admin/device-identity/reviews",
		strings.NewReader(`{"action":"inspect","id":"`+id+`","note":"checked network session"}`))
	response := httptest.NewRecorder()
	adminIdentityReviewHandler(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("inspection response = %d, body=%s", response.Code, response.Body.String())
	}

	getRequest := httptest.NewRequest(http.MethodGet, "/admin/device-identity/reviews", nil)
	getResponse := httptest.NewRecorder()
	adminIdentityReviewHandler(getResponse, getRequest)
	if getResponse.Code != http.StatusOK {
		t.Fatalf("GET response = %d", getResponse.Code)
	}
	var snapshot identityReviewResponse
	if err := json.Unmarshal(getResponse.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.PendingCount != 0 || len(snapshot.Items) != 1 ||
		snapshot.Items[0].Status != "reviewed" ||
		snapshot.Items[0].ReviewNote != "checked network session" {
		t.Fatalf("unexpected inspection snapshot: %#v", snapshot)
	}

	badRequest := httptest.NewRequest(http.MethodPost, "/admin/device-identity/reviews",
		strings.NewReader(`{"action":"inspect","id":"`+id+`","note":"checked again after inspection"}`))
	badResponse := httptest.NewRecorder()
	adminIdentityReviewHandler(badResponse, badRequest)
	if badResponse.Code != http.StatusConflict {
		t.Fatalf("repeated review response = %d, want conflict", badResponse.Code)
	}

	if _, err := os.Stat(filepath.Join(dataDir, "device_identity_reviews.json")); err != nil {
		t.Fatal(err)
	}
}

func TestRecordIdentityReviewUnavailableCreatesPendingAdminItem(t *testing.T) {
	isolateIdentityReviewStore(t)
	setDeviceIdentityModeForTest(t, deviceIdentityRiskHybrid)
	oldReader := openLinkIdentityReviewEnabledReader
	openLinkIdentityReviewEnabledReader = func() bool { return true }
	t.Cleanup(func() { openLinkIdentityReviewEnabledReader = oldReader })

	if err := recordIdentityReviewUnavailable(
		"voucher", "", "02:11:22:33:44:77", "192.168.254.177",
	); err != nil {
		t.Fatal(err)
	}
	identityReviewMu.Lock()
	state, err := loadIdentityReviewStateLocked()
	identityReviewMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Items) != 1 {
		t.Fatalf("review item count = %d, want 1", len(state.Items))
	}
	item := state.Items[0]
	if item.Feature != "voucher" || item.Reason != "identity_unavailable" ||
		item.Policy != deviceIdentityRiskHybrid || item.MAC != "02:11:22:33:44:77" ||
		item.IP != "192.168.254.177" || item.Status != "pending" {
		t.Fatalf("unexpected provider-outage review item: %#v", item)
	}
}

func TestIdentityReviewReasonClassifiesWeakSignalChange(t *testing.T) {
	if got := identityReviewReason(errors.New("weak identity signal differs from its recent saved value")); got != "conflicting_signals" {
		t.Fatalf("weak signal change reason = %q, want conflicting_signals", got)
	}
}
