package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func isolateManualPaymentTest(t *testing.T) {
	t.Helper()
	oldDir := dataDir
	oldSettingsReader := manualPaymentSettingsReader
	oldRate := manualPaymentRate
	dataDir = t.TempDir()
	manualPaymentSettingsReader = func() (map[string]string, error) {
		return map[string]string{
			"provider_payment_enabled": "1",
			"provider_bkash": "01700000000",
			"provider_nagad": "01800000000",
			"provider_rocket": "01900000000",
		}, nil
	}
	manualPaymentRateMu.Lock()
	manualPaymentRate = make(map[string]manualPaymentRateWindow)
	manualPaymentRateMu.Unlock()
	t.Setenv("OPENLINK_PAYMENT_PLANS_PATH", filepath.Join(dataDir, "payment_plans.json"))
	t.Cleanup(func() {
		dataDir = oldDir
		manualPaymentSettingsReader = oldSettingsReader
		manualPaymentRateMu.Lock()
		manualPaymentRate = oldRate
		manualPaymentRateMu.Unlock()
	})
	plans := []paymentPlan{{
		ID: "day-pass", Provider: "sslcommerz", Name: "Day pass",
		AmountMinor: 5000, Enabled: false,
		ManualEnabled: true, ManualChannels: []string{"bkash", "nagad"},
		VoucherSpec: PaymentVoucherSpec{
			Name: "Day pass", DurationMinutes: 1440,
			DataLimitMB: 0, UploadLimitKbit: 0, DownloadLimitKbit: 0,
			IdleTimeoutMinutes: 0, Reusable: false, MaxDevices: 1,
		},
	}}
	if err := savePaymentPlans(plans); err != nil {
		t.Fatalf("save manual-only test plan: %v", err)
	}
}

func manualPaymentTestClient() ndsClientInfo {
	return ndsClientInfo{
		IP: "192.0.2.40", MAC: "02:00:00:00:00:40",
		State: ndsStatePreauthenticated, Token: "manual-test-token",
	}
}

func createManualPaymentTestRequest(t *testing.T, reference string, now time.Time) (manualPaymentRequest, string) {
	t.Helper()
	request, secret, err := createManualPaymentRequest(
		"day-pass", "bkash", reference, "01700 000 111",
		manualPaymentTestClient(), now,
	)
	if err != nil {
		t.Fatalf("create manual payment request: %v", err)
	}
	return request, secret
}

func TestManualPaymentPlanCanBeManualOnlyWithoutHostedBroker(t *testing.T) {
	isolateManualPaymentTest(t)
	plans, err := loadPaymentPlans()
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || plans[0].Enabled || !plans[0].ManualEnabled {
		t.Fatalf("manual-only plan configuration = %#v", plans)
	}
	if channels := manualPaymentPlanChannels(plans[0]); len(channels) != 2 ||
		channels[0] != "bkash" || channels[1] != "nagad" {
		t.Fatalf("manual channels = %#v", channels)
	}
}

func TestManualPaymentRequestStoresPendingClaimAndPrivateCancellationHash(t *testing.T) {
	isolateManualPaymentTest(t)
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	request, secret := createManualPaymentTestRequest(t, "TXN-20261212-001", now)
	if request.Status != "pending" || request.AmountMinor != 5000 ||
		request.Channel != "bkash" || request.PayerPhone != "01700000111" {
		t.Fatalf("request = %#v", request)
	}
	if request.CancelTokenHash == secret || request.CancelTokenHash != manualPaymentSecretHash(secret) {
		t.Fatal("cancellation secret was not stored as a one-way hash")
	}
	data, err := os.ReadFile(manualPaymentRequestsPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), secret) {
		t.Fatal("raw cancellation secret was written to the request database")
	}
	info, err := os.Stat(manualPaymentRequestsPath())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("request database mode = %o, want 600", info.Mode().Perm())
	}
}

func TestManualPaymentRejectsDuplicateTransactionReferencePerChannel(t *testing.T) {
	isolateManualPaymentTest(t)
	now := time.Now().UTC()
	_, _ = createManualPaymentTestRequest(t, "DUPLICATE-REF", now)
	if _, _, err := createManualPaymentRequest(
		"day-pass", "bkash", "duplicate-ref", "01700000111",
		manualPaymentTestClient(), now.Add(time.Second),
	); err == nil {
		t.Fatal("duplicate transaction reference was accepted")
	}
	if _, _, err := createManualPaymentRequest(
		"day-pass", "rocket", "unconfigured-channel", "01700000111",
		manualPaymentTestClient(), now.Add(2*time.Second),
	); err == nil {
		t.Fatal("channel not enabled for this plan was accepted")
	}
}

func TestManualPaymentCustomerCanCancelOnlyPendingRequest(t *testing.T) {
	isolateManualPaymentTest(t)
	now := time.Now().UTC()
	request, secret := createManualPaymentTestRequest(t, "CANCEL-ME", now)
	cancelled, err := cancelManualPaymentRequest(request.ID, secret, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != "cancelled" {
		t.Fatalf("status after cancellation = %q", cancelled.Status)
	}
	if _, err := cancelManualPaymentRequest(request.ID, secret, now.Add(2*time.Minute)); err == nil {
		t.Fatal("already cancelled request was cancellable again")
	}
	if _, err := manualPaymentCustomerRequest(request.ID, "invalid-token", now); err == nil {
		t.Fatal("invalid cancellation token retrieved request")
	}
}

func TestManualPaymentPendingRequestExpiresAfterConfiguredTTL(t *testing.T) {
	isolateManualPaymentTest(t)
	now := time.Now().UTC()
	request, secret := createManualPaymentTestRequest(t, "EXPIRE-ME", now)
	view, err := manualPaymentCustomerRequest(request.ID, secret, now.Add(manualPaymentRequestTTL+time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != "expired" {
		t.Fatalf("expired request status = %q", view.Status)
	}
	if _, err := cancelManualPaymentRequest(request.ID, secret, now.Add(manualPaymentRequestTTL+2*time.Second)); err == nil {
		t.Fatal("expired request could still be cancelled")
	}
}

func TestManualPaymentReviewRequiresExplicitOperatorConfirmation(t *testing.T) {
	isolateManualPaymentTest(t)
	now := time.Now().UTC()
	request, secret := createManualPaymentTestRequest(t, "VERIFY-ME", now)
	if _, err := reviewManualPaymentRequest(request.ID, "approve", "I checked the account and payment", false, nil); err == nil {
		t.Fatal("approval without explicit operator confirmation was accepted")
	}
	stored, err := manualPaymentCustomerRequest(request.ID, secret, now)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != "pending" {
		t.Fatalf("request status changed after unconfirmed approval attempt: %q", stored.Status)
	}
}

func TestManualPaymentRejectAndUnderReviewTransitions(t *testing.T) {
	isolateManualPaymentTest(t)
	now := time.Now().UTC()
	request, secret := createManualPaymentTestRequest(t, "REVIEW-ME", now)
	reviewed, err := reviewManualPaymentRequest(request.ID, "review", "Checking merchant account", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if reviewed.Status != "under_review" {
		t.Fatalf("review status = %q", reviewed.Status)
	}
	if _, err := cancelManualPaymentRequest(request.ID, secret, now.Add(time.Second)); err == nil {
		t.Fatal("customer could cancel a request after operator review started")
	}
	rejected, err := reviewManualPaymentRequest(request.ID, "reject", "No matching settlement found", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rejected.Status != "rejected" {
		t.Fatalf("reject status = %q", rejected.Status)
	}
}

func TestManualPaymentApprovalReconcilesExistingVoucherIdempotently(t *testing.T) {
	isolateManualPaymentTest(t)
	isolateVoucherDatabase(t)
	now := time.Now().UTC()
	request, _ := createManualPaymentTestRequest(t, "ALREADY-ISSUED", now)
	dataMutex.Lock()
	vouchersCache = []Voucher{{
		ID: 77, Code: "MANUAL77", Name: "Day pass",
		Duration: 1440, Price: 50,
		ManualPaymentRequestID: request.ID,
	}}
	dataMutex.Unlock()

	approved, err := reviewManualPaymentRequest(
		request.ID, "approve",
		"Verified against merchant-side transaction statement", true, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if approved.Status != "approved" || approved.VoucherID != 77 {
		t.Fatalf("approved request = %#v", approved)
	}
	again, err := reviewManualPaymentRequest(
		request.ID, "approve",
		"Verified against merchant-side transaction statement", true, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if again.Status != "approved" || again.VoucherID != 77 {
		t.Fatalf("idempotent approval = %#v", again)
	}
}

func TestManualPaymentRateLimitIsBoundedPerClientAddress(t *testing.T) {
	isolateManualPaymentTest(t)
	now := time.Now().UTC()
	for i := 0; i < manualPaymentRateLimit; i++ {
		if !allowManualPaymentRequest("192.0.2.55", now.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("request %d was unexpectedly rate limited", i+1)
		}
	}
	if allowManualPaymentRequest("192.0.2.55", now.Add(4*time.Second)) {
		t.Fatal("fourth request in the window was accepted")
	}
	if !allowManualPaymentRequest("192.0.2.56", now.Add(4*time.Second)) {
		t.Fatal("a different client address was rate limited")
	}
}


func rejectManualPaymentForArchiveTest(t *testing.T, request manualPaymentRequest) {
	t.Helper()
	if _, err := reviewManualPaymentRequest(
		request.ID, "reject", "No matching merchant settlement was found", false, nil,
	); err != nil {
		t.Fatalf("reject request for archive test: %v", err)
	}
}

func TestManualPaymentArchiveMovesOnlyTerminalRequestsAndPreservesCustomerStatus(t *testing.T) {
	isolateManualPaymentTest(t)
	now := time.Now().UTC()
	completed, cancellationCode := createManualPaymentTestRequest(t, "ARCHIVE-TERMINAL-001", now)
	pending, _ := createManualPaymentTestRequest(t, "ARCHIVE-PENDING-002", now.Add(time.Second))
	rejectManualPaymentForArchiveTest(t, completed)

	archived, err := archiveManualPaymentRequests(time.Now().UTC().Add(time.Second), true)
	if err != nil {
		t.Fatalf("archive completed manual request: %v", err)
	}
	if archived.Archived != 1 || archived.Moved != 1 || archived.Total != 1 || archived.Remaining != 1 {
		t.Fatalf("archive result = %#v, want one completed request moved", archived)
	}
	active, err := listManualPaymentRequests(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].ID != pending.ID || active[0].Status != "pending" {
		t.Fatalf("active requests after archive = %#v; pending request must remain", active)
	}
	archive, err := listManualPaymentArchive(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if archive.Total != 1 || len(archive.Requests) != 1 ||
		archive.Requests[0].ID != completed.ID || archive.Requests[0].Status != "rejected" {
		t.Fatalf("archived requests = %#v", archive)
	}
	customerCopy, err := manualPaymentCustomerRequest(completed.ID, cancellationCode, time.Now())
	if err != nil {
		t.Fatalf("customer should still be able to track a non-redacted archived request: %v", err)
	}
	if customerCopy.Status != "rejected" {
		t.Fatalf("archived customer status = %q, want rejected", customerCopy.Status)
	}
	info, err := os.Stat(manualPaymentArchivePath())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("archive file mode = %04o, want 0600", info.Mode().Perm())
	}
}


func TestManualPaymentArchiveImportPreviewCommitAndIdempotency(t *testing.T) {
	isolateManualPaymentTest(t)
	request, _ := createManualPaymentTestRequest(t, "ARCHIVE-IMPORT-ROUNDTRIP-007", time.Now().UTC())
	rejectManualPaymentForArchiveTest(t, request)
	if _, err := archiveManualPaymentRequests(time.Now().UTC().Add(time.Second), true); err != nil {
		t.Fatal(err)
	}
	exported, err := exportManualPaymentArchive(time.Now().UTC().Add(2 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	dataDir = t.TempDir()
	preview, err := importManualPaymentArchiveImport(time.Now().UTC().Add(3*time.Second), exported, false)
	if err != nil {
		t.Fatalf("preview archive import: %v", err)
	}
	if preview.Added != 1 || preview.Total != 1 || preview.SkippedDuplicates != 0 {
		t.Fatalf("preview result = %#v", preview)
	}
	empty, err := loadManualPaymentArchiveLocked()
	if err != nil || len(empty.Requests) != 0 {
		t.Fatalf("preview changed archive store: records=%d err=%v", len(empty.Requests), err)
	}
	committed, err := importManualPaymentArchiveImport(time.Now().UTC().Add(4*time.Second), exported, true)
	if err != nil {
		t.Fatalf("commit archive import: %v", err)
	}
	if committed.Added != 1 || committed.Total != 1 || committed.SkippedDuplicates != 0 {
		t.Fatalf("commit result = %#v", committed)
	}
	second, err := importManualPaymentArchiveImport(time.Now().UTC().Add(5*time.Second), exported, true)
	if err != nil {
		t.Fatalf("repeat archive import: %v", err)
	}
	if second.Added != 0 || second.Total != 1 || second.SkippedDuplicates != 1 {
		t.Fatalf("idempotent import result = %#v", second)
	}
	store, err := loadManualPaymentArchiveLocked()
	if err != nil || len(store.Requests) != 1 || store.Requests[0].Request.CancelTokenHash != "" {
		t.Fatalf("import restored unexpected archive state: %#v err=%v", store, err)
	}
}

func TestManualPaymentArchiveBackupUsesAuthenticatedEncryption(t *testing.T) {
	client := &paymentBrokerClient{
		siteID: "mir3-lab",
		key: []byte(strings.Repeat("42", 32)),
	}
	exported := manualPaymentArchiveExport{
		Version: manualPaymentArchiveVersion,
		ExportedAt: time.Now().UTC().Truncate(time.Second),
		Total: 0,
		Requests: []manualPaymentArchiveExportEntry{},
	}
	envelope, err := sealManualPaymentArchiveBackup(client, exported)
	if err != nil {
		t.Fatalf("seal archive: %v", err)
	}
	if envelope.Algorithm != "AES-256-GCM" || envelope.SiteID != client.siteID {
		t.Fatalf("invalid encrypted backup envelope: %#v", envelope)
	}
	opened, err := openManualPaymentArchiveBackup(client, envelope)
	if err != nil {
		t.Fatalf("open archive backup: %v", err)
	}
	if opened.Version != exported.Version || opened.Total != exported.Total ||
		!opened.ExportedAt.Equal(exported.ExportedAt) || len(opened.Requests) != 0 {
		t.Fatalf("decrypted archive mismatch: %#v", opened)
	}
	tampered := envelope
	tampered.Ciphertext = "!" + tampered.Ciphertext[1:]
	if _, err := openManualPaymentArchiveBackup(client, tampered); err == nil {
		t.Fatal("tampered encrypted backup was accepted")
	}
	wrongKey := &paymentBrokerClient{siteID: client.siteID, key: []byte(strings.Repeat("43", 32))}
	if _, err := openManualPaymentArchiveBackup(wrongKey, envelope); err == nil {
		t.Fatal("archive was decrypted with the wrong site key")
	}
	zeroPaymentBrokerBytes(client.key)
	zeroPaymentBrokerBytes(wrongKey.key)
}

func TestManualPaymentArchiveRetryReconcilesExistingArchivedSnapshot(t *testing.T) {
	isolateManualPaymentTest(t)
	request, _ := createManualPaymentTestRequest(t, "ARCHIVE-RETRY-003", time.Now().UTC())
	rejectManualPaymentForArchiveTest(t, request)

	manualPaymentRequestsMu.Lock()
	archive, err := loadManualPaymentArchiveLocked()
	if err != nil {
		manualPaymentRequestsMu.Unlock()
		t.Fatal(err)
	}
	entry := manualPaymentArchiveEntry{
		Request: request,
		ArchivedAt: time.Now().UTC().Add(time.Second),
		TransactionReferenceHash: manualPaymentArchiveReferenceHash(request.Channel, request.TransactionReference),
	}
	// Use the persisted terminal request rather than the original pending copy.
	active, err := loadManualPaymentRequestsLocked()
	if err != nil {
		manualPaymentRequestsMu.Unlock()
		t.Fatal(err)
	}
	for _, current := range active.Requests {
		if current.ID == request.ID {
			entry.Request = current
			break
		}
	}
	archive.Requests = append(archive.Requests, entry)
	if err := saveManualPaymentArchiveLocked(archive); err != nil {
		manualPaymentRequestsMu.Unlock()
		t.Fatal(err)
	}
	manualPaymentRequestsMu.Unlock()

	result, err := archiveManualPaymentRequests(time.Now().UTC().Add(2*time.Second), true)
	if err != nil {
		t.Fatalf("retry archive reconciliation: %v", err)
	}
	if result.Archived != 0 || result.Moved != 1 || result.Total != 1 {
		t.Fatalf("retry result = %#v; existing archive entry must be reused", result)
	}
	active, err = loadManualPaymentRequestsLocked()
	if err != nil {
		t.Fatal(err)
	}
	if len(active.Requests) != 0 {
		t.Fatalf("active request remained after retry reconciliation: %#v", active.Requests)
	}
}

func TestManualPaymentArchivedReferenceCannotBeSubmittedAgain(t *testing.T) {
	isolateManualPaymentTest(t)
	reference := "ARCHIVE-DUPLICATE-004"
	request, _ := createManualPaymentTestRequest(t, reference, time.Now().UTC())
	rejectManualPaymentForArchiveTest(t, request)
	if _, err := archiveManualPaymentRequests(time.Now().UTC().Add(time.Second), true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := createManualPaymentRequest(
		"day-pass", "bkash", strings.ToLower(reference), "01700 000 111",
		manualPaymentTestClient(), time.Now().UTC().Add(2*time.Second),
	); err == nil {
		t.Fatal("transaction reference was accepted again after its original request was archived")
	}
}

func TestManualPaymentArchiveRetentionWorkerPassRedactsWithoutListing(t *testing.T) {
	isolateManualPaymentTest(t)
	reference := "ARCHIVE-SCHEDULED-RETENTION-005A"
	request, _ := createManualPaymentTestRequest(t, reference, time.Now().UTC())
	rejectManualPaymentForArchiveTest(t, request)
	archivedAt := time.Now().UTC().Add(time.Second)
	if _, err := archiveManualPaymentRequests(archivedAt, true); err != nil {
		t.Fatal(err)
	}
	count, err := redactExpiredManualPaymentArchive(archivedAt.Add(manualPaymentArchivePIIRetention + time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("retention pass redacted %d records; want 1", count)
	}
	store, err := loadManualPaymentArchiveLocked()
	if err != nil {
		t.Fatal(err)
	}
	if len(store.Requests) != 1 || store.Requests[0].PIIRedactedAt.IsZero() ||
		store.Requests[0].Request.TransactionReference != "" ||
		store.Requests[0].Request.PayerPhone != "" ||
		store.Requests[0].Request.ClientIP != "" ||
		store.Requests[0].Request.ClientMAC != "" {
		t.Fatalf("scheduled retention did not persist redaction: %#v", store)
	}
	// Running the retention pass again must be idempotent.
	count, err = redactExpiredManualPaymentArchive(archivedAt.Add(manualPaymentArchivePIIRetention + 2*time.Second))
	if err != nil || count != 0 {
		t.Fatalf("second retention pass = %d, %v; want 0, nil", count, err)
	}
}

func TestManualPaymentArchiveRedactsPersonalDataAfterRetentionButKeepsAuditSummary(t *testing.T) {
	isolateManualPaymentTest(t)
	reference := "ARCHIVE-REDACT-005"
	request, cancellationCode := createManualPaymentTestRequest(t, reference, time.Now().UTC())
	rejectManualPaymentForArchiveTest(t, request)
	archivedAt := time.Now().UTC().Add(time.Second)
	if _, err := archiveManualPaymentRequests(archivedAt, true); err != nil {
		t.Fatal(err)
	}

	response, err := listManualPaymentArchive(archivedAt.Add(manualPaymentArchivePIIRetention + time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if response.Total != 1 || response.Redacted != 1 || len(response.Requests) != 1 {
		t.Fatalf("redaction response = %#v", response)
	}
	view := response.Requests[0]
	if view.PIIRedactedAt.IsZero() || view.TransactionReference != "Redacted after 90-day retention" ||
		view.PayerPhone != "" || view.ClientIP != "" || view.ClientMAC != "" || view.ReviewNote != "" {
		t.Fatalf("personal data was not redacted from archive view: %#v", view)
	}
	archived, err := loadManualPaymentArchiveLocked()
	if err != nil {
		t.Fatal(err)
	}
	entry := archived.Requests[0]
	if entry.TransactionReferenceHash != manualPaymentArchiveReferenceHash("bkash", reference) ||
		entry.Request.AmountMinor != 5000 || entry.Request.Currency != "BDT" ||
		entry.Request.Channel != "bkash" || entry.Request.Status != "rejected" ||
		entry.Request.PlanID != "day-pass" {
		t.Fatalf("audit summary was not retained after redaction: %#v", entry)
	}
	if _, err := manualPaymentCustomerRequest(request.ID, cancellationCode, time.Now()); err == nil {
		t.Fatal("customer tracking credential remained usable after its 90-day retention window")
	}
	if _, _, err := createManualPaymentRequest(
		"day-pass", "bkash", reference, "01700 000 111",
		manualPaymentTestClient(), time.Now().UTC().Add(2*time.Second),
	); err == nil {
		t.Fatal("redaction removed the archived reference digest used to prevent duplicate submission")
	}
}

func TestAdminManualPaymentArchiveRequiresExplicitConfirmation(t *testing.T) {
	isolateManualPaymentTest(t)
	request, _ := createManualPaymentTestRequest(t, "ARCHIVE-ADMIN-006", time.Now().UTC())
	rejectManualPaymentForArchiveTest(t, request)

	body := strings.NewReader(`{"action":"archive_completed","operator_confirmed":false}`)
	req := httptest.NewRequest(http.MethodPost, "/admin/payments/manual-requests", body)
	recorder := httptest.NewRecorder()
	adminManualPaymentRequestsHandler(recorder, req)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("unconfirmed archive status = %d, want conflict", recorder.Code)
	}
	active, err := listManualPaymentRequests(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 {
		t.Fatalf("unconfirmed archive changed active requests: %#v", active)
	}

	body = strings.NewReader(`{"action":"archive_completed","operator_confirmed":true}`)
	req = httptest.NewRequest(http.MethodPost, "/admin/payments/manual-requests", body)
	recorder = httptest.NewRecorder()
	adminManualPaymentRequestsHandler(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("confirmed archive status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var result manualPaymentArchiveResult
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Moved != 1 || result.Archived != 1 {
		t.Fatalf("confirmed archive result = %#v", result)
	}
}


func TestAdminManualPaymentArchiveExportOmitsCancellationHashes(t *testing.T) {
	isolateManualPaymentTest(t)
	reference := "ARCHIVE-EXPORT-007"
	request, _ := createManualPaymentTestRequest(t, reference, time.Now().UTC())
	rejectManualPaymentForArchiveTest(t, request)
	if _, err := archiveManualPaymentRequests(time.Now().UTC().Add(time.Second), true); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/admin/payments/manual-requests?view=archive&format=export", nil)
	recorder := httptest.NewRecorder()
	adminManualPaymentRequestsHandler(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("archive export status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Header().Get("Content-Disposition"), "openlink-manual-payment-archive.json") {
		t.Fatalf("archive export is not marked as a download: %q", recorder.Header().Get("Content-Disposition"))
	}
	if strings.Contains(recorder.Body.String(), "cancel_token_hash") {
		t.Fatal("archive export disclosed a customer cancellation-token hash")
	}
	var exported manualPaymentArchiveExport
	if err := json.Unmarshal(recorder.Body.Bytes(), &exported); err != nil {
		t.Fatal(err)
	}
	if exported.Total != 1 || len(exported.Requests) != 1 ||
		exported.Requests[0].Request.TransactionReference != reference ||
		exported.Requests[0].Request.PayerPhone == "" {
		t.Fatalf("unexpected archive export: %#v", exported)
	}
}


func TestManualPaymentCustomerTrackingTriggersPIIRedactionAtArchiveExpiry(t *testing.T) {
	isolateManualPaymentTest(t)
	request, cancelCode := createManualPaymentTestRequest(t, "ARCHIVE-TRACK-EXPIRY-008", time.Now().UTC())
	rejectManualPaymentForArchiveTest(t, request)
	archivedAt := time.Now().UTC().Add(time.Second)
	if _, err := archiveManualPaymentRequests(archivedAt, true); err != nil {
		t.Fatal(err)
	}

	// Do not visit the admin archive view first. A customer lookup itself must
	// enforce the 90-day PII deadline before it returns archived request data.
	_, err := manualPaymentCustomerRequest(
		request.ID, cancelCode, archivedAt.Add(manualPaymentArchivePIIRetention+time.Second),
	)
	if err == nil {
		t.Fatal("customer status lookup returned an archived request after its PII retention deadline")
	}
	archive, err := loadManualPaymentArchiveLocked()
	if err != nil {
		t.Fatal(err)
	}
	entry := archive.Requests[0]
	if entry.PIIRedactedAt.IsZero() || entry.Request.TransactionReference != "" ||
		entry.Request.PayerPhone != "" || entry.Request.ClientIP != "" ||
		entry.Request.ClientMAC != "" || entry.Request.CancelTokenHash != "" {
		t.Fatalf("customer lookup did not trigger the expected privacy redaction: %#v", entry)
	}
}
