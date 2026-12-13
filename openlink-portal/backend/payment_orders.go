package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const paymentOrderCurrency = "BDT"
const maxPaymentOrders = 5000

// Amounts are integer paisa. Bound conversion to the existing float64 voucher
// price representation to integers that float64 can represent exactly.
const maxPaymentAmountMinor int64 = 1<<53 - 1

type PaymentVoucherSpec struct {
	Name               string `json:"name,omitempty"`
	DurationMinutes    int    `json:"duration_minutes"`
	DataLimitMB        int    `json:"data_limit_mb"`
	UploadLimitKbit    int    `json:"upload_limit_kbit"`
	DownloadLimitKbit  int    `json:"download_limit_kbit"`
	IdleTimeoutMinutes int    `json:"idle_timeout_minutes"`
	Reusable           bool   `json:"reusable"`
	MaxDevices         int    `json:"max_devices"`
}

func normalizePaymentVoucherSpec(spec PaymentVoucherSpec) (PaymentVoucherSpec, error) {
	spec.Name = strings.TrimSpace(spec.Name)
	if len(spec.Name) > 128 {
		return PaymentVoucherSpec{}, errors.New("voucher name must not exceed 128 bytes")
	}
	for _, r := range spec.Name {
		if r < 0x20 || r == 0x7f {
			return PaymentVoucherSpec{}, errors.New("voucher name contains a control character")
		}
	}
	if spec.DurationMinutes < 1 || spec.DurationMinutes > 2147483647 {
		return PaymentVoucherSpec{}, errors.New("voucher duration must be between 1 and 2147483647 minutes")
	}
	if spec.DataLimitMB < 0 || spec.DataLimitMB > 2147483647 {
		return PaymentVoucherSpec{}, errors.New("voucher data limit must be between 0 and 2147483647 MB")
	}
	if spec.MaxDevices == 0 {
		spec.MaxDevices = 1
	}
	if err := validateVoucherDevicePolicy(spec.Reusable, spec.MaxDevices); err != nil {
		return PaymentVoucherSpec{}, err
	}
	if err := validateVoucherSpeedLimits(Voucher{
		UploadLimit:   spec.UploadLimitKbit,
		DownloadLimit: spec.DownloadLimitKbit,
	}); err != nil {
		return PaymentVoucherSpec{}, err
	}
	if err := validateVoucherIdleTimeout(spec.IdleTimeoutMinutes); err != nil {
		return PaymentVoucherSpec{}, err
	}
	return spec, nil
}

func validPaymentOrderID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func samePaymentVoucherSpec(a, b *PaymentVoucherSpec) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

var paymentProviderStatusTimeout = 10 * time.Second

var paymentOrderPath = "data/payment_orders.json"

func init() {
	if _, err := os.Stat("/data"); err == nil {
		paymentOrderPath = "/data/payment_orders.json"
	}
}

type PaymentOrder struct {
	ID                    string              `json:"id"`
	Provider              string              `json:"provider"`
	Plan                  string              `json:"plan"`
	AmountMinor           int64               `json:"amount_minor"`
	Currency              string              `json:"currency"`
	IdempotencyKey        string              `json:"idempotency_key"`
	Status                string              `json:"status"`
	ProviderTransactionID string              `json:"provider_transaction_id,omitempty"`
	ProviderEventIDs      []string            `json:"provider_event_ids,omitempty"`
	PaymentChannel        string              `json:"payment_channel,omitempty"`
	CheckoutURL           string              `json:"checkout_url,omitempty"`
	RefundStatus          string              `json:"refund_status,omitempty"`
	RefundAmountMinor     int64               `json:"refund_amount_minor,omitempty"`
	VoucherSpec           *PaymentVoucherSpec `json:"voucher_spec,omitempty"`
	VoucherID             int                 `json:"voucher_id,omitempty"`
	CreatedAt             time.Time           `json:"created_at"`
	UpdatedAt             time.Time           `json:"updated_at"`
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

// Serializes verified-order fulfilment and refund/reversal revocation,
// independently from the payment-order and voucher database locks.
var paymentFulfillmentMu sync.Mutex
var paymentAdaptersMu sync.RWMutex
var paymentAdapters = make(map[string]PaymentProviderAdapter)

type paymentNotificationRejectedError struct {
	err error
}

func (e paymentNotificationRejectedError) Error() string { return e.err.Error() }
func (e paymentNotificationRejectedError) Unwrap() error { return e.err }

func rejectPaymentNotification(message string) error {
	return paymentNotificationRejectedError{err: errors.New(message)}
}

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
	voucherIDs := make(map[int]struct{}, len(orders))
	for i, order := range orders {
		if !validPaymentOrderID(order.ID) ||
			!validPaymentProvider(order.Provider) ||
			!validPaymentToken(order.Plan, 1, 64) ||
			order.AmountMinor < 1 || order.AmountMinor > maxPaymentAmountMinor || order.Currency != paymentOrderCurrency ||
			!validPaymentToken(order.IdempotencyKey, 16, 128) ||
			!validPaymentOrderStatus(order.Status) ||
			order.CreatedAt.IsZero() || order.UpdatedAt.IsZero() ||
			len(order.CheckoutURL) > 2048 || (order.CheckoutURL != "" && !strings.HasPrefix(order.CheckoutURL, "https://")) ||
			order.VoucherID < 0 || len(order.ProviderEventIDs) > 128 ||
			!validPaymentChannelLabel(order.PaymentChannel) {
			return nil, fmt.Errorf("payment order %d is invalid", i)
		}
		if _, exists := ids[order.ID]; exists {
			return nil, errors.New("duplicate payment order ID")
		}
		switch order.RefundStatus {
		case "", "initiating", "unknown", "processing", "failed", "cancelled", "refunded":
		default:
			return nil, fmt.Errorf("payment order %d has an invalid refund status", i)
		}
		if order.RefundStatus == "" {
			if order.RefundAmountMinor != 0 {
				return nil, fmt.Errorf("payment order %d has a refund amount without a refund state", i)
			}
		} else if order.RefundAmountMinor != order.AmountMinor {
			return nil, fmt.Errorf("payment order %d has a non-full refund amount", i)
		}
		if order.RefundStatus == "refunded" && order.Status != "refunded" && order.Status != "reversed" {
			return nil, fmt.Errorf("payment order %d has a refund state without a refunded or reversed payment state", i)
		}
		if order.Status == "refunded" && order.RefundStatus != "refunded" {
			return nil, fmt.Errorf("payment order %d has a refunded payment without a completed refund state", i)
		}

		if order.VoucherSpec != nil {
			normalized, specErr := normalizePaymentVoucherSpec(*order.VoucherSpec)
			if specErr != nil || normalized != *order.VoucherSpec {
				return nil, fmt.Errorf("payment order %d has an invalid or non-canonical voucher specification", i)
			}
		}
		if order.VoucherID > 0 {
			if order.VoucherSpec == nil ||
				(order.Status != "verified" && order.Status != "refunded" && order.Status != "reversed") {
				return nil, fmt.Errorf("payment order %d has an invalid voucher linkage", i)
			}
			if _, exists := voucherIDs[order.VoucherID]; exists {
				return nil, errors.New("multiple payment orders reference the same voucher ID")
			}
			voucherIDs[order.VoucherID] = struct{}{}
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

func validPaymentChannelLabel(value string) bool {
	if len(value) > 80 {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func updatePaymentOrderPaymentChannel(orderID, channel string) (PaymentOrder, error) {
	if !validPaymentOrderID(orderID) || channel == "" || !validPaymentChannelLabel(channel) {
		return PaymentOrder{}, errors.New("invalid payment channel update")
	}
	paymentOrdersMu.Lock()
	defer paymentOrdersMu.Unlock()
	orders, err := loadPaymentOrdersLocked()
	if err != nil {
		return PaymentOrder{}, err
	}
	index := -1
	for i := range orders {
		if orders[i].ID == orderID {
			index = i
			break
		}
	}
	if index < 0 {
		return PaymentOrder{}, errors.New("payment order not found")
	}
	order := orders[index]
	if order.Provider != "sslcommerz" && order.Provider != "paystation" && order.Provider != "shurjopay" {
		return PaymentOrder{}, errors.New("payment channel attribution is only supported for SSLCOMMERZ orders")
	}
	if order.PaymentChannel != "" && order.PaymentChannel != channel {
		return PaymentOrder{}, errors.New("payment order already has different provider channel attribution")
	}
	if order.PaymentChannel == channel {
		return order, nil
	}
	order.PaymentChannel = channel
	order.UpdatedAt = time.Now().UTC()
	orders[index] = order
	if err := savePaymentOrdersLocked(orders); err != nil {
		return PaymentOrder{}, err
	}
	return order, nil
}

func updatePaymentOrderRefundStatus(orderID, status string, amountMinor int64) (PaymentOrder, error) {
	if !validPaymentOrderID(orderID) {
		return PaymentOrder{}, errors.New("invalid payment order ID")
	}
	switch status {
	case "initiating", "unknown", "processing", "failed", "cancelled", "refunded":
	default:
		return PaymentOrder{}, errors.New("invalid payment refund status")
	}
	paymentOrdersMu.Lock()
	defer paymentOrdersMu.Unlock()
	orders, err := loadPaymentOrdersLocked()
	if err != nil {
		return PaymentOrder{}, err
	}
	index := -1
	for i := range orders {
		if orders[i].ID == orderID {
			index = i
			break
		}
	}
	if index < 0 {
		return PaymentOrder{}, errors.New("payment order not found")
	}
	order := orders[index]
	if (order.Provider != "sslcommerz" && order.Provider != "bkash") || amountMinor != order.AmountMinor {
		return PaymentOrder{}, errors.New("refund provider or amount does not match payment order")
	}
	if order.Status != "verified" && order.Status != "refunded" {
		return PaymentOrder{}, errors.New("only a provider-verified payment can have refund state")
	}
	if order.Status == "refunded" && status != "refunded" {
		return PaymentOrder{}, errors.New("a refunded payment cannot return to a non-refunded state")
	}
	if order.RefundStatus == "refunded" {
		if status == "refunded" {
			return order, nil
		}
		return PaymentOrder{}, errors.New("a confirmed refund state cannot be changed")
	}
	if status == "refunded" && order.Status != "refunded" {
		return PaymentOrder{}, errors.New("payment status must be marked refunded before storing refund completion")
	}
	order.RefundStatus = status
	order.RefundAmountMinor = amountMinor
	order.UpdatedAt = time.Now().UTC()
	orders[index] = order
	if err := savePaymentOrdersLocked(orders); err != nil {
		return PaymentOrder{}, err
	}
	return order, nil
}

func createPaymentOrder(provider, plan string, amountMinor int64, idempotencyKey string, now time.Time) (PaymentOrder, error) {
	return createPaymentOrderWithSpec(provider, plan, amountMinor, idempotencyKey, nil, now)
}

func createPaymentOrderWithVoucherSpec(
	provider, plan string,
	amountMinor int64,
	idempotencyKey string,
	spec PaymentVoucherSpec,
	now time.Time,
) (PaymentOrder, error) {
	normalized, err := normalizePaymentVoucherSpec(spec)
	if err != nil {
		return PaymentOrder{}, err
	}
	return createPaymentOrderWithSpec(provider, plan, amountMinor, idempotencyKey, &normalized, now)
}

func createPaymentOrderWithSpec(
	provider, plan string,
	amountMinor int64,
	idempotencyKey string,
	spec *PaymentVoucherSpec,
	now time.Time,
) (PaymentOrder, error) {
	if !validPaymentProvider(provider) || !validPaymentToken(plan, 1, 64) ||
		amountMinor < 1 || amountMinor > maxPaymentAmountMinor ||
		!validPaymentToken(idempotencyKey, 16, 128) || now.IsZero() {
		return PaymentOrder{}, errors.New("invalid payment order request")
	}
	if spec != nil {
		normalized, err := normalizePaymentVoucherSpec(*spec)
		if err != nil || normalized != *spec {
			return PaymentOrder{}, errors.New("invalid payment voucher specification")
		}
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
		if existing.Plan != plan || existing.AmountMinor != amountMinor ||
			existing.Currency != paymentOrderCurrency ||
			!samePaymentVoucherSpec(existing.VoucherSpec, spec) {
			return PaymentOrder{}, errors.New("idempotency key was already used for different order or voucher terms")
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
		IdempotencyKey: idempotencyKey, Status: "pending", VoucherSpec: spec,
		CreatedAt: now.UTC(), UpdatedAt: now.UTC(),
	}
	orders = append(orders, order)
	if err := savePaymentOrdersLocked(orders); err != nil {
		return PaymentOrder{}, err
	}
	return order, nil
}

func applyPaymentNotification(notification PaymentNotification, now time.Time) (PaymentOrder, error) {
	if !validPaymentProvider(notification.Provider) {
		return PaymentOrder{}, rejectPaymentNotification("invalid payment provider")
	}
	if !validPaymentToken(notification.EventID, 16, 128) {
		return PaymentOrder{}, rejectPaymentNotification("invalid provider event ID")
	}
	if !validPaymentOrderID(notification.OrderID) {
		return PaymentOrder{}, rejectPaymentNotification("invalid payment order ID")
	}
	if !validPaymentToken(notification.TransactionID, 1, 128) {
		return PaymentOrder{}, rejectPaymentNotification("invalid provider transaction ID")
	}
	if notification.AmountMinor < 1 || notification.Currency != paymentOrderCurrency {
		return PaymentOrder{}, rejectPaymentNotification("invalid payment amount or currency")
	}
	if !validPaymentOrderStatus(notification.Status) || notification.Status == "pending" || notification.Status == "expired" {
		return PaymentOrder{}, rejectPaymentNotification("invalid final payment status")
	}
	if now.IsZero() {
		return PaymentOrder{}, rejectPaymentNotification("payment notification timestamp is missing")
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
		return PaymentOrder{}, rejectPaymentNotification("payment order not found")
	}
	order := orders[index]
	if order.Provider != notification.Provider {
		return PaymentOrder{}, rejectPaymentNotification("payment provider does not match the order")
	}
	if order.AmountMinor != notification.AmountMinor || order.Currency != notification.Currency {
		return PaymentOrder{}, rejectPaymentNotification("verified payment amount or currency does not match the order")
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
				return PaymentOrder{}, rejectPaymentNotification("provider event ID was already used")
			}
		}
	}
	switch notification.Status {
	case "verified":
		if order.Status != "pending" || order.ProviderTransactionID != "" {
			return PaymentOrder{}, rejectPaymentNotification("only a pending order can become verified")
		}
		for _, existing := range orders {
			if existing.Provider == notification.Provider &&
				existing.ProviderTransactionID == notification.TransactionID {
				return PaymentOrder{}, rejectPaymentNotification("provider transaction ID was already used")
			}
		}
		order.ProviderTransactionID = notification.TransactionID
	case "failed":
		if order.Status != "pending" || order.ProviderTransactionID != "" {
			return PaymentOrder{}, rejectPaymentNotification("only a pending order can fail")
		}
		for _, existing := range orders {
			if existing.Provider == notification.Provider &&
				existing.ProviderTransactionID == notification.TransactionID {
				return PaymentOrder{}, rejectPaymentNotification("provider transaction ID was already used")
			}
		}
		order.ProviderTransactionID = notification.TransactionID
	case "refunded", "reversed":
		if (order.Status != "verified" && !(notification.Status == "reversed" && order.Status == "refunded")) ||
			order.ProviderTransactionID == "" || order.ProviderTransactionID != notification.TransactionID {
			return PaymentOrder{}, rejectPaymentNotification("refund or reversal must reference the verified original transaction")
		}
		if notification.Status == "refunded" {
			order.RefundStatus = "refunded"
			order.RefundAmountMinor = order.AmountMinor
		}
	default:
		return PaymentOrder{}, rejectPaymentNotification("unsupported payment state transition")
	}
	if len(order.ProviderEventIDs) >= 128 {
		return PaymentOrder{}, rejectPaymentNotification("payment order has reached its provider event limit")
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
		!validPaymentOrderID(notification.OrderID) ||
		!validPaymentToken(notification.TransactionID, 1, 128) ||
		notification.AmountMinor < 1 ||
		notification.Currency != paymentOrderCurrency ||
		notification.Status != "pending" {
		return rejectPaymentNotification("invalid pending payment notification")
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
		return rejectPaymentNotification("payment order not found")
	}
	order := orders[orderIndex]
	if order.Provider != notification.Provider ||
		order.AmountMinor != notification.AmountMinor ||
		order.Currency != notification.Currency ||
		order.Status != "pending" ||
		order.ProviderTransactionID != "" {
		return rejectPaymentNotification("pending notification does not match an outstanding order")
	}
	for i := range orders {
		if i != orderIndex && orders[i].Provider == notification.Provider &&
			orders[i].ProviderTransactionID == notification.TransactionID {
			return rejectPaymentNotification("provider transaction ID is already assigned to another order")
		}
	}
	return nil
}

func paymentWebhookHandler(w http.ResponseWriter, r *http.Request) {
	paymentWebhookHandlerWithDeps(w, r, newNftRuntime(), deauthenticateVoucherSession)
}

func paymentWebhookHandlerWithDeps(
	w http.ResponseWriter,
	r *http.Request,
	runtime *nftRuntime,
	deauth func(string) error,
) {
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
			var rejected paymentNotificationRejectedError
			if errors.As(err, &rejected) {
				http.Error(w, `{"error":"Pending payment does not match an outstanding order"}`, http.StatusConflict)
			} else {
				http.Error(w, `{"error":"Payment order storage is temporarily unavailable"}`, http.StatusServiceUnavailable)
			}
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":   "pending",
			"order_id": callback.OrderID,
		})
		return
	}
	order, err := processPaymentNotificationWithDeps(authoritative, time.Now(), runtime, deauth)
	if err != nil {
		log.Printf("OpenLink payment order processing failed: order_id=%s status=%s error=%v",
			authoritative.OrderID, authoritative.Status, err)
		var rejected paymentNotificationRejectedError
		if errors.As(err, &rejected) {
			http.Error(w, `{"error":"Payment notification was rejected"}`, http.StatusConflict)
		} else {
			http.Error(w, `{"error":"Payment order was updated but voucher fulfilment or revocation is pending retry"}`, http.StatusServiceUnavailable)
		}
		return
	}
	response := map[string]interface{}{
		"status": "accepted", "order_id": order.ID, "payment_status": order.Status,
	}
	if order.VoucherID > 0 {
		response["voucher_id"] = order.VoucherID
	}
	_ = json.NewEncoder(w).Encode(response)
}

func processPaymentNotificationWithDeps(
	notification PaymentNotification,
	now time.Time,
	runtime *nftRuntime,
	deauth func(string) error,
) (PaymentOrder, error) {
	paymentFulfillmentMu.Lock()
	defer paymentFulfillmentMu.Unlock()

	order, err := applyPaymentNotification(notification, now)
	if err != nil {
		return PaymentOrder{}, err
	}
	return retryStoredPaymentOrderLocked(order, runtime, deauth)
}

// retryStoredPaymentOrderLocked resumes only effects allowed by an already
// persisted authoritative order state. It never changes the payment status.
func retryStoredPaymentOrderLocked(
	order PaymentOrder,
	runtime *nftRuntime,
	deauth func(string) error,
) (PaymentOrder, error) {
	switch order.Status {
	case "verified":
		updated, _, err := fulfillVerifiedPaymentOrderLocked(order, runtime)
		return updated, err
	case "failed":
		// A provider-confirmed failure is a valid terminal notification, but
		// it must never create or revoke a voucher.
		return order, nil
	case "refunded", "reversed":
		if err := revokePaymentVoucherForOrder(order, runtime, deauth); err != nil {
			return order, err
		}
		return order, nil
	default:
		return order, rejectPaymentNotification("payment order status is not eligible for voucher recovery")
	}
}

// retryPaymentOrderProcessing serializes operator recovery with webhook-driven
// fulfilment and refunds. It only resumes a stored verified/refunded/reversed
// state; it cannot mark an order paid or accept a client-supplied status.
func retryPaymentOrderProcessing(orderID string, runtime *nftRuntime, deauth func(string) error) (PaymentOrder, error) {
	paymentFulfillmentMu.Lock()
	defer paymentFulfillmentMu.Unlock()
	order, err := loadPaymentOrder(orderID)
	if err != nil {
		return PaymentOrder{}, err
	}
	if order.Status != "verified" && order.Status != "refunded" && order.Status != "reversed" {
		return PaymentOrder{}, rejectPaymentNotification("payment order status is not eligible for voucher recovery")
	}
	return retryStoredPaymentOrderLocked(order, runtime, deauth)
}

func loadPaymentOrder(orderID string) (PaymentOrder, error) {
	paymentOrdersMu.Lock()
	defer paymentOrdersMu.Unlock()
	orders, err := loadPaymentOrdersLocked()
	if err != nil {
		return PaymentOrder{}, err
	}
	for _, order := range orders {
		if order.ID == orderID {
			return order, nil
		}
	}
	return PaymentOrder{}, errors.New("payment order not found")
}

func findVoucherForPaymentOrder(order PaymentOrder) (Voucher, bool, error) {
	vouchers, err := getVouchers()
	if err != nil {
		return Voucher{}, false, err
	}
	var linked *Voucher
	var byID *Voucher
	for i := range vouchers {
		voucher := vouchers[i]
		if voucher.PaymentOrderID == order.ID {
			if linked != nil {
				return Voucher{}, false, errors.New("multiple vouchers reference the same payment order")
			}
			copyVoucher := voucher
			linked = &copyVoucher
		}
		if order.VoucherID > 0 && voucher.ID == order.VoucherID {
			copyVoucher := voucher
			byID = &copyVoucher
		}
	}
	if order.VoucherID > 0 {
		if byID == nil {
			if linked != nil {
				return Voucher{}, false, errors.New("payment order voucher ID does not match its voucher record")
			}
			return Voucher{}, false, nil
		}
		if byID.PaymentOrderID != order.ID {
			return Voucher{}, false, errors.New("payment order points to a voucher owned by another order")
		}
		if linked != nil && linked.ID != byID.ID {
			return Voucher{}, false, errors.New("payment order has conflicting voucher links")
		}
		return *byID, true, nil
	}
	if linked != nil {
		return *linked, true, nil
	}
	return Voucher{}, false, nil
}

func savePaymentOrderVoucherLink(orderID string, voucherID int) (PaymentOrder, error) {
	if !validPaymentOrderID(orderID) || voucherID <= 0 {
		return PaymentOrder{}, errors.New("invalid payment voucher link")
	}
	paymentOrdersMu.Lock()
	defer paymentOrdersMu.Unlock()
	orders, err := loadPaymentOrdersLocked()
	if err != nil {
		return PaymentOrder{}, err
	}
	index := -1
	for i := range orders {
		if orders[i].ID == orderID {
			index = i
			break
		}
	}
	if index < 0 {
		return PaymentOrder{}, errors.New("payment order disappeared before voucher linkage")
	}
	order := orders[index]
	if order.Status != "verified" || order.VoucherSpec == nil {
		return PaymentOrder{}, errors.New("only a verified order with voucher terms can be linked")
	}
	if order.VoucherID != 0 && order.VoucherID != voucherID {
		return PaymentOrder{}, errors.New("payment order is already linked to a different voucher")
	}
	if order.VoucherID == voucherID {
		return order, nil
	}
	order.VoucherID = voucherID
	order.UpdatedAt = time.Now().UTC()
	orders[index] = order
	if err := savePaymentOrdersLocked(orders); err != nil {
		return PaymentOrder{}, err
	}
	return order, nil
}

// Persist the voucher first with PaymentOrderID, then the order's VoucherID.
// A provider retry after a crash between these writes repairs the link.
func fulfillVerifiedPaymentOrderLocked(order PaymentOrder, runtime *nftRuntime) (PaymentOrder, Voucher, error) {
	if order.Status != "verified" {
		return order, Voucher{}, errors.New("payment order is not verified")
	}
	if order.VoucherSpec == nil {
		return order, Voucher{}, errors.New("verified legacy order has no snapshotted voucher terms; manual review is required")
	}
	if runtime == nil || !validPaymentOrderID(order.ID) {
		return order, Voucher{}, errors.New("missing runtime or invalid payment order ID")
	}
	if existing, found, err := findVoucherForPaymentOrder(order); err != nil {
		return order, Voucher{}, err
	} else if found {
		linked, linkErr := savePaymentOrderVoucherLink(order.ID, existing.ID)
		return linked, existing, linkErr
	} else if order.VoucherID > 0 {
		return order, Voucher{}, errors.New("previously issued payment voucher is missing; refusing automatic re-issuance")
	}
	spec, err := normalizePaymentVoucherSpec(*order.VoucherSpec)
	if err != nil {
		return order, Voucher{}, fmt.Errorf("validate stored payment voucher terms: %w", err)
	}
	price := float64(order.AmountMinor) / 100
	if validateVoucherBDTPrice(price) != nil || int64(math.Round(price*100)) != order.AmountMinor {
		return order, Voucher{}, errors.New("payment amount cannot be represented exactly as a voucher price")
	}
	created, err := addVoucherWithQuota(Voucher{
		Name: spec.Name, Duration: spec.DurationMinutes, Price: price,
		DataLimit: spec.DataLimitMB, UploadLimit: spec.UploadLimitKbit,
		DownloadLimit: spec.DownloadLimitKbit, IsReusable: spec.Reusable,
		IdleTimeout: spec.IdleTimeoutMinutes,
		MaxDevices:  spec.MaxDevices, PaymentOrderID: order.ID,
	}, runtime, "")
	if err != nil {
		return order, Voucher{}, fmt.Errorf("create paid voucher: %w", err)
	}
	linked, err := savePaymentOrderVoucherLink(order.ID, created.ID)
	if err != nil {
		return order, created, fmt.Errorf("persist payment order voucher link: %w", err)
	}
	return linked, created, nil
}

func fulfillVerifiedPaymentOrder(orderID string, runtime *nftRuntime) (PaymentOrder, Voucher, error) {
	paymentFulfillmentMu.Lock()
	defer paymentFulfillmentMu.Unlock()
	order, err := loadPaymentOrder(orderID)
	if err != nil {
		return PaymentOrder{}, Voucher{}, err
	}
	return fulfillVerifiedPaymentOrderLocked(order, runtime)
}

// Refund/reversal cleanup is retryable. A failed deauthentication leaves the
// durable voucher record intact; an already deleted voucher is idempotently done.
func revokePaymentVoucherForOrder(order PaymentOrder, runtime *nftRuntime, deauth func(string) error) error {
	if order.Status != "refunded" && order.Status != "reversed" {
		return errors.New("payment order is not refunded or reversed")
	}
	if runtime == nil || deauth == nil {
		return errors.New("missing voucher revocation dependency")
	}
	voucher, found, err := findVoucherForPaymentOrder(order)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if order.VoucherID > 0 && voucher.ID != order.VoucherID {
		return errors.New("refusing to revoke a voucher different from the order link")
	}
	if err := deleteVoucherWithCleanup(voucher.ID, runtime, deauth); err != nil {
		return fmt.Errorf("revoke refunded payment voucher %d: %w", voucher.ID, err)
	}
	return nil
}

func adminRetryPaymentOrderHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, `{"error":"POST required"}`, http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var payload struct {
		OrderID string `json:"order_id"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil || !validPaymentOrderID(payload.OrderID) {
		http.Error(w, `{"error":"A valid payment order ID is required"}`, http.StatusBadRequest)
		return
	}
	order, err := retryPaymentOrderProcessing(payload.OrderID, newNftRuntime(), deauthenticateVoucherSession)
	if err != nil {
		var rejected paymentNotificationRejectedError
		if errors.As(err, &rejected) {
			http.Error(w, `{"error":"Payment order is not eligible for reconciliation"}`, http.StatusConflict)
		} else if strings.Contains(err.Error(), "payment order not found") {
			http.Error(w, `{"error":"Payment order not found"}`, http.StatusNotFound)
		} else {
			log.Printf("OpenLink payment order reconciliation failed: order_id=%s error=%v", payload.OrderID, err)
			http.Error(w, `{"error":"Payment voucher recovery is pending retry"}`, http.StatusServiceUnavailable)
		}
		return
	}
	response := map[string]interface{}{
		"status": "reconciled", "order_id": order.ID, "payment_status": order.Status,
	}
	if order.VoucherID > 0 {
		response["voucher_id"] = order.VoucherID
	}
	_ = json.NewEncoder(w).Encode(response)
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
		Provider       string              `json:"provider"`
		Plan           string              `json:"plan"`
		AmountMinor    int64               `json:"amount_minor"`
		IdempotencyKey string              `json:"idempotency_key"`
		VoucherSpec    *PaymentVoucherSpec `json:"voucher_spec"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil {
		http.Error(w, `{"error":"Invalid payment order request"}`, http.StatusBadRequest)
		return
	}
	if payload.VoucherSpec == nil {
		http.Error(w, `{"error":"A voucher specification is required"}`, http.StatusBadRequest)
		return
	}
	order, err := createPaymentOrderWithVoucherSpec(
		payload.Provider, payload.Plan, payload.AmountMinor, payload.IdempotencyKey,
		*payload.VoucherSpec, time.Now(),
	)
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
