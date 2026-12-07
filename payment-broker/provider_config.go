package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/sha256"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const providerConfigAAD = "openlink-payment-provider-config-v1"

// zeroBytes clears transient secret-bearing buffers on a best-effort basis.
func zeroBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

type ProviderConfigureRequest struct {
	Mode                 string `json:"mode"`
	Enabled              bool   `json:"enabled"`
	SandboxTestAccepted  bool   `json:"sandbox_test_accepted"`
	SSLCommerzStoreID    string `json:"sslcommerz_store_id,omitempty"`
	SSLCommerzPassword   string `json:"sslcommerz_store_password,omitempty"`
	BKashUsername        string `json:"bkash_username,omitempty"`
	BKashPassword        string `json:"bkash_password,omitempty"`
	BKashAppKey          string `json:"bkash_app_key,omitempty"`
	BKashAppSecret       string `json:"bkash_app_secret,omitempty"`
}

// ProviderCredentialRecord is persisted only inside the AES-GCM envelope.
// Never return this type from an HTTP handler or log it.
type ProviderCredentialRecord struct {
	Mode                string    `json:"mode"`
	Enabled             bool      `json:"enabled"`
	SandboxTestAccepted    bool      `json:"sandbox_test_accepted"`
	SandboxCredentialDigest string    `json:"sandbox_credential_digest,omitempty"`
	SSLCommerzStoreID   string    `json:"sslcommerz_store_id,omitempty"`
	SSLCommerzPassword  string    `json:"sslcommerz_store_password,omitempty"`
	BKashUsername       string    `json:"bkash_username,omitempty"`
	BKashPassword       string    `json:"bkash_password,omitempty"`
	BKashAppKey         string    `json:"bkash_app_key,omitempty"`
	BKashAppSecret      string    `json:"bkash_app_secret,omitempty"`
	LastTestAt          time.Time `json:"last_test_at,omitempty"`
	LastTestOK          bool      `json:"last_test_ok"`
}

type ProviderConfigStatus struct {
	Provider            string    `json:"provider"`
	Mode                string    `json:"mode,omitempty"`
	Configured          bool      `json:"configured"`
	Enabled             bool      `json:"enabled"`
	LastTestOK          bool      `json:"last_test_ok"`
	LastTestAt          time.Time `json:"last_test_at,omitempty"`
	SandboxTestAccepted bool      `json:"sandbox_test_accepted"`
}

type providerConfigDisk struct {
	Version   int                                `json:"version"`
	Providers map[string]ProviderCredentialRecord `json:"providers"`
}

type encryptedProviderConfig struct {
	Version    int    `json:"version"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

type ProviderConfigStore struct {
	mu      sync.RWMutex
	opMu    sync.Mutex
	path    string
	aead    cipher.AEAD
	records map[string]ProviderCredentialRecord
}

func OpenProviderConfigStore(path, keyPath string) (*ProviderConfigStore, error) {
	if strings.TrimSpace(path) == "" || strings.TrimSpace(keyPath) == "" {
		return nil, errors.New("provider credential store path and encryption key file are required")
	}
	keyInfo, err := os.Lstat(keyPath)
	if err != nil {
		return nil, fmt.Errorf("read provider credential encryption key metadata: %w", err)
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
	store := &ProviderConfigStore{path: path, aead: aead, records: make(map[string]ProviderCredentialRecord)}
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
		return fmt.Errorf("read encrypted provider configuration metadata: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() <= 0 || info.Size() > 128*1024 {
		return errors.New("encrypted provider configuration must be a private regular file no larger than 128 KiB")
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return fmt.Errorf("read encrypted provider configuration: %w", err)
	}
	var envelope encryptedProviderConfig
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil || decoder.Decode(&struct{}{}) != io.EOF || envelope.Version != 1 {
		return errors.New("encrypted provider configuration envelope is invalid")
	}
	nonce, nonceErr := base64.RawStdEncoding.DecodeString(envelope.Nonce)
	ciphertext, cipherErr := base64.RawStdEncoding.DecodeString(envelope.Ciphertext)
	if nonceErr != nil || cipherErr != nil || len(nonce) != s.aead.NonceSize() || len(ciphertext) < s.aead.Overhead() {
		return errors.New("encrypted provider configuration envelope is invalid")
	}
	plain, err := s.aead.Open(nil, nonce, ciphertext, []byte(providerConfigAAD))
	if err != nil {
		return errors.New("provider configuration cannot be decrypted; check the mounted encryption key and restore the matching backup")
	}
	defer zeroBytes(plain)
	var disk providerConfigDisk
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&disk); err != nil || dec.Decode(&struct{}{}) != io.EOF || disk.Version != 1 || disk.Providers == nil {
		return errors.New("decrypted provider configuration is invalid")
	}
	for provider, record := range disk.Providers {
		if !validGatewayProvider(provider) || validateProviderRecord(provider, record) != nil ||
			validateSandboxAcceptanceBinding(provider, record) != nil {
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

func validateProviderRecord(provider string, record ProviderCredentialRecord) error {
	if record.Mode != "sandbox" && record.Mode != "live" {
		return errors.New("invalid provider mode")
	}
	switch provider {
	case "sslcommerz":
		if !validateProviderSecret(record.SSLCommerzStoreID, 30) || !validateProviderSecret(record.SSLCommerzPassword, 30) {
			return errors.New("incomplete SSLCOMMERZ credentials")
		}
	case "bkash":
		if !validateProviderSecret(record.BKashUsername, 128) ||
			!validateProviderSecret(record.BKashPassword, 256) ||
			!validateProviderSecret(record.BKashAppKey, 256) ||
			!validateProviderSecret(record.BKashAppSecret, 256) {
			return errors.New("incomplete bKash credentials")
		}
	default:
		return errors.New("unsupported provider")
	}
	return nil
}

func providerRecordConfigured(provider string, record ProviderCredentialRecord) bool {
	return validateProviderRecord(provider, record) == nil
}

func providerStatus(provider string, record ProviderCredentialRecord) ProviderConfigStatus {
	sandboxAccepted := record.SandboxTestAccepted && validateSandboxAcceptanceBinding(provider, record) == nil
	return ProviderConfigStatus{
		Provider: provider, Mode: record.Mode, Configured: providerRecordConfigured(provider, record),
		Enabled: record.Enabled && record.LastTestOK, LastTestOK: record.LastTestOK,
		LastTestAt: record.LastTestAt, SandboxTestAccepted: sandboxAccepted,
	}
}

func (s *ProviderConfigStore) Statuses() []ProviderConfigStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	statuses := make([]ProviderConfigStatus, 0, 2)
	for _, provider := range []string{"sslcommerz", "bkash"} {
		if record, ok := s.records[provider]; ok {
			statuses = append(statuses, providerStatus(provider, record))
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

func newProviderFromRecord(provider string, record ProviderCredentialRecord) (PaymentGateway, error) {
	if err := validateProviderRecord(provider, record); err != nil {
		return nil, err
	}
	switch provider {
	case "sslcommerz":
		return NewSSLCommerz(record.Mode, record.SSLCommerzStoreID, record.SSLCommerzPassword)
	case "bkash":
		return NewBKash(record.Mode, record.BKashUsername, record.BKashPassword, record.BKashAppKey, record.BKashAppSecret)
	default:
		return nil, errors.New("unsupported payment provider")
	}
}

func providerCredentialFingerprint(provider string, record ProviderCredentialRecord) (string, error) {
	// Keep only a digest of the exact merchant credential set used for sandbox
	// acceptance. This value remains inside the encrypted config envelope and
	// is never returned by the status API.
	var canonical any
	switch provider {
	case "sslcommerz":
		canonical = struct {
			Provider string `json:"provider"`
			StoreID string `json:"store_id"`
			Password string `json:"password"`
		}{provider, record.SSLCommerzStoreID, record.SSLCommerzPassword}
	case "bkash":
		canonical = struct {
			Provider string `json:"provider"`
			Username string `json:"username"`
			Password string `json:"password"`
			AppKey string `json:"app_key"`
			AppSecret string `json:"app_secret"`
		}{provider, record.BKashUsername, record.BKashPassword, record.BKashAppKey, record.BKashAppSecret}
	default:
		return "", errors.New("unsupported payment provider")
	}
	encoded, err := json.Marshal(canonical)
	if err != nil {
		return "", errors.New("could not fingerprint provider credentials")
	}
	defer zeroBytes(encoded)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func validateSandboxAcceptanceBinding(provider string, record ProviderCredentialRecord) error {
	fingerprint, err := providerCredentialFingerprint(provider, record)
	if err != nil {
		return errors.New("provider credential fingerprint is invalid")
	}
	if record.SandboxTestAccepted {
		if record.SandboxCredentialDigest == "" || record.SandboxCredentialDigest != fingerprint {
			return errors.New("sandbox acceptance does not match the stored provider credentials")
		}
	} else if record.SandboxCredentialDigest != "" {
		return errors.New("unaccepted sandbox configuration contains an acceptance fingerprint")
	}
	return nil
}

func validateProviderActivationTransition(exists bool, old, next ProviderCredentialRecord, enable bool, attestation bool, provider string) error {
	if !enable || next.Mode != "live" {
		return nil
	}
	fingerprint, err := providerCredentialFingerprint(provider, next)
	if err != nil {
		return errors.New("could not verify the sandbox credential binding")
	}
	if !exists || (old.Mode != "sandbox" && old.Mode != "live") ||
		!old.SandboxTestAccepted || !old.LastTestOK || !attestation ||
		old.SandboxCredentialDigest == "" || old.SandboxCredentialDigest != fingerprint {
		return errors.New("configure and test sandbox using the current credentials, complete its acceptance checks, then enable live mode")
	}
	return nil
}

func (s *ProviderConfigStore) Configure(ctx context.Context, provider string, request ProviderConfigureRequest) (ProviderConfigStatus, PaymentGateway, error) {
	if s == nil || !validGatewayProvider(provider) {
		return ProviderConfigStatus{}, nil, errors.New("unsupported payment provider")
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()

	s.mu.RLock()
	record, exists := s.records[provider]
	s.mu.RUnlock()
	old := record
	mode := strings.ToLower(strings.TrimSpace(request.Mode))
	if mode == "" && exists {
		mode = record.Mode
	}
	if mode != "sandbox" && mode != "live" {
		return ProviderConfigStatus{}, nil, errors.New("select sandbox or live mode")
	}
	record.Mode = mode
	switch provider {
	case "sslcommerz":
		if request.SSLCommerzStoreID != "" {
			record.SSLCommerzStoreID = strings.TrimSpace(request.SSLCommerzStoreID)
		}
		if request.SSLCommerzPassword != "" {
			record.SSLCommerzPassword = request.SSLCommerzPassword
		}
	case "bkash":
		if request.BKashUsername != "" {
			record.BKashUsername = strings.TrimSpace(request.BKashUsername)
		}
		if request.BKashPassword != "" {
			record.BKashPassword = request.BKashPassword
		}
		if request.BKashAppKey != "" {
			record.BKashAppKey = request.BKashAppKey
		}
		if request.BKashAppSecret != "" {
			record.BKashAppSecret = request.BKashAppSecret
		}
	}
	if err := validateProviderRecord(provider, record); err != nil {
		if !request.Enabled && exists && !providerRecordConfigured(provider, old) {
			return ProviderConfigStatus{}, nil, errors.New("provider credentials must be completed before configuration can be saved")
		}
		return ProviderConfigStatus{}, nil, errors.New("complete all required merchant credential fields")
	}
	credentialSetChanged := !exists ||
		record.SSLCommerzStoreID != old.SSLCommerzStoreID ||
		record.SSLCommerzPassword != old.SSLCommerzPassword ||
		record.BKashUsername != old.BKashUsername || record.BKashPassword != old.BKashPassword ||
		record.BKashAppKey != old.BKashAppKey || record.BKashAppSecret != old.BKashAppSecret
	modeChanged := !exists || record.Mode != old.Mode
	if credentialSetChanged {
		// Any credential rotation invalidates the old sandbox attestation,
		// including when credentials are changed while live is disabled.
		record.SandboxTestAccepted = false
		record.SandboxCredentialDigest = ""
	}
	if mode == "sandbox" {
		// Bind operator acceptance to the exact credential set present in the
		// sandbox configuration. The user must explicitly attest again.
		record.SandboxTestAccepted = request.SandboxTestAccepted
		record.SandboxCredentialDigest = ""
		if request.SandboxTestAccepted {
			fingerprint, err := providerCredentialFingerprint(provider, record)
			if err != nil {
				return ProviderConfigStatus{}, nil, errors.New("could not bind sandbox acceptance to provider credentials")
			}
			record.SandboxCredentialDigest = fingerprint
		}
	}
	if err := validateProviderActivationTransition(exists, old, record, request.Enabled, request.SandboxTestAccepted, provider); err != nil {
		return ProviderConfigStatus{}, nil, err
	}
	if err := validateSandboxAcceptanceBinding(provider, record); err != nil {
		return ProviderConfigStatus{}, nil, errors.New("sandbox acceptance no longer matches provider credentials; repeat sandbox acceptance")
	}
	if mode == "live" && request.Enabled {
		record.SandboxTestAccepted = true
	}
	gateway, err := newProviderFromRecord(provider, record)
	if err != nil {
		return ProviderConfigStatus{}, nil, errors.New("provider configuration is invalid")
	}
	shouldTest := credentialSetChanged || modeChanged || request.Enabled || !record.LastTestOK
	if shouldTest {
		tester, ok := gateway.(interface{ TestCredentials(context.Context) error })
		if !ok {
			return ProviderConfigStatus{}, nil, errors.New("provider does not support credential verification")
		}
		if err := tester.TestCredentials(ctx); err != nil {
			// Do not include provider response bodies or credential-bearing URLs.
			return ProviderConfigStatus{}, nil, errors.New("provider credential or connectivity check failed; existing configuration was not changed")
		}
		record.LastTestAt = time.Now().UTC()
		record.LastTestOK = true
	}
	record.Enabled = request.Enabled

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.persistLockedWith(record, provider); err != nil {
		return ProviderConfigStatus{}, nil, errors.New("encrypted provider configuration could not be saved")
	}
	s.records[provider] = record
	return providerStatus(provider, record), gateway, nil
}

func (s *ProviderConfigStore) persistLockedWith(record ProviderCredentialRecord, provider string) error {
	next := make(map[string]ProviderCredentialRecord, len(s.records)+1)
	for name, existing := range s.records {
		next[name] = existing
	}
	next[provider] = record
	plain, err := json.Marshal(providerConfigDisk{Version: 1, Providers: next})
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
		Version: 1, Nonce: base64.RawStdEncoding.EncodeToString(nonce),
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

