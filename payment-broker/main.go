package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"sort"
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

type OrderTransactionQuerier interface {
	QueryOrder(context.Context, Order) (ProviderValidation, bool, error)
}
type ReturnPaymentVerifier interface {
	VerifyReturn(context.Context, Order) (ProviderValidation, bool, error)
}
type OrderRefundQuerier interface {
	QueryRefundForOrder(context.Context, Order) (RefundStatusResult, error)
}

type Config struct {
	ListenAddr  string
	PublicURL   string
	StorePath   string
	ArchiveDir  string
	TLSCertFile string
	TLSKeyFile  string
	SiteKeys       map[string][]byte
	SiteReturnURLs map[string]string
	Providers      map[string]PaymentGateway
	Provider       PaymentGateway // legacy single-SSLCOMMERZ test/config field
	ProviderConfigs *ProviderConfigStore
	IdentityConfig  IdentityProviderConfig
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
	OrderID              string      `json:"order_id"`
	Provider             string      `json:"provider"`
	Plan                 string      `json:"plan"`
	AmountMinor          int64       `json:"amount_minor"`
	Currency             string      `json:"currency"`
	VoucherSpec          VoucherSpec `json:"voucher_spec"`
	BillNumber           string      `json:"-"`
	ProviderMode         string      `json:"-"`
	ProviderCredentialID string      `json:"-"`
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
	Provider         string      `json:"provider"`
	ProviderMode     string      `json:"provider_mode,omitempty"`
	ProviderCredentialID string `json:"provider_credential_id,omitempty"`
	Plan             string      `json:"plan"`
	AmountMinor      int64       `json:"amount_minor"`
	Currency         string      `json:"currency"`
	VoucherSpec      VoucherSpec `json:"voucher_spec"`
	TransactionID    string      `json:"transaction_id"`
	BillNumber       string      `json:"bill_number,omitempty"`
	EventID          string      `json:"event_id,omitempty"`
	CheckoutTokenHash string     `json:"-"`
	Status           string      `json:"status"`
	SessionKey       string      `json:"-"`
	GatewayURL       string      `json:"-"`
	InvoiceID        string      `json:"invoice_id,omitempty"`
	InvoicePaymentURL string     `json:"invoice_payment_url,omitempty"`
	BanglaQRData     string      `json:"bangla_qr_data,omitempty"`
	ValidationID     string      `json:"validation_id,omitempty"`
	BankTransactionID string     `json:"bank_transaction_id,omitempty"`
	PendingTransactionID string  `json:"pending_transaction_id,omitempty"`
	PaymentChannel   string      `json:"payment_channel,omitempty"`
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
	Provider       string    `json:"provider"`
	Plan           string    `json:"plan"`
	AmountMinor    int64     `json:"amount_minor"`
	Currency       string    `json:"currency"`
	Status         string    `json:"status"`
	TransactionID  string    `json:"transaction_id"`
	BillNumber     string    `json:"bill_number,omitempty"`
	EventID        string    `json:"event_id,omitempty"`
	RefundStatus   string    `json:"refund_status,omitempty"`
	RefundAmountMinor int64 `json:"refund_amount_minor,omitempty"`
	CheckoutURL    string    `json:"checkout_url,omitempty"`
	ValidationID   string    `json:"validation_id,omitempty"`
	PaymentChannel string    `json:"payment_channel,omitempty"`
	RiskLevel      string    `json:"risk_level,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type Server struct {
	config       Config
	store        *Store
	providerMu   sync.RWMutex
	nonceMu      sync.Mutex
	nonces       map[string]time.Time
	reconcileMu  sync.Mutex
	reconcileAt  map[string]time.Time
	identity     *IdentityService
}

func NewServer(cfg Config, store *Store) (*Server, error) {
	if store == nil {
		return nil, errors.New("payment broker requires a store")
	}
	if cfg.Providers == nil {
		cfg.Providers = make(map[string]PaymentGateway)
	}
	if len(cfg.Providers) == 0 && cfg.Provider != nil {
		cfg.Providers["sslcommerz"] = cfg.Provider
	}
	if cfg.ProviderConfigs != nil {
		for name, record := range cfg.ProviderConfigs.Records() {
			gateway, err := newProviderFromRecord(cfg.ProviderConfigs.fingerprintKey[:], name, record)
			if err != nil {
				return nil, errors.New("stored provider configuration is invalid")
			}
			cfg.Providers[name] = gateway
		}
	}
	if len(cfg.Providers) == 0 && cfg.ProviderConfigs == nil {
		return nil, errors.New("payment broker requires a provider configuration store")
	}
	for name, provider := range cfg.Providers {
		if !validGatewayProvider(name) || provider == nil {
			return nil, errors.New("payment broker has an invalid provider registry")
		}
	}
	u, err := url.Parse(cfg.PublicURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("PUBLIC_URL must be an HTTPS origin or base path without credentials, query or fragment")
	}
	if cfg.ArchiveDir == "" {
		cfg.ArchiveDir = filepath.Join(filepath.Dir(cfg.StorePath), "manual-payment-archive-backups")
	}
	if cfg.ListenAddr == "" || len(cfg.SiteKeys) == 0 {
		return nil, errors.New("listen address and at least one site key are required")
	}
	for site := range cfg.SiteKeys {
		if cfg.SiteReturnURLs[site] == "" {
			return nil, fmt.Errorf("a return URL is required for site %q", site)
		}
	}
	identity, err := NewIdentityService(cfg.PublicURL, cfg.SiteKeys, cfg.SiteReturnURLs, cfg.IdentityConfig)
	if err != nil {
		return nil, err
	}
	return &Server{config: cfg, store: store, nonces: make(map[string]time.Time), reconcileAt: make(map[string]time.Time), identity: identity}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("POST /v1/sites/{site}/identity/flows", s.identityCreate)
	mux.HandleFunc("GET /v1/sites/{site}/identity/flows/{id}", s.identityStatus)
	mux.HandleFunc("POST /v1/sites/{site}/identity/flows/{id}/check", s.identitySMSCheck)
	mux.HandleFunc("GET /identity/google/callback", s.identityGoogleCallback)
	mux.HandleFunc("GET /identity/facebook/callback", s.identityFacebookCallback)
	mux.HandleFunc("GET /v1/sites/{site}/providers", s.siteProviders)
	mux.HandleFunc("GET /v1/sites/{site}/admin/providers", s.siteAdminProviders)
	mux.HandleFunc("POST /v1/sites/{site}/admin/providers/{provider}", s.siteConfigureProvider)
	mux.HandleFunc("PUT /v1/sites/{site}/archives/manual-payment/latest", s.manualPaymentArchiveBackup)
	mux.HandleFunc("GET /v1/sites/{site}/archives/manual-payment/latest", s.manualPaymentArchiveBackup)
	mux.HandleFunc("POST /v1/sites/{site}/orders", s.createOrder)
	mux.HandleFunc("GET /v1/sites/{site}/orders/{id}", s.getOrder)
	mux.HandleFunc("POST /v1/sites/{site}/orders/{id}/refund", s.refundOrder)
	mux.HandleFunc("GET /checkout/{token}", s.checkoutPage)
	mux.HandleFunc("POST /checkout/{token}/start", s.startCheckout)
	mux.HandleFunc("POST /checkout/{token}/rocket/verify", s.rocketBillPayVerify)
	mux.HandleFunc("GET /checkout/{token}/status", s.checkoutStatus)
	mux.HandleFunc("GET /invoice/{token}", s.invoicePage)
	mux.HandleFunc("GET /invoice/{token}/qr.png", s.invoiceQR)
	mux.HandleFunc("POST /invoice/{token}/check", s.invoiceCheck)
	mux.HandleFunc("POST /ipn/sslcommerz", s.ipn)
	mux.HandleFunc("POST /ipn/paystation", s.paystationIPN)
	mux.HandleFunc("POST /ipn/portpos", s.portposIPN)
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
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	// Public health is liveness only; adapter configuration is site-sensitive.
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) siteProviders(w http.ResponseWriter, r *http.Request) {
	site := r.PathValue("site")
	if !s.authenticateSite(r, site, nil) {
		http.Error(w, "unauthorized site request", http.StatusUnauthorized)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "providers": s.configuredProviderNames()})
}

func validGatewayProvider(name string) bool {
	switch name {
	case "sslcommerz", "bkash", "paystation", "shurjopay", "portpos", "aamarpay", "rocketbillpay":
		return true
	default:
		return false
	}
}

func (s *Server) providerFor(name string) PaymentGateway {
	if s == nil {
		return nil
	}
	s.providerMu.RLock()
	defer s.providerMu.RUnlock()
	return s.config.Providers[name]
}

func (s *Server) providerEnabled(name string) bool {
	if s == nil || !validGatewayProvider(name) {
		return false
	}
	if s.config.ProviderConfigs == nil {
		return s.providerFor(name) != nil
	}
	for _, status := range s.config.ProviderConfigs.Statuses() {
		if status.Provider == name {
			return status.Configured && status.Enabled
		}
	}
	return false
}

func (s *Server) providerForOrder(order Order) PaymentGateway {
	if s.config.ProviderConfigs == nil {
		return s.providerFor(order.Provider)
	}
	// New provider-configured orders must carry an immutable environment and
	// credential-version reference. Do not silently validate or refund an
	// unversioned order with whichever merchant credentials happen to be active.
	if order.ProviderCredentialID == "" || order.ProviderMode == "" {
		return nil
	}
	gateway, err := s.config.ProviderConfigs.GatewayForOrder(order.Provider, order.ProviderMode, order.ProviderCredentialID)
	if err != nil {
		return nil
	}
	return gateway
}

func (s *Server) configuredProviderNames() []string {
	if s.config.ProviderConfigs != nil {
		names := make([]string, 0, 7)
		for _, status := range s.config.ProviderConfigs.Statuses() {
			if status.Configured && status.Enabled {
				names = append(names, status.Provider)
			}
		}
		sort.Strings(names)
		return names
	}
	s.providerMu.RLock()
	defer s.providerMu.RUnlock()
	names := make([]string, 0, len(s.config.Providers))
	for name := range s.config.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (s *Server) siteAdminProviders(w http.ResponseWriter, r *http.Request) {
	site := r.PathValue("site")
	if !s.authenticateSite(r, site, nil) {
		http.Error(w, "unauthorized site request", http.StatusUnauthorized)
		return
	}
	if s.config.ProviderConfigs == nil {
		http.Error(w, "provider configuration is unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "providers": s.config.ProviderConfigs.Statuses()})
}

func zeroProviderConfigureRequest(request *ProviderConfigureRequest) {
	if request == nil { return }
	request.SSLCommerzStoreID, request.SSLCommerzPassword = "", ""
	request.SSLCommerzInvoiceRefer = ""
	request.BKashUsername, request.BKashPassword = "", ""
	request.BKashAppKey, request.BKashAppSecret = "", ""
	request.PayStationMerchantID, request.PayStationPassword = "", ""
	request.ShurjoPayUsername, request.ShurjoPayPassword, request.ShurjoPayPrefix = "", "", ""
	request.PortPosAppKey, request.PortPosSecretKey = "", ""
	request.AamarStoreID, request.AamarSignatureKey = "", ""
	request.RocketBillerID, request.RocketAPIUserID = "", ""
	request.RocketAPIPassword, request.RocketAuthUsername, request.RocketAuthPassword = "", "", ""
	request.RocketContractJSON = ""
}

func (s *Server) siteConfigureProvider(w http.ResponseWriter, r *http.Request) {
	site, provider := r.PathValue("site"), r.PathValue("provider")
	if !validGatewayProvider(provider) {
		http.Error(w, "unsupported payment provider", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "invalid provider configuration request", http.StatusBadRequest)
		return
	}
	defer zeroBytes(body)
	if !s.authenticateSite(r, site, body) {
		http.Error(w, "unauthorized site request", http.StatusUnauthorized)
		return
	}
	if s.config.ProviderConfigs == nil {
		http.Error(w, "encrypted provider configuration is unavailable", http.StatusServiceUnavailable)
		return
	}
	var request ProviderConfigureRequest
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		zeroProviderConfigureRequest(&request)
		http.Error(w, "invalid provider configuration request", http.StatusBadRequest)
		return
	}
	defer zeroProviderConfigureRequest(&request)

	mode := strings.ToLower(strings.TrimSpace(request.Mode))
	if request.SandboxTestAccepted {
		if mode != "sandbox" {
			http.Error(w, "sandbox acceptance must be recorded while configuring the sandbox environment", http.StatusBadRequest)
			return
		}
		credentialID, err := s.config.ProviderConfigs.SandboxCredentialFingerprint(provider, request)
		if err != nil {
			http.Error(w, "sandbox acceptance requires the saved provider credentials", http.StatusBadRequest)
			return
		}
		proofOrder, ok := s.store.FindVerifiedSandboxOrder(provider, credentialID)
		if !ok {
			http.Error(w, "sandbox acceptance requires a completed sandbox checkout with provider-verified status using these exact credentials", http.StatusBadRequest)
			return
		}
		request.SandboxProofOrderID = proofOrder.ID
	}

	if mode == "live" && request.Enabled {
		credentialID, proofOrderID, accepted := s.config.ProviderConfigs.SandboxAcceptanceProof(provider)
		if !accepted || !s.store.HasVerifiedSandboxOrder(provider, proofOrderID, credentialID) {
			http.Error(w, "live payments require a matching provider-verified sandbox order; complete the sandbox checkout and status checks first", http.StatusBadRequest)
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	status, gateway, err := s.config.ProviderConfigs.Configure(ctx, provider, request)
	if err != nil {
		// Provider error details and submitted secrets are deliberately not returned.
		http.Error(w, "provider configuration could not be validated or saved", http.StatusBadRequest)
		return
	}
	s.providerMu.Lock()
	s.config.Providers[provider] = gateway
	s.providerMu.Unlock()
	writeJSON(w, http.StatusOK, status)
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

const maxArchiveBackupBytes = 24 * 1024 * 1024
const maxArchiveBackupSnapshots = 30

type archiveBackupEnvelope struct {
	Version          int       `json:"version"`
	Algorithm        string    `json:"algorithm"`
	SiteID           string    `json:"site_id"`
	SnapshotID       string    `json:"snapshot_id"`
	CreatedAt        time.Time `json:"created_at"`
	Nonce            string    `json:"nonce"`
	Ciphertext       string    `json:"ciphertext"`
	CiphertextSHA256 string    `json:"ciphertext_sha256"`
}

type archiveBackupReceipt struct {
	Status           string    `json:"status"`
	SiteID           string    `json:"site_id"`
	SnapshotID       string    `json:"snapshot_id"`
	StoredAt         time.Time `json:"stored_at"`
	RetainedSnapshots int      `json:"retained_snapshots"`
}

func validateArchiveBackupEnvelope(envelope archiveBackupEnvelope, site string) error {
	if envelope.Version != 1 || envelope.Algorithm != "AES-256-GCM" ||
		envelope.SiteID != site || !isToken(site) || envelope.CreatedAt.IsZero() ||
		len(envelope.SnapshotID) != 64 || len(envelope.CiphertextSHA256) != 64 {
		return errors.New("archive backup envelope metadata is invalid")
	}
	if _, err := hex.DecodeString(envelope.SnapshotID); err != nil {
		return errors.New("archive backup snapshot ID is invalid")
	}
	expectedHash, err := hex.DecodeString(envelope.CiphertextSHA256)
	if err != nil || len(expectedHash) != sha256.Size {
		return errors.New("archive backup ciphertext digest is invalid")
	}
	nonce, err := base64.RawStdEncoding.DecodeString(envelope.Nonce)
	if err != nil || len(nonce) != 12 {
		return errors.New("archive backup nonce is invalid")
	}
	ciphertext, err := base64.RawStdEncoding.DecodeString(envelope.Ciphertext)
	if err != nil || len(ciphertext) < 16 || len(ciphertext) > maxArchiveBackupBytes {
		return errors.New("archive backup ciphertext is invalid or exceeds the size limit")
	}
	hash := sha256.Sum256(ciphertext)
	if !hmac.Equal(expectedHash, hash[:]) {
		return errors.New("archive backup ciphertext digest does not match")
	}
	snapshotHash := sha256.Sum256(ciphertext)
	if !hmac.Equal([]byte(strings.ToLower(envelope.SnapshotID)), []byte(hex.EncodeToString(snapshotHash[:]))) {
		return errors.New("archive backup snapshot ID does not match its ciphertext")
	}
	return nil
}

func archiveBackupSiteDirectory(root, site string) (string, error) {
	if !isToken(site) || strings.TrimSpace(root) == "" {
		return "", errors.New("invalid archive backup directory or site")
	}
	siteDigest := sha256.Sum256([]byte(site))
	dir := filepath.Join(root, hex.EncodeToString(siteDigest[:]))
	return dir, nil
}

func writeArchiveBackupSnapshot(root, site string, body []byte, envelope archiveBackupEnvelope, now time.Time) (archiveBackupReceipt, error) {
	if err := validateArchiveBackupEnvelope(envelope, site); err != nil {
		return archiveBackupReceipt{}, err
	}
	if len(body) == 0 || len(body) > maxArchiveBackupBytes {
		return archiveBackupReceipt{}, errors.New("archive backup request exceeds the size limit")
	}
	dir, err := archiveBackupSiteDirectory(root, site)
	if err != nil {
		return archiveBackupReceipt{}, err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return archiveBackupReceipt{}, fmt.Errorf("create archive backup root: %w", err)
	}
	rootInfo, rootErr := os.Lstat(root)
	if rootErr != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return archiveBackupReceipt{}, errors.New("archive backup root is not a regular directory")
	}
	if err := os.Chmod(root, 0700); err != nil {
		return archiveBackupReceipt{}, fmt.Errorf("secure archive backup root: %w", err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return archiveBackupReceipt{}, fmt.Errorf("create archive backup directory: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return archiveBackupReceipt{}, errors.New("archive backup directory is not a regular directory")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return archiveBackupReceipt{}, fmt.Errorf("secure archive backup directory: %w", err)
	}
	fileName := fmt.Sprintf("manual-payment-archive-%020d-%s.enc", envelope.CreatedAt.UTC().UnixNano(), envelope.SnapshotID)
	target := filepath.Join(dir, fileName)
	tmp, err := os.CreateTemp(dir, ".archive-backup-*.tmp")
	if err != nil {
		return archiveBackupReceipt{}, fmt.Errorf("create archive backup temporary file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return archiveBackupReceipt{}, err
	}
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return archiveBackupReceipt{}, fmt.Errorf("write archive backup: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return archiveBackupReceipt{}, fmt.Errorf("sync archive backup: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return archiveBackupReceipt{}, err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return archiveBackupReceipt{}, fmt.Errorf("publish archive backup: %w", err)
	}
	if directory, openErr := os.Open(dir); openErr == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return archiveBackupReceipt{}, fmt.Errorf("list archive backup snapshots: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "manual-payment-archive-") && strings.HasSuffix(entry.Name(), ".enc") {
			info, infoErr := os.Lstat(filepath.Join(dir, entry.Name()))
			if infoErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
				return archiveBackupReceipt{}, errors.New("archive backup directory contains an unsafe snapshot file")
			}
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	for len(names) > maxArchiveBackupSnapshots {
		oldest := names[0]
		if err := os.Remove(filepath.Join(dir, oldest)); err != nil {
			return archiveBackupReceipt{}, fmt.Errorf("rotate old archive backup snapshot: %w", err)
		}
		names = names[1:]
	}
	return archiveBackupReceipt{
		Status: "stored", SiteID: site, SnapshotID: envelope.SnapshotID,
		StoredAt: now.UTC(), RetainedSnapshots: len(names),
	}, nil
}

func readLatestArchiveBackupSnapshot(root, site string) ([]byte, error) {
	dir, err := archiveBackupSiteDirectory(root, site)
	if err != nil {
		return nil, err
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("archive backup root is not a regular directory")
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("archive backup directory is not a regular directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "manual-payment-archive-") && strings.HasSuffix(entry.Name(), ".enc") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, os.ErrNotExist
	}
	path := filepath.Join(dir, names[len(names)-1])
	info, err = os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 ||
		info.Size() <= 0 || info.Size() > maxArchiveBackupBytes || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("latest archive backup snapshot has unsafe permissions or size")
	}
	return os.ReadFile(path)
}

func (s *Server) manualPaymentArchiveBackup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	site := r.PathValue("site")
	switch r.Method {
	case http.MethodPut:
		r.Body = http.MaxBytesReader(w, r.Body, maxArchiveBackupBytes)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "invalid archive backup body", http.StatusBadRequest)
			return
		}
		defer func() {
			for i := range body { body[i] = 0 }
		}()
		if !s.authenticateSite(r, site, body) {
			http.Error(w, "unauthorized archive backup request", http.StatusUnauthorized)
			return
		}
		var envelope archiveBackupEnvelope
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&envelope) != nil || decoder.Decode(&struct{}{}) != io.EOF {
			http.Error(w, "invalid archive backup envelope", http.StatusBadRequest)
			return
		}
		receipt, err := writeArchiveBackupSnapshot(s.config.ArchiveDir, site, body, envelope, time.Now().UTC())
		if err != nil {
			http.Error(w, "archive backup could not be stored", http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusCreated, receipt)
	case http.MethodGet:
		if !s.authenticateSite(r, site, nil) {
			http.Error(w, "unauthorized archive backup request", http.StatusUnauthorized)
			return
		}
		body, err := readLatestArchiveBackupSnapshot(s.config.ArchiveDir, site)
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "no archive backup snapshot exists", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "archive backup is unavailable", http.StatusInternalServerError)
			return
		}
		defer func() {
			for i := range body { body[i] = 0 }
		}()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	default:
		w.Header().Set("Allow", "GET, PUT")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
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
	if req.Provider == "" {
		req.Provider = "sslcommerz"
	}
	if !validGatewayProvider(req.Provider) {
		return errors.New("unsupported payment provider")
	}
	if len(req.OrderID) != 32 {
		return errors.New("invalid order ID")
	}
	if _, err := hex.DecodeString(req.OrderID); err != nil || strings.ToLower(req.OrderID) != req.OrderID {
		return errors.New("invalid order ID")
	}
	if !isToken(req.Plan) || len(req.Plan) > 64 || req.AmountMinor < minAmountMinor || req.AmountMinor > maxAmountMinor || req.Currency != "BDT" {
		return errors.New("invalid plan, amount or currency")
	}
	// PayStation's public initiate-payment API accepts integer BDT, not paisa.
	// Enforce this at the broker even if a router client bypasses the LuCI UI.
	if req.Provider == "paystation" && req.AmountMinor%100 != 0 {
		return errors.New("PayStation orders must use a whole-BDT amount")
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
	if req.Provider == "" {
		req.Provider = "sslcommerz"
	}
	if s.providerFor(req.Provider) == nil {
		http.Error(w, "requested payment provider is unavailable on this broker", http.StatusServiceUnavailable)
		return
	}
	if s.config.ProviderConfigs != nil {
		// Serialize the enabled-state check with provider reconfiguration and
		// capture a credential version that remains retained for this order.
		mode, credentialID, err := s.config.ProviderConfigs.EnabledCredentialID(req.Provider)
		if err != nil {
			http.Error(w, "requested payment provider is not enabled on this broker", http.StatusServiceUnavailable)
			return
		}
		req.ProviderMode = mode
		req.ProviderCredentialID = credentialID
	} else if !s.providerEnabled(req.Provider) {
		http.Error(w, "requested payment provider is not enabled on this broker", http.StatusServiceUnavailable)
		return
	}
	if req.Provider == "rocketbillpay" {
		draft := Order{Provider: req.Provider, ProviderMode: req.ProviderMode, ProviderCredentialID: req.ProviderCredentialID}
		gateway, ok := s.providerForOrder(draft).(*RocketBillPay)
		if !ok || gateway == nil {
			http.Error(w, "Rocket Bill Pay is not configured for this order", http.StatusServiceUnavailable)
			return
		}
		billNumber, err := gateway.GenerateBillNumber()
		if err != nil {
			http.Error(w, "Rocket bill number could not be generated", http.StatusInternalServerError)
			return
		}
		req.BillNumber = billNumber
	}
	order, token, err := s.store.CreateOrder(site, req)
	if err != nil {
		http.Error(w, "order could not be stored", http.StatusInternalServerError)
		return
	}
	resp := SiteOrderResponse{
		OrderID: order.ID, Provider: order.Provider, Plan: order.Plan, AmountMinor: order.AmountMinor,
		Currency: order.Currency, Status: order.Status, TransactionID: order.TransactionID, BillNumber: order.BillNumber, EventID: order.EventID,
		RefundStatus: order.RefundStatus, RefundAmountMinor: order.RefundAmountMinor,
		CheckoutURL: strings.TrimRight(s.config.PublicURL, "/") + "/checkout/" + token,
		ValidationID: order.ValidationID, PaymentChannel: order.PaymentChannel, RiskLevel: order.RiskLevel,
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
	reconcileOrderKey := order.ID
	if order.Provider == "rocketbillpay" {
		reconcileOrderKey = "rocket:" + order.ID
	}
	if (order.Status == "initiating" || order.Status == "awaiting_payment" || order.Status == "initiation_unknown") &&
		s.shouldReconcileOrder(reconcileOrderKey, time.Now()) {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		gateway := s.providerForOrder(order)
		var validation ProviderValidation
		var found bool
		var queryErr error
		if querier, ok := gateway.(OrderTransactionQuerier); ok {
			validation, found, queryErr = querier.QueryOrder(ctx, order)
		} else if gateway != nil {
			validation, found, queryErr = gateway.QueryTransaction(ctx, order.TransactionID)
		} else {
			queryErr = errors.New("provider is no longer configured")
		}
		cancel()
		if queryErr != nil {
			log.Printf("%s transaction reconciliation unavailable: order=%s: %v", order.Provider, order.ID, queryErr)
		} else if found && validation.Status != "PENDING" {
			if applyErr := s.store.ApplyValidation(validation); applyErr != nil {
				log.Printf("%s transaction reconciliation rejected: order=%s: %v", order.Provider, order.ID, applyErr)
			} else {
				order, _ = s.store.GetOrder(site, id)
			}
		} else if !found && order.Provider == "rocketbillpay" && order.PendingTransactionID != "" &&
			(validation.Status == "" || validation.Status == "FAILED") {
			// DBBL not-found/failed is not payment proof. Release the reservation
			// so the customer can correct a mistyped TrxID; pending/timeout keeps it.
			if clearErr := s.store.ClearPendingRocketTransaction(order.ID, order.PendingTransactionID); clearErr == nil {
				order, _ = s.store.GetOrder(site, id)
			}
		}
	}
	if order.RefundStatus == "processing" && order.RefundRefID != "" && s.shouldReconcileOrder("refund:"+order.ID, time.Now()) {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		gateway := s.providerForOrder(order)
		var refundStatus RefundStatusResult
		var queryErr error
		if querier, ok := gateway.(OrderRefundQuerier); ok {
			refundStatus, queryErr = querier.QueryRefundForOrder(ctx, order)
		} else if gateway != nil {
			refundStatus, queryErr = gateway.QueryRefund(ctx, order.RefundRefID)
		} else {
			queryErr = errors.New("provider is no longer configured")
		}
		cancel()
		if queryErr != nil {
			log.Printf("%s refund reconciliation unavailable: order=%s: %v", order.Provider, order.ID, queryErr)
		} else if applyErr := s.store.ApplyRefundStatus(site, id, refundStatus); applyErr != nil {
			log.Printf("%s refund reconciliation rejected: order=%s: %v", order.Provider, order.ID, applyErr)
		} else {
			order, _ = s.store.GetOrder(site, id)
		}
	}
	writeJSON(w, http.StatusOK, SiteOrderResponse{
		OrderID: order.ID, Provider: order.Provider, Plan: order.Plan, AmountMinor: order.AmountMinor,
		Currency: order.Currency, Status: order.Status, TransactionID: order.TransactionID, BillNumber: order.BillNumber, EventID: order.EventID,
		RefundStatus: order.RefundStatus, RefundAmountMinor: order.RefundAmountMinor,
		ValidationID: order.ValidationID, PaymentChannel: order.PaymentChannel, RiskLevel: order.RiskLevel,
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
{{if .CanPay}}<p>Payment details are entered on the selected provider's hosted checkout.</p>
<form method="post" action="/checkout/{{.Token}}/start">
{{if eq .Provider "sslcommerz"}}
<label for="name">Full name</label><input id="name" name="name" maxlength="50" autocomplete="name" required>
<label for="email">Email</label><input id="email" name="email" type="email" maxlength="50" autocomplete="email" required>
<label for="phone">Phone number</label><input id="phone" name="phone" maxlength="20" autocomplete="tel" required>
<label for="address">Billing address</label><input id="address" name="address" maxlength="50" autocomplete="street-address" required>
<label for="city">City</label><input id="city" name="city" maxlength="50" autocomplete="address-level2" required>
<label for="postcode">Postcode</label><input id="postcode" name="postcode" maxlength="30" autocomplete="postal-code" required>
{{else if eq .Provider "paystation"}}
<label for="name">Full name</label><input id="name" name="name" maxlength="50" autocomplete="name" required>
<label for="email">Email</label><input id="email" name="email" type="email" maxlength="100" autocomplete="email" required>
<label for="phone">Phone number</label><input id="phone" name="phone" maxlength="20" autocomplete="tel" required>
<label for="address">Address (optional)</label><input id="address" name="address" maxlength="50" autocomplete="street-address">
{{else if eq .Provider "shurjopay"}}
<label for="name">Full name</label><input id="name" name="name" maxlength="70" autocomplete="name" required>
<label for="email">Email</label><input id="email" name="email" type="email" maxlength="100" autocomplete="email" required>
<label for="phone">Phone number</label><input id="phone" name="phone" maxlength="20" autocomplete="tel" required>
<label for="address">Address</label><input id="address" name="address" maxlength="250" autocomplete="street-address" required>
<label for="city">City</label><input id="city" name="city" maxlength="50" autocomplete="address-level2" required>
<label for="postcode">Postcode (optional)</label><input id="postcode" name="postcode" maxlength="20" autocomplete="postal-code">
{{else if eq .Provider "portpos"}}
<label for="name">Full name</label><input id="name" name="name" maxlength="50" autocomplete="name" required>
<label for="email">Email</label><input id="email" name="email" type="email" maxlength="50" autocomplete="email" required>
<label for="phone">Phone number</label><input id="phone" name="phone" maxlength="20" autocomplete="tel" required>
<label for="address">Street address</label><input id="address" name="address" maxlength="200" autocomplete="street-address" required>
<label for="city">City</label><input id="city" name="city" maxlength="50" autocomplete="address-level2" required>
<label for="postcode">Postcode</label><input id="postcode" name="postcode" maxlength="8" autocomplete="postal-code" required>
{{else if eq .Provider "aamarpay"}}
<label for="name">Full name</label><input id="name" name="name" maxlength="100" autocomplete="name" required>
<label for="email">Email</label><input id="email" name="email" type="email" maxlength="100" autocomplete="email" required>
<label for="phone">Phone number</label><input id="phone" name="phone" maxlength="20" autocomplete="tel" required>
<label for="address">Address (optional)</label><input id="address" name="address" maxlength="100" autocomplete="street-address">
<label for="city">City (optional)</label><input id="city" name="city" maxlength="50" autocomplete="address-level2">
{{else}}<p>Continue to bKash. Enter your wallet details only on the official bKash hosted page.</p>{{end}}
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
	if order.Provider == "rocketbillpay" {
		s.renderRocketBillPayPage(w, order, token, "")
		return
	}
	if order.InvoiceID != "" {
		s.renderInvoicePage(w, order, token, "")
		return
	}
	view := struct {
		OrderID  string
		Provider string
		Amount   string
		Token    string
		Status   string
		CanPay   bool
	}{
		OrderID: order.ID, Provider: order.Provider, Amount: amountString(order.AmountMinor), Token: token,
		Status: order.Status, CanPay: order.Status == "pending",
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := checkoutPageTemplate.Execute(w, view); err != nil {
		log.Printf("render checkout page: %v", err)
	}
}


var rocketBillPayCheckoutTemplate = template.Must(template.New("rocket-billpay-checkout").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Rocket Bill Pay — Wi-Fi voucher</title>
<style>
body{font-family:system-ui,sans-serif;background:#f4f6f8;margin:0;padding:24px;color:#18212b}
main{max-width:520px;margin:6vh auto;background:white;padding:28px;border-radius:14px;box-shadow:0 8px 30px #0001}
h1{font-size:1.4rem;margin-top:0}.amount{font-size:1.8rem;font-weight:700}
label{display:block;margin:14px 0 5px}input{box-sizing:border-box;width:100%;padding:12px;border:1px solid #ccd3dc;border-radius:8px;font:inherit}
button{margin-top:16px;width:100%;padding:13px;background:#1458a6;color:white;border:0;border-radius:8px;font:inherit;font-weight:600}
small{color:#596574;line-height:1.5}.message{padding:12px;background:#f4f6f8;border-radius:8px;line-height:1.5}
</style></head><body><main><h1>Rocket Bill Pay</h1>
<p>Complete the bill payment in the Rocket app or USSD, then enter the TrxID below. OpenLink checks the transaction with the merchant's configured DBBL Bill Pay service before issuing a voucher.</p>
<p><strong>Biller ID:</strong> {{.BillerID}}</p><p><strong>Bill number / reference:</strong> <span style="font-family:monospace">{{.BillNumber}}</span></p>
<p class="amount">৳{{.Amount}}</p>
{{if .Message}}<p class="message">{{.Message}}</p>{{end}}
{{if .CanSubmit}}<form method="post" action="/checkout/{{.Token}}/rocket/verify">
<label for="trxid">Rocket transaction ID (TrxID)</label>
<input id="trxid" name="trxid" type="text" required minlength="6" maxlength="64" pattern="[A-Za-z0-9_-]{6,64}" autocomplete="off" autocapitalize="characters" spellcheck="false" placeholder="Enter the TrxID from your Rocket payment confirmation">
<button type="submit">Verify Rocket Bill Payment</button></form>
{{else}}<p><strong>Order status:</strong> {{.Status}}</p><p>Return to the Wi-Fi sign-in page to retrieve the voucher after confirmation.</p>{{end}}
<p><small>Do not enter your Rocket PIN, OTP or account password here. A customer screenshot, SMS or submitted TrxID alone is not proof of payment. Only DBBL's authenticated Bill Pay status response can verify the order.</small></p>
</main></body></html>`))

type rocketBillPayCheckoutView struct {
	Token string
	BillerID string
	BillNumber string
	Amount string
	Status string
	Message string
	CanSubmit bool
}

func (s *Server) renderRocketBillPayPage(w http.ResponseWriter, order Order, token, message string) {
	if order.Provider == "rocketbillpay" && order.Status == "pending" {
		if err := s.store.MarkAwaitingBillPayment(order.ID); err != nil {
			http.Error(w, "Rocket Bill Pay order could not be prepared", http.StatusConflict)
			return
		}
		order, _ = s.store.GetOrder(order.SiteID, order.ID)
	}
	gateway, ok := s.providerForOrder(order).(*RocketBillPay)
	if !ok || gateway == nil {
		http.Error(w, "Rocket Bill Pay is not configured for this order; contact the network operator", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	view := rocketBillPayCheckoutView{
		Token: token, BillerID: gateway.BillerID(), BillNumber: order.BillNumber,
		Amount: amountString(order.AmountMinor), Status: order.Status, Message: message,
		CanSubmit: order.Status == "awaiting_payment" && order.PendingTransactionID == "",
	}
	if order.PendingTransactionID != "" {
		view.Message = "This TrxID is being checked. Submit the same TrxID again to retry a status lookup; do not make a second payment."
		view.CanSubmit = order.Status == "awaiting_payment"
	}
	if order.Status == "verified" || order.Status == "risk_review" {
		view.Message = "DBBL's authenticated Bill Pay response confirmed this payment. Return to the Wi-Fi sign-in page to receive the voucher."
		view.CanSubmit = false
	}
	if err := rocketBillPayCheckoutTemplate.Execute(w, view); err != nil {
		log.Printf("render Rocket Bill Pay checkout: %v", err)
	}
}

func (s *Server) checkoutRequestSameOrigin(r *http.Request) bool {
	if s == nil || r == nil {
		return false
	}
	expected, err := url.Parse(s.config.PublicURL)
	if err != nil || expected.Scheme != "https" || expected.Host == "" || expected.User != nil {
		return false
	}
	rawOrigin := strings.TrimSpace(r.Header.Get("Origin"))
	if rawOrigin == "" {
		rawOrigin = strings.TrimSpace(r.Header.Get("Referer"))
	}
	actual, err := url.Parse(rawOrigin)
	if err != nil || actual.Scheme != "https" || actual.Host == "" || actual.User != nil {
		return false
	}
	normalizedHost := func(value *url.URL) string {
		host := strings.ToLower(value.Hostname())
		port := value.Port()
		if port == "" || (strings.EqualFold(value.Scheme, "https") && port == "443") {
			return host
		}
		return net.JoinHostPort(host, port)
	}
	return strings.EqualFold(actual.Scheme, expected.Scheme) &&
		normalizedHost(actual) == normalizedHost(expected)
}

func (s *Server) rocketBillPayVerify(w http.ResponseWriter, r *http.Request) {
	if !s.checkoutRequestSameOrigin(r) {
		http.Error(w, "same-origin checkout submission required", http.StatusForbidden)
		return
	}
	token := r.PathValue("token")
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid Rocket TrxID form", http.StatusBadRequest)
		return
	}
	order, err := s.store.GetByToken(token)
	if err != nil || order.Provider != "rocketbillpay" {
		http.NotFound(w, r)
		return
	}
	trxID := strings.TrimSpace(r.FormValue("trxid"))
	if !validRocketBillPayTrxID(trxID) {
		s.renderRocketBillPayPage(w, order, token, "Enter a valid Rocket TrxID. Do not enter your PIN or OTP.")
		return
	}
	if order.Status == "pending" {
		if err := s.store.MarkAwaitingBillPayment(order.ID); err != nil {
			http.Error(w, "order is not ready for Rocket Bill Pay", http.StatusConflict)
			return
		}
		order, _ = s.store.GetByToken(token)
	}
	if order.Status != "awaiting_payment" {
		s.renderRocketBillPayPage(w, order, token, "This order is no longer awaiting payment.")
		return
	}
	if !s.shouldReconcileOrder("rocket:"+order.ID, time.Now()) {
		s.renderRocketBillPayPage(w, order, token, "A status check was just attempted. Retry the same TrxID after a short pause; do not submit another payment.")
		return
	}
	if err := s.store.ClaimRocketTransaction(order.ID, trxID); err != nil {
		s.renderRocketBillPayPage(w, order, token, err.Error())
		return
	}
	order, _ = s.store.GetOrder(order.SiteID, order.ID)
	gateway, ok := s.providerForOrder(order).(*RocketBillPay)
	if !ok || gateway == nil {
		s.renderRocketBillPayPage(w, order, token, "The DBBL Bill Pay connection is unavailable. Your order remains pending.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	validation, found, verifyErr := gateway.VerifyBillPayment(ctx, order, trxID)
	cancel()
	if verifyErr != nil {
		log.Printf("Rocket Bill Pay status check unavailable: order=%s", order.ID)
		s.renderRocketBillPayPage(w, order, token, "DBBL could not confirm the transaction yet. Retry with the same TrxID; do not pay again.")
		return
	}
	if !found {
		if validation.Status == "PENDING" {
			s.renderRocketBillPayPage(w, order, token, "DBBL reports that this transaction is still processing. Retry the same TrxID later; do not pay again.")
			return
		}
		_ = s.store.ClearPendingRocketTransaction(order.ID, trxID)
		order, _ = s.store.GetOrder(order.SiteID, order.ID)
		if validation.Status == "FAILED" {
			s.renderRocketBillPayPage(w, order, token, "DBBL reports that this TrxID is not a completed payment. Check the transaction in Rocket before trying again.")
		} else {
			s.renderRocketBillPayPage(w, order, token, "DBBL did not find a completed payment matching this bill number and amount. Recheck the TrxID before retrying.")
		}
		return
	}
	if validation.Status != "VALIDATED" {
		_ = s.store.ClearPendingRocketTransaction(order.ID, trxID)
		order, _ = s.store.GetOrder(order.SiteID, order.ID)
		s.renderRocketBillPayPage(w, order, token, "DBBL did not confirm a paid transaction. No voucher was issued.")
		return
	}
	if err := s.store.ApplyValidation(validation); err != nil {
		log.Printf("Rocket Bill Pay verification rejected: order=%s: %v", order.ID, err)
		s.renderRocketBillPayPage(w, order, token, "The provider response could not be bound to this order. No voucher was issued; contact the network operator.")
		return
	}
	http.Redirect(w, r, "/return/"+url.PathEscape(token), http.StatusSeeOther)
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
	order, err := s.store.GetByToken(token)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if order.Provider == "rocketbillpay" {
		http.Error(w, "Rocket Bill Pay uses the bill reference and TrxID form, not hosted checkout initiation", http.StatusConflict)
		return
	}
	if order.Provider == "sslcommerz" {
		if err := validateCustomer(customer); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if order.Provider == "paystation" {
		if err := validatePayStationCustomer(customer); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if order.Provider == "shurjopay" {
		if err := validateShurjoPayCustomer(customer); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if order.Provider == "portpos" {
		if err := validPortPosCustomer(customer); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if order.Provider == "aamarpay" {
		if err := validAamarPayCustomer(customer); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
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
	gateway := s.providerForOrder(order)
	if gateway == nil {
		_ = s.store.MarkInitiationUnknown(order.ID)
		http.Error(w, "configured payment provider is unavailable", http.StatusServiceUnavailable)
		return
	}
	session, err := gateway.CreateSession(ctx, order, customer, token)
	if err != nil {
		_ = s.store.MarkInitiationUnknown(order.ID)
		log.Printf("%s session initiation failed: order=%s: %v", order.Provider, order.ID, err)
		http.Error(w, "payment session could not be confirmed; do not retry payment until the order is reconciled", http.StatusServiceUnavailable)
		return
	}
	if session.InvoiceID != "" {
		if err := s.store.MarkAwaitingInvoicePayment(order.ID, session.InvoiceID, session.InvoicePaymentURL, session.BanglaQRData); err != nil {
			http.Error(w, "invoice was created but its reference could not be persisted; contact the network operator before retrying", http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, r, session.GatewayURL, http.StatusSeeOther)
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
	// Provider redirects are navigation only. Some APIs require an explicit
	// server-side execute/query step before the broker accepts a completed order.
	if order.Status == "awaiting_payment" {
		if verifier, ok := s.providerForOrder(order).(ReturnPaymentVerifier); ok {
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			validation, found, verifyErr := verifier.VerifyReturn(ctx, order)
			cancel()
			if verifyErr != nil {
				log.Printf("%s return verification unavailable: order=%s: %v", order.Provider, order.ID, verifyErr)
			} else if found {
				if applyErr := s.store.ApplyValidation(validation); applyErr != nil {
					log.Printf("%s return verification rejected: order=%s: %v", order.Provider, order.ID, applyErr)
				} else {
					order, _ = s.store.GetOrder(order.SiteID, order.ID)
				}
			}
		}
	}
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

func validatePayStationCustomer(c Customer) error {
	c.Name, c.Email, c.Phone = strings.TrimSpace(c.Name), strings.TrimSpace(c.Email), strings.TrimSpace(c.Phone)
	if c.Name == "" || len(c.Name) > 50 || c.Phone == "" || len(c.Phone) > 20 {
		return errors.New("full name and phone number are required")
	}
	addr, err := mail.ParseAddress(c.Email)
	if err != nil || addr.Address != c.Email || len(c.Email) > 100 {
		return errors.New("a valid email address is required")
	}
	digits := 0
	for _, ch := range c.Phone {
		if ch >= '0' && ch <= '9' { digits++; continue }
		if ch != '+' && ch != ' ' && ch != '-' && ch != '(' && ch != ')' {
			return errors.New("invalid phone number")
		}
	}
	if digits < 7 { return errors.New("invalid phone number") }
	return nil
}

func (s *Server) paystationIPN(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	var notice struct { InvoiceNumber string `json:"invoice_number"` }
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&notice); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "invalid PayStation IPN payload", http.StatusBadRequest)
		return
	}
	invoice := strings.TrimSpace(notice.InvoiceNumber)
	if invoice == "" || len(invoice) > 80 || !isToken(invoice) {
		http.Error(w, "invalid PayStation invoice reference", http.StatusBadRequest)
		return
	}
	// PayStation documents IPN authentication as none. The body is only a
	// lookup hint; transaction state is fetched server-to-server before use.
	order, err := s.store.GetOrderByProviderSessionKey("paystation", invoice)
	if err != nil {
		http.Error(w, "PayStation invoice is not associated with an order", http.StatusConflict)
		return
	}
	switch order.Status {
	case "verified", "risk_review", "failed", "cancelled", "refunded":
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "OK")
		return
	}
	gateway := s.providerForOrder(order)
	querier, ok := gateway.(OrderTransactionQuerier)
	if !ok {
		http.Error(w, "original PayStation credential version is unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	validation, found, queryErr := querier.QueryOrder(ctx, order)
	cancel()
	if queryErr != nil {
		log.Printf("PayStation status query unavailable: order=%s: %v", order.ID, queryErr)
		http.Error(w, "PayStation status is temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	if found && validation.Status != "PENDING" {
		if err := s.store.ApplyValidation(validation); err != nil {
			log.Printf("PayStation status result rejected: order=%s: %v", order.ID, err)
			http.Error(w, "PayStation order verification failed", http.StatusConflict)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "OK")
}

func (s *Server) portposIPN(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	var notice struct {
		InvoiceID string `json:"invoice"`
		InvoiceIDAlt string `json:"invoice_id"`
		Reference string `json:"reference"`
		Amount string `json:"amount"`
	}
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(contentType, "application/json") {
		decoder := json.NewDecoder(r.Body)
		if err := decoder.Decode(&notice); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
			http.Error(w, "invalid PortPos IPN payload", http.StatusBadRequest)
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid PortPos IPN request", http.StatusBadRequest)
			return
		}
		notice.InvoiceID = r.FormValue("invoice")
		notice.InvoiceIDAlt = r.FormValue("invoice_id")
		notice.Reference = r.FormValue("reference")
		notice.Amount = r.FormValue("amount")
	}
	invoice := strings.TrimSpace(notice.InvoiceID)
	if invoice == "" {
		invoice = strings.TrimSpace(notice.InvoiceIDAlt)
	}
	if invoice == "" || len(invoice) > 64 || !isToken(invoice) {
		http.Error(w, "invalid PortPos invoice reference", http.StatusBadRequest)
		return
	}
	order, err := s.store.GetOrderByProviderSessionKey("portpos", invoice)
	if err != nil {
		http.Error(w, "PortPos invoice is not associated with an OpenLink order", http.StatusConflict)
		return
	}
	if reference := strings.TrimSpace(notice.Reference); reference != "" && reference != order.TransactionID {
		http.Error(w, "PortPos IPN reference does not match the stored order", http.StatusConflict)
		return
	}
	if rawAmount := strings.TrimSpace(notice.Amount); rawAmount != "" {
		amount, amountErr := parseBDTMinor(rawAmount)
		if amountErr != nil || amount != order.AmountMinor {
			http.Error(w, "PortPos IPN amount does not match the stored order", http.StatusConflict)
			return
		}
	}
	switch order.Status {
	case "verified", "risk_review", "failed", "cancelled", "refunded":
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "OK")
		return
	}
	gateway := s.providerForOrder(order)
	querier, ok := gateway.(OrderTransactionQuerier)
	if !ok {
		http.Error(w, "original PortPos credential version is unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	validation, found, queryErr := querier.QueryOrder(ctx, order)
	cancel()
	if queryErr != nil {
		log.Printf("PortPos invoice lookup unavailable: order=%s: %v", order.ID, queryErr)
		http.Error(w, "PortPos invoice status is temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	if found && validation.Status != "PENDING" {
		if applyErr := s.store.ApplyValidation(validation); applyErr != nil {
			log.Printf("PortPos server verification rejected: order=%s: %v", order.ID, applyErr)
			http.Error(w, "PortPos invoice verification failed", http.StatusConflict)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "OK")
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
	invoiceID := strings.TrimSpace(r.FormValue("invoice_id"))

	// Invoice API notifications are documented as server-to-server POSTs but
	// their exact form field set is not specified. Support an invoice_id-only
	// notification without trusting it: use it solely to resolve the saved
	// order, then reconcile through the authenticated Invoice Status API and
	// the standard transaction query/validation API before updating the order.
	if valID == "" || tranID == "" {
		if !validSSLCommerzInvoiceID(invoiceID) {
			http.Error(w, "missing validation/transaction or invoice reference", http.StatusBadRequest)
			return
		}
		order, err := s.store.GetOrderByProviderInvoiceID("sslcommerz", invoiceID)
		if err != nil {
			http.Error(w, "invoice reference is not associated with a unique OpenLink order", http.StatusConflict)
			return
		}
		switch order.Status {
		case "verified", "risk_review", "failed", "cancelled", "refunded":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "OK")
			return
		}
		gateway := s.providerForOrder(order)
		querier, ok := gateway.(OrderTransactionQuerier)
		if !ok {
			http.Error(w, "original invoice credential version is unavailable", http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		validation, found, queryErr := querier.QueryOrder(ctx, order)
		cancel()
		if queryErr != nil {
			log.Printf("SSLCOMMERZ invoice IPN reconciliation unavailable: invoice=%s: %v", safeLogToken(invoiceID), queryErr)
			http.Error(w, "invoice status is temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		if !found {
			http.Error(w, "invoice transaction is not yet available for validation", http.StatusServiceUnavailable)
			return
		}
		if validation.Status == "PENDING" {
			// A pending notification is acknowledged but never grants service.
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "OK")
			return
		}
		if validation.TranID != order.TransactionID ||
			validation.AmountMinor != order.AmountMinor ||
			validation.Currency != order.Currency {
			http.Error(w, "invoice transaction does not match the stored OpenLink order", http.StatusConflict)
			return
		}
		if err := s.store.ApplyValidation(validation); err != nil {
			log.Printf("SSLCOMMERZ invoice notification rejected: invoice=%s: %v", safeLogToken(invoiceID), err)
			http.Error(w, "invoice transaction validation did not match an outstanding order", http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "OK")
		return
	}

	if len(valID) > 80 || len(tranID) > 30 {
		http.Error(w, "invalid validation or transaction reference", http.StatusBadRequest)
		return
	}
	order, err := s.store.GetOrderByProviderTransaction("sslcommerz", tranID)
	if err != nil {
		http.Error(w, "payment transaction reference is not associated with an order", http.StatusConflict)
		return
	}
	gateway := s.providerForOrder(order)
	if gateway == nil {
		http.Error(w, "original payment credential version is unavailable", http.StatusServiceUnavailable)
		return
	}
	validation, err := gateway.ValidateTransaction(r.Context(), valID)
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
	listenAddr := os.Getenv("PAYMENT_BROKER_LISTEN_ADDR")
	if listenAddr == "" {
		listenAddr = "127.0.0.1:8443"
	}
	storePath := strings.TrimSpace(os.Getenv("PAYMENT_BROKER_STORE_PATH"))
	if storePath == "" {
		storePath = "./data/payment-broker.json"
	}
	archiveDir := strings.TrimSpace(os.Getenv("PAYMENT_BROKER_ARCHIVE_DIR"))
	if archiveDir == "" {
		archiveDir = filepath.Join(filepath.Dir(storePath), "manual-payment-archive-backups")
	}
	providerConfigPath := strings.TrimSpace(os.Getenv("PAYMENT_BROKER_PROVIDER_CONFIG_PATH"))
	if providerConfigPath == "" {
		providerConfigPath = filepath.Join(filepath.Dir(storePath), "providers.enc")
	}
	credentialKeyFile := strings.TrimSpace(os.Getenv("PAYMENT_BROKER_CREDENTIAL_KEY_FILE"))
	if credentialKeyFile == "" {
		return Config{}, errors.New("PAYMENT_BROKER_CREDENTIAL_KEY_FILE is required; mount a separate 32-byte secret key file")
	}
	providerConfigs, err := OpenProviderConfigStore(providerConfigPath, credentialKeyFile)
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		ListenAddr: listenAddr,
		PublicURL: os.Getenv("PAYMENT_BROKER_PUBLIC_URL"),
		StorePath: storePath,
		ArchiveDir: archiveDir,
		TLSCertFile: os.Getenv("PAYMENT_BROKER_TLS_CERT"),
		TLSKeyFile: os.Getenv("PAYMENT_BROKER_TLS_KEY"),
		SiteKeys: keys, SiteReturnURLs: returnURLs,
		IdentityConfig: IdentityProviderConfig{
			GoogleClientID: os.Getenv("OPENLINK_IDENTITY_GOOGLE_CLIENT_ID"),
			GoogleClientSecret: os.Getenv("OPENLINK_IDENTITY_GOOGLE_CLIENT_SECRET"),
			FacebookAppID: os.Getenv("OPENLINK_IDENTITY_FACEBOOK_APP_ID"),
			FacebookAppSecret: os.Getenv("OPENLINK_IDENTITY_FACEBOOK_APP_SECRET"),
			TwilioAPIKey: os.Getenv("OPENLINK_IDENTITY_TWILIO_API_KEY"),
			TwilioAPISecret: os.Getenv("OPENLINK_IDENTITY_TWILIO_API_SECRET"),
			TwilioVerifyServiceSID: os.Getenv("OPENLINK_IDENTITY_TWILIO_VERIFY_SERVICE_SID"),
		},
		Providers: make(map[string]PaymentGateway),
		ProviderConfigs: providerConfigs,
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

