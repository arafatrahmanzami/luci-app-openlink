package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

type diskState struct {
	Orders []Order          `json:"orders"`
	Tokens map[string]string `json:"checkout_tokens"`
}

type Store struct {
	mu       sync.Mutex
	path     string
	lockFile *os.File
	state    diskState
}

func OpenStore(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("empty payment broker store path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, fmt.Errorf("create payment broker data directory: %w", err)
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open payment broker lock: %w", err)
	}
	if err := lock.Chmod(0600); err != nil {
		_ = lock.Close()
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lock.Close()
		return nil, errors.New("another payment broker process already owns this data store")
	}
	s := &Store{path: path, lockFile: lock, state: diskState{Orders: []Order{}, Tokens: map[string]string{}}}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		_ = s.Close()
		return nil, fmt.Errorf("read payment broker store: %w", err)
	}
	if err == nil {
		if err := json.Unmarshal(data, &s.state); err != nil {
			_ = s.Close()
			return nil, fmt.Errorf("decode payment broker store: %w", err)
		}
		if s.state.Orders == nil {
			_ = s.Close()
			return nil, errors.New("payment broker store has a null order list")
		}
		if s.state.Tokens == nil {
			s.state.Tokens = make(map[string]string)
		}
		// Existing pre-provider-selection orders all belonged to the original
		// SSLCOMMERZ-only broker. Preserve them during schema evolution.
		for i := range s.state.Orders {
			if s.state.Orders[i].Provider == "" {
				s.state.Orders[i].Provider = "sslcommerz"
			}
		}
		if len(s.state.Orders) > 20000 {
			_ = s.Close()
			return nil, errors.New("payment broker store exceeds the configured order limit")
		}
		if err := s.validateState(); err != nil {
			_ = s.Close()
			return nil, err
		}
	}
	if err := s.persistLocked(); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	if s == nil || s.lockFile == nil {
		return nil
	}
	_ = syscall.Flock(int(s.lockFile.Fd()), syscall.LOCK_UN)
	err := s.lockFile.Close()
	s.lockFile = nil
	return err
}

func (s *Store) validateState() error {
	seen := make(map[string]struct{}, len(s.state.Orders))
	transactions := make(map[string]struct{}, len(s.state.Orders))
	invoiceIDs := make(map[string]struct{}, len(s.state.Orders))
	rocketReferences := make(map[string]string, len(s.state.Orders))
	rocketBillNumbers := make(map[string]string, len(s.state.Orders))
	for _, order := range s.state.Orders {
		if len(order.ID) != 32 || order.SiteID == "" || !isToken(order.SiteID) ||
			!validGatewayProvider(order.Provider) ||
			(order.ProviderMode != "" && order.ProviderMode != "sandbox" && order.ProviderMode != "live") ||
			((order.ProviderMode == "") != (order.ProviderCredentialID == "")) ||
			(order.ProviderCredentialID != "" && (len(order.ProviderCredentialID) != 64 || !isToken(order.ProviderCredentialID))) ||
			!isToken(order.Plan) || len(order.Plan) > 64 ||
			order.AmountMinor < minAmountMinor || order.AmountMinor > maxAmountMinor || order.Currency != "BDT" ||
			!isToken(order.TransactionID) || len(order.TransactionID) > 30 ||
			order.CreatedAt.IsZero() || order.UpdatedAt.IsZero() {
			return errors.New("payment broker store contains an invalid order")
		}
		if order.BankTransactionID != "" &&
			(len(order.BankTransactionID) > 80 || !isToken(order.BankTransactionID)) {
			return errors.New("payment broker store contains an invalid bank transaction ID")
		}
		if order.InvoiceID != "" {
			if order.Provider != "sslcommerz" || !validSSLCommerzInvoiceID(order.InvoiceID) ||
				!validProviderGatewayURL(order.InvoicePaymentURL, "sslcommerz") ||
				len(order.BanglaQRData) > 500 {
				return errors.New("payment broker store contains invalid SSLCOMMERZ invoice metadata")
			}
			invoiceKey := order.Provider + ":" + order.InvoiceID
			if _, exists := invoiceIDs[invoiceKey]; exists {
				return errors.New("payment broker store contains duplicate SSLCOMMERZ invoice IDs")
			}
			invoiceIDs[invoiceKey] = struct{}{}
			for _, r := range order.BanglaQRData {
				if r < 0x20 || r == 0x7f {
					return errors.New("payment broker store contains invalid Bangla QR data")
				}
			}
		} else if order.InvoicePaymentURL != "" || order.BanglaQRData != "" {
			return errors.New("payment broker store contains invoice payload without an invoice ID")
		}
		if order.Provider == "rocketbillpay" {
			if !validRocketBillPayToken(order.BillNumber, 8, 30) {
				return errors.New("payment broker store contains an invalid Rocket bill number")
			}
		} else if order.BillNumber != "" {
			return errors.New("payment broker store contains a bill number for a non-Rocket provider")
		}
		if order.PendingTransactionID != "" &&
			(order.Provider != "rocketbillpay" || !validRocketBillPayTrxID(order.PendingTransactionID) || order.Status != "awaiting_payment" || order.BankTransactionID != "") {
			return errors.New("payment broker store contains an invalid pending Rocket TrxID")
		}
		if !validProviderPaymentChannel(order.PaymentChannel) {
			return errors.New("payment broker store contains invalid payment channel metadata")
		}
		switch order.Status {
		case "pending", "initiating", "initiation_unknown", "awaiting_payment", "verified", "risk_review", "failed", "cancelled", "refunded":
		default:
			return errors.New("payment broker store contains an invalid payment status")
		}
		switch order.RefundStatus {
		case "":
			if order.RefundTransID != "" || order.RefundRefID != "" ||
				order.RefundAmountMinor != 0 || order.RefundRemarks != "" {
				return errors.New("payment broker store contains refund metadata without a refund state")
			}
		case "initiating", "unknown", "processing", "failed", "cancelled", "refunded":
			if !strings.HasPrefix(order.RefundTransID, "OLR") ||
				!isToken(order.RefundTransID) || len(order.RefundTransID) > 30 ||
				order.RefundAmountMinor != order.AmountMinor ||
				strings.TrimSpace(order.RefundRemarks) == "" || len(order.RefundRemarks) > 255 {
				return errors.New("payment broker store contains invalid refund metadata")
			}
			for _, r := range order.RefundRemarks {
				if r < 0x20 || r == 0x7f {
					return errors.New("payment broker store contains invalid refund remarks")
				}
			}
			if order.RefundRefID != "" && (!isToken(order.RefundRefID) || len(order.RefundRefID) > 50) {
				return errors.New("payment broker store contains an invalid refund reference ID")
			}
			if (order.RefundStatus == "processing" || order.RefundStatus == "cancelled" || order.RefundStatus == "refunded") &&
				order.RefundRefID == "" {
				return errors.New("payment broker store is missing a provider refund reference ID")
			}
			if (order.RefundStatus == "initiating" || order.RefundStatus == "unknown" || order.RefundStatus == "failed") &&
				order.RefundRefID != "" {
				return errors.New("payment broker store has a refund reference in an invalid state")
			}
			if order.RefundStatus == "refunded" && order.Status != "refunded" {
				return errors.New("payment broker store has a completed refund without a refunded payment state")
			}
			if order.RefundStatus != "refunded" && order.Status == "refunded" {
				return errors.New("payment broker store has a refunded payment without a completed refund state")
			}
		default:
			return errors.New("payment broker store contains an invalid refund state")
		}
		if _, err := hex.DecodeString(order.ID); err != nil {
			return errors.New("payment broker store contains an invalid order ID")
		}
		if _, ok := seen[order.ID]; ok {
			return errors.New("payment broker store contains duplicate order IDs")
		}
		transactionKey := order.Provider + ":" + order.TransactionID
		if _, ok := transactions[transactionKey]; ok {
			return errors.New("payment broker store contains duplicate provider transaction IDs")
		}
		seen[order.ID] = struct{}{}
		transactions[transactionKey] = struct{}{}
		if order.Provider == "rocketbillpay" {
			if existing, duplicate := rocketBillNumbers[order.BillNumber]; duplicate && existing != order.ID {
				return errors.New("payment broker store contains a duplicate Rocket bill number")
			}
			rocketBillNumbers[order.BillNumber] = order.ID
			for _, reference := range []string{order.BankTransactionID, order.PendingTransactionID} {
				if reference == "" { continue }
				if existing, duplicate := rocketReferences[reference]; duplicate && existing != order.ID {
					return errors.New("payment broker store contains a reused Rocket Bill Pay TrxID")
				}
				rocketReferences[reference] = order.ID
			}
		}
		if _, ok := s.state.Tokens[order.ID]; !ok {
			return errors.New("payment broker store is missing an order checkout token")
		}
	}
	return nil
}

func (s *Store) persistLocked() error {
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".payment-broker-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(s.path))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return err
	}
	return nil
}

func newOpaqueToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func newTransactionID() (string, error) {
	var raw [14]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "OL" + strings.ToUpper(hex.EncodeToString(raw[:])), nil
}

func sameOrderRequest(order Order, site string, req CreateOrderRequest) bool {
	provider := req.Provider
	if provider == "" {
		provider = "sslcommerz"
	}
	return order.SiteID == site && order.Provider == provider && order.Plan == req.Plan &&
		order.AmountMinor == req.AmountMinor && order.Currency == req.Currency &&
		order.VoucherSpec == req.VoucherSpec
}

func (s *Store) CreateOrder(site string, req CreateOrderRequest) (Order, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.state.Orders {
		if existing.ID != req.OrderID {
			continue
		}
		token := s.state.Tokens[existing.ID]
		if token == "" || !sameOrderRequest(existing, site, req) {
			return Order{}, "", errors.New("order ID was reused with different site or terms")
		}
		return existing, token, nil
	}
	token, err := newOpaqueToken()
	if err != nil {
		return Order{}, "", err
	}
	transactionID, err := newTransactionID()
	if err != nil {
		return Order{}, "", err
	}
	now := time.Now().UTC()
	provider := req.Provider
	if provider == "" {
		provider = "sslcommerz"
	}
	if provider == "rocketbillpay" {
		if !validRocketBillPayToken(req.BillNumber, 8, 30) {
			return Order{}, "", errors.New("Rocket Bill Pay order requires a unique generated bill number")
		}
		for _, existing := range s.state.Orders {
			if existing.Provider == "rocketbillpay" && existing.BillNumber == req.BillNumber {
				return Order{}, "", errors.New("generated Rocket bill number is already in use")
			}
		}
	} else if req.BillNumber != "" {
		return Order{}, "", errors.New("bill number is only valid for Rocket Bill Pay")
	}
	order := Order{
		ID: req.OrderID, SiteID: site, Provider: provider,
		ProviderMode: req.ProviderMode, ProviderCredentialID: req.ProviderCredentialID,
		Plan: req.Plan, AmountMinor: req.AmountMinor,
		Currency: req.Currency, VoucherSpec: req.VoucherSpec, TransactionID: transactionID,
		BillNumber: req.BillNumber,
		Status: "pending", CreatedAt: now, UpdatedAt: now,
	}
	s.state.Orders = append(s.state.Orders, order)
	s.state.Tokens[order.ID] = token
	if err := s.persistLocked(); err != nil {
		s.state.Orders = s.state.Orders[:len(s.state.Orders)-1]
		delete(s.state.Tokens, order.ID)
		return Order{}, "", err
	}
	return order, token, nil
}

func (s *Store) GetOrderByProviderTransaction(provider, transactionID string) (Order, error) {
	if !validGatewayProvider(provider) || transactionID == "" {
		return Order{}, os.ErrNotExist
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, order := range s.state.Orders {
		if order.Provider == provider && order.TransactionID == transactionID {
			return order, nil
		}
	}
	return Order{}, os.ErrNotExist
}

func (s *Store) GetOrderByProviderInvoiceID(provider, invoiceID string) (Order, error) {
	if provider != "sslcommerz" || !validSSLCommerzInvoiceID(invoiceID) {
		return Order{}, os.ErrNotExist
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var found Order
	matched := false
	for _, order := range s.state.Orders {
		if order.Provider != provider || order.InvoiceID != invoiceID {
			continue
		}
		if matched {
			return Order{}, errors.New("SSLCOMMERZ invoice ID is associated with multiple OpenLink orders")
		}
		found = order
		matched = true
	}
	if !matched {
		return Order{}, os.ErrNotExist
	}
	return found, nil
}

func (s *Store) GetOrderByProviderSessionKey(provider, sessionKey string) (Order, error) {
	if !validGatewayProvider(provider) || sessionKey == "" || len(sessionKey) > 80 || !isToken(sessionKey) {
		return Order{}, os.ErrNotExist
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, order := range s.state.Orders {
		if order.Provider == provider && order.SessionKey == sessionKey {
			return order, nil
		}
	}
	return Order{}, os.ErrNotExist
}

func (s *Store) GetOrder(site, id string) (Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, order := range s.state.Orders {
		if order.SiteID == site && order.ID == id {
			return order, nil
		}
	}
	return Order{}, os.ErrNotExist
}

func (s *Store) FindVerifiedSandboxOrder(provider, credentialID string) (Order, bool) {
	if s == nil || !validGatewayProvider(provider) || len(credentialID) != 64 || !isToken(credentialID) {
		return Order{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var best Order
	found := false
	for _, order := range s.state.Orders {
		if order.Provider != provider || order.ProviderMode != "sandbox" ||
			order.ProviderCredentialID != credentialID || order.Status != "verified" ||
			order.ValidationID == "" || order.RefundStatus != "" {
			continue
		}
		if !found || order.CreatedAt.After(best.CreatedAt) {
			best, found = order, true
		}
	}
	return best, found
}

func (s *Store) HasVerifiedSandboxOrder(provider, orderID, credentialID string) bool {
	if s == nil || !validGatewayProvider(provider) || !validSandboxProofOrderID(orderID) ||
		len(credentialID) != 64 || !isToken(credentialID) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, order := range s.state.Orders {
		if order.ID == orderID && order.Provider == provider && order.ProviderMode == "sandbox" &&
			order.ProviderCredentialID == credentialID && order.Status == "verified" &&
			order.ValidationID != "" && order.RefundStatus == "" {
			return true
		}
	}
	return false
}

func (s *Store) GetByToken(token string) (Order, error) {
	if len(token) < 40 || len(token) > 64 {
		return Order{}, os.ErrNotExist
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, order := range s.state.Orders {
		stored := s.state.Tokens[order.ID]
		if stored != "" && subtle.ConstantTimeCompare([]byte(stored), []byte(token)) == 1 {
			return order, nil
		}
	}
	return Order{}, os.ErrNotExist
}

func (s *Store) mutate(id string, fn func(*Order) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Orders {
		if s.state.Orders[i].ID != id {
			continue
		}
		old := s.state.Orders[i]
		if err := fn(&s.state.Orders[i]); err != nil {
			return err
		}
		s.state.Orders[i].UpdatedAt = time.Now().UTC()
		if err := s.persistLocked(); err != nil {
			s.state.Orders[i] = old
			return err
		}
		return nil
	}
	return os.ErrNotExist
}

func (s *Store) BeginCheckout(id string) (Order, error) {
	err := s.mutate(id, func(order *Order) error {
		if order.Status != "pending" {
			return errors.New("order is not pending")
		}
		order.Status = "initiating"
		return nil
	})
	if err != nil {
		return Order{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, order := range s.state.Orders {
		if order.ID == id {
			return order, nil
		}
	}
	return Order{}, os.ErrNotExist
}

func validProviderGatewayURL(raw, provider string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" ||
		(u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch provider {
	case "sslcommerz":
		return validGatewayURL(raw, "")
	case "bkash":
		return host == "bka.sh" || strings.HasSuffix(host, ".bka.sh")
	case "paystation":
		return host == "sandbox.paystation.com.bd" || host == "api.paystation.com.bd"
	case "shurjopay":
		return host == "sandbox.securepay.shurjopayment.com" || host == "securepay.shurjopayment.com"
	default:
		return false
	}
}

func (s *Store) MarkAwaitingBillPayment(id string) error {
	return s.mutate(id, func(order *Order) error {
		if order.Provider != "rocketbillpay" {
			return errors.New("order is not a Rocket Bill Pay order")
		}
		if order.Status == "awaiting_payment" && order.GatewayURL == "" {
			return nil
		}
		if order.Status != "pending" {
			return errors.New("Rocket Bill Pay order is not pending")
		}
		order.SessionKey = order.BillNumber
		order.GatewayURL = ""
		order.Status = "awaiting_payment"
		return nil
	})
}

// ClaimRocketTransaction reserves a submitted TrxID before the remote query.
// This prevents simultaneous reuse while a provider lookup is pending.
func (s *Store) ClaimRocketTransaction(orderID, trxID string) error {
	if !validRocketBillPayTrxID(trxID) {
		return errors.New("invalid Rocket TrxID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Orders {
		order := &s.state.Orders[i]
		if order.ID != orderID { continue }
		if order.Provider != "rocketbillpay" || order.Status != "awaiting_payment" {
			return errors.New("order is not awaiting Rocket Bill Pay")
		}
		if order.BankTransactionID != "" {
			return errors.New("this order already has a verified Rocket TrxID")
		}
		if order.PendingTransactionID != "" && order.PendingTransactionID != trxID {
			return errors.New("a previous TrxID is still being reconciled; retry that same TrxID before submitting another")
		}
		for _, other := range s.state.Orders {
			if other.ID == orderID || other.Provider != "rocketbillpay" { continue }
			if other.BankTransactionID == trxID || other.PendingTransactionID == trxID {
				return errors.New("this Rocket TrxID is already linked to another OpenLink order")
			}
		}
		if order.PendingTransactionID == trxID { return nil }
		old := *order
		order.PendingTransactionID = trxID
		order.UpdatedAt = time.Now().UTC()
		if err := s.persistLocked(); err != nil {
			*order = old
			return errors.New("Rocket TrxID reservation could not be stored")
		}
		return nil
	}
	return os.ErrNotExist
}

func (s *Store) ClearPendingRocketTransaction(orderID, trxID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Orders {
		order := &s.state.Orders[i]
		if order.ID != orderID { continue }
		if order.Provider != "rocketbillpay" || order.PendingTransactionID != trxID {
			return errors.New("Rocket pending TrxID does not match this order")
		}
		old := *order
		order.PendingTransactionID = ""
		order.UpdatedAt = time.Now().UTC()
		if err := s.persistLocked(); err != nil {
			*order = old
			return errors.New("Rocket pending TrxID could not be released")
		}
		return nil
	}
	return os.ErrNotExist
}

func (s *Store) MarkAwaitingInvoicePayment(id, invoiceID, paymentURL, banglaQRData string) error {
	if !validSSLCommerzInvoiceID(invoiceID) ||
		!validProviderGatewayURL(paymentURL, "sslcommerz") || len(banglaQRData) > 500 {
		return errors.New("invalid SSLCOMMERZ invoice response")
	}
	for _, r := range banglaQRData {
		if r < 0x20 || r == 0x7f {
			return errors.New("invalid SSLCOMMERZ Bangla QR data")
		}
	}
	return s.mutate(id, func(order *Order) error {
		if order.Provider != "sslcommerz" || order.Status != "initiating" {
			return errors.New("order is not an initiating SSLCOMMERZ checkout")
		}
		order.InvoiceID = invoiceID
		order.InvoicePaymentURL = paymentURL
		order.BanglaQRData = banglaQRData
		order.SessionKey = ""
		order.GatewayURL = ""
		order.Status = "awaiting_payment"
		return nil
	})
}

func (s *Store) MarkAwaitingPayment(id, sessionKey, gatewayURL string) error {
	if sessionKey == "" || len(sessionKey) > 128 {
		return errors.New("invalid provider session")
	}
	return s.mutate(id, func(order *Order) error {
		if order.Status != "initiating" {
			return errors.New("order is not initiating")
		}
		if !validProviderGatewayURL(gatewayURL, order.Provider) {
			return errors.New("provider checkout URL is not valid for the stored payment provider")
		}
		order.SessionKey = sessionKey
		order.GatewayURL = gatewayURL
		order.Status = "awaiting_payment"
		return nil
	})
}

func (s *Store) MarkInitiationUnknown(id string) error {
	return s.mutate(id, func(order *Order) error {
		if order.Status != "initiating" {
			return errors.New("order is not initiating")
		}
		order.Status = "initiation_unknown"
		return nil
	})
}

func validProviderPaymentChannel(value string) bool {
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

func (s *Store) ApplyValidation(v ProviderValidation) error {
	if v.Provider == "" {
		v.Provider = "sslcommerz"
	}
	if !validGatewayProvider(v.Provider) || v.TranID == "" || v.AmountMinor < minAmountMinor || v.AmountMinor > maxAmountMinor || v.Currency != "BDT" {
		return errors.New("invalid provider validation result")
	}
	if (v.Status == "VALID" || v.Status == "VALIDATED") && v.ValID == "" {
		return errors.New("successful provider validation is missing its validation ID")
	}
	if v.BankTransactionID != "" && (len(v.BankTransactionID) > 80 || !isToken(v.BankTransactionID)) {
		return errors.New("invalid provider bank transaction ID")
	}
	if !validProviderPaymentChannel(v.PaymentChannel) {
		return errors.New("provider payment channel metadata is invalid")
	}
	return s.mutateByProviderTransaction(v.Provider, v.TranID, func(order *Order) error {
		if order.AmountMinor != v.AmountMinor || order.Currency != v.Currency {
			return errors.New("validated provider amount or currency does not match order")
		}
		if v.Provider == "rocketbillpay" {
			if v.Status == "VALIDATED" && (order.PendingTransactionID == "" || order.PendingTransactionID != v.BankTransactionID) {
				return errors.New("Rocket payment validation is not bound to the reserved TrxID")
			}
			if v.BankTransactionID != "" {
				for _, other := range s.state.Orders {
					if other.ID != order.ID && other.Provider == "rocketbillpay" &&
						(other.BankTransactionID == v.BankTransactionID || other.PendingTransactionID == v.BankTransactionID) {
						return errors.New("Rocket TrxID has already been used for another order")
					}
				}
			}
		}
		if order.ValidationID != "" {
			if order.ValidationID == v.ValID && (order.Status == "verified" || order.Status == "risk_review" || order.Status == "failed" || order.Status == "cancelled") {
				if order.PaymentChannel == "" && v.PaymentChannel != "" {
					order.PaymentChannel = strings.TrimSpace(v.PaymentChannel)
				}
				return nil
			}
			return errors.New("order already has a different provider validation")
		}
		eventID, err := newOpaqueToken()
		if err != nil {
			return fmt.Errorf("generate provider event ID: %w", err)
		}
		switch v.Status {
		case "VALID", "VALIDATED":
			if order.Status != "pending" && order.Status != "initiating" &&
				order.Status != "initiation_unknown" && order.Status != "awaiting_payment" {
				return errors.New("order is not eligible for successful validation")
			}
			order.ValidationID = v.ValID
			order.BankTransactionID = v.BankTransactionID
			order.PendingTransactionID = ""
			order.PaymentChannel = strings.TrimSpace(v.PaymentChannel)
			order.RiskLevel = v.RiskLevel
			if v.RiskLevel == "1" {
				order.Status = "risk_review"
			} else {
				order.Status = "verified"
			}
		case "FAILED":
			if order.Status != "pending" && order.Status != "initiating" &&
				order.Status != "initiation_unknown" && order.Status != "awaiting_payment" {
				return errors.New("order is not eligible for failed validation")
			}
			order.ValidationID = v.ValID
			if v.Provider != "rocketbillpay" { order.BankTransactionID = v.BankTransactionID }
			order.PendingTransactionID = ""
			order.PaymentChannel = strings.TrimSpace(v.PaymentChannel)
			order.Status = "failed"
		case "CANCELLED":
			if order.Status != "pending" && order.Status != "initiating" &&
				order.Status != "initiation_unknown" && order.Status != "awaiting_payment" {
				return errors.New("order is not eligible for cancelled validation")
			}
			order.ValidationID = v.ValID
			if v.Provider != "rocketbillpay" { order.BankTransactionID = v.BankTransactionID }
			order.PendingTransactionID = ""
			order.PaymentChannel = strings.TrimSpace(v.PaymentChannel)
			order.Status = "cancelled"
		default:
			return fmt.Errorf("unsupported provider status %q", v.Status)
		}
		order.EventID = eventID
		return nil
	})
}

func (s *Store) mutateByTransaction(tranID string, fn func(*Order) error) error {
	return s.mutateByProviderTransaction("sslcommerz", tranID, fn)
}

func (s *Store) mutateByProviderTransaction(provider, tranID string, fn func(*Order) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Orders {
		if s.state.Orders[i].Provider != provider || s.state.Orders[i].TransactionID != tranID {
			continue
		}
		old := s.state.Orders[i]
		if err := fn(&s.state.Orders[i]); err != nil {
			return err
		}
		s.state.Orders[i].UpdatedAt = time.Now().UTC()
		if err := s.persistLocked(); err != nil {
			s.state.Orders[i] = old
			return err
		}
		return nil
	}
	return errors.New("provider transaction does not match a known order")
}

func newRefundTransactionID() (string, error) {
	var raw [13]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "OLR" + strings.ToUpper(hex.EncodeToString(raw[:])), nil
}

func (s *Store) PrepareFullRefund(site, id, remarks string) (Order, bool, error) {
	remarks = strings.TrimSpace(remarks)
	if len(remarks) == 0 || len(remarks) > 255 {
		return Order{}, false, errors.New("refund remarks must contain 1 to 255 characters")
	}
	for _, r := range remarks {
		if r < 0x20 || r == 0x7f {
			return Order{}, false, errors.New("refund remarks contain a control character")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Orders {
		order := &s.state.Orders[i]
		if order.SiteID != site || order.ID != id {
			continue
		}
		if order.Status == "refunded" || order.RefundStatus == "refunded" {
			return *order, false, nil
		}
		if order.RefundStatus == "cancelled" {
			return Order{}, false, errors.New("provider refund status is cancelled; manual merchant review is required before another refund attempt")
		}
		if order.Provider == "bkash" && order.RefundStatus == "unknown" {
			return Order{}, false, errors.New("bKash refund outcome is unknown; automatic retry is disabled until the merchant checks the provider refund record")
		}
		if order.RefundStatus == "processing" || order.RefundStatus == "initiating" || order.RefundStatus == "unknown" {
			if order.RefundRemarks != remarks || order.RefundAmountMinor != order.AmountMinor {
				return Order{}, false, errors.New("a different refund request is already active for this order")
			}
			// Another request already owns an in-flight initiation. Only an
			// explicitly unknown outcome is eligible for a same-ID retry.
			return *order, order.RefundStatus == "unknown", nil
		}
		if order.Status != "verified" {
			return Order{}, false, errors.New("only a verified payment can be refunded")
		}
		if order.BankTransactionID == "" || len(order.BankTransactionID) > 80 || !isToken(order.BankTransactionID) {
			return Order{}, false, errors.New("bank transaction reference is missing; manual merchant review is required")
		}
		transactionID, err := newRefundTransactionID()
		if err != nil {
			return Order{}, false, fmt.Errorf("generate refund transaction ID: %w", err)
		}
		old := *order
		order.RefundTransID = transactionID
		order.RefundRefID = ""
		order.RefundAmountMinor = order.AmountMinor
		order.RefundRemarks = remarks
		order.RefundStatus = "initiating"
		order.UpdatedAt = time.Now().UTC()
		if err := s.persistLocked(); err != nil {
			*order = old
			return Order{}, false, err
		}
		return *order, true, nil
	}
	return Order{}, false, os.ErrNotExist
}

func (s *Store) MarkRefundUnknown(site, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Orders {
		order := &s.state.Orders[i]
		if order.SiteID != site || order.ID != id {
			continue
		}
		if order.RefundStatus != "initiating" {
			return errors.New("refund is not in initiation state")
		}
		old := *order
		order.RefundStatus = "unknown"
		order.UpdatedAt = time.Now().UTC()
		if err := s.persistLocked(); err != nil {
			*order = old
			return err
		}
		return nil
	}
	return os.ErrNotExist
}

func (s *Store) RecordRefundStart(site, id, status, refundRefID string) error {
	if status != "success" && status != "processing" && status != "failed" {
		return errors.New("unsupported provider refund initiation status")
	}
	if (status == "success" || status == "processing") && (!isToken(refundRefID) || len(refundRefID) > 50) {
		return errors.New("provider refund reference ID is invalid")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Orders {
		order := &s.state.Orders[i]
		if order.SiteID != site || order.ID != id {
			continue
		}
		if order.Status != "verified" || (order.RefundStatus != "initiating" && order.RefundStatus != "unknown") {
			return errors.New("payment order is not eligible to record refund initiation")
		}
		old := *order
		if status == "failed" {
			order.RefundStatus = "failed"
			order.RefundRefID = ""
		} else {
			order.RefundStatus = "processing"
			order.RefundRefID = refundRefID
		}
		order.UpdatedAt = time.Now().UTC()
		if err := s.persistLocked(); err != nil {
			*order = old
			return err
		}
		return nil
	}
	return os.ErrNotExist
}

func (s *Store) ApplyRefundStatus(site, id string, result RefundStatusResult) error {
	if result.Status != "refunded" && result.Status != "processing" && result.Status != "cancelled" {
		return errors.New("unsupported provider refund status")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Orders {
		order := &s.state.Orders[i]
		if order.SiteID != site || order.ID != id {
			continue
		}
		if order.Status == "refunded" || order.RefundStatus == "refunded" {
			if result.Status == "refunded" && result.RefundRefID == order.RefundRefID &&
				result.BankTransactionID == order.BankTransactionID && result.TransactionID == order.TransactionID {
				return nil
			}
			return errors.New("a completed refund cannot be changed by a later provider response")
		}
		if order.Status != "verified" {
			return errors.New("payment order is not eligible for refund status reconciliation")
		}
		if order.RefundStatus != "processing" || order.RefundRefID == "" || result.RefundRefID != order.RefundRefID ||
			result.BankTransactionID != order.BankTransactionID || result.TransactionID != order.TransactionID {
			return errors.New("provider refund status does not match the stored payment transaction")
		}
		old := *order
		order.RefundStatus = result.Status
		if result.Status == "refunded" {
			if order.Status != "refunded" {
				eventID, err := newOpaqueToken()
				if err != nil { return fmt.Errorf("generate refund event ID: %w", err) }
				order.EventID = eventID
			}
			order.Status = "refunded"
		}
		order.UpdatedAt = time.Now().UTC()
		if err := s.persistLocked(); err != nil {
			*order = old
			return err
		}
		return nil
	}
	return os.ErrNotExist
}
