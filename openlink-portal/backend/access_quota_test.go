package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAccessQuotaLimitUsesDecimalMegabytes(t *testing.T) {
	bytes, err := accessQuotaLimitBytes(25)
	if err != nil {
		t.Fatalf("convert MB allowance: %v", err)
	}
	if bytes != 25_000_000 {
		t.Fatalf("25 MB = %d bytes, want 25000000", bytes)
	}
	for _, value := range []int64{-1, maxAccessDataLimitMB + 1} {
		if _, err := accessQuotaLimitBytes(value); err == nil {
			t.Errorf("invalid MB allowance %d was accepted", value)
		}
	}
}

func TestAccessQuotaNamesAreScopedAndValidated(t *testing.T) {
	hash := strings.Repeat("a", 64)
	trial, err := nftTrialQuotaName(hash)
	if err != nil || trial != "olt_"+hash {
		t.Fatalf("trial quota name = %q, err=%v", trial, err)
	}
	pass, err := nftProviderPassQuotaName(hash, 123456789)
	if err != nil || pass != "olp_"+hash+"_123456789" {
		t.Fatalf("provider-pass quota name = %q, err=%v", pass, err)
	}
	for _, name := range []string{
		"olt_bad",
		"olp_" + hash,
		"olp_" + hash + "_0",
		"olq_0",
		"unrelated_1",
	} {
		if err := validateOpenLinkQuotaName(name); err == nil {
			t.Errorf("invalid OpenLink quota name %q was accepted", name)
		}
	}
}

func TestValidateAccessQuotaClaim(t *testing.T) {
	if err := validateAccessQuotaClaim(AccessQuotaClaim{}); err != nil {
		t.Fatalf("unlimited claim should be valid: %v", err)
	}
	if err := validateAccessQuotaClaim(AccessQuotaClaim{MAC: "02:00:00:00:00:10"}); err != nil {
		t.Fatalf("unlimited claim with a valid device MAC alias should be valid: %v", err)
	}
	if err := validateAccessQuotaClaim(AccessQuotaClaim{MAC: "00:11"}); err == nil {
		t.Fatal("unlimited claim with an invalid device MAC alias was accepted")
	}

	hash := strings.Repeat("b", 64)
	valid := AccessQuotaClaim{
		DataLimitMB:  25,
		IP:           "192.0.2.10",
		MAC:          "02:00:00:00:00:10",
		SessionToken: "valid-token-123",
		QuotaName:    "olt_" + hash,
	}
	if err := validateAccessQuotaClaim(valid); err != nil {
		t.Fatalf("valid active claim rejected: %v", err)
	}

	badCases := []struct {
		name  string
		claim AccessQuotaClaim
	}{
		{name: "negative limit", claim: AccessQuotaClaim{DataLimitMB: -1}},
		{name: "usage exceeds limit", claim: AccessQuotaClaim{
			DataLimitMB: 1, DataUsedBytes: 1_000_001,
		}},
		{name: "wrong quota prefix", claim: AccessQuotaClaim{
			DataLimitMB: 1, IP: valid.IP, MAC: valid.MAC,
			SessionToken: valid.SessionToken, QuotaName: "olq_2",
		}},
		{name: "invalid IP", claim: AccessQuotaClaim{
			DataLimitMB: 1, IP: "not-an-ip", MAC: valid.MAC,
			SessionToken: valid.SessionToken, QuotaName: valid.QuotaName,
		}},
		{name: "invalid MAC", claim: AccessQuotaClaim{
			DataLimitMB: 1, IP: valid.IP, MAC: "00:11",
			SessionToken: valid.SessionToken, QuotaName: valid.QuotaName,
		}},
		{name: "invalid token", claim: AccessQuotaClaim{
			DataLimitMB: 1, IP: valid.IP, MAC: valid.MAC,
			SessionToken: "null", QuotaName: valid.QuotaName,
		}},
		{name: "partial inactive binding", claim: AccessQuotaClaim{
			DataLimitMB: 1, DataUsedBytes: 10, IP: valid.IP,
		}},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateAccessQuotaClaim(tc.claim); err == nil {
				t.Fatal("invalid claim was accepted")
			}
		})
	}
}

func TestBuildNftQuotaBootstrapSharesUploadAndDownloadCounterForAccess(t *testing.T) {
	hash := strings.Repeat("c", 64)
	trialName, _ := nftTrialQuotaName(hash)
	passName, _ := nftProviderPassQuotaName(hash, 987654321)
	commands, err := buildNftQuotaBootstrapWithAccess(
		nil,
		[]nftAccessQuota{
			{Name: trialName, LimitBytes: 25_000_000, UsedBytes: 1000, IP: "192.0.2.10"},
			{Name: passName, LimitBytes: 50_000_000, UsedBytes: 2000, IP: "192.0.2.11"},
		},
		"br-voucher",
	)
	if err != nil {
		t.Fatalf("build identity quota rules: %v", err)
	}

	required := []string{
		"add quota inet openlink_quota " + trialName + " { until 25000000 bytes used 1000 bytes; }",
		"add quota inet openlink_quota " + passName + " { until 50000000 bytes used 2000 bytes; }",
		"192.0.2.10 : \"" + trialName + "\"",
		"192.0.2.11 : \"" + passName + "\"",
		"ip saddr map @client_quota",
		"ip daddr map @client_quota",
	}
	for _, fragment := range required {
		if !strings.Contains(commands, fragment) {
			t.Errorf("generated ruleset missing %q:\n%s", fragment, commands)
		}
	}
	if strings.Count(commands, "add quota inet openlink_quota ") != 2 {
		t.Fatalf("expected exactly two independent identity counters:\n%s", commands)
	}
}

func TestInitializeAccessQuotaRuntimeDoesNothingWithoutActiveLimitedSessions(t *testing.T) {
	isolateFreeTrialDatabase(t)
	isolateProviderPassDatabase(t)
	if err := initializeAccessQuotaRuntime(); err != nil {
		t.Fatalf("empty access quota startup should not require a guest interface: %v", err)
	}
}

func accessQuotaRuntimeResponses(name string, limit, used uint64) []nftFakeResponse {
	quotaList := []byte(fmt.Sprintf(
		`{"nftables":[{"quota":{"family":"inet","table":"openlink_quota","name":%q,"bytes":%d,"used":%d,"inv":false}}]}`,
		name, limit, used,
	))
	tableList := []byte(`{"nftables":[{"table":{"family":"inet","name":"openlink_quota"}}]}`)
	return []nftFakeResponse{
		{output: tableList},
		{output: []byte(`{"nftables":[]}`)},
		{output: nil}, // add quota command
		{output: tableList},
		{output: quotaList},
	}
}

func TestEnsureAccessQuotaCreatesMissingCounterWithoutResettingOtherObjects(t *testing.T) {
	name := "olt_" + strings.Repeat("d", 64)
	fake := &nftFakeRunner{responses: accessQuotaRuntimeResponses(name, 25_000_000, 4096)}
	runtime := newNftRuntimeWithRunner(fake)
	if err := runtime.ensureAccessQuota(context.Background(), "br-voucher", name, 25_000_000, 0); err != nil {
		t.Fatalf("ensure access quota: %v", err)
	}
	if len(fake.calls) != 5 {
		t.Fatalf("got %d nft calls, want inspect/add/verify sequence of 5", len(fake.calls))
	}
	if !strings.Contains(string(fake.calls[2].input),
		"add quota inet openlink_quota "+name+" { until 25000000 bytes used 0 bytes; }") {
		t.Fatalf("missing access quota creation command: %s", fake.calls[2].input)
	}
}

func TestEnsureAccessQuotaRefusesToResetExistingCounter(t *testing.T) {
	name := "olp_" + strings.Repeat("e", 64) + "_123456789"
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		{output: []byte(`{"nftables":[{"table":{"family":"inet","name":"openlink_quota"}}]}`)},
		{output: []byte(fmt.Sprintf(
			`{"nftables":[{"quota":{"family":"inet","table":"openlink_quota","name":%q,"bytes":50000000,"used":123456,"inv":false}}]}`,
			name,
		))},
	}}
	err := newNftRuntimeWithRunner(fake).ensureAccessQuota(
		context.Background(), "br-voucher", name, 50_000_000, 0,
	)
	if err != nil {
		t.Fatalf("existing matching quota should be kept: %v", err)
	}
	if len(fake.calls) != 2 {
		t.Fatalf("existing counter must not be recreated; got %d calls", len(fake.calls))
	}
}

func TestEnsureAccessQuotaRejectsLimitMismatch(t *testing.T) {
	name := "olt_" + strings.Repeat("f", 64)
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		{output: []byte(`{"nftables":[{"table":{"family":"inet","name":"openlink_quota"}}]}`)},
		{output: []byte(fmt.Sprintf(
			`{"nftables":[{"quota":{"family":"inet","table":"openlink_quota","name":%q,"bytes":10000000,"used":1000,"inv":false}}]}`,
			name,
		))},
	}}
	err := newNftRuntimeWithRunner(fake).ensureAccessQuota(
		context.Background(), "br-voucher", name, 25_000_000, 0,
	)
	if err == nil || !strings.Contains(err.Error(), "refusing to reset") {
		t.Fatalf("got %v, want fail-closed limit mismatch", err)
	}
	if len(fake.calls) != 2 {
		t.Fatalf("mismatched quota must not be modified; got %d calls", len(fake.calls))
	}
}

func TestAccessQuotaClientMappingUsesSharedMapAndSet(t *testing.T) {
	name := "olt_" + strings.Repeat("1", 64)
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		{output: []byte(`{"nftables":[{"table":{"family":"inet","name":"openlink_quota"}}]}`)},
		{output: []byte(fmt.Sprintf(
			`{"nftables":[{"quota":{"family":"inet","table":"openlink_quota","name":%q,"bytes":25000000,"used":0,"inv":false}}]}`,
			name,
		))},
		{output: nil},
	}}
	runtime := newNftRuntimeWithRunner(fake)
	if err := runtime.addClientMappingForQuota(context.Background(), "192.0.2.10", name); err != nil {
		t.Fatalf("add identity mapping: %v", err)
	}
	if len(fake.calls) != 3 {
		t.Fatalf("got %d nft calls, want inspect and one mapping transaction", len(fake.calls))
	}
	mapping := string(fake.calls[2].input)
	for _, expected := range []string{
		"192.0.2.10 : \"" + name + "\"",
		"add element inet openlink_quota clients { 192.0.2.10 }",
	} {
		if !strings.Contains(mapping, expected) {
			t.Errorf("mapping script missing %q: %s", expected, mapping)
		}
	}
}

func TestDeleteAccessQuotaRejectsVoucherNames(t *testing.T) {
	fake := &nftFakeRunner{responses: []nftFakeResponse{{output: nil}}}
	err := newNftRuntimeWithRunner(fake).deleteAccessQuota(context.Background(), "olq_42")
	if err == nil {
		t.Fatal("access quota deletion must reject voucher quota names")
	}
	if len(fake.calls) != 0 {
		t.Fatal("invalid quota deletion executed nft")
	}
}

func accessQuotaDeauthResponses(name string, used uint64, removeErr, deleteErr error) []nftFakeResponse {
	tableList := []byte(`{"nftables":[{"table":{"family":"inet","name":"openlink_quota"}}]}`)
	quotaList := []byte(fmt.Sprintf(
		`{"nftables":[{"quota":{"family":"inet","table":"openlink_quota","name":%q,"bytes":25000000,"used":%d,"inv":false}}]}`,
		name, used,
	))
	return []nftFakeResponse{
		{output: tableList},
		{output: quotaList},
		{output: testNftClientQuotaMap(name, "192.0.2.10")},
		{output: nil, err: removeErr},
		{output: nil, err: deleteErr},
	}
}

func seedFreeTrialAccessQuotaClaim(t *testing.T, claim FreeTrialClaim) {
	t.Helper()
	dataMutex.Lock()
	defer dataMutex.Unlock()
	freeTrialClaimsCache = []FreeTrialClaim{claim}
	if err := saveFreeTrialClaimsLocked(); err != nil {
		t.Fatalf("seed Free Trial claim database: %v", err)
	}
}

func readFreeTrialAccessQuotaClaim(t *testing.T) FreeTrialClaim {
	t.Helper()
	dataMutex.RLock()
	defer dataMutex.RUnlock()
	if len(freeTrialClaimsCache) != 1 {
		t.Fatalf("Free Trial claim count = %d, want 1", len(freeTrialClaimsCache))
	}
	return freeTrialClaimsCache[0]
}

func loadPersistedFreeTrialAccessQuotaClaim(t *testing.T) FreeTrialClaim {
	t.Helper()
	loaded, err := loadFreeTrialClaims(freeTrialClaimsPath)
	if err != nil {
		t.Fatalf("reload Free Trial claim database: %v", err)
	}
	if len(loaded) != 1 {
		t.Fatalf("persisted Free Trial claim count = %d, want 1", len(loaded))
	}
	return loaded[0]
}

func newActiveTrialQuotaClaim() FreeTrialClaim {
	hash := strings.Repeat("a", 64)
	return FreeTrialClaim{
		DeviceHash: hash,
		ClaimedAt:  time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC),
		AccessQuotaClaim: AccessQuotaClaim{
			DataLimitMB:   25,
			DataUsedBytes: 100,
			IP:            "192.0.2.10",
			MAC:           "02:00:00:00:00:10",
			SessionToken:  "valid-session-token",
			QuotaName:     "olt_" + hash,
		},
	}
}

func assertTrialClaimStillActive(t *testing.T, claim FreeTrialClaim) {
	t.Helper()
	if claim.IP != "192.0.2.10" || claim.MAC != "02:00:00:00:00:10" ||
		claim.SessionToken != "valid-session-token" ||
		claim.QuotaName != "olt_"+strings.Repeat("a", 64) {
		t.Fatalf("active session binding was lost after failed cleanup: %#v", claim.AccessQuotaClaim)
	}
}

func TestFinalizeAccessNDSDeauthKeepsBindingWhenMappingRemovalFails(t *testing.T) {
	isolateFreeTrialDatabase(t)
	claim := newActiveTrialQuotaClaim()
	seedFreeTrialAccessQuotaClaim(t, claim)

	fake := &nftFakeRunner{responses: accessQuotaDeauthResponses(
		claim.QuotaName, 12345, errors.New("simulated mapping removal failure"), nil,
	)}
	err := finalizeAccessNDSDeauth(claim.SessionToken, newNftRuntimeWithRunner(fake))
	if err == nil || !strings.Contains(err.Error(), "remove access quota mapping") {
		t.Fatalf("got %v, want mapping removal error", err)
	}
	if len(fake.calls) != 4 {
		t.Fatalf("got %d nft calls, want inspect + quota list + ownership lookup + mapping removal", len(fake.calls))
	}

	cached := readFreeTrialAccessQuotaClaim(t)
	persisted := loadPersistedFreeTrialAccessQuotaClaim(t)
	assertTrialClaimStillActive(t, cached)
	assertTrialClaimStillActive(t, persisted)
	if cached.DataUsedBytes != 100 || persisted.DataUsedBytes != 100 {
		t.Fatalf("failed cleanup unexpectedly persisted usage: cached=%d disk=%d",
			cached.DataUsedBytes, persisted.DataUsedBytes)
	}
}

func TestFinalizeAccessNDSDeauthKeepsBindingWhenQuotaDeletionFailsAndCanRetry(t *testing.T) {
	isolateFreeTrialDatabase(t)
	claim := newActiveTrialQuotaClaim()
	seedFreeTrialAccessQuotaClaim(t, claim)

	failed := &nftFakeRunner{responses: accessQuotaDeauthResponses(
		claim.QuotaName, 12345, nil, errors.New("simulated quota deletion failure"),
	)}
	err := finalizeAccessNDSDeauth(claim.SessionToken, newNftRuntimeWithRunner(failed))
	if err == nil || !strings.Contains(err.Error(), "delete completed access quota") {
		t.Fatalf("got %v, want quota deletion error", err)
	}
	if len(failed.calls) != 5 {
		t.Fatalf("got %d nft calls, want inspect + list + ownership lookup + remove mapping + delete quota", len(failed.calls))
	}
	assertTrialClaimStillActive(t, readFreeTrialAccessQuotaClaim(t))
	assertTrialClaimStillActive(t, loadPersistedFreeTrialAccessQuotaClaim(t))

	// The callback can be safely retried: destroying the already-removed map
	// entry is idempotent, and the still-persisted quota name identifies cleanup.
	retry := &nftFakeRunner{responses: accessQuotaDeauthResponses(
		claim.QuotaName, 12345, nil, nil,
	)}
	if err := finalizeAccessNDSDeauth(claim.SessionToken, newNftRuntimeWithRunner(retry)); err != nil {
		t.Fatalf("retry access quota cleanup: %v", err)
	}
	if len(retry.calls) != 5 {
		t.Fatalf("retry made %d nft calls, want 5", len(retry.calls))
	}

	cached := readFreeTrialAccessQuotaClaim(t)
	persisted := loadPersistedFreeTrialAccessQuotaClaim(t)
	for label, got := range map[string]FreeTrialClaim{"cache": cached, "disk": persisted} {
		if got.DataUsedBytes != 12345 {
			t.Errorf("%s usage = %d, want 12345", label, got.DataUsedBytes)
		}
		if got.IP != "" || got.MAC != "" || got.SessionToken != "" || got.QuotaName != "" {
			t.Errorf("%s session binding was not cleared: %#v", label, got.AccessQuotaClaim)
		}
	}
}

func TestFinalizeAccessNDSDeauthPersistsUsageAndClearsBindingAfterNftCleanup(t *testing.T) {
	isolateFreeTrialDatabase(t)
	claim := newActiveTrialQuotaClaim()
	seedFreeTrialAccessQuotaClaim(t, claim)

	fake := &nftFakeRunner{responses: accessQuotaDeauthResponses(
		claim.QuotaName, 54321, nil, nil,
	)}
	if err := finalizeAccessNDSDeauth(claim.SessionToken, newNftRuntimeWithRunner(fake)); err != nil {
		t.Fatalf("finalize access quota: %v", err)
	}
	if len(fake.calls) != 5 {
		t.Fatalf("got %d nft calls, want inspect + quota list + ownership lookup + mapping removal + quota deletion", len(fake.calls))
	}
	for label, got := range map[string]FreeTrialClaim{
		"cache": readFreeTrialAccessQuotaClaim(t),
		"disk":  loadPersistedFreeTrialAccessQuotaClaim(t),
	} {
		if got.DataUsedBytes != 54321 {
			t.Errorf("%s usage = %d, want 54321", label, got.DataUsedBytes)
		}
		if got.IP != "" || got.MAC != "" || got.SessionToken != "" || got.QuotaName != "" {
			t.Errorf("%s session binding not cleared: %#v", label, got.AccessQuotaClaim)
		}
	}
}

func TestUpdateAccessQuotaSessionBindingPersistsNewTrialAddress(t *testing.T) {
	isolateFreeTrialDatabase(t)
	hash := strings.Repeat("a", 64)
	quotaName, err := nftTrialQuotaName(hash)
	if err != nil {
		t.Fatal(err)
	}
	freeTrialClaimsCache = []FreeTrialClaim{{
		DeviceHash: hash,
		ClaimedAt:  time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC),
		AccessQuotaClaim: AccessQuotaClaim{
			DataLimitMB:  25,
			IP:           "192.0.2.10",
			MAC:          "02:00:00:00:00:10",
			SessionToken: "valid-token-123",
			QuotaName:    quotaName,
		},
	}}
	if err := saveFreeTrialClaimsLocked(); err != nil {
		t.Fatalf("save initial trial claim: %v", err)
	}

	oldIP, err := updateAccessQuotaSessionBinding("trial", 0, "valid-token-123", ndsClientInfo{
		Token: "valid-token-123",
		IP:    "192.0.2.20",
		MAC:   "02:00:00:00:00:10",
		State: ndsStateAuthenticated,
	})
	if err != nil {
		t.Fatalf("update trial session address: %v", err)
	}
	if oldIP != "192.0.2.10" {
		t.Fatalf("old IP = %q, want 192.0.2.10", oldIP)
	}
	if freeTrialClaimsCache[0].IP != "192.0.2.20" ||
		freeTrialClaimsCache[0].MAC != "02:00:00:00:00:10" ||
		freeTrialClaimsCache[0].QuotaName != quotaName ||
		freeTrialClaimsCache[0].DataLimitMB != 25 {
		t.Fatalf("trial quota binding changed unexpectedly: %#v", freeTrialClaimsCache[0].AccessQuotaClaim)
	}
	loaded, err := loadFreeTrialClaims(freeTrialClaimsPath)
	if err != nil || len(loaded) != 1 || loaded[0].IP != "192.0.2.20" {
		t.Fatalf("reloaded trial claim = %#v, err=%v", loaded, err)
	}
}

func TestUpdateAccessQuotaSessionBindingPersistsNewProviderPassAddress(t *testing.T) {
	isolateProviderPassDatabase(t)
	hash := strings.Repeat("b", 64)
	quotaName, err := nftProviderPassQuotaName(hash, 123456789)
	if err != nil {
		t.Fatal(err)
	}
	providerPassClaimsCache = []ProviderPassClaim{{
		DeviceHash: hash,
		ClaimedAt:  time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC),
		AccessQuotaClaim: AccessQuotaClaim{
			DataLimitMB:  50,
			IP:           "192.0.2.11",
			MAC:          "02:00:00:00:00:11",
			SessionToken: "valid-token-456",
			QuotaName:    quotaName,
		},
	}}
	if err := saveProviderPassClaimsLocked(); err != nil {
		t.Fatalf("save initial provider-pass claim: %v", err)
	}

	oldIP, err := updateAccessQuotaSessionBinding("provider-pass", 0, "valid-token-456", ndsClientInfo{
		Token: "valid-token-456",
		IP:    "192.0.2.21",
		MAC:   "02:00:00:00:00:11",
		State: ndsStateAuthenticated,
	})
	if err != nil {
		t.Fatalf("update Provider Pass session address: %v", err)
	}
	if oldIP != "192.0.2.11" {
		t.Fatalf("old IP = %q, want 192.0.2.11", oldIP)
	}
	loaded, err := loadProviderPassClaims(providerPassClaimsPath)
	if err != nil || len(loaded) != 1 || loaded[0].IP != "192.0.2.21" {
		t.Fatalf("reloaded Provider Pass claim = %#v, err=%v", loaded, err)
	}
}

func TestUpdateAccessQuotaSessionBindingRejectsUnverifiedClient(t *testing.T) {
	isolateFreeTrialDatabase(t)
	hash := strings.Repeat("c", 64)
	quotaName, _ := nftTrialQuotaName(hash)
	freeTrialClaimsCache = []FreeTrialClaim{{
		DeviceHash: hash,
		ClaimedAt:  time.Now().UTC(),
		AccessQuotaClaim: AccessQuotaClaim{
			DataLimitMB: 1, IP: "192.0.2.12", MAC: "02:00:00:00:00:12",
			SessionToken: "valid-token-789", QuotaName: quotaName,
		},
	}}
	_, err := updateAccessQuotaSessionBinding("trial", 0, "valid-token-789", ndsClientInfo{
		Token: "valid-token-789", IP: "192.0.2.22",
		MAC: "02:00:00:00:00:12", State: ndsStatePreauthenticated,
	})
	if err == nil {
		t.Fatal("preauthenticated OpenNDS client was allowed to update an active quota binding")
	}
	if freeTrialClaimsCache[0].IP != "192.0.2.12" {
		t.Fatalf("unverified client changed persisted IP: %s", freeTrialClaimsCache[0].IP)
	}
}
