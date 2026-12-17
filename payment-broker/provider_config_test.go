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

func testProviderFingerprintKey() []byte {
	key := deriveProviderFingerprintKey([]byte("0123456789abcdef0123456789abcdef"))
	return key[:]
}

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

func testCredentialSet(provider, mode string) ProviderCredentialSet {
	switch provider {
	case "sslcommerz":
		return ProviderCredentialSet{
			SSLCommerzStoreID: "store-" + mode,
			SSLCommerzPassword: "password-" + mode,
		}
	case "bkash":
		return ProviderCredentialSet{
			BKashUsername: "username-" + mode,
			BKashPassword: "password-" + mode,
			BKashAppKey: "app-key-" + mode,
			BKashAppSecret: "app-secret-" + mode,
		}
	case "shurjopay":
		return ProviderCredentialSet{
			ShurjoPayUsername: "username-" + mode,
			ShurjoPayPassword: "password-" + mode,
			ShurjoPayPrefix: "sp",
		}
	case "portpos":
		return ProviderCredentialSet{PortPosAppKey: "app-key-" + mode, PortPosSecretKey: "secret-key-" + mode}
	case "aamarpay":
		return ProviderCredentialSet{AamarStoreID: "store-" + mode, AamarSignatureKey: "signature-" + mode}
	default:
		return ProviderCredentialSet{}
	}
}

func testProviderRecord(t *testing.T, provider, activeMode string) ProviderCredentialRecord {
	t.Helper()
	sandbox := testCredentialSet(provider, "sandbox")
	live := testCredentialSet(provider, "live")
	now := time.Now().UTC()
	sandboxID, err := providerCredentialFingerprint(testProviderFingerprintKey(), provider, "sandbox", sandbox)
	if err != nil {
		t.Fatal(err)
	}
	liveID, err := providerCredentialFingerprint(testProviderFingerprintKey(), provider, "live", live)
	if err != nil {
		t.Fatal(err)
	}
	return ProviderCredentialRecord{
		Mode: activeMode,
		SandboxCredentials: sandbox,
		LiveCredentials: live,
		SandboxTestAccepted: true,
		SandboxCredentialDigest: sandboxID,
		SandboxProofOrderID: "0123456789abcdef0123456789abcdef",
		SandboxLastTestOK: true,
		SandboxLastTestAt: now,
		LiveLastTestOK: true,
		LiveLastTestAt: now,
		CredentialVersions: map[string]ProviderCredentialVersion{
			sandboxID: {Mode: "sandbox", Credential: sandbox, CreatedAt: now},
			liveID: {Mode: "live", Credential: live, CreatedAt: now},
		},
	}
}

func TestProviderConfigStoreEncryptsIndependentEnvironmentsAndRequiresMatchingKey(t *testing.T) {
	dir := privateProviderConfigTestDir(t)
	keyPath := filepath.Join(dir, "provider-config.key")
	storePath := filepath.Join(dir, "providers.enc")
	key := []byte("0123456789abcdef0123456789abcdef")
	writeProviderConfigTestKey(t, keyPath, key, 0600)

	store, err := OpenProviderConfigStore(storePath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	record := testProviderRecord(t, "sslcommerz", "live")
	record.Enabled = false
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
	secrets := []string{
		record.SandboxCredentials.SSLCommerzStoreID,
		record.SandboxCredentials.SSLCommerzPassword,
		record.LiveCredentials.SSLCommerzStoreID,
		record.LiveCredentials.SSLCommerzPassword,
	}
	for _, secret := range secrets {
		if strings.Contains(string(raw), secret) {
			t.Fatal("provider credential was persisted as plaintext")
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
	if got.SandboxCredentials != record.SandboxCredentials ||
		got.LiveCredentials != record.LiveCredentials ||
		got.SandboxCredentialDigest != record.SandboxCredentialDigest ||
		len(got.CredentialVersions) != 2 ||
		!got.SandboxTestAccepted || !got.SandboxLastTestOK || !got.LiveLastTestOK {
		t.Fatalf("decrypted provider configuration did not match: %#v", got)
	}
	statusJSON, err := json.Marshal(reopened.Statuses())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range secrets {
		if strings.Contains(string(statusJSON), secret) {
			t.Fatal("provider status response exposed merchant credentials")
		}
	}
	if strings.Contains(string(statusJSON), record.SandboxCredentialDigest) {
		t.Fatal("provider status response exposed the private sandbox credential fingerprint")
	}

	wrongKeyPath := filepath.Join(dir, "wrong.key")
	writeProviderConfigTestKey(t, wrongKeyPath, []byte("abcdef0123456789abcdef0123456789"), 0600)
	if _, err := OpenProviderConfigStore(storePath, wrongKeyPath); err == nil {
		t.Fatal("encrypted provider store opened with the wrong key")
	}
}

func TestLegacyCheckboxOnlyLiveAcceptanceIsInvalidatedAndProviderDisabled(t *testing.T) {
	dir := privateProviderConfigTestDir(t)
	keyPath := filepath.Join(dir, "provider-config.key")
	key := []byte("0123456789abcdef0123456789abcdef")
	writeProviderConfigTestKey(t, keyPath, key, 0600)
	path := filepath.Join(dir, "providers.enc")
	store, err := OpenProviderConfigStore(path, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	legacy := testProviderRecord(t, "sslcommerz", "live")
	legacy.SandboxProofOrderID = ""
	legacy.Enabled = true
	if err := store.persistLockedWith(legacy, "sslcommerz"); err != nil {
		t.Fatalf("write legacy encrypted fixture: %v", err)
	}

	reopened, err := OpenProviderConfigStore(path, keyPath)
	if err != nil {
		t.Fatalf("legacy provider config must load fail-closed: %v", err)
	}
	statuses := reopened.Statuses()
	if len(statuses) != 7 || statuses[0].Provider != "sslcommerz" || statuses[2].Provider != "paystation" || statuses[3].Provider != "shurjopay" || statuses[4].Provider != "portpos" || statuses[5].Provider != "aamarpay" || statuses[6].Provider != "rocketbillpay" {
		t.Fatalf("unexpected provider statuses: %#v", statuses)
	}
	got := statuses[0]
	if got.Enabled || got.SandboxTestAccepted {
		t.Fatalf("legacy checkbox-only acceptance remained active: %#v", got)
	}
	record := reopened.Records()["sslcommerz"]
	if record.LiveCredentials != legacy.LiveCredentials || record.SandboxCredentials != legacy.SandboxCredentials {
		t.Fatal("legacy migration discarded merchant credentials instead of preserving them disabled")
	}
	if len(record.CredentialVersions) != len(legacy.CredentialVersions) {
		t.Fatal("legacy migration discarded historical credential versions")
	}
}

func TestSSLCommerzChannelFilterIsAllowlistedAndCredentialBound(t *testing.T) {
	base := testCredentialSet("sslcommerz", "sandbox")
	if err := validateProviderCredentialSet("sslcommerz", base); err != nil {
		t.Fatalf("default channel filter rejected: %v", err)
	}
	mobile := base
	mobile.SSLCommerzMultiCardName = "mobilebank"
	if err := validateProviderCredentialSet("sslcommerz", mobile); err != nil {
		t.Fatalf("documented mobilebank filter rejected: %v", err)
	}
	combined := base
	combined.SSLCommerzMultiCardName = "mobilebank,visacard"
	if err := validateProviderCredentialSet("sslcommerz", combined); err != nil {
		t.Fatalf("documented comma-separated filter rejected: %v", err)
	}
	many := base
	many.SSLCommerzMultiCardName = "city,upay,tapnpay,ibbl"
	if err := validateProviderCredentialSet("sslcommerz", many); err != nil {
		t.Fatalf("valid combination within the 30-character limit rejected: %v", err)
	}
	for _, invalid := range []string{"nagad-direct", "https://evil.example", "mobilebank,mobilebank",
		"MobileBank", "mobilebank, visacard", "mobilebank,visacard,amexcard,othercard",
		"dbblmobilebanking,amexcard,visacard"} {
		candidate := base
		candidate.SSLCommerzMultiCardName = invalid
		if err := validateProviderCredentialSet("sslcommerz", candidate); err == nil {
			t.Fatalf("unsupported filter %q accepted", invalid)
		}
	}
	bkash := testCredentialSet("bkash", "sandbox")
	bkash.SSLCommerzMultiCardName = "mobilebank"
	if err := validateProviderCredentialSet("bkash", bkash); err == nil {
		t.Fatal("SSLCOMMERZ filter accepted in a bKash credential set")
	}
	key := testProviderFingerprintKey()
	baseID, err := providerCredentialFingerprint(key, "sslcommerz", "sandbox", base)
	if err != nil { t.Fatal(err) }
	mobileID, err := providerCredentialFingerprint(key, "sslcommerz", "sandbox", mobile)
	if err != nil { t.Fatal(err) }
	if baseID == mobileID { t.Fatal("channel filter did not create a distinct credential version") }
	gateway, err := newProviderFromCredentialSet("sslcommerz", "sandbox", mobile)
	if err != nil { t.Fatal(err) }
	if gateway.(*SSLCommerz).multiCardName != "mobilebank" {
		t.Fatal("credential version did not restore the saved filter")
	}
}

func TestShurjoPayCredentialPrefixIsAllowlistedAndCredentialBound(t *testing.T) {
	base := testCredentialSet("shurjopay", "sandbox")
	if err := validateProviderCredentialSet("shurjopay", base); err != nil {
		t.Fatalf("valid shurjoPay credential set rejected: %v", err)
	}
	for _, prefix := range []string{"", "toolong", "sp_", "sp-", "sp x", "é"} {
		candidate := base
		candidate.ShurjoPayPrefix = prefix
		if err := validateProviderCredentialSet("shurjopay", candidate); err == nil {
			t.Fatalf("invalid shurjoPay prefix %q accepted", prefix)
		}
	}
	for _, prefix := range []string{"s", "sp", "A1234"} {
		candidate := base
		candidate.ShurjoPayPrefix = prefix
		if err := validateProviderCredentialSet("shurjopay", candidate); err != nil {
			t.Fatalf("valid shurjoPay prefix %q rejected: %v", prefix, err)
		}
	}
	key := testProviderFingerprintKey()
	first, err := providerCredentialFingerprint(key, "shurjopay", "sandbox", base)
	if err != nil {
		t.Fatal(err)
	}
	rotated := base
	rotated.ShurjoPayPrefix = "sp2"
	second, err := providerCredentialFingerprint(key, "shurjopay", "sandbox", rotated)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("merchant prefix did not create a distinct credential version")
	}
	gateway, err := newProviderFromCredentialSet("shurjopay", "sandbox", base)
	if err != nil {
		t.Fatal(err)
	}
	if gateway.(*ShurjoPay).prefix != "sp" {
		t.Fatalf("restored prefix=%q want=sp", gateway.(*ShurjoPay).prefix)
	}
}

func TestCredentialVersionsRetainOriginalGatewayAfterEnvironmentAndCredentialRotation(t *testing.T) {
	record := testProviderRecord(t, "sslcommerz", "live")
	store := &ProviderConfigStore{
		fingerprintKey: deriveProviderFingerprintKey([]byte("0123456789abcdef0123456789abcdef")),
		records: map[string]ProviderCredentialRecord{"sslcommerz": record},
	}
	sandboxID, err := providerCredentialFingerprint(testProviderFingerprintKey(), "sslcommerz", "sandbox", record.SandboxCredentials)
	if err != nil {
		t.Fatal(err)
	}
	liveID, err := providerCredentialFingerprint(testProviderFingerprintKey(), "sslcommerz", "live", record.LiveCredentials)
	if err != nil {
		t.Fatal(err)
	}
	sandboxGateway, err := store.GatewayForOrder("sslcommerz", "sandbox", sandboxID)
	if err != nil {
		t.Fatal(err)
	}
	liveGateway, err := store.GatewayForOrder("sslcommerz", "live", liveID)
	if err != nil {
		t.Fatal(err)
	}
	if sandboxGateway.(*SSLCommerz).baseURL != "https://sandbox.sslcommerz.com" {
		t.Fatal("sandbox order did not resolve to its original sandbox provider gateway")
	}
	if liveGateway.(*SSLCommerz).baseURL != "https://securepay.sslcommerz.com" {
		t.Fatal("live order did not resolve to its original live provider gateway")
	}
	mode, activeID, err := store.ActiveCredentialID("sslcommerz")
	if err != nil {
		t.Fatal(err)
	}
	if mode != "live" || activeID != liveID {
		t.Fatalf("active provider version=(%q,%q), want live/%s", mode, activeID, liveID)
	}

	rotated := record
	rotated.LiveCredentials.SSLCommerzPassword = "rotated-production-password"
	newLiveID, err := providerCredentialFingerprint(testProviderFingerprintKey(), "sslcommerz", "live", rotated.LiveCredentials)
	if err != nil {
		t.Fatal(err)
	}
	if newLiveID == liveID {
		t.Fatal("live credential rotation did not produce a new immutable version ID")
	}
	if _, ok := record.CredentialVersions[liveID]; !ok {
		t.Fatal("original live credential version was not retained for existing orders")
	}
}

func TestSandboxAcceptanceIsBoundOnlyToSandboxCredentials(t *testing.T) {
	record := testProviderRecord(t, "sslcommerz", "live")
	if err := validateSandboxAcceptanceBinding(testProviderFingerprintKey(), "sslcommerz", record); err != nil {
		t.Fatalf("separate live credentials should not invalidate sandbox acceptance: %v", err)
	}
	rotatedLive := record
	rotatedLive.LiveCredentials.SSLCommerzPassword = "rotated-live-secret"
	if err := validateSandboxAcceptanceBinding(testProviderFingerprintKey(), "sslcommerz", rotatedLive); err != nil {
		t.Fatalf("changing production credentials should not invalidate sandbox acceptance: %v", err)
	}
	rotatedSandbox := record
	rotatedSandbox.SandboxCredentials.SSLCommerzPassword = "rotated-sandbox-secret"
	if err := validateSandboxAcceptanceBinding(testProviderFingerprintKey(), "sslcommerz", rotatedSandbox); err == nil {
		t.Fatal("sandbox credential rotation did not invalidate acceptance")
	}
	if providerStatus(testProviderFingerprintKey(), "sslcommerz", rotatedSandbox).SandboxTestAccepted {
		t.Fatal("status must not report sandbox acceptance after sandbox credential rotation")
	}
}

func TestSandboxAcceptanceRequiresAWellFormedVerifiedOrderReference(t *testing.T) {
	record := testProviderRecord(t, "sslcommerz", "sandbox")
	if err := validateSandboxAcceptanceBinding(testProviderFingerprintKey(), "sslcommerz", record); err != nil {
		t.Fatalf("valid sandbox proof binding rejected: %v", err)
	}
	record.SandboxProofOrderID = ""
	if err := validateSandboxAcceptanceBinding(testProviderFingerprintKey(), "sslcommerz", record); err == nil {
		t.Fatal("sandbox acceptance without a verified order reference was accepted")
	}
	record = testProviderRecord(t, "sslcommerz", "sandbox")
	record.SandboxProofOrderID = "not-an-order"
	if err := validateSandboxAcceptanceBinding(testProviderFingerprintKey(), "sslcommerz", record); err == nil {
		t.Fatal("malformed sandbox proof order reference was accepted")
	}
	record = testProviderRecord(t, "sslcommerz", "sandbox")
	record.SandboxTestAccepted = false
	if err := validateSandboxAcceptanceBinding(testProviderFingerprintKey(), "sslcommerz", record); err == nil {
		t.Fatal("unaccepted sandbox record retained acceptance evidence")
	}
}

func TestSandboxCredentialFingerprintUsesTheExactEffectiveCredentialSet(t *testing.T) {
	store := &ProviderConfigStore{
		fingerprintKey: deriveProviderFingerprintKey([]byte("0123456789abcdef0123456789abcdef")),
		records: map[string]ProviderCredentialRecord{
			"sslcommerz": testProviderRecord(t, "sslcommerz", "sandbox"),
		},
	}
	base := store.records["sslcommerz"].SandboxCredentials
	got, err := store.SandboxCredentialFingerprint("sslcommerz", ProviderConfigureRequest{})
	if err != nil {
		t.Fatal(err)
	}
	want, err := providerCredentialFingerprint(store.fingerprintKey[:], "sslcommerz", "sandbox", base)
	if err != nil || got != want {
		t.Fatalf("base sandbox fingerprint=%q want=%q err=%v", got, want, err)
	}
	changed, err := store.SandboxCredentialFingerprint("sslcommerz", ProviderConfigureRequest{
		SSLCommerzPassword: "different-password",
	})
	if err != nil {
		t.Fatal(err)
	}
	if changed == got {
		t.Fatal("changed sandbox password retained the old acceptance fingerprint")
	}
	if _, err := store.SandboxCredentialFingerprint("sslcommerz", ProviderConfigureRequest{
		BKashAppSecret: "cross-provider-secret",
	}); err == nil {
		t.Fatal("cross-provider credential fields were accepted")
	}
}

func TestCredentialFingerprintsIncludeProviderEnvironmentAndSecretKey(t *testing.T) {
	set := testCredentialSet("sslcommerz", "sandbox")
	fingerprintKey := testProviderFingerprintKey()
	sandboxID, err := providerCredentialFingerprint(fingerprintKey, "sslcommerz", "sandbox", set)
	if err != nil {
		t.Fatal(err)
	}
	liveID, err := providerCredentialFingerprint(fingerprintKey, "sslcommerz", "live", set)
	if err != nil {
		t.Fatal(err)
	}
	bkashID, err := providerCredentialFingerprint(fingerprintKey, "bkash", "sandbox", testCredentialSet("bkash", "sandbox"))
	if err != nil {
		t.Fatal(err)
	}
	if sandboxID == liveID || sandboxID == bkashID || len(sandboxID) != 64 {
		t.Fatal("credential fingerprint must bind provider identity and environment")
	}
	otherMasterKey := deriveProviderFingerprintKey([]byte("abcdef0123456789abcdef0123456789"))
	otherID, err := providerCredentialFingerprint(otherMasterKey[:], "sslcommerz", "sandbox", set)
	if err != nil {
		t.Fatal(err)
	}
	if sandboxID == otherID {
		t.Fatal("order credential fingerprint must be keyed and must not permit offline guessing without the separate broker key")
	}
}

func TestLiveSSLCOMMERZFilterMustMatchAcceptedSandboxFilter(t *testing.T) {
	old := testProviderRecord(t, "sslcommerz", "sandbox")
	old.SandboxCredentials.SSLCommerzMultiCardName = "mobilebank"
	fingerprint, err := providerCredentialFingerprint(testProviderFingerprintKey(), "sslcommerz", "sandbox", old.SandboxCredentials)
	if err != nil { t.Fatal(err) }
	old.SandboxCredentialDigest = fingerprint
	old.CredentialVersions[fingerprint] = ProviderCredentialVersion{
		Mode: "sandbox", Credential: old.SandboxCredentials, CreatedAt: time.Now().UTC(),
	}
	next := old
	next.Mode = "live"
	next.LiveCredentials.SSLCommerzMultiCardName = ""
	if err := validateProviderActivationTransition(testProviderFingerprintKey(), true, old, next, true, "sslcommerz"); err == nil {
		t.Fatal("live channel filter different from the sandbox-accepted filter was allowed")
	}
	next.LiveCredentials.SSLCommerzMultiCardName = "mobilebank"
	if err := validateProviderActivationTransition(testProviderFingerprintKey(), true, old, next, true, "sslcommerz"); err != nil {
		t.Fatalf("matching live channel filter was rejected: %v", err)
	}
}

func TestLiveProviderEnableRequiresPreviouslyAcceptedSandbox(t *testing.T) {
	acceptedSandbox := testProviderRecord(t, "sslcommerz", "sandbox")
	liveRecord := acceptedSandbox
	liveRecord.Mode = "live"
	tests := []struct {
		name      string
		exists    bool
		old       ProviderCredentialRecord
		next      ProviderCredentialRecord
		enable    bool
		wantError bool
	}{
		{name: "first-time live blocked", exists: false, next: liveRecord, enable: true, wantError: true},
		{name: "accepted sandbox can transition to separate live credentials", exists: true, old: acceptedSandbox, next: liveRecord, enable: true, wantError: false},
		{name: "accepted live provider can be revalidated", exists: true, old: liveRecord, next: liveRecord, enable: true, wantError: false},
		{name: "live provider can always be disabled", exists: true, old: ProviderCredentialRecord{Mode: "live"}, next: liveRecord, enable: false, wantError: false},
		{name: "sandbox acceptance missing", exists: true, old: ProviderCredentialRecord{Mode: "sandbox"}, next: liveRecord, enable: true, wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateProviderActivationTransition(testProviderFingerprintKey(), test.exists, test.old, test.next, test.enable, "sslcommerz")
			if (err != nil) != test.wantError {
				t.Fatalf("transition error=%v wantError=%v", err, test.wantError)
			}
		})
	}
}

func TestOrderStoresImmutableProviderCredentialVersionForCallbacksAndRefunds(t *testing.T) {
	dir := privateProviderConfigTestDir(t)
	store, err := OpenStore(filepath.Join(dir, "orders.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	providerRecord := testProviderRecord(t, "sslcommerz", "live")
	sandboxID, err := providerCredentialFingerprint(testProviderFingerprintKey(), "sslcommerz", "sandbox", providerRecord.SandboxCredentials)
	if err != nil {
		t.Fatal(err)
	}
	request := CreateOrderRequest{
		OrderID: strings.Repeat("a", 32), Provider: "sslcommerz", Plan: "wifi-1h",
		AmountMinor: 5000, Currency: "BDT",
		VoucherSpec: VoucherSpec{Name: "1 Hour", DurationMinutes: 60, MaxDevices: 1},
		ProviderMode: "sandbox", ProviderCredentialID: sandboxID,
	}
	order, _, err := store.CreateOrder("site-a", request)
	if err != nil {
		t.Fatal(err)
	}
	if order.ProviderMode != "sandbox" || order.ProviderCredentialID != sandboxID {
		t.Fatalf("order did not capture immutable provider credential version: %#v", order)
	}
	byTransaction, err := store.GetOrderByProviderTransaction("sslcommerz", order.TransactionID)
	if err != nil {
		t.Fatal(err)
	}
	if byTransaction.ProviderMode != "sandbox" || byTransaction.ProviderCredentialID != sandboxID {
		t.Fatal("provider transaction lookup did not retain the original credential version")
	}

	// A retry with an otherwise identical order request still returns the
	// original order even if the broker's currently active environment changed.
	request.ProviderMode = "live"
	request.ProviderCredentialID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	retried, _, err := store.CreateOrder("site-a", request)
	if err != nil {
		t.Fatal(err)
	}
	if retried.ProviderMode != "sandbox" || retried.ProviderCredentialID != sandboxID {
		t.Fatal("idempotent order retry overwrote its original credential version")
	}
}

func TestProviderCredentialSetsRejectCrossProviderFields(t *testing.T) {
	if err := validateProviderCredentialSet("sslcommerz", ProviderCredentialSet{
		SSLCommerzStoreID: "store", SSLCommerzPassword: "password", BKashAppSecret: "unexpected",
	}); err == nil {
		t.Fatal("SSLCOMMERZ credential set accepted bKash secret fields")
	}
	if err := validateProviderCredentialSet("bkash", ProviderCredentialSet{
		BKashUsername: "user", BKashPassword: "password", BKashAppKey: "key", BKashAppSecret: "secret",
		SSLCommerzStoreID: "unexpected",
	}); err == nil {
		t.Fatal("bKash credential set accepted SSLCOMMERZ fields")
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
	dir := privateProviderConfigTestDir(t)
	keyPath := filepath.Join(dir, "provider-config.key")
	writeProviderConfigTestKey(t, keyPath, []byte("0123456789abcdef0123456789abcdef"), 0644)
	if _, err := OpenProviderConfigStore(filepath.Join(dir, "providers.enc"), keyPath); err == nil {
		t.Fatal("provider credential key with group/world permissions was accepted")
	}
}

func TestProviderConfigStoreRejectsInsecureStoreDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "provider-config")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	keyDir := privateProviderConfigTestDir(t)
	keyPath := filepath.Join(keyDir, "provider-config.key")
	writeProviderConfigTestKey(t, keyPath, []byte("0123456789abcdef0123456789abcdef"), 0600)
	if _, err := OpenProviderConfigStore(filepath.Join(dir, "providers.enc"), keyPath); err == nil {
		t.Fatal("provider configuration in a group/world accessible directory was accepted")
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

func TestSandboxAcceptanceRequiresAndRecordsAProviderVerifiedOrder(t *testing.T) {
	dir := privateProviderConfigTestDir(t)
	keyPath := filepath.Join(dir, "key")
	writeProviderConfigTestKey(t, keyPath, []byte("0123456789abcdef0123456789abcdef"), 0600)
	providerConfigs, err := OpenProviderConfigStore(filepath.Join(dir, "providers.enc"), keyPath)
	if err != nil {
		t.Fatal(err)
	}
	record := testProviderRecord(t, "sslcommerz", "sandbox")
	record.Enabled = false
	record.SandboxTestAccepted = false
	record.SandboxCredentialDigest = ""
	record.SandboxProofOrderID = ""
	providerConfigs.records["sslcommerz"] = record
	if err := providerConfigs.persistLockedWith(record, "sslcommerz"); err != nil {
		t.Fatal(err)
	}
	credentialID, err := providerCredentialFingerprint(providerConfigs.fingerprintKey[:], "sslcommerz", "sandbox", record.SandboxCredentials)
	if err != nil {
		t.Fatal(err)
	}

	orderStore, err := OpenStore(filepath.Join(dir, "orders.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer orderStore.Close()
	orderRequest := CreateOrderRequest{
		OrderID: strings.Repeat("a", 32), Provider: "sslcommerz", ProviderMode: "sandbox",
		ProviderCredentialID: credentialID, Plan: "sandbox-verification", AmountMinor: 1000,
		Currency: "BDT", VoucherSpec: VoucherSpec{DurationMinutes: 10, MaxDevices: 1},
	}
	order, _, err := orderStore.CreateOrder("site-a", orderRequest)
	if err != nil {
		t.Fatal(err)
	}
	if err := orderStore.ApplyValidation(ProviderValidation{
		Provider: "sslcommerz", TranID: order.TransactionID, AmountMinor: order.AmountMinor,
		Currency: "BDT", Status: "VALID", ValID: "sandbox-provider-validation",
	}); err != nil {
		t.Fatal(err)
	}

	key := []byte(strings.Repeat("s", 32))
	server, err := NewServer(Config{
		ListenAddr: "127.0.0.1:0", PublicURL: "https://pay.example.test",
		SiteKeys: map[string][]byte{"site-a": key},
		SiteReturnURLs: map[string]string{"site-a": "http://192.168.254.1:7891/payment/return"},
		ProviderConfigs: providerConfigs,
	}, orderStore)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"mode":"sandbox","enabled":false,"sandbox_test_accepted":true}`)
	path := "/v1/sites/site-a/admin/providers/sslcommerz"
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, signedRequest(t, key, http.MethodPost, path, body))
	if recorder.Code != http.StatusOK {
		t.Fatalf("verified sandbox acceptance status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	statuses := providerConfigs.Statuses()
	var sslStatus *ProviderConfigStatus
	for i := range statuses {
		if statuses[i].Provider == "sslcommerz" {
			sslStatus = &statuses[i]
			break
		}
	}
	if sslStatus == nil || !sslStatus.SandboxTestAccepted || sslStatus.Enabled {
		t.Fatalf("provider did not record proof-bound sandbox acceptance safely: %#v", statuses)
	}
	stored := providerConfigs.Records()["sslcommerz"]
	if stored.SandboxProofOrderID != order.ID || stored.SandboxCredentialDigest != credentialID {
		t.Fatalf("sandbox acceptance was not bound to exact order and credentials: %#v", stored)
	}
}

func TestSandboxAcceptanceCannotBeSelfAttestedWithoutVerifiedProviderOrder(t *testing.T) {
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
	key := []byte(strings.Repeat("v", 32))
	server, err := NewServer(Config{
		ListenAddr: "127.0.0.1:0", PublicURL: "https://pay.example.test",
		SiteKeys: map[string][]byte{"site-a": key},
		SiteReturnURLs: map[string]string{"site-a": "http://192.168.254.1:7891/payment/return"},
		ProviderConfigs: providerConfigs,
	}, orderStore)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"mode":"sandbox","enabled":true,"sandbox_test_accepted":true,"sslcommerz_store_id":"store-sandbox","sslcommerz_store_password":"password-sandbox"}`)
	path := "/v1/sites/site-a/admin/providers/sslcommerz"
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, signedRequest(t, key, http.MethodPost, path, body))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("self-attested sandbox acceptance status=%d want 400 body=%s", recorder.Code, recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), "store-sandbox") || strings.Contains(recorder.Body.String(), "password-sandbox") {
		t.Fatal("sandbox acceptance failure disclosed merchant credentials")
	}
	if statuses := providerConfigs.Statuses(); func() bool {
		for _, status := range statuses {
			if status.Provider == "sslcommerz" {
				return status.SandboxTestAccepted
			}
		}
		return true
	}() {
		t.Fatalf("sandbox acceptance was stored without verified order evidence: %#v", statuses)
	}
}

func TestStoreFindsOnlyProviderVerifiedSandboxOrdersBoundToCredentialVersion(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "orders.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	credentialID := strings.Repeat("d", 64)
	request := CreateOrderRequest{
		OrderID: strings.Repeat("c", 32), Provider: "sslcommerz", ProviderMode: "sandbox",
		ProviderCredentialID: credentialID, Plan: "sandbox-test", AmountMinor: 1000,
		Currency: "BDT", VoucherSpec: VoucherSpec{DurationMinutes: 10, MaxDevices: 1},
	}
	order, _, err := store.CreateOrder("site-a", request)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.FindVerifiedSandboxOrder("sslcommerz", credentialID); ok {
		t.Fatal("pending sandbox order was accepted as proof")
	}
	if err := store.ApplyValidation(ProviderValidation{
		Provider: "sslcommerz", TranID: order.TransactionID, AmountMinor: order.AmountMinor,
		Currency: "BDT", Status: "VALID", ValID: "verified-sandbox-validation",
	}); err != nil {
		t.Fatal(err)
	}
	proof, ok := store.FindVerifiedSandboxOrder("sslcommerz", credentialID)
	if !ok || proof.ID != order.ID {
		t.Fatalf("verified sandbox order not found: order=%#v found=%v", proof, ok)
	}
	if !store.HasVerifiedSandboxOrder("sslcommerz", order.ID, credentialID) {
		t.Fatal("exact verified sandbox order was not accepted")
	}
	if store.HasVerifiedSandboxOrder("bkash", order.ID, credentialID) ||
		store.HasVerifiedSandboxOrder("sslcommerz", order.ID, strings.Repeat("e", 64)) {
		t.Fatal("sandbox proof crossed provider or credential-version boundary")
	}
	if err := store.mutate(order.ID, func(current *Order) error {
		current.RefundStatus = "processing"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if store.HasVerifiedSandboxOrder("sslcommerz", order.ID, credentialID) {
		t.Fatal("refunded or refund-pending sandbox transaction remained valid acceptance evidence")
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
	if strings.Contains(signed.Body.String(), "store_password") || strings.Contains(signed.Body.String(), "app_secret") ||
		strings.Contains(signed.Body.String(), "sandbox_credential_digest") {
		t.Fatal("provider status endpoint disclosed credential fields or private fingerprint")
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
	body := []byte(`{"mode":"live","enabled":true,"sslcommerz_store_id":"submitted-private-id","sslcommerz_store_password":"submitted-private-password"}`)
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


func TestPortPosAndAamarPayCredentialSetsAreIsolatedAndVersionBound(t *testing.T) {
	key := []byte("provider-fingerprint-test-key-32-bytes!!")
	for _, provider := range []string{"portpos", "aamarpay"} {
		t.Run(provider, func(t *testing.T) {
			base := testCredentialSet(provider, "sandbox")
			if err := validateProviderCredentialSet(provider, base); err != nil {
				t.Fatalf("valid %s credential set rejected: %v", provider, err)
			}
			first, err := providerCredentialFingerprint(key, provider, "sandbox", base)
			if err != nil {
				t.Fatal(err)
			}
			live, err := providerCredentialFingerprint(key, provider, "live", base)
			if err != nil {
				t.Fatal(err)
			}
			if first == live {
				t.Fatal("sandbox and live credential versions produced the same fingerprint")
			}
			changed := base
			if provider == "portpos" {
				changed.PortPosSecretKey += "-rotated"
			} else {
				changed.AamarSignatureKey += "-rotated"
			}
			rotated, err := providerCredentialFingerprint(key, provider, "sandbox", changed)
			if err != nil {
				t.Fatal(err)
			}
			if first == rotated {
				t.Fatal("rotated merchant secret reused the previous credential fingerprint")
			}
			if _, err := newProviderFromCredentialSet(provider, "sandbox", base); err != nil {
				t.Fatalf("could not restore %s adapter from credential set: %v", provider, err)
			}
			foreign := base
			if provider == "portpos" {
				foreign.AamarStoreID = "other-store"
			} else {
				foreign.PortPosAppKey = "other-app"
			}
			if err := validateProviderCredentialSet(provider, foreign); err == nil {
				t.Fatal("cross-provider credential material was accepted")
			}
		})
	}
}


func TestSSLCommerzProviderStatusSeparatesEnvironmentInvoiceSettingsWithoutExposingRefer(t *testing.T) {
	record := testProviderRecord(t, "sslcommerz", "live")
	record.SandboxCredentials.SSLCommerzMultiCardName = "mobilebank"
	record.SandboxCredentials.SSLCommerzCheckoutMode = "invoice"
	record.SandboxCredentials.SSLCommerzInvoiceRefer = "SANDBOXREF123"
	record.SandboxCredentials.SSLCommerzBanglaQREnabled = true
	record.LiveCredentials.SSLCommerzMultiCardName = ""
	record.LiveCredentials.SSLCommerzCheckoutMode = "hosted"
	record.LiveCredentials.SSLCommerzInvoiceRefer = "LIVEREF456"
	record.LiveCredentials.SSLCommerzBanglaQREnabled = false

	status := providerStatus(testProviderFingerprintKey(), "sslcommerz", record)
	if status.SSLCommerzSandboxCheckoutMode != "invoice" ||
		status.SSLCommerzSandboxMultiCardName != "mobilebank" ||
		!status.SSLCommerzSandboxInvoiceReferConfigured ||
		!status.SSLCommerzSandboxBanglaQREnabled {
		t.Fatalf("sandbox invoice options were not projected independently: %#v", status)
	}
	if status.SSLCommerzLiveCheckoutMode != "hosted" ||
		status.SSLCommerzLiveMultiCardName != "" ||
		!status.SSLCommerzLiveInvoiceReferConfigured ||
		status.SSLCommerzLiveBanglaQREnabled {
		t.Fatalf("live invoice options were not projected independently: %#v", status)
	}
	if status.SSLCommerzCheckoutMode != "hosted" ||
		!status.SSLCommerzInvoiceReferConfigured ||
		status.SSLCommerzBanglaQREnabled {
		t.Fatalf("active environment summary does not match live settings: %#v", status)
	}
	data, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "SANDBOXREF123") || strings.Contains(string(data), "LIVEREF456") {
		t.Fatal("provider status response exposed a merchant-issued Invoice API refer")
	}
}
