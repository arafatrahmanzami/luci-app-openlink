package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxRequestBytes = 16 * 1024
	minAmountMinor  = int64(1000)      // SSLCOMMERZ documented minimum: BDT 10.00.
	maxAmountMinor  = int64(50000000)  // SSLCOMMERZ documented maximum: BDT 500,000.00.
)

type PaymentGateway interface {
	CreateSession(context.Context, Order, Customer, string) (ProviderSession, error)
	ValidateTransaction(context.Context, string) (ProviderValidation, error)
	QueryTransaction(context.Context, string) (ProviderValidation, bool, error)
	StartRefund(context.Context, Order, string, int64, string) (RefundStartResult, error)
	QueryRefund(context.Context, string) (RefundStatusResult, error)
}

type Config struct {
	ListenAddr  string
	PublicURL   string
	StorePath   string
	TLSCertFile string
	TLSKeyFile  string
	SiteKeys       map[string][]byte
	SiteReturnURLs map[string]string
	Provider       PaymentGateway
}

type VoucherSpec struct {
	Name              string `json:"name,omitempty"`
	DurationMinutes   int    `json:"duration_minutes"`
	DataLimitMB       int    `json:"data_limit_mb"`
	UploadLimitKbit   int    `json:"upload_limit_kbit"`
	DownloadLimitKbit int    `json:"download_limit_kbit"`
	Reusable          bool   `json:"reusable"`
	MaxDevices        int    `json:"max_devices"`
}

type CreateOrderRequest struct {
	OrderID    string      `json:"order_id"`
	Plan       string      `json:"plan"`
	AmountMinor int64      `json:"amount_minor"`
	Currency   string      `json:"currency"`
	VoucherSpec VoucherSpec `json:"voucher_spec"`
}

type Customer struct {
	Name     string
	Email    string
	Phone    string
	Address  string
	City     string
	Postcode string
}

type Order struct {
	ID               string      `json:"id"`
	SiteID           string      `json:"site_id"`
	Plan             string      `json:"plan"`
	AmountMinor      int64       `json:"amount_minor"`
	Currency         string      `json:"currency"`
	VoucherSpec      VoucherSpec `json:"voucher_spec"`
	TransactionID    string      `json:"transaction_id"`
	EventID          string      `json:"event_id,omitempty"`
	CheckoutTokenHash string     `json:"-"`
	Status           string      `json:"status"`
	SessionKey       string      `json:"-"`
	GatewayURL       string      `json:"-"`
	ValidationID     string      `json:"validation_id,omitempty"`
	BankTransactionID string     `json:"bank_transaction_id,omitempty"`
	RefundTransID string          `json:"refund_transaction_id,omitempty"`
	RefundRefID string            `json:"refund_reference_id,omitempty"`
	RefundAmountMinor int64       `json:"refund_amount_minor,omitempty"`
	RefundRemarks string          `json:"refund_remarks,omitempty"`
	RefundStatus string           `json:"refund_status,omitempty"`
	RiskLevel        string      `json:"risk_level,omitempty"`
	CreatedAt        time.Time   `json:"created_at"`
	UpdatedAt        time.Time   `json:"updated_at"`
}

type SiteOrderResponse struct {
	OrderID        string    `json:"order_id"`
	Plan           string    `json:"plan"`
	AmountMinor    int64     `json:"amount_minor"`
	Currency       string    `json:"currency"`
	Status         string    `json:"status"`
	TransactionID  string    `json:"transaction_id"`
	EventID        string    `json:"event_id,omitempty"`
	RefundStatus   string    `json:"refund_status,omitempty"`
	RefundAmountMinor int64 `json:"refund_amount_minor,omitempty"`
	CheckoutURL    string    `json:"checkout_url,omitempty"`
	ValidationID   string    `json:"validation_id,omitempty"`
	RiskLevel      string    `json:"risk_level,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type Server struct {
	config       Config
	store        *Store
	nonceMu      sync.Mutex
	nonces       map[string]time.Time
	reconcileMu  sync.Mutex
	reconcileAt  map[string]time.Time
}

func NewServer(cfg Config, store *Store) (*Server, error) {
	if store == nil || cfg.Provider == nil {
		return nil, errors.New("payment broker requires a store and provider")
	}
	u, err := url.Parse(cfg.PublicURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("PUBLIC_URL must be an HTTPS origin or base path without credentials, query or fragment")
	}
	if cfg.ListenAddr == "" || len(cfg.SiteKeys) == 0 {
		return nil, errors.New("listen address and at least one site key are required")
	}
	for site := range cfg.SiteKeys {
		if cfg.SiteReturnURLs[site] == "" {
			return nil, fmt.Errorf("a return URL is required for site %q", site)
		}
	}
	return &Server{config: cfg, store: store, nonces: make(map[string]time.Time), reconcileAt: make(map[string]time.Time)}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("POST /v1/sites/{site}/orders", s.createOrder)
	mux.HandleFunc("GET /v1/sites/{site}/orders/{id}", s.getOrder)
	mux.HandleFunc("POST /v1/sites/{site}/orders/{id}/refund", s.refundOrder)
	mux.HandleFunc("GET /checkout/{token}", s.checkoutPage)
	mux.HandleFunc("POST /checkout/{token}/start", s.startCheckout)
	mux.HandleFunc("GET /checkout/{token}/status", s.checkoutStatus)
	mux.HandleFunc("POST /ipn/sslcommerz", s.ipn)
	mux.HandleFunc("GET /return/{token}", s.returnPage)
	mux.HandleFunc("POST /return/{token}", s.returnPage)
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (s *Server) readBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return nil, false
	}
	return body, true
}

func (s *Server) authenticateSite(r *http.Request, site string, body []byte) bool {
	if r.URL.RawQuery != "" {
		return false
	}
	key := s.config.SiteKeys[site]
	if len(key) < 32 {
		return false
	}
	ts := r.Header.Get("X-OpenLink-Timestamp")
	nonce := r.Header.Get("X-OpenLink-Nonce")
	signature := r.Header.Get("X-OpenLink-Signature")
	seconds, err := strconv.ParseInt(ts, 10, 64)
	now := time.Now()
	signedAt := time.Unix(seconds, 0)
	if err != nil || now.Sub(signedAt) > 3*time.Minute || signedAt.Sub(now) > 3*time.Minute {
		return false
	}
	if len(nonce) < 24 || len(nonce) > 96 || !isToken(nonce) || len(signature) != 64 {
		return false
	}
	provided, err := hex.DecodeString(signature)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(body)
	message := strings.Join([]string{ts, nonce, r.Method, r.URL.EscapedPath(), hex.EncodeToString(sum[:])}, "\n")
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(message))
	if !hmac.Equal(provided, mac.Sum(nil)) {
		return false
	}

	// Reject replayed signed requests, including duplicates inside the
	// timestamp acceptance window. Fail closed if the bounded cache is full.
	cacheKey := site + ":" + nonce
	s.nonceMu.Lock()
	defer s.nonceMu.Unlock()
	for existing, expires := range s.nonces {
		if !now.Before(expires) {
			delete(s.nonces, existing)
		}
	}
	if _, exists := s.nonces[cacheKey]; exists {
		return false
	}
	if len(s.nonces) >= 50000 {
		return false
	}
	s.nonces[cacheKey] = signedAt.Add(3 * time.Minute)
	return true
}

// SignSiteRequest is shared by the OpenLink router client and broker tests.
// The key is a site-specific 32-byte-or-longer random secret, never a merchant key.
func SignSiteRequest(key []byte, timestamp, nonce, method, path string, body []byte) string {
	sum := sha256.Sum256(body)
	message := strings.Join([]string{timestamp, nonce, method, path, hex.EncodeToString(sum[:])}, "\n")
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

func isToken(v string) bool {
	if len(v) == 0 {
		return false
	}
	for _, c := range v {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' ) {
			return false
		}
	}
	return true
}

func validateCreateRequest(req CreateOrderRequest) error {
	if len(req.OrderID) != 32 {
		return errors.New("invalid order ID")
	}
	if _, err := hex.DecodeString(req.OrderID); err != nil || strings.ToLower(req.OrderID) != req.OrderID {
		return errors.New("invalid order ID")
	}
	if !isToken(req.Plan) || len(req.Plan) > 64 || req.AmountMinor < minAmountMinor || req.AmountMinor > maxAmountMinor || req.Currency != "BDT" {
		return errors.New("invalid plan, amount or currency")
	}
	v := req.VoucherSpec
	if len(v.Name) > 128 || v.DurationMinutes < 1 || v.DataLimitMB < 0 || v.UploadLimitKbit < 0 || v.DownloadLimitKbit < 0 {
		return errors.New("invalid voucher terms")
	}
	if v.MaxDevices == 0 {
		v.MaxDevices = 1
	}
	if v.MaxDevices < 1 || v.MaxDevices > 16 || (!v.Reusable && v.MaxDevices != 1) {
		return errors.New("invalid voucher device policy")
	}
	return nil
}

func (s *Server) createOrder(w http.ResponseWriter, r *http.Request) {
	site := r.PathValue("site")
	body, ok := s.readBody(w, r)
	if !ok {
		return
	}
	if !s.authenticateSite(r, site, body) {
		http.Error(w, "unauthorized site request", http.StatusUnauthorized)
		return
	}
	var req CreateOrderRequest
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "invalid order request", http.StatusBadRequest)
		return
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "invalid trailing order data", http.StatusBadRequest)
		return
	}
	if err := validateCreateRequest(req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	order, token, err := s.store.CreateOrder(site, req)
	if err != nil {
		http.Error(w, "order could not be stored", http.StatusInternalServerError)
		return
	}
	resp := SiteOrderResponse{
		OrderID: order.ID, Plan: order.Plan, AmountMinor: order.AmountMinor,
		Currency: order.Currency, Status: order.Status, TransactionID: order.TransactionID, EventID: order.EventID,
		RefundStatus: order.RefundStatus, RefundAmountMinor: order.RefundAmountMinor,
		CheckoutURL: strings.TrimRight(s.config.PublicURL, "/") + "/checkout/" + token,
		ValidationID: order.ValidationID, RiskLevel: order.RiskLevel,
		CreatedAt: order.CreatedAt, UpdatedAt: order.UpdatedAt,
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) shouldReconcileOrder(orderID string, now time.Time) bool {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	for id, last := range s.reconcileAt {
		if now.Sub(last) > 5*time.Minute {
			delete(s.reconcileAt, id)
		}
	}
	if last, ok := s.reconcileAt[orderID]; ok && now.Sub(last) < 15*time.Second {
		return false
	}
	if len(s.reconcileAt) >= 20000 {
		return false
	}
	s.reconcileAt[orderID] = now
	return true
}

func (s *Server) getOrder(w http.ResponseWriter, r *http.Request) {
	site, id := r.PathValue("site"), r.PathValue("id")
	if !s.authenticateSite(r, site, nil) {
		http.Error(w, "unauthorized site request", http.StatusUnauthorized)
		return
	}
	order, err := s.store.GetOrder(site, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	// Recover a completed transaction when the provider IPN was delayed or lost.
	// This is triggered by a signed router status request, not by a background poller.
	if (order.Status == "initiating" || order.Status == "awaiting_payment" || order.Status == "initiation_unknown") &&
		s.shouldReconcileOrder(order.ID, time.Now()) {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		validation, found, queryErr := s.config.Provider.QueryTransaction(ctx, order.TransactionID)
		cancel()
		if queryErr != nil {
			log.Printf("SSLCOMMERZ transaction reconciliation unavailable: order=%s: %v", order.ID, queryErr)
		} else if found && validation.Status != "PENDING" {
			if applyErr := s.store.ApplyValidation(validation); applyErr != nil {
				log.Printf("SSLCOMMERZ transaction reconciliation rejected: order=%s: %v", order.ID, applyErr)
			} else {
				order, _ = s.store.GetOrder(site, id)
			}
		}
	}
	if order.RefundStatus == "processing" && order.RefundRefID != "" && s.shouldReconcileOrder("refund:"+order.ID, time.Now()) {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		refundStatus, queryErr := s.config.Provider.QueryRefund(ctx, order.RefundRefID)
		cancel()
		if queryErr != nil {
			log.Printf("SSLCOMMERZ refund reconciliation unavailable: order=%s: %v", order.ID, queryErr)
		} else if applyErr := s.store.ApplyRefundStatus(site, id, refundStatus); applyErr != nil {
			log.Printf("SSLCOMMERZ refund reconciliation rejected: order=%s: %v", order.ID, applyErr)
		} else {
			order, _ = s.store.GetOrder(site, id)
		}
	}
	writeJSON(w, http.StatusOK, SiteOrderResponse{
		OrderID: order.ID, Plan: order.Plan, AmountMinor: order.AmountMinor,
		Currency: order.Currency, Status: order.Status, TransactionID: order.TransactionID, EventID: order.EventID,
		RefundStatus: order.RefundStatus, RefundAmountMinor: order.RefundAmountMinor,
		ValidationID: order.ValidationID, RiskLevel: order.RiskLevel,
		CreatedAt: order.CreatedAt, UpdatedAt: order.UpdatedAt,
	})
}

var checkoutPageTemplate = template.Must(template.New("checkout").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>OpenLink secure checkout</title>
<style>
body{font-family:system-ui,sans-serif;background:#f4f6f8;margin:0;padding:24px;color:#18212b}
main{max-width:460px;margin:6vh auto;background:white;padding:28px;border-radius:14px;box-shadow:0 8px 30px #0001}
h1{font-size:1.45rem;margin-top:0}label{display:block;margin:14px 0 5px;font-size:.9rem}
input{box-sizing:border-box;width:100%;padding:12px;border:1px solid #ccd3dc;border-radius:8px;font:inherit}
button{margin-top:20px;width:100%;padding:13px;background:#1458a6;color:white;border:0;border-radius:8px;font:inherit;font-weight:600}
small{color:#596574;line-height:1.5}.amount{font-size:1.8rem;font-weight:700}
</style></head><body><main><h1>Secure Wi-Fi voucher payment</h1>
<p>Order <strong>{{.OrderID}}</strong></p><p class="amount">৳{{.Amount}}</p>
{{if .CanPay}}<p>Enter your contact and billing details. Payment is completed on the provider's hosted page.</p>
<form method="post" action="/checkout/{{.Token}}/start">
<label for="name">Full name</label><input id="name" name="name" maxlength="50" autocomplete="name" required>
<label for="email">Email</label><input id="email" name="email" type="email" maxlength="50" autocomplete="email" required>
<label for="phone">Phone number</label><input id="phone" name="phone" maxlength="20" autocomplete="tel" required>
<label for="address">Billing address</label><input id="address" name="address" maxlength="50" autocomplete="street-address" required>
<label for="city">City</label><input id="city" name="city" maxlength="50" autocomplete="address-level2" required>
<label for="postcode">Postcode</label><input id="postcode" name="postcode" maxlength="30" autocomplete="postal-code" required>
<button type="submit">Continue to secure payment</button></form>
{{else}}<p>Payment status: <strong>{{.Status}}</strong></p><p>Return to the Wi-Fi sign-in page to check the payment and receive your voucher after confirmation.</p>{{end}}
<p><small>OpenLink does not collect card numbers, security codes, wallet PINs or one-time passwords. Payment is processed by the payment provider.</small></p>
</main></body></html>`))

func amountString(minor int64) string {
	return fmt.Sprintf("%d.%02d", minor/100, minor%100)
}

func (s *Server) checkoutPage(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	order, err := s.store.GetByToken(token)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	view := struct {
		OrderID string
		Amount  string
		Token   string
		Status  string
		CanPay  bool
	}{
		OrderID: order.ID, Amount: amountString(order.AmountMinor), Token: token,
		Status: order.Status, CanPay: order.Status == "pending",
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := checkoutPageTemplate.Execute(w, view); err != nil {
		log.Printf("render checkout page: %v", err)
	}
}

func validateCustomer(c Customer) error {
	c.Name = strings.TrimSpace(c.Name)
	c.Email = strings.TrimSpace(c.Email)
	c.Phone = strings.TrimSpace(c.Phone)
	c.Address = strings.TrimSpace(c.Address)
	c.City = strings.TrimSpace(c.City)
	c.Postcode = strings.TrimSpace(c.Postcode)
	if c.Name == "" || len(c.Name) > 50 || c.Phone == "" || len(c.Phone) > 20 ||
		c.Address == "" || len(c.Address) > 50 || c.City == "" || len(c.City) > 50 ||
		c.Postcode == "" || len(c.Postcode) > 30 {
		return errors.New("all contact and billing fields are required")
	}
	addr, err := mail.ParseAddress(c.Email)
	if err != nil || addr.Address != c.Email || len(c.Email) > 50 {
		return errors.New("a valid email address is required")
	}
	digits := 0
	for _, ch := range c.Phone {
		if ch >= '0' && ch <= '9' {
			digits++
			continue
		}
		if ch != '+' && ch != ' ' && ch != '-' && ch != '(' && ch != ')' {
			return errors.New("invalid phone number")
		}
	}
	if digits < 7 {
		return errors.New("invalid phone number")
	}
	return nil
}

func (s *Server) startCheckout(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid checkout form", http.StatusBadRequest)
		return
	}
	customer := Customer{
		Name: strings.TrimSpace(r.FormValue("name")), Email: strings.TrimSpace(r.FormValue("email")), Phone: strings.TrimSpace(r.FormValue("phone")),
		Address: strings.TrimSpace(r.FormValue("address")), City: strings.TrimSpace(r.FormValue("city")), Postcode: strings.TrimSpace(r.FormValue("postcode")),
	}
	if err := validateCustomer(customer); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	order, err := s.store.GetByToken(token)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if order.Status == "awaiting_payment" && order.GatewayURL != "" {
		http.Redirect(w, r, order.GatewayURL, http.StatusSeeOther)
		return
	}
	if order.Status != "pending" {
		http.Error(w, "this order is not eligible to start checkout", http.StatusConflict)
		return
	}
	order, err = s.store.BeginCheckout(order.ID)
	if err != nil {
		http.Error(w, "checkout is already starting or requires reconciliation", http.StatusConflict)
		return
	}
	ctx := withProviderURLs(r.Context(), s.config.PublicURL)
	session, err := s.config.Provider.CreateSession(ctx, order, customer, token)
	if err != nil {
		_ = s.store.MarkInitiationUnknown(order.ID)
		log.Printf("SSLCOMMERZ session initiation failed: order=%s: %v", order.ID, err)
		http.Error(w, "payment session could not be confirmed; do not retry payment until the order is reconciled", http.StatusServiceUnavailable)
		return
	}
	if err := s.store.MarkAwaitingPayment(order.ID, session.SessionKey, session.GatewayURL); err != nil {
		http.Error(w, "payment session was created but order persistence needs reconciliation", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, session.GatewayURL, http.StatusSeeOther)
}

func (s *Server) checkoutStatus(w http.ResponseWriter, r *http.Request) {
	order, err := s.store.GetByToken(r.PathValue("token"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"order_id": order.ID, "status": order.Status, "amount_minor": order.AmountMinor,
		"currency": order.Currency, "risk_level": order.RiskLevel,
	})
}

func (s *Server) returnPage(w http.ResponseWriter, r *http.Request) {
	order, err := s.store.GetByToken(r.PathValue("token"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	// Provider redirects are navigation only; only the provider validation API
	// can move an order to a paid state.
	if target := s.config.SiteReturnURLs[order.SiteID]; target != "" {
		returnURL, parseErr := url.Parse(target)
		if parseErr == nil {
			query := returnURL.Query()
			query.Set("order_id", order.ID)
			returnURL.RawQuery = query.Encode()
			http.Redirect(w, r, returnURL.String(), http.StatusSeeOther)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	status := template.HTMLEscapeString(order.Status)
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Payment status</title><body style="font-family:system-ui;max-width:34rem;margin:10vh auto;padding:1rem"><h1>Payment status: %s</h1><p>This page does not itself confirm payment. Return to your Wi-Fi sign-in page; OpenLink checks the broker's verified order status before issuing a voucher.</p></body></html>`, status)
}

func (s *Server) ipn(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid IPN request", http.StatusBadRequest)
		return
	}
	valID := strings.TrimSpace(r.FormValue("val_id"))
	tranID := strings.TrimSpace(r.FormValue("tran_id"))
	if valID == "" || len(valID) > 80 || tranID == "" || len(tranID) > 30 {
		http.Error(w, "missing validation or transaction reference", http.StatusBadRequest)
		return
	}
	validation, err := s.config.Provider.ValidateTransaction(r.Context(), valID)
	if err != nil {
		log.Printf("SSLCOMMERZ validation unavailable: transaction=%s: %v", safeLogToken(tranID), err)
		http.Error(w, "provider validation temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	if validation.TranID != tranID || validation.ValID != valID {
		http.Error(w, "provider validation reference mismatch", http.StatusConflict)
		return
	}
	if validation.Currency != "BDT" || validation.AmountMinor < minAmountMinor {
		http.Error(w, "provider amount or currency is invalid", http.StatusConflict)
		return
	}
	if err := s.store.ApplyValidation(validation); err != nil {
		log.Printf("SSLCOMMERZ notification rejected: transaction=%s: %v", safeLogToken(tranID), err)
		http.Error(w, "payment validation did not match an outstanding order", http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "OK")
}

func safeLogToken(v string) string {
	if len(v) > 32 {
		return v[:32]
	}
	return v
}

func parseSiteKeys(raw string) (map[string][]byte, error) {
	keys := make(map[string][]byte)
	for _, part := range strings.Split(raw, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		pieces := strings.SplitN(part, "=", 2)
		if len(pieces) != 2 || !isToken(pieces[0]) {
			return nil, errors.New("OPENLINK_SITE_KEYS must use site-id=hex-key entries")
		}
		key, err := hex.DecodeString(pieces[1])
		if err != nil || len(key) < 32 {
			return nil, errors.New("each site key must be at least 32 random bytes in hex")
		}
		if _, exists := keys[pieces[0]]; exists {
			return nil, errors.New("duplicate site ID in OPENLINK_SITE_KEYS")
		}
		keys[pieces[0]] = key
	}
	if len(keys) == 0 {
		return nil, errors.New("no site keys configured")
	}
	return keys, nil
}

func parseSiteReturnURLs(raw string) (map[string]string, error) {
	values := make(map[string]string)
	for _, part := range strings.Split(raw, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		pieces := strings.SplitN(part, "=", 2)
		if len(pieces) != 2 || !isToken(pieces[0]) {
			return nil, errors.New("OPENLINK_SITE_RETURN_URLS must use site-id=url entries")
		}
		returnURL, err := url.Parse(strings.TrimSpace(pieces[1]))
		if err != nil || (returnURL.Scheme != "http" && returnURL.Scheme != "https") || returnURL.Hostname() == "" || returnURL.User != nil || returnURL.RawQuery != "" || returnURL.Fragment != "" {
			return nil, fmt.Errorf("invalid return URL for site %q", pieces[0])
		}
		if _, exists := values[pieces[0]]; exists {
			return nil, errors.New("duplicate site ID in OPENLINK_SITE_RETURN_URLS")
		}
		values[pieces[0]] = returnURL.String()
	}
	if len(values) == 0 {
		return nil, errors.New("no site return URLs configured")
	}
	return values, nil
}
func loadConfig() (Config, error) {
	keys, err := parseSiteKeys(os.Getenv("OPENLINK_SITE_KEYS"))
	if err != nil {
		return Config{}, err
	}
	returnURLs, err := parseSiteReturnURLs(os.Getenv("OPENLINK_SITE_RETURN_URLS"))
	if err != nil {
		return Config{}, err
	}
	for site := range keys {
		if returnURLs[site] == "" {
			return Config{}, fmt.Errorf("OPENLINK_SITE_RETURN_URLS must configure site %q", site)
		}
	}
	provider, err := NewSSLCommerzFromEnv()
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		ListenAddr: os.Getenv("PAYMENT_BROKER_LISTEN_ADDR"),
		PublicURL: os.Getenv("PAYMENT_BROKER_PUBLIC_URL"),
		StorePath: os.Getenv("PAYMENT_BROKER_STORE_PATH"),
		TLSCertFile: os.Getenv("PAYMENT_BROKER_TLS_CERT"),
		TLSKeyFile: os.Getenv("PAYMENT_BROKER_TLS_KEY"),
		SiteKeys: keys, SiteReturnURLs: returnURLs,
		Provider: provider,
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:8443"
	}
	if cfg.StorePath == "" {
		cfg.StorePath = "./data/payment-broker.json"
	}
	if cfg.PublicURL == "" || cfg.TLSCertFile == "" || cfg.TLSKeyFile == "" {
		return Config{}, errors.New("PAYMENT_BROKER_PUBLIC_URL, TLS certificate and TLS key are required")
	}
	return cfg, nil
}

func main() {
	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	store, err := OpenStore(cfg.StorePath)
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()
	srv, err := NewServer(cfg, store)
	if err != nil {
		log.Fatal(err)
	}
	httpServer := &http.Server{
		Addr: cfg.ListenAddr, Handler: srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20,
		TLSConfig: tlsConfig(),
	}
	log.Printf("OpenLink payment broker listening with HTTPS on %s", cfg.ListenAddr)
	if err := httpServer.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile); err != nil {
		log.Fatal(err)
	}
}

