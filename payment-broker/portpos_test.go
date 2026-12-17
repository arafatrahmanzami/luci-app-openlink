package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const portPosTestInvoiceID = "INV_OPENLINK_123456"
const portPosTestTransactionID = "OL0123456789ABCDEF0123456789"

func newPortPosTestAdapter(server *httptest.Server) *PortPos {
	return &PortPos{
		appKey: "test-app-key", secretKey: "test-secret-key", mode: "sandbox",
		baseURL: server.URL, client: server.Client(),
	}
}

func validPortPosTestCustomer() Customer {
	return Customer{
		Name: "OpenLink Test", Email: "guest@example.invalid",
		Phone: "+8801712345678", Address: "12 Test Road",
		City: "Dhaka", Postcode: "1207",
	}
}

func validPortPosTestOrder() Order {
	return Order{
		ID: strings.Repeat("a", 32), SiteID: "site-a", Provider: "portpos",
		Plan: "wifi-30m", AmountMinor: 5000, Currency: "BDT",
		TransactionID: portPosTestTransactionID, Status: "pending",
	}
}

func writePortPosJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func TestPortPosHostedCheckoutAndServerVerifiedInvoice(t *testing.T) {
	var createCalls, invoiceCalls int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Errorf("missing PortPos Bearer authorization")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/payment/v2/invoice":
			createCalls++
			var request portPosCreateRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode invoice request: %v", err)
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			if request.Order.Amount != "50.00" || request.Order.Currency != "BDT" ||
				request.Order.Reference != portPosTestTransactionID || request.Order.Type != "purchase" ||
				request.Order.RedirectURL != "https://broker.example.test/return/"+strings.Repeat("b", 43) {
				t.Errorf("unexpected PortPos order request: %#v", request.Order)
			}
			w.WriteHeader(http.StatusCreated)
			writePortPosJSON(w, portPosResponse{
				Result: "success",
				Data: portPosInvoiceData{
					InvoiceID: portPosTestInvoiceID,
					Reference: portPosTestTransactionID,
					Order: struct {
						Amount string `json:"amount"`
						Currency string `json:"currency"`
						Status string `json:"status"`
						Type string `json:"type"`
					}{Amount: "50.00", Currency: "BDT", Status: "PENDING", Type: "purchase"},
					Action: struct {
						Type string `json:"type"`
						URL string `json:"url"`
						Method string `json:"method"`
					}{Type:"redirect", URL:"https://payment-sandbox.portpos.com/payment/index/emi/?invoice="+portPosTestInvoiceID, Method:"GET"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/payment/v2/invoice/"+portPosTestInvoiceID:
			invoiceCalls++
			writePortPosJSON(w, portPosResponse{
				Result: "success",
				Data: portPosInvoiceData{
					InvoiceID: portPosTestInvoiceID,
					Reference: portPosTestTransactionID,
					Order: struct {
						Amount string `json:"amount"`
						Currency string `json:"currency"`
						Status string `json:"status"`
						Type string `json:"type"`
					}{Amount: "50.00", Currency: "BDT", Status: "ACCEPTED", Type: "purchase"},
					Billing: struct {
						Gateway portPosGateway `json:"gateway"`
					}{Gateway: portPosGateway{Status:"APPROVED", ApproveCode:"APPROVAL_123", Category:"wallet", Network:"bkash"}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := newPortPosTestAdapter(server)
	order := validPortPosTestOrder()
	token := strings.Repeat("b", 43)
	ctx := withProviderURLs(context.Background(), "https://broker.example.test")

	session, err := adapter.CreateSession(ctx, order, validPortPosTestCustomer(), token)
	if err != nil {
		t.Fatal(err)
	}
	if session.SessionKey != portPosTestInvoiceID ||
		session.GatewayURL != "https://payment-sandbox.portpos.com/payment/index/emi/?invoice="+portPosTestInvoiceID {
		t.Fatalf("unexpected PortPos checkout session: %#v", session)
	}
	order.SessionKey = session.SessionKey
	validation, found, err := adapter.QueryOrder(ctx, order)
	if err != nil {
		t.Fatal(err)
	}
	if !found || validation.Provider != "portpos" || validation.Status != "VALIDATED" ||
		validation.TranID != order.TransactionID || validation.ValID != portPosTestInvoiceID ||
		validation.AmountMinor != order.AmountMinor || validation.Currency != "BDT" ||
		validation.BankTransactionID != "APPROVAL_123" || validation.PaymentChannel != "wallet:bkash" {
		t.Fatalf("unexpected PortPos verified invoice: found=%v validation=%#v", found, validation)
	}
	if createCalls != 1 || invoiceCalls != 1 {
		t.Fatalf("PortPos calls: create=%d invoice=%d", createCalls, invoiceCalls)
	}
}

func TestPortPosRejectsInvoiceReferenceAmountCurrencyAndGatewayMismatch(t *testing.T) {
	tests := map[string]portPosInvoiceData{
		"wrong reference": {
			InvoiceID: portPosTestInvoiceID, Reference: "OTHER_TRANSACTION",
			Order: struct { Amount string `json:"amount"`; Currency string `json:"currency"`; Status string `json:"status"`; Type string `json:"type"` }{Amount:"50.00", Currency:"BDT", Status:"ACCEPTED"},
			Billing: struct { Gateway portPosGateway `json:"gateway"` }{Gateway:portPosGateway{Status:"APPROVED", ApproveCode:"APPROVAL_123"}},
		},
		"wrong amount": {
			InvoiceID: portPosTestInvoiceID, Reference: portPosTestTransactionID,
			Order: struct { Amount string `json:"amount"`; Currency string `json:"currency"`; Status string `json:"status"`; Type string `json:"type"` }{Amount:"49.99", Currency:"BDT", Status:"ACCEPTED"},
			Billing: struct { Gateway portPosGateway `json:"gateway"` }{Gateway:portPosGateway{Status:"APPROVED", ApproveCode:"APPROVAL_123"}},
		},
		"wrong currency": {
			InvoiceID: portPosTestInvoiceID, Reference: portPosTestTransactionID,
			Order: struct { Amount string `json:"amount"`; Currency string `json:"currency"`; Status string `json:"status"`; Type string `json:"type"` }{Amount:"50.00", Currency:"USD", Status:"ACCEPTED"},
			Billing: struct { Gateway portPosGateway `json:"gateway"` }{Gateway:portPosGateway{Status:"APPROVED", ApproveCode:"APPROVAL_123"}},
		},
		"gateway not approved": {
			InvoiceID: portPosTestInvoiceID, Reference: portPosTestTransactionID,
			Order: struct { Amount string `json:"amount"`; Currency string `json:"currency"`; Status string `json:"status"`; Type string `json:"type"` }{Amount:"50.00", Currency:"BDT", Status:"ACCEPTED"},
			Billing: struct { Gateway portPosGateway `json:"gateway"` }{Gateway:portPosGateway{Status:"DECLINED", ApproveCode:"APPROVAL_123"}},
		},
	}
	for name, invoice := range tests {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writePortPosJSON(w, portPosResponse{Result:"success", Data:invoice})
			}))
			defer server.Close()
			adapter := newPortPosTestAdapter(server)
			order := validPortPosTestOrder()
			order.SessionKey = portPosTestInvoiceID
			if _, _, err := adapter.QueryOrder(context.Background(), order); err == nil {
				t.Fatal("inconsistent or unapproved PortPos invoice was accepted")
			}
		})
	}
}

func TestPortPosCredentialProbeDoesNotCreateAnInvoice(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/payment/v2/invoice/0000000000000000" {
			t.Errorf("credential probe attempted an unexpected operation: %s %s", r.Method, r.URL.Path)
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Error("credential probe omitted Bearer authorization")
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	adapter := newPortPosTestAdapter(server)
	if err := adapter.TestCredentials(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestPortPosRefundsRemainExplicitlyManual(t *testing.T) {
	adapter := &PortPos{}
	if _, err := adapter.StartRefund(context.Background(), validPortPosTestOrder(), "REFUND_1", 5000, "test"); err == nil {
		t.Fatal("PortPos refund initiation should not be reported as automated")
	}
	if _, err := adapter.QueryRefund(context.Background(), "INV_1"); err == nil {
		t.Fatal("PortPos refund status should not be claimed without a verified final-state API")
	}
}
