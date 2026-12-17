package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

var paymentBrokerConfigPath = "/etc/openlink/payment-broker.json"

type paymentBrokerConfig struct {
	URL        string `json:"url"`
	SiteID     string `json:"site_id"`
	SiteKeyHex string `json:"site_key_hex"`
}

const maxManualPaymentArchiveBackupEnvelopeSize = 24 * 1024 * 1024

type manualPaymentArchiveBackupEnvelope struct {
	Version          int       `json:"version"`
	Algorithm        string    `json:"algorithm"`
	SiteID           string    `json:"site_id"`
	SnapshotID       string    `json:"snapshot_id"`
	CreatedAt        time.Time `json:"created_at"`
	Nonce            string    `json:"nonce"`
	Ciphertext       string    `json:"ciphertext"`
	CiphertextSHA256 string    `json:"ciphertext_sha256"`
}

type manualPaymentArchiveBackupReceipt struct {
	Status            string    `json:"status"`
	SiteID            string    `json:"site_id"`
	SnapshotID        string    `json:"snapshot_id"`
	StoredAt          time.Time `json:"stored_at"`
	RetainedSnapshots int       `json:"retained_snapshots"`
}

type paymentBrokerClient struct {
	baseURL string
	siteID  string
	key     []byte
	client  *http.Client
}

type brokerOrderRequest struct {
	OrderID     string             `json:"order_id"`
	Provider    string             `json:"provider"`
	Plan        string             `json:"plan"`
	AmountMinor int64              `json:"amount_minor"`
	Currency    string             `json:"currency"`
	VoucherSpec PaymentVoucherSpec `json:"voucher_spec"`
}

// brokerOrderResponse includes SSLCOMMERZ payment-channel attribution; that field is audit metadata, not settlement proof.
type brokerOrderResponse struct {
	OrderID           string    `json:"order_id"`
	Provider          string    `json:"provider"`
	Plan              string    `json:"plan"`
	AmountMinor       int64     `json:"amount_minor"`
	Currency          string    `json:"currency"`
	Status            string    `json:"status"`
	TransactionID     string    `json:"transaction_id"`
	EventID           string    `json:"event_id,omitempty"`
	RefundStatus      string    `json:"refund_status,omitempty"`
	RefundAmountMinor int64     `json:"refund_amount_minor,omitempty"`
	CheckoutURL       string    `json:"checkout_url,omitempty"`
	ValidationID      string    `json:"validation_id,omitempty"`
	PaymentChannel    string    `json:"payment_channel,omitempty"`
	RiskLevel         string    `json:"risk_level,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type brokerProviderListResponse struct {
	Status    string   `json:"status"`
	Providers []string `json:"providers"`
}

type brokerProviderConfigStatus struct {
	Provider                                string    `json:"provider"`
	Mode                                    string    `json:"mode,omitempty"`
	Configured                              bool      `json:"configured"`
	Enabled                                 bool      `json:"enabled"`
	LastTestOK                              bool      `json:"last_test_ok"`
	LastTestAt                              time.Time `json:"last_test_at,omitempty"`
	SSLCommerzMultiCardName                 string    `json:"sslcommerz_multi_card_name,omitempty"`
	SSLCommerzCheckoutMode                  string    `json:"sslcommerz_checkout_mode,omitempty"`
	SSLCommerzInvoiceReferConfigured        bool      `json:"sslcommerz_invoice_refer_configured"`
	SSLCommerzBanglaQREnabled               bool      `json:"sslcommerz_bangla_qr_enabled"`
	SSLCommerzSandboxMultiCardName          string    `json:"sslcommerz_sandbox_multi_card_name,omitempty"`
	SSLCommerzSandboxCheckoutMode           string    `json:"sslcommerz_sandbox_checkout_mode,omitempty"`
	SSLCommerzSandboxInvoiceReferConfigured bool      `json:"sslcommerz_sandbox_invoice_refer_configured"`
	SSLCommerzSandboxBanglaQREnabled        bool      `json:"sslcommerz_sandbox_bangla_qr_enabled"`
	SSLCommerzLiveMultiCardName             string    `json:"sslcommerz_live_multi_card_name,omitempty"`
	SSLCommerzLiveCheckoutMode              string    `json:"sslcommerz_live_checkout_mode,omitempty"`
	SSLCommerzLiveInvoiceReferConfigured    bool      `json:"sslcommerz_live_invoice_refer_configured"`
	SSLCommerzLiveBanglaQREnabled           bool      `json:"sslcommerz_live_bangla_qr_enabled"`
	SandboxConfigured                       bool      `json:"sandbox_configured"`
	SandboxLastTestOK                       bool      `json:"sandbox_last_test_ok"`
	SandboxLastTestAt                       time.Time `json:"sandbox_last_test_at,omitempty"`
	SandboxTestAccepted                     bool      `json:"sandbox_test_accepted"`
	LiveConfigured                          bool      `json:"live_configured"`
	LiveLastTestOK                          bool      `json:"live_last_test_ok"`
	LiveLastTestAt                          time.Time `json:"live_last_test_at,omitempty"`
}

type brokerProviderSettingsResponse struct {
	Status    string                       `json:"status"`
	Providers []brokerProviderConfigStatus `json:"providers"`
}

type brokerProviderConfigureRequest struct {
	Mode                      string `json:"mode"`
	Enabled                   bool   `json:"enabled"`
	SandboxTestAccepted       bool   `json:"sandbox_test_accepted"`
	SSLCommerzMultiCardName   string `json:"sslcommerz_multi_card_name,omitempty"`
	SSLCommerzCheckoutMode    string `json:"sslcommerz_checkout_mode,omitempty"`
	SSLCommerzInvoiceRefer    string `json:"sslcommerz_invoice_refer,omitempty"`
	SSLCommerzBanglaQREnabled bool   `json:"sslcommerz_bangla_qr_enabled,omitempty"`
	SSLCommerzStoreID         string `json:"sslcommerz_store_id,omitempty"`
	SSLCommerzPassword        string `json:"sslcommerz_store_password,omitempty"`
	BKashUsername             string `json:"bkash_username,omitempty"`
	BKashPassword             string `json:"bkash_password,omitempty"`
	BKashAppKey               string `json:"bkash_app_key,omitempty"`
	BKashAppSecret            string `json:"bkash_app_secret,omitempty"`
	PayStationMerchantID      string `json:"paystation_merchant_id,omitempty"`
	PayStationPassword        string `json:"paystation_password,omitempty"`
	ShurjoPayUsername         string `json:"shurjopay_username,omitempty"`
	ShurjoPayPassword         string `json:"shurjopay_password,omitempty"`
	ShurjoPayPrefix           string `json:"shurjopay_prefix,omitempty"`
	PortPosAppKey             string `json:"portpos_app_key,omitempty"`
	PortPosSecretKey          string `json:"portpos_secret_key,omitempty"`
	AamarStoreID              string `json:"aamarpay_store_id,omitempty"`
	AamarSignatureKey         string `json:"aamarpay_signature_key,omitempty"`
	RocketBillerID            string `json:"rocket_biller_id,omitempty"`
	RocketAPIUserID           string `json:"rocket_api_user_id,omitempty"`
	RocketAPIPassword         string `json:"rocket_api_password,omitempty"`
	RocketAuthUsername        string `json:"rocket_auth_username,omitempty"`
	RocketAuthPassword        string `json:"rocket_auth_password,omitempty"`
	RocketContractJSON        string `json:"rocket_contract_json,omitempty"`
}

func loadPaymentBrokerClient() (*paymentBrokerClient, error) {
	info, err := os.Stat(paymentBrokerConfigPath)
	if err != nil {
		return nil, fmt.Errorf("payment broker configuration is unavailable: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 4096 || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("payment broker configuration must be a private regular file with mode 0600 or stricter")
	}
	data, err := os.ReadFile(paymentBrokerConfigPath)
	if err != nil {
		return nil, fmt.Errorf("read payment broker configuration: %w", err)
	}
	var cfg paymentBrokerConfig
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decode payment broker configuration: %w", err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return nil, errors.New("payment broker configuration contains trailing data")
	}
	u, err := url.Parse(strings.TrimSpace(cfg.URL))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("payment broker URL must be an HTTPS origin")
	}
	if !validPaymentToken(cfg.SiteID, 2, 64) {
		return nil, errors.New("payment broker site ID is invalid")
	}
	key, err := hex.DecodeString(cfg.SiteKeyHex)
	if err != nil || len(key) < 32 {
		return nil, errors.New("payment broker site key must contain at least 32 random bytes in hex")
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &paymentBrokerClient{baseURL: strings.TrimRight(u.String(), "/"), siteID: cfg.SiteID, key: key, client: client}, nil
}

func (c *paymentBrokerClient) signedRequest(ctx context.Context, method, path string, body []byte, output any) error {
	return c.signedRequestWithResponseLimit(ctx, method, path, body, output, 16*1024)
}

func (c *paymentBrokerClient) signedRequestWithResponseLimit(ctx context.Context, method, path string, body []byte, output any, maxResponseBytes int64) error {
	if c == nil || c.client == nil || len(c.key) < 32 || maxResponseBytes < 1 {
		return errors.New("payment broker client is not initialized")
	}
	endpoint := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	var nonceBytes [16]byte
	if _, err := rand.Read(nonceBytes[:]); err != nil {
		return fmt.Errorf("generate payment broker request nonce: %w", err)
	}
	nonce := hex.EncodeToString(nonceBytes[:])
	bodyHash := sha256.Sum256(body)
	canonical := strings.Join([]string{timestamp, nonce, method, req.URL.EscapedPath(), hex.EncodeToString(bodyHash[:])}, "\n")
	mac := hmac.New(sha256.New, c.key)
	_, _ = mac.Write([]byte(canonical))
	req.Header.Set("X-OpenLink-Timestamp", timestamp)
	req.Header.Set("X-OpenLink-Nonce", nonce)
	req.Header.Set("X-OpenLink-Signature", hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("payment broker request failed: %w", err)
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("read payment broker response: %w", err)
	}
	if int64(len(responseBody)) > maxResponseBytes {
		zeroPaymentBrokerBytes(responseBody)
		return errors.New("payment broker response exceeded the size limit")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		zeroPaymentBrokerBytes(responseBody)
		return fmt.Errorf("payment broker returned HTTP %d", resp.StatusCode)
	}
	if output == nil {
		zeroPaymentBrokerBytes(responseBody)
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(responseBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(output); err != nil {
		zeroPaymentBrokerBytes(responseBody)
		return fmt.Errorf("decode payment broker response: %w", err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		zeroPaymentBrokerBytes(responseBody)
		return errors.New("payment broker response contains trailing data")
	}
	zeroPaymentBrokerBytes(responseBody)
	return nil
}

func (c *paymentBrokerClient) storeManualPaymentArchiveBackup(ctx context.Context, envelope manualPaymentArchiveBackupEnvelope) (manualPaymentArchiveBackupReceipt, error) {
	if c == nil || !validPaymentToken(c.siteID, 2, 64) || envelope.SiteID != c.siteID {
		return manualPaymentArchiveBackupReceipt{}, errors.New("archive backup broker client is not initialized")
	}
	body, err := json.Marshal(envelope)
	if err != nil {
		return manualPaymentArchiveBackupReceipt{}, errors.New("could not encode encrypted archive backup")
	}
	defer zeroPaymentBrokerBytes(body)
	if len(body) == 0 || len(body) > maxManualPaymentArchiveBackupEnvelopeSize {
		return manualPaymentArchiveBackupReceipt{}, errors.New("encrypted archive backup exceeds the transfer limit")
	}
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/archives/manual-payment/latest"
	var receipt manualPaymentArchiveBackupReceipt
	if err := c.signedRequestWithResponseLimit(ctx, http.MethodPut, path, body, &receipt, 16*1024); err != nil {
		return manualPaymentArchiveBackupReceipt{}, err
	}
	if receipt.Status != "stored" || receipt.SiteID != c.siteID ||
		receipt.SnapshotID != envelope.SnapshotID || receipt.StoredAt.IsZero() ||
		receipt.RetainedSnapshots < 1 || receipt.RetainedSnapshots > 30 {
		return manualPaymentArchiveBackupReceipt{}, errors.New("payment broker returned an invalid archive backup receipt")
	}
	return receipt, nil
}

func (c *paymentBrokerClient) fetchManualPaymentArchiveBackup(ctx context.Context) (manualPaymentArchiveBackupEnvelope, error) {
	if c == nil || !validPaymentToken(c.siteID, 2, 64) {
		return manualPaymentArchiveBackupEnvelope{}, errors.New("archive backup broker client is not initialized")
	}
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/archives/manual-payment/latest"
	var envelope manualPaymentArchiveBackupEnvelope
	if err := c.signedRequestWithResponseLimit(ctx, http.MethodGet, path, nil, &envelope, maxManualPaymentArchiveBackupEnvelopeSize); err != nil {
		return manualPaymentArchiveBackupEnvelope{}, err
	}
	if envelope.SiteID != c.siteID || envelope.Version != 1 || envelope.Algorithm != "AES-256-GCM" {
		return manualPaymentArchiveBackupEnvelope{}, errors.New("payment broker returned an invalid archive backup envelope")
	}
	return envelope, nil
}

func (c *paymentBrokerClient) configuredProviders(ctx context.Context) ([]string, error) {
	if c == nil || !validPaymentToken(c.siteID, 2, 64) {
		return nil, errors.New("payment broker client is not initialized")
	}
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/providers"
	var response brokerProviderListResponse
	if err := c.signedRequest(ctx, http.MethodGet, path, nil, &response); err != nil {
		return nil, err
	}
	if response.Status != "ok" || len(response.Providers) > 8 {
		return nil, errors.New("payment broker returned an invalid provider capability response")
	}
	seen := make(map[string]struct{}, len(response.Providers))
	for _, provider := range response.Providers {
		if provider != "sslcommerz" && provider != "bkash" && provider != "paystation" && provider != "shurjopay" && provider != "portpos" && provider != "aamarpay" && provider != "rocketbillpay" {
			return nil, errors.New("payment broker returned an unsupported provider capability")
		}
		if _, exists := seen[provider]; exists {
			return nil, errors.New("payment broker returned duplicate provider capabilities")
		}
		seen[provider] = struct{}{}
	}
	return append([]string(nil), response.Providers...), nil
}

func (c *paymentBrokerClient) providerSettings(ctx context.Context) ([]brokerProviderConfigStatus, error) {
	if c == nil || !validPaymentToken(c.siteID, 2, 64) {
		return nil, errors.New("payment broker client is not initialized")
	}
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/admin/providers"
	var response brokerProviderSettingsResponse
	if err := c.signedRequest(ctx, http.MethodGet, path, nil, &response); err != nil {
		return nil, err
	}
	if response.Status != "ok" || len(response.Providers) != 7 {
		return nil, errors.New("payment broker returned invalid provider configuration status")
	}
	seen := make(map[string]bool, 4)
	for _, item := range response.Providers {
		if item.Provider != "sslcommerz" && item.Provider != "bkash" && item.Provider != "paystation" && item.Provider != "shurjopay" && item.Provider != "portpos" && item.Provider != "aamarpay" && item.Provider != "rocketbillpay" {
			return nil, errors.New("payment broker returned an unsupported provider status")
		}
		if seen[item.Provider] {
			return nil, errors.New("payment broker returned duplicate provider status")
		}
		seen[item.Provider] = true
		if item.Enabled && (!item.Configured || !item.LastTestOK) {
			return nil, errors.New("payment broker returned an unsafe provider activation state")
		}
	}
	if !seen["sslcommerz"] || !seen["bkash"] || !seen["paystation"] || !seen["shurjopay"] || !seen["portpos"] || !seen["aamarpay"] || !seen["rocketbillpay"] {
		return nil, errors.New("payment broker omitted a supported provider status")
	}
	return response.Providers, nil
}

func (c *paymentBrokerClient) configureProvider(ctx context.Context, provider string, request brokerProviderConfigureRequest) (brokerProviderConfigStatus, error) {
	if c == nil || (provider != "sslcommerz" && provider != "bkash" && provider != "paystation" && provider != "shurjopay" && provider != "portpos" && provider != "aamarpay" && provider != "rocketbillpay") {
		return brokerProviderConfigStatus{}, errors.New("unsupported payment provider")
	}
	body, err := json.Marshal(request)
	if err != nil {
		return brokerProviderConfigStatus{}, errors.New("could not encode provider configuration")
	}
	defer zeroPaymentBrokerBytes(body)
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/admin/providers/" + url.PathEscape(provider)
	var response brokerProviderConfigStatus
	if err := c.signedRequest(ctx, http.MethodPost, path, body, &response); err != nil {
		return brokerProviderConfigStatus{}, err
	}
	if response.Provider != provider || !response.Configured || !response.LastTestOK ||
		(response.Enabled && response.Mode == "live" && !response.SandboxTestAccepted) {
		return brokerProviderConfigStatus{}, errors.New("payment broker returned an invalid provider activation result")
	}
	return response, nil
}

func zeroPaymentBrokerBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

func secureSameOriginAdminRequest(r *http.Request) bool {
	if r == nil || r.TLS == nil {
		return false
	}
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || origin.Scheme != "https" || origin.Host == "" || origin.User != nil ||
		origin.RawQuery != "" || origin.Fragment != "" || origin.Host != r.Host {
		return false
	}
	return true
}

func zeroBrokerProviderConfigureRequest(request *brokerProviderConfigureRequest) {
	if request == nil {
		return
	}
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

func adminPaymentProviderConfigHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		client, err := loadPaymentBrokerClient()
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"reachable": false, "providers": []brokerProviderConfigStatus{}})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		statuses, err := client.providerSettings(ctx)
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"reachable": false, "providers": []brokerProviderConfigStatus{}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"reachable": true, "providers": statuses})
	case http.MethodPost:
		if !secureSameOriginAdminRequest(r) {
			http.Error(w, `{"error":"Provider credentials can only be submitted by an administrator over same-origin HTTPS"}`, http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"Invalid provider configuration request"}`, http.StatusBadRequest)
			return
		}
		defer zeroPaymentBrokerBytes(body)
		var payload struct {
			Provider                  string `json:"provider"`
			Mode                      string `json:"mode"`
			Enabled                   bool   `json:"enabled"`
			SandboxTestAccepted       bool   `json:"sandbox_test_accepted"`
			SSLCommerzMultiCardName   string `json:"sslcommerz_multi_card_name,omitempty"`
			SSLCommerzCheckoutMode    string `json:"sslcommerz_checkout_mode,omitempty"`
			SSLCommerzInvoiceRefer    string `json:"sslcommerz_invoice_refer,omitempty"`
			SSLCommerzBanglaQREnabled bool   `json:"sslcommerz_bangla_qr_enabled,omitempty"`
			SSLCommerzStoreID         string `json:"sslcommerz_store_id,omitempty"`
			SSLCommerzPassword        string `json:"sslcommerz_store_password,omitempty"`
			BKashUsername             string `json:"bkash_username,omitempty"`
			BKashPassword             string `json:"bkash_password,omitempty"`
			BKashAppKey               string `json:"bkash_app_key,omitempty"`
			BKashAppSecret            string `json:"bkash_app_secret,omitempty"`
			PayStationMerchantID      string `json:"paystation_merchant_id,omitempty"`
			PayStationPassword        string `json:"paystation_password,omitempty"`
			ShurjoPayUsername         string `json:"shurjopay_username,omitempty"`
			ShurjoPayPassword         string `json:"shurjopay_password,omitempty"`
			ShurjoPayPrefix           string `json:"shurjopay_prefix,omitempty"`
			PortPosAppKey             string `json:"portpos_app_key,omitempty"`
			PortPosSecretKey          string `json:"portpos_secret_key,omitempty"`
			AamarStoreID              string `json:"aamarpay_store_id,omitempty"`
			AamarSignatureKey         string `json:"aamarpay_signature_key,omitempty"`
			RocketBillerID            string `json:"rocket_biller_id,omitempty"`
			RocketAPIUserID           string `json:"rocket_api_user_id,omitempty"`
			RocketAPIPassword         string `json:"rocket_api_password,omitempty"`
			RocketAuthUsername        string `json:"rocket_auth_username,omitempty"`
			RocketAuthPassword        string `json:"rocket_auth_password,omitempty"`
			RocketContractJSON        string `json:"rocket_contract_json,omitempty"`
		}
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || decoder.Decode(&struct{}{}) != io.EOF ||
			(payload.Provider != "sslcommerz" && payload.Provider != "bkash" && payload.Provider != "paystation" && payload.Provider != "shurjopay" && payload.Provider != "portpos" && payload.Provider != "aamarpay" && payload.Provider != "rocketbillpay") {
			payload.SSLCommerzStoreID, payload.SSLCommerzPassword = "", ""
			payload.SSLCommerzInvoiceRefer = ""
			payload.BKashUsername, payload.BKashPassword = "", ""
			payload.BKashAppKey, payload.BKashAppSecret = "", ""
			payload.PayStationMerchantID, payload.PayStationPassword = "", ""
			payload.ShurjoPayUsername, payload.ShurjoPayPassword, payload.ShurjoPayPrefix = "", "", ""
			payload.PortPosAppKey, payload.PortPosSecretKey = "", ""
			payload.AamarStoreID, payload.AamarSignatureKey = "", ""
			payload.RocketBillerID, payload.RocketAPIUserID, payload.RocketAPIPassword = "", "", ""
			payload.RocketAuthUsername, payload.RocketAuthPassword, payload.RocketContractJSON = "", "", ""
			http.Error(w, `{"error":"Invalid provider configuration request"}`, http.StatusBadRequest)
			return
		}
		defer func() {
			payload.SSLCommerzStoreID, payload.SSLCommerzPassword = "", ""
			payload.SSLCommerzInvoiceRefer = ""
			payload.BKashUsername, payload.BKashPassword = "", ""
			payload.BKashAppKey, payload.BKashAppSecret = "", ""
			payload.PayStationMerchantID, payload.PayStationPassword = "", ""
			payload.ShurjoPayUsername, payload.ShurjoPayPassword, payload.ShurjoPayPrefix = "", "", ""
			payload.PortPosAppKey, payload.PortPosSecretKey = "", ""
			payload.AamarStoreID, payload.AamarSignatureKey = "", ""
			payload.RocketBillerID, payload.RocketAPIUserID, payload.RocketAPIPassword = "", "", ""
			payload.RocketAuthUsername, payload.RocketAuthPassword, payload.RocketContractJSON = "", "", ""
		}()
		config := brokerProviderConfigureRequest{
			Mode: payload.Mode, Enabled: payload.Enabled, SandboxTestAccepted: payload.SandboxTestAccepted,
			SSLCommerzMultiCardName:   payload.SSLCommerzMultiCardName,
			SSLCommerzCheckoutMode:    payload.SSLCommerzCheckoutMode,
			SSLCommerzInvoiceRefer:    payload.SSLCommerzInvoiceRefer,
			SSLCommerzBanglaQREnabled: payload.SSLCommerzBanglaQREnabled,
			SSLCommerzStoreID:         payload.SSLCommerzStoreID, SSLCommerzPassword: payload.SSLCommerzPassword,
			BKashUsername: payload.BKashUsername, BKashPassword: payload.BKashPassword,
			BKashAppKey: payload.BKashAppKey, BKashAppSecret: payload.BKashAppSecret,
			PayStationMerchantID: payload.PayStationMerchantID, PayStationPassword: payload.PayStationPassword,
			ShurjoPayUsername: payload.ShurjoPayUsername, ShurjoPayPassword: payload.ShurjoPayPassword,
			ShurjoPayPrefix: payload.ShurjoPayPrefix,
			PortPosAppKey:   payload.PortPosAppKey, PortPosSecretKey: payload.PortPosSecretKey,
			AamarStoreID: payload.AamarStoreID, AamarSignatureKey: payload.AamarSignatureKey,
			RocketBillerID: payload.RocketBillerID, RocketAPIUserID: payload.RocketAPIUserID,
			RocketAPIPassword: payload.RocketAPIPassword, RocketAuthUsername: payload.RocketAuthUsername,
			RocketAuthPassword: payload.RocketAuthPassword, RocketContractJSON: payload.RocketContractJSON,
		}
		client, err := loadPaymentBrokerClient()
		if err != nil {
			zeroBrokerProviderConfigureRequest(&config)
			http.Error(w, `{"error":"Configure the hosted payment broker connection first"}`, http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		status, err := client.configureProvider(ctx, payload.Provider, config)
		zeroBrokerProviderConfigureRequest(&config)
		payload.SSLCommerzStoreID, payload.SSLCommerzPassword = "", ""
		payload.SSLCommerzInvoiceRefer = ""
		payload.BKashUsername, payload.BKashPassword = "", ""
		payload.BKashAppKey, payload.BKashAppSecret = "", ""
		payload.PayStationMerchantID, payload.PayStationPassword = "", ""
		payload.ShurjoPayUsername, payload.ShurjoPayPassword, payload.ShurjoPayPrefix = "", "", ""
		payload.PortPosAppKey, payload.PortPosSecretKey = "", ""
		payload.AamarStoreID, payload.AamarSignatureKey = "", ""
		payload.RocketBillerID, payload.RocketAPIUserID, payload.RocketAPIPassword = "", "", ""
		payload.RocketAuthUsername, payload.RocketAuthPassword, payload.RocketContractJSON = "", "", ""
		if err != nil {
			http.Error(w, `{"error":"Provider credentials could not be validated or saved; existing settings were preserved"}`, http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(status)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

func (c *paymentBrokerClient) createOrder(ctx context.Context, order PaymentOrder) (brokerOrderResponse, error) {
	if !validPaymentOrderID(order.ID) || (order.Provider != "sslcommerz" && order.Provider != "bkash" && order.Provider != "paystation" && order.Provider != "shurjopay" && order.Provider != "portpos" && order.Provider != "aamarpay" && order.Provider != "rocketbillpay") || order.VoucherSpec == nil {
		return brokerOrderResponse{}, errors.New("local order is not eligible for hosted checkout")
	}
	body, err := json.Marshal(brokerOrderRequest{
		OrderID: order.ID, Provider: order.Provider, Plan: order.Plan, AmountMinor: order.AmountMinor,
		Currency: order.Currency, VoucherSpec: *order.VoucherSpec,
	})
	if err != nil {
		return brokerOrderResponse{}, err
	}
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/orders"
	var response brokerOrderResponse
	if err := c.signedRequest(ctx, http.MethodPost, path, body, &response); err != nil {
		return brokerOrderResponse{}, err
	}
	if response.OrderID != order.ID || response.Provider != order.Provider || response.Plan != order.Plan ||
		response.AmountMinor != order.AmountMinor || response.Currency != "BDT" ||
		!validPaymentToken(response.TransactionID, 1, 128) || !validBrokerCheckoutURL(c.baseURL, response.CheckoutURL) {
		return brokerOrderResponse{}, errors.New("payment broker response does not match the local payment order")
	}
	return response, nil
}

func (c *paymentBrokerClient) getOrder(ctx context.Context, order PaymentOrder) (brokerOrderResponse, error) {
	if !validPaymentOrderID(order.ID) || (order.Provider != "sslcommerz" && order.Provider != "bkash" && order.Provider != "paystation" && order.Provider != "shurjopay" && order.Provider != "portpos" && order.Provider != "aamarpay" && order.Provider != "rocketbillpay") {
		return brokerOrderResponse{}, errors.New("local order is not eligible for broker status lookup")
	}
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/orders/" + url.PathEscape(order.ID)
	var response brokerOrderResponse
	if err := c.signedRequest(ctx, http.MethodGet, path, nil, &response); err != nil {
		return brokerOrderResponse{}, err
	}
	if response.OrderID != order.ID || response.Provider != order.Provider || response.Plan != order.Plan ||
		response.AmountMinor != order.AmountMinor || response.Currency != order.Currency ||
		!validPaymentToken(response.TransactionID, 1, 128) {
		return brokerOrderResponse{}, errors.New("payment broker status does not match the local order")
	}
	if response.EventID != "" && !validPaymentToken(response.EventID, 16, 128) {
		return brokerOrderResponse{}, errors.New("payment broker returned an invalid provider event ID")
	}
	if !validPaymentChannelLabel(response.PaymentChannel) {
		return brokerOrderResponse{}, errors.New("payment broker returned invalid payment channel metadata")
	}
	return response, nil
}

func validBrokerCheckoutURL(base, checkout string) bool {
	baseURL, err := url.Parse(base)
	if err != nil {
		return false
	}
	checkoutURL, err := url.Parse(checkout)
	if err != nil || checkoutURL.Scheme != "https" || checkoutURL.Host != baseURL.Host ||
		checkoutURL.User != nil || checkoutURL.RawQuery != "" || checkoutURL.Fragment != "" ||
		!strings.HasPrefix(checkoutURL.Path, "/checkout/") {
		return false
	}
	return validPaymentToken(strings.TrimPrefix(checkoutURL.Path, "/checkout/"), 40, 64)
}

func savePaymentOrderCheckoutURL(orderID, checkoutURL string) (PaymentOrder, error) {
	if !validPaymentOrderID(orderID) {
		return PaymentOrder{}, errors.New("invalid payment order ID")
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
	if order.Status != "pending" {
		return PaymentOrder{}, errors.New("only a pending payment order can store a checkout URL")
	}
	if order.CheckoutURL != "" && order.CheckoutURL != checkoutURL {
		return PaymentOrder{}, errors.New("payment order already has a different checkout URL")
	}
	order.CheckoutURL = checkoutURL
	order.UpdatedAt = time.Now().UTC()
	orders[index] = order
	if err := savePaymentOrdersLocked(orders); err != nil {
		return PaymentOrder{}, err
	}
	return order, nil
}

func newPaymentIdempotencyKey() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

type paymentBrokerConfigView struct {
	URL        string `json:"url"`
	SiteID     string `json:"site_id"`
	Configured bool   `json:"configured"`
}

func adminPaymentBrokerConfigHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		info, err := os.Lstat(paymentBrokerConfigPath)
		if errors.Is(err, os.ErrNotExist) {
			_ = json.NewEncoder(w).Encode(paymentBrokerConfigView{Configured: false})
			return
		}
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 ||
			info.Mode().Perm()&0077 != 0 || info.Size() <= 0 || info.Size() > 4096 {
			http.Error(w, `{"error":"Broker configuration is unavailable or has unsafe permissions"}`, http.StatusInternalServerError)
			return
		}
		data, err := os.ReadFile(paymentBrokerConfigPath)
		if err != nil {
			http.Error(w, `{"error":"Could not read broker configuration"}`, http.StatusInternalServerError)
			return
		}
		defer zeroPaymentBrokerBytes(data)
		var cfg paymentBrokerConfig
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&cfg) != nil || decoder.Decode(&struct{}{}) != io.EOF {
			http.Error(w, `{"error":"Broker configuration is invalid"}`, http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(paymentBrokerConfigView{URL: cfg.URL, SiteID: cfg.SiteID, Configured: true})
	case http.MethodPost:
		if !secureSameOriginAdminRequest(r) {
			http.Error(w, `{"error":"Broker credentials can only be saved by an administrator over same-origin HTTPS"}`, http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"Invalid broker configuration"}`, http.StatusBadRequest)
			return
		}
		defer zeroPaymentBrokerBytes(body)
		var cfg paymentBrokerConfig
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&cfg) != nil || decoder.Decode(&struct{}{}) != io.EOF {
			cfg.SiteKeyHex = ""
			http.Error(w, `{"error":"Invalid broker configuration"}`, http.StatusBadRequest)
			return
		}
		u, err := url.Parse(strings.TrimSpace(cfg.URL))
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			cfg.SiteKeyHex = ""
			http.Error(w, `{"error":"Broker URL must be an HTTPS origin"}`, http.StatusBadRequest)
			return
		}
		if !validPaymentToken(strings.TrimSpace(cfg.SiteID), 2, 64) {
			cfg.SiteKeyHex = ""
			http.Error(w, `{"error":"Invalid broker site ID"}`, http.StatusBadRequest)
			return
		}
		cfg.URL = strings.TrimRight(u.String(), "/")
		cfg.SiteID = strings.TrimSpace(cfg.SiteID)
		if strings.TrimSpace(cfg.SiteKeyHex) == "" {
			// A blank key means preserve the existing value; secrets are never
			// returned to the browser after first entry.
			info, statErr := os.Lstat(paymentBrokerConfigPath)
			if statErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 || info.Size() <= 0 || info.Size() > 4096 {
				cfg.SiteKeyHex = ""
				http.Error(w, `{"error":"Enter a site key when configuring the broker for the first time"}`, http.StatusBadRequest)
				return
			}
			existingBytes, readErr := os.ReadFile(paymentBrokerConfigPath)
			if readErr != nil {
				cfg.SiteKeyHex = ""
				http.Error(w, `{"error":"Could not preserve the existing broker key"}`, http.StatusInternalServerError)
				return
			}
			var existing paymentBrokerConfig
			existingDecoder := json.NewDecoder(bytes.NewReader(existingBytes))
			existingDecoder.DisallowUnknownFields()
			validExisting := existingDecoder.Decode(&existing) == nil && existingDecoder.Decode(&struct{}{}) == io.EOF &&
				validPaymentToken(existing.SiteID, 2, 64)
			zeroPaymentBrokerBytes(existingBytes)
			if !validExisting {
				cfg.SiteKeyHex = ""
				http.Error(w, `{"error":"Existing broker configuration is invalid; set a new site key"}`, http.StatusConflict)
				return
			}
			cfg.SiteKeyHex = existing.SiteKeyHex
			if existing.SiteID != cfg.SiteID {
				cfg.SiteKeyHex = ""
				http.Error(w, `{"error":"Changing the site ID requires entering its matching site key"}`, http.StatusBadRequest)
				return
			}
		}
		key, err := hex.DecodeString(strings.TrimSpace(cfg.SiteKeyHex))
		if err != nil || len(key) < 32 || len(key) > 128 {
			zeroPaymentBrokerBytes(key)
			cfg.SiteKeyHex = ""
			http.Error(w, `{"error":"Site key must be 32 to 128 random bytes encoded as hex"}`, http.StatusBadRequest)
			return
		}
		zeroPaymentBrokerBytes(key)
		cfg.SiteKeyHex = strings.ToLower(strings.TrimSpace(cfg.SiteKeyHex))
		if err := writeJSONAtomic(paymentBrokerConfigPath, cfg, 0600); err != nil {
			cfg.SiteKeyHex = ""
			http.Error(w, `{"error":"Could not securely save broker configuration"}`, http.StatusInternalServerError)
			return
		}
		cfg.SiteKeyHex = ""
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

func (c *paymentBrokerClient) refundOrder(ctx context.Context, order PaymentOrder, remarks string) (brokerOrderResponse, error) {
	if !validPaymentOrderID(order.ID) || (order.Provider != "sslcommerz" && order.Provider != "bkash") || order.Status != "verified" {
		return brokerOrderResponse{}, errors.New("only a verified supported-provider order can be refunded")
	}
	body, err := json.Marshal(struct {
		Remarks string `json:"remarks"`
	}{Remarks: strings.TrimSpace(remarks)})
	if err != nil {
		return brokerOrderResponse{}, err
	}
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/orders/" + url.PathEscape(order.ID) + "/refund"
	var response brokerOrderResponse
	if err := c.signedRequest(ctx, http.MethodPost, path, body, &response); err != nil {
		return brokerOrderResponse{}, err
	}
	if response.OrderID != order.ID || response.Provider != order.Provider || response.Plan != order.Plan || response.AmountMinor != order.AmountMinor ||
		response.Currency != order.Currency || !validPaymentToken(response.TransactionID, 1, 128) ||
		(response.RefundStatus != "processing" && response.RefundStatus != "refunded" && response.RefundStatus != "failed" && response.RefundStatus != "cancelled") {
		return brokerOrderResponse{}, errors.New("payment broker refund response does not match the local order")
	}
	if response.RefundAmountMinor != order.AmountMinor {
		return brokerOrderResponse{}, errors.New("payment broker returned a non-full refund amount")
	}
	if response.Status == "refunded" && !validPaymentToken(response.EventID, 16, 128) {
		return brokerOrderResponse{}, errors.New("refunded broker order is missing its event ID")
	}
	return response, nil
}

type brokerIdentityFlow struct {
	FlowID           string    `json:"flow_id"`
	Factor           string    `json:"factor"`
	Status           string    `json:"status"`
	AuthorizationURL string    `json:"authorization_url,omitempty"`
	SubjectHash      string    `json:"subject_hash,omitempty"`
	ExpiresAt        time.Time `json:"expires_at"`
}

type brokerIdentityCreateRequest struct {
	Factor   string `json:"factor"`
	Phone    string `json:"phone,omitempty"`
	ClientIP string `json:"client_ip"`
}

type brokerIdentityCheckRequest struct {
	Code string `json:"code"`
}

func validBrokerIdentityFlowID(value string) bool {
	if len(value) != 32 {
		return false
	}
	for _, ch := range value {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func validBrokerIdentitySubjectHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, ch := range value {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}
	return true
}

func (c *paymentBrokerClient) createIdentityFlow(ctx context.Context, factor, phone, clientIP string) (brokerIdentityFlow, error) {
	var response brokerIdentityFlow
	if c == nil || !validPaymentToken(c.siteID, 2, 64) {
		return response, errors.New("hosted identity broker is not configured")
	}
	switch factor {
	case "sms", "google", "facebook":
	default:
		return response, errors.New("unsupported identity verification factor")
	}
	body, err := json.Marshal(brokerIdentityCreateRequest{Factor: factor, Phone: phone, ClientIP: clientIP})
	if err != nil {
		return response, errors.New("could not encode identity verification request")
	}
	defer zeroPaymentBrokerBytes(body)
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/identity/flows"
	if err := c.signedRequest(ctx, http.MethodPost, path, body, &response); err != nil {
		return brokerIdentityFlow{}, err
	}
	if !validBrokerIdentityFlowID(response.FlowID) || response.Factor != factor ||
		response.Status != "pending" || response.ExpiresAt.IsZero() {
		return brokerIdentityFlow{}, errors.New("hosted broker returned an invalid identity flow")
	}
	if factor == "sms" && response.AuthorizationURL != "" {
		return brokerIdentityFlow{}, errors.New("hosted broker returned an unexpected SMS authorization URL")
	}
	if factor != "sms" && !validIdentityAuthorizationURL(factor, response.AuthorizationURL) {
		return brokerIdentityFlow{}, errors.New("hosted broker returned an invalid identity authorization URL")
	}
	return response, nil
}

func validIdentityAuthorizationURL(factor, value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" {
		return false
	}
	switch factor {
	case "google":
		return u.Host == "accounts.google.com" && u.Path == "/o/oauth2/v2/auth"
	case "facebook":
		return u.Host == "www.facebook.com" && strings.HasPrefix(u.Path, "/v27.0/dialog/oauth")
	default:
		return false
	}
}

func (c *paymentBrokerClient) checkIdentitySMS(ctx context.Context, flowID, code string) (brokerIdentityFlow, error) {
	var response brokerIdentityFlow
	if c == nil || !validBrokerIdentityFlowID(flowID) {
		return response, errors.New("SMS identity flow is invalid")
	}
	body, err := json.Marshal(brokerIdentityCheckRequest{Code: code})
	if err != nil {
		return response, errors.New("could not encode SMS verification request")
	}
	defer zeroPaymentBrokerBytes(body)
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/identity/flows/" + url.PathEscape(flowID) + "/check"
	if err := c.signedRequest(ctx, http.MethodPost, path, body, &response); err != nil {
		return brokerIdentityFlow{}, err
	}
	if response.FlowID != flowID || response.Factor != "sms" || response.Status != "verified" ||
		!validBrokerIdentitySubjectHash(response.SubjectHash) {
		return brokerIdentityFlow{}, errors.New("hosted broker did not return a verified SMS identity")
	}
	return response, nil
}

func (c *paymentBrokerClient) identityFlow(ctx context.Context, flowID string) (brokerIdentityFlow, error) {
	var response brokerIdentityFlow
	if c == nil || !validBrokerIdentityFlowID(flowID) {
		return response, errors.New("identity flow is invalid")
	}
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/identity/flows/" + url.PathEscape(flowID)
	if err := c.signedRequest(ctx, http.MethodGet, path, nil, &response); err != nil {
		return brokerIdentityFlow{}, err
	}
	if response.FlowID != flowID || (response.Factor != "google" && response.Factor != "facebook" && response.Factor != "sms") ||
		(response.Status != "pending" && response.Status != "verified" && response.Status != "failed") {
		return brokerIdentityFlow{}, errors.New("hosted broker returned an invalid identity status")
	}
	if response.Status == "verified" && !validBrokerIdentitySubjectHash(response.SubjectHash) {
		return brokerIdentityFlow{}, errors.New("hosted broker returned an invalid verified identity digest")
	}
	if response.Status != "verified" && response.SubjectHash != "" {
		return brokerIdentityFlow{}, errors.New("hosted broker returned an unexpected identity digest")
	}
	return response, nil
}
