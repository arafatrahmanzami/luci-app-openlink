package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const aamarPayTestTransactionID = "OL0123456789ABCDEF0123456789"

func newAamarPayTestAdapter(server *httptest.Server) *AamarPay {
	return &AamarPay{
		storeID: "test-store", signatureKey: "test-signature-key",
		mode: "sandbox", baseURL: server.URL, client: server.Client(),
	}
}

func validAamarPayTestCustomer() Customer {
	return Customer{
		Name: "OpenLink Test", Email: "guest@example.invalid",
		Phone: "+8801712345678", Address: "12 Test Road", City: "Dhaka",
	}
}

func validAamarPayTestOrder() Order {
	return Order{
		ID: strings.Repeat("a", 32), SiteID: "site-a", Provider: "aamarpay",
		Plan: "wifi-30m", AmountMinor: 5000, Currency: "BDT",
		TransactionID: aamarPayTestTransactionID, Status: "pending",
	}
}

func writeAamarPayJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func TestAamarPayHostedCheckoutAndServerVerifiedTransaction(t *testing.T) {
	var createCalls, queryCalls int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/jsonpost.php":
			createCalls++
			var request map[string]string
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode aamarPay checkout request: %v", err)
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			checks := map[string]string{
				"store_id": "test-store",
				"signature_key": "test-signature-key",
				"tran_id": aamarPayTestTransactionID,
				"amount": "50.00",
				"currency": "BDT",
				"cus_name": "OpenLink Test",
				"cus_email": "guest@example.invalid",
				"cus_phone": "+8801712345678",
				"success_url": "https://broker.example.test/return/"+strings.Repeat("b", 43),
				"fail_url": "https://broker.example.test/return/"+strings.Repeat("b", 43),
				"cancel_url": "https://broker.example.test/return/"+strings.Repeat("b", 43),
			}
			for key, expected := range checks {
				if request[key] != expected {
					t.Errorf("%s=%q, want %q", key, request[key], expected)
				}
			}
			writeAamarPayJSON(w, aamarPayCreateResponse{
				Result: "true",
				PaymentURL: "https://sandbox.aamarpay.com/paynow.php?track=TRACK_123456",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/trxcheck/request.php":
			queryCalls++
			if r.URL.Query().Get("request_id") != aamarPayTestTransactionID ||
				r.URL.Query().Get("store_id") != "test-store" ||
				r.URL.Query().Get("signature_key") != "test-signature-key" ||
				r.URL.Query().Get("type") != "json" {
				t.Errorf("unexpected aamarPay transaction query: %v", r.URL.Query())
			}
			writeAamarPayJSON(w, aamarPayTransaction{
				PGTxnID: "PGTXN_123456",
				MerchantTxnID: aamarPayTestTransactionID,
				StoreID: "test-store",
				AmountBDT: json.RawMessage(`"50.00"`),
				PayStatus: "Successful",
				StatusCode: "2",
				BankTxnID: "BANK_TXN_123",
				PaymentType: "bkash",
				Currency: "BDT",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := newAamarPayTestAdapter(server)
	order := validAamarPayTestOrder()
	token := strings.Repeat("b", 43)
	ctx := withProviderURLs(context.Background(), "https://broker.example.test")
	session, err := adapter.CreateSession(ctx, order, validAamarPayTestCustomer(), token)
	if err != nil {
		t.Fatal(err)
	}
	if session.SessionKey != order.TransactionID ||
		session.GatewayURL != "https://sandbox.aamarpay.com/paynow.php?track=TRACK_123456" {
		t.Fatalf("unexpected aamarPay checkout session: %#v", session)
	}
	order.SessionKey = session.SessionKey
	validation, found, err := adapter.QueryOrder(ctx, order)
	if err != nil {
		t.Fatal(err)
	}
	if !found || validation.Provider != "aamarpay" || validation.Status != "VALIDATED" ||
		validation.TranID != order.TransactionID || validation.ValID != "PGTXN_123456" ||
		validation.AmountMinor != order.AmountMinor || validation.Currency != "BDT" ||
		validation.BankTransactionID != "BANK_TXN_123" || validation.PaymentChannel != "bkash" {
		t.Fatalf("unexpected aamarPay verified transaction: found=%v validation=%#v", found, validation)
	}
	if createCalls != 1 || queryCalls != 1 {
		t.Fatalf("aamarPay calls: create=%d query=%d", createCalls, queryCalls)
	}
}

func TestAamarPayRejectsMismatchedReferenceAmountAndCurrency(t *testing.T) {
	tests := map[string]aamarPayTransaction{
		"wrong reference": {
			PGTxnID: "PGTXN_123456", MerchantTxnID: "OTHER_TRANSACTION",
			StoreID: "test-store", AmountBDT: json.RawMessage(`"50.00"`),
			PayStatus: "Successful", StatusCode: "2", BankTxnID: "BANK_TXN_123", Currency: "BDT",
		},
		"wrong amount": {
			PGTxnID: "PGTXN_123456", MerchantTxnID: aamarPayTestTransactionID,
			StoreID: "test-store", AmountBDT: json.RawMessage(`"49.99"`),
			PayStatus: "Successful", StatusCode: "2", BankTxnID: "BANK_TXN_123", Currency: "BDT",
		},
		"wrong currency": {
			PGTxnID: "PGTXN_123456", MerchantTxnID: aamarPayTestTransactionID,
			StoreID: "test-store", AmountBDT: json.RawMessage(`"50.00"`),
			PayStatus: "Successful", StatusCode: "2", BankTxnID: "BANK_TXN_123", Currency: "USD",
		},
	}
	for name, transaction := range tests {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeAamarPayJSON(w, transaction)
			}))
			defer server.Close()
			adapter := newAamarPayTestAdapter(server)
			order := validAamarPayTestOrder()
			if _, _, err := adapter.QueryOrder(context.Background(), order); err == nil {
				t.Fatal("mismatched aamarPay transaction was accepted")
			}
		})
	}
}

func TestAamarPayUnsuccessfulTransactionRemainsPending(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeAamarPayJSON(w, aamarPayTransaction{
			PGTxnID: "PGTXN_123456", MerchantTxnID: aamarPayTestTransactionID,
			StoreID: "test-store", AmountBDT: json.RawMessage(`"50.00"`),
			PayStatus: "Pending", StatusCode: "0", Currency: "BDT",
		})
	}))
	defer server.Close()
	adapter := newAamarPayTestAdapter(server)
	order := validAamarPayTestOrder()
	validation, found, err := adapter.QueryOrder(context.Background(), order)
	if err != nil {
		t.Fatal(err)
	}
	if !found || validation.Status != "PENDING" {
		t.Fatalf("non-success status was not held pending: found=%v validation=%#v", found, validation)
	}
}

func TestAamarPayCredentialProbeIsReadOnlyAndRefundsRemainManual(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/trxcheck/request.php" {
			t.Errorf("aamarPay credential check attempted an unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("request_id") != "OPENLINKCREDENTIALPROBE000000" {
			t.Errorf("unexpected read-only probe transaction ID %q", r.URL.Query().Get("request_id"))
		}
		writeAamarPayJSON(w, map[string]any{"status_code": "0", "pay_status": "Not Found"})
	}))
	defer server.Close()
	adapter := newAamarPayTestAdapter(server)
	if err := adapter.TestCredentials(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.StartRefund(context.Background(), validAamarPayTestOrder(), "REFUND_1", 5000, "test"); err == nil {
		t.Fatal("aamarPay refund initiation should remain manual")
	}
	if _, err := adapter.QueryRefund(context.Background(), "REFUND_1"); err == nil {
		t.Fatal("aamarPay refund status should not be claimed without a documented API")
	}
}


func TestAamarPayExpiredAndFailedTransactionsBecomeTerminal(t *testing.T) {
	for name, status := range map[string]struct {
		code string
		text string
	}{
		"expired": {code: "3", text: "Expired"},
		"failed":  {code: "7", text: "Failed"},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeAamarPayJSON(w, aamarPayTransaction{
					PGTxnID: "PGTXN_123456", MerchantTxnID: aamarPayTestTransactionID,
					StoreID: "test-store", AmountBDT: json.RawMessage(`"50.00"`),
					PayStatus: status.text, StatusCode: status.code,
					BankTxnID: "BANK_TXN_123", Currency: "BDT",
				})
			}))
			defer server.Close()
			adapter := newAamarPayTestAdapter(server)
			order := validAamarPayTestOrder()
			validation, found, err := adapter.QueryOrder(context.Background(), order)
			if err != nil {
				t.Fatal(err)
			}
			if !found || validation.Status != "FAILED" {
				t.Fatalf("aamarPay %s transaction was not terminal: found=%v validation=%#v", name, found, validation)
			}
		})
	}
}

func TestAamarPayRejectsContradictorySuccessStatus(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeAamarPayJSON(w, aamarPayTransaction{
			PGTxnID: "PGTXN_123456", MerchantTxnID: aamarPayTestTransactionID,
			StoreID: "test-store", AmountBDT: json.RawMessage(`"50.00"`),
			PayStatus: "Failed", StatusCode: "2", BankTxnID: "BANK_TXN_123", Currency: "BDT",
		})
	}))
	defer server.Close()
	adapter := newAamarPayTestAdapter(server)
	if _, _, err := adapter.QueryOrder(context.Background(), validAamarPayTestOrder()); err == nil {
		t.Fatal("contradictory aamarPay success status was accepted")
	}
}
