package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func newPayStationTestAdapter(t *testing.T, server *httptest.Server) *PayStation {
	t.Helper()
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &PayStation{
		merchantID: "merchant-test-123",
		password:   "merchant-password",
		baseURL:    server.URL,
		host:       parsed.Hostname(),
		client:     server.Client(),
	}
}

func validPayStationTestOrder() Order {
	return Order{
		ID:            strings.Repeat("a", 32),
		SiteID:        "site-a",
		Provider:      "paystation",
		Plan:          "wifi-30m",
		AmountMinor:   5000,
		Currency:      "BDT",
		TransactionID: "OL0123456789ABCDEF0123456789",
		VoucherSpec:   VoucherSpec{DurationMinutes: 30, MaxDevices: 1},
		Status:        "pending",
	}
}

func validPayStationTestCustomer() Customer {
	return Customer{
		Name:    "OpenLink Test",
		Email:   "guest@example.invalid",
		Phone:   "01712345678",
		Address: "Test Road",
	}
}

func TestPayStationCheckoutURLAllowlistRequiresHTTPSAndOfficialHost(t *testing.T) {
	validSandbox := "https://sandbox.paystation.com.bd/checkout/session"
	validLive := "https://api.paystation.com.bd/checkout/session"
	if !validProviderGatewayURL(validSandbox, "paystation") || !validProviderGatewayURL(validLive, "paystation") {
		t.Fatal("official PayStation checkout hosts were rejected")
	}
	for _, candidate := range []string{
		"http://api.paystation.com.bd/checkout/session",
		"https://evil.example/checkout/session",
		"https://api.paystation.com.bd:8443/checkout/session",
		"https://user@api.paystation.com.bd/checkout/session",
	} {
		if validProviderGatewayURL(candidate, "paystation") {
			t.Fatalf("unsafe PayStation checkout URL accepted: %s", candidate)
		}
	}
}

func TestPayStationCreateSessionUsesHostedCheckoutAndBindsAmount(t *testing.T) {
	var sawRequest bool
	var checkoutURL string
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/initiate-payment" {
			t.Errorf("unexpected PayStation request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if got := r.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/x-www-form-urlencoded") {
			t.Errorf("content type = %q", got)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		checks := map[string]string{
			"merchantId":    "merchant-test-123",
			"password":      "merchant-password",
			"invoice_number": "OL0123456789ABCDEF0123456789",
			"currency":      "BDT",
			"payment_amount": "50",
			"pay_with_charge": "0",
			"reference": "OL0123456789ABCDEF0123456789",
			"cust_name": "OpenLink Test",
			"cust_phone": "01712345678",
			"cust_email": "guest@example.invalid",
			"callback_url": "https://broker.example.test/return/" + strings.Repeat("b", 43),
		}
		for key, want := range checks {
			if got := r.Form.Get(key); got != want {
				t.Errorf("%s = %q, want %q", key, got, want)
			}
		}
		if r.Form.Get("checkout_items") == "" {
			t.Error("checkout_items was not supplied")
		}
		sawRequest = true
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(payStationInitiateResponse{
			StatusCode: "200",
			Status: "success",
			PaymentAmount: "50",
			InvoiceNumber: "PSINV123456",
			PaymentURL: checkoutURL,
		})
	}))
	defer server.Close()

	adapter := newPayStationTestAdapter(t, server)
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	checkoutURL = "https://" + parsed.Hostname() + "/checkout/opaque"
	order := validPayStationTestOrder()
	token := strings.Repeat("b", 43)
	ctx := withProviderURLs(context.Background(), "https://broker.example.test")
	session, err := adapter.CreateSession(ctx, order, validPayStationTestCustomer(), token)
	if err != nil {
		t.Fatal(err)
	}
	if !sawRequest {
		t.Fatal("PayStation initiation request was not sent")
	}
	if session.SessionKey != "PSINV123456" || session.GatewayURL != checkoutURL {
		t.Fatalf("unexpected hosted session: %#v", session)
	}
}

func TestPayStationCreateSessionRejectsUnsafeInitiationResponses(t *testing.T) {
	tests := map[string]payStationInitiateResponse{
		"amount mismatch": {
			StatusCode: "200", Status: "success", PaymentAmount: "49",
			InvoiceNumber: "PSINV123456", PaymentURL: "https://sandbox.paystation.com.bd/checkout/x",
		},
		"foreign checkout host": {
			StatusCode: "200", Status: "success", PaymentAmount: "50",
			InvoiceNumber: "PSINV123456", PaymentURL: "https://evil.example/checkout/x",
		},
		"failed initiation": {
			StatusCode: "1008", Status: "failed",
		},
	}
	for name, response := range tests {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer server.Close()
			adapter := newPayStationTestAdapter(t, server)
			adapter.host = "sandbox.paystation.com.bd"
			_, err := adapter.CreateSession(
				withProviderURLs(context.Background(), "https://broker.example.test"),
				validPayStationTestOrder(),
				validPayStationTestCustomer(),
				strings.Repeat("b", 43),
			)
			if err == nil {
				t.Fatal("unsafe PayStation initiation response was accepted")
			}
		})
	}
}

func TestPayStationQueryOrderUsesMerchantStatusAPIAndBindsOrder(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/transaction-status" {
			t.Errorf("unexpected PayStation status request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if got := r.Header.Get("merchantId"); got != "merchant-test-123" {
			t.Errorf("merchantId header = %q", got)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse status form: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if got := r.Form.Get("invoice_number"); got != "PSINV123456" {
			t.Errorf("invoice_number = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status_code":"200","status":"success",
			"data":{
				"invoice_number":"PSINV123456","trx_status":"Success",
				"trx_id":"PS-TRX-987654","payment_amount":"50.00","currency":"BDT",
				"payment_method":"Nagad","reference":"OL0123456789ABCDEF0123456789"
			}
		}`))
	}))
	defer server.Close()

	adapter := newPayStationTestAdapter(t, server)
	order := validPayStationTestOrder()
	order.SessionKey = "PSINV123456"
	validation, found, err := adapter.QueryOrder(context.Background(), order)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("verified PayStation transaction was not found")
	}
	if validation.Provider != "paystation" || validation.Status != "VALIDATED" ||
		validation.ValID != "PSINV123456" || validation.TranID != order.TransactionID ||
		validation.BankTransactionID != "PS-TRX-987654" ||
		validation.PaymentChannel != "Nagad" ||
		validation.AmountMinor != order.AmountMinor || validation.Currency != "BDT" {
		t.Fatalf("PayStation validation was not bound to the order: %#v", validation)
	}
}

func TestPayStationQueryKeepsPendingAndFailedStatesUnpaid(t *testing.T) {
	for name, state := range map[string]string{
		"processing": "processing",
		"failed":     "Failed",
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(payStationStatusResponse{
					StatusCode: "200", Status: "success",
					Data: &payStationStatusData{
						InvoiceNumber: "PSINV123456",
						TransactionStatus: state,
						PaymentAmount: json.RawMessage(`"50"`),
						Reference: "OL0123456789ABCDEF0123456789",
					},
				})
			}))
			defer server.Close()
			adapter := newPayStationTestAdapter(t, server)
			validation, found, err := adapter.QueryTransaction(context.Background(), "PSINV123456")
			if err != nil || !found {
				t.Fatalf("query status: found=%v err=%v", found, err)
			}
			want := "PENDING"
			if strings.EqualFold(state, "failed") {
				want = "FAILED"
			}
			if validation.Status != want {
				t.Fatalf("status=%q want=%q", validation.Status, want)
			}
		})
	}
}

func TestPayStationRejectsMismatchedOrderAndUnsupportedChannels(t *testing.T) {
	tests := map[string]payStationStatusData{
		"wrong reference": {
			InvoiceNumber: "PSINV123456", TransactionID: "PS-TRX-987654",
			TransactionStatus: "success", PaymentAmount: json.RawMessage(`"50"`),
			PaymentMethod: "Nagad", Reference: "different-order",
		},
		"wrong amount": {
			InvoiceNumber: "PSINV123456", TransactionID: "PS-TRX-987654",
			TransactionStatus: "success", PaymentAmount: json.RawMessage(`"49"`),
			PaymentMethod: "Nagad", Reference: "OL0123456789ABCDEF0123456789",
		},
		"unknown channel": {
			InvoiceNumber: "PSINV123456", TransactionID: "PS-TRX-987654",
			TransactionStatus: "success", PaymentAmount: json.RawMessage(`"50"`),
			PaymentMethod: "Unknown Wallet", Reference: "OL0123456789ABCDEF0123456789",
		},
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(payStationStatusResponse{StatusCode: "200", Status: "success", Data: &data})
			}))
			defer server.Close()
			adapter := newPayStationTestAdapter(t, server)
			order := validPayStationTestOrder()
			order.SessionKey = "PSINV123456"
			if _, _, err := adapter.QueryOrder(context.Background(), order); err == nil {
				t.Fatal("mismatched or unsupported PayStation payment was accepted")
			}
		})
	}
}

func TestPayStationRefundStateRequiresManualReview(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status_code":"200","status":"success",
			"data":{
				"invoice_number":"PSINV123456","trx_status":"refund",
				"trx_id":"PS-TRX-987654","payment_amount":"50.00",
				"payment_method":"Nagad","reference":"OL0123456789ABCDEF0123456789"
			}
		}`))
	}))
	defer server.Close()
	adapter := newPayStationTestAdapter(t, server)
	if _, _, err := adapter.QueryTransaction(context.Background(), "PSINV123456"); err == nil {
		t.Fatal("generic PayStation refund state was accepted without a confirmed refund amount")
	}
	if _, err := adapter.StartRefund(context.Background(), Order{}, "", 0, ""); err == nil {
		t.Fatal("unsupported PayStation refund initiation was accepted")
	}
	if _, err := adapter.QueryRefund(context.Background(), "REF-123"); err == nil {
		t.Fatal("unsupported PayStation refund status query was accepted")
	}
}

func TestPayStationStatusProbeChecksReachabilityOnly(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("merchantId"); got != "merchant-test-123" {
			t.Errorf("merchantId header = %q", got)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse connectivity probe: %v", err)
		}
		if r.Form.Get("invoice_number") == "" {
			t.Error("connectivity probe omitted its random invoice reference")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status_code":"2001","status":"failed","message":"Transaction not found in system"}`))
	}))
	defer server.Close()
	adapter := newPayStationTestAdapter(t, server)
	if err := adapter.TestCredentials(context.Background()); err != nil {
		t.Fatalf("documented unknown-invoice response should prove endpoint reachability: %v", err)
	}
}

func TestPayStationIPNUsesStatusQueryAndNeverTrustsNotificationBody(t *testing.T) {
	for name, queryValidation := range map[string]ProviderValidation{
		"pending provider status": {
			Provider: "paystation", ValID: "PSINV123456",
			TranID: "OL0123456789ABCDEF0123456789",
			AmountMinor: 5000, Currency: "BDT", Status: "PENDING",
		},
		"verified provider status": {
			Provider: "paystation", ValID: "PSINV123456",
			TranID: "OL0123456789ABCDEF0123456789",
			BankTransactionID: "PS-TRX-987654", PaymentChannel: "Nagad",
			AmountMinor: 5000, Currency: "BDT", Status: "VALIDATED", RiskLevel: "0",
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, err := OpenStore(t.TempDir() + "/orders.json")
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			provider := &fakeProvider{queryValidation: queryValidation, queryFound: true}
			key := []byte(strings.Repeat("k", 32))
			srv, err := NewServer(Config{
				ListenAddr: "127.0.0.1:0",
				PublicURL: "https://pay.example.test",
				SiteKeys: map[string][]byte{"site-a": key},
				SiteReturnURLs: map[string]string{"site-a": "http://192.168.254.1:7891/payment/return"},
				Providers: map[string]PaymentGateway{"paystation": provider},
			}, store)
			if err != nil {
				t.Fatal(err)
			}
			req := CreateOrderRequest{
				OrderID: strings.Repeat("a", 32), Provider: "paystation",
				Plan: "wifi-30m", AmountMinor: 5000, Currency: "BDT",
				VoucherSpec: VoucherSpec{DurationMinutes: 30, MaxDevices: 1},
			}
			order, _, err := store.CreateOrder("site-a", req)
			if err != nil {
				t.Fatal(err)
			}
			// The broker generates the authoritative merchant transaction ID;
			// the provider status response must echo that exact stored reference.
			provider.queryValidation.TranID = order.TransactionID
			if _, err := store.BeginCheckout(order.ID); err != nil {
				t.Fatal(err)
			}
			if err := store.MarkAwaitingPayment(order.ID, "PSINV123456", "https://api.paystation.com.bd/checkout/opaque"); err != nil {
				t.Fatal(err)
			}

			// The unsigned callback body claims success and invents a transaction
			// ID. The handler must ignore those fields and use the provider query.
			body := []byte(`{"invoice_number":"PSINV123456","trx_status":"success","trx_id":"FORGED-TRANSACTION","payment_amount":"50"}`)
			recorder := httptest.NewRecorder()
			srv.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/ipn/paystation", strings.NewReader(string(body))))
			if recorder.Code != http.StatusOK {
				t.Fatalf("PayStation IPN status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			stored, err := store.GetOrder("site-a", order.ID)
			if err != nil {
				t.Fatal(err)
			}
			if queryValidation.Status == "PENDING" {
				if stored.Status != "awaiting_payment" || stored.BankTransactionID != "" {
					t.Fatalf("untrusted IPN body changed unpaid order: %#v", stored)
				}
			} else if stored.Status != "verified" || stored.BankTransactionID != "PS-TRX-987654" ||
				stored.PaymentChannel != "Nagad" {
				t.Fatalf("provider-verified order was not applied: %#v", stored)
			}
		})
	}
}
