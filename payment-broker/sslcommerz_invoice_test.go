package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

const invoiceTestTranID = "OL0123456789ABCDEF0123456789"
const invoiceTestID = "INV123456789ABC"

func invoiceTestOrder() Order {
	return Order{
		ID: strings.Repeat("a", 32),
		Provider: "sslcommerz",
		Plan: "wifi-30m",
		AmountMinor: 1550,
		Currency: "BDT",
		TransactionID: invoiceTestTranID,
	}
}

func invoiceTestClient(server *httptest.Server) *SSLCommerz {
	return &SSLCommerz{
		storeID: "sandbox-store",
		password: "sandbox-secret",
		baseURL: server.URL,
		host: "sandbox.sslcommerz.com",
		client: server.Client(),
		checkoutMode: "invoice",
		invoiceRefer: "SANDBOXREF123",
		banglaQREnabled: true,
	}
}

func TestSSLCommerzCreateInvoiceRequestsBanglaQRAndReturnsInvoiceMetadata(t *testing.T) {
	var got url.Values
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/gwprocess/v4/invoice.php" {
			t.Fatalf("unexpected invoice create request: %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		got = r.Form
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(invoiceCreateResponse{
			Status: "SUCCESS",
			InvoiceID: invoiceTestID,
			PayURL: "https://sandbox.sslcommerz.com/invoice/pay/123",
			BanglaQRCode: "00020101021226580014BD.TEST.MERCHANT0116INVOICE-123456",
		})
	}))
	defer mock.Close()

	client := invoiceTestClient(mock)
	order := invoiceTestOrder()
	customer := Customer{
		Name: "Test Customer",
		Email: "customer@example.test",
		Phone: "+8801700000000",
		Address: "Test Road",
		City: "Dhaka",
		Postcode: "1207",
	}
	token := strings.Repeat("b", 43)
	ctx := withProviderURLs(context.Background(), "https://pay.example.test")

	session, err := client.CreateSession(ctx, order, customer, token)
	if err != nil {
		t.Fatal(err)
	}
	if session.InvoiceID != invoiceTestID ||
		session.InvoicePaymentURL != "https://sandbox.sslcommerz.com/invoice/pay/123" ||
		session.BanglaQRData == "" ||
		session.GatewayURL != "https://pay.example.test/invoice/"+token {
		t.Fatalf("unexpected invoice session: %#v", session)
	}
	for key, expected := range map[string]string{
		"store_id": "sandbox-store",
		"store_passwd": "sandbox-secret",
		"refer": "SANDBOXREF123",
		"total_amount": "15.50",
		"currency": "BDT",
		"tran_id": order.TransactionID,
		"acct_no": order.ID,
		"product_category": "topup",
		"is_bangla_qr_enabled": "YES",
		"cus_name": customer.Name,
		"cus_email": customer.Email,
		"cus_phone": customer.Phone,
		"cus_add1": customer.Address,
		"cus_city": customer.City,
		"cus_postcode": customer.Postcode,
		"cus_country": "Bangladesh",
	} {
		if got.Get(key) != expected {
			t.Fatalf("invoice field %s=%q want %q", key, got.Get(key), expected)
		}
	}
}

func TestSSLCommerzCreateInvoiceRejectsMissingOrInvalidQRPayload(t *testing.T) {
	for name, response := range map[string]invoiceCreateResponse{
		"missing invoice ID": {
			Status: "SUCCESS",
			PayURL: "https://sandbox.sslcommerz.com/invoice/pay/123",
			BanglaQRCode: "00020101021226580014BD.TEST.MERCHANT0116INVOICE-123456",
		},
		"foreign pay host": {
			Status: "SUCCESS",
			InvoiceID: invoiceTestID,
			PayURL: "https://evil.example/pay/123",
			BanglaQRCode: "00020101021226580014BD.TEST.MERCHANT0116INVOICE-123456",
		},
		"missing requested QR": {
			Status: "SUCCESS",
			InvoiceID: invoiceTestID,
			PayURL: "https://sandbox.sslcommerz.com/invoice/pay/123",
		},
	} {
		t.Run(name, func(t *testing.T) {
			mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer mock.Close()
			client := invoiceTestClient(mock)
			_, err := client.CreateSession(
				withProviderURLs(context.Background(), "https://pay.example.test"),
				invoiceTestOrder(), Customer{}, strings.Repeat("b", 43),
			)
			if err == nil {
				t.Fatal("invalid invoice response was accepted")
			}
		})
	}
}

func TestSSLCommerzQueryInvoicePendingDoesNotVerifyPayment(t *testing.T) {
	validationCalls := 0
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/validator/api/v4/" {
			t.Fatalf("unexpected invoice status request: %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		for key, expected := range map[string]string{
			"store_id": "sandbox-store",
			"store_passwd": "sandbox-secret",
			"refer": "SANDBOXREF123",
			"invoice_id": invoiceTestID,
			"action": "invoicePaymentStatus",
		} {
			if r.Form.Get(key) != expected {
				t.Errorf("invoice status field %s=%q want %q", key, r.Form.Get(key), expected)
			}
		}
		if r.URL.Path == "/validator/api/validationserverAPI.php" {
			validationCalls++
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"APIConnect":"DONE","status":"success","refer":"SANDBOXREF123","invoice_id":"INV123456789ABC","payment_status":"PENDING"}`))
	}))
	defer mock.Close()

	order := invoiceTestOrder()
	order.InvoiceID = invoiceTestID
	order.InvoicePaymentURL = "https://sandbox.sslcommerz.com/invoice/pay/123"
	order.BanglaQRData = "00020101021226580014BD.TEST.MERCHANT0116INVOICE-123456"

	validation, found, err := invoiceTestClient(mock).QueryOrder(context.Background(), order)
	if err != nil {
		t.Fatal(err)
	}
	if !found || validation.Status != "PENDING" || validation.TranID != order.TransactionID ||
		validation.AmountMinor != order.AmountMinor || validation.Currency != "BDT" {
		t.Fatalf("unexpected pending invoice result: found=%v validation=%#v", found, validation)
	}
	if validationCalls != 0 {
		t.Fatalf("transaction validation called %d times for a pending invoice", validationCalls)
	}
}

func TestSSLCommerzQueryInvoiceSuccessRequiresExactTransactionValidation(t *testing.T) {
	invoiceCalls, transactionCalls, validationCalls := 0, 0, 0
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/validator/api/v4/":
			invoiceCalls++
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if r.Form.Get("invoice_id") != invoiceTestID ||
				r.Form.Get("refer") != "SANDBOXREF123" ||
				r.Form.Get("action") != "invoicePaymentStatus" {
				t.Errorf("invoice status request was not bound to the stored invoice: %v", r.Form)
			}
			_, _ = w.Write([]byte(`{"APIConnect":"DONE","status":"success","refer":"SANDBOXREF123","invoice_id":"INV123456789ABC","payment_status":"VALID"}`))
		case "/validator/api/merchantTransIDvalidationAPI.php":
			transactionCalls++
			if r.URL.Query().Get("tran_id") != invoiceTestTranID {
				t.Errorf("transaction query ID=%q want %q", r.URL.Query().Get("tran_id"), invoiceTestTranID)
			}
			_, _ = w.Write([]byte(`{"APIConnect":"DONE","no_of_trans_found":1,"element":[{"status":"VALID","tran_id":"OL0123456789ABCDEF0123456789","val_id":"VAL-INV-01","amount":"15.50","currency":"BDT","currency_type":"BDT","bank_tran_id":"BANK-INV-01","risk_level":"0"}]}`))
		case "/validator/api/validationserverAPI.php":
			validationCalls++
			if r.URL.Query().Get("val_id") != "VAL-INV-01" {
				t.Errorf("validation ID=%q want VAL-INV-01", r.URL.Query().Get("val_id"))
			}
			_, _ = w.Write([]byte(`{"APIConnect":"DONE","status":"VALID","val_id":"VAL-INV-01","tran_id":"OL0123456789ABCDEF0123456789","amount":"15.50","currency":"BDT","currency_type":"BDT","bank_tran_id":"BANK-INV-01","risk_level":"0","card_type":"Bangla QR","store_id":"sandbox-store"}`))
		default:
			t.Errorf("unexpected invoice validation endpoint: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()

	order := invoiceTestOrder()
	order.InvoiceID = invoiceTestID
	order.InvoicePaymentURL = "https://sandbox.sslcommerz.com/invoice/pay/123"
	order.BanglaQRData = "00020101021226580014BD.TEST.MERCHANT0116INVOICE-123456"

	validation, found, err := invoiceTestClient(mock).QueryOrder(context.Background(), order)
	if err != nil {
		t.Fatal(err)
	}
	if !found || validation.Status != "VALID" || validation.TranID != order.TransactionID ||
		validation.AmountMinor != order.AmountMinor || validation.Currency != order.Currency ||
		validation.ValID != "VAL-INV-01" || validation.BankTransactionID != "BANK-INV-01" {
		t.Fatalf("unexpected verified invoice result: found=%v validation=%#v", found, validation)
	}
	if invoiceCalls != 1 || transactionCalls != 1 || validationCalls != 1 {
		t.Fatalf("invoice=%d transaction=%d validation=%d calls; want one each", invoiceCalls, transactionCalls, validationCalls)
	}
}

func TestSSLCommerzInvoiceSuccessRejectsAmountMismatch(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/validator/api/v4/":
			_, _ = w.Write([]byte(`{"APIConnect":"DONE","status":"success","refer":"SANDBOXREF123","invoice_id":"INV123456789ABC","payment_status":"VALID"}`))
		case "/validator/api/merchantTransIDvalidationAPI.php":
			_, _ = w.Write([]byte(`{"APIConnect":"DONE","no_of_trans_found":1,"element":[{"status":"VALID","tran_id":"OL0123456789ABCDEF0123456789","val_id":"VAL-INV-02","amount":"15.51","currency":"BDT","currency_type":"BDT","bank_tran_id":"BANK-INV-02","risk_level":"0"}]}`))
		case "/validator/api/validationserverAPI.php":
			_, _ = w.Write([]byte(`{"APIConnect":"DONE","status":"VALID","val_id":"VAL-INV-02","tran_id":"OL0123456789ABCDEF0123456789","amount":"15.51","currency":"BDT","currency_type":"BDT","bank_tran_id":"BANK-INV-02","risk_level":"0","store_id":"sandbox-store"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()

	order := invoiceTestOrder()
	order.InvoiceID = invoiceTestID
	order.InvoicePaymentURL = "https://sandbox.sslcommerz.com/invoice/pay/123"
	_, _, err := invoiceTestClient(mock).QueryOrder(context.Background(), order)
	if err == nil {
		t.Fatal("invoice payment with a mismatched transaction amount was accepted")
	}
}

func TestSSLCOMMERZInvoiceStatusRejectsWrongInvoiceIdentity(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"APIConnect":"DONE","status":"success","refer":"OTHERREF","invoice_id":"DIFFERENT-INVOICE","payment_status":"VALID"}`))
	}))
	defer mock.Close()

	order := invoiceTestOrder()
	order.InvoiceID = invoiceTestID
	order.InvoicePaymentURL = "https://sandbox.sslcommerz.com/invoice/pay/123"
	if _, _, err := invoiceTestClient(mock).QueryOrder(context.Background(), order); err == nil {
		t.Fatal("invoice status for another invoice/refer was accepted")
	}
}

func TestSSLCommerzInvoiceOrderMetadataPersistsAndQRHandlerRendersPNG(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orders.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	req := validCreateRequest()
	req.Provider = "sslcommerz"
	order, token, err := store.CreateOrder("site-a", req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginCheckout(order.ID); err != nil {
		t.Fatal(err)
	}
	qrPayload := "00020101021226580014BD.TEST.MERCHANT0116INVOICE-123456"
	if err := store.MarkAwaitingInvoicePayment(
		order.ID, invoiceTestID, "https://sandbox.sslcommerz.com/invoice/pay/123", qrPayload,
	); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	persisted, err := reopened.GetByToken(token)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.InvoiceID != invoiceTestID || persisted.InvoicePaymentURL != "https://sandbox.sslcommerz.com/invoice/pay/123" ||
		persisted.BanglaQRData != qrPayload || persisted.Status != "awaiting_payment" {
		t.Fatalf("invoice metadata did not survive store recovery: %#v", persisted)
	}

	srv := &Server{store: reopened}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/invoice/"+token+"/qr.png", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("QR route returned status=%d content-type=%q body=%s", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("QR route did not return a valid PNG: %v", err)
	}
	if img.Bounds().Dx() != 384 || img.Bounds().Dy() != 384 {
		t.Fatalf("QR dimensions=%dx%d want 384x384", img.Bounds().Dx(), img.Bounds().Dy())
	}
}
