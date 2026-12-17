package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPaymentBrokerClientSignsRequestsAndChecksOrderBinding(t *testing.T) {
	key := bytes.Repeat([]byte{0x31}, 32)
	order := PaymentOrder{
		ID: strings.Repeat("a", 32), Provider: "sslcommerz", Plan: "wifi-1h",
		AmountMinor: 5000, Currency: "BDT",
		VoucherSpec: &PaymentVoucherSpec{DurationMinutes: 60, MaxDevices: 1},
	}
	token := strings.Repeat("b", 43)
	eventID := strings.Repeat("c", 43)
	serverURL := ""
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		timestamp := r.Header.Get("X-OpenLink-Timestamp")
		nonce := r.Header.Get("X-OpenLink-Nonce")
		signature, err := hex.DecodeString(r.Header.Get("X-OpenLink-Signature"))
		if err != nil || len(signature) != sha256.Size || len(nonce) != 32 {
			t.Errorf("missing or malformed signed headers: nonce=%q signature=%q", nonce, r.Header.Get("X-OpenLink-Signature"))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if _, err := fmt.Sscanf(timestamp, "%d", new(int64)); err != nil {
			t.Errorf("invalid timestamp: %q", timestamp)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read signed body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bodyHash := sha256.Sum256(body)
		canonical := strings.Join([]string{timestamp, nonce, r.Method, r.URL.EscapedPath(), hex.EncodeToString(bodyHash[:])}, "\n")
		mac := hmac.New(sha256.New, key)
		_, _ = mac.Write([]byte(canonical))
		if !hmac.Equal(signature, mac.Sum(nil)) {
			t.Errorf("request signature does not match broker canonical format: %s", canonical)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			var request brokerOrderRequest
			if err := json.Unmarshal(body, &request); err != nil {
				t.Errorf("decode order request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if request.OrderID != order.ID || request.Provider != order.Provider || request.AmountMinor != order.AmountMinor || request.Currency != order.Currency || request.VoucherSpec.DurationMinutes != 60 {
				t.Errorf("unexpected local order payload: %#v", request)
				w.WriteHeader(http.StatusConflict)
				return
			}
			_ = json.NewEncoder(w).Encode(brokerOrderResponse{
				OrderID: order.ID, Provider: order.Provider, Plan: order.Plan, AmountMinor: order.AmountMinor, Currency: "BDT",
				Status: "pending", TransactionID: "OL0123456789ABCDEF0123456789",
				CheckoutURL: serverURL + "/checkout/" + token,
			})
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/sites/mir3-lab/providers" {
			_ = json.NewEncoder(w).Encode(brokerProviderListResponse{Status: "ok", Providers: []string{"aamarpay", "bkash", "paystation", "portpos", "shurjopay", "sslcommerz"}})
			return
		}
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(brokerOrderResponse{
				OrderID: order.ID, Provider: order.Provider, Plan: order.Plan, AmountMinor: order.AmountMinor, Currency: "BDT",
				Status: "verified", TransactionID: "OL0123456789ABCDEF0123456789", EventID: eventID, PaymentChannel: "Nagad",
			})
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	defer server.Close()
	serverURL = server.URL
	client := &paymentBrokerClient{baseURL: server.URL, siteID: "mir3-lab", key: key, client: server.Client()}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	providers, err := client.configuredProviders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 6 || providers[0] != "aamarpay" || providers[1] != "bkash" || providers[2] != "paystation" || providers[3] != "portpos" || providers[4] != "shurjopay" || providers[5] != "sslcommerz" {
		t.Fatalf("unexpected provider capability list: %#v", providers)
	}
	created, err := client.createOrder(ctx, order)
	if err != nil {
		t.Fatal(err)
	}
	if created.CheckoutURL != server.URL+"/checkout/"+token || created.Status != "pending" {
		t.Fatalf("unexpected create result: %#v", created)
	}
	status, err := client.getOrder(ctx, order)
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != "verified" || status.EventID != eventID || status.PaymentChannel != "Nagad" {
		t.Fatalf("unexpected status result: %#v", status)
	}
}

func TestBrokerProviderListRejectsUnknownAndDuplicateProviders(t *testing.T) {
	key := bytes.Repeat([]byte{0x32}, 32)
	for name, payload := range map[string]string{
		"unknown provider":   `{"status":"ok","providers":["sslcommerz","nagad"]}`,
		"duplicate provider": `{"status":"ok","providers":["bkash","bkash"]}`,
		"bad status":         `{"status":"down","providers":["sslcommerz"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, payload)
			}))
			defer server.Close()
			client := &paymentBrokerClient{baseURL: server.URL, siteID: "mir3-lab", key: key, client: server.Client()}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if _, err := client.configuredProviders(ctx); err == nil {
				t.Fatal("invalid provider capability response was accepted")
			}
		})
	}
}

func TestBrokerProviderListAcceptsEmptyProviderSet(t *testing.T) {
	key := bytes.Repeat([]byte{0x33}, 32)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":"ok","providers":[]}`)
	}))
	defer server.Close()
	client := &paymentBrokerClient{baseURL: server.URL, siteID: "mir3-lab", key: key, client: server.Client()}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	providers, err := client.configuredProviders(ctx)
	if err != nil {
		t.Fatalf("empty configured provider set should be valid: %v", err)
	}
	if len(providers) != 0 {
		t.Fatalf("empty configured provider set returned %#v", providers)
	}
}

func TestValidBrokerCheckoutURLRejectsForeignAndMalformedURLs(t *testing.T) {
	base := "https://pay.example.test"
	valid := base + "/checkout/" + strings.Repeat("a", 43)
	if !validBrokerCheckoutURL(base, valid) {
		t.Fatal("expected broker-hosted checkout URL to be accepted")
	}
	for _, candidate := range []string{
		"http://pay.example.test/checkout/" + strings.Repeat("a", 43),
		"https://evil.example/checkout/" + strings.Repeat("a", 43),
		base + "/checkout/short",
		base + "/checkout/" + strings.Repeat("a", 43) + "?redirect=https://evil.example",
	} {
		if validBrokerCheckoutURL(base, candidate) {
			t.Fatalf("invalid checkout URL accepted: %s", candidate)
		}
	}
}

func TestAdminPaymentBrokerConfigRequiresHTTPSAndNeverReturnsKey(t *testing.T) {
	oldPath := paymentBrokerConfigPath
	paymentBrokerConfigPath = filepath.Join(t.TempDir(), "etc", "openlink", "payment-broker.json")
	defer func() { paymentBrokerConfigPath = oldPath }()
	key := strings.Repeat("ab", 32)
	get := httptest.NewRequest(http.MethodGet, "/admin/payments/broker-config", nil)
	getRec := httptest.NewRecorder()
	adminPaymentBrokerConfigHandler(getRec, get)
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), `"configured":false`) {
		t.Fatalf("initial GET returned %d: %s", getRec.Code, getRec.Body.String())
	}
	body := `{"url":"https://pay.example.test","site_id":"mir3-lab","site_key_hex":"` + key + `"}`
	httpPost := httptest.NewRequest(http.MethodPost, "/admin/payments/broker-config", strings.NewReader(body))
	httpRec := httptest.NewRecorder()
	adminPaymentBrokerConfigHandler(httpRec, httpPost)
	if httpRec.Code != http.StatusForbidden {
		t.Fatalf("plaintext POST status=%d want 403", httpRec.Code)
	}
	httpsPost := httptest.NewRequest(http.MethodPost, "/admin/payments/broker-config", strings.NewReader(body))
	httpsPost.TLS = &tls.ConnectionState{Version: tls.VersionTLS13}
	httpsPost.Header.Set("Origin", "https://"+httpsPost.Host)
	httpsRec := httptest.NewRecorder()
	adminPaymentBrokerConfigHandler(httpsRec, httpsPost)
	if httpsRec.Code != http.StatusNoContent {
		t.Fatalf("HTTPS POST status=%d body=%s", httpsRec.Code, httpsRec.Body.String())
	}
	info, err := os.Stat(paymentBrokerConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("broker config mode=%o want 600", info.Mode().Perm())
	}
	get = httptest.NewRequest(http.MethodGet, "/admin/payments/broker-config", nil)
	getRec = httptest.NewRecorder()
	adminPaymentBrokerConfigHandler(getRec, get)
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), `"configured":true`) ||
		!strings.Contains(getRec.Body.String(), "mir3-lab") || strings.Contains(getRec.Body.String(), key) {
		t.Fatalf("GET leaked a secret or returned invalid config: %d %s", getRec.Code, getRec.Body.String())
	}
	client, err := loadPaymentBrokerClient()
	if err != nil {
		t.Fatal(err)
	}
	if client.siteID != "mir3-lab" || hex.EncodeToString(client.key) != key {
		t.Fatal("saved broker config did not load exactly")
	}
}

func TestAdminPaymentBrokerConfigRejectsNonHTTPSAndBadKeys(t *testing.T) {
	oldPath := paymentBrokerConfigPath
	paymentBrokerConfigPath = filepath.Join(t.TempDir(), "payment-broker.json")
	defer func() { paymentBrokerConfigPath = oldPath }()
	for _, body := range []string{
		`{"url":"http://pay.example.test","site_id":"mir3-lab","site_key_hex":"` + strings.Repeat("aa", 32) + `"}`,
		`{"url":"https://pay.example.test/path","site_id":"mir3-lab","site_key_hex":"` + strings.Repeat("aa", 32) + `"}`,
		`{"url":"https://pay.example.test","site_id":"mir3-lab","site_key_hex":"not-hex"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/admin/payments/broker-config", strings.NewReader(body))
		req.TLS = &tls.ConnectionState{Version: tls.VersionTLS13}
		req.Header.Set("Origin", "https://"+req.Host)
		rec := httptest.NewRecorder()
		adminPaymentBrokerConfigHandler(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid config POST status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
}

func TestAdminPaymentBrokerConfigPreservesExistingWriteOnlyKey(t *testing.T) {
	oldPath := paymentBrokerConfigPath
	paymentBrokerConfigPath = filepath.Join(t.TempDir(), "etc", "openlink", "payment-broker.json")
	defer func() { paymentBrokerConfigPath = oldPath }()
	key := strings.Repeat("cd", 32)
	initial := `{"url":"https://old.example.test","site_id":"mir3-lab","site_key_hex":"` + key + `"}`
	first := httptest.NewRequest(http.MethodPost, "/admin/payments/broker-config", strings.NewReader(initial))
	first.TLS = &tls.ConnectionState{Version: tls.VersionTLS13}
	first.Header.Set("Origin", "https://"+first.Host)
	firstRec := httptest.NewRecorder()
	adminPaymentBrokerConfigHandler(firstRec, first)
	if firstRec.Code != http.StatusNoContent {
		t.Fatalf("initial configuration returned %d: %s", firstRec.Code, firstRec.Body.String())
	}

	update := `{"url":"https://new.example.test","site_id":"mir3-lab","site_key_hex":""}`
	req := httptest.NewRequest(http.MethodPost, "/admin/payments/broker-config", strings.NewReader(update))
	req.TLS = &tls.ConnectionState{Version: tls.VersionTLS13}
	req.Header.Set("Origin", "https://"+req.Host)
	rec := httptest.NewRecorder()
	adminPaymentBrokerConfigHandler(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("blank-key update returned %d: %s", rec.Code, rec.Body.String())
	}
	client, err := loadPaymentBrokerClient()
	if err != nil {
		t.Fatal(err)
	}
	defer zeroPaymentBrokerBytes(client.key)
	if client.baseURL != "https://new.example.test" || hex.EncodeToString(client.key) != key {
		t.Fatal("broker update did not preserve the existing write-only key")
	}
}

func TestAdminPaymentBrokerConfigRejectsCrossOriginHTTPS(t *testing.T) {
	oldPath := paymentBrokerConfigPath
	paymentBrokerConfigPath = filepath.Join(t.TempDir(), "payment-broker.json")
	defer func() { paymentBrokerConfigPath = oldPath }()
	body := `{"url":"https://pay.example.test","site_id":"mir3-lab","site_key_hex":"` + strings.Repeat("ef", 32) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/admin/payments/broker-config", strings.NewReader(body))
	req.TLS = &tls.ConnectionState{Version: tls.VersionTLS13}
	req.Header.Set("Origin", "https://attacker.example.test")
	rec := httptest.NewRecorder()
	adminPaymentBrokerConfigHandler(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin HTTPS POST status=%d want 403", rec.Code)
	}
}
