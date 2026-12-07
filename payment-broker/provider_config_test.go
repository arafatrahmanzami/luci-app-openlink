package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func privateProviderConfigTestDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeProviderConfigTestKey(t *testing.T, path string, key []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, key, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestProviderConfigStoreEncryptsSecretsAndRequiresMatchingKey(t *testing.T) {
	dir := privateProviderConfigTestDir(t)
	keyPath := filepath.Join(dir, "provider-config.key")
	storePath := filepath.Join(dir, "providers.enc")
	key := []byte("0123456789abcdef0123456789abcdef")
	writeProviderConfigTestKey(t, keyPath, key, 0600)

	store, err := OpenProviderConfigStore(storePath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	record := ProviderCredentialRecord{
		Mode: "sandbox", Enabled: true, LastTestOK: true, LastTestAt: time.Now().UTC(),
		SSLCommerzStoreID: "private-store-id", SSLCommerzPassword: "private-store-password",
	}
	store.mu.Lock()
	if err := store.persistLockedWith(record, "sslcommerz"); err != nil {
		store.mu.Unlock()
		t.Fatal(err)
	}
	store.records["sslcommerz"] = record
	store.mu.Unlock()

	raw, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private-store-id", "private-store-password"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("provider credential %q was persisted as plaintext", secret)
		}
	}
	info, err := os.Stat(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("encrypted provider file mode=%o want 600", info.Mode().Perm())
	}

	reopened, err := OpenProviderConfigStore(storePath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.Records()["sslcommerz"]
	if got.SSLCommerzStoreID != record.SSLCommerzStoreID ||
		got.SSLCommerzPassword != record.SSLCommerzPassword ||
		!got.Enabled || !got.LastTestOK {
		t.Fatalf("decrypted provider configuration did not match: %#v", got)
	}
	statusJSON, err := json.Marshal(reopened.Statuses())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(statusJSON), "private-store") {
		t.Fatal("provider status response exposed merchant credentials")
	}

	wrongKeyPath := filepath.Join(dir, "wrong.key")
	writeProviderConfigTestKey(t, wrongKeyPath, []byte("abcdef0123456789abcdef0123456789"), 0600)
	if _, err := OpenProviderConfigStore(storePath, wrongKeyPath); err == nil {
		t.Fatal("encrypted provider store opened with the wrong key")
	}
}

func TestLiveProviderEnableRequiresPreviouslyAcceptedSandbox(t *testing.T) {
	sandbox := ProviderCredentialRecord{
		Mode: "sandbox", LastTestOK: true,
		SSLCommerzStoreID: "store-id", SSLCommerzPassword: "exact-secret",
	}
	digest, err := providerCredentialFingerprint("sslcommerz", sandbox)
	if err != nil { t.Fatal(err) }
	acceptedSandbox := sandbox
	acceptedSandbox.SandboxTestAccepted = true
	acceptedSandbox.SandboxCredentialDigest = digest
	liveSameCredentials := sandbox
	liveSameCredentials.Mode = "live"
	changedCredentials := liveSameCredentials
	changedCredentials.SSLCommerzPassword = "rotated-secret"

	tests := []struct {
		name      string
		exists    bool
		old       ProviderCredentialRecord
		next      ProviderCredentialRecord
		enable    bool
		attested  bool
		wantError bool
	}{
		{name: "first-time live blocked", exists: false, next: liveSameCredentials, enable: true, attested: true, wantError: true},
		{name: "sandbox mode can be configured", exists: false, next: sandbox, enable: true, wantError: false},
		{name: "sandbox attestation missing", exists: true, old: ProviderCredentialRecord{Mode: "sandbox", LastTestOK: true}, next: liveSameCredentials, enable: true, attested: true, wantError: true},
		{name: "sandbox credential check missing", exists: true, old: ProviderCredentialRecord{Mode: "sandbox", SandboxTestAccepted: true, SandboxCredentialDigest: digest}, next: liveSameCredentials, enable: true, attested: true, wantError: true},
		{name: "old live config without sandbox record blocked", exists: true, old: ProviderCredentialRecord{Mode: "live", LastTestOK: true}, next: liveSameCredentials, enable: true, attested: true, wantError: true},
		{name: "fully accepted sandbox can transition", exists: true, old: acceptedSandbox, next: liveSameCredentials, enable: true, attested: true, wantError: false},
		{name: "accepted live config can be revalidated", exists: true, old: ProviderCredentialRecord{Mode: "live", LastTestOK: true, SandboxTestAccepted: true, SandboxCredentialDigest: digest}, next: liveSameCredentials, enable: true, attested: true, wantError: false},
		{name: "rotated credentials invalidate sandbox acceptance", exists: true, old: acceptedSandbox, next: changedCredentials, enable: true, attested: true, wantError: true},
		{name: "live provider can always be disabled", exists: true, old: ProviderCredentialRecord{Mode: "live"}, next: changedCredentials, enable: false, wantError: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateProviderActivationTransition(test.exists, test.old, test.next, test.enable, test.attested, "sslcommerz")
			if (err != nil) != test.wantError {
				t.Fatalf("transition error=%v wantError=%v", err, test.wantError)
			}
		})
	}
}

func TestSandboxCredentialFingerprintChangesWhenMerchantSecretRotates(t *testing.T) {
	first := ProviderCredentialRecord{SSLCommerzStoreID: "merchant", SSLCommerzPassword: "secret-one"}
	second := first
	second.SSLCommerzPassword = "secret-two"
	firstDigest, err := providerCredentialFingerprint("sslcommerz", first)
	if err != nil { t.Fatal(err) }
	secondDigest, err := providerCredentialFingerprint("sslcommerz", second)
	if err != nil { t.Fatal(err) }
	if firstDigest == secondDigest {
		t.Fatal("credential rotation must change the sandbox acceptance fingerprint")
	}
	if strings.Contains(firstDigest, "secret") || strings.Contains(secondDigest, "secret") {
		t.Fatal("credential fingerprint must not expose the merchant secret")
	}
}

func TestProviderConfigStoreRejectsInsecureStoreDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "provider-config")
	if err := os.Mkdir(dir, 0755); err != nil { t.Fatal(err) }
	keyPath := filepath.Join(t.TempDir(), "provider-config.key")
	writeProviderConfigTestKey(t, keyPath, []byte("0123456789abcdef0123456789abcdef"), 0600)
	if _, err := OpenProviderConfigStore(filepath.Join(dir, "providers.enc"), keyPath); err == nil {
		t.Fatal("provider configuration in a group/world accessible directory was accepted")
	}
}

func TestSandboxAcceptanceBindingAndStatusInvalidateOnCredentialRotation(t *testing.T) {
	record := ProviderCredentialRecord{
		Mode: "live", Enabled: true, LastTestOK: true, SandboxTestAccepted: true,
		SSLCommerzStoreID: "merchant", SSLCommerzPassword: "old-secret",
	}
	digest, err := providerCredentialFingerprint("sslcommerz", record)
	if err != nil {
		t.Fatal(err)
	}
	record.SandboxCredentialDigest = digest
	if err := validateSandboxAcceptanceBinding("sslcommerz", record); err != nil {
		t.Fatalf("matching sandbox credential binding rejected: %v", err)
	}
	if got := providerStatus("sslcommerz", record); !got.SandboxTestAccepted {
		t.Fatal("matching sandbox credential binding should appear accepted in status")
	}
	record.SSLCommerzPassword = "rotated-secret"
	if err := validateSandboxAcceptanceBinding("sslcommerz", record); err == nil {
		t.Fatal("credential rotation did not invalidate sandbox acceptance")
	}
	if got := providerStatus("sslcommerz", record); got.SandboxTestAccepted {
		t.Fatal("status must not report acceptance after credential rotation")
	}
}

func TestValidateProviderSecretDoesNotNormalizeWhitespace(t *testing.T) {
	secret := "  exact-provider-secret  "
	if !validateProviderSecret(secret, 128) {
		t.Fatal("provider secret with intentional leading/trailing spaces should be preserved")
	}
	if strings.TrimSpace(secret) == secret {
		t.Fatal("test fixture must contain surrounding whitespace")
	}
}

func TestProviderConfigStoreRejectsInsecureEncryptionKeyPermissions(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "provider-config.key")
	writeProviderConfigTestKey(t, keyPath, []byte("0123456789abcdef0123456789abcdef"), 0644)
	if _, err := OpenProviderConfigStore(filepath.Join(dir, "providers.enc"), keyPath); err == nil {
		t.Fatal("provider credential key with group/world permissions was accepted")
	}
}

func TestSSLCommerzCredentialCheckUsesReadOnlyTransactionQuery(t *testing.T) {
	calls := 0
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodGet || r.URL.Path != "/validator/api/merchantTransIDvalidationAPI.php" {
			t.Fatalf("unexpected SSLCOMMERZ credential check request: %s %s", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("store_id") != "merchant-store" || query.Get("store_passwd") != "merchant-secret" ||
			query.Get("v") != "1" || query.Get("format") != "json" || !strings.HasPrefix(query.Get("tran_id"), "OL") {
			t.Fatalf("unexpected credential check query: %#v", query)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"APIConnect":"DONE","no_of_trans_found":0,"element":[]}`))
	}))
	defer mock.Close()
	client, err := NewSSLCommerz("sandbox", "merchant-store", "merchant-secret")
	if err != nil {
		t.Fatal(err)
	}
	client.baseURL = mock.URL
	client.client = mock.Client()
	if err := client.TestCredentials(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("credential check request count=%d want 1", calls)
	}
}

func TestBKashCredentialCheckOnlyObtainsAccessToken(t *testing.T) {
	calls := 0
	client, server := newBKashTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodPost || r.URL.Path != "/token/grant" {
			t.Fatalf("credential check attempted a non-token operation: %s %s", r.Method, r.URL.Path)
		}
		writeBKashJSON(w, map[string]any{
			"id_token": "ephemeral-test-token", "refresh_token": "ephemeral-refresh", "expires_in": 3600,
		})
	}))
	defer server.Close()
	if err := client.TestCredentials(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("bKash credential check request count=%d want 1", calls)
	}
}

func TestBrokerStartsWithNoMerchantProviderAndSiteAdminStatusIsSigned(t *testing.T) {
	dir := privateProviderConfigTestDir(t)
	keyPath := filepath.Join(dir, "key")
	writeProviderConfigTestKey(t, keyPath, []byte("0123456789abcdef0123456789abcdef"), 0600)
	providerConfigs, err := OpenProviderConfigStore(filepath.Join(dir, "providers.enc"), keyPath)
	if err != nil {
		t.Fatal(err)
	}
	orderStore, err := OpenStore(filepath.Join(dir, "orders.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer orderStore.Close()
	key := []byte(strings.Repeat("k", 32))
	server, err := NewServer(Config{
		ListenAddr: "127.0.0.1:0", PublicURL: "https://pay.example.test",
		SiteKeys: map[string][]byte{"site-a": key},
		SiteReturnURLs: map[string]string{"site-a": "http://192.168.254.1:7891/payment/return"},
		ProviderConfigs: providerConfigs,
	}, orderStore)
	if err != nil {
		t.Fatal(err)
	}
	available := httptest.NewRecorder()
	server.Handler().ServeHTTP(available, signedRequest(t, key, http.MethodGet, "/v1/sites/site-a/providers", nil))
	if available.Code != http.StatusOK {
		t.Fatalf("empty provider capability status=%d body=%s", available.Code, available.Body.String())
	}
	var capability struct {
		Status    string   `json:"status"`
		Providers []string `json:"providers"`
	}
	if err := json.Unmarshal(available.Body.Bytes(), &capability); err != nil {
		t.Fatal(err)
	}
	if capability.Status != "ok" || len(capability.Providers) != 0 {
		t.Fatalf("unexpected empty-provider status: %#v", capability)
	}

	path := "/v1/sites/site-a/admin/providers"
	unsigned := httptest.NewRecorder()
	server.Handler().ServeHTTP(unsigned, httptest.NewRequest(http.MethodGet, path, nil))
	if unsigned.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned admin provider status=%d want 401", unsigned.Code)
	}
	signed := httptest.NewRecorder()
	server.Handler().ServeHTTP(signed, signedRequest(t, key, http.MethodGet, path, nil))
	if signed.Code != http.StatusOK {
		t.Fatalf("signed admin provider status=%d body=%s", signed.Code, signed.Body.String())
	}
	if strings.Contains(signed.Body.String(), "store_password") || strings.Contains(signed.Body.String(), "app_secret") {
		t.Fatal("provider status endpoint disclosed secret field names or values")
	}
}

func TestSiteProviderConfigurationDoesNotEchoSubmittedSecretsOnFailure(t *testing.T) {
	dir := privateProviderConfigTestDir(t)
	keyPath := filepath.Join(dir, "key")
	writeProviderConfigTestKey(t, keyPath, []byte("0123456789abcdef0123456789abcdef"), 0600)
	providerConfigs, err := OpenProviderConfigStore(filepath.Join(dir, "providers.enc"), keyPath)
	if err != nil {
		t.Fatal(err)
	}
	orderStore, err := OpenStore(filepath.Join(dir, "orders.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer orderStore.Close()
	key := []byte(strings.Repeat("x", 32))
	server, err := NewServer(Config{
		ListenAddr: "127.0.0.1:0", PublicURL: "https://pay.example.test",
		SiteKeys: map[string][]byte{"site-a": key},
		SiteReturnURLs: map[string]string{"site-a": "http://192.168.254.1:7891/payment/return"},
		ProviderConfigs: providerConfigs,
	}, orderStore)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"mode":"invalid","enabled":true,"sslcommerz_store_id":"submitted-private-id","sslcommerz_store_password":"submitted-private-password"}`)
	path := "/v1/sites/site-a/admin/providers/sslcommerz"
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, signedRequest(t, key, http.MethodPost, path, body))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("incomplete provider configuration status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), "submitted-private") {
		t.Fatal("provider configuration error response echoed submitted credentials")
	}
}
