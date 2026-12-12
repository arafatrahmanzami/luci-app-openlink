package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type providerPassHTTPFixture struct {
	handler       http.HandlerFunc
	deps          providerPassHandlerDeps
	settings      map[string]int64
	commands      [][]string
	authCalls     int
	resolveCalls  int
	sleepCalls    int
	deleted       []string
	renewalPolicy string
	policyErr     error
}

func newProviderPassHTTPTestHandler(
	t *testing.T,
	authOutput []byte,
	authError error,
) *providerPassHTTPFixture {
	t.Helper()
	isolateProviderPassDatabase(t)

	f := &providerPassHTTPFixture{
		settings: map[string]int64{
			"provider_pass_enabled":       1,
			"provider_pass_duration":      7,
			"provider_pass_upload_rate":   128,
			"provider_pass_download_rate": 256,
			"provider_pass_data_limit":    0,
		},
		renewalPolicy: "daily",
	}

	f.deps = providerPassHandlerDeps{
		readInteger: func(option string, _ int) (int64, error) {
			value, ok := f.settings[option]
			if !ok {
				return 0, errors.New("unexpected setting: " + option)
			}
			return value, nil
		},
		readPolicy: func() (string, error) {
			return f.renewalPolicy, f.policyErr
		},
		resolveFAS: func(id, remoteAddr string) (fasPortalSession, ndsClientInfo, error) {
			f.resolveCalls++
			if id == "" {
				return fasPortalSession{}, ndsClientInfo{}, errors.New("missing session ID")
			}
			if !strings.HasPrefix(remoteAddr, "192.0.2.10:") {
				return fasPortalSession{}, ndsClientInfo{}, errors.New("wrong source IP")
			}
			return fasPortalSession{
				RHID: strings.Repeat("d", 64),
			}, ndsClientInfo{
				Token: "valid-token-123",
				IP:    "192.0.2.10",
				MAC:   "02:00:00:00:00:10",
				State: ndsStatePreauthenticated,
			}, nil
		},
		resolveClientState: func(token string) (ndsClientInfo, error) {
			if token != "valid-token-123" {
				return ndsClientInfo{}, errors.New("invalid test token")
			}
			return ndsClientInfo{
				Token: token,
				IP:    "192.0.2.10",
				MAC:   "02:00:00:00:00:10",
				State: ndsStatePreauthenticated,
			}, nil
		},
		deleteFAS: func(id string) {
			f.deleted = append(f.deleted, id)
		},
		readNDSLimits: func() (ndsAuthLimits, error) {
			return ndsAuthLimits{
				UploadQuota:   11,
				DownloadQuota: 22,
			}, nil
		},
		runCommand: func(name string, args ...string) ([]byte, error) {
			if name != "/usr/bin/ndsctl" {
				t.Errorf("unexpected command executable: %s", name)
			}
			command := append([]string(nil), args...)
			f.commands = append(f.commands, command)

			if len(args) > 0 && args[0] == "auth" {
				f.authCalls++
				return authOutput, authError
			}
			if len(args) > 0 && args[0] == "deauth" {
				return []byte("Yes"), nil
			}
			return nil, errors.New("unexpected ndsctl command")
		},
		sleep: func(time.Duration) {
			f.sleepCalls++
		},
		now: func() time.Time {
			return time.Date(2026, 11, 23, 12, 30, 0, 0, time.FixedZone("router-local", 6*60*60))
		},
		claim:          claimProviderPassWithSession,
		claimWithQuota: claimProviderPassWithAccessQuota,
	}

	f.handler = func(w http.ResponseWriter, r *http.Request) {
		providerPassStageHandlerWithDeps(w, r, f.deps)
	}
	return f
}

func providerPassHTTPRequest(
	handler http.HandlerFunc,
	deviceID string,
	sessionID string,
	extra url.Values,
) *httptest.ResponseRecorder {
	form := url.Values{
		"device_id":   {deviceID},
		"fas_session": {sessionID},
	}
	for key, values := range extra {
		for _, value := range values {
			form.Add(key, value)
		}
	}

	req := httptest.NewRequest(
		http.MethodPost,
		"/provider-pass-stage",
		strings.NewReader(form.Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = "192.0.2.10:50000"

	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func TestProviderPassHTTPSuccessUsesFASAndNativeLimits(t *testing.T) {
	f := newProviderPassHTTPTestHandler(t, []byte("Yes\n"), nil)

	deviceID := strings.Repeat("a", 64)
	sessionID := strings.Repeat("b", 64)
	rec := providerPassHTTPRequest(f.handler, deviceID, sessionID, nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("got HTTP %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var response struct {
		Status        string `json:"status"`
		Duration      int64  `json:"duration"`
		RenewalPolicy string `json:"renewal_policy"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Status != "success" || response.Duration != 7 || response.RenewalPolicy != "daily" {
		t.Fatalf("unexpected response: %#v", response)
	}

	if f.resolveCalls != 1 {
		t.Fatalf("FAS resolver called %d times, want 1", f.resolveCalls)
	}
	if f.authCalls != 1 {
		t.Fatalf("ndsctl auth called %d times, want 1", f.authCalls)
	}
	if len(f.commands) != 1 || len(f.commands[0]) != 8 {
		t.Fatalf("unexpected ndsctl command arguments: %#v", f.commands)
	}

	digest := sha256.Sum256([]byte(deviceID))
	wantHash := hex.EncodeToString(digest[:])
	want := []string{
		"auth",
		strings.Repeat("d", 64),
		"7",
		"128",
		"256",
		"11",
		"22",
		"olp1:" + wantHash,
	}
	for i := range want {
		if f.commands[0][i] != want[i] {
			t.Errorf("ndsctl auth arg[%d] = %q, want %q", i, f.commands[0][i], want[i])
		}
	}

	if len(f.deleted) != 1 || f.deleted[0] != sessionID {
		t.Fatalf("FAS session deletion = %#v, want only %q", f.deleted, sessionID)
	}
	if len(providerPassClaimsCache) != 1 || providerPassClaimsCache[0].DeviceHash != wantHash {
		t.Fatalf("provider-pass claim not recorded correctly: %#v", providerPassClaimsCache)
	}
}

func TestProviderPassHTTPDuplicateClaimReturnsConflict(t *testing.T) {
	f := newProviderPassHTTPTestHandler(t, []byte("Yes"), nil)

	deviceID := strings.Repeat("c", 64)
	first := providerPassHTTPRequest(
		f.handler, deviceID, strings.Repeat("1", 64), nil,
	)
	if first.Code != http.StatusOK {
		t.Fatalf("first claim: got HTTP %d: %s", first.Code, first.Body.String())
	}

	second := providerPassHTTPRequest(
		f.handler, deviceID, strings.Repeat("2", 64), nil,
	)
	if second.Code != http.StatusConflict {
		t.Fatalf("second claim: got HTTP %d, want 409: %s", second.Code, second.Body.String())
	}
	if f.authCalls != 1 {
		t.Fatalf("ndsctl auth called %d times; duplicate should not be authorized", f.authCalls)
	}
	if len(f.deleted) != 1 {
		t.Fatalf("deleted %d FAS sessions, want only the first successful session", len(f.deleted))
	}

	if len(f.commands) != 1 || len(f.commands[0]) == 0 ||
		f.commands[0][0] != "auth" {
		t.Fatalf("pre-authorization duplicate unexpectedly issued extra commands: %#v", f.commands)
	}
}

func TestProviderPassHTTPAuthorizationFailureRetainsFASSession(t *testing.T) {
	f := newProviderPassHTTPTestHandler(
		t,
		[]byte("No"),
		errors.New("simulated ndsctl failure"),
	)
	sessionID := strings.Repeat("e", 64)

	rec := providerPassHTTPRequest(
		f.handler, strings.Repeat("f", 64), sessionID, nil,
	)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got HTTP %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if f.authCalls != 3 {
		t.Fatalf("ndsctl auth called %d times, want 3 retries", f.authCalls)
	}
	if f.sleepCalls != 2 {
		t.Fatalf("sleep called %d times, want 2 between retries", f.sleepCalls)
	}
	if len(f.deleted) != 0 {
		t.Fatalf("FAS session deleted after failed authorization: %#v", f.deleted)
	}
	if len(providerPassClaimsCache) != 0 {
		t.Fatalf("failed authorization consumed a claim: %#v", providerPassClaimsCache)
	}
}

func TestProviderPassHTTPPersistenceFailureDeauthsClient(t *testing.T) {
	f := newProviderPassHTTPTestHandler(t, []byte("Yes"), nil)

	// An existing directory at the destination makes the final atomic
	// rename fail reliably, including when the test process runs as root.
	providerPassClaimsPath = filepath.Join(t.TempDir(), "provider_pass_claims.json")
	if err := os.Mkdir(providerPassClaimsPath, 0700); err != nil {
		t.Fatalf("create directory at ledger destination: %v", err)
	}
	sessionID := strings.Repeat("9", 64)

	rec := providerPassHTTPRequest(
		f.handler, strings.Repeat("a", 64), sessionID, nil,
	)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got HTTP %d, want 500: %s", rec.Code, rec.Body.String())
	}
	if len(f.commands) != 2 {
		t.Fatalf("got commands %#v, want auth followed by deauth", f.commands)
	}
	if f.commands[0][0] != "auth" {
		t.Fatalf("first command was not auth: %#v", f.commands[0])
	}
	if len(f.commands[1]) != 2 ||
		f.commands[1][0] != "deauth" ||
		f.commands[1][1] != "valid-token-123" {
		t.Fatalf("second command was not deauth for the authorized client: %#v", f.commands[1])
	}
	if len(f.deleted) != 0 {
		t.Fatalf("FAS session should remain after persistence failure: %#v", f.deleted)
	}
	if len(providerPassClaimsCache) != 0 {
		t.Fatalf("failed persistence left a cached claim: %#v", providerPassClaimsCache)
	}
}

func TestProviderPassHTTPDisabledRejectsBeforeResolvingFAS(t *testing.T) {
	f := newProviderPassHTTPTestHandler(t, []byte("Yes"), nil)
	f.settings["provider_pass_enabled"] = 0

	rec := providerPassHTTPRequest(
		f.handler, strings.Repeat("b", 64), strings.Repeat("c", 64), nil,
	)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("got HTTP %d, want 403: %s", rec.Code, rec.Body.String())
	}
	if f.resolveCalls != 0 || f.authCalls != 0 {
		t.Fatalf("disabled pass reached FAS/OpenNDS: resolves=%d auth=%d", f.resolveCalls, f.authCalls)
	}
}

func TestProviderPassHTTPZeroRateCapsMeanUnlimited(t *testing.T) {
	f := newProviderPassHTTPTestHandler(t, []byte("Yes"), nil)
	f.settings["provider_pass_upload_rate"] = 0
	f.settings["provider_pass_download_rate"] = 0

	rec := providerPassHTTPRequest(
		f.handler, strings.Repeat("c", 64), strings.Repeat("d", 64), nil,
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("zero/unlimited rates: got HTTP %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if len(f.commands) != 1 || len(f.commands[0]) != 8 {
		t.Fatalf("unexpected ndsctl command arguments: %#v", f.commands)
	}
	if f.commands[0][3] != "0" || f.commands[0][4] != "0" {
		t.Fatalf("zero rates were not passed to OpenNDS as unlimited: %#v", f.commands[0])
	}
}

func TestProviderPassHTTPRejectsNegativeRateCaps(t *testing.T) {
	tests := []struct {
		name   string
		option string
	}{
		{"negative upload rate", "provider_pass_upload_rate"},
		{"negative download rate", "provider_pass_download_rate"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newProviderPassHTTPTestHandler(t, []byte("Yes"), nil)
			f.settings[tc.option] = -1

			rec := providerPassHTTPRequest(
				f.handler, strings.Repeat("c", 64), strings.Repeat("d", 64), nil,
			)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("got HTTP %d, want 500: %s", rec.Code, rec.Body.String())
			}
			if f.resolveCalls != 0 || f.authCalls != 0 {
				t.Fatalf("negative rate config reached FAS/OpenNDS: resolves=%d auth=%d",
					f.resolveCalls, f.authCalls)
			}
		})
	}
}

func TestProviderPassHTTPRequiresFASSessionAndRejectsLegacyCredentials(t *testing.T) {
	f := newProviderPassHTTPTestHandler(t, []byte("Yes"), nil)

	missing := providerPassHTTPRequest(
		f.handler, strings.Repeat("a", 64), "", nil,
	)
	if missing.Code != http.StatusUnauthorized {
		t.Fatalf("missing FAS session: got HTTP %d, want 401", missing.Code)
	}

	extra := url.Values{"tok": {"valid-token-123"}}
	legacy := providerPassHTTPRequest(
		f.handler, strings.Repeat("b", 64), strings.Repeat("e", 64), extra,
	)
	if legacy.Code != http.StatusBadRequest {
		t.Fatalf("legacy token: got HTTP %d, want 400", legacy.Code)
	}
	if f.resolveCalls != 0 || f.authCalls != 0 {
		t.Fatalf("invalid authentication path reached resolver/OpenNDS: resolves=%d auth=%d",
			f.resolveCalls, f.authCalls)
	}
}

func TestProviderPassHTTPRejectsInvalidRenewalPolicy(t *testing.T) {
	f := newProviderPassHTTPTestHandler(t, []byte("Yes"), nil)
	f.renewalPolicy = "weekly"

	rec := providerPassHTTPRequest(
		f.handler, strings.Repeat("f", 64), strings.Repeat("1", 64), nil,
	)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got HTTP %d, want 500: %s", rec.Code, rec.Body.String())
	}
	if f.resolveCalls != 0 || f.authCalls != 0 {
		t.Fatalf("invalid renewal policy reached FAS/OpenNDS: resolves=%d auth=%d",
			f.resolveCalls, f.authCalls)
	}
}

func TestProviderPassHTTPRejectsNonPost(t *testing.T) {
	f := newProviderPassHTTPTestHandler(t, []byte("Yes"), nil)
	req := httptest.NewRequest(http.MethodGet, "/provider-pass-stage", nil)
	rec := httptest.NewRecorder()

	f.handler(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("got HTTP %d, want 405", rec.Code)
	}
	if rec.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("unexpected Allow header: %q", rec.Header().Get("Allow"))
	}
}

func TestProviderPassHTTPDeauthsWhenDuplicateFoundAfterAuthorization(t *testing.T) {
	f := newProviderPassHTTPTestHandler(t, []byte("Yes"), nil)

	f.deps.claimWithQuota = func(
		_ string,
		_ string,
		_ time.Time,
		authorize func() (AccessQuotaClaim, error),
	) error {
		if _, err := authorize(); err != nil {
			return err
		}
		return errProviderPassAlreadyClaimed
	}

	rec := providerPassHTTPRequest(
		f.handler,
		strings.Repeat("9", 64),
		strings.Repeat("8", 64),
		nil,
	)
	if rec.Code != http.StatusConflict {
		t.Fatalf("got HTTP %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if f.authCalls != 1 {
		t.Fatalf("ndsctl auth called %d times, want 1", f.authCalls)
	}
	if len(f.commands) != 2 {
		t.Fatalf("got commands %#v, want auth followed by deauth", f.commands)
	}
	if len(f.commands[0]) == 0 || f.commands[0][0] != "auth" {
		t.Fatalf("first command was not auth: %#v", f.commands[0])
	}
	if len(f.commands[1]) != 2 ||
		f.commands[1][0] != "deauth" ||
		f.commands[1][1] != "valid-token-123" {
		t.Fatalf("second command was not deauth for the authorized client: %#v",
			f.commands[1])
	}
	if len(f.deleted) != 0 {
		t.Fatalf("FAS session should remain after rejected duplicate claim: %#v", f.deleted)
	}
}

func TestProviderPassHTTPEnforcesCombinedDataQuota(t *testing.T) {
	f := newProviderPassHTTPTestHandler(t, []byte("Yes"), nil)
	f.settings["provider_pass_data_limit"] = 50
	rollbackCalls := 0
	f.deps.prepareQuota = func(hash string, client ndsClientInfo, name string, limit int64) (AccessQuotaClaim, func() error, error) {
		wantName, err := nftProviderPassQuotaName(hash, f.deps.now().UnixNano())
		if err != nil || name != wantName {
			t.Fatalf("quota name = %q, want %q (err=%v)", name, wantName, err)
		}
		if limit != 50 || client.IP != "192.0.2.10" || client.Token != "valid-token-123" {
			t.Fatalf("unexpected quota preparation input: limit=%d client=%#v", limit, client)
		}
		return AccessQuotaClaim{
			DataLimitMB:  limit,
			IP:           client.IP,
			MAC:          strings.ToLower(client.MAC),
			SessionToken: client.Token,
			QuotaName:    name,
		}, func() error { rollbackCalls++; return nil }, nil
	}

	rec := providerPassHTTPRequest(
		f.handler, strings.Repeat("e", 64), strings.Repeat("f", 64), nil,
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("got HTTP %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if f.authCalls != 1 {
		t.Fatalf("ndsctl auth calls = %d, want 1", f.authCalls)
	}
	if rollbackCalls != 0 {
		t.Fatalf("successful Provider Pass unexpectedly rolled back quota %d times", rollbackCalls)
	}
	if len(providerPassClaimsCache) != 1 {
		t.Fatalf("provider pass claims = %d, want 1", len(providerPassClaimsCache))
	}
	claim := providerPassClaimsCache[0]
	if claim.DataLimitMB != 50 || claim.IP != "192.0.2.10" ||
		claim.MAC != "02:00:00:00:00:10" || claim.SessionToken != "valid-token-123" ||
		!strings.HasPrefix(claim.QuotaName, "olp_") {
		t.Fatalf("combined quota/session binding not persisted: %#v", claim.AccessQuotaClaim)
	}
}

func TestProviderPassBlocksRenewalUntilPreviousQuotaSessionCleanup(t *testing.T) {
	isolateProviderPassDatabase(t)
	hash := strings.Repeat("a", 64)
	claim := ProviderPassClaim{
		DeviceHash: hash,
		ClaimedAt:  time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC),
		AccessQuotaClaim: AccessQuotaClaim{
			DataLimitMB:  10,
			IP:           "192.0.2.10",
			MAC:          "02:00:00:00:00:10",
			SessionToken: "active-token-123",
			QuotaName:    "olp_" + hash + "_1793534400000000000",
		},
	}
	providerPassClaimsCache = []ProviderPassClaim{claim}
	authorized := false
	err := claimProviderPassWithAccessQuota(hash, "daily",
		time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC),
		func() (AccessQuotaClaim, error) {
			authorized = true
			return AccessQuotaClaim{}, nil
		})
	if !errors.Is(err, errProviderPassSessionCleanupPending) {
		t.Fatalf("got %v, want cleanup-pending error", err)
	}
	if authorized {
		t.Fatal("authorization ran while previous limited pass session was still active")
	}
}
