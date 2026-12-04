package main

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

type fakePaymentAdapter struct {
	notification PaymentNotification
	err          error
}

func (f fakePaymentAdapter) VerifyCallback(context.Context, http.Header, []byte) (PaymentNotification, error) {
	return f.notification, f.err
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
	adapter := fakePaymentAdapter{notification: PaymentNotification{
		Provider: "sandbox", EventID: "event-verified-0001",
		OrderID: order.ID, TransactionID: "txn-2001",
		AmountMinor: 100, Currency: "BDT", Status: "verified",
	}}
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
