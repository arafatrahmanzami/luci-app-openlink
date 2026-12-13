package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const shurjoTestTransactionID = "OL0123456789ABCDEF0123456789"
const shurjoTestProviderOrderID = "SP_ORDER_123456"
const shurjoTestToken = "shurjo-test-bearer-token"

func newShurjoTestAdapter(server *httptest.Server) *ShurjoPay {
	return &ShurjoPay{
		username: "merchant-user",
		password: "merchant-password",
		prefix:   "TEST",
		baseURL:  server.URL,
		client:   server.Client(),
	}
}

func validShurjoTestOrder() Order {
	return Order{
		ID:            strings.Repeat("a", 32),
		SiteID:        "site-a",
		Provider:      "shurjopay",
		Plan:          "wifi-30m",
		AmountMinor:   5000,
		Currency:      "BDT",
		TransactionID: shurjoTestTransactionID,
		VoucherSpec:   VoucherSpec{DurationMinutes: 30, MaxDevices: 1},
		Status:        "pending",
	}
}

func validShurjoTestCustomer() Customer {
	return Customer{
		Name:     "OpenLink Test",
		Email:    "guest@example.invalid",
		Phone:    "01712345678",
		Address:  "Test Road 12",
		City:     "Dhaka",
		Postcode: "1207",
	}
}

func writeShurjoJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func TestShurjoPayCreateSessionAndServerVerification(t *testing.T) {
	var tokenCalls, checkoutCalls, verificationCalls int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method %s for %s", r.Method, r.URL.Path)
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		switch r.URL.Path {
		case "/get_token":
			tokenCalls++
			if got := r.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
				t.Errorf("token content type = %q", got)
			}
			var request map[string]string
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode token request: %v", err)
				http.Error(w, "bad JSON", http.StatusBadRequest)
				return
			}
			if request["username"] != "merchant-user" || request["password"] != "merchant-password" {
				t.Errorf("unexpected token credentials payload: %#v", request)
			}
			writeShurjoJSON(w, map[string]any{
				"token": shurjoTestToken, "store_id": 123, "token_type": "Bearer", "sp_code": 1000,
			})
		case "/secret-pay":
			checkoutCalls++
			if got := r.Header.Get("Authorization"); got != "Bearer "+shurjoTestToken {
				t.Errorf("checkout authorization = %q", got)
			}
			if err := r.ParseMultipartForm(64 * 1024); err != nil {
				t.Errorf("parse checkout multipart: %v", err)
				http.Error(w, "bad multipart", http.StatusBadRequest)
				return
			}
			checks := map[string]string{
				"prefix": "TEST",
				"token": shurjoTestToken,
				"store_id": "123",
				"amount": "50.00",
				"order_id": shurjoTestTransactionID,
				"currency": "BDT",
				"customer_name": "OpenLink Test",
				"customer_email": "guest@example.invalid",
				"customer_phone": "01712345678",
				"customer_address": "Test Road 12",
				"customer_city": "Dhaka",
				"customer_post_code": "1207",
				"discount_amount": "0",
				"disc_percent": "0",
			}
			for key, expected := range checks {
				if got := r.FormValue(key); got != expected {
					t.Errorf("%s = %q, want %q", key, got, expected)
				}
			}
			returnURL := "https://broker.example.test/return/" + strings.Repeat("b", 43)
			if r.FormValue("return_url") != returnURL || r.FormValue("cancel_url") != returnURL {
				t.Errorf("return/cancel URLs are not bound to the opaque OpenLink token")
			}
			writeShurjoJSON(w, shurjoInitiateResponse{
				CheckoutURL: "https://sandbox.securepay.shurjopayment.com/payment/opaque",
				Amount: json.RawMessage(`"50.00"`),
				Currency: "BDT",
				SPOrderID: shurjoTestProviderOrderID,
				CustomerOrderID: shurjoTestTransactionID,
				TransactionState: "initiated",
			})
		case "/verification":
			verificationCalls++
			if got := r.Header.Get("Authorization"); got != "Bearer "+shurjoTestToken {
				t.Errorf("verification authorization = %q", got)
			}
			var request map[string]string
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode verification request: %v", err)
				http.Error(w, "bad JSON", http.StatusBadRequest)
				return
			}
			if request["order_id"] != shurjoTestProviderOrderID {
				t.Errorf("verification order_id = %q", request["order_id"])
			}
			writeShurjoJSON(w, []shurjoVerificationResponse{{
				OrderID: shurjoTestProviderOrderID,
				Currency: "BDT",
				Amount: json.RawMessage(`"50.00"`),
				PayableAmount: json.RawMessage(`"50.00"`),
				ReceivedAmount: json.RawMessage(`"50.00"`),
				BankTransactionID: "BANK_TRX_998877",
				CustomerOrderID: shurjoTestTransactionID,
				SPCode: json.RawMessage(`1000`),
				TransactionStatus: "Success",
				Method: "bKash",
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := newShurjoTestAdapter(server)
	order := validShurjoTestOrder()
	token := strings.Repeat("b", 43)
	ctx := withProviderURLs(context.Background(), "https://broker.example.test")

	session, err := adapter.CreateSession(ctx, order, validShurjoTestCustomer(), token)
	if err != nil {
		t.Fatal(err)
	}
	if session.SessionKey != shurjoTestProviderOrderID ||
		session.GatewayURL != "https://sandbox.securepay.shurjopayment.com/payment/opaque" {
		t.Fatalf("unexpected hosted session: %#v", session)
	}

	order.SessionKey = session.SessionKey
	validation, found, err := adapter.QueryOrder(ctx, order)
	if err != nil {
		t.Fatal(err)
	}
	if !found || validation.Provider != "shurjopay" || validation.Status != "VALIDATED" ||
		validation.TranID != order.TransactionID || validation.AmountMinor != order.AmountMinor ||
		validation.Currency != "BDT" || validation.BankTransactionID != "BANK_TRX_998877" ||
		validation.PaymentChannel != "bKash" {
		t.Fatalf("unexpected provider-verified result: found=%v validation=%#v", found, validation)
	}
	if tokenCalls != 2 || checkoutCalls != 1 || verificationCalls != 1 {
		t.Fatalf("provider call counts token=%d checkout=%d verification=%d", tokenCalls, checkoutCalls, verificationCalls)
	}
}

func TestShurjoPayVerificationRequiresFullPayableAndReceivedAmounts(t *testing.T) {
	tests := map[string]shurjoVerificationResponse{
		"discounted payable": {
			OrderID: shurjoTestProviderOrderID, Currency: "BDT",
			Amount: json.RawMessage(`"50.00"`),
			PayableAmount: json.RawMessage(`"49.00"`),
			ReceivedAmount: json.RawMessage(`"49.00"`),
			BankTransactionID: "BANK_TRX_998877",
			CustomerOrderID: shurjoTestTransactionID,
			SPCode: json.RawMessage(`1000`), TransactionStatus: "Success",
		},
		"partial received amount": {
			OrderID: shurjoTestProviderOrderID, Currency: "BDT",
			Amount: json.RawMessage(`"50.00"`),
			PayableAmount: json.RawMessage(`"50.00"`),
			ReceivedAmount: json.RawMessage(`"49.99"`),
			BankTransactionID: "BANK_TRX_998877",
			CustomerOrderID: shurjoTestTransactionID,
			SPCode: json.RawMessage(`1000`), TransactionStatus: "Success",
		},
		"wrong currency": {
			OrderID: shurjoTestProviderOrderID, Currency: "USD",
			Amount: json.RawMessage(`"50.00"`),
			PayableAmount: json.RawMessage(`"50.00"`),
			ReceivedAmount: json.RawMessage(`"50.00"`),
			BankTransactionID: "BANK_TRX_998877",
			CustomerOrderID: shurjoTestTransactionID,
			SPCode: json.RawMessage(`1000`), TransactionStatus: "Success",
		},
		"wrong provider order": {
			OrderID: "SP_ORDER_DIFFERENT", Currency: "BDT",
			Amount: json.RawMessage(`"50.00"`),
			PayableAmount: json.RawMessage(`"50.00"`),
			ReceivedAmount: json.RawMessage(`"50.00"`),
			BankTransactionID: "BANK_TRX_998877",
			CustomerOrderID: shurjoTestTransactionID,
			SPCode: json.RawMessage(`1000`), TransactionStatus: "Success",
		},
	}

	for name, result := range tests {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/get_token":
					writeShurjoJSON(w, map[string]any{
						"token": shurjoTestToken, "store_id": 123, "token_type": "Bearer", "sp_code": 1000,
					})
				case "/verification":
					writeShurjoJSON(w, []shurjoVerificationResponse{result})
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			adapter := newShurjoTestAdapter(server)
			if _, err := adapter.ValidateTransaction(context.Background(), shurjoTestProviderOrderID); err == nil {
				t.Fatal("invalid or underpaid shurjoPay result was accepted")
			}
		})
	}
}

func TestShurjoPayTokenRejectsInvalidMerchantResponse(t *testing.T) {
	for name, response := range map[string]map[string]any{
		"provider rejected credentials": {"token": "", "store_id": 123, "token_type": "Bearer", "sp_code": 401},
		"missing store ID": {"token": shurjoTestToken, "token_type": "Bearer", "sp_code": 1000},
		"unsupported token type": {"token": shurjoTestToken, "store_id": 123, "token_type": "Basic", "sp_code": 1000},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeShurjoJSON(w, response)
			}))
			defer server.Close()
			adapter := newShurjoTestAdapter(server)
			if err := adapter.TestCredentials(context.Background()); err == nil {
				t.Fatal("invalid shurjoPay credential response was accepted")
			}
		})
	}
}

func TestShurjoPayCustomerAndRefundBoundaries(t *testing.T) {
	customer := validShurjoTestCustomer()
	if err := validateShurjoPayCustomer(customer); err != nil {
		t.Fatalf("valid shurjoPay customer rejected: %v", err)
	}
	customer.City = ""
	if err := validateShurjoPayCustomer(customer); err == nil {
		t.Fatal("missing required customer city was accepted")
	}
	adapter := &ShurjoPay{}
	if _, err := adapter.StartRefund(context.Background(), validShurjoTestOrder(), "REFUND_1", 5000, "refund"); err == nil {
		t.Fatal("undocumented shurjoPay refund initiation was exposed")
	}
	if _, err := adapter.QueryRefund(context.Background(), "REFUND_1"); err == nil {
		t.Fatal("undocumented shurjoPay refund status API was exposed")
	}
}
