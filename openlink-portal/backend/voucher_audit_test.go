package main

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVoucherAuditRecordsCreateUpdateRedeemAndDelete(t *testing.T) {
	isolateVoucherDatabase(t)

	if _, err := addVoucherWithQuota(Voucher{
		Code:       "HISTORY-SECRET-CODE",
		Name:       "Business plan",
		Duration:   60,
		Price:      10.50,
		IsReusable: true,
	}, newNftRuntimeWithRunner(&nftFakeRunner{}), ""); err != nil {
		t.Fatalf("create voucher: %v", err)
	}

	updated, err := updateVoucherWithQuotaAndRates(1, "HISTORY-SECRET-CODE-2", "Business plan plus", 120, 20.75, 0, 0, 0, true, nil, "")
	if err != nil {
		t.Fatalf("update voucher: %v", err)
	}
	if updated.ID != 1 {
		t.Fatalf("updated ID = %d, want 1", updated.ID)
	}

	hash := strings.Repeat("a", 64)
	if _, err := redeemVoucherWithSession(
		updated.Code, hash, "192.0.2.45", "02:00:00:00:00:45",
		"private-session-token", 1, func(Voucher) error { return nil },
	); err != nil {
		t.Fatalf("redeem voucher: %v", err)
	}

	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_1","bytes":100000000,"used":1234,"inv":false}}`),
		{},
	}}
	if err := deleteVoucherWithCleanup(1, newNftRuntimeWithRunner(fake), func(string) error { return nil }); err != nil {
		t.Fatalf("delete voucher: %v", err)
	}

	events, err := readVoucherAudit(20)
	if err != nil {
		t.Fatalf("read audit events: %v", err)
	}
	wantActions := []string{"deleted", "redeemed", "updated", "created"}
	if len(events) != len(wantActions) {
		t.Fatalf("got %d audit events, want %d: %#v", len(events), len(wantActions), events)
	}
	for i, action := range wantActions {
		if events[i].Action != action {
			t.Errorf("event[%d].Action = %q, want %q", i, events[i].Action, action)
		}
		if events[i].VoucherID != 1 {
			t.Errorf("event[%d].VoucherID = %d, want 1", i, events[i].VoucherID)
		}
	}
	if events[1].After == nil || events[1].After.PriceBDT != 20.75 {
		t.Fatalf("redemption snapshot lost current BDT price: %#v", events[1].After)
	}
	if events[2].Before == nil || events[2].After == nil ||
		events[2].Before.PriceBDT != 10.50 || events[2].After.PriceBDT != 20.75 {
		t.Fatalf("update before/after snapshots are incomplete: %#v", events[2])
	}
	if events[0].Before == nil || events[0].After != nil {
		t.Fatalf("deleted event must preserve only the prior business snapshot: %#v", events[0])
	}

	raw, err := os.ReadFile(voucherAuditPath)
	if err != nil {
		t.Fatalf("read raw audit ledger: %v", err)
	}
	for _, forbidden := range []string{
		"HISTORY-SECRET-CODE",
		"192.0.2.45",
		"02:00:00:00:00:45",
		hash,
		"private-session-token",
	} {
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("audit ledger contains sensitive value %q", forbidden)
		}
	}
	info, err := os.Stat(voucherAuditPath)
	if err != nil {
		t.Fatalf("stat audit ledger: %v", err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Fatalf("audit file mode = %04o, want 0600", got)
	}
}

func TestVoucherCreateRollsBackWhenAuditLedgerCannotBeWritten(t *testing.T) {
	isolateVoucherDatabase(t)
	auditDirectory := filepath.Join(t.TempDir(), "not-a-file")
	if err := os.Mkdir(auditDirectory, 0700); err != nil {
		t.Fatalf("create audit directory: %v", err)
	}
	voucherAuditPath = auditDirectory

	err := addVoucher(Voucher{Code: "NO-AUDIT", Duration: 30})
	if err == nil || !strings.Contains(err.Error(), "voucher audit") {
		t.Fatalf("expected audit write error, got %v", err)
	}
	vouchers, getErr := getVouchers()
	if getErr != nil {
		t.Fatalf("read voucher cache: %v", getErr)
	}
	if len(vouchers) != 0 {
		t.Fatalf("voucher persisted even though its audit record failed: %#v", vouchers)
	}
}

func TestAdminVoucherAuditHandlerIsReadOnlyAndBounded(t *testing.T) {
	isolateVoucherDatabase(t)
	if err := addVoucher(Voucher{Code: "API-SECRET", Name: "API plan", Duration: 60}); err != nil {
		t.Fatalf("create voucher: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/admin/audit?limit=1", nil)
	rec := httptest.NewRecorder()
	adminVoucherAuditHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var events []voucherAuditEvent
	if err := json.Unmarshal(rec.Body.Bytes(), &events); err != nil {
		t.Fatalf("decode audit response: %v", err)
	}
	if len(events) != 1 || events[0].Action != "created" {
		t.Fatalf("unexpected audit API response: %#v", events)
	}
	if strings.Contains(rec.Body.String(), "API-SECRET") {
		t.Fatal("audit API exposed the redeemable voucher code")
	}

	post := httptest.NewRequest(http.MethodPost, "/admin/audit", nil)
	postRec := httptest.NewRecorder()
	adminVoucherAuditHandler(postRec, post)
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", postRec.Code)
	}

	invalid := httptest.NewRequest(http.MethodGet, "/admin/audit?limit=201", nil)
	invalidRec := httptest.NewRecorder()
	adminVoucherAuditHandler(invalidRec, invalid)
	if invalidRec.Code != http.StatusBadRequest {
		t.Fatalf("limit 201 status = %d, want 400", invalidRec.Code)
	}
}

func TestAdminUpdatePreservesExistingIdleTimeoutWhenFieldIsOmitted(t *testing.T) {
	isolateVoucherDatabase(t)
	if err := addVoucher(Voucher{Code: "IDLE-PRESERVE", Name: "Idle preserve", Duration: 60, IdleTimeout: 22}); err != nil {
		t.Fatal(err)
	}

	body := `{"id":1,"duration":90,"price":0,"data_limit":0,"is_reusable":false}`
	req := httptest.NewRequest(http.MethodPost, "/admin/update", strings.NewReader(body))
	rec := httptest.NewRecorder()
	adminUpdateHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update without idle_timeout status=%d body=%s", rec.Code, rec.Body.String())
	}
	vouchers, err := getVouchers()
	if err != nil || len(vouchers) != 1 {
		t.Fatalf("read updated voucher: %#v %v", vouchers, err)
	}
	if vouchers[0].IdleTimeout != 22 {
		t.Fatalf("omitting idle_timeout changed policy to %d; want 22", vouchers[0].IdleTimeout)
	}

	body = `{"id":1,"duration":90,"price":0,"data_limit":0,"is_reusable":false,"idle_timeout":0}`
	req = httptest.NewRequest(http.MethodPost, "/admin/update", strings.NewReader(body))
	rec = httptest.NewRecorder()
	adminUpdateHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update with idle_timeout=0 status=%d body=%s", rec.Code, rec.Body.String())
	}
	vouchers, err = getVouchers()
	if err != nil || len(vouchers) != 1 || vouchers[0].IdleTimeout != 0 {
		t.Fatalf("explicit zero did not reset to global inheritance: %#v %v", vouchers, err)
	}
}

func TestVoucherAuditSnapshotIncludesPerClientIdleTimeout(t *testing.T) {
	override := makeVoucherAuditSnapshot(Voucher{ID: 77, Duration: 120, IdleTimeout: 25})
	if override.IdleTimeoutMinutes != 25 {
		t.Fatalf("audit idle timeout=%d, want 25", override.IdleTimeoutMinutes)
	}
	inherited := makeVoucherAuditSnapshot(Voucher{ID: 78, Duration: 60})
	if inherited.IdleTimeoutMinutes != 0 {
		t.Fatalf("unset idle timeout should remain zero/global, got %d", inherited.IdleTimeoutMinutes)
	}
}

func TestVoucherAuditRejectsCorruptLedger(t *testing.T) {
	isolateVoucherDatabase(t)
	if err := os.WriteFile(voucherAuditPath, []byte("{not-json}\n"), 0600); err != nil {
		t.Fatalf("write malformed ledger: %v", err)
	}
	if _, err := readVoucherAudit(10); err == nil {
		t.Fatal("corrupt audit ledger unexpectedly accepted")
	}
}

func TestVoucherBDTPriceAllowsAtMostTwoDecimalPlaces(t *testing.T) {
	valid := []float64{0, 1, 1.2, 1.23, 999999.99}
	for _, price := range valid {
		if err := validateVoucherBDTPrice(price); err != nil {
			t.Errorf("valid BDT price %v rejected: %v", price, err)
		}
	}
	invalid := []float64{-0.01, 1.234, math.NaN(), math.Inf(1), math.MaxFloat64}
	for _, price := range invalid {
		if err := validateVoucherBDTPrice(price); err == nil {
			t.Errorf("invalid BDT price %v unexpectedly accepted", price)
		}
	}
}

func TestVoucherUpdateRollsBackWhenAuditLedgerCannotBeWritten(t *testing.T) {
	isolateVoucherDatabase(t)
	if _, err := addVoucherWithQuota(
		Voucher{Code: "AUDIT-UPDATE", Name: "Original", Duration: 30, Price: 1.25},
		newNftRuntimeWithRunner(&nftFakeRunner{}), "",
	); err != nil {
		t.Fatalf("create initial voucher: %v", err)
	}

	auditDirectory := filepath.Join(t.TempDir(), "not-a-file")
	if err := os.Mkdir(auditDirectory, 0700); err != nil {
		t.Fatalf("create audit directory: %v", err)
	}
	voucherAuditPath = auditDirectory

	_, err := updateVoucherWithQuotaAndRates(
		1, "AUDIT-UPDATE", "Changed", 60, 9.99, 0, 0, 0, false, nil, "",
	)
	if err == nil || !strings.Contains(err.Error(), "voucher audit") {
		t.Fatalf("expected audit write error, got %v", err)
	}
	got, getErr := getVoucherByCode("AUDIT-UPDATE")
	if getErr != nil {
		t.Fatalf("get original voucher: %v", getErr)
	}
	if got.Name != "Original" || got.Duration != 30 || got.Price != 1.25 {
		t.Fatalf("voucher update was not rolled back: %#v", got)
	}
}

func TestRecordVoucherQuotaUsageRecordsOnlyFirstQuotaExhaustion(t *testing.T) {
	isolateVoucherDatabase(t)
	hash := strings.Repeat("b", 64)
	dataMutex.Lock()
	vouchersCache = []Voucher{{
		ID:            83,
		Code:          "QUOTA-EXHAUSTED-TEST",
		Name:          "Quota plan",
		Duration:      60,
		DataLimit:     1,
		DataUsedBytes: 999999,
		DeviceHashes:  []string{hash},
		DeviceBindings: []DeviceBinding{{
			DeviceHash:   hash,
			IP:           "192.0.2.83",
			MAC:          "02:00:00:00:00:83",
			SessionToken: "quota-session-token",
		}},
	}}
	dataMutex.Unlock()

	if err := recordVoucherQuotaUsage(83, hash, "quota-session-token", 1000000); err != nil {
		t.Fatalf("record quota exhaustion: %v", err)
	}
	events, err := readVoucherAudit(10)
	if err != nil {
		t.Fatalf("read quota audit: %v", err)
	}
	if len(events) != 1 || events[0].Action != "quota_exhausted" {
		t.Fatalf("expected one quota_exhausted event, got %#v", events)
	}
	if events[0].Before == nil || events[0].After == nil ||
		events[0].Before.DataUsedBytes != 999999 ||
		events[0].After.DataUsedBytes != 1000000 {
		t.Fatalf("quota exhaustion event has wrong before/after usage: %#v", events[0])
	}

	// Repeated or delayed reports must not create duplicate exhaustion events.
	if err := recordVoucherQuotaUsage(83, hash, "quota-session-token", 1000000); err != nil {
		t.Fatalf("record duplicate quota observation: %v", err)
	}
	events, err = readVoucherAudit(10)
	if err != nil {
		t.Fatalf("read audit after duplicate observation: %v", err)
	}
	if len(events) != 1 || events[0].Action != "quota_exhausted" {
		t.Fatalf("duplicate observation created another event: %#v", events)
	}
}
