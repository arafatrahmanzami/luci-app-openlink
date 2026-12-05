package main

import (
	"context"
	"crypto/tls"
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
	order, err := createPaymentOrder("sandbox", "plan-a", 100, "order-key-deadline01", time.Now())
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
	now := time.Now().UTC()
	order, err := createPaymentOrder("sandbox", "plan-a", 100, "order-key-00000001", now)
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
