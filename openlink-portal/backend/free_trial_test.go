package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func isolateFreeTrialDatabase(t *testing.T) {
	t.Helper()

	oldPath := freeTrialClaimsPath
	oldClaims := freeTrialClaimsCache

	freeTrialClaimsPath = filepath.Join(t.TempDir(), "free_trials.json")
	freeTrialClaimsCache = []FreeTrialClaim{}

	t.Cleanup(func() {
		freeTrialClaimsPath = oldPath
		freeTrialClaimsCache = oldClaims
	})
}

func trialTestHash(ch byte) string {
	return strings.Repeat(string(ch), 64)
}

func TestFreeTrialClaimPersistsAndReloads(t *testing.T) {
	isolateFreeTrialDatabase(t)

	hash := trialTestHash('a')
	if err := claimFreeTrialWithSession(hash, func() error { return nil }); err != nil {
		t.Fatalf("claim trial: %v", err)
	}

	loaded, err := loadFreeTrialClaims(freeTrialClaimsPath)
	if err != nil {
		t.Fatalf("reload claims: %v", err)
	}
	if len(loaded) != 1 || loaded[0].DeviceHash != hash || loaded[0].ClaimedAt.IsZero() {
		t.Fatalf("unexpected persisted claim: %#v", loaded)
	}

	if err := claimFreeTrialWithSession(hash, func() error {
		t.Fatal("authorization must not run for a duplicate claim")
		return nil
	}); err == nil {
		t.Fatal("duplicate browser claim was accepted")
	}
}

func TestFreeTrialAuthorizationFailureDoesNotConsumeClaim(t *testing.T) {
	isolateFreeTrialDatabase(t)

	wantErr := errors.New("openNDS rejected authorization")
	err := claimFreeTrialWithSession(trialTestHash('b'), func() error {
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("got %v, want wrapped error %v", err, wantErr)
	}
	if len(freeTrialClaimsCache) != 0 {
		t.Fatalf("failed authorization consumed a claim: %#v", freeTrialClaimsCache)
	}
	if _, err := os.Stat(freeTrialClaimsPath); !os.IsNotExist(err) {
		t.Fatalf("claim file should not exist after failed authorization; stat error: %v", err)
	}
}

func TestFreeTrialConcurrentClaimOnlyAuthorizesOnce(t *testing.T) {
	isolateFreeTrialDatabase(t)

	hash := trialTestHash('c')
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	authorizations := 0

	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start

			err := claimFreeTrialWithSession(hash, func() error {
				mu.Lock()
				authorizations++
				mu.Unlock()
				return nil
			})
			if err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}

	close(start)
	wg.Wait()

	if successes != 1 {
		t.Fatalf("got %d successful claims, want exactly 1", successes)
	}
	if authorizations != 1 {
		t.Fatalf("authorization ran %d times, want exactly 1", authorizations)
	}
}

func TestFreeTrialRejectsInvalidHashes(t *testing.T) {
	isolateFreeTrialDatabase(t)

	invalid := []string{
		"",
		"abc",
		strings.Repeat("z", 64),
		strings.Repeat("A", 64),
	}
	for _, hash := range invalid {
		if err := claimFreeTrialWithSession(hash, func() error { return nil }); err == nil {
			t.Errorf("accepted invalid hash %q", hash)
		}
	}
}

func TestLoadFreeTrialClaimsRejectsCorruptOrDuplicateRecords(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "free_trials.json")

	cases := []struct {
		name string
		data string
	}{
		{"malformed JSON", `{`},
		{"null database", `null`},
		{"missing timestamp", `[{"device_hash":"` + trialTestHash('d') + `"}]`},
		{"duplicate hash", `[
			{"device_hash":"` + trialTestHash('e') + `","claimed_at":"2026-11-22T00:00:00Z"},
			{"device_hash":"` + trialTestHash('e') + `","claimed_at":"2026-11-22T00:01:00Z"}
		]`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := loadFreeTrialClaims(path); err == nil {
				t.Fatal("expected invalid claim database to be rejected")
			}
		})
	}
}

func TestLoadMissingFreeTrialDatabaseStartsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-created.json")
	claims, err := loadFreeTrialClaims(path)
	if err != nil {
		t.Fatalf("missing database should initialize empty: %v", err)
	}
	if len(claims) != 0 {
		t.Fatalf("got %d claims, want zero", len(claims))
	}
}

func TestBuildNDSTrialAuthArgsPreservesConfiguredQuotas(t *testing.T) {
	hash := trialTestHash('a')
	limits := ndsAuthLimits{
		UploadRate:    128,
		DownloadRate:  512,
		UploadQuota:   1000,
		DownloadQuota: 2000,
	}

	args, err := buildNDSTrialAuthArgs("valid-token-123", 5, limits, hash)
	if err != nil {
		t.Fatalf("build trial auth args: %v", err)
	}

	if len(args) != 8 {
		t.Fatalf("got %d args, want 8: %#v", len(args), args)
	}
	if args[3] != "128" || args[4] != "512" {
		t.Fatalf("trial rates were not preserved: %#v", args)
	}
	if args[5] != "1000" || args[6] != "2000" {
		t.Fatalf("OpenNDS quotas were not preserved: %#v", args)
	}
	if args[7] != "olt1:"+hash {
		t.Fatalf("unexpected trial identity: %q", args[7])
	}
}

func TestBuildNDSTrialAuthArgsRejectsInvalidQuotas(t *testing.T) {
	tests := []struct {
		name   string
		upload int64
		down   int64
	}{
		{"negative upload quota", -1, 0},
		{"negative download quota", 0, -1},
		{"upload quota too large", 2147483648, 0},
		{"download quota too large", 0, 2147483648},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := buildNDSTrialAuthArgs(
				"valid-token-123",
				5,
				ndsAuthLimits{
					UploadQuota:   tc.upload,
					DownloadQuota: tc.down,
				},
				trialTestHash('b'),
			)
			if err == nil {
				t.Fatal("expected invalid quota to be rejected")
			}
		})
	}
}


func TestFreeTrialPersistsClaimAndQuotaOnUnknownAuthorization(t *testing.T) {
	isolateFreeTrialDatabase(t)

	hash := trialTestHash('f')
	quotaName, err := nftTrialQuotaName(hash)
	if err != nil {
		t.Fatalf("build trial quota name: %v", err)
	}
	quota := AccessQuotaClaim{
		DataLimitMB:  32,
		IP:           "192.0.2.44",
		MAC:          "02:00:00:00:00:44",
		SessionToken: "valid-token-123",
		QuotaName:    quotaName,
	}

	err = claimFreeTrialWithAccessQuota(hash, func() (AccessQuotaClaim, error) {
		return quota, errNDSAuthOutcomeUnknown
	})
	if !errors.Is(err, errNDSAuthOutcomeUnknown) {
		t.Fatalf("got %v, want unresolved OpenNDS authorization error", err)
	}
	if len(freeTrialClaimsCache) != 1 {
		t.Fatalf("pending claim was not reserved: %#v", freeTrialClaimsCache)
	}
	stored := freeTrialClaimsCache[0]
	if stored.DeviceHash != hash || stored.SessionToken != quota.SessionToken ||
		stored.IP != quota.IP || stored.MAC != quota.MAC ||
		stored.QuotaName != quota.QuotaName || stored.DataLimitMB != quota.DataLimitMB {
		t.Fatalf("pending trial quota binding was not persisted: %#v", stored)
	}
	loaded, err := loadFreeTrialClaims(freeTrialClaimsPath)
	if err != nil {
		t.Fatalf("reload pending trial claim: %v", err)
	}
	if len(loaded) != 1 || loaded[0].QuotaName != quotaName {
		t.Fatalf("pending trial claim did not survive reload: %#v", loaded)
	}
}

func TestFreeTrialReservesIdentityWhenUnknownAuthorizationHasNoDataQuota(t *testing.T) {
	isolateFreeTrialDatabase(t)

	hash := trialTestHash('g')
	err := claimFreeTrialWithSession(hash, func() error {
		return errNDSAuthOutcomeUnknown
	})
	if !errors.Is(err, errNDSAuthOutcomeUnknown) {
		t.Fatalf("got %v, want unresolved OpenNDS authorization error", err)
	}
	if len(freeTrialClaimsCache) != 1 || freeTrialClaimsCache[0].DeviceHash != hash {
		t.Fatalf("unknown no-quota trial was not reserved: %#v", freeTrialClaimsCache)
	}
	if freeTrialClaimsCache[0].SessionToken != "" || freeTrialClaimsCache[0].DataLimitMB != 0 {
		t.Fatalf("no-quota claim unexpectedly contains nft state: %#v", freeTrialClaimsCache[0])
	}
}
