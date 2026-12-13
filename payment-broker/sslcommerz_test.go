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

func TestParseBDTMinorUsesExactDecimalArithmetic(t *testing.T) {
	cases := map[string]int64{
		"10": 1000, "10.0": 1000, "10.05": 1005, "500000.00": 50000000,
	}
	for input, expected := range cases {
		got, err := parseBDTMinor(input)
		if err != nil || got != expected {
			t.Fatalf("parseBDTMinor(%q)=(%d,%v), want %d", input, got, err, expected)
		}
	}
	for _, input := range []string{"9.99", "500000.01", "-10.00", "10.001", "1e2", "abc", "10."} {
		if _, err := parseBDTMinor(input); err == nil {
			t.Fatalf("parseBDTMinor(%q) unexpectedly succeeded", input)
		}
	}
}

func TestSSLCommerzCreatesHostedSessionServerSide(t *testing.T) {
	var got url.Values
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/gwprocess/v4/api.php" {
			t.Fatalf("unexpected session request: %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		got = r.Form
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(sessionResponse{
			Status: "SUCCESS", SessionKey: "sandbox-session-01",
			GatewayPageURL: "https://sandbox.sslcommerz.com/gwprocess/v4/gw.php?Q=PAY",
		})
	}))
	defer mock.Close()
	client := &SSLCommerz{
		storeID: "sandbox-store", password: "sandbox-secret",
		baseURL: mock.URL, host: "sandbox.sslcommerz.com", client: mock.Client(),
		multiCardName: "mobilebank",
	}
	order := Order{
		ID: strings.Repeat("a", 32), AmountMinor: 1550, Currency: "BDT",
		TransactionID: "OL0123456789ABCDEF0123456789",
	}
	customer := Customer{
		Name: "Test Customer", Email: "customer@example.test", Phone: "+8801700000000",
		Address: "Test Road", City: "Dhaka", Postcode: "1207",
	}
	ctx := withProviderURLs(context.Background(), "https://pay.example.test")
	session, err := client.CreateSession(ctx, order, customer, strings.Repeat("b", 43))
	if err != nil {
		t.Fatal(err)
	}
	if session.SessionKey != "sandbox-session-01" || !strings.HasPrefix(session.GatewayURL, "https://sandbox.sslcommerz.com/") {
		t.Fatalf("unexpected provider session: %#v", session)
	}
	for key, expected := range map[string]string{
		"store_id": "sandbox-store", "store_passwd": "sandbox-secret",
		"total_amount": "15.50", "currency": "BDT", "tran_id": order.TransactionID,
		"success_url": "https://pay.example.test/return/" + strings.Repeat("b", 43),
		"ipn_url": "https://pay.example.test/ipn/sslcommerz",
		"cus_name": customer.Name, "cus_email": customer.Email, "cus_phone": customer.Phone,
		"shipping_method": "NO", "product_profile": "non-physical-goods",
		"multi_card_name": "mobilebank",
	} {
		if got.Get(key) != expected {
			t.Fatalf("session field %s=%q want %q", key, got.Get(key), expected)
		}
	}
}

func TestSSLCommerzValidatesAgainstServerAPIAndChecksMerchant(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/validator/api/validationserverAPI.php" {
			t.Fatalf("unexpected validation request: %s %s", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		for key, expected := range map[string]string{
			"val_id": "VAL-001", "store_id": "store-01", "store_passwd": "server-only",
			"v": "1", "format": "json",
		} {
			if query.Get(key) != expected {
				t.Fatalf("validation query %s=%q want %q", key, query.Get(key), expected)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"VALID","val_id":"VAL-001","tran_id":"OL0123456789ABCDEF0123456789","amount":"25.70","currency_type":"BDT","risk_level":"0","card_type":"Nagad","store_id":"store-01","APIConnect":"DONE"}`))
	}))
	defer mock.Close()
	client := &SSLCommerz{
		storeID: "store-01", password: "server-only", baseURL: mock.URL,
		host: "sandbox.sslcommerz.com", client: mock.Client(),
	}
	got, err := client.ValidateTransaction(context.Background(), "VAL-001")
	if err != nil {
		t.Fatal(err)
	}
	if got.ValID != "VAL-001" || got.TranID != "OL0123456789ABCDEF0123456789" ||
		got.AmountMinor != 2570 || got.Currency != "BDT" || got.Status != "VALID" || got.RiskLevel != "0" || got.PaymentChannel != "Nagad" {
		t.Fatalf("unexpected validation result: %#v", got)
	}
}

func TestSSLCommerzRejectsForeignGatewayHostAndWrongCurrency(t *testing.T) {
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"SUCCESS","sessionkey":"abc","GatewayPageURL":"https://evil.example/pay"}`))
	}))
	defer foreign.Close()
	client := &SSLCommerz{
		storeID: "store-01", password: "secret", baseURL: foreign.URL,
		host: "sandbox.sslcommerz.com", client: foreign.Client(),
	}
	order := Order{AmountMinor: 1000, Currency: "BDT", TransactionID: "OL0123456789ABCDEF0123456789"}
	customer := Customer{Name: "A", Email: "a@example.test", Phone: "01700000000", Address: "Road", City: "Dhaka", Postcode: "1200"}
	if _, err := client.CreateSession(withProviderURLs(context.Background(), "https://pay.example.test"), order, customer, strings.Repeat("a", 43)); err == nil {
		t.Fatal("foreign gateway host was accepted")
	}
	if !validGatewayURL("https://securepay.sslcommerz.com/payment", "securepay.sslcommerz.com") {
		t.Fatal("live provider host should be accepted when explicitly configured")
	}
}

func TestSSLCommerzQueryTransactionRevalidatesSuccessfulResult(t *testing.T) {
	queryCalls, validationCalls := 0, 0
	tranID := "OL0123456789ABCDEF0123456789"
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/validator/api/merchantTransIDvalidationAPI.php":
			queryCalls++
			for key, expected := range map[string]string{"tran_id": tranID, "store_id": "store-01", "store_passwd": "server-only", "v": "1", "format": "json"} {
				if r.URL.Query().Get(key) != expected { t.Errorf("query %s=%q want %q", key, r.URL.Query().Get(key), expected) }
			}
			_, _ = w.Write([]byte(`{"APIConnect":"DONE","no_of_trans_found":1,"element":[{"status":"VALID","tran_id":"`+tranID+`","val_id":"VAL-100","amount":"25.70","currency":"BDT","currency_type":"BDT","bank_tran_id":"BANK-100","risk_level":"0"}]}`))
		case "/validator/api/validationserverAPI.php":
			validationCalls++
			if r.URL.Query().Get("val_id") != "VAL-100" { t.Errorf("validation val_id=%q", r.URL.Query().Get("val_id")) }
			_, _ = w.Write([]byte(`{"APIConnect":"DONE","status":"VALID","val_id":"VAL-100","tran_id":"`+tranID+`","amount":"25.70","currency":"BDT","currency_type":"BDT","bank_tran_id":"BANK-100","risk_level":"0","card_type":"Rocket","store_id":"store-01"}`))
		default:
			t.Errorf("unexpected provider endpoint %s", r.URL.Path)
			http.NotFound(w,r)
		}
	}))
	defer mock.Close()
	c := &SSLCommerz{storeID:"store-01",password:"server-only",baseURL:mock.URL,client:mock.Client()}
	got, found, err := c.QueryTransaction(context.Background(),tranID)
	if err != nil { t.Fatal(err) }
	if !found || got.Status!="VALID" || got.TranID!=tranID || got.ValID!="VAL-100" || got.AmountMinor!=2570 || got.Currency!="BDT" || got.BankTransactionID!="BANK-100" || got.PaymentChannel!="Rocket" {
		t.Fatalf("unexpected reconciled validation: found=%v result=%#v",found,got)
	}
	if queryCalls!=1 || validationCalls!=1 { t.Fatalf("query calls=%d validation calls=%d",queryCalls,validationCalls) }
}

func TestSSLCommerzQueryTransactionLeavesPendingAndNotFoundUnpaid(t *testing.T) {
	tranID := "OL0123456789ABCDEF0123456789"
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.Header().Set("Content-Type","application/json")
		switch r.URL.Query().Get("tran_id") {
		case tranID:
			_,_=w.Write([]byte(`{"APIConnect":"DONE","no_of_trans_found":1,"element":[{"status":"PENDING","tran_id":"`+tranID+`","amount":"15.00","currency":"BDT","currency_type":"BDT","risk_level":"0"}]}`))
		case "OL1123456789ABCDEF0123456789":
			_,_=w.Write([]byte(`{"APIConnect":"DONE","no_of_trans_found":0,"element":[]}`))
		default:
			t.Errorf("unexpected transaction ID %q",r.URL.Query().Get("tran_id"))
			http.NotFound(w,r)
		}
	}))
	defer mock.Close()
	c:=&SSLCommerz{storeID:"store-01",password:"server-only",baseURL:mock.URL,client:mock.Client()}
	pending,found,err:=c.QueryTransaction(context.Background(),tranID)
	if err!=nil || !found || pending.Status!="PENDING" || pending.AmountMinor!=1500 { t.Fatalf("pending result=%#v found=%v err=%v",pending,found,err) }
	_,found,err=c.QueryTransaction(context.Background(),"OL1123456789ABCDEF0123456789")
	if err!=nil || found { t.Fatalf("not-found result found=%v err=%v",found,err) }
}

func TestSSLCommerzQueryTransactionRejectsAmbiguousAndUnauthenticatedResults(t *testing.T) {
	for name, response := range map[string]string{
		"merchant API not authenticated": `{"APIConnect":"FAILED","no_of_trans_found":0,"element":[]}`,
		"multiple results": `{"APIConnect":"DONE","no_of_trans_found":2,"element":[{},{}]}`,
		"wrong currency": `{"APIConnect":"DONE","no_of_trans_found":1,"element":[{"status":"PENDING","tran_id":"OL0123456789ABCDEF0123456789","amount":"10.00","currency":"USD","currency_type":"USD"}]}`,
		"transaction mismatch": `{"APIConnect":"DONE","no_of_trans_found":1,"element":[{"status":"PENDING","tran_id":"OL99999999999999999999999999","amount":"10.00","currency":"BDT","currency_type":"BDT"}]}`,
	} {
		t.Run(name,func(t *testing.T){
			mock:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Type","application/json");_,_=w.Write([]byte(response))}))
			defer mock.Close()
			c:=&SSLCommerz{storeID:"store-01",password:"server-only",baseURL:mock.URL,client:mock.Client()}
			if _,_,err:=c.QueryTransaction(context.Background(),"OL0123456789ABCDEF0123456789");err==nil {t.Fatal("invalid transaction query response was accepted")}
		})
	}
}

func TestSSLCommerzStartsOnlyMatchingFullRefund(t *testing.T) {
	tranID := "OL0123456789ABCDEF0123456789"
	var got url.Values
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/validator/api/merchantTransIDvalidationAPI.php" {
			t.Fatalf("unexpected refund request: %s %s", r.Method, r.URL.Path)
		}
		got = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"APIConnect":"DONE","bank_tran_id":"BANK-100","trans_id":"`+tranID+`","refund_ref_id":"REF-100","status":"success","errorReason":""}`))
	}))
	defer mock.Close()
	c := &SSLCommerz{storeID:"store-01",password:"server-only",baseURL:mock.URL,client:mock.Client()}
	order := Order{ID:strings.Repeat("a",32),Status:"verified",TransactionID:tranID,BankTransactionID:"BANK-100",AmountMinor:2570,Currency:"BDT"}
	result, err := c.StartRefund(context.Background(), order, "OLR0123456789ABCDEF0123456789", 2570, "Customer request")
	if err != nil { t.Fatal(err) }
	if result.Status != "success" || result.RefundRefID != "REF-100" || result.BankTransactionID != "BANK-100" {
		t.Fatalf("unexpected refund initiation result: %#v", result)
	}
	for key, expected := range map[string]string{
		"bank_tran_id":"BANK-100",
		"refund_trans_id":"OLR0123456789ABCDEF0123456789",
		"refund_amount":"25.70",
		"refund_remarks":"Customer request",
		"refe_id":strings.Repeat("a",32),
		"store_id":"store-01",
		"store_passwd":"server-only",
		"v":"1",
		"format":"json",
	} {
		if got.Get(key) != expected { t.Fatalf("refund parameter %s=%q want %q",key,got.Get(key),expected) }
	}
}

func TestSSLCommerzRejectsRefundAmountAndTransactionMismatches(t *testing.T) {
	c := &SSLCommerz{storeID:"store-01",password:"server-only"}
	order := Order{Status:"verified",TransactionID:"OL0123456789ABCDEF0123456789",BankTransactionID:"BANK-100",AmountMinor:2570,Currency:"BDT"}
	if _, err := c.StartRefund(context.Background(),order,"OLR0123456789ABCDEF0123456789",2569,"Customer request"); err == nil {
		t.Fatal("partial refund amount was accepted")
	}
	order.Status = "pending"
	if _, err := c.StartRefund(context.Background(),order,"OLR0123456789ABCDEF0123456789",2570,"Customer request"); err == nil {
		t.Fatal("unverified payment was accepted for refund")
	}
	order.Status = "verified"
	order.BankTransactionID = ""
	if _, err := c.StartRefund(context.Background(),order,"OLR0123456789ABCDEF0123456789",2570,"Customer request"); err == nil {
		t.Fatal("refund without a bank transaction ID was accepted")
	}
}

func TestSSLCommerzQueriesRefundStatusAndChecksTransactionBinding(t *testing.T) {
	tranID := "OL0123456789ABCDEF0123456789"
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path != "/validator/api/merchantTransIDvalidationAPI.php" || r.Method != http.MethodGet {
			t.Fatalf("unexpected refund status query: %s %s",r.Method,r.URL.Path)
		}
		for key, expected := range map[string]string{"refund_ref_id":"REF-200","store_id":"store-01","store_passwd":"server-only","v":"1","format":"json"} {
			if r.URL.Query().Get(key) != expected { t.Errorf("query parameter %s=%q want %q",key,r.URL.Query().Get(key),expected) }
		}
		w.Header().Set("Content-Type","application/json")
		_,_=w.Write([]byte(`{"APIConnect":"DONE","bank_tran_id":"BANK-200","tran_id":"`+tranID+`","refund_ref_id":"REF-200","status":"refunded"}`))
	}))
	defer mock.Close()
	c:=&SSLCommerz{storeID:"store-01",password:"server-only",baseURL:mock.URL,client:mock.Client()}
	result,err:=c.QueryRefund(context.Background(),"REF-200")
	if err!=nil {t.Fatal(err)}
	if result.Status!="refunded" || result.RefundRefID!="REF-200" || result.TransactionID!=tranID || result.BankTransactionID!="BANK-200" {
		t.Fatalf("unexpected refund status: %#v",result)
	}
}

func TestSSLCommerzRefundStatusRejectsWrongReferenceAndUnauthenticatedResponse(t *testing.T) {
	for name, response := range map[string]string{
		"unauthenticated": `{"APIConnect":"FAILED","bank_tran_id":"BANK-200","tran_id":"OL0123456789ABCDEF0123456789","refund_ref_id":"REF-200","status":"refunded"}`,
		"wrong refund ref": `{"APIConnect":"DONE","bank_tran_id":"BANK-200","tran_id":"OL0123456789ABCDEF0123456789","refund_ref_id":"OTHER","status":"refunded"}`,
		"missing bank reference": `{"APIConnect":"DONE","bank_tran_id":"","tran_id":"OL0123456789ABCDEF0123456789","refund_ref_id":"REF-200","status":"refunded"}`,
		"unsupported state": `{"APIConnect":"DONE","bank_tran_id":"BANK-200","tran_id":"OL0123456789ABCDEF0123456789","refund_ref_id":"REF-200","status":"failed"}`,
	} {
		t.Run(name,func(t *testing.T){
			mock:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Type","application/json");_,_=w.Write([]byte(response))}))
			defer mock.Close()
			c:=&SSLCommerz{storeID:"store-01",password:"server-only",baseURL:mock.URL,client:mock.Client()}
			if _,err:=c.QueryRefund(context.Background(),"REF-200");err==nil {t.Fatal("invalid refund status response was accepted")}
		})
	}
}
