package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const providerConfigAAD = "openlink-payment-provider-config-v2"
const providerConfigVersion = 2

// zeroBytes clears transient byte buffers on a best-effort basis. Go strings
// and copies held by the runtime cannot be reliably zeroized.
func zeroBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

type ProviderConfigureRequest struct {
	Mode                string `json:"mode"`
	Enabled             bool   `json:"enabled"`
	SandboxTestAccepted bool   `json:"sandbox_test_accepted"`
	SSLCommerzMultiCardName string `json:"sslcommerz_multi_card_name,omitempty"`
	SSLCommerzCheckoutMode string `json:"sslcommerz_checkout_mode,omitempty"`
	SSLCommerzInvoiceRefer string `json:"sslcommerz_invoice_refer,omitempty"`
	SSLCommerzBanglaQREnabled bool `json:"sslcommerz_bangla_qr_enabled,omitempty"`
	// SandboxProofOrderID is assigned by the authenticated broker handler only.
	// It is deliberately excluded from JSON so a site cannot self-assert proof.
	SandboxProofOrderID string `json:"-"`
	SSLCommerzStoreID   string `json:"sslcommerz_store_id,omitempty"`
	SSLCommerzPassword  string `json:"sslcommerz_store_password,omitempty"`
	BKashUsername       string `json:"bkash_username,omitempty"`
	BKashPassword       string `json:"bkash_password,omitempty"`
	BKashAppKey         string `json:"bkash_app_key,omitempty"`
	BKashAppSecret      string `json:"bkash_app_secret,omitempty"`
	PayStationMerchantID string `json:"paystation_merchant_id,omitempty"`
	PayStationPassword   string `json:"paystation_password,omitempty"`
	ShurjoPayUsername    string `json:"shurjopay_username,omitempty"`
	ShurjoPayPassword    string `json:"shurjopay_password,omitempty"`
	ShurjoPayPrefix      string `json:"shurjopay_prefix,omitempty"`
	PortPosAppKey        string `json:"portpos_app_key,omitempty"`
	PortPosSecretKey     string `json:"portpos_secret_key,omitempty"`
	AamarStoreID         string `json:"aamarpay_store_id,omitempty"`
	AamarSignatureKey    string `json:"aamarpay_signature_key,omitempty"`
	RocketBillerID       string `json:"rocket_biller_id,omitempty"`
	RocketAPIUserID      string `json:"rocket_api_user_id,omitempty"`
	RocketAPIPassword    string `json:"rocket_api_password,omitempty"`
	RocketAuthUsername   string `json:"rocket_auth_username,omitempty"`
	RocketAuthPassword   string `json:"rocket_auth_password,omitempty"`
	RocketContractJSON   string `json:"rocket_contract_json,omitempty"`
}

// ProviderCredentialSet holds one environment's credentials. Sandbox and
// production values are kept separate because merchant systems issue distinct
// test and live credentials.
type ProviderCredentialSet struct {
	SSLCommerzStoreID  string `json:"sslcommerz_store_id,omitempty"`
	SSLCommerzPassword string `json:"sslcommerz_store_password,omitempty"`
	SSLCommerzMultiCardName string `json:"sslcommerz_multi_card_name,omitempty"`
	SSLCommerzCheckoutMode string `json:"sslcommerz_checkout_mode,omitempty"`
	SSLCommerzInvoiceRefer string `json:"sslcommerz_invoice_refer,omitempty"`
	SSLCommerzBanglaQREnabled bool `json:"sslcommerz_bangla_qr_enabled,omitempty"`
	BKashUsername      string `json:"bkash_username,omitempty"`
	BKashPassword      string `json:"bkash_password,omitempty"`
	BKashAppKey        string `json:"bkash_app_key,omitempty"`
	BKashAppSecret     string `json:"bkash_app_secret,omitempty"`
	PayStationMerchantID string `json:"paystation_merchant_id,omitempty"`
	PayStationPassword   string `json:"paystation_password,omitempty"`
	ShurjoPayUsername    string `json:"shurjopay_username,omitempty"`
	ShurjoPayPassword    string `json:"shurjopay_password,omitempty"`
	ShurjoPayPrefix      string `json:"shurjopay_prefix,omitempty"`
	PortPosAppKey        string `json:"portpos_app_key,omitempty"`
	PortPosSecretKey     string `json:"portpos_secret_key,omitempty"`
	AamarStoreID         string `json:"aamarpay_store_id,omitempty"`
	AamarSignatureKey    string `json:"aamarpay_signature_key,omitempty"`
	RocketBillerID       string `json:"rocket_biller_id,omitempty"`
	RocketAPIUserID      string `json:"rocket_api_user_id,omitempty"`
	RocketAPIPassword    string `json:"rocket_api_password,omitempty"`
	RocketAuthUsername   string `json:"rocket_auth_username,omitempty"`
	RocketAuthPassword   string `json:"rocket_auth_password,omitempty"`
	RocketContractJSON   string `json:"rocket_contract_json,omitempty"`
}

// ProviderCredentialRecord is persisted only inside the AES-GCM envelope.
// Never return this type from an HTTP handler or log it.
type ProviderCredentialVersion struct {
	Mode       string                `json:"mode"`
	Credential ProviderCredentialSet `json:"credential_set"`
	CreatedAt  time.Time             `json:"created_at"`
}

type ProviderCredentialRecord struct {
	Mode                    string                `json:"mode"`
	CredentialVersions      map[string]ProviderCredentialVersion `json:"credential_versions,omitempty"`
	Enabled                 bool                  `json:"enabled"`
	SandboxCredentials      ProviderCredentialSet `json:"sandbox_credentials"`
	LiveCredentials         ProviderCredentialSet `json:"live_credentials"`
	SandboxTestAccepted     bool                  `json:"sandbox_test_accepted"`
	SandboxCredentialDigest string                `json:"sandbox_credential_digest,omitempty"`
	SandboxProofOrderID     string                `json:"sandbox_proof_order_id,omitempty"`
	SandboxLastTestAt       time.Time             `json:"sandbox_last_test_at,omitempty"`
	SandboxLastTestOK       bool                  `json:"sandbox_last_test_ok"`
	LiveLastTestAt          time.Time             `json:"live_last_test_at,omitempty"`
	LiveLastTestOK          bool                  `json:"live_last_test_ok"`
}

type ProviderConfigStatus struct {
	Provider            string    `json:"provider"`
	Mode                string    `json:"mode,omitempty"`
	Configured          bool      `json:"configured"`
	Enabled             bool      `json:"enabled"`
	LastTestOK          bool      `json:"last_test_ok"`
	LastTestAt          time.Time `json:"last_test_at,omitempty"`
	SandboxConfigured   bool      `json:"sandbox_configured"`
	SandboxLastTestOK   bool      `json:"sandbox_last_test_ok"`
	SandboxLastTestAt   time.Time `json:"sandbox_last_test_at,omitempty"`
	SandboxTestAccepted bool      `json:"sandbox_test_accepted"`
	LiveConfigured      bool      `json:"live_configured"`
	LiveLastTestOK      bool      `json:"live_last_test_ok"`
	LiveLastTestAt      time.Time `json:"live_last_test_at,omitempty"`
	SSLCommerzMultiCardName string    `json:"sslcommerz_multi_card_name,omitempty"`
	SSLCommerzCheckoutMode string    `json:"sslcommerz_checkout_mode,omitempty"`
	SSLCommerzInvoiceReferConfigured bool `json:"sslcommerz_invoice_refer_configured"`
	SSLCommerzBanglaQREnabled bool `json:"sslcommerz_bangla_qr_enabled"`
	SSLCommerzSandboxMultiCardName string `json:"sslcommerz_sandbox_multi_card_name,omitempty"`
	SSLCommerzSandboxCheckoutMode string `json:"sslcommerz_sandbox_checkout_mode,omitempty"`
	SSLCommerzSandboxInvoiceReferConfigured bool `json:"sslcommerz_sandbox_invoice_refer_configured"`
	SSLCommerzSandboxBanglaQREnabled bool `json:"sslcommerz_sandbox_bangla_qr_enabled"`
	SSLCommerzLiveMultiCardName string `json:"sslcommerz_live_multi_card_name,omitempty"`
	SSLCommerzLiveCheckoutMode string `json:"sslcommerz_live_checkout_mode,omitempty"`
	SSLCommerzLiveInvoiceReferConfigured bool `json:"sslcommerz_live_invoice_refer_configured"`
	SSLCommerzLiveBanglaQREnabled bool `json:"sslcommerz_live_bangla_qr_enabled"`
	RocketBillerID           string    `json:"rocket_biller_id,omitempty"`
}

type providerConfigDisk struct {
	Version   int                                 `json:"version"`
	Providers map[string]ProviderCredentialRecord `json:"providers"`
}

type encryptedProviderConfig struct {
	Version    int    `json:"version"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

type ProviderConfigStore struct {
	mu             sync.RWMutex
	opMu           sync.Mutex
	path           string
	aead           cipher.AEAD
	fingerprintKey [32]byte
	records        map[string]ProviderCredentialRecord
}

func deriveProviderFingerprintKey(masterKey []byte) [32]byte {
	var derived [32]byte
	mac := hmac.New(sha256.New, masterKey)
	_, _ = mac.Write([]byte("OpenLink payment credential-version HMAC key v1"))
	sum := mac.Sum(nil)
	copy(derived[:], sum)
	zeroBytes(sum)
	return derived
}

func OpenProviderConfigStore(path, keyPath string) (*ProviderConfigStore, error) {
	if strings.TrimSpace(path) == "" || strings.TrimSpace(keyPath) == "" {
		return nil, errors.New("provider credential store path and encryption key file are required")
	}
	keyInfo, err := os.Lstat(keyPath)
	if err != nil {
		return nil, errors.New("provider credential encryption key metadata could not be read")
	}
	if !keyInfo.Mode().IsRegular() || keyInfo.Mode().Perm()&0077 != 0 || keyInfo.Size() != 32 {
		return nil, errors.New("provider credential encryption key must be a 32-byte regular file with mode 0600 or stricter")
	}
	key, err := os.ReadFile(keyPath)
	if err != nil || len(key) != 32 {
		zeroBytes(key)
		return nil, errors.New("provider credential encryption key could not be read")
	}
	defer zeroBytes(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("provider credential encryption could not be initialized")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("provider credential encryption could not be initialized")
	}
	store := &ProviderConfigStore{
		path: path, aead: aead, fingerprintKey: deriveProviderFingerprintKey(key),
		records: make(map[string]ProviderCredentialRecord),
	}
	if err := store.load(); err != nil {
		return nil, err
	}
	return store, nil
}

func validatePrivateProviderConfigDirectory(path string, create bool) error {
	if create {
		if err := os.MkdirAll(path, 0700); err != nil {
			return errors.New("provider configuration directory could not be created")
		}
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) && !create {
		return nil
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return errors.New("provider configuration directory must be a private directory with mode 0700 or stricter")
	}
	return nil
}

func (s *ProviderConfigStore) load() error {
	if err := validatePrivateProviderConfigDirectory(filepath.Dir(s.path), false); err != nil {
		return err
	}
	info, err := os.Lstat(s.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return errors.New("encrypted provider configuration metadata could not be read")
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() <= 0 || info.Size() > 128*1024 {
		return errors.New("encrypted provider configuration must be a private regular file no larger than 128 KiB")
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return errors.New("encrypted provider configuration could not be read")
	}
	defer zeroBytes(data)
	var envelope encryptedProviderConfig
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil || decoder.Decode(&struct{}{}) != io.EOF || envelope.Version != 2 {
		return errors.New("encrypted provider configuration envelope is invalid")
	}
	nonce, nonceErr := base64.RawStdEncoding.DecodeString(envelope.Nonce)
	ciphertext, cipherErr := base64.RawStdEncoding.DecodeString(envelope.Ciphertext)
	if nonceErr != nil || cipherErr != nil || len(nonce) != s.aead.NonceSize() || len(ciphertext) < s.aead.Overhead() {
		return errors.New("encrypted provider configuration envelope is invalid")
	}
	defer zeroBytes(ciphertext)
	plain, err := s.aead.Open(nil, nonce, ciphertext, []byte(providerConfigAAD))
	if err != nil {
		return errors.New("provider configuration cannot be decrypted; check the mounted encryption key and restore the matching backup")
	}
	defer zeroBytes(plain)
	var disk providerConfigDisk
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&disk); err != nil || dec.Decode(&struct{}{}) != io.EOF || disk.Version != providerConfigVersion || disk.Providers == nil {
		return errors.New("decrypted provider configuration is invalid")
	}
	for provider, record := range disk.Providers {
		// Version-2 records only carried an administrator checkbox and a
		// credential digest. They did not bind acceptance to a verified order.
		// Preserve credentials, but invalidate that legacy attestation.
		if record.SandboxTestAccepted && record.SandboxProofOrderID == "" {
			record.SandboxTestAccepted = false
			record.SandboxCredentialDigest = ""
			// A legacy live-mode enablement depended only on an operator
			// checkbox. Preserve its credentials and history, but disable new
			// live checkouts until a real sandbox order is re-verified.
			if record.Mode == "live" {
				record.Enabled = false
			}
		}
		if !validGatewayProvider(provider) || validateProviderRecord(s.fingerprintKey[:], provider, record) != nil {
			return errors.New("decrypted provider configuration contains an invalid record")
		}
		s.records[provider] = record
	}
	return nil
}

func validateProviderSecret(v string, max int) bool {
	if strings.TrimSpace(v) == "" || len(v) > max {
		return false
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validSSLCommerzMultiCardName(value string) bool {
	// SSLCOMMERZ documents a comma-separated list and limits this field to
	// 30 characters. Keep combinations short and strictly allowlisted.
	if value == "" {
		return true
	}
	if len(value) > 30 {
		return false
	}
	allowed := map[string]struct{}{
		"mobilebank": {}, "internetbank": {}, "othercard": {}, "visacard": {},
		"mastercard": {}, "amexcard": {}, "brac_visa": {}, "dbbl_visa": {},
		"city_visa": {}, "ebl_visa": {}, "sbl_visa": {}, "brac_master": {},
		"dbbl_master": {}, "city_master": {}, "ebl_master": {}, "sbl_master": {},
		"city_amex": {}, "qcash": {}, "dbbl_nexus": {}, "bankasia": {}, "abbank": {},
		"ibbl": {}, "mtbl": {}, "bkash": {}, "dbblmobilebanking": {}, "city": {},
		"upay": {}, "tapnpay": {},
	}
	parts := strings.Split(value, ",")
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		if _, ok := allowed[part]; !ok {
			return false
		}
		if _, duplicate := seen[part]; duplicate {
			return false
		}
		seen[part] = struct{}{}
	}
	return true
}

func validShurjoPayPrefix(value string) bool {
	if len(value) < 1 || len(value) > 5 {
		return false
	}
	for _, r := range value {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}

func providerCredentialSetHasAny(provider string, set ProviderCredentialSet) bool {
	switch provider {
	case "sslcommerz":
		return set.SSLCommerzStoreID != "" || set.SSLCommerzPassword != "" || set.SSLCommerzCheckoutMode != "" || set.SSLCommerzInvoiceRefer != "" || set.SSLCommerzBanglaQREnabled
	case "bkash":
		return set.BKashUsername != "" || set.BKashPassword != "" || set.BKashAppKey != "" || set.BKashAppSecret != ""
	case "paystation":
		return set.PayStationMerchantID != "" || set.PayStationPassword != ""
	case "shurjopay":
		return set.ShurjoPayUsername != "" || set.ShurjoPayPassword != "" || set.ShurjoPayPrefix != ""
	case "portpos":
		return set.PortPosAppKey != "" || set.PortPosSecretKey != ""
	case "aamarpay":
		return set.AamarStoreID != "" || set.AamarSignatureKey != ""
	case "rocketbillpay":
		return set.RocketBillerID != "" || set.RocketAPIUserID != "" || set.RocketAPIPassword != "" ||
			set.RocketAuthUsername != "" || set.RocketAuthPassword != "" || set.RocketContractJSON != ""
	default:
		return false
	}
}

func providerCredentialSetHasForeignCredentials(provider string, set ProviderCredentialSet) bool {
	ssl := set.SSLCommerzStoreID != "" || set.SSLCommerzPassword != "" || set.SSLCommerzMultiCardName != "" || set.SSLCommerzCheckoutMode != "" || set.SSLCommerzInvoiceRefer != "" || set.SSLCommerzBanglaQREnabled
	bkash := set.BKashUsername != "" || set.BKashPassword != "" || set.BKashAppKey != "" || set.BKashAppSecret != ""
	paystation := set.PayStationMerchantID != "" || set.PayStationPassword != ""
	shurjo := set.ShurjoPayUsername != "" || set.ShurjoPayPassword != "" || set.ShurjoPayPrefix != ""
	portpos := set.PortPosAppKey != "" || set.PortPosSecretKey != ""
	aamar := set.AamarStoreID != "" || set.AamarSignatureKey != ""
	rocket := set.RocketBillerID != "" || set.RocketAPIUserID != "" || set.RocketAPIPassword != "" ||
		set.RocketAuthUsername != "" || set.RocketAuthPassword != "" || set.RocketContractJSON != ""
	switch provider {
	case "sslcommerz":
		return bkash || paystation || shurjo || portpos || aamar || rocket
	case "bkash":
		return ssl || paystation || shurjo || portpos || aamar || rocket
	case "paystation":
		return ssl || bkash || shurjo || portpos || aamar || rocket
	case "shurjopay":
		return ssl || bkash || paystation || portpos || aamar || rocket
	case "portpos":
		return ssl || bkash || paystation || shurjo || aamar || rocket
	case "aamarpay":
		return ssl || bkash || paystation || shurjo || portpos || rocket
	case "rocketbillpay":
		return ssl || bkash || paystation || shurjo || portpos || aamar
	default:
		return true
	}
}

func validateProviderCredentialSet(provider string, set ProviderCredentialSet) error {
	if providerCredentialSetHasForeignCredentials(provider, set) {
		return errors.New("credentials for another payment provider are present")
	}
	switch provider {
	case "sslcommerz":
		if set.PayStationMerchantID != "" || set.PayStationPassword != "" ||
			set.BKashUsername != "" || set.BKashPassword != "" || set.BKashAppKey != "" || set.BKashAppSecret != "" {
			return errors.New("bKash credentials cannot be stored in an SSLCOMMERZ credential set")
		}
		if !validateProviderSecret(set.SSLCommerzStoreID, 30) || !validateProviderSecret(set.SSLCommerzPassword, 30) {
			return errors.New("incomplete SSLCOMMERZ credentials")
		}
		if !validSSLCommerzMultiCardName(set.SSLCommerzMultiCardName) {
			return errors.New("unsupported SSLCOMMERZ hosted payment channel filter")
		}
		checkoutMode := set.SSLCommerzCheckoutMode
		if checkoutMode == "" { checkoutMode = "hosted" }
		if checkoutMode != "hosted" && checkoutMode != "invoice" {
			return errors.New("unsupported SSLCOMMERZ checkout mode")
		}
		if set.SSLCommerzInvoiceRefer != "" && (!isToken(set.SSLCommerzInvoiceRefer) || len(set.SSLCommerzInvoiceRefer) > 30) {
			return errors.New("invalid SSLCOMMERZ Invoice API refer")
		}
		if checkoutMode == "invoice" && set.SSLCommerzInvoiceRefer == "" {
			return errors.New("SSLCOMMERZ Invoice API refer is required for invoice checkout")
		}
		if set.SSLCommerzBanglaQREnabled && checkoutMode != "invoice" {
			return errors.New("Bangla QR requires SSLCOMMERZ Invoice checkout mode")
		}
	case "bkash":
		if set.PayStationMerchantID != "" || set.PayStationPassword != "" ||
			set.SSLCommerzStoreID != "" || set.SSLCommerzPassword != "" || set.SSLCommerzMultiCardName != "" {
			return errors.New("SSLCOMMERZ credentials and filters cannot be stored in a bKash credential set")
		}
		if !validateProviderSecret(set.BKashUsername, 128) ||
			!validateProviderSecret(set.BKashPassword, 256) ||
			!validateProviderSecret(set.BKashAppKey, 256) ||
			!validateProviderSecret(set.BKashAppSecret, 256) {
			return errors.New("incomplete bKash credentials")
		}
	case "paystation":
		if set.SSLCommerzStoreID != "" || set.SSLCommerzPassword != "" || set.SSLCommerzMultiCardName != "" ||
			set.BKashUsername != "" || set.BKashPassword != "" || set.BKashAppKey != "" || set.BKashAppSecret != "" ||
			set.ShurjoPayUsername != "" || set.ShurjoPayPassword != "" || set.ShurjoPayPrefix != "" {
			return errors.New("credentials for other providers cannot be stored in a PayStation credential set")
		}
		if !validateProviderSecret(set.PayStationMerchantID, 96) || !validateProviderSecret(set.PayStationPassword, 256) {
			return errors.New("incomplete PayStation credentials")
		}
	case "shurjopay":
		if !validateProviderSecret(set.ShurjoPayUsername, 128) ||
			!validateProviderSecret(set.ShurjoPayPassword, 256) ||
			!validShurjoPayPrefix(set.ShurjoPayPrefix) {
			return errors.New("incomplete shurjoPay merchant credentials or prefix")
		}
	case "portpos":
		if !validateProviderSecret(set.PortPosAppKey, 256) ||
			!validateProviderSecret(set.PortPosSecretKey, 256) {
			return errors.New("incomplete PortPos app key or secret key")
		}
	case "aamarpay":
		if !validateProviderSecret(set.AamarStoreID, 128) ||
			!validateProviderSecret(set.AamarSignatureKey, 256) {
			return errors.New("incomplete aamarPay store ID or signature key")
		}
	case "rocketbillpay":
		if !validateProviderSecret(set.RocketBillerID, 96) ||
			!validateProviderSecret(set.RocketAPIUserID, 128) ||
			!validateProviderSecret(set.RocketAPIPassword, 256) ||
			!validateProviderSecret(set.RocketAuthUsername, 128) ||
			!validateProviderSecret(set.RocketAuthPassword, 256) {
			return errors.New("incomplete DBBL Rocket Bill Pay merchant credentials")
		}
		if _, err := parseRocketBillPayContract(set.RocketContractJSON); err != nil {
			return errors.New("a valid bank-issued Rocket Bill Pay contract mapping is required")
		}
	default:
		return errors.New("unsupported payment provider")
	}
	return nil
}

func providerCredentialSetConfigured(provider string, set ProviderCredentialSet) bool {
	return providerCredentialSetHasAny(provider, set) && validateProviderCredentialSet(provider, set) == nil
}

func providerCredentialSetForMode(record *ProviderCredentialRecord, mode string) *ProviderCredentialSet {
	if mode == "sandbox" {
		return &record.SandboxCredentials
	}
	return &record.LiveCredentials
}

func providerCredentialFingerprint(fingerprintKey []byte, provider, mode string, set ProviderCredentialSet) (string, error) {
	var canonical any
	switch provider {
	case "sslcommerz":
		if (set.SSLCommerzCheckoutMode != "" && set.SSLCommerzCheckoutMode != "hosted") ||
			set.SSLCommerzInvoiceRefer != "" || set.SSLCommerzBanglaQREnabled {
			canonical = struct {
				Provider string `json:"provider"`
				Mode string `json:"mode"`
				StoreID string `json:"store_id"`
				Password string `json:"password"`
				MultiCardName string `json:"multi_card_name,omitempty"`
				CheckoutMode string `json:"checkout_mode"`
				InvoiceRefer string `json:"invoice_refer,omitempty"`
				BanglaQREnabled bool `json:"bangla_qr_enabled"`
			}{provider, mode, set.SSLCommerzStoreID, set.SSLCommerzPassword, set.SSLCommerzMultiCardName,
				func() string { if set.SSLCommerzCheckoutMode == "" { return "hosted" }; return set.SSLCommerzCheckoutMode }(),
				set.SSLCommerzInvoiceRefer, set.SSLCommerzBanglaQREnabled}
		} else {
			canonical = struct {
				Provider string `json:"provider"`
				Mode string `json:"mode"`
				StoreID string `json:"store_id"`
				Password string `json:"password"`
				MultiCardName string `json:"multi_card_name,omitempty"`
			}{provider, mode, set.SSLCommerzStoreID, set.SSLCommerzPassword, set.SSLCommerzMultiCardName}
		}
	case "bkash":
		canonical = struct {
			Provider  string `json:"provider"`
			Mode      string `json:"mode"`
			Username  string `json:"username"`
			Password  string `json:"password"`
			AppKey    string `json:"app_key"`
			AppSecret string `json:"app_secret"`
		}{provider, mode, set.BKashUsername, set.BKashPassword, set.BKashAppKey, set.BKashAppSecret}
	case "paystation":
		canonical = struct {
			Provider string `json:"provider"`
			Mode string `json:"mode"`
			MerchantID string `json:"merchant_id"`
			Password string `json:"password"`
		}{provider, mode, set.PayStationMerchantID, set.PayStationPassword}
	case "shurjopay":
		canonical = struct {
			Provider string `json:"provider"`
			Mode string `json:"mode"`
			Username string `json:"username"`
			Password string `json:"password"`
			Prefix string `json:"prefix"`
		}{provider, mode, set.ShurjoPayUsername, set.ShurjoPayPassword, set.ShurjoPayPrefix}
	case "portpos":
		canonical = struct {
			Provider string `json:"provider"`
			Mode string `json:"mode"`
			AppKey string `json:"app_key"`
			SecretKey string `json:"secret_key"`
		}{provider, mode, set.PortPosAppKey, set.PortPosSecretKey}
	case "aamarpay":
		canonical = struct {
			Provider string `json:"provider"`
			Mode string `json:"mode"`
			StoreID string `json:"store_id"`
			SignatureKey string `json:"signature_key"`
		}{provider, mode, set.AamarStoreID, set.AamarSignatureKey}
	case "rocketbillpay":
		canonical = struct {
			Provider string `json:"provider"`
			Mode string `json:"mode"`
			BillerID string `json:"biller_id"`
			APIUserID string `json:"api_user_id"`
			APIPassword string `json:"api_password"`
			AuthUsername string `json:"auth_username"`
			AuthPassword string `json:"auth_password"`
			ContractJSON string `json:"contract_json"`
		}{provider, mode, set.RocketBillerID, set.RocketAPIUserID, set.RocketAPIPassword,
			set.RocketAuthUsername, set.RocketAuthPassword, set.RocketContractJSON}
	default:
		return "", errors.New("unsupported payment provider")
	}
	encoded, err := json.Marshal(canonical)
	if err != nil {
		return "", errors.New("could not fingerprint provider credentials")
	}
	defer zeroBytes(encoded)
	mac := hmac.New(sha256.New, fingerprintKey)
	_, _ = mac.Write(encoded)
	sum := mac.Sum(nil)
	defer zeroBytes(sum)
	return hex.EncodeToString(sum), nil
}

func rememberCredentialVersion(fingerprintKey []byte, provider, mode string, record *ProviderCredentialRecord) (string, error) {
	if record == nil || (mode != "sandbox" && mode != "live") {
		return "", errors.New("invalid provider credential version")
	}
	set := providerCredentialSetForMode(record, mode)
	if err := validateProviderCredentialSet(provider, *set); err != nil {
		return "", errors.New("provider credential version is incomplete")
	}
	fingerprint, err := providerCredentialFingerprint(fingerprintKey, provider, mode, *set)
	if err != nil {
		return "", err
	}
	if record.CredentialVersions == nil {
		record.CredentialVersions = make(map[string]ProviderCredentialVersion)
	}
	if existing, ok := record.CredentialVersions[fingerprint]; ok {
		if existing.Mode != mode || existing.Credential != *set {
			return "", errors.New("provider credential version fingerprint collision")
		}
		return fingerprint, nil
	}
	if len(record.CredentialVersions) >= 32 {
		return "", errors.New("provider has reached its encrypted credential-version history limit; archive old orders before rotating credentials again")
	}
	record.CredentialVersions[fingerprint] = ProviderCredentialVersion{Mode: mode, Credential: *set, CreatedAt: time.Now().UTC()}
	return fingerprint, nil
}

func (s *ProviderConfigStore) ActiveCredentialID(provider string) (string, string, error) {
	if s == nil {
		return "", "", errors.New("provider configuration is unavailable")
	}
	s.mu.RLock()
	record, ok := s.records[provider]
	s.mu.RUnlock()
	if !ok || validateProviderRecord(s.fingerprintKey[:], provider, record) != nil {
		return "", "", errors.New("provider is not fully configured")
	}
	set := providerCredentialSetForMode(&record, record.Mode)
	fingerprint, err := providerCredentialFingerprint(s.fingerprintKey[:], provider, record.Mode, *set)
	if err != nil {
		return "", "", err
	}
	version, ok := record.CredentialVersions[fingerprint]
	if !ok || version.Mode != record.Mode || version.Credential != *set {
		return "", "", errors.New("active provider credential version is not available")
	}
	return record.Mode, fingerprint, nil
}

func (s *ProviderConfigStore) EnabledCredentialID(provider string) (string, string, error) {
	if s == nil || !validGatewayProvider(provider) {
		return "", "", errors.New("provider configuration is unavailable")
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.RLock()
	record, ok := s.records[provider]
	s.mu.RUnlock()
	if !ok || !record.Enabled || validateProviderRecord(s.fingerprintKey[:], provider, record) != nil {
		return "", "", errors.New("provider is not enabled with a valid credential set")
	}
	set := providerCredentialSetForMode(&record, record.Mode)
	fingerprint, err := providerCredentialFingerprint(s.fingerprintKey[:], provider, record.Mode, *set)
	if err != nil {
		return "", "", err
	}
	version, ok := record.CredentialVersions[fingerprint]
	if !ok || version.Mode != record.Mode || version.Credential != *set {
		return "", "", errors.New("active provider credential version is not available")
	}
	return record.Mode, fingerprint, nil
}

func (s *ProviderConfigStore) GatewayForOrder(provider, mode, credentialID string) (PaymentGateway, error) {
	if s == nil || !validGatewayProvider(provider) || (mode != "sandbox" && mode != "live") || len(credentialID) != 64 {
		return nil, errors.New("order provider credential reference is invalid")
	}
	s.mu.RLock()
	record, ok := s.records[provider]
	if !ok {
		s.mu.RUnlock()
		return nil, errors.New("provider configuration is unavailable")
	}
	version, ok := record.CredentialVersions[credentialID]
	s.mu.RUnlock()
	if !ok || version.Mode != mode || version.CreatedAt.IsZero() ||
		validateProviderCredentialSet(provider, version.Credential) != nil {
		return nil, errors.New("the original provider credential version is unavailable")
	}
	fingerprint, err := providerCredentialFingerprint(s.fingerprintKey[:], provider, mode, version.Credential)
	if err != nil || fingerprint != credentialID {
		return nil, errors.New("the original provider credential version failed integrity verification")
	}
	return newProviderFromCredentialSet(provider, mode, version.Credential)
}

func validSandboxProofOrderID(value string) bool {
	if len(value) != 32 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func providerConfigureRequestCredentialSet(request ProviderConfigureRequest) ProviderCredentialSet {
	return ProviderCredentialSet{
		SSLCommerzStoreID: request.SSLCommerzStoreID,
		SSLCommerzPassword: request.SSLCommerzPassword,
		SSLCommerzMultiCardName: request.SSLCommerzMultiCardName,
		SSLCommerzCheckoutMode: request.SSLCommerzCheckoutMode,
		SSLCommerzInvoiceRefer: strings.TrimSpace(request.SSLCommerzInvoiceRefer),
		SSLCommerzBanglaQREnabled: request.SSLCommerzBanglaQREnabled,
		BKashUsername: request.BKashUsername,
		BKashPassword: request.BKashPassword,
		BKashAppKey: request.BKashAppKey,
		BKashAppSecret: request.BKashAppSecret,
		PayStationMerchantID: request.PayStationMerchantID,
		PayStationPassword: request.PayStationPassword,
		ShurjoPayUsername: request.ShurjoPayUsername,
		ShurjoPayPassword: request.ShurjoPayPassword,
		ShurjoPayPrefix: request.ShurjoPayPrefix,
		PortPosAppKey: request.PortPosAppKey,
		PortPosSecretKey: request.PortPosSecretKey,
		AamarStoreID: request.AamarStoreID,
		AamarSignatureKey: request.AamarSignatureKey,
		RocketBillerID: request.RocketBillerID,
		RocketAPIUserID: request.RocketAPIUserID,
		RocketAPIPassword: request.RocketAPIPassword,
		RocketAuthUsername: request.RocketAuthUsername,
		RocketAuthPassword: request.RocketAuthPassword,
		RocketContractJSON: request.RocketContractJSON,
	}
}

func (s *ProviderConfigStore) SandboxCredentialFingerprint(provider string, request ProviderConfigureRequest) (string, error) {
	if s == nil || !validGatewayProvider(provider) {
		return "", errors.New("unsupported payment provider")
	}
	if providerCredentialSetHasForeignCredentials(provider, providerConfigureRequestCredentialSet(request)) {
		return "", errors.New("request contains credentials for a different provider")
	}
	s.mu.RLock()
	record := s.records[provider]
	s.mu.RUnlock()
	set := record.SandboxCredentials
	switch provider {
	case "sslcommerz":
		if request.PayStationMerchantID != "" || request.PayStationPassword != "" ||
			request.BKashUsername != "" || request.BKashPassword != "" || request.BKashAppKey != "" || request.BKashAppSecret != "" {
			return "", errors.New("request contains credentials for a different provider")
		}
		if request.SSLCommerzStoreID != "" {
			set.SSLCommerzStoreID = strings.TrimSpace(request.SSLCommerzStoreID)
		}
		if request.SSLCommerzPassword != "" {
			set.SSLCommerzPassword = request.SSLCommerzPassword
		}
		if request.SSLCommerzMultiCardName != "" {
			if request.SSLCommerzMultiCardName == "default" {
				set.SSLCommerzMultiCardName = ""
			} else {
				set.SSLCommerzMultiCardName = request.SSLCommerzMultiCardName
			}
		}
		if request.SSLCommerzInvoiceRefer != "" {
			set.SSLCommerzInvoiceRefer = strings.TrimSpace(request.SSLCommerzInvoiceRefer)
		}
		if request.SSLCommerzCheckoutMode != "" {
			checkoutMode := strings.ToLower(strings.TrimSpace(request.SSLCommerzCheckoutMode))
			// Preserve the pre-invoice credential fingerprint for existing hosted
			// accounts that have no Invoice API settings configured.
			if checkoutMode == "hosted" && set.SSLCommerzInvoiceRefer == "" && !request.SSLCommerzBanglaQREnabled {
				checkoutMode = ""
			}
			set.SSLCommerzCheckoutMode = checkoutMode
		}
		set.SSLCommerzBanglaQREnabled = request.SSLCommerzBanglaQREnabled
	case "bkash":
		if request.PayStationMerchantID != "" || request.PayStationPassword != "" ||
			request.SSLCommerzStoreID != "" || request.SSLCommerzPassword != "" || request.SSLCommerzMultiCardName != "" {
			return "", errors.New("request contains credentials for a different provider")
		}
		if request.BKashUsername != "" {
			set.BKashUsername = strings.TrimSpace(request.BKashUsername)
		}
		if request.BKashPassword != "" {
			set.BKashPassword = request.BKashPassword
		}
		if request.BKashAppKey != "" {
			set.BKashAppKey = request.BKashAppKey
		}
		if request.BKashAppSecret != "" {
			set.BKashAppSecret = request.BKashAppSecret
		}
	case "paystation":
		if request.SSLCommerzStoreID != "" || request.SSLCommerzPassword != "" || request.SSLCommerzMultiCardName != "" ||
			request.BKashUsername != "" || request.BKashPassword != "" || request.BKashAppKey != "" || request.BKashAppSecret != "" ||
			request.ShurjoPayUsername != "" || request.ShurjoPayPassword != "" || request.ShurjoPayPrefix != "" {
			return "", errors.New("request contains credentials for a different provider")
		}
		if request.PayStationMerchantID != "" { set.PayStationMerchantID = strings.TrimSpace(request.PayStationMerchantID) }
		if request.PayStationPassword != "" { set.PayStationPassword = request.PayStationPassword }
	case "shurjopay":
		if request.ShurjoPayUsername != "" { set.ShurjoPayUsername = strings.TrimSpace(request.ShurjoPayUsername) }
		if request.ShurjoPayPassword != "" { set.ShurjoPayPassword = request.ShurjoPayPassword }
		if request.ShurjoPayPrefix != "" { set.ShurjoPayPrefix = strings.TrimSpace(request.ShurjoPayPrefix) }
	case "portpos":
		if request.PortPosAppKey != "" { set.PortPosAppKey = strings.TrimSpace(request.PortPosAppKey) }
		if request.PortPosSecretKey != "" { set.PortPosSecretKey = request.PortPosSecretKey }
	case "aamarpay":
		if request.AamarStoreID != "" { set.AamarStoreID = strings.TrimSpace(request.AamarStoreID) }
		if request.AamarSignatureKey != "" { set.AamarSignatureKey = request.AamarSignatureKey }
	case "rocketbillpay":
		if request.RocketBillerID != "" { set.RocketBillerID = strings.TrimSpace(request.RocketBillerID) }
		if request.RocketAPIUserID != "" { set.RocketAPIUserID = strings.TrimSpace(request.RocketAPIUserID) }
		if request.RocketAPIPassword != "" { set.RocketAPIPassword = request.RocketAPIPassword }
		if request.RocketAuthUsername != "" { set.RocketAuthUsername = strings.TrimSpace(request.RocketAuthUsername) }
		if request.RocketAuthPassword != "" { set.RocketAuthPassword = request.RocketAuthPassword }
		if request.RocketContractJSON != "" { set.RocketContractJSON = request.RocketContractJSON }
	}
	if err := validateProviderCredentialSet(provider, set); err != nil {
		return "", errors.New("complete the sandbox merchant credentials before recording acceptance")
	}
	return providerCredentialFingerprint(s.fingerprintKey[:], provider, "sandbox", set)
}

func (s *ProviderConfigStore) SandboxAcceptanceProof(provider string) (string, string, bool) {
	if s == nil || !validGatewayProvider(provider) {
		return "", "", false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.records[provider]
	if !ok || validateSandboxAcceptanceBinding(s.fingerprintKey[:], provider, record) != nil {
		return "", "", false
	}
	return record.SandboxCredentialDigest, record.SandboxProofOrderID, true
}

func validateSandboxAcceptanceBinding(fingerprintKey []byte, provider string, record ProviderCredentialRecord) error {
	if !record.SandboxTestAccepted {
		if record.SandboxCredentialDigest != "" || record.SandboxProofOrderID != "" {
			return errors.New("unaccepted sandbox configuration contains acceptance evidence")
		}
		return nil
	}
	if !validSandboxProofOrderID(record.SandboxProofOrderID) {
		return errors.New("sandbox acceptance is missing a verified sandbox order")
	}
	if !record.SandboxLastTestOK || !providerCredentialSetConfigured(provider, record.SandboxCredentials) {
		return errors.New("sandbox credential check is missing")
	}
	fingerprint, err := providerCredentialFingerprint(fingerprintKey, provider, "sandbox", record.SandboxCredentials)
	if err != nil || record.SandboxCredentialDigest == "" || record.SandboxCredentialDigest != fingerprint {
		return errors.New("sandbox acceptance does not match the stored sandbox credentials")
	}
	version, ok := record.CredentialVersions[fingerprint]
	if !ok || version.Mode != "sandbox" || version.Credential != record.SandboxCredentials {
		return errors.New("sandbox credential version is not present in encrypted history")
	}
	return nil
}

func validateProviderRecord(fingerprintKey []byte, provider string, record ProviderCredentialRecord) error {
	if record.Mode != "sandbox" && record.Mode != "live" {
		return errors.New("invalid provider mode")
	}
	if providerCredentialSetHasAny(provider, record.SandboxCredentials) &&
		!providerCredentialSetConfigured(provider, record.SandboxCredentials) {
		return errors.New("stored sandbox credentials are incomplete or invalid")
	}
	if providerCredentialSetHasAny(provider, record.LiveCredentials) &&
		!providerCredentialSetConfigured(provider, record.LiveCredentials) {
		return errors.New("stored live credentials are incomplete or invalid")
	}
	active := providerCredentialSetForMode(&record, record.Mode)
	if !providerCredentialSetConfigured(provider, *active) {
		return errors.New("active provider credential set is incomplete")
	}
	if record.Mode == "sandbox" && !record.SandboxLastTestOK {
		return errors.New("active sandbox credentials have not passed the provider check")
	}
	if record.Mode == "live" && !record.LiveLastTestOK {
		return errors.New("active live credentials have not passed the provider check")
	}
	activeFingerprint, err := providerCredentialFingerprint(fingerprintKey, provider, record.Mode, *active)
	if err != nil {
		return errors.New("active credential fingerprint is invalid")
	}
	activeVersion, ok := record.CredentialVersions[activeFingerprint]
	if !ok || activeVersion.Mode != record.Mode || activeVersion.Credential != *active {
		return errors.New("active credential version is not present in encrypted history")
	}
	for fingerprint, version := range record.CredentialVersions {
		if len(fingerprint) != 64 || (version.Mode != "sandbox" && version.Mode != "live") ||
			version.CreatedAt.IsZero() || validateProviderCredentialSet(provider, version.Credential) != nil {
			return errors.New("encrypted credential history contains an invalid entry")
		}
		expected, err := providerCredentialFingerprint(fingerprintKey, provider, version.Mode, version.Credential)
		if err != nil || expected != fingerprint {
			return errors.New("encrypted credential history fingerprint mismatch")
		}
	}
	if len(record.CredentialVersions) > 32 {
		return errors.New("encrypted credential history exceeds its configured limit")
	}
	if err := validateSandboxAcceptanceBinding(fingerprintKey, provider, record); err != nil {
		return err
	}
	if record.Enabled && record.Mode == "live" && !record.SandboxTestAccepted {
		return errors.New("live provider is enabled without accepted sandbox testing")
	}
	return nil
}

func providerRecordConfigured(provider string, record ProviderCredentialRecord) bool {
	return providerCredentialSetConfigured(provider, *providerCredentialSetForMode(&record, record.Mode))
}

func sslCommerzCheckoutMode(set ProviderCredentialSet) string {
	if set.SSLCommerzCheckoutMode == "" {
		return "hosted"
	}
	return set.SSLCommerzCheckoutMode
}

func providerStatus(fingerprintKey []byte, provider string, record ProviderCredentialRecord) ProviderConfigStatus {
	active := providerCredentialSetForMode(&record, record.Mode)
	activeTestOK, activeTestAt := record.LiveLastTestOK, record.LiveLastTestAt
	if record.Mode == "sandbox" {
		activeTestOK, activeTestAt = record.SandboxLastTestOK, record.SandboxLastTestAt
	}
	return ProviderConfigStatus{
		Provider: provider, Mode: record.Mode,
		Configured: providerCredentialSetConfigured(provider, *active),
		Enabled: record.Enabled && activeTestOK, LastTestOK: activeTestOK, LastTestAt: activeTestAt,
		SandboxConfigured: providerCredentialSetConfigured(provider, record.SandboxCredentials),
		SandboxLastTestOK: record.SandboxLastTestOK, SandboxLastTestAt: record.SandboxLastTestAt,
		SandboxTestAccepted: record.SandboxTestAccepted && validateSandboxAcceptanceBinding(fingerprintKey, provider, record) == nil,
		LiveConfigured: providerCredentialSetConfigured(provider, record.LiveCredentials),
		LiveLastTestOK: record.LiveLastTestOK, LiveLastTestAt: record.LiveLastTestAt,
		SSLCommerzMultiCardName: func() string {
			if provider == "sslcommerz" {
				return active.SSLCommerzMultiCardName
			}
			return ""
		}(),
		SSLCommerzCheckoutMode: func() string {
			if provider == "sslcommerz" {
				if active.SSLCommerzCheckoutMode == "" { return "hosted" }
				return active.SSLCommerzCheckoutMode
			}
			return ""
		}(),
		SSLCommerzInvoiceReferConfigured: provider == "sslcommerz" && active.SSLCommerzInvoiceRefer != "",
		SSLCommerzBanglaQREnabled: provider == "sslcommerz" && active.SSLCommerzBanglaQREnabled,
		SSLCommerzSandboxMultiCardName: func() string {
			if provider == "sslcommerz" { return record.SandboxCredentials.SSLCommerzMultiCardName }
			return ""
		}(),
		SSLCommerzSandboxCheckoutMode: func() string {
			if provider == "sslcommerz" { return sslCommerzCheckoutMode(record.SandboxCredentials) }
			return ""
		}(),
		SSLCommerzSandboxInvoiceReferConfigured: provider == "sslcommerz" && record.SandboxCredentials.SSLCommerzInvoiceRefer != "",
		SSLCommerzSandboxBanglaQREnabled: provider == "sslcommerz" && record.SandboxCredentials.SSLCommerzBanglaQREnabled,
		SSLCommerzLiveMultiCardName: func() string {
			if provider == "sslcommerz" { return record.LiveCredentials.SSLCommerzMultiCardName }
			return ""
		}(),
		SSLCommerzLiveCheckoutMode: func() string {
			if provider == "sslcommerz" { return sslCommerzCheckoutMode(record.LiveCredentials) }
			return ""
		}(),
		SSLCommerzLiveInvoiceReferConfigured: provider == "sslcommerz" && record.LiveCredentials.SSLCommerzInvoiceRefer != "",
		SSLCommerzLiveBanglaQREnabled: provider == "sslcommerz" && record.LiveCredentials.SSLCommerzBanglaQREnabled,
		RocketBillerID: func() string {
			if provider == "rocketbillpay" { return active.RocketBillerID }
			return ""
		}(),
	}
}

func (s *ProviderConfigStore) Statuses() []ProviderConfigStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	statuses := make([]ProviderConfigStatus, 0, 7)
	for _, provider := range []string{"sslcommerz", "bkash", "paystation", "shurjopay", "portpos", "aamarpay", "rocketbillpay"} {
		if record, ok := s.records[provider]; ok {
			statuses = append(statuses, providerStatus(s.fingerprintKey[:], provider, record))
		} else {
			statuses = append(statuses, ProviderConfigStatus{Provider: provider})
		}
	}
	return statuses
}

func (s *ProviderConfigStore) Records() map[string]ProviderCredentialRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]ProviderCredentialRecord, len(s.records))
	for provider, record := range s.records {
		out[provider] = record
	}
	return out
}

func newProviderFromCredentialSet(provider, mode string, set ProviderCredentialSet) (PaymentGateway, error) {
	if err := validateProviderCredentialSet(provider, set); err != nil {
		return nil, err
	}
	switch provider {
	case "sslcommerz":
		gateway, err := NewSSLCommerz(mode, set.SSLCommerzStoreID, set.SSLCommerzPassword)
		if err != nil {
			return nil, err
		}
		gateway.multiCardName = set.SSLCommerzMultiCardName
		gateway.checkoutMode = set.SSLCommerzCheckoutMode
		if gateway.checkoutMode == "" { gateway.checkoutMode = "hosted" }
		gateway.invoiceRefer = set.SSLCommerzInvoiceRefer
		gateway.banglaQREnabled = set.SSLCommerzBanglaQREnabled
		return gateway, nil
	case "bkash":
		return NewBKash(mode, set.BKashUsername, set.BKashPassword, set.BKashAppKey, set.BKashAppSecret)
	case "paystation":
		return NewPayStation(mode, set.PayStationMerchantID, set.PayStationPassword)
	case "shurjopay":
		return NewShurjoPay(mode, set.ShurjoPayUsername, set.ShurjoPayPassword, set.ShurjoPayPrefix)
	case "portpos":
		return NewPortPos(mode, set.PortPosAppKey, set.PortPosSecretKey)
	case "aamarpay":
		return NewAamarPay(mode, set.AamarStoreID, set.AamarSignatureKey)
	case "rocketbillpay":
		return NewRocketBillPay(mode, set)
	default:
		return nil, errors.New("unsupported payment provider")
	}
}

func newProviderFromRecord(fingerprintKey []byte, provider string, record ProviderCredentialRecord) (PaymentGateway, error) {
	if err := validateProviderRecord(fingerprintKey, provider, record); err != nil {
		return nil, err
	}
	set := providerCredentialSetForMode(&record, record.Mode)
	return newProviderFromCredentialSet(provider, record.Mode, *set)
}

func validateProviderActivationTransition(fingerprintKey []byte, exists bool, old, next ProviderCredentialRecord, enable bool, provider string) error {
	if !enable || next.Mode != "live" {
		return nil
	}
	if !exists || !old.SandboxTestAccepted || validateSandboxAcceptanceBinding(fingerprintKey, provider, old) != nil {
		return errors.New("configure and test sandbox credentials, complete the sandbox acceptance checks, then enable live payments")
	}
	if provider == "sslcommerz" &&
		next.LiveCredentials.SSLCommerzMultiCardName != old.SandboxCredentials.SSLCommerzMultiCardName {
		return errors.New("live SSLCOMMERZ channel filter must match the provider-verified sandbox channel filter")
	}
	return nil
}

func (s *ProviderConfigStore) Configure(ctx context.Context, provider string, request ProviderConfigureRequest) (ProviderConfigStatus, PaymentGateway, error) {
	if s == nil || !validGatewayProvider(provider) {
		return ProviderConfigStatus{}, nil, errors.New("unsupported payment provider")
	}
	if providerCredentialSetHasForeignCredentials(provider, providerConfigureRequestCredentialSet(request)) {
		return ProviderConfigStatus{}, nil, errors.New("request contains credentials for a different provider")
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()

	s.mu.RLock()
	record, exists := s.records[provider]
	s.mu.RUnlock()
	old := record
	if record.CredentialVersions != nil {
		versions := make(map[string]ProviderCredentialVersion, len(record.CredentialVersions))
		for fingerprint, version := range record.CredentialVersions {
			versions[fingerprint] = version
		}
		record.CredentialVersions = versions
	}
	mode := strings.ToLower(strings.TrimSpace(request.Mode))
	if mode == "" && exists {
		mode = record.Mode
	}
	if mode != "sandbox" && mode != "live" {
		return ProviderConfigStatus{}, nil, errors.New("select sandbox or live mode")
	}
	record.Mode = mode
	set := providerCredentialSetForMode(&record, mode)
	oldSet := *providerCredentialSetForMode(&old, mode)
	switch provider {
	case "sslcommerz":
		if request.PayStationMerchantID != "" || request.PayStationPassword != "" ||
			request.BKashUsername != "" || request.BKashPassword != "" || request.BKashAppKey != "" || request.BKashAppSecret != "" {
			return ProviderConfigStatus{}, nil, errors.New("request contains credentials for a different provider")
		}
		if request.SSLCommerzStoreID != "" {
			set.SSLCommerzStoreID = strings.TrimSpace(request.SSLCommerzStoreID)
		}
		if request.SSLCommerzPassword != "" {
			set.SSLCommerzPassword = request.SSLCommerzPassword
		}
		if request.SSLCommerzMultiCardName != "" {
			if request.SSLCommerzMultiCardName == "default" {
				set.SSLCommerzMultiCardName = ""
			} else {
				set.SSLCommerzMultiCardName = request.SSLCommerzMultiCardName
			}
		}
		if request.SSLCommerzInvoiceRefer != "" {
			set.SSLCommerzInvoiceRefer = strings.TrimSpace(request.SSLCommerzInvoiceRefer)
		}
		if request.SSLCommerzCheckoutMode != "" {
			checkoutMode := strings.ToLower(strings.TrimSpace(request.SSLCommerzCheckoutMode))
			// Preserve the pre-invoice credential fingerprint for existing hosted
			// accounts that have no Invoice API settings configured.
			if checkoutMode == "hosted" && set.SSLCommerzInvoiceRefer == "" && !request.SSLCommerzBanglaQREnabled {
				checkoutMode = ""
			}
			set.SSLCommerzCheckoutMode = checkoutMode
		}
		set.SSLCommerzBanglaQREnabled = request.SSLCommerzBanglaQREnabled
	case "bkash":
		if request.PayStationMerchantID != "" || request.PayStationPassword != "" ||
			request.SSLCommerzStoreID != "" || request.SSLCommerzPassword != "" || request.SSLCommerzMultiCardName != "" {
			return ProviderConfigStatus{}, nil, errors.New("request contains credentials for a different provider")
		}
		if request.BKashUsername != "" {
			set.BKashUsername = strings.TrimSpace(request.BKashUsername)
		}
		if request.BKashPassword != "" {
			set.BKashPassword = request.BKashPassword
		}
		if request.BKashAppKey != "" {
			set.BKashAppKey = request.BKashAppKey
		}
		if request.BKashAppSecret != "" {
			set.BKashAppSecret = request.BKashAppSecret
		}
	case "paystation":
		if request.SSLCommerzStoreID != "" || request.SSLCommerzPassword != "" || request.SSLCommerzMultiCardName != "" ||
			request.BKashUsername != "" || request.BKashPassword != "" || request.BKashAppKey != "" || request.BKashAppSecret != "" ||
			request.ShurjoPayUsername != "" || request.ShurjoPayPassword != "" || request.ShurjoPayPrefix != "" {
			return ProviderConfigStatus{}, nil, errors.New("request contains credentials for a different provider")
		}
		if request.PayStationMerchantID != "" { set.PayStationMerchantID = strings.TrimSpace(request.PayStationMerchantID) }
		if request.PayStationPassword != "" { set.PayStationPassword = request.PayStationPassword }
	case "shurjopay":
		if request.ShurjoPayUsername != "" { set.ShurjoPayUsername = strings.TrimSpace(request.ShurjoPayUsername) }
		if request.ShurjoPayPassword != "" { set.ShurjoPayPassword = request.ShurjoPayPassword }
		if request.ShurjoPayPrefix != "" { set.ShurjoPayPrefix = strings.TrimSpace(request.ShurjoPayPrefix) }
	case "portpos":
		if request.PortPosAppKey != "" { set.PortPosAppKey = strings.TrimSpace(request.PortPosAppKey) }
		if request.PortPosSecretKey != "" { set.PortPosSecretKey = request.PortPosSecretKey }
	case "aamarpay":
		if request.AamarStoreID != "" { set.AamarStoreID = strings.TrimSpace(request.AamarStoreID) }
		if request.AamarSignatureKey != "" { set.AamarSignatureKey = request.AamarSignatureKey }
	case "rocketbillpay":
		if request.RocketBillerID != "" { set.RocketBillerID = strings.TrimSpace(request.RocketBillerID) }
		if request.RocketAPIUserID != "" { set.RocketAPIUserID = strings.TrimSpace(request.RocketAPIUserID) }
		if request.RocketAPIPassword != "" { set.RocketAPIPassword = request.RocketAPIPassword }
		if request.RocketAuthUsername != "" { set.RocketAuthUsername = strings.TrimSpace(request.RocketAuthUsername) }
		if request.RocketAuthPassword != "" { set.RocketAuthPassword = request.RocketAuthPassword }
		if request.RocketContractJSON != "" { set.RocketContractJSON = request.RocketContractJSON }
	}
	if err := validateProviderCredentialSet(provider, *set); err != nil {
		return ProviderConfigStatus{}, nil, errors.New("complete all required merchant credential fields for the selected environment")
	}
	credentialSetChanged := *set != oldSet
	if mode == "sandbox" {
		if credentialSetChanged {
			record.SandboxLastTestOK = false
			record.SandboxTestAccepted = false
			record.SandboxCredentialDigest = ""
		}
		gateway, err := newProviderFromCredentialSet(provider, mode, *set)
		if err != nil {
			return ProviderConfigStatus{}, nil, errors.New("sandbox provider configuration is invalid")
		}
		shouldTest := credentialSetChanged || !record.SandboxLastTestOK || request.Enabled
		if shouldTest {
			tester, ok := gateway.(interface{ TestCredentials(context.Context) error })
			if !ok {
				return ProviderConfigStatus{}, nil, errors.New("provider does not support credential verification")
			}
			if err := tester.TestCredentials(ctx); err != nil {
				return ProviderConfigStatus{}, nil, errors.New("sandbox credential or connectivity check failed; existing configuration was not changed")
			}
			record.SandboxLastTestAt = time.Now().UTC()
			record.SandboxLastTestOK = true
		}
		record.SandboxTestAccepted = request.SandboxTestAccepted && !credentialSetChanged
		record.SandboxCredentialDigest = ""
		record.SandboxProofOrderID = ""
		if record.SandboxTestAccepted {
			if !validSandboxProofOrderID(request.SandboxProofOrderID) {
				return ProviderConfigStatus{}, nil, errors.New("sandbox acceptance requires a broker-verified sandbox payment order")
			}
			record.SandboxProofOrderID = request.SandboxProofOrderID
			if !record.SandboxLastTestOK {
				return ProviderConfigStatus{}, nil, errors.New("sandbox credentials must pass the provider check before acceptance")
			}
			fingerprint, err := rememberCredentialVersion(s.fingerprintKey[:], provider, "sandbox", &record)
			if err != nil {
				return ProviderConfigStatus{}, nil, errors.New("sandbox credential acceptance could not be bound to credentials")
			}
			record.SandboxCredentialDigest = fingerprint
		}
		if record.SandboxLastTestOK {
			if _, err := rememberCredentialVersion(s.fingerprintKey[:], provider, "sandbox", &record); err != nil {
				return ProviderConfigStatus{}, nil, errors.New("sandbox credential version could not be retained for existing orders")
			}
		}
		record.Enabled = request.Enabled
		if err := validateSandboxAcceptanceBinding(s.fingerprintKey[:], provider, record); err != nil {
			return ProviderConfigStatus{}, nil, errors.New("sandbox acceptance does not match the current sandbox credentials")
		}
		return s.saveProviderRecord(provider, record, gateway)
	}

	// Live credentials are independent from sandbox credentials. Live activation
	// is blocked until the separately tested sandbox set has been accepted.
	if request.Enabled {
		if err := validateProviderActivationTransition(s.fingerprintKey[:], exists, old, record, true, provider); err != nil {
			return ProviderConfigStatus{}, nil, err
		}
	}
	gateway, err := newProviderFromCredentialSet(provider, mode, *set)
	if err != nil {
		return ProviderConfigStatus{}, nil, errors.New("live provider configuration is invalid")
	}
	shouldTest := credentialSetChanged || !record.LiveLastTestOK || request.Enabled
	if shouldTest {
		tester, ok := gateway.(interface{ TestCredentials(context.Context) error })
		if !ok {
			return ProviderConfigStatus{}, nil, errors.New("provider does not support credential verification")
		}
		if err := tester.TestCredentials(ctx); err != nil {
			return ProviderConfigStatus{}, nil, errors.New("live credential or connectivity check failed; existing configuration was not changed")
		}
		record.LiveLastTestAt = time.Now().UTC()
		record.LiveLastTestOK = true
	}
	if record.LiveLastTestOK {
		if _, err := rememberCredentialVersion(s.fingerprintKey[:], provider, "live", &record); err != nil {
			return ProviderConfigStatus{}, nil, errors.New("live credential version could not be retained for existing orders")
		}
	}
	record.Enabled = request.Enabled
	return s.saveProviderRecord(provider, record, gateway)
}

func (s *ProviderConfigStore) saveProviderRecord(provider string, record ProviderCredentialRecord, gateway PaymentGateway) (ProviderConfigStatus, PaymentGateway, error) {
	if err := validateProviderRecord(s.fingerprintKey[:], provider, record); err != nil {
		return ProviderConfigStatus{}, nil, errors.New("provider configuration could not be validated")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.persistLockedWith(record, provider); err != nil {
		return ProviderConfigStatus{}, nil, errors.New("encrypted provider configuration could not be saved")
	}
	s.records[provider] = record
	return providerStatus(s.fingerprintKey[:], provider, record), gateway, nil
}

func (s *ProviderConfigStore) persistLockedWith(record ProviderCredentialRecord, provider string) error {
	next := make(map[string]ProviderCredentialRecord, len(s.records)+1)
	for name, existing := range s.records {
		next[name] = existing
	}
	next[provider] = record
	plain, err := json.Marshal(providerConfigDisk{Version: providerConfigVersion, Providers: next})
	if err != nil {
		return err
	}
	defer zeroBytes(plain)
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	ciphertext := s.aead.Seal(nil, nonce, plain, []byte(providerConfigAAD))
	defer zeroBytes(ciphertext)
	envelope, err := json.Marshal(encryptedProviderConfig{
		Version: 2, Nonce: base64.RawStdEncoding.EncodeToString(nonce),
		Ciphertext: base64.RawStdEncoding.EncodeToString(ciphertext),
	})
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := validatePrivateProviderConfigDirectory(dir, true); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".provider-config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(envelope); err != nil {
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
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
