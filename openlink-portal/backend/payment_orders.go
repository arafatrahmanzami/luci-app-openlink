package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const paymentOrderCurrency = "BDT"
const maxPaymentOrders = 5000

var paymentProviderStatusTimeout = 10 * time.Second

var paymentOrderPath = "data/payment_orders.json"

func init() {
	if _, err := os.Stat("/data"); err == nil {
		paymentOrderPath = "/data/payment_orders.json"
	}
}

type PaymentOrder struct {
	ID                    string    `json:"id"`
	Provider              string    `json:"provider"`
	Plan                  string    `json:"plan"`
	AmountMinor           int64     `json:"amount_minor"`
	Currency              string    `json:"currency"`
	IdempotencyKey        string    `json:"idempotency_key"`
	Status                string    `json:"status"`
	ProviderTransactionID string    `json:"provider_transaction_id,omitempty"`
	ProviderEventIDs      []string  `json:"provider_event_ids,omitempty"`
	VoucherID             int       `json:"voucher_id,omitempty"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

type PaymentNotification struct {
	Provider      string
	EventID       string
	OrderID       string
	TransactionID string
	AmountMinor   int64
	Currency      string
	Status        string
}

// PaymentProviderAdapter owns provider-specific signature and transaction
// verification. No adapter is registered by default, so payment callbacks
// fail closed until a provider contract and credentials are configured.
type PaymentProviderAdapter interface {
	// VerifyCallback authenticates the callback signature and parses the event.
	// Its reported payment status is not authoritative by itself.
	VerifyCallback(context.Context, http.Header, []byte) (PaymentNotification, error)
	// FetchTransactionStatus queries the provider's authenticated server API.
	// It returns the current status and transaction details for the callback.
	FetchTransactionStatus(context.Context, PaymentNotification) (PaymentNotification, error)
}

var paymentOrdersMu sync.Mutex
var paymentAdaptersMu sync.RWMutex
var paymentAdapters = make(map[string]PaymentProviderAdapter)

func validPaymentToken(value string, min, max int) bool {
	if len(value) < min || len(value) > max {
		return false
	}
	for _, c := range value {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

func validPaymentProvider(value string) bool {
	if len(value) < 2 || len(value) > 32 {
		return false
	}
	for _, c := range value {
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

func loadPaymentOrdersLocked() ([]PaymentOrder, error) {
	orders := []PaymentOrder{}
	data, err := os.ReadFile(paymentOrderPath)
	if err != nil {
		if os.IsNotExist(err) {
			return orders, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(data, &orders); err != nil {
		return nil, fmt.Errorf("decode payment orders: %w", err)
	}
	if orders == nil || len(orders) > maxPaymentOrders {
		return nil, errors.New("payment order database is invalid or exceeds its record limit")
	}
	ids := make(map[string]struct{}, len(orders))
	idempotency := make(map[string]struct{}, len(orders))
	transactions := make(map[string]struct{}, len(orders))
	for i, order := range orders {
		if !validPaymentToken(order.ID, 32, 32) ||
			!validPaymentProvider(order.Provider) ||
			!validPaymentToken(order.Plan, 1, 64) ||
			order.AmountMinor < 1 || order.Currency != paymentOrderCurrency ||
			!validPaymentToken(order.IdempotencyKey, 16, 128) ||
			!validPaymentOrderStatus(order.Status) ||
			order.CreatedAt.IsZero() || order.UpdatedAt.IsZero() ||
			len(order.ProviderEventIDs) > 128 {
			return nil, fmt.Errorf("payment order %d is invalid", i)
		}
		if _, exists := ids[order.ID]; exists {
			return nil, errors.New("duplicate payment order ID")
		}
		if _, exists := idempotency[order.Provider+":"+order.IdempotencyKey]; exists {
			return nil, errors.New("duplicate payment idempotency key")
		}
		ids[order.ID] = struct{}{}
		idempotency[order.Provider+":"+order.IdempotencyKey] = struct{}{}
		if order.ProviderTransactionID != "" {
			if !validPaymentToken(order.ProviderTransactionID, 1, 128) {
				return nil, errors.New("invalid provider transaction ID")
			}
			if _, exists := transactions[order.Provider+":"+order.ProviderTransactionID]; exists {
				return nil, errors.New("duplicate provider transaction ID")
			}
			transactions[order.Provider+":"+order.ProviderTransactionID] = struct{}{}
		}
		seenEvents := make(map[string]struct{}, len(order.ProviderEventIDs))
		for _, eventID := range order.ProviderEventIDs {
			if !validPaymentToken(eventID, 16, 128) {
				return nil, errors.New("invalid provider event ID")
			}
			if _, exists := seenEvents[eventID]; exists {
				return nil, errors.New("duplicate provider event ID in order")
			}
			seenEvents[eventID] = struct{}{}
		}
	}
	return orders, nil
}

func validPaymentOrderStatus(status string) bool {
	switch status {
	case "pending", "verified", "failed", "expired", "refunded", "reversed":
		return true
	default:
		return false
	}
}

func savePaymentOrdersLocked(orders []PaymentOrder) error {
	if len(orders) > maxPaymentOrders {
		return errors.New("payment order record limit reached")
	}
	if err := writeJSONAtomic(paymentOrderPath, orders, 0600); err != nil {
		return fmt.Errorf("persist payment orders: %w", err)
	}
	return nil
}

func createPaymentOrder(provider, plan string, amountMinor int64, idempotencyKey string, now time.Time) (PaymentOrder, error) {
	if !validPaymentProvider(provider) || !validPaymentToken(plan, 1, 64) ||
		amountMinor < 1 || !validPaymentToken(idempotencyKey, 16, 128) || now.IsZero() {
		return PaymentOrder{}, errors.New("invalid payment order request")
	}
	paymentOrdersMu.Lock()
	defer paymentOrdersMu.Unlock()
	orders, err := loadPaymentOrdersLocked()
	if err != nil {
		return PaymentOrder{}, err
	}
	for _, existing := range orders {
		if existing.Provider != provider || existing.IdempotencyKey != idempotencyKey {
			continue
		}
		if existing.Plan != plan || existing.AmountMinor != amountMinor || existing.Currency != paymentOrderCurrency {
			return PaymentOrder{}, errors.New("idempotency key was already used for a different order")
		}
		return existing, nil
	}
	if len(orders) >= maxPaymentOrders {
		return PaymentOrder{}, errors.New("payment order database is full")
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return PaymentOrder{}, fmt.Errorf("generate payment order ID: %w", err)
	}
	order := PaymentOrder{
		ID: hex.EncodeToString(raw[:]), Provider: provider, Plan: plan,
		AmountMinor: amountMinor, Currency: paymentOrderCurrency,
		IdempotencyKey: idempotencyKey, Status: "pending",
		CreatedAt: now.UTC(), UpdatedAt: now.UTC(),
	}
	orders = append(orders, order)
	if err := savePaymentOrdersLocked(orders); err != nil {
		return PaymentOrder{}, err
	}
	return order, nil
}

func applyPaymentNotification(notification PaymentNotification, now time.Time) (PaymentOrder, error) {
	if !validPaymentProvider(notification.Provider) ||
		!validPaymentToken(notification.EventID, 16, 128) ||
		!validPaymentToken(notification.OrderID, 32, 32) ||
		!validPaymentToken(notification.TransactionID, 1, 128) ||
		notification.AmountMinor < 1 || notification.Currency != paymentOrderCurrency ||
		!validPaymentOrderStatus(notification.Status) || notification.Status == "pending" ||
		notification.Status == "expired" || now.IsZero() {
		return PaymentOrder{}, errors.New("invalid verified payment notification")
	}
	paymentOrdersMu.Lock()
	defer paymentOrdersMu.Unlock()
	orders, err := loadPaymentOrdersLocked()
	if err != nil {
		return PaymentOrder{}, err
	}
	index := -1
	for i := range orders {
		if orders[i].ID == notification.OrderID {
			index = i
			break
		}
	}
	if index < 0 {
		return PaymentOrder{}, errors.New("payment order not found")
	}
	order := orders[index]
	if order.Provider != notification.Provider {
		return PaymentOrder{}, errors.New("payment provider does not match the order")
	}
	if order.AmountMinor != notification.AmountMinor || order.Currency != notification.Currency {
		return PaymentOrder{}, errors.New("verified payment amount or currency does not match the order")
	}
	for _, eventID := range order.ProviderEventIDs {
		if eventID == notification.EventID {
			return order, nil
		}
	}
	for _, existing := range orders {
		if existing.ID == order.ID {
			continue
		}
		for _, eventID := range existing.ProviderEventIDs {
			if existing.Provider == notification.Provider && eventID == notification.EventID {
				return PaymentOrder{}, errors.New("provider event ID was already used")
			}
		}
	}
	switch notification.Status {
	case "verified":
		if order.Status != "pending" || order.ProviderTransactionID != "" {
			return PaymentOrder{}, errors.New("only a pending order can become verified")
		}
		for _, existing := range orders {
			if existing.Provider == notification.Provider &&
				existing.ProviderTransactionID == notification.TransactionID {
				return PaymentOrder{}, errors.New("provider transaction ID was already used")
			}
		}
		order.ProviderTransactionID = notification.TransactionID
	case "failed":
		if order.Status != "pending" || order.ProviderTransactionID != "" {
			return PaymentOrder{}, errors.New("only a pending order can fail")
		}
		for _, existing := range orders {
			if existing.Provider == notification.Provider &&
				existing.ProviderTransactionID == notification.TransactionID {
				return PaymentOrder{}, errors.New("provider transaction ID was already used")
			}
		}
		order.ProviderTransactionID = notification.TransactionID
	case "refunded", "reversed":
		if (order.Status != "verified" && !(notification.Status == "reversed" && order.Status == "refunded")) ||
			order.ProviderTransactionID == "" || order.ProviderTransactionID != notification.TransactionID {
			return PaymentOrder{}, errors.New("refund or reversal must reference the verified original transaction")
		}
	default:
		return PaymentOrder{}, errors.New("unsupported payment state transition")
	}
	if len(order.ProviderEventIDs) >= 128 {
		return PaymentOrder{}, errors.New("payment order has reached its provider event limit")
	}
	order.Status = notification.Status
	order.ProviderEventIDs = append(order.ProviderEventIDs, notification.EventID)
	order.UpdatedAt = now.UTC()
	orders[index] = order
	if err := savePaymentOrdersLocked(orders); err != nil {
		return PaymentOrder{}, err
	}
	return order, nil
}

func registerPaymentAdapter(provider string, adapter PaymentProviderAdapter) error {
	if !validPaymentProvider(provider) || adapter == nil {
		return errors.New("invalid payment provider adapter")
	}
	paymentAdaptersMu.Lock()
	defer paymentAdaptersMu.Unlock()
	if _, exists := paymentAdapters[provider]; exists {
		return errors.New("payment provider adapter is already registered")
	}
	paymentAdapters[provider] = adapter
	return nil
}

// validatePendingPaymentNotification verifies that a provider-authoritative
// pending response refers to a real, outstanding local order. It never mutates
// the order or persists callback event state.
func validatePendingPaymentNotification(notification PaymentNotification) error {
	if !validPaymentProvider(notification.Provider) ||
		!validPaymentToken(notification.EventID, 16, 128) ||
		!validPaymentToken(notification.OrderID, 32, 32) ||
		!validPaymentToken(notification.TransactionID, 1, 128) ||
		notification.AmountMinor < 1 ||
		notification.Currency != paymentOrderCurrency ||
		notification.Status != "pending" {
		return errors.New("invalid pending payment notification")
	}

	paymentOrdersMu.Lock()
	defer paymentOrdersMu.Unlock()
	orders, err := loadPaymentOrdersLocked()
	if err != nil {
		return err
	}
	orderIndex := -1
	for i := range orders {
		if orders[i].ID == notification.OrderID {
			orderIndex = i
			break
		}
	}
	if orderIndex < 0 {
		return errors.New("payment order not found")
	}
	order := orders[orderIndex]
	if order.Provider != notification.Provider ||
		order.AmountMinor != notification.AmountMinor ||
		order.Currency != notification.Currency ||
		order.Status != "pending" ||
		order.ProviderTransactionID != "" {
		return errors.New("pending notification does not match an outstanding order")
	}
	for i := range orders {
		if i != orderIndex && orders[i].Provider == notification.Provider &&
			orders[i].ProviderTransactionID == notification.TransactionID {
			return errors.New("provider transaction ID is already assigned to another order")
		}
	}
	return nil
}

func paymentWebhookHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, `{"error":"POST required"}`, http.StatusMethodNotAllowed)
		return
	}
	if r.TLS == nil {
		http.Error(w, `{"error":"Payment callbacks require HTTPS"}`, http.StatusForbidden)
		return
	}
	const prefix = "/payment/webhook/"
	provider := strings.TrimPrefix(r.URL.Path, prefix)
	if !strings.HasPrefix(r.URL.Path, prefix) || !validPaymentProvider(provider) {
		http.Error(w, `{"error":"Unknown payment provider"}`, http.StatusNotFound)
		return
	}
	paymentAdaptersMu.RLock()
	adapter := paymentAdapters[provider]
	paymentAdaptersMu.RUnlock()
	if adapter == nil {
		http.Error(w, `{"error":"Payment provider is not configured"}`, http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":"Invalid payment callback"}`, http.StatusBadRequest)
		return
	}
	callback, err := adapter.VerifyCallback(r.Context(), r.Header, body)
	if err != nil || callback.Provider != provider {
		http.Error(w, `{"error":"Payment callback verification failed"}`, http.StatusUnauthorized)
		return
	}
	statusContext, cancelStatusLookup := context.WithTimeout(r.Context(), paymentProviderStatusTimeout)
	defer cancelStatusLookup()
	authoritative, err := adapter.FetchTransactionStatus(statusContext, callback)
	if err != nil {
		// A provider API outage is not evidence of a failed or paid transaction.
		http.Error(w, `{"error":"Authoritative payment status is temporarily unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	if authoritative.Provider != callback.Provider ||
		authoritative.OrderID != callback.OrderID ||
		authoritative.TransactionID != callback.TransactionID ||
		authoritative.AmountMinor != callback.AmountMinor ||
		authoritative.Currency != callback.Currency {
		http.Error(w, `{"error":"Authoritative payment details do not match the callback"}`, http.StatusConflict)
		return
	}
	// The callback event ID is covered by the verified signature and is used
	// for replay protection. Payment status comes only from the provider API.
	authoritative.EventID = callback.EventID
	if authoritative.Status == "pending" {
		if err := validatePendingPaymentNotification(authoritative); err != nil {
			http.Error(w, `{"error":"Pending payment does not match an outstanding order"}`, http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":   "pending",
			"order_id": callback.OrderID,
		})
		return
	}
	order, err := applyPaymentNotification(authoritative, time.Now())
	if err != nil {
		http.Error(w, `{"error":"Payment notification was rejected"}`, http.StatusConflict)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":         "accepted",
		"order_id":       order.ID,
		"payment_status": order.Status,
	})
}

func adminCreatePaymentOrderHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var payload struct {
		Provider       string `json:"provider"`
		Plan           string `json:"plan"`
		AmountMinor    int64  `json:"amount_minor"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil {
		http.Error(w, `{"error":"Invalid payment order request"}`, http.StatusBadRequest)
		return
	}
	order, err := createPaymentOrder(payload.Provider, payload.Plan, payload.AmountMinor, payload.IdempotencyKey, time.Now())
	if err != nil {
		http.Error(w, `{"error":"Payment order could not be created"}`, http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(order)
}

func adminPaymentOrdersHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	paymentOrdersMu.Lock()
	orders, err := loadPaymentOrdersLocked()
	paymentOrdersMu.Unlock()
	if err != nil {
		http.Error(w, `{"error":"Payment orders are unavailable"}`, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(orders)
}
