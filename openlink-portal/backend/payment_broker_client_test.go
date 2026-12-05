package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
		body := make([]byte, r.ContentLength)
		if len(body) > 0 {
			if _, err := r.Body.Read(body); err != nil && len(body) > 0 {
				t.Errorf("read signed body: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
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
			if request.OrderID != order.ID || request.AmountMinor != order.AmountMinor || request.Currency != order.Currency || request.VoucherSpec.DurationMinutes != 60 {
				t.Errorf("unexpected local order payload: %#v", request)
				w.WriteHeader(http.StatusConflict)
				return
			}
			_ = json.NewEncoder(w).Encode(brokerOrderResponse{
				OrderID: order.ID, Plan: order.Plan, AmountMinor: order.AmountMinor, Currency: "BDT",
				Status: "pending", TransactionID: "OL0123456789ABCDEF0123456789",
				CheckoutURL: server.URL + "/checkout/" + token,
			})
			return
		}
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(brokerOrderResponse{
				OrderID: order.ID, Plan: order.Plan, AmountMinor: order.AmountMinor, Currency: "BDT",
				Status: "verified", TransactionID: "OL0123456789ABCDEF0123456789", EventID: eventID,
			})
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	defer server.Close()
	client := &paymentBrokerClient{baseURL: server.URL, siteID: "mir3-lab", key: key, client: server.Client()}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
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
	if status.Status != "verified" || status.EventID != eventID {
		t.Fatalf("unexpected status result: %#v", status)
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
