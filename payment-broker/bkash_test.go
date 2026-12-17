package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newBKashTestClient(t *testing.T, handler http.Handler) (*BKash, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	client := &BKash{
		baseURL: server.URL,
		username: "test-user",
		password: "test-password",
		appKey: "test-app-key",
		appSecret: "test-app-secret",
		client: server.Client(),
	}
	return client, server
}

func writeBKashJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func TestBKashCreateSessionUsesHostedCheckoutAndPrivateToken(t *testing.T) {
	const invoice = "openlink-invoice-0001"
	var tokenGranted bool
	client, server := newBKashTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token/grant":
			if r.Method != http.MethodPost || r.Header.Get("username") != "test-user" || r.Header.Get("password") != "test-password" {
				t.Fatalf("unexpected bKash token request: method=%s headers=%v", r.Method, r.Header)
			}
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["app_key"] != "test-app-key" || body["app_secret"] != "test-app-secret" {
				t.Fatalf("invalid bKash token body: %#v err=%v", body, err)
			}
			tokenGranted = true
			writeBKashJSON(w, map[string]any{"id_token":"test-id-token","refresh_token":"test-refresh","expires_in":3600})
		case "/create":
			if !tokenGranted || r.Method != http.MethodPost || r.Header.Get("authorization") != "test-id-token" || r.Header.Get("x-app-key") != "test-app-key" {
				t.Fatalf("missing bKash authenticated headers: %v", r.Header)
			}
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["mode"] != "0011" || body["merchantInvoiceNumber"] != invoice || body["currency"] != "BDT" ||
				body["amount"] != "50.00" || body["callbackURL"] != "https://pay.example.test/return/opaque-return-token" {
				t.Fatalf("unexpected bKash hosted checkout request: %#v", body)
			}
			writeBKashJSON(w, map[string]string{
				"statusCode":"0000", "statusMessage":"Successful", "paymentID":"payment-123",
				"bkashURL":"https://sandbox.bka.sh/checkout/payment-123", "merchantInvoiceNumber":invoice,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	order := Order{ID:"0123456789abcdef0123456789abcdef", Provider:"bkash", TransactionID:invoice, AmountMinor:5000, Currency:"BDT"}
	ctx := withProviderURLs(context.Background(), "https://pay.example.test")
	session, err := client.CreateSession(ctx, order, Customer{}, "opaque-return-token")
	if err != nil {
		t.Fatal(err)
	}
	if session.SessionKey != "payment-123" || session.GatewayURL != "https://sandbox.bka.sh/checkout/payment-123" {
		t.Fatalf("unexpected bKash session: %#v", session)
	}
}

func TestBKashReturnExecutesAndQueriesBeforeVerification(t *testing.T) {
	const invoice = "openlink-invoice-0002"
	var executeCalled, queryCalled bool
	client, server := newBKashTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token/grant":
			writeBKashJSON(w, map[string]any{"id_token":"test-id-token","refresh_token":"test-refresh","expires_in":3600})
		case "/execute":
			executeCalled = true
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["paymentID"] != "payment-456" {
				t.Fatalf("invalid bKash execute request: %#v err=%v", body, err)
			}
			writeBKashJSON(w, map[string]string{"statusCode":"0000","statusMessage":"Successful"})
		case "/payment/status":
			queryCalled = true
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["paymentID"] != "payment-456" {
				t.Fatalf("invalid bKash status query: %#v err=%v", body, err)
			}
			writeBKashJSON(w, map[string]string{
				"statusCode":"0000", "statusMessage":"Successful", "paymentID":"payment-456",
				"merchantInvoiceNumber":invoice, "amount":"50.00", "currency":"BDT",
				"transactionStatus":"Completed", "trxID":"BKTRX456",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	order := Order{
		ID:"0123456789abcdef0123456789abcdef", Provider:"bkash", TransactionID:invoice,
		SessionKey:"payment-456", AmountMinor:5000, Currency:"BDT", Status:"awaiting_payment",
	}
	validation, found, err := client.VerifyReturn(context.Background(), order)
	if err != nil {
		t.Fatal(err)
	}
	if !found || !executeCalled || !queryCalled {
		t.Fatalf("bKash return was not executed and queried: found=%v execute=%v query=%v", found, executeCalled, queryCalled)
	}
	if validation.Provider != "bkash" || validation.TranID != invoice || validation.ValID != "payment-456" ||
		validation.BankTransactionID != "BKTRX456" || validation.AmountMinor != 5000 ||
		validation.Currency != "BDT" || validation.Status != "VALID" {
		t.Fatalf("unexpected bKash validation: %#v", validation)
	}
}

func TestBKashValidationBindsInvoiceAndPreservesAmountForBrokerComparison(t *testing.T) {
	base := bkashAPIResponse{
		PaymentID:"payment-789", MerchantInvoiceNumber:"some-other-order", Amount:"50.00",
		Currency:"BDT", TransactionStatus:"Completed", TrxID:"BKTRX789",
	}
	if _, err := mapBKashValidation(base, "payment-789", "expected-order"); err == nil {
		t.Fatal("mismatched bKash merchant invoice was accepted")
	}
	base.MerchantInvoiceNumber = "expected-order"
	validation, err := mapBKashValidation(base, "payment-789", "expected-order")
	if err != nil || validation.AmountMinor != 5000 {
		t.Fatalf("valid bKash amount could not be parsed: %#v %v", validation, err)
	}
	base.Amount = "49.99"
	validation, err = mapBKashValidation(base, "payment-789", "expected-order")
	if err != nil || validation.AmountMinor != 4999 {
		t.Fatalf("changed amount was not preserved for broker-side comparison: %#v %v", validation, err)
	}
}

func TestBKashFullRefundAndRefundStatusUseOriginalReferences(t *testing.T) {
	const paymentID = "payment-999"
	const bankID = "BKTRX999"
	const refundID = "BKRF999"
	requests := 0
	client, server := newBKashTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token/grant":
			writeBKashJSON(w, map[string]any{"id_token":"test-id-token","refresh_token":"test-refresh","expires_in":3600})
		case "/payment/refund":
			requests++
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["paymentID"] != paymentID || body["trxID"] != bankID {
				t.Fatalf("bKash refund did not use original payment references: %#v", body)
			}
			if requests == 1 && (body["amount"] != "50.00" || body["sku"] == "" || body["reason"] == "") {
				t.Fatalf("invalid bKash full refund request: %#v", body)
			}
			writeBKashJSON(w, map[string]string{
				"statusCode":"0000", "statusMessage":"Successful", "paymentID":paymentID,
				"currency":"BDT", "amount":"50.00", "transactionStatus":"Completed",
				"originalTrxID":bankID, "refundTrxID":refundID,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	order := Order{
		ID:"0123456789abcdef0123456789abcdef", Provider:"bkash", TransactionID:"openlink-invoice-999",
		SessionKey:paymentID, BankTransactionID:bankID, AmountMinor:5000, Currency:"BDT", Status:"verified",
	}
	start, err := client.StartRefund(context.Background(), order, "openlink-refund-id", 5000, "customer request")
	if err != nil {
		t.Fatal(err)
	}
	if start.Status != "success" || start.RefundRefID != refundID || start.BankTransactionID != bankID {
		t.Fatalf("unexpected bKash refund result: %#v", start)
	}
	order.RefundRefID = refundID
	status, err := client.QueryRefundForOrder(context.Background(), order)
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != "refunded" || status.RefundRefID != refundID || status.TransactionID != order.TransactionID {
		t.Fatalf("unexpected bKash refund status: %#v", status)
	}
}
