package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"strconv"
	"testing"
	"time"
)

type fakeProvider struct {
	session ProviderSession
	validation ProviderValidation
	queryValidation ProviderValidation
	queryFound bool
	refundStart RefundStartResult
	refundStatus RefundStatusResult
	createErr error
	validateErr error
	queryErr error
	refundStartErr error
	refundQueryErr error
	refundStartCalls int
}

func (f *fakeProvider) CreateSession(context.Context, Order, Customer, string) (ProviderSession, error) {
	return f.session, f.createErr
}
func (f *fakeProvider) ValidateTransaction(context.Context, string) (ProviderValidation, error) {
	return f.validation, f.validateErr
}

func (f *fakeProvider) QueryTransaction(context.Context, string) (ProviderValidation, bool, error) {
	return f.queryValidation, f.queryFound, f.queryErr
}
func (f *fakeProvider) QueryOrder(_ context.Context, order Order) (ProviderValidation, bool, error) {
	validation := f.queryValidation
	if validation.Provider == "" {
		validation.Provider = order.Provider
	}
	return validation, f.queryFound, f.queryErr
}

func (f *fakeProvider) StartRefund(context.Context, Order, string, int64, string) (RefundStartResult, error) {
	f.refundStartCalls++
	return f.refundStart, f.refundStartErr
}

func (f *fakeProvider) QueryRefund(context.Context, string) (RefundStatusResult, error) {
	return f.refundStatus, f.refundQueryErr
}

func testServer(t *testing.T) (*Server, *Store, []byte, *fakeProvider) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "payment.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	key := bytes.Repeat([]byte{0x42}, 32)
	provider := &fakeProvider{session: ProviderSession{
		SessionKey: "session-123", GatewayURL: "https://sandbox.sslcommerz.com/gwprocess/v4/gw.php?Q=PAY",
	}}
	cfg := Config{
		ListenAddr: "127.0.0.1:0", PublicURL: "https://pay.example.test",
		SiteKeys: map[string][]byte{"site-a": key},
		SiteReturnURLs: map[string]string{"site-a": "http://192.168.254.1:7891/payment/return"},
		Provider: provider,
	}
	srv, err := NewServer(cfg, store)
	if err != nil {
		t.Fatal(err)
	}
	return srv, store, key, provider
}

func validCreateRequest() CreateOrderRequest {
	return CreateOrderRequest{
		OrderID: strings.Repeat("a", 32), Plan: "wifi-30m", AmountMinor: 1500, Currency: "BDT",
		VoucherSpec: VoucherSpec{DurationMinutes: 30, DataLimitMB: 1024, MaxDevices: 1},
	}
}

var signedTestNonce uint64

func signedRequest(t *testing.T, key []byte, method, path string, body []byte) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	ts := time.Now().Unix()
	timestamp := fmtInt64(ts)
	signedTestNonce++
	nonce := fmt.Sprintf("%032x", signedTestNonce)
	req.Header.Set("X-OpenLink-Timestamp", timestamp)
	req.Header.Set("X-OpenLink-Nonce", nonce)
	req.Header.Set("X-OpenLink-Signature", SignSiteRequest(key, timestamp, nonce, method, req.URL.EscapedPath(), body))
	return req
}

func fmtInt64(v int64) string {
	return strconv.FormatInt(v, 10)
}

func TestCreateRequestRequiresWholeBDTForPayStation(t *testing.T) {
	request := validCreateRequest()
	request.Provider = "paystation"
	request.AmountMinor = 1550
	if err := validateCreateRequest(request); err == nil {
		t.Fatal("PayStation accepted an amount containing paisa")
	}
	request.AmountMinor = 1500
	if err := validateCreateRequest(request); err != nil {
		t.Fatalf("PayStation rejected a whole-BDT amount: %v", err)
	}
}

func TestCreateOrderRequiresSiteSignatureAndIsIdempotent(t *testing.T) {
	srv, store, key, _ := testServer(t)
	body, _ := json.Marshal(validCreateRequest())
	path := "/v1/sites/site-a/orders"
	bad := httptest.NewRecorder()
	srv.Handler().ServeHTTP(bad, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body)))
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned request status=%d want 401", bad.Code)
	}
	first := httptest.NewRecorder()
	srv.Handler().ServeHTTP(first, signedRequest(t, key, http.MethodPost, path, body))
	if first.Code != http.StatusCreated {
		t.Fatalf("signed request status=%d body=%s", first.Code, first.Body.String())
	}
	var response SiteOrderResponse
	if err := json.Unmarshal(first.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.CheckoutURL == "" || response.Status != "pending" {
		t.Fatalf("incomplete create response: %#v", response)
	}
	second := httptest.NewRecorder()
	srv.Handler().ServeHTTP(second, signedRequest(t, key, http.MethodPost, path, body))
	if second.Code != http.StatusCreated {
		t.Fatalf("idempotent retry status=%d body=%s", second.Code, second.Body.String())
	}
	var again SiteOrderResponse
	if err := json.Unmarshal(second.Body.Bytes(), &again); err != nil {
		t.Fatal(err)
	}
	if response.CheckoutURL != again.CheckoutURL || response.TransactionID != again.TransactionID {
		t.Fatal("idempotent retry created a different checkout capability or transaction")
	}
	if len(store.state.Orders) != 1 {
		t.Fatalf("order count=%d want 1", len(store.state.Orders))
	}
}

func TestSiteStatusIsBoundToSiteAndRequiresSignature(t *testing.T) {
	srv, _, key, _ := testServer(t)
	body, _ := json.Marshal(validCreateRequest())
	create := httptest.NewRecorder()
	srv.Handler().ServeHTTP(create, signedRequest(t, key, http.MethodPost, "/v1/sites/site-a/orders", body))
	if create.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", create.Code, create.Body.String())
	}
	path := "/v1/sites/site-a/orders/" + validCreateRequest().OrderID
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, signedRequest(t, key, http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status lookup: %d %s", rec.Code, rec.Body.String())
	}
	wrongSite := httptest.NewRecorder()
	srv.Handler().ServeHTTP(wrongSite, signedRequest(t, key, http.MethodGet, "/v1/sites/other/orders/"+validCreateRequest().OrderID, nil))
	if wrongSite.Code != http.StatusUnauthorized {
		t.Fatalf("wrong site status=%d want 401", wrongSite.Code)
	}
}

func TestIPNUsesProviderValidationAndIsIdempotent(t *testing.T) {
	srv, store, key, provider := testServer(t)
	body, _ := json.Marshal(validCreateRequest())
	create := httptest.NewRecorder()
	srv.Handler().ServeHTTP(create, signedRequest(t, key, http.MethodPost, "/v1/sites/site-a/orders", body))
	if create.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", create.Code, create.Body.String())
	}
	order, err := store.GetOrder("site-a", validCreateRequest().OrderID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginCheckout(order.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkAwaitingPayment(order.ID, "session-123", provider.session.GatewayURL); err != nil {
		t.Fatal(err)
	}
	provider.validation = ProviderValidation{
		ValID: "validation-1", TranID: order.TransactionID, AmountMinor: order.AmountMinor,
		Currency: "BDT", Status: "VALID", RiskLevel: "0",
	}
	form := url.Values{"val_id": {"validation-1"}, "tran_id": {order.TransactionID}, "status": {"FAILED"}}
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/ipn/sslcommerz", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("IPN attempt %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	updated, err := store.GetOrder("site-a", order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "verified" {
		t.Fatalf("status=%q want verified", updated.Status)
	}
	if updated.EventID == "" {
		t.Fatal("verified provider event ID was not persisted")
	}
	eventID := updated.EventID
	again, err := store.GetOrder("site-a", order.ID)
	if err != nil || again.EventID != eventID {
		t.Fatalf("provider event ID changed on duplicate IPN: %#v, %v", again, err)
	}
}

func TestIPNRejectsMismatchAndProviderOutage(t *testing.T) {
	srv, store, key, provider := testServer(t)
	body, _ := json.Marshal(validCreateRequest())
	create := httptest.NewRecorder()
	srv.Handler().ServeHTTP(create, signedRequest(t, key, http.MethodPost, "/v1/sites/site-a/orders", body))
	if create.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", create.Code, create.Body.String())
	}
	order, err := store.GetOrder("site-a", validCreateRequest().OrderID)
	if err != nil {
		t.Fatal(err)
	}
	provider.validation = ProviderValidation{
		ValID: "validation-bad", TranID: order.TransactionID, AmountMinor: order.AmountMinor + 1,
		Currency: "BDT", Status: "VALID", RiskLevel: "0",
	}
	form := url.Values{"val_id": {"validation-bad"}, "tran_id": {order.TransactionID}}
	req := httptest.NewRequest(http.MethodPost, "/ipn/sslcommerz", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("mismatched validation status=%d want 409", rec.Code)
	}
	unchanged, _ := store.GetOrder("site-a", order.ID)
	if unchanged.Status != "pending" {
		t.Fatalf("mismatched validation changed order status to %q", unchanged.Status)
	}
	provider.validateErr = os.ErrDeadlineExceeded
	form.Set("val_id", "validation-outage")
	req = httptest.NewRequest(http.MethodPost, "/ipn/sslcommerz", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("provider outage status=%d want 503", rec.Code)
	}
}

func TestRiskFlagDoesNotBecomeVerified(t *testing.T) {
	srv, store, key, provider := testServer(t)
	body, _ := json.Marshal(validCreateRequest())
	create := httptest.NewRecorder()
	srv.Handler().ServeHTTP(create, signedRequest(t, key, http.MethodPost, "/v1/sites/site-a/orders", body))
	if create.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", create.Code, create.Body.String())
	}
	order, _ := store.GetOrder("site-a", validCreateRequest().OrderID)
	provider.validation = ProviderValidation{
		ValID: "risk-1", TranID: order.TransactionID, AmountMinor: order.AmountMinor,
		Currency: "BDT", Status: "VALID", RiskLevel: "1",
	}
	form := url.Values{"val_id": {"risk-1"}, "tran_id": {order.TransactionID}}
	req := httptest.NewRequest(http.MethodPost, "/ipn/sslcommerz", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("risk IPN: %d %s", rec.Code, rec.Body.String())
	}
	updated, _ := store.GetOrder("site-a", order.ID)
	if updated.Status != "risk_review" {
		t.Fatalf("risk status=%q want risk_review", updated.Status)
	}
}

func TestStoreLocksAgainstSecondProcessAndPersistsPrivateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "payment.json")
	first, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("second process store lock unexpectedly succeeded")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("database mode=%o want 600", info.Mode().Perm())
	}
	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = reopened.Close()
}

func TestAmountFormattingAndProviderGatewayURLValidation(t *testing.T) {
	if got := amountString(1005); got != "10.05" {
		t.Fatalf("amountString=%q", got)
	}
	if !validGatewayURL("https://sandbox.sslcommerz.com/gwprocess/v4/gw.php?Q=PAY", "sandbox.sslcommerz.com") {
		t.Fatal("expected sandbox gateway URL to be accepted")
	}
	for _, bad := range []string{
		"http://sandbox.sslcommerz.com/gateway",
		"https://evil.example/gateway",
		"https://user@sandbox.sslcommerz.com/gateway",
		"https://sandbox.sslcommerz.com:444/gateway",
	} {
		if validGatewayURL(bad, "sandbox.sslcommerz.com") {
			t.Fatalf("unsafe gateway URL accepted: %s", bad)
		}
	}
}

func TestReturnRedirectsToTheConfiguredPortalAndNeverSetsPaymentState(t *testing.T) {
	srv, store, key, _ := testServer(t)
	body, _ := json.Marshal(validCreateRequest())
	create := httptest.NewRecorder()
	srv.Handler().ServeHTTP(create, signedRequest(t, key, http.MethodPost, "/v1/sites/site-a/orders", body))
	if create.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", create.Code, create.Body.String())
	}
	var response SiteOrderResponse
	if err := json.Unmarshal(create.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	token := strings.TrimPrefix(response.CheckoutURL, "https://pay.example.test/checkout/")
	req := httptest.NewRequest(http.MethodGet, "/return/"+token, nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("return status=%d want 303", rec.Code)
	}
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if location.Scheme != "http" || location.Host != "192.168.254.1:7891" ||
		location.Path != "/payment/return" || location.Query().Get("order_id") != response.OrderID {
		t.Fatalf("unexpected return destination: %s", location)
	}
	order, err := store.GetOrder("site-a", response.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	if order.Status != "pending" {
		t.Fatalf("browser return changed payment state to %q", order.Status)
	}
}

func TestParseSiteReturnURLsRejectsOpenRedirectsAndAmbiguousURLs(t *testing.T) {
	valid, err := parseSiteReturnURLs("site-a=http://192.168.254.1:7891/payment/return")
	if err != nil || valid["site-a"] == "" {
		t.Fatalf("valid site URL rejected: %#v %v", valid, err)
	}
	for _, raw := range []string{
		"site-a=javascript:alert(1)",
		"site-a=https://user@example.com/return",
		"site-a=https://example.com/return?next=https://evil.example",
		"site-a=https://example.com/return#fragment",
		"site-a=https://example.com/return,site-a=https://example.org/return",
	} {
		if _, err := parseSiteReturnURLs(raw); err == nil {
			t.Fatalf("unsafe return URL accepted: %q", raw)
		}
	}
}

func TestSignedSiteRequestNonceCannotBeReplayed(t *testing.T) {
	srv, store, key, _ := testServer(t)
	body, _ := json.Marshal(validCreateRequest())
	path := "/v1/sites/site-a/orders"
	firstRequest := signedRequest(t, key, http.MethodPost, path, body)
	first := httptest.NewRecorder()
	srv.Handler().ServeHTTP(first, firstRequest)
	if first.Code != http.StatusCreated {
		t.Fatalf("first signed request status=%d body=%s", first.Code, first.Body.String())
	}
	replay := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	replay.Header = firstRequest.Header.Clone()
	second := httptest.NewRecorder()
	srv.Handler().ServeHTTP(second, replay)
	if second.Code != http.StatusUnauthorized {
		t.Fatalf("replayed signed request status=%d want 401", second.Code)
	}
	if len(store.state.Orders) != 1 {
		t.Fatalf("replayed request changed order count to %d", len(store.state.Orders))
	}
}

func TestSignedOrderStatusRecoversSuccessfulPaymentWhenIPNIsMissed(t *testing.T) {
	srv, store, key, provider := testServer(t)
	body, _ := json.Marshal(validCreateRequest())
	create := httptest.NewRecorder()
	srv.Handler().ServeHTTP(create, signedRequest(t, key, http.MethodPost, "/v1/sites/site-a/orders", body))
	if create.Code != http.StatusCreated { t.Fatalf("create order: %d %s", create.Code, create.Body.String()) }
	order, err := store.GetOrder("site-a", validCreateRequest().OrderID)
	if err != nil { t.Fatal(err) }
	if _, err := store.BeginCheckout(order.ID); err != nil { t.Fatal(err) }
	if err := store.MarkAwaitingPayment(order.ID, "session-123", provider.session.GatewayURL); err != nil { t.Fatal(err) }
	provider.queryFound = true
	provider.queryValidation = ProviderValidation{
		ValID: "recovered-validation", TranID: order.TransactionID, BankTransactionID: "BANK-TXN-123",
		AmountMinor: order.AmountMinor, Currency: "BDT", Status: "VALID", RiskLevel: "0",
	}
	path := "/v1/sites/site-a/orders/" + order.ID
	response := httptest.NewRecorder()
	srv.Handler().ServeHTTP(response, signedRequest(t, key, http.MethodGet, path, nil))
	if response.Code != http.StatusOK { t.Fatalf("status lookup: %d %s", response.Code, response.Body.String()) }
	var result SiteOrderResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil { t.Fatal(err) }
	if result.Status != "verified" || result.EventID == "" { t.Fatalf("missed IPN was not reconciled: %#v", result) }
	stored, err := store.GetOrder("site-a", order.ID)
	if err != nil { t.Fatal(err) }
	if stored.BankTransactionID != "BANK-TXN-123" || stored.ValidationID != "recovered-validation" {
		t.Fatalf("provider transaction details were not retained: %#v", stored)
	}
}

func TestSignedOrderStatusDoesNotPromotePendingOrProviderOutage(t *testing.T) {
	srv, store, key, provider := testServer(t)
	body, _ := json.Marshal(validCreateRequest())
	create := httptest.NewRecorder()
	srv.Handler().ServeHTTP(create, signedRequest(t, key, http.MethodPost, "/v1/sites/site-a/orders", body))
	if create.Code != http.StatusCreated { t.Fatalf("create order: %d %s", create.Code, create.Body.String()) }
	order, err := store.GetOrder("site-a", validCreateRequest().OrderID)
	if err != nil { t.Fatal(err) }
	if _, err := store.BeginCheckout(order.ID); err != nil { t.Fatal(err) }
	if err := store.MarkAwaitingPayment(order.ID, "session-123", provider.session.GatewayURL); err != nil { t.Fatal(err) }
	path := "/v1/sites/site-a/orders/" + order.ID
	provider.queryFound = true
	provider.queryValidation = ProviderValidation{TranID: order.TransactionID, AmountMinor: order.AmountMinor, Currency: "BDT", Status: "PENDING"}
	first := httptest.NewRecorder()
	srv.Handler().ServeHTTP(first, signedRequest(t, key, http.MethodGet, path, nil))
	stored, err := store.GetOrder("site-a", order.ID)
	if err != nil { t.Fatal(err) }
	if stored.Status != "awaiting_payment" { t.Fatalf("pending transaction changed status to %q", stored.Status) }
	provider.queryErr = context.DeadlineExceeded
	// Bypass the 15-second per-order recovery throttle to exercise the outage branch.
	srv.reconcileMu.Lock()
	srv.reconcileAt[order.ID] = time.Now().Add(-time.Minute)
	srv.reconcileMu.Unlock()
	second := httptest.NewRecorder()
	srv.Handler().ServeHTTP(second, signedRequest(t, key, http.MethodGet, path, nil))
	stored, err = store.GetOrder("site-a", order.ID)
	if err != nil { t.Fatal(err) }
	if stored.Status != "awaiting_payment" { t.Fatalf("provider outage changed status to %q", stored.Status) }
}

func createVerifiedBrokerOrder(t *testing.T, srv *Server, store *Store, key []byte, provider *fakeProvider) Order {
	t.Helper()
	body, _ := json.Marshal(validCreateRequest())
	create := httptest.NewRecorder()
	srv.Handler().ServeHTTP(create, signedRequest(t,key,http.MethodPost,"/v1/sites/site-a/orders",body))
	if create.Code != http.StatusCreated { t.Fatalf("create order: %d %s",create.Code,create.Body.String()) }
	order,err:=store.GetOrder("site-a",validCreateRequest().OrderID)
	if err!=nil {t.Fatal(err)}
	if _,err:=store.BeginCheckout(order.ID);err!=nil {t.Fatal(err)}
	if err:=store.MarkAwaitingPayment(order.ID,"session-123",provider.session.GatewayURL);err!=nil {t.Fatal(err)}
	if err:=store.ApplyValidation(ProviderValidation{ValID:"paid-val-1",TranID:order.TransactionID,BankTransactionID:"BANK-PAID-1",AmountMinor:order.AmountMinor,Currency:"BDT",Status:"VALID",RiskLevel:"0"});err!=nil {t.Fatal(err)}
	verified,err:=store.GetOrder("site-a",order.ID)
	if err!=nil {t.Fatal(err)}
	return verified
}

func TestAuthenticatedRefundEndpointStartsOneFullRefundAndIsIdempotent(t *testing.T) {
	srv,store,key,provider:=testServer(t)
	order:=createVerifiedBrokerOrder(t,srv,store,key,provider)
	provider.refundStart=RefundStartResult{Status:"success",RefundRefID:"REFUND-001",BankTransactionID:order.BankTransactionID}
	body:=[]byte(`{"remarks":"Customer request"}`)
	path:="/v1/sites/site-a/orders/"+order.ID+"/refund"
	first:=httptest.NewRecorder()
	srv.Handler().ServeHTTP(first,signedRequest(t,key,http.MethodPost,path,body))
	if first.Code!=http.StatusAccepted {t.Fatalf("refund request: %d %s",first.Code,first.Body.String())}
	stored,err:=store.GetOrder("site-a",order.ID)
	if err!=nil {t.Fatal(err)}
	if stored.RefundStatus!="processing" || stored.RefundRefID!="REFUND-001" || stored.RefundAmountMinor!=order.AmountMinor || stored.Status!="verified" {
		t.Fatalf("unexpected refund state: %#v",stored)
	}
	second:=httptest.NewRecorder()
	srv.Handler().ServeHTTP(second,signedRequest(t,key,http.MethodPost,path,body))
	if second.Code!=http.StatusAccepted {t.Fatalf("duplicate refund: %d %s",second.Code,second.Body.String())}
	if provider.refundStartCalls!=1 {t.Fatalf("provider refund API called %d times, want exactly once",provider.refundStartCalls)}
}

func TestRefundStatusQueryRevokesOrderOnlyAfterProviderConfirmsRefund(t *testing.T) {
	srv,store,key,provider:=testServer(t)
	order:=createVerifiedBrokerOrder(t,srv,store,key,provider)
	prepared,shouldStart,err:=store.PrepareFullRefund("site-a",order.ID,"Customer request")
	if err!=nil || !shouldStart {t.Fatalf("prepare refund: %#v %v %v",prepared,shouldStart,err)}
	if err:=store.RecordRefundStart("site-a",order.ID,"success","REFUND-002");err!=nil {t.Fatal(err)}
	provider.refundStatus=RefundStatusResult{Status:"refunded",RefundRefID:"REFUND-002",TransactionID:order.TransactionID,BankTransactionID:order.BankTransactionID}
	path:="/v1/sites/site-a/orders/"+order.ID
	response:=httptest.NewRecorder()
	srv.Handler().ServeHTTP(response,signedRequest(t,key,http.MethodGet,path,nil))
	if response.Code!=http.StatusOK {t.Fatalf("order lookup: %d %s",response.Code,response.Body.String())}
	var result SiteOrderResponse
	if err:=json.Unmarshal(response.Body.Bytes(),&result);err!=nil {t.Fatal(err)}
	if result.Status!="refunded" || result.RefundStatus!="refunded" || result.EventID=="" {t.Fatalf("refund not finalized: %#v",result)}
	stored,err:=store.GetOrder("site-a",order.ID)
	if err!=nil {t.Fatal(err)}
	if stored.Status!="refunded" || stored.EventID==order.EventID {t.Fatalf("refund event/status not persisted: %#v",stored)}
}

func TestRefundInitiationTimeoutReusesSameRefundTransactionID(t *testing.T) {
	srv,store,key,provider:=testServer(t)
	order:=createVerifiedBrokerOrder(t,srv,store,key,provider)
	provider.refundStartErr=context.DeadlineExceeded
	body:=[]byte(`{"remarks":"Timeout recovery"}`)
	path:="/v1/sites/site-a/orders/"+order.ID+"/refund"
	first:=httptest.NewRecorder()
	srv.Handler().ServeHTTP(first,signedRequest(t,key,http.MethodPost,path,body))
	if first.Code!=http.StatusServiceUnavailable {t.Fatalf("first refund attempt: %d %s",first.Code,first.Body.String())}
	stored,err:=store.GetOrder("site-a",order.ID)
	if err!=nil {t.Fatal(err)}
	refundTransID:=stored.RefundTransID
	if stored.RefundStatus!="unknown" || refundTransID=="" {t.Fatalf("unknown refund outcome not saved: %#v",stored)}
	provider.refundStartErr=nil
	provider.refundStart=RefundStartResult{Status:"processing",RefundRefID:"REFUND-RETRY",BankTransactionID:order.BankTransactionID}
	second:=httptest.NewRecorder()
	srv.Handler().ServeHTTP(second,signedRequest(t,key,http.MethodPost,path,body))
	if second.Code!=http.StatusAccepted {t.Fatalf("retry refund: %d %s",second.Code,second.Body.String())}
	stored,err=store.GetOrder("site-a",order.ID)
	if err!=nil {t.Fatal(err)}
	if stored.RefundTransID!=refundTransID || stored.RefundRefID!="REFUND-RETRY" {t.Fatalf("retry did not reuse same provider refund ID: %#v",stored)}
}

func createVerifiedStoreOrder(t *testing.T, store *Store) Order {
	t.Helper()
	request := validCreateRequest()
	order, _, err := store.CreateOrder("site-a", request)
	if err != nil { t.Fatal(err) }
	if _, err := store.BeginCheckout(order.ID); err != nil { t.Fatal(err) }
	if err := store.MarkAwaitingPayment(order.ID, "session-123", "https://sandbox.sslcommerz.com/gwprocess/v4/gw.php?Q=PAY"); err != nil { t.Fatal(err) }
	if err := store.ApplyValidation(ProviderValidation{
		ValID:"validation-store-1", TranID:order.TransactionID, BankTransactionID:"BANK-STORE-1",
		AmountMinor:order.AmountMinor, Currency:"BDT", Status:"VALID", RiskLevel:"0",
	}); err != nil { t.Fatal(err) }
	verified, err := store.GetOrder("site-a", order.ID)
	if err != nil { t.Fatal(err) }
	return verified
}

func TestFullRefundRequiresVerifiedPaymentAndBankReference(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "payment.json"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	request := validCreateRequest()
	pending, _, err := store.CreateOrder("site-a", request)
	if err != nil { t.Fatal(err) }
	if _, _, err := store.PrepareFullRefund("site-a", pending.ID, "Customer request"); err == nil {
		t.Fatal("pending payment was accepted for refund")
	}
	if _, err := store.BeginCheckout(pending.ID); err != nil { t.Fatal(err) }
	if err := store.MarkAwaitingPayment(pending.ID, "session-1", "https://sandbox.sslcommerz.com/gwprocess/v4/gw.php?Q=PAY"); err != nil { t.Fatal(err) }
	if err := store.ApplyValidation(ProviderValidation{ValID:"validation-no-bank",TranID:pending.TransactionID,AmountMinor:pending.AmountMinor,Currency:"BDT",Status:"VALID",RiskLevel:"0"}); err != nil { t.Fatal(err) }
	if _, _, err := store.PrepareFullRefund("site-a", pending.ID, "Customer request"); err == nil {
		t.Fatal("verified order without bank transaction reference was accepted for refund")
	}
}

func TestFullRefundIntentSurvivesRestartAndProviderConfirmation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "payment.json")
	store, err := OpenStore(path)
	if err != nil { t.Fatal(err) }
	order := createVerifiedStoreOrder(t, store)
	prepared, shouldStart, err := store.PrepareFullRefund("site-a", order.ID, "Customer requested refund")
	if err != nil || !shouldStart { t.Fatalf("prepare full refund: shouldStart=%v err=%v",shouldStart,err) }
	refundTransactionID := prepared.RefundTransID
	if !strings.HasPrefix(refundTransactionID,"OLR") || len(refundTransactionID)>30 {
		t.Fatalf("invalid stored refund transaction ID: %q",refundTransactionID)
	}
	if err := store.MarkRefundUnknown("site-a",order.ID); err != nil { t.Fatal(err) }
	if err := store.Close(); err != nil { t.Fatal(err) }
	reopened, err := OpenStore(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	recovered, shouldStart, err := reopened.PrepareFullRefund("site-a",order.ID,"Customer requested refund")
	if err != nil || !shouldStart { t.Fatalf("recover refund intent: shouldStart=%v err=%v",shouldStart,err) }
	if recovered.RefundTransID != refundTransactionID { t.Fatalf("refund transaction ID changed after restart: %q != %q",recovered.RefundTransID,refundTransactionID) }
	if err := reopened.RecordRefundStart("site-a",order.ID,"processing","REF-STORE-1"); err != nil { t.Fatal(err) }
	if err := reopened.ApplyRefundStatus("site-a",order.ID,RefundStatusResult{
		Status:"processing", RefundRefID:"REF-STORE-1", TransactionID:order.TransactionID, BankTransactionID:order.BankTransactionID,
	}); err != nil { t.Fatal(err) }
	stillProcessing, err := reopened.GetOrder("site-a",order.ID)
	if err != nil { t.Fatal(err) }
	if stillProcessing.Status!="verified" || stillProcessing.RefundStatus!="processing" {
		t.Fatalf("voucher/payment state changed before provider confirmation: %#v",stillProcessing)
	}
	if err := reopened.ApplyRefundStatus("site-a",order.ID,RefundStatusResult{
		Status:"refunded", RefundRefID:"REF-STORE-1", TransactionID:order.TransactionID, BankTransactionID:order.BankTransactionID,
	}); err != nil { t.Fatal(err) }
	completed, err := reopened.GetOrder("site-a",order.ID)
	if err != nil { t.Fatal(err) }
	if completed.Status!="refunded" || completed.RefundStatus!="refunded" || completed.EventID=="" {
		t.Fatalf("provider-confirmed refund did not persist after restart: %#v",completed)
	}
	if err := reopened.ApplyRefundStatus("site-a", order.ID, RefundStatusResult{Status:"processing", RefundRefID:"REF-STORE-1", TransactionID:order.TransactionID, BankTransactionID:order.BankTransactionID}); err == nil {
		t.Fatal("late processing response downgraded a completed refund")
	}
	if err := reopened.ApplyRefundStatus("site-a", order.ID, RefundStatusResult{Status:"cancelled", RefundRefID:"REF-STORE-1", TransactionID:order.TransactionID, BankTransactionID:order.BankTransactionID}); err == nil {
		t.Fatal("late cancelled response downgraded a completed refund")
	}
	stillCompleted, err := reopened.GetOrder("site-a", order.ID)
	if err != nil { t.Fatal(err) }
	if stillCompleted.Status != "refunded" || stillCompleted.RefundStatus != "refunded" {
		t.Fatalf("completed refund state was changed by a late provider result: %#v", stillCompleted)
	}
}

func TestCancelledRefundRequiresManualReviewAndCannotStartAnotherRefund(t *testing.T) {
	path := filepath.Join(t.TempDir(), "payment.json")
	store, err := OpenStore(path)
	if err != nil { t.Fatal(err) }
	order := createVerifiedStoreOrder(t, store)
	prepared, shouldStart, err := store.PrepareFullRefund("site-a", order.ID, "Customer request")
	if err != nil || !shouldStart { t.Fatalf("prepare refund: shouldStart=%v err=%v",shouldStart,err) }
	if !strings.HasPrefix(prepared.RefundTransID, "OLR") { t.Fatalf("refund transaction ID was not generated: %q", prepared.RefundTransID) }
	if err := store.RecordRefundStart("site-a",order.ID,"success","REF-CANCEL-1"); err != nil { t.Fatal(err) }
	if err := store.ApplyRefundStatus("site-a",order.ID,RefundStatusResult{
		Status:"cancelled",RefundRefID:"REF-CANCEL-1",TransactionID:order.TransactionID,BankTransactionID:order.BankTransactionID,
	}); err != nil { t.Fatal(err) }
	cancelled, err := store.GetOrder("site-a",order.ID)
	if err != nil { t.Fatal(err) }
	if cancelled.Status != "verified" || cancelled.RefundStatus != "cancelled" {
		t.Fatalf("cancelled refund was incorrectly treated as completed: %#v",cancelled)
	}
	if _,shouldStart,err:=store.PrepareFullRefund("site-a",order.ID,"Another attempt");err==nil || shouldStart {
		t.Fatalf("cancelled refund was automatically retried: shouldStart=%v err=%v",shouldStart,err)
	}
	_ = store.Close()
}

func TestConcurrentRefundInitiationDoesNotStartTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "payment.json")
	store, err := OpenStore(path)
	if err != nil { t.Fatal(err) }
	defer store.Close()
	order := createVerifiedStoreOrder(t, store)
	first, shouldStart, err := store.PrepareFullRefund("site-a", order.ID, "Customer request")
	if err != nil || !shouldStart { t.Fatalf("first refund prepare: shouldStart=%v err=%v", shouldStart, err) }
	second, shouldStart, err := store.PrepareFullRefund("site-a", order.ID, "Customer request")
	if err != nil { t.Fatal(err) }
	if shouldStart { t.Fatal("second concurrent request was allowed to initiate another provider refund") }
	if second.RefundTransID != first.RefundTransID { t.Fatal("concurrent refund request changed the stored refund transaction ID") }
}


func TestProviderValidationIsBoundToProviderAndAmount(t *testing.T) {
	srv, store, key, _ := testServer(t)
	bkash := &fakeProvider{}
	srv.config.Providers["bkash"] = bkash
	req := validCreateRequest()
	req.Provider = "bkash"
	body, _ := json.Marshal(req)
	create := httptest.NewRecorder()
	srv.Handler().ServeHTTP(create, signedRequest(t, key, http.MethodPost, "/v1/sites/site-a/orders", body))
	if create.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", create.Code, create.Body.String())
	}
	order, err := store.GetOrder("site-a", req.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginCheckout(order.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkAwaitingPayment(order.ID, "payment-amount-test", "https://sandbox.bka.sh/checkout"); err != nil {
		t.Fatal(err)
	}
	wrongProvider := ProviderValidation{
		Provider: "sslcommerz", ValID: "payment-amount-test", TranID: order.TransactionID,
		AmountMinor: order.AmountMinor, Currency: "BDT", Status: "VALID",
	}
	if err := store.ApplyValidation(wrongProvider); err == nil {
		t.Fatal("a different provider's transaction was accepted for the bKash order")
	}
	wrongAmount := ProviderValidation{
		Provider: "bkash", ValID: "payment-amount-test", TranID: order.TransactionID,
		AmountMinor: order.AmountMinor + 1, Currency: "BDT", Status: "VALID",
	}
	if err := store.ApplyValidation(wrongAmount); err == nil {
		t.Fatal("a mismatched bKash amount was accepted")
	}
	unchanged, err := store.GetOrder("site-a", order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.Status != "awaiting_payment" {
		t.Fatalf("rejected validation changed status to %q", unchanged.Status)
	}
}

func TestProviderRegistryRoutesBKashOrderAndRejectsUnavailableProvider(t *testing.T) {
	srv, store, key, _ := testServer(t)
	bkash := &fakeProvider{session: ProviderSession{
		SessionKey: "bkash-payment-123", GatewayURL: "https://sandbox.bka.sh/checkout/payment-123",
	}}
	srv.config.Providers["bkash"] = bkash

	req := validCreateRequest()
	req.Provider = "bkash"
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	create := httptest.NewRecorder()
	srv.Handler().ServeHTTP(create, signedRequest(t, key, http.MethodPost, "/v1/sites/site-a/orders", body))
	if create.Code != http.StatusCreated {
		t.Fatalf("bKash order create status=%d body=%s", create.Code, create.Body.String())
	}
	var response SiteOrderResponse
	if err := json.Unmarshal(create.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Provider != "bkash" || response.Status != "pending" {
		t.Fatalf("bKash provider was not retained in the order: %#v", response)
	}

	order, err := store.GetOrder("site-a", response.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	if order.Provider != "bkash" {
		t.Fatalf("stored provider=%q want bkash", order.Provider)
	}
	if _, err := store.BeginCheckout(order.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkAwaitingPayment(order.ID, "bkash-payment-123", bkash.session.GatewayURL); err != nil {
		t.Fatal(err)
	}
	bkash.queryFound = true
	bkash.queryValidation = ProviderValidation{
		Provider: "bkash", ValID: "bkash-payment-123", TranID: order.TransactionID,
		BankTransactionID: "BKASH-TRX-123", AmountMinor: order.AmountMinor,
		Currency: "BDT", Status: "VALID", RiskLevel: "0",
	}
	statusPath := "/v1/sites/site-a/orders/" + order.ID
	status := httptest.NewRecorder()
	srv.Handler().ServeHTTP(status, signedRequest(t, key, http.MethodGet, statusPath, nil))
	if status.Code != http.StatusOK {
		t.Fatalf("bKash status reconciliation returned %d: %s", status.Code, status.Body.String())
	}
	stored, err := store.GetOrder("site-a", order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Provider != "bkash" || stored.Status != "verified" || stored.BankTransactionID != "BKASH-TRX-123" {
		t.Fatalf("bKash provider reconciliation was not isolated to its order: %#v", stored)
	}

	unsupported := req
	unsupported.Provider = "nagad"
	unsupported.OrderID = strings.Repeat("b", 32)
	badBody, _ := json.Marshal(unsupported)
	bad := httptest.NewRecorder()
	srv.Handler().ServeHTTP(bad, signedRequest(t, key, http.MethodPost, "/v1/sites/site-a/orders", badBody))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("unimplemented Nagad provider status=%d want 400", bad.Code)
	}
}


func TestHealthDoesNotExposeProviderConfiguration(t *testing.T) {
	srv, _, _, _ := testServer(t)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("health status=%d body=%s", rec.Code, rec.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["status"] != "ok" {
		t.Fatalf("unexpected health response: %#v", response)
	}
	if _, exists := response["providers"]; exists {
		t.Fatalf("public health endpoint exposed configured providers: %#v", response)
	}
}

func TestConfiguredProvidersRequireSiteSignature(t *testing.T) {
	srv, _, key, _ := testServer(t)
	path := "/v1/sites/site-a/providers"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, signedRequest(t, key, http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("signed provider request status=%d body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		Status string `json:"status"`
		Providers []string `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Status != "ok" || len(response.Providers) != 1 || response.Providers[0] != "sslcommerz" {
		t.Fatalf("unexpected signed provider response: %#v", response)
	}
	unsigned := httptest.NewRecorder()
	srv.Handler().ServeHTTP(unsigned, httptest.NewRequest(http.MethodGet, path, nil))
	if unsigned.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned provider request status=%d want 401", unsigned.Code)
	}
	wrongSite := httptest.NewRecorder()
	srv.Handler().ServeHTTP(wrongSite, signedRequest(t, key, http.MethodGet, "/v1/sites/other/providers", nil))
	if wrongSite.Code != http.StatusUnauthorized {
		t.Fatalf("wrong-site provider request status=%d want 401", wrongSite.Code)
	}
}

func TestManualPaymentArchiveBackupRequiresSiteSignatureAndStoresEncryptedSnapshots(t *testing.T) {
	srv, _, key, _ := testServer(t)
	srv.config.ArchiveDir = filepath.Join(t.TempDir(), "archive-backups")
	handler := srv.Handler()

	makeEnvelope := func(created time.Time, fill byte) archiveBackupEnvelope {
		ciphertext := bytes.Repeat([]byte{fill}, 128)
		hash := sha256.Sum256(ciphertext)
		nonce := bytes.Repeat([]byte{fill}, 12)
		return archiveBackupEnvelope{
			Version: 1, Algorithm: "AES-256-GCM", SiteID: "site-a",
			SnapshotID: hex.EncodeToString(hash[:]), CreatedAt: created.UTC(),
			Nonce: base64.RawStdEncoding.EncodeToString(nonce),
			Ciphertext: base64.RawStdEncoding.EncodeToString(ciphertext),
			CiphertextSHA256: hex.EncodeToString(hash[:]),
		}
	}
	first := makeEnvelope(time.Now().UTC(), 0x51)
	body, err := json.Marshal(first)
	if err != nil { t.Fatal(err) }
	put := signedRequest(t, key, http.MethodPut, "/v1/sites/site-a/archives/manual-payment/latest", body)
	putRec := httptest.NewRecorder()
	handler.ServeHTTP(putRec, put)
	if putRec.Code != http.StatusCreated {
		t.Fatalf("signed archive PUT status=%d body=%s", putRec.Code, putRec.Body.String())
	}
	var receipt archiveBackupReceipt
	if err := json.Unmarshal(putRec.Body.Bytes(), &receipt); err != nil || receipt.SnapshotID != first.SnapshotID || receipt.RetainedSnapshots != 1 {
		t.Fatalf("unexpected archive backup receipt: %#v err=%v", receipt, err)
	}

	second := makeEnvelope(time.Now().UTC().Add(time.Second), 0x52)
	body, _ = json.Marshal(second)
	put = signedRequest(t, key, http.MethodPut, "/v1/sites/site-a/archives/manual-payment/latest", body)
	putRec = httptest.NewRecorder()
	handler.ServeHTTP(putRec, put)
	if putRec.Code != http.StatusCreated {
		t.Fatalf("second signed archive PUT status=%d body=%s", putRec.Code, putRec.Body.String())
	}

	get := signedRequest(t, key, http.MethodGet, "/v1/sites/site-a/archives/manual-payment/latest", nil)
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, get)
	if getRec.Code != http.StatusOK {
		t.Fatalf("signed archive GET status=%d body=%s", getRec.Code, getRec.Body.String())
	}
	var loaded archiveBackupEnvelope
	if err := json.Unmarshal(getRec.Body.Bytes(), &loaded); err != nil || loaded.SnapshotID != second.SnapshotID {
		t.Fatalf("latest archive backup = %#v err=%v; want second snapshot", loaded, err)
	}

	dir, err := archiveBackupSiteDirectory(srv.config.ArchiveDir, "site-a")
	if err != nil { t.Fatal(err) }
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("stored archive snapshots=%d err=%v; want 2", len(entries), err)
	}
	info, err := os.Stat(filepath.Join(dir, entries[0].Name()))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("archive snapshot mode=%v err=%v; want 0600", info, err)
	}

	unauthorized := httptest.NewRequest(http.MethodGet, "/v1/sites/site-a/archives/manual-payment/latest", nil)
	unauthorizedRec := httptest.NewRecorder()
	handler.ServeHTTP(unauthorizedRec, unauthorized)
	if unauthorizedRec.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned archive GET status=%d want 401", unauthorizedRec.Code)
	}
}

func TestManualPaymentArchiveBackupRejectsTamperedCiphertext(t *testing.T) {
	srv, _, key, _ := testServer(t)
	srv.config.ArchiveDir = filepath.Join(t.TempDir(), "archive-backups")
	ciphertext := bytes.Repeat([]byte{0x61}, 64)
	hash := sha256.Sum256(ciphertext)
	envelope := archiveBackupEnvelope{
		Version: 1, Algorithm: "AES-256-GCM", SiteID: "site-a",
		SnapshotID: hex.EncodeToString(hash[:]), CreatedAt: time.Now().UTC(),
		Nonce: base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{0x11}, 12)),
		Ciphertext: base64.RawStdEncoding.EncodeToString(ciphertext),
		CiphertextSHA256: strings.Repeat("0", 64),
	}
	body, _ := json.Marshal(envelope)
	req := signedRequest(t, key, http.MethodPut, "/v1/sites/site-a/archives/manual-payment/latest", body)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("tampered archive backup status=%d want 400", rec.Code)
	}
}
