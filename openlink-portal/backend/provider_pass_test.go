package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func isolateProviderPassDatabase(t *testing.T) {
	t.Helper()

	dataMutex.Lock()
	oldPath := providerPassClaimsPath
	oldClaims := providerPassClaimsCache

	providerPassClaimsPath = filepath.Join(t.TempDir(), "provider_pass_claims.json")
	providerPassClaimsCache = []ProviderPassClaim{}
	dataMutex.Unlock()

	t.Cleanup(func() {
		dataMutex.Lock()
		providerPassClaimsPath = oldPath
		providerPassClaimsCache = oldClaims
		dataMutex.Unlock()
	})
}

func providerPassTestHash(ch byte) string {
	return strings.Repeat(string(ch), 64)
}

func TestProviderPassClaimPersistsPrivatelyAndReloads(t *testing.T) {
	isolateProviderPassDatabase(t)

	now := time.Date(2026, 11, 23, 12, 30, 0, 0, time.Local)
	hash := providerPassTestHash('a')

	if err := claimProviderPassWithSession(hash, "daily", now, func() error {
		return nil
	}); err != nil {
		t.Fatalf("claim provider pass: %v", err)
	}

	info, err := os.Stat(providerPassClaimsPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Fatalf("claim database permissions = %04o, want 0600", got)
	}

	loaded, err := loadProviderPassClaims(providerPassClaimsPath)
	if err != nil {
		t.Fatalf("reload provider-pass claims: %v", err)
	}
	if len(loaded) != 1 || loaded[0].DeviceHash != hash {
		t.Fatalf("unexpected provider-pass claims: %#v", loaded)
	}
	if !loaded[0].ClaimedAt.Equal(now.UTC()) {
		t.Fatalf("stored timestamp = %v, want %v", loaded[0].ClaimedAt, now.UTC())
	}
}

func TestProviderPassRenewalPoliciesUseRouterLocalCalendar(t *testing.T) {
	location := time.FixedZone("router-local", 6*60*60)

	tests := []struct {
		name      string
		policy    string
		start     time.Time
		blockedAt time.Time
		allowedAt time.Time
	}{
		{
			name:      "once remains blocked",
			policy:    "once",
			start:     time.Date(2026, 11, 23, 12, 0, 0, 0, location),
			blockedAt: time.Date(2027, 11, 23, 12, 0, 0, 0, location),
		},
		{
			name:      "daily changes at local midnight",
			policy:    "daily",
			start:     time.Date(2026, 11, 23, 23, 30, 0, 0, location),
			blockedAt: time.Date(2026, 11, 23, 23, 45, 0, 0, location),
			allowedAt: time.Date(2026, 11, 24, 1, 30, 0, 0, location),
		},
		{
			name:      "monthly changes at local month boundary",
			policy:    "monthly",
			start:     time.Date(2026, 11, 30, 23, 30, 0, 0, location),
			blockedAt: time.Date(2026, 11, 30, 23, 45, 0, 0, location),
			allowedAt: time.Date(2026, 12, 1, 1, 30, 0, 0, location),
		},
		{
			name:      "yearly changes at local year boundary",
			policy:    "yearly",
			start:     time.Date(2026, 12, 31, 23, 30, 0, 0, location),
			blockedAt: time.Date(2026, 12, 31, 23, 45, 0, 0, location),
			allowedAt: time.Date(2027, 1, 1, 1, 30, 0, 0, location),
		},
	}

	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			isolateProviderPassDatabase(t)
			hash := providerPassTestHash(byte('b' + i))

			if err := claimProviderPassWithSession(hash, tc.policy, tc.start, func() error {
				return nil
			}); err != nil {
				t.Fatalf("initial claim: %v", err)
			}

			err := claimProviderPassWithSession(hash, tc.policy, tc.blockedAt, func() error {
				t.Fatal("authorization ran during a blocked renewal period")
				return nil
			})
			if !errors.Is(err, errProviderPassAlreadyClaimed) {
				t.Fatalf("got %v, want already-claimed error", err)
			}

			if !tc.allowedAt.IsZero() {
				if err := claimProviderPassWithSession(hash, tc.policy, tc.allowedAt, func() error {
					return nil
				}); err != nil {
					t.Fatalf("claim after renewal period: %v", err)
				}
				if len(providerPassClaimsCache) != 1 {
					t.Fatalf("got %d records, want one updated record", len(providerPassClaimsCache))
				}
				if !providerPassClaimsCache[0].ClaimedAt.Equal(tc.allowedAt.UTC()) {
					t.Fatalf("renewal timestamp was not updated: %v", providerPassClaimsCache[0].ClaimedAt)
				}
			}
		})
	}
}

func TestProviderPassAuthorizationFailureDoesNotConsumeClaim(t *testing.T) {
	isolateProviderPassDatabase(t)

	wantErr := errors.New("OpenNDS rejected provider pass")
	err := claimProviderPassWithSession(
		providerPassTestHash('d'),
		"daily",
		time.Now(),
		func() error { return wantErr },
	)
	if !errors.Is(err, wantErr) {
		t.Fatalf("got %v, want wrapped error %v", err, wantErr)
	}
	if len(providerPassClaimsCache) != 0 {
		t.Fatalf("failed authorization consumed a claim: %#v", providerPassClaimsCache)
	}
	if _, err := os.Stat(providerPassClaimsPath); !os.IsNotExist(err) {
		t.Fatalf("claim file should not exist after failed authorization; stat error: %v", err)
	}
}

func TestProviderPassConcurrentClaimAuthorizesOnlyOnce(t *testing.T) {
	isolateProviderPassDatabase(t)

	hash := providerPassTestHash('e')
	now := time.Now()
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

			err := claimProviderPassWithSession(hash, "once", now, func() error {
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

	if successes != 1 || authorizations != 1 {
		t.Fatalf("successes=%d authorizations=%d; want exactly one each", successes, authorizations)
	}
}

func TestProviderPassRejectsInvalidInputs(t *testing.T) {
	isolateProviderPassDatabase(t)

	tests := []struct {
		name   string
		hash   string
		policy string
		now    time.Time
		auth   func() error
	}{
		{"invalid hash", "bad", "once", time.Now(), func() error { return nil }},
		{"invalid policy", providerPassTestHash('i'), "weekly", time.Now(), func() error { return nil }},
		{"missing time", providerPassTestHash('j'), "once", time.Time{}, func() error { return nil }},
		{"missing callback", providerPassTestHash('k'), "once", time.Now(), nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := claimProviderPassWithSession(tc.hash, tc.policy, tc.now, tc.auth); err == nil {
				t.Fatal("invalid provider-pass claim was accepted")
			}
		})
	}

	for _, policy := range []string{"once", "daily", "monthly", "yearly"} {
		if !validProviderPassRenewalPolicy(policy) {
			t.Errorf("valid policy %q was rejected", policy)
		}
	}
	if validProviderPassRenewalPolicy("weekly") {
		t.Fatal("unsupported weekly renewal policy was accepted")
	}
}

func TestLoadProviderPassClaimsRejectsCorruptRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provider_pass_claims.json")
	hash := providerPassTestHash('l')

	cases := []struct {
		name string
		data string
	}{
		{"malformed JSON", `{`},
		{"null database", `null`},
		{"missing timestamp", `[{"device_hash":"` + hash + `"}]`},
		{"invalid hash", `[{"device_hash":"bad","claimed_at":"2026-11-23T00:00:00Z"}]`},
		{"duplicate identity", `[
			{"device_hash":"` + hash + `","claimed_at":"2026-11-23T00:00:00Z"},
			{"device_hash":"` + hash + `","claimed_at":"2026-11-23T01:00:00Z"}
		]`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := loadProviderPassClaims(path); err == nil {
				t.Fatal("invalid provider-pass database was accepted")
			}
		})
	}
}

func TestLoadMissingProviderPassDatabaseStartsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-created.json")
	claims, err := loadProviderPassClaims(path)
	if err != nil {
		t.Fatalf("missing provider-pass database should start empty: %v", err)
	}
	if len(claims) != 0 {
		t.Fatalf("got %d claims, want zero", len(claims))
	}
}

func TestProviderPassCustomRenewalIntervals(t *testing.T) {
	location := time.FixedZone("router-local", 6*60*60)
	jan31 := time.Date(2027, time.January, 31, 12, 0, 0, 0, location)
	feb28 := time.Date(2027, time.February, 28, 12, 0, 0, 0, location)
	leapDay := time.Date(2028, time.February, 29, 12, 0, 0, 0, location)
	leapYearAnniversary := time.Date(2029, time.February, 28, 12, 0, 0, 0, location)

	tests := []struct {
		name      string
		policy    string
		claimedAt time.Time
		blockedAt time.Time
		allowedAt time.Time
	}{
		{
			name:      "minutes",
			policy:    "interval:5:minutes",
			claimedAt: time.Date(2026, 11, 23, 12, 0, 0, 0, location),
			blockedAt: time.Date(2026, 11, 23, 12, 4, 59, 0, location),
			allowedAt: time.Date(2026, 11, 23, 12, 5, 0, 0, location),
		},
		{
			name:      "hours",
			policy:    "interval:2:hours",
			claimedAt: time.Date(2026, 11, 23, 12, 0, 0, 0, location),
			blockedAt: time.Date(2026, 11, 23, 13, 59, 59, 0, location),
			allowedAt: time.Date(2026, 11, 23, 14, 0, 0, 0, location),
		},
		{
			name:      "days",
			policy:    "interval:3:days",
			claimedAt: time.Date(2026, 11, 23, 12, 0, 0, 0, location),
			blockedAt: time.Date(2026, 11, 26, 11, 59, 59, 0, location),
			allowedAt: time.Date(2026, 11, 26, 12, 0, 0, 0, location),
		},
		{
			name:      "weeks",
			policy:    "interval:2:weeks",
			claimedAt: time.Date(2026, 11, 23, 12, 0, 0, 0, location),
			blockedAt: time.Date(2026, 12, 7, 11, 59, 59, 0, location),
			allowedAt: time.Date(2026, 12, 7, 12, 0, 0, 0, location),
		},
		{
			name:      "months clamp month end",
			policy:    "interval:1:months",
			claimedAt: jan31,
			blockedAt: feb28.Add(-time.Nanosecond),
			allowedAt: feb28,
		},
		{
			name:      "years clamp leap day anniversary",
			policy:    "interval:1:years",
			claimedAt: leapDay,
			blockedAt: leapYearAnniversary.Add(-time.Nanosecond),
			allowedAt: leapYearAnniversary,
		},
	}

	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			isolateProviderPassDatabase(t)
			hash := providerPassTestHash(byte('a' + i))

			if err := claimProviderPassWithSession(hash, tc.policy, tc.claimedAt, func() error {
				return nil
			}); err != nil {
				t.Fatalf("initial claim: %v", err)
			}

			err := claimProviderPassWithSession(hash, tc.policy, tc.blockedAt, func() error {
				t.Fatal("authorization ran before the configured renewal interval expired")
				return nil
			})
			if !errors.Is(err, errProviderPassAlreadyClaimed) {
				t.Fatalf("got %v, want already-claimed error", err)
			}

			if err := claimProviderPassWithSession(hash, tc.policy, tc.allowedAt, func() error {
				return nil
			}); err != nil {
				t.Fatalf("claim at renewal boundary: %v", err)
			}
			if len(providerPassClaimsCache) != 1 {
				t.Fatalf("got %d records, want one updated record", len(providerPassClaimsCache))
			}
			if !providerPassClaimsCache[0].ClaimedAt.Equal(tc.allowedAt.UTC()) {
				t.Fatalf("renewal timestamp = %v, want %v", providerPassClaimsCache[0].ClaimedAt, tc.allowedAt.UTC())
			}
		})
	}
}

func TestProviderPassRenewalPolicyFromSettings(t *testing.T) {
	cases := []struct {
		name   string
		values map[string]string
		want   string
		bad    bool
	}{
		{name: "missing legacy option defaults to once", values: map[string]string{}, want: "once"},
		{name: "legacy daily preserved", values: map[string]string{"provider_pass_renewal": "daily"}, want: "daily"},
		{name: "custom minutes", values: map[string]string{
			"provider_pass_renewal":          "interval",
			"provider_pass_renewal_interval": "15",
			"provider_pass_renewal_unit":     "minutes",
		}, want: "interval:15:minutes"},
		{name: "custom years", values: map[string]string{
			"provider_pass_renewal":          "interval",
			"provider_pass_renewal_interval": "2",
			"provider_pass_renewal_unit":     "years",
		}, want: "interval:2:years"},
		{name: "zero interval rejected", values: map[string]string{
			"provider_pass_renewal":          "interval",
			"provider_pass_renewal_interval": "0",
			"provider_pass_renewal_unit":     "days",
		}, bad: true},
		{name: "unsupported unit rejected", values: map[string]string{
			"provider_pass_renewal":          "interval",
			"provider_pass_renewal_interval": "1",
			"provider_pass_renewal_unit":     "fortnights",
		}, bad: true},
		{name: "too large interval rejected", values: map[string]string{
			"provider_pass_renewal":          "interval",
			"provider_pass_renewal_interval": "10001",
			"provider_pass_renewal_unit":     "days",
		}, bad: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := providerPassRenewalPolicyFromSettings(tc.values)
			if tc.bad {
				if err == nil {
					t.Fatalf("got policy %q, want validation error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("normalize policy: %v", err)
			}
			if got != tc.want {
				t.Fatalf("policy = %q, want %q", got, tc.want)
			}
		})
	}
}


func TestProviderPassPersistsClaimAndQuotaOnUnknownAuthorization(t *testing.T) {
	isolateProviderPassDatabase(t)

	now := time.Date(2026, 11, 29, 12, 30, 0, 0, time.Local)
	hash := providerPassTestHash('f')
	quotaName, err := nftProviderPassQuotaName(hash, now.UnixNano())
	if err != nil {
		t.Fatalf("build provider-pass quota name: %v", err)
	}
	quota := AccessQuotaClaim{
		DataLimitMB:  48,
		IP:           "192.0.2.45",
		MAC:          "02:00:00:00:00:45",
		SessionToken: "valid-token-123",
		QuotaName:    quotaName,
	}

	err = claimProviderPassWithAccessQuota(hash, "daily", now, func() (AccessQuotaClaim, error) {
		return quota, errNDSAuthOutcomeUnknown
	})
	if !errors.Is(err, errNDSAuthOutcomeUnknown) {
		t.Fatalf("got %v, want unresolved OpenNDS authorization error", err)
	}
	if len(providerPassClaimsCache) != 1 {
		t.Fatalf("pending Provider Pass claim was not reserved: %#v", providerPassClaimsCache)
	}
	stored := providerPassClaimsCache[0]
	if stored.DeviceHash != hash || stored.SessionToken != quota.SessionToken ||
		stored.IP != quota.IP || stored.MAC != quota.MAC ||
		stored.QuotaName != quota.QuotaName || stored.DataLimitMB != quota.DataLimitMB {
		t.Fatalf("pending Provider Pass quota binding was not persisted: %#v", stored)
	}
	loaded, err := loadProviderPassClaims(providerPassClaimsPath)
	if err != nil {
		t.Fatalf("reload pending Provider Pass claim: %v", err)
	}
	if len(loaded) != 1 || loaded[0].QuotaName != quotaName {
		t.Fatalf("pending Provider Pass claim did not survive reload: %#v", loaded)
	}
}
