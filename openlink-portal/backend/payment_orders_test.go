package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakePaymentAdapter struct {
	callback        PaymentNotification
	authoritative   PaymentNotification
	callbackErr     error
	statusLookupErr error
	requireDeadline bool
}

func (f fakePaymentAdapter) VerifyCallback(context.Context, http.Header, []byte) (PaymentNotification, error) {
	return f.callback, f.callbackErr
}

func (f fakePaymentAdapter) FetchTransactionStatus(ctx context.Context, _ PaymentNotification) (PaymentNotification, error) {
	if f.requireDeadline {
		if _, ok := ctx.Deadline(); !ok {
			return PaymentNotification{}, errors.New("provider status lookup has no deadline")
		}
	}
	return f.authoritative, f.statusLookupErr
}

func setupPaymentOrderTest(t *testing.T) {
	t.Helper()
	oldPath := paymentOrderPath
	paymentOrderPath = filepath.Join(t.TempDir(), "payment_orders.json")
	paymentAdaptersMu.Lock()
	oldAdapters := paymentAdapters
	paymentAdapters = make(map[string]PaymentProviderAdapter)
	paymentAdaptersMu.Unlock()
	t.Cleanup(func() {
		paymentOrderPath = oldPath
		paymentAdaptersMu.Lock()
		paymentAdapters = oldAdapters
		paymentAdaptersMu.Unlock()
	})
}

func TestPaymentOrderPersistsSSLCOMMERZPaymentChannel(t *testing.T) {
	setupPaymentOrderTest(t)
	order, err := createPaymentOrder("sslcommerz", "wifi-plan", 1500, "channel-order-key-0001", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	updated, err := updatePaymentOrderPaymentChannel(order.ID, "Nagad")
	if err != nil {
		t.Fatal(err)
	}
	if updated.PaymentChannel != "Nagad" {
		t.Fatalf("payment channel was not attached to the order: %#v", updated)
	}
	reloaded, err := loadPaymentOrder(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.PaymentChannel != "Nagad" {
		t.Fatalf("payment channel was not persisted: %#v", reloaded)
	}
	if _, err := updatePaymentOrderPaymentChannel(order.ID, "Rocket"); err == nil {
		t.Fatal("conflicting payment channel attribution was accepted")
	}
	if _, err := updatePaymentOrderPaymentChannel(order.ID, "Nagad\nforged-log-entry"); err == nil {
		t.Fatal("control characters in payment channel attribution were accepted")
	}
}

func TestPaymentVoucherSpecIsSnapshottedAndIncludedInIdempotency(t *testing.T) {
	setupPaymentOrderTest(t)
	now := time.Now().UTC()
	spec := PaymentVoucherSpec{
		Name: "Business access", DurationMinutes: 45, DataLimitMB: 500,
		UploadLimitKbit: 1024, DownloadLimitKbit: 2048,
		Reusable: true, MaxDevices: 3,
	}
	first, err := createPaymentOrderWithVoucherSpec("sandbox", "plan-45m", 1299, "spec-order-key-0001", spec, now)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := createPaymentOrderWithVoucherSpec("sandbox", "plan-45m", 1299, "spec-order-key-0001", spec, now.Add(time.Minute))
	if err != nil || retry.ID != first.ID {
		t.Fatalf("idempotent voucher order retry failed: %#v %v", retry, err)
	}
	if first.VoucherSpec == nil || *first.VoucherSpec != spec {
		t.Fatalf("voucher terms were not snapshotted: %#v", first.VoucherSpec)
	}
	changed := spec
	changed.MaxDevices = 4
	if _, err := createPaymentOrderWithVoucherSpec("sandbox", "plan-45m", 1299, "spec-order-key-0001", changed, now); err == nil {
		t.Fatal("idempotency key reused with different voucher terms")
	}
	if _, err := createPaymentOrderWithVoucherSpec("sandbox", "plan-45m", 1299, "spec-order-key-0002", PaymentVoucherSpec{DurationMinutes: 30, Reusable: false, MaxDevices: 2}, now); err == nil {
		t.Fatal("single-use voucher accepted a concurrent-device limit greater than one")
	}
}

func TestPaymentOrderAdminCreationRequiresVoucherTerms(t *testing.T) {
	setupPaymentOrderTest(t)
	body := `{"provider":"sandbox","plan":"plan-30m","amount_minor":1250,"idempotency_key":"admin-order-key-001","voucher_spec":{"name":"Admin plan","duration_minutes":30,"data_limit_mb":0,"upload_limit_kbit":0,"download_limit_kbit":0,"reusable":false,"max_devices":1}}`
	req := httptest.NewRequest(http.MethodPost, "/admin/payments/orders/create", strings.NewReader(body))
	rec := httptest.NewRecorder()
	adminCreatePaymentOrderHandler(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create order status=%d body=%s", rec.Code, rec.Body.String())
	}
	var order PaymentOrder
	if err := json.Unmarshal(rec.Body.Bytes(), &order); err != nil {
		t.Fatal(err)
	}
	if order.VoucherSpec == nil || order.VoucherSpec.DurationMinutes != 30 || order.Status != "pending" {
		t.Fatalf("order did not preserve voucher terms: %#v", order)
	}
	missing := httptest.NewRequest(http.MethodPost, "/admin/payments/orders/create",
		strings.NewReader(`{"provider":"sandbox","plan":"plan-30m","amount_minor":1250,"idempotency_key":"admin-order-key-002"}`))
	missingRec := httptest.NewRecorder()
	adminCreatePaymentOrderHandler(missingRec, missing)
	if missingRec.Code != http.StatusBadRequest {
		t.Fatalf("missing voucher terms status=%d, want 400", missingRec.Code)
	}
}

func TestVerifiedPaymentWebhookFulfillsOnceAndRetriesRefundRevocation(t *testing.T) {
	setupPaymentOrderTest(t)
	isolateVoucherDatabase(t)
	spec := PaymentVoucherSpec{
		Name: "Paid customer", DurationMinutes: 60, DataLimitMB: 0,
		IdleTimeoutMinutes: 18, Reusable: true, MaxDevices: 2,
	}
	order, err := createPaymentOrderWithVoucherSpec("sandbox", "plan-60m", 2500, "fulfil-order-key-001", spec, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	verifiedCallback := PaymentNotification{
		Provider: "sandbox", EventID: "event-paid-0000001", OrderID: order.ID,
		TransactionID: "txn-paid-0001", AmountMinor: 2500, Currency: "BDT", Status: "pending",
	}
	authoritative := verifiedCallback
	authoritative.Status = "verified"
	if err := registerPaymentAdapter("sandbox", fakePaymentAdapter{callback: verifiedCallback, authoritative: authoritative}); err != nil {
		t.Fatal(err)
	}
	call := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/payment/webhook/sandbox", nil)
		req.TLS = &tls.ConnectionState{}
		rec := httptest.NewRecorder()
		paymentWebhookHandlerWithDeps(rec, req, newNftRuntimeWithRunner(&nftFakeRunner{}), func(string) error { return nil })
		return rec
	}
	first := call()
	if first.Code != http.StatusOK {
		t.Fatalf("verified webhook status=%d body=%s", first.Code, first.Body.String())
	}
	var firstReply map[string]interface{}
	if err := json.Unmarshal(first.Body.Bytes(), &firstReply); err != nil {
		t.Fatal(err)
	}
	if firstReply["voucher_id"] == nil {
		t.Fatalf("verified response omitted voucher ID: %#v", firstReply)
	}
	vouchers, err := getVouchers()
	if err != nil || len(vouchers) != 1 {
		t.Fatalf("expected exactly one issued voucher; vouchers=%#v err=%v", vouchers, err)
	}
	issued := vouchers[0]
	if issued.PaymentOrderID != order.ID || issued.Duration != 60 || issued.Price != 25 ||
		issued.MaxDevices != 2 || issued.DataLimit != 0 || issued.IdleTimeout != 18 {
		t.Fatalf("issued voucher does not match verified order: %#v", issued)
	}
	linked, err := loadPaymentOrder(order.ID)
	if err != nil || linked.VoucherID != issued.ID {
		t.Fatalf("payment order voucher link missing: %#v %v", linked, err)
	}
	if duplicate := call(); duplicate.Code != http.StatusOK {
		t.Fatalf("duplicate verified callback status=%d body=%s", duplicate.Code, duplicate.Body.String())
	}
	vouchers, err = getVouchers()
	if err != nil || len(vouchers) != 1 || vouchers[0].ID != issued.ID {
		t.Fatalf("duplicate callback created another voucher: %#v %v", vouchers, err)
	}

	dataMutex.Lock()
	vouchersCache[0].DeviceBindings = []DeviceBinding{{
		DeviceHash: strings.Repeat("a", 64), IP: "192.0.2.90", MAC: "02:00:00:00:00:90",
		SessionToken: "paid-session-token-90",
	}}
	if err := saveVouchersLocked(); err != nil {
		dataMutex.Unlock()
		t.Fatal(err)
	}
	dataMutex.Unlock()

	refundCallback := PaymentNotification{
		Provider: "sandbox", EventID: "event-refund-000001", OrderID: order.ID,
		TransactionID: "txn-paid-0001", AmountMinor: 2500, Currency: "BDT", Status: "pending",
	}
	refundAuthoritative := refundCallback
	refundAuthoritative.Status = "refunded"
	paymentAdaptersMu.Lock()
	paymentAdapters["sandbox"] = fakePaymentAdapter{callback: refundCallback, authoritative: refundAuthoritative}
	paymentAdaptersMu.Unlock()

	fail := errors.New("OpenNDS is unavailable")
	refundReq := httptest.NewRequest(http.MethodPost, "/payment/webhook/sandbox", nil)
	refundReq.TLS = &tls.ConnectionState{}
	refundRec := httptest.NewRecorder()
	paymentWebhookHandlerWithDeps(refundRec, refundReq, newNftRuntimeWithRunner(&nftFakeRunner{}), func(string) error { return fail })
	if refundRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("refund with unconfirmed deauth status=%d body=%s", refundRec.Code, refundRec.Body.String())
	}
	vouchers, err = getVouchers()
	if err != nil || len(vouchers) != 1 || vouchers[0].DeviceBindings[0].SessionToken == "" {
		t.Fatalf("voucher removed despite failed deauthentication: %#v %v", vouchers, err)
	}

	refundRetryReq := httptest.NewRequest(http.MethodPost, "/payment/webhook/sandbox", nil)
	refundRetryReq.TLS = &tls.ConnectionState{}
	refundRetryRec := httptest.NewRecorder()
	fakeNft := &nftFakeRunner{responses: []nftFakeResponse{tableListResponse(false)}}
	paymentWebhookHandlerWithDeps(refundRetryRec, refundRetryReq, newNftRuntimeWithRunner(fakeNft), func(string) error { return nil })
	if refundRetryRec.Code != http.StatusOK {
		t.Fatalf("refund retry status=%d body=%s", refundRetryRec.Code, refundRetryRec.Body.String())
	}
	vouchers, err = getVouchers()
	if err != nil || len(vouchers) != 0 {
		t.Fatalf("voucher remains after confirmed deauthentication: %#v %v", vouchers, err)
	}
	finalOrder, err := loadPaymentOrder(order.ID)
	if err != nil || finalOrder.Status != "refunded" || finalOrder.VoucherID != issued.ID {
		t.Fatalf("refunded order lost its durable voucher link: %#v %v", finalOrder, err)
	}
}

func TestVerifiedPaymentVoucherLinkRecoversAfterVoucherCommitBeforeOrderLink(t *testing.T) {
	setupPaymentOrderTest(t)
	isolateVoucherDatabase(t)
	spec := PaymentVoucherSpec{DurationMinutes: 30, Reusable: false, MaxDevices: 1}
	order, err := createPaymentOrderWithVoucherSpec("sandbox", "plan-30m", 500, "recover-link-order-01", spec, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	_, err = applyPaymentNotification(PaymentNotification{
		Provider: "sandbox", EventID: "event-recover-paid-01", OrderID: order.ID,
		TransactionID: "txn-recover-001", AmountMinor: 500, Currency: "BDT", Status: "verified",
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	created, err := addVoucherWithQuota(Voucher{
		Code: "RECOVER-ORDER-VOUCHER", Duration: 30, Price: 5,
		IsReusable: false, MaxDevices: 1, PaymentOrderID: order.ID,
	}, newNftRuntimeWithRunner(&nftFakeRunner{}), "")
	if err != nil {
		t.Fatal(err)
	}
	linked, recovered, err := fulfillVerifiedPaymentOrder(order.ID, newNftRuntimeWithRunner(&nftFakeRunner{}))
	if err != nil {
		t.Fatal(err)
	}
	if linked.VoucherID != created.ID || recovered.ID != created.ID {
		t.Fatalf("recovery linked a different voucher: order=%#v recovered=%#v", linked, recovered)
	}
	vouchers, err := getVouchers()
	if err != nil || len(vouchers) != 1 {
		t.Fatalf("recovery created a duplicate voucher: %#v %v", vouchers, err)
	}
}

func TestAdminPaymentOrderReconcileResumesStoredVerifiedOrder(t *testing.T) {
	setupPaymentOrderTest(t)
	isolateVoucherDatabase(t)
	order, err := createPaymentOrderWithVoucherSpec(
		"sandbox", "plan-30m", 500, "reconcile-order-key01",
		PaymentVoucherSpec{DurationMinutes: 30, Reusable: false, MaxDevices: 1}, time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}
	_, err = applyPaymentNotification(PaymentNotification{
		Provider: "sandbox", EventID: "reconcile-event-01", OrderID: order.ID,
		TransactionID: "reconcile-txn-01", AmountMinor: 500, Currency: "BDT", Status: "verified",
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/admin/payments/orders/reconcile",
		strings.NewReader(`{"order_id":"`+order.ID+`"}`))
	rec := httptest.NewRecorder()
	adminRetryPaymentOrderHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("reconcile status=%d body=%s", rec.Code, rec.Body.String())
	}
	vouchers, err := getVouchers()
	if err != nil || len(vouchers) != 1 || vouchers[0].PaymentOrderID != order.ID {
		t.Fatalf("stored verified order not fulfilled exactly once: %#v %v", vouchers, err)
	}
	linked, err := loadPaymentOrder(order.ID)
	if err != nil || linked.VoucherID != vouchers[0].ID {
		t.Fatalf("reconciliation did not persist the voucher link: %#v %v", linked, err)
	}
}

func TestAdminPaymentOrderReconcileCannotMarkPendingOrderPaid(t *testing.T) {
	setupPaymentOrderTest(t)
	order, err := createPaymentOrderWithVoucherSpec(
		"sandbox", "plan-30m", 500, "reconcile-pending01",
		PaymentVoucherSpec{DurationMinutes: 30, Reusable: false, MaxDevices: 1}, time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/admin/payments/orders/reconcile",
		strings.NewReader(`{"order_id":"`+order.ID+`"}`))
	rec := httptest.NewRecorder()
	adminRetryPaymentOrderHandler(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("pending-order reconcile status=%d, want 409 body=%s", rec.Code, rec.Body.String())
	}
	updated, err := loadPaymentOrder(order.ID)
	if err != nil || updated.Status != "pending" || updated.VoucherID != 0 {
		t.Fatalf("operator reconciliation changed payment state: %#v %v", updated, err)
	}
}

func TestFailedPaymentWebhookAcknowledgesWithoutVoucherFulfillment(t *testing.T) {
	setupPaymentOrderTest(t)
	isolateVoucherDatabase(t)
	order, err := createPaymentOrderWithVoucherSpec(
		"sandbox", "plan-30m", 500, "failed-order-key01",
		PaymentVoucherSpec{DurationMinutes: 30, Reusable: false, MaxDevices: 1}, time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}
	callback := PaymentNotification{
		Provider: "sandbox", EventID: "event-failure-0001", OrderID: order.ID,
		TransactionID: "txn-failure-0001", AmountMinor: 500, Currency: "BDT", Status: "pending",
	}
	authoritative := callback
	authoritative.Status = "failed"
	if err := registerPaymentAdapter("sandbox", fakePaymentAdapter{
		callback: callback, authoritative: authoritative,
	}); err != nil {
		t.Fatal(err)
	}
	call := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/payment/webhook/sandbox", nil)
		req.TLS = &tls.ConnectionState{}
		rec := httptest.NewRecorder()
		paymentWebhookHandlerWithDeps(rec, req, newNftRuntimeWithRunner(&nftFakeRunner{}), func(string) error { return nil })
		return rec
	}
	for attempt := 1; attempt <= 2; attempt++ {
		rec := call()
		if rec.Code != http.StatusOK {
			t.Fatalf("failed-payment callback attempt %d status=%d body=%s", attempt, rec.Code, rec.Body.String())
		}
	}
	updated, err := loadPaymentOrder(order.ID)
	if err != nil || updated.Status != "failed" || updated.VoucherID != 0 {
		t.Fatalf("failed order state is invalid: %#v %v", updated, err)
	}
	vouchers, err := getVouchers()
	if err != nil || len(vouchers) != 0 {
		t.Fatalf("failed payment unexpectedly issued a voucher: %#v %v", vouchers, err)
	}
}

func TestPaymentOrderCreationIsIdempotentAndBDTOnly(t *testing.T) {
	setupPaymentOrderTest(t)
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	first, err := createPaymentOrder("sandbox", "plan-30m", 12500, "order-key-00000001", now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := createPaymentOrder("sandbox", "plan-30m", 12500, "order-key-00000001", now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || second.Status != "pending" || second.Currency != "BDT" {
		t.Fatalf("idempotent order mismatch: first=%#v second=%#v", first, second)
	}
	if _, err := createPaymentOrder("sandbox", "plan-60m", 12500, "order-key-00000001", now); err == nil {
		t.Fatal("reused idempotency key with different plan was accepted")
	}
	if _, err := createPaymentOrder("sandbox", "plan-30m", 12500, "order-key-00000002", now); err != nil {
		t.Fatalf("new idempotency key rejected: %v", err)
	}
}

func TestPaymentVerificationChecksAmountCurrencyAndSupportsRefundTransitions(t *testing.T) {
	setupPaymentOrderTest(t)
	now := time.Now().UTC()
	order, err := createPaymentOrder("sandbox", "plan-30m", 12500, "order-key-00000001", now)
	if err != nil {
		t.Fatal(err)
	}
	verified := PaymentNotification{
		Provider: "sandbox", EventID: "event-verified-0001",
		OrderID: order.ID, TransactionID: "txn-1001",
		AmountMinor: 12500, Currency: "BDT", Status: "verified",
	}
	if _, err := applyPaymentNotification(PaymentNotification{
		Provider: "sandbox", EventID: "event-wrong-amount",
		OrderID: order.ID, TransactionID: "txn-1001",
		AmountMinor: 12501, Currency: "BDT", Status: "verified",
	}, now); err == nil {
		t.Fatal("amount mismatch was accepted")
	}
	if _, err := applyPaymentNotification(PaymentNotification{
		Provider: "sandbox", EventID: "event-wrong-currency",
		OrderID: order.ID, TransactionID: "txn-1001",
		AmountMinor: 12500, Currency: "USD", Status: "verified",
	}, now); err == nil {
		t.Fatal("currency mismatch was accepted")
	}
	got, err := applyPaymentNotification(verified, now)
	if err != nil || got.Status != "verified" {
		t.Fatalf("verification failed: order=%#v err=%v", got, err)
	}
	repeated, err := applyPaymentNotification(verified, now.Add(time.Second))
	if err != nil || repeated.Status != "verified" {
		t.Fatalf("duplicate callback was not idempotent: order=%#v err=%v", repeated, err)
	}
	refund := PaymentNotification{
		Provider: "sandbox", EventID: "event-refund-0001",
		OrderID: order.ID, TransactionID: "txn-1001",
		AmountMinor: 12500, Currency: "BDT", Status: "refunded",
	}
	got, err = applyPaymentNotification(refund, now.Add(2*time.Second))
	if err != nil || got.Status != "refunded" {
		t.Fatalf("refund transition failed: order=%#v err=%v", got, err)
	}
	reversal := refund
	reversal.EventID = "event-reversal-0001"
	reversal.Status = "reversed"
	got, err = applyPaymentNotification(reversal, now.Add(3*time.Second))
	if err != nil || got.Status != "reversed" {
		t.Fatalf("reversal transition failed: order=%#v err=%v", got, err)
	}
	if _, err := applyPaymentNotification(refund, now.Add(4*time.Second)); err != nil {
		t.Fatalf("replayed original refund event should be idempotent: %v", err)
	}
}

func TestPaymentTransactionAndEventIDsCannotBeReusedAcrossOrders(t *testing.T) {
	setupPaymentOrderTest(t)
	now := time.Now().UTC()
	first, err := createPaymentOrder("sandbox", "plan-a", 100, "order-key-00000001", now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := createPaymentOrder("sandbox", "plan-b", 200, "order-key-00000002", now)
	if err != nil {
		t.Fatal(err)
	}
	firstNotice := PaymentNotification{
		Provider: "sandbox", EventID: "event-first-00001",
		OrderID: first.ID, TransactionID: "txn-reused",
		AmountMinor: 100, Currency: "BDT", Status: "verified",
	}
	if _, err := applyPaymentNotification(firstNotice, now); err != nil {
		t.Fatal(err)
	}
	secondNotice := firstNotice
	secondNotice.EventID = "event-second-0001"
	secondNotice.OrderID = second.ID
	secondNotice.AmountMinor = 200
	if _, err := applyPaymentNotification(secondNotice, now); err == nil {
		t.Fatal("provider transaction reused across orders was accepted")
	}
	secondNotice.TransactionID = "txn-second"
	secondNotice.EventID = firstNotice.EventID
	if _, err := applyPaymentNotification(secondNotice, now); err == nil {
		t.Fatal("provider event ID reused across orders was accepted")
	}
}

func loadPaymentOrdersForTest() ([]PaymentOrder, error) {
	paymentOrdersMu.Lock()
	defer paymentOrdersMu.Unlock()
	return loadPaymentOrdersLocked()
}

func TestPaymentWebhookRequiresAuthoritativeStatusAndMatchingDetails(t *testing.T) {
	setupPaymentOrderTest(t)
	order, err := createPaymentOrder("sandbox", "plan-a", 100, "order-key-00000001", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	callback := PaymentNotification{
		Provider: "sandbox", EventID: "event-authoritative-0001",
		OrderID: order.ID, TransactionID: "txn-authoritative",
		AmountMinor: 100, Currency: "BDT", Status: "verified",
	}
	badAuthoritative := callback
	badAuthoritative.AmountMinor = 101
	if err := registerPaymentAdapter("sandbox", fakePaymentAdapter{
		callback: callback, authoritative: badAuthoritative,
	}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/payment/webhook/sandbox", nil)
	req.TLS = &tls.ConnectionState{}
	rec := httptest.NewRecorder()
	paymentWebhookHandler(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("mismatched authoritative amount status = %d, want 409", rec.Code)
	}
	orders, err := loadPaymentOrdersForTest()
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 1 || orders[0].Status != "pending" {
		t.Fatalf("mismatched authoritative response changed order state: %#v", orders)
	}

	paymentAdaptersMu.Lock()
	paymentAdapters["sandbox"] = fakePaymentAdapter{
		callback: callback, statusLookupErr: errors.New("provider API unavailable"),
	}
	paymentAdaptersMu.Unlock()
	secondReq := httptest.NewRequest(http.MethodPost, "/payment/webhook/sandbox", nil)
	secondReq.TLS = &tls.ConnectionState{}
	second := httptest.NewRecorder()
	paymentWebhookHandler(second, secondReq)
	if second.Code != http.StatusServiceUnavailable {
		t.Fatalf("provider API failure status = %d, want 503", second.Code)
	}
}

type blockingPaymentAdapter struct {
	notification PaymentNotification
}

func (a blockingPaymentAdapter) VerifyCallback(context.Context, http.Header, []byte) (PaymentNotification, error) {
	return a.notification, nil
}

func (a blockingPaymentAdapter) FetchTransactionStatus(ctx context.Context, _ PaymentNotification) (PaymentNotification, error) {
	<-ctx.Done()
	return PaymentNotification{}, ctx.Err()
}

func TestPaymentWebhookBoundsProviderStatusLookup(t *testing.T) {
	setupPaymentOrderTest(t)
	oldTimeout := paymentProviderStatusTimeout
	paymentProviderStatusTimeout = 5 * time.Millisecond
	t.Cleanup(func() { paymentProviderStatusTimeout = oldTimeout })
	order, err := createPaymentOrder("sandbox", "plan-a", 100, "order-key-timeout-01", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	callback := PaymentNotification{
		Provider: "sandbox", EventID: "event-timeout-0001", OrderID: order.ID,
		TransactionID: "txn-timeout", AmountMinor: 100, Currency: "BDT", Status: "verified",
	}
	if err := registerPaymentAdapter("sandbox", blockingPaymentAdapter{notification: callback}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/payment/webhook/sandbox", nil)
	req.TLS = &tls.ConnectionState{}
	rec := httptest.NewRecorder()
	paymentWebhookHandler(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("timeout status = %d, want 503", rec.Code)
	}
	orders, err := loadPaymentOrdersForTest()
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 1 || orders[0].Status != "pending" {
		t.Fatalf("timeout changed order state: %#v", orders)
	}
}

func TestPaymentWebhookRequiresProviderLookupDeadline(t *testing.T) {
	setupPaymentOrderTest(t)
	isolateVoucherDatabase(t)
	order, err := createPaymentOrderWithVoucherSpec("sandbox", "plan-a", 100, "order-key-deadline01", PaymentVoucherSpec{DurationMinutes: 30}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	callback := PaymentNotification{
		Provider: "sandbox", EventID: "event-deadline-0001", OrderID: order.ID,
		TransactionID: "txn-deadline", AmountMinor: 100, Currency: "BDT", Status: "pending",
	}
	authoritative := callback
	authoritative.Status = "verified"
	if err := registerPaymentAdapter("sandbox", fakePaymentAdapter{
		callback: callback, authoritative: authoritative, requireDeadline: true,
	}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/payment/webhook/sandbox", nil)
	req.TLS = &tls.ConnectionState{}
	rec := httptest.NewRecorder()
	paymentWebhookHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("deadline-aware lookup: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPaymentWebhookLeavesOrderPendingUntilProviderConfirms(t *testing.T) {
	setupPaymentOrderTest(t)
	order, err := createPaymentOrder("sandbox", "plan-a", 100, "order-key-00000001", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	callback := PaymentNotification{
		Provider: "sandbox", EventID: "event-pending-0001",
		OrderID: order.ID, TransactionID: "txn-pending",
		AmountMinor: 100, Currency: "BDT", Status: "verified",
	}
	authoritative := callback
	authoritative.Status = "pending"
	if err := registerPaymentAdapter("sandbox", fakePaymentAdapter{
		callback: callback, authoritative: authoritative,
	}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/payment/webhook/sandbox", nil)
	req.TLS = &tls.ConnectionState{}
	rec := httptest.NewRecorder()
	paymentWebhookHandler(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("pending authoritative status = %d, want 202", rec.Code)
	}
	orders, err := loadPaymentOrdersForTest()
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 1 || orders[0].Status != "pending" {
		t.Fatalf("pending provider response changed order state: %#v", orders)
	}

	// A valid callback signature and provider API response are not enough if
	// the referenced order does not exist in the local order database.
	unknown := callback
	unknown.OrderID = strings.Repeat("f", 32)
	unknownAuthoritative := unknown
	unknownAuthoritative.Status = "pending"
	paymentAdaptersMu.Lock()
	paymentAdapters["sandbox"] = fakePaymentAdapter{
		callback: unknown, authoritative: unknownAuthoritative,
	}
	paymentAdaptersMu.Unlock()
	unknownReq := httptest.NewRequest(http.MethodPost, "/payment/webhook/sandbox", nil)
	unknownReq.TLS = &tls.ConnectionState{}
	unknownRec := httptest.NewRecorder()
	paymentWebhookHandler(unknownRec, unknownReq)
	if unknownRec.Code != http.StatusConflict {
		t.Fatalf("unknown pending order status = %d, want 409", unknownRec.Code)
	}
}

func TestPaymentWebhookFailsClosedWithoutConfiguredProvider(t *testing.T) {
	setupPaymentOrderTest(t)
	httpRequest := httptest.NewRequest(http.MethodPost, "/payment/webhook/sandbox", nil)
	httpRec := httptest.NewRecorder()
	paymentWebhookHandler(httpRec, httpRequest)
	if httpRec.Code != http.StatusForbidden {
		t.Fatalf("plaintext callback status = %d, want 403", httpRec.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/payment/webhook/sandbox", nil)
	req.TLS = &tls.ConnectionState{}
	rec := httptest.NewRecorder()
	paymentWebhookHandler(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured provider status = %d, want 503", rec.Code)
	}
	get := httptest.NewRequest(http.MethodGet, "/payment/webhook/sandbox", nil)
	get.TLS = &tls.ConnectionState{}
	getRec := httptest.NewRecorder()
	paymentWebhookHandler(getRec, get)
	if getRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET webhook status = %d, want 405", getRec.Code)
	}
}

func TestPaymentWebhookUsesAdapterVerificationBeforeUpdatingOrder(t *testing.T) {
	setupPaymentOrderTest(t)
	isolateVoucherDatabase(t)
	now := time.Now().UTC()
	order, err := createPaymentOrderWithVoucherSpec("sandbox", "plan-a", 100, "order-key-00000001", PaymentVoucherSpec{DurationMinutes: 30}, now)
	if err != nil {
		t.Fatal(err)
	}
	callback := PaymentNotification{
		Provider: "sandbox", EventID: "event-verified-0001",
		OrderID: order.ID, TransactionID: "txn-2001",
		AmountMinor: 100, Currency: "BDT", Status: "pending",
	}
	authoritative := callback
	authoritative.Status = "verified"
	adapter := fakePaymentAdapter{callback: callback, authoritative: authoritative}
	if err := registerPaymentAdapter("sandbox", adapter); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/payment/webhook/sandbox", nil)
	req.TLS = &tls.ConnectionState{}
	rec := httptest.NewRecorder()
	paymentWebhookHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("verified webhook status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestPaymentOrderFullRefundLedgerRequiresVerifiedOrderAndExactAmount(t *testing.T) {
	setupPaymentOrderTest(t)
	now := time.Now().UTC()
	order, err := createPaymentOrderWithVoucherSpec("sslcommerz", "wifi-1h", 5000, "refund-ledger-key-0001", PaymentVoucherSpec{DurationMinutes: 60}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := updatePaymentOrderRefundStatus(order.ID, "processing", order.AmountMinor); err == nil {
		t.Fatal("pending payment order accepted refund processing state")
	}
	verified := PaymentNotification{Provider: "sslcommerz", EventID: "payment-event-verified-01", OrderID: order.ID, TransactionID: "ssl-txn-verified-01", AmountMinor: order.AmountMinor, Currency: "BDT", Status: "verified"}
	if _, err := applyPaymentNotification(verified, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := updatePaymentOrderRefundStatus(order.ID, "processing", order.AmountMinor-1); err == nil {
		t.Fatal("partial refund amount accepted in local ledger")
	}
	processing, err := updatePaymentOrderRefundStatus(order.ID, "processing", order.AmountMinor)
	if err != nil {
		t.Fatal(err)
	}
	if processing.Status != "verified" || processing.RefundStatus != "processing" || processing.RefundAmountMinor != order.AmountMinor {
		t.Fatalf("processing refund changed payment state or amount: %#v", processing)
	}
	if _, err := updatePaymentOrderRefundStatus(order.ID, "refunded", order.AmountMinor); err == nil {
		t.Fatal("refund marked complete before provider refund status was applied")
	}
}

func TestPaymentOrderRefundLedgerCompletesOnlyAfterRefundedPaymentState(t *testing.T) {
	setupPaymentOrderTest(t)
	now := time.Now().UTC()
	order, err := createPaymentOrderWithVoucherSpec("sslcommerz", "wifi-1h", 5000, "refund-ledger-key-0002", PaymentVoucherSpec{DurationMinutes: 60}, now)
	if err != nil {
		t.Fatal(err)
	}
	verified := PaymentNotification{Provider: "sslcommerz", EventID: "payment-event-verified-02", OrderID: order.ID, TransactionID: "ssl-txn-verified-02", AmountMinor: order.AmountMinor, Currency: "BDT", Status: "verified"}
	if _, err := applyPaymentNotification(verified, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := updatePaymentOrderRefundStatus(order.ID, "processing", order.AmountMinor); err != nil {
		t.Fatal(err)
	}
	refunded := PaymentNotification{Provider: "sslcommerz", EventID: "payment-event-refunded-02", OrderID: order.ID, TransactionID: verified.TransactionID, AmountMinor: order.AmountMinor, Currency: "BDT", Status: "refunded"}
	updated, err := applyPaymentNotification(refunded, now.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	completed, err := updatePaymentOrderRefundStatus(order.ID, "refunded", order.AmountMinor)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "refunded" || completed.Status != "refunded" || completed.RefundStatus != "refunded" {
		t.Fatalf("refund completion was not persisted: updated=%#v completed=%#v", updated, completed)
	}
	if _, err := updatePaymentOrderRefundStatus(order.ID, "processing", order.AmountMinor); err == nil {
		t.Fatal("completed refund state was downgraded")
	}
}
