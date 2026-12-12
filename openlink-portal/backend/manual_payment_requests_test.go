package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func isolateManualPaymentTest(t *testing.T) {
	t.Helper()
	oldDir := dataDir
	oldAccountReader := manualPaymentAccountReader
	oldOptionReader := manualPaymentUCIOptionReader
	oldRate := manualPaymentRate
	dataDir = t.TempDir()
	manualPaymentUCIOptionReader = func(option string) string {
		if option == "provider_payment_enabled" {
			return "1"
		}
		return ""
	}
	manualPaymentAccountReader = func(channel string) (string, error) {
		switch channel {
		case "bkash":
			return "01700000000", nil
		case "nagad":
			return "01800000000", nil
		case "rocket":
			return "01900000000", nil
		default:
			return "", errors.New("not configured")
		}
	}
	manualPaymentRateMu.Lock()
	manualPaymentRate = make(map[string]manualPaymentRateWindow)
	manualPaymentRateMu.Unlock()
	t.Setenv("OPENLINK_PAYMENT_PLANS_PATH", filepath.Join(dataDir, "payment_plans.json"))
	t.Cleanup(func() {
		dataDir = oldDir
		manualPaymentAccountReader = oldAccountReader
		manualPaymentUCIOptionReader = oldOptionReader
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
		"day-pass", "nagad", "duplicate-ref", "01700000111",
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
