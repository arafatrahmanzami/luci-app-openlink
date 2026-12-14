package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type rocketRoundTripFunc func(*http.Request) (*http.Response, error)

func (f rocketRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func rocketTestContract() string {
	return `{
		"endpoint_url":"https://api.dutchbanglabank.com/test/bill/status",
		"request_method":"POST",
		"request_format":"json",
		"response_format":"json",
		"bill_number_prefix":"OL",
		"bill_number_length":30,
		"bill_number_alphabet":"alphanumeric",
		"amount_format":"decimal_string",
		"response_amount_format":"decimal_taka",
		"auth_mode":"http_basic",
		"request_fields":{
			"biller_id":"merchantBiller","bill_number":"billRef","amount":"billAmount",
			"trx_id":"rocketTrx","api_user_id":"apiUser","api_password":"apiPass",
			"auth_username":"authUser","auth_password":"authPass"
		},
		"response_fields":{
			"status":"result.code","amount":"result.amount","biller_id":"result.biller",
			"bill_number":"result.bill","trx_id":"result.trx","validation_id":"result.reference"
		},
		"success_values":["00"],"pending_values":["02"],"not_found_values":["01"],"failure_values":["99"]
	}`
}

func rocketTestAdapter(t *testing.T) *RocketBillPay {
	t.Helper()
	adapter, err := NewRocketBillPay("sandbox", ProviderCredentialSet{
		RocketBillerID: "BILLER-123",
		RocketAPIUserID: "api-user",
		RocketAPIPassword: "api-pass",
		RocketAuthUsername: "http-user",
		RocketAuthPassword: "http-pass",
		RocketContractJSON: rocketTestContract(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}

func rocketTestOrder() Order {
	return Order{
		ID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Provider: "rocketbillpay",
		TransactionID: "ORD0123456789ABCDEF0123456789",
		BillNumber: "OL0123456789ABCDEF0123456789AB",
		AmountMinor: 1500,
		Currency: "BDT",
		Status: "awaiting_payment",
		PendingTransactionID: "RX123456789",
	}
}

func rocketJSONResponse(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header: make(http.Header),
		Body: io.NopCloser(strings.NewReader(body)),
	}
}

func TestRocketBillPayBillNumberGenerationUsesMerchantProfile(t *testing.T) {
	adapter := rocketTestAdapter(t)
	first, err := adapter.GenerateBillNumber()
	if err != nil {
		t.Fatal(err)
	}
	second, err := adapter.GenerateBillNumber()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 30 || len(second) != 30 || !strings.HasPrefix(first, "OL") || !strings.HasPrefix(second, "OL") {
		t.Fatalf("generated bill numbers do not match the configured prefix/length: %q %q", first, second)
	}
	if first == second {
		t.Fatal("two bill number generations unexpectedly returned the same reference")
	}
	for _, value := range []string{first, second} {
		for _, r := range value {
			if !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
				t.Fatalf("generated bill number contains a character outside configured alphanumeric alphabet: %q", value)
			}
		}
	}
}

func TestRocketBillPaySuccessBindsBillerBillTrxAndExactAmount(t *testing.T) {
	adapter := rocketTestAdapter(t)
	adapter.client = &http.Client{Transport: rocketRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.Host != "api.dutchbanglabank.com" {
			t.Errorf("unexpected Rocket request: %s %s", r.Method, r.URL)
		}
		if user, pass, ok := r.BasicAuth(); !ok || user != "http-user" || pass != "http-pass" {
			t.Error("HTTP Basic credentials were not sent from broker configuration")
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected content type %q", r.Header.Get("Content-Type"))
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, err
		}
		for key, expected := range map[string]string{
			"merchantBiller": "BILLER-123",
			"billRef": "OL0123456789ABCDEF0123456789AB",
			"billAmount": "15.00",
			"rocketTrx": "RX123456789",
			"apiUser": "api-user",
			"apiPass": "api-pass",
		} {
			if fields[key] != expected {
				t.Errorf("mapped request field %q = %#v; want %q", key, fields[key], expected)
			}
		}
		return rocketJSONResponse(`{"result":{"code":"00","amount":"15.00","biller":"BILLER-123","bill":"OL0123456789ABCDEF0123456789AB","trx":"RX123456789","reference":"DBBL-CHECK-1"}}`), nil
	})}

	got, found, err := adapter.VerifyBillPayment(context.Background(), rocketTestOrder(), "RX123456789")
	if err != nil || !found {
		t.Fatalf("verify found=%v err=%v", found, err)
	}
	if got.Status != "VALIDATED" || got.Provider != "rocketbillpay" ||
		got.TranID != rocketTestOrder().TransactionID ||
		got.BankTransactionID != "RX123456789" ||
		got.AmountMinor != 1500 || got.Currency != "BDT" ||
		got.ValID != "DBBL-CHECK-1" {
		t.Fatalf("unexpected validation: %#v", got)
	}
}

func TestRocketBillPayNotFoundAndPendingMayOmitAmountAndEchoFields(t *testing.T) {
	for _, tc := range []struct {
		name, body, wantStatus string
	}{
		{"not-found", `{"result":{"code":"01"}}`, ""},
		{"pending", `{"result":{"code":"02"}}`, "PENDING"},
		{"failed", `{"result":{"code":"99"}}`, "FAILED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adapter := rocketTestAdapter(t)
			adapter.client = &http.Client{Transport: rocketRoundTripFunc(func(*http.Request) (*http.Response, error) {
				return rocketJSONResponse(tc.body), nil
			})}
			got, found, err := adapter.VerifyBillPayment(context.Background(), rocketTestOrder(), "RX123456789")
			if err != nil || found || got.Status != tc.wantStatus {
				t.Fatalf("found=%v validation=%#v err=%v", found, got, err)
			}
		})
	}
}

func TestRocketBillPayRejectsMismatchedBillerBillTrxAndAmount(t *testing.T) {
	cases := []string{
		`{"result":{"code":"00","amount":"15.00","biller":"OTHER","bill":"OL0123456789ABCDEF0123456789AB","trx":"RX123456789"}}`,
		`{"result":{"code":"00","amount":"15.00","biller":"BILLER-123","bill":"OTHER","trx":"RX123456789"}}`,
		`{"result":{"code":"00","amount":"15.00","biller":"BILLER-123","bill":"OL0123456789ABCDEF0123456789AB","trx":"DIFFERENT"}}`,
		`{"result":{"code":"00","amount":"14.99","biller":"BILLER-123","bill":"OL0123456789ABCDEF0123456789AB","trx":"RX123456789"}}`,
		`{"result":{"code":"00","amount":"15.01","biller":"BILLER-123","bill":"OL0123456789ABCDEF0123456789AB","trx":"RX123456789"}}`,
		`{"result":{"code":"00","biller":"BILLER-123","bill":"OL0123456789ABCDEF0123456789AB","trx":"RX123456789"}}`,
	}
	for index, body := range cases {
		t.Run(string(rune('A'+index)), func(t *testing.T) {
			adapter := rocketTestAdapter(t)
			adapter.client = &http.Client{Transport: rocketRoundTripFunc(func(*http.Request) (*http.Response, error) {
				return rocketJSONResponse(body), nil
			})}
			if _, found, err := adapter.VerifyBillPayment(context.Background(), rocketTestOrder(), "RX123456789"); err == nil || found {
				t.Fatalf("response should fail closed; found=%v err=%v", found, err)
			}
		})
	}
}

func TestRocketBillPayContractRejectsUnsafeOrAmbiguousProfiles(t *testing.T) {
	cases := []struct {
		name, profile string
	}{
		{"non-DBBL endpoint", strings.Replace(rocketTestContract(), "api.dutchbanglabank.com", "attacker.example", 1)},
		{"missing request amount format", strings.Replace(rocketTestContract(), `"amount_format":"decimal_string",`, "", 1)},
		{"duplicate request field", strings.Replace(rocketTestContract(), `"bill_number":"billRef"`, `"bill_number":"merchantBiller"`, 1)},
		{"missing response trx binding", strings.Replace(rocketTestContract(), `,"trx_id":"result.trx"`, "", 1)},
		{"header injection name", strings.Replace(rocketTestContract(), `"auth_mode":"http_basic"`, `"auth_mode":"http_headers","auth_headers":{"username":"Host","password":"X-DBBL-Password"}`, 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseRocketBillPayContract(tc.profile); err == nil {
				t.Fatal("unsafe or incomplete contract profile was accepted")
			}
		})
	}
}

func TestRocketBillPaySupportsBankMappedFormAndHeaderAuthentication(t *testing.T) {
	profile := strings.Replace(rocketTestContract(), `"request_format":"json"`, `"request_format":"form"`, 1)
	profile = strings.Replace(profile, `"amount_format":"decimal_string"`, `"amount_format":"paisa_integer"`, 1)
	profile = strings.Replace(profile, `"response_amount_format":"decimal_taka"`, `"response_amount_format":"paisa_integer"`, 1)
	profile = strings.Replace(profile,
		`"auth_mode":"http_basic"`,
		`"auth_mode":"http_headers","auth_headers":{"username":"X-DBBL-User","password":"X-DBBL-Password"}`, 1)
	set := ProviderCredentialSet{
		RocketBillerID: "BILLER-123", RocketAPIUserID: "api-user", RocketAPIPassword: "api-pass",
		RocketAuthUsername: "header-user", RocketAuthPassword: "header-pass", RocketContractJSON: profile,
	}
	adapter, err := NewRocketBillPay("sandbox", set)
	if err != nil {
		t.Fatal(err)
	}
	adapter.client = &http.Client{Transport: rocketRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("X-DBBL-User") != "header-user" || r.Header.Get("X-DBBL-Password") != "header-pass" {
			t.Error("custom DBBL authentication headers were not mapped")
		}
		values, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		form, err := url.ParseQuery(string(values))
		if err != nil {
			return nil, err
		}
		if form.Get("billAmount") != "1500" {
			t.Errorf("form amount = %q; want paisa integer 1500", form.Get("billAmount"))
		}
		return rocketJSONResponse(`{"result":{"code":"00","amount":"1500","biller":"BILLER-123","bill":"OL0123456789ABCDEF0123456789AB","trx":"RX123456789"}}`), nil
	})}
	if _, found, err := adapter.VerifyBillPayment(context.Background(), rocketTestOrder(), "RX123456789"); err != nil || !found {
		t.Fatalf("form/header verification failed; found=%v err=%v", found, err)
	}
}

func TestRocketBillPaySupportsBankMappedGETQueryLookup(t *testing.T) {
	profile := strings.Replace(rocketTestContract(), `"request_method":"POST"`, `"request_method":"GET"`, 1)
	profile = strings.Replace(profile, `"request_format":"json"`, `"request_format":"form"`, 1)
	adapter, err := NewRocketBillPay("sandbox", ProviderCredentialSet{
		RocketBillerID: "BILLER-123", RocketAPIUserID: "api-user", RocketAPIPassword: "api-pass",
		RocketAuthUsername: "http-user", RocketAuthPassword: "http-pass", RocketContractJSON: profile,
	})
	if err != nil {
		t.Fatal(err)
	}
	adapter.client = &http.Client{Transport: rocketRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.Body != nil {
			t.Errorf("expected GET without a body, got method=%s body=%v", r.Method, r.Body)
		}
		q := r.URL.Query()
		for key, expected := range map[string]string{
			"merchantBiller": "BILLER-123",
			"billRef": "OL0123456789ABCDEF0123456789AB",
			"billAmount": "15.00",
			"rocketTrx": "RX123456789",
			"apiUser": "api-user",
			"apiPass": "api-pass",
		} {
			if q.Get(key) != expected {
				t.Errorf("query field %q = %q; want %q", key, q.Get(key), expected)
			}
		}
		if user, pass, ok := r.BasicAuth(); !ok || user != "http-user" || pass != "http-pass" {
			t.Error("HTTP Basic credentials were not sent for the GET lookup")
		}
		return rocketJSONResponse(`{"result":{"code":"00","amount":"15.00","biller":"BILLER-123","bill":"OL0123456789ABCDEF0123456789AB","trx":"RX123456789"}}`), nil
	})}
	if _, found, err := adapter.VerifyBillPayment(context.Background(), rocketTestOrder(), "RX123456789"); err != nil || !found {
		t.Fatalf("GET verification failed; found=%v err=%v", found, err)
	}
}

func TestRocketBillPayCredentialProbeRequiresNotFoundStatus(t *testing.T) {
	adapter := rocketTestAdapter(t)
	adapter.client = &http.Client{Transport: rocketRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return rocketJSONResponse(`{"result":{"code":"01"}}`), nil
	})}
	if err := adapter.TestCredentials(context.Background()); err != nil {
		t.Fatalf("not-found probe should pass: %v", err)
	}
	adapter.client = &http.Client{Transport: rocketRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return rocketJSONResponse(`{"result":{"code":"00","amount":"10.00","biller":"BILLER-123","bill":"probe","trx":"probe"}}`), nil
	})}
	if err := adapter.TestCredentials(context.Background()); err == nil {
		t.Fatal("a successful or unrelated probe response must not count as a credentials test")
	}
}

func TestRocketBillPayCheckoutSubmissionRequiresSameOrigin(t *testing.T) {
	server := &Server{config: Config{PublicURL: "https://pay.example.com"}}
	cases := []struct {
		name, origin, referer string
		want bool
	}{
		{name: "same origin", origin: "https://pay.example.com", want: true},
		{name: "same origin with default port", origin: "https://pay.example.com:443", want: true},
		{name: "cross origin", origin: "https://attacker.example", want: false},
		{name: "downgrade", origin: "http://pay.example.com", want: false},
		{name: "referer fallback", referer: "https://pay.example.com/checkout/token", want: true},
		{name: "missing origin and referer", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "https://pay.example.com/checkout/token/rocket/verify", nil)
			if tc.origin != "" { r.Header.Set("Origin", tc.origin) }
			if tc.referer != "" { r.Header.Set("Referer", tc.referer) }
			if got := server.checkoutRequestSameOrigin(r); got != tc.want {
				t.Fatalf("same-origin result = %v; want %v", got, tc.want)
			}
		})
	}
}

func TestRocketBillPayStatusReadAndPostShareThrottleKey(t *testing.T) {
	server := &Server{reconcileAt: make(map[string]time.Time)}
	now := time.Now()
	if !server.shouldReconcileOrder("rocket:order-123", now) {
		t.Fatal("first Rocket reconciliation should be admitted")
	}
	if server.shouldReconcileOrder("rocket:order-123", now.Add(time.Second)) {
		t.Fatal("second Rocket reconciliation inside throttle window should be rejected")
	}
	if !server.shouldReconcileOrder("rocket:order-123", now.Add(16*time.Second)) {
		t.Fatal("Rocket reconciliation should be admitted after the throttle window")
	}
}

func TestRocketBillPayTrxIDReservationPreventsCrossOrderReuse(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "rocket-orders.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	create := func(id string) Order {
		t.Helper()
		order, _, err := store.CreateOrder("site01", CreateOrderRequest{
			OrderID: id, Provider: "rocketbillpay", Plan: "wifi-hour",
			BillNumber: "OLBILL" + strings.ToUpper(id[:9]), AmountMinor: 1500, Currency: "BDT",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.MarkAwaitingBillPayment(order.ID); err != nil {
			t.Fatal(err)
		}
		return order
	}

	first := create("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	second := create("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	trxID := "RX123456789"
	if err := store.ClaimRocketTransaction(first.ID, trxID); err != nil {
		t.Fatal(err)
	}
	if err := store.ClaimRocketTransaction(first.ID, trxID); err != nil {
		t.Fatalf("same-order retry should be idempotent: %v", err)
	}
	if err := store.ClaimRocketTransaction(first.ID, "RX987654321"); err == nil {
		t.Fatal("a different TrxID must not replace a pending lookup")
	}
	if err := store.ClaimRocketTransaction(second.ID, trxID); err == nil {
		t.Fatal("one TrxID must not be reserved by two OpenLink orders")
	}
	current, err := store.GetOrder("site01", first.ID)
	if err != nil || current.PendingTransactionID != trxID {
		t.Fatalf("pending TrxID was not durably reserved: %#v err=%v", current, err)
	}
	validation := ProviderValidation{
		Provider: "rocketbillpay", ValID: rocketValidationID(first.ID, trxID),
		TranID: first.TransactionID, BankTransactionID: trxID,
		AmountMinor: first.AmountMinor, Currency: "BDT",
		Status: "VALIDATED", RiskLevel: "0", PaymentChannel: "Rocket Bill Pay",
	}
	if err := store.ApplyValidation(validation); err != nil {
		t.Fatalf("reserved TrxID should validate: %v", err)
	}
	if err := store.ClaimRocketTransaction(second.ID, trxID); err == nil {
		t.Fatal("a successfully verified TrxID must never be reused")
	}
	if err := store.validateState(); err != nil {
		t.Fatalf("store state is invalid after Rocket verification: %v", err)
	}
}
