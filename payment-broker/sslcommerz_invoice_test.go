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
const invoiceTestID = "TEST-INV5F5E8BA9345C8"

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

func invoiceTestCustomer() Customer {
	return Customer{
		Name: "Test Customer",
		Email: "customer@example.test",
		Phone: "+8801700000000",
		Address: "Test Road",
		City: "Dhaka",
		Postcode: "1207",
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
			Status: "success",
			InvoiceRefer: "SANDBOXREF123",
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
		"product_name": "OpenLink Wi-Fi voucher",
		"product_category": "topup",
		"product_profile": "non-physical-goods",
		"shipping_method": "NO",
		"num_of_item": "1",
		"ipn_url": "https://pay.example.test/ipn/sslcommerz",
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
				invoiceTestOrder(), invoiceTestCustomer(), strings.Repeat("b", 43),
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
		_, _ = w.Write([]byte(`{"APIConnect":"DONE","status":"success","failedreason":"","refer":"SANDBOXREF123","invoice_id":"","payment_status":"PENDING"}`))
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
			_, _ = w.Write([]byte(`{"APIConnect":"DONE","status":"success","failedreason":"","refer":"SANDBOXREF123","invoice_id":"","payment_status":"VALID"}`))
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
			_, _ = w.Write([]byte(`{"APIConnect":"DONE","status":"success","failedreason":"","refer":"SANDBOXREF123","invoice_id":"","payment_status":"VALID"}`))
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


func TestSSLCommerzInvoiceIPNUsesTheExistingServerValidationPath(t *testing.T) {
	srv, store, key, provider := testServer(t)
	request := validCreateRequest()
	request.Provider = "sslcommerz"
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	create := httptest.NewRecorder()
	srv.Handler().ServeHTTP(create, signedRequest(t, key, http.MethodPost, "/v1/sites/site-a/orders", body))
	if create.Code != http.StatusCreated {
		t.Fatalf("create invoice order: status=%d body=%s", create.Code, create.Body.String())
	}
	order, err := store.GetOrder("site-a", request.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginCheckout(order.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkAwaitingInvoicePayment(
		order.ID, invoiceTestID, "https://sandbox.sslcommerz.com/invoice/pay/123",
		"00020101021226580014BD.TEST.MERCHANT0116INVOICE-123456",
	); err != nil {
		t.Fatal(err)
	}
	provider.validation = ProviderValidation{
		Provider: "sslcommerz",
		ValID: "VAL-IPN-01",
		TranID: order.TransactionID,
		BankTransactionID: "BANK-IPN-01",
		AmountMinor: order.AmountMinor,
		Currency: "BDT",
		Status: "VALID",
		RiskLevel: "0",
	}
	form := url.Values{}
	form.Set("val_id", "VAL-IPN-01")
	form.Set("tran_id", order.TransactionID)
	ipnRequest := httptest.NewRequest(
		http.MethodPost, "/ipn/sslcommerz", strings.NewReader(form.Encode()),
	)
	ipnRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ipn := httptest.NewRecorder()
	srv.Handler().ServeHTTP(ipn, ipnRequest)
	if ipn.Code != http.StatusOK || strings.TrimSpace(ipn.Body.String()) != "OK" {
		t.Fatalf("invoice IPN status=%d body=%s", ipn.Code, ipn.Body.String())
	}
	updated, err := store.GetOrder("site-a", order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "verified" || updated.ValidationID != "VAL-IPN-01" ||
		updated.BankTransactionID != "BANK-IPN-01" {
		t.Fatalf("server-validated invoice IPN did not update the order: %#v", updated)
	}
}

func TestSSLCommerzInvoiceCredentialSettingsAreValidatedAndBoundToVersions(t *testing.T) {
	base := testCredentialSet("sslcommerz", "sandbox")
	hostedFingerprint, err := providerCredentialFingerprint(
		testProviderFingerprintKey(), "sslcommerz", "sandbox", base,
	)
	if err != nil {
		t.Fatal(err)
	}
	explicitHosted := base
	explicitHosted.SSLCommerzCheckoutMode = "hosted"
	explicitHostedFingerprint, err := providerCredentialFingerprint(
		testProviderFingerprintKey(), "sslcommerz", "sandbox", explicitHosted,
	)
	if err != nil {
		t.Fatal(err)
	}
	if hostedFingerprint != explicitHostedFingerprint {
		t.Fatal("explicit hosted default changed a legacy provider credential fingerprint")
	}

	invoice := base
	invoice.SSLCommerzCheckoutMode = "invoice"
	invoice.SSLCommerzInvoiceRefer = "5B1F9DE4D82B6"
	invoice.SSLCommerzBanglaQREnabled = true
	if err := validateProviderCredentialSet("sslcommerz", invoice); err != nil {
		t.Fatalf("valid Invoice/Bangla QR credential set rejected: %v", err)
	}
	invoiceFingerprint, err := providerCredentialFingerprint(
		testProviderFingerprintKey(), "sslcommerz", "sandbox", invoice,
	)
	if err != nil {
		t.Fatal(err)
	}
	if invoiceFingerprint == hostedFingerprint {
		t.Fatal("Invoice mode did not create a distinct credential version")
	}
	gateway, err := newProviderFromCredentialSet("sslcommerz", "sandbox", invoice)
	if err != nil {
		t.Fatal(err)
	}
	restored := gateway.(*SSLCommerz)
	if restored.checkoutMode != "invoice" || restored.invoiceRefer != invoice.SSLCommerzInvoiceRefer ||
		!restored.banglaQREnabled {
		t.Fatalf("Invoice configuration was not restored into the adapter: %#v", restored)
	}

	cases := []struct {
		name string
		set ProviderCredentialSet
	}{
		{
			name: "missing invoice refer",
			set: func() ProviderCredentialSet {
				v := invoice
				v.SSLCommerzInvoiceRefer = ""
				return v
			}(),
		},
		{
			name: "Bangla QR with hosted checkout",
			set: func() ProviderCredentialSet {
				v := base
				v.SSLCommerzBanglaQREnabled = true
				return v
			}(),
		},
		{
			name: "unsupported checkout mode",
			set: func() ProviderCredentialSet {
				v := invoice
				v.SSLCommerzCheckoutMode = "direct"
				return v
			}(),
		},
		{
			name: "invalid invoice refer",
			set: func() ProviderCredentialSet {
				v := invoice
				v.SSLCommerzInvoiceRefer = "bad refer value"
				return v
			}(),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateProviderCredentialSet("sslcommerz", tc.set); err == nil {
				t.Fatal("invalid Invoice configuration was accepted")
			}
		})
	}
}


func TestSSLCommerzInvoiceRequiresCustomerIdentityBeforeNetworkRequest(t *testing.T) {
	called := false
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		http.Error(w, "should not call provider", http.StatusInternalServerError)
	}))
	defer mock.Close()

	for _, customer := range []Customer{
		{},
		{Name: "Name", Email: "customer@example.test"},
		{Name: "Name", Phone: "+8801700000000"},
		{Email: "customer@example.test", Phone: "+8801700000000"},
		{Name: strings.Repeat("n", 51), Email: "customer@example.test", Phone: "+8801700000000"},
	} {
		_, err := invoiceTestClient(mock).CreateSession(
			withProviderURLs(context.Background(), "https://pay.example.test"),
			invoiceTestOrder(), customer, strings.Repeat("b", 43),
		)
		if err == nil {
			t.Fatalf("invalid customer identity was accepted: %#v", customer)
		}
	}
	if called {
		t.Fatal("provider was called with missing or invalid customer information")
	}
}

func TestSSLCommerzInvoiceFailedStatusRemainsUnpaid(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/validator/api/v4/" {
			t.Fatalf("unexpected endpoint %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"APIConnect":"DONE","status":"success","failedreason":"invoice expired","refer":"SANDBOXREF123","invoice_id":"","payment_status":"FAILED"}`))
	}))
	defer mock.Close()

	order := invoiceTestOrder()
	order.InvoiceID = invoiceTestID
	order.InvoicePaymentURL = "https://sandbox.sslcommerz.com/invoice/pay/123"
	result, found, err := invoiceTestClient(mock).QueryOrder(context.Background(), order)
	if err != nil {
		t.Fatal(err)
	}
	if !found || result.Status != "FAILED" || result.TranID != order.TransactionID ||
		result.AmountMinor != order.AmountMinor || result.Currency != order.Currency {
		t.Fatalf("unexpected failed invoice result: found=%v result=%#v", found, result)
	}
}


func TestSSLCommerzInvoiceIDValidatorAcceptsDocumentedProviderIDs(t *testing.T) {
	for _, valid := range []string{
		"TEST-INV5F5E8BA9345C8",
		"INV123456789ABC",
		"INV_123456789ABC",
		strings.Repeat("A", 50),
	} {
		if !validSSLCommerzInvoiceID(valid) {
			t.Fatalf("valid provider invoice ID %q was rejected", valid)
		}
	}
	for _, invalid := range []string{
		"", strings.Repeat("A", 51), "../invoice", "INV/123", "INV 123", "INV?123",
		"INV#123", "INV%2F123", "বাংলা-আইডি",
	} {
		if validSSLCommerzInvoiceID(invalid) {
			t.Fatalf("unsafe or invalid provider invoice ID %q was accepted", invalid)
		}
	}
}


func TestSSLCommerzInvoiceIDOnlyIPNRevalidatesAndMarksMatchingOrder(t *testing.T) {
	srv, store, key, provider := testServer(t)
	request := validCreateRequest()
	request.Provider = "sslcommerz"
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	create := httptest.NewRecorder()
	srv.Handler().ServeHTTP(create, signedRequest(t, key, http.MethodPost, "/v1/sites/site-a/orders", body))
	if create.Code != http.StatusCreated {
		t.Fatalf("create invoice order: status=%d body=%s", create.Code, create.Body.String())
	}
	order, err := store.GetOrder("site-a", request.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginCheckout(order.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkAwaitingInvoicePayment(
		order.ID, invoiceTestID, "https://sandbox.sslcommerz.com/invoice/pay/123",
		"00020101021226580014BD.TEST.MERCHANT0116INVOICE-123456",
	); err != nil {
		t.Fatal(err)
	}
	provider.queryFound = true
	provider.queryValidation = ProviderValidation{
		Provider: "sslcommerz",
		ValID: "VAL-INVOICE-IPN-01",
		TranID: order.TransactionID,
		BankTransactionID: "BANK-INVOICE-IPN-01",
		AmountMinor: order.AmountMinor,
		Currency: "BDT",
		Status: "VALID",
		RiskLevel: "0",
	}
	form := url.Values{"invoice_id": {invoiceTestID}}
	ipnRequest := httptest.NewRequest(
		http.MethodPost, "/ipn/sslcommerz", strings.NewReader(form.Encode()),
	)
	ipnRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ipn := httptest.NewRecorder()
	srv.Handler().ServeHTTP(ipn, ipnRequest)
	if ipn.Code != http.StatusOK || strings.TrimSpace(ipn.Body.String()) != "OK" {
		t.Fatalf("invoice ID-only IPN status=%d body=%s", ipn.Code, ipn.Body.String())
	}
	updated, err := store.GetOrder("site-a", order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "verified" || updated.ValidationID != "VAL-INVOICE-IPN-01" ||
		updated.BankTransactionID != "BANK-INVOICE-IPN-01" {
		t.Fatalf("invoice ID-only IPN did not reconcile the provider transaction: %#v", updated)
	}
}

func TestSSLCommerzInvoiceIDOnlyPendingIPNDoesNotVerifyOrder(t *testing.T) {
	srv, store, key, provider := testServer(t)
	request := validCreateRequest()
	request.Provider = "sslcommerz"
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	create := httptest.NewRecorder()
	srv.Handler().ServeHTTP(create, signedRequest(t, key, http.MethodPost, "/v1/sites/site-a/orders", body))
	if create.Code != http.StatusCreated {
		t.Fatalf("create invoice order: status=%d body=%s", create.Code, create.Body.String())
	}
	order, err := store.GetOrder("site-a", request.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginCheckout(order.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkAwaitingInvoicePayment(
		order.ID, invoiceTestID, "https://sandbox.sslcommerz.com/invoice/pay/123",
		"00020101021226580014BD.TEST.MERCHANT0116INVOICE-123456",
	); err != nil {
		t.Fatal(err)
	}
	provider.queryFound = true
	provider.queryValidation = ProviderValidation{
		Provider: "sslcommerz",
		TranID: order.TransactionID,
		AmountMinor: order.AmountMinor,
		Currency: "BDT",
		Status: "PENDING",
	}
	form := url.Values{"invoice_id": {invoiceTestID}}
	ipnRequest := httptest.NewRequest(
		http.MethodPost, "/ipn/sslcommerz", strings.NewReader(form.Encode()),
	)
	ipnRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ipn := httptest.NewRecorder()
	srv.Handler().ServeHTTP(ipn, ipnRequest)
	if ipn.Code != http.StatusOK || strings.TrimSpace(ipn.Body.String()) != "OK" {
		t.Fatalf("pending invoice IPN status=%d body=%s", ipn.Code, ipn.Body.String())
	}
	updated, err := store.GetOrder("site-a", order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "awaiting_payment" || updated.ValidationID != "" {
		t.Fatalf("pending invoice notification changed payment state: %#v", updated)
	}
}


func TestSSLCommerzInvoiceDoesNotRenderQRWhenMerchantDidNotRequestIt(t *testing.T) {
	var requestedFlag string
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		requestedFlag = r.Form.Get("is_bangla_qr_enabled")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(invoiceCreateResponse{
			Status: "success",
			InvoiceRefer: "SANDBOXREF123",
			InvoiceID: invoiceTestID,
			PayURL: "https://sandbox.sslcommerz.com/invoice/pay/123",
			// Ignore even if the provider returns an unsolicited QR payload.
			BanglaQRCode: "00020101021226580014BD.TEST.MERCHANT0116INVOICE-123456",
		})
	}))
	defer mock.Close()

	client := invoiceTestClient(mock)
	client.banglaQREnabled = false
	session, err := client.CreateSession(
		withProviderURLs(context.Background(), "https://pay.example.test"),
		invoiceTestOrder(), invoiceTestCustomer(), strings.Repeat("b", 43),
	)
	if err != nil {
		t.Fatal(err)
	}
	if requestedFlag != "NO" {
		t.Fatalf("is_bangla_qr_enabled=%q want NO", requestedFlag)
	}
	if session.BanglaQRData != "" {
		t.Fatal("provider QR payload was stored when Bangla QR was disabled")
	}
}
