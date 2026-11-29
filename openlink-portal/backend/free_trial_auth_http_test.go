package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type freeTrialHTTPFixture struct {
	handler        http.HandlerFunc
	deps           freeTrialHandlerDeps
	settings       map[string]int64
	commands       [][]string
	authCalls      int
	resolveCalls   int
	sleepCalls     int
	deleted        []string
	prepareCalls   int
	rollbackCalls  int
	authOutput     []byte
	authError      error
	prepareError   error
	rollbackError  error
}

func newFreeTrialHTTPTestHandler(
	t *testing.T,
	authOutput []byte,
	authError error,
) *freeTrialHTTPFixture {
	t.Helper()
	isolateFreeTrialDatabase(t)

	f := &freeTrialHTTPFixture{
		settings: map[string]int64{
			"free_trial_enabled":       1,
			"free_trial_duration":      5,
			"free_trial_upload_rate":   128,
			"free_trial_download_rate": 256,
			"free_trial_data_limit":    0,
		},
		authOutput: authOutput,
		authError:  authError,
	}

	f.deps = freeTrialHandlerDeps{
		readSetting: func(option string, _ int) (int64, error) {
			value, ok := f.settings[option]
			if !ok {
				return 0, errors.New("unexpected setting: " + option)
			}
			return value, nil
		},
		resolveFASSession: func(id, remoteAddr string) (fasPortalSession, ndsClientInfo, error) {
			f.resolveCalls++
			if len(id) != fasPortalSessionIDSize*2 {
				return fasPortalSession{}, ndsClientInfo{}, errors.New("invalid session ID")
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
		deleteFASSession: func(id string) {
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
				return append([]byte(nil), f.authOutput...), f.authError
			}
			if len(args) > 0 && args[0] == "deauth" {
				return []byte("Yes\n"), nil
			}
			return nil, errors.New("unexpected ndsctl command")
		},
		sleep: func(time.Duration) {
			f.sleepCalls++
		},
		claim:          claimFreeTrialWithSession,
		claimWithQuota: claimFreeTrialWithAccessQuota,
		prepareQuota: func(deviceHash string, client ndsClientInfo, quotaName string, limitMB int64) (AccessQuotaClaim, func() error, error) {
			f.prepareCalls++
			if f.prepareError != nil {
				return AccessQuotaClaim{}, nil, f.prepareError
			}
			claim := AccessQuotaClaim{
				DataLimitMB:  limitMB,
				IP:           client.IP,
				MAC:          strings.ToLower(client.MAC),
				SessionToken: client.Token,
				QuotaName:    quotaName,
			}
			rollback := func() error {
				f.rollbackCalls++
				return f.rollbackError
			}
			return claim, rollback, nil
		},
	}

	f.handler = func(w http.ResponseWriter, r *http.Request) {
		freeTrialStageHandlerWithDeps(w, r, f.deps)
	}
	return f
}

func freeTrialHTTPRequest(
	handler http.HandlerFunc,
	deviceID string,
	sessionID string,
) *httptest.ResponseRecorder {
	form := url.Values{
		"device_id":   {deviceID},
		"fas_session": {sessionID},
	}
	req := httptest.NewRequest(
		http.MethodPost,
		"/trial-stage",
		strings.NewReader(form.Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = "192.0.2.10:50000"

	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func TestFreeTrialHTTPSuccessUsesFASAndConfiguredLimits(t *testing.T) {
	f := newFreeTrialHTTPTestHandler(t, []byte("Yes\n"), nil)

	deviceID := strings.Repeat("a", 64)
	sessionID := strings.Repeat("b", fasPortalSessionIDSize*2)
	rec := freeTrialHTTPRequest(f.handler, deviceID, sessionID)

	if rec.Code != http.StatusOK {
		t.Fatalf("got HTTP %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var response struct {
		Status   string `json:"status"`
		Duration int64  `json:"duration"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Status != "success" || response.Duration != 5 {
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

	want := []string{
		"auth",
		strings.Repeat("d", 64),
		"5",
		"128",
		"256",
		"11",
		"22",
	}
	for i := range want {
		if f.commands[0][i] != want[i] {
			t.Errorf("ndsctl auth arg[%d] = %q, want %q", i, f.commands[0][i], want[i])
		}
	}
	if !strings.HasPrefix(f.commands[0][7], "olt1:") {
		t.Fatalf("trial custom data has wrong identity prefix: %q", f.commands[0][7])
	}
	if len(f.deleted) != 1 || f.deleted[0] != sessionID {
		t.Fatalf("FAS session deletion = %#v, want only %q", f.deleted, sessionID)
	}
	if len(freeTrialClaimsCache) != 1 {
		t.Fatalf("got %d persisted trial claims, want 1", len(freeTrialClaimsCache))
	}
	if freeTrialClaimsCache[0].DeviceHash == deviceID {
		t.Fatal("raw browser ID was persisted instead of its hash")
	}
}

func TestFreeTrialHTTPDisabledDoesNotResolveOrAuthorize(t *testing.T) {
	f := newFreeTrialHTTPTestHandler(t, []byte("Yes\n"), nil)
	f.settings["free_trial_enabled"] = 0

	rec := freeTrialHTTPRequest(
		f.handler,
		strings.Repeat("a", 64),
		strings.Repeat("b", fasPortalSessionIDSize*2),
	)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("got HTTP %d, want 403: %s", rec.Code, rec.Body.String())
	}
	if f.resolveCalls != 0 || f.authCalls != 0 {
		t.Fatalf("disabled trial reached FAS/auth: resolve=%d auth=%d", f.resolveCalls, f.authCalls)
	}
}

func TestFreeTrialHTTPRejectsDuplicateBrowserClaimBeforeAuthorization(t *testing.T) {
	f := newFreeTrialHTTPTestHandler(t, []byte("Yes\n"), nil)
	deviceID := strings.Repeat("c", 64)

	first := freeTrialHTTPRequest(
		f.handler, deviceID, strings.Repeat("1", fasPortalSessionIDSize*2),
	)
	if first.Code != http.StatusOK {
		t.Fatalf("first claim: got HTTP %d: %s", first.Code, first.Body.String())
	}

	second := freeTrialHTTPRequest(
		f.handler, deviceID, strings.Repeat("2", fasPortalSessionIDSize*2),
	)
	if second.Code != http.StatusConflict {
		t.Fatalf("duplicate claim: got HTTP %d, want 409: %s", second.Code, second.Body.String())
	}
	if f.authCalls != 1 {
		t.Fatalf("ndsctl auth called %d times, want only the first claim", f.authCalls)
	}
	if len(freeTrialClaimsCache) != 1 {
		t.Fatalf("duplicate claim changed the database: %#v", freeTrialClaimsCache)
	}
}

func TestFreeTrialHTTPRetriesRejectedAuthorizationWithoutConsumingClaim(t *testing.T) {
	f := newFreeTrialHTTPTestHandler(t, []byte("No\n"), errors.New("authorization rejected"))

	rec := freeTrialHTTPRequest(
		f.handler,
		strings.Repeat("e", 64),
		strings.Repeat("f", fasPortalSessionIDSize*2),
	)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got HTTP %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if f.authCalls != 3 {
		t.Fatalf("ndsctl auth called %d times, want 3", f.authCalls)
	}
	if f.sleepCalls != 2 {
		t.Fatalf("retry sleep called %d times, want 2", f.sleepCalls)
	}
	if len(freeTrialClaimsCache) != 0 {
		t.Fatalf("failed authorization consumed a claim: %#v", freeTrialClaimsCache)
	}
	if len(f.deleted) != 0 {
		t.Fatalf("FAS session deleted after failed authorization: %#v", f.deleted)
	}
}

func TestFreeTrialHTTPDataLimitPreparesAndPersistsNftQuota(t *testing.T) {
	f := newFreeTrialHTTPTestHandler(t, []byte("Yes\n"), nil)
	f.settings["free_trial_data_limit"] = 64

	deviceID := strings.Repeat("9", 64)
	rec := freeTrialHTTPRequest(
		f.handler, deviceID, strings.Repeat("8", fasPortalSessionIDSize*2),
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("got HTTP %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if f.prepareCalls != 1 || f.rollbackCalls != 0 {
		t.Fatalf("quota prepare/rollback counts = %d/%d, want 1/0", f.prepareCalls, f.rollbackCalls)
	}
	if len(freeTrialClaimsCache) != 1 {
		t.Fatalf("got %d trial claims, want 1", len(freeTrialClaimsCache))
	}

	claim := freeTrialClaimsCache[0]
	if claim.DataLimitMB != 64 || claim.SessionToken != "valid-token-123" ||
		claim.IP != "192.0.2.10" || !strings.HasPrefix(claim.QuotaName, "olt_") {
		t.Fatalf("unexpected persisted access quota binding: %#v", claim.AccessQuotaClaim)
	}
}

func TestFreeTrialHTTPDataLimitRollsBackWhenOpenNDSRejectsAuthorization(t *testing.T) {
	f := newFreeTrialHTTPTestHandler(t, []byte("No\n"), errors.New("authorization rejected"))
	f.settings["free_trial_data_limit"] = 64

	rec := freeTrialHTTPRequest(
		f.handler,
		strings.Repeat("7", 64),
		strings.Repeat("6", fasPortalSessionIDSize*2),
	)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got HTTP %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if f.prepareCalls != 1 || f.rollbackCalls != 1 {
		t.Fatalf("quota prepare/rollback counts = %d/%d, want 1/1", f.prepareCalls, f.rollbackCalls)
	}
	if len(freeTrialClaimsCache) != 0 {
		t.Fatalf("rejected trial left a persistent claim: %#v", freeTrialClaimsCache)
	}
}

func TestFreeTrialHTTPRejectsInvalidBrowserIDBeforeFASLookup(t *testing.T) {
	f := newFreeTrialHTTPTestHandler(t, []byte("Yes\n"), nil)

	rec := freeTrialHTTPRequest(
		f.handler,
		strings.Repeat("z", 64),
		strings.Repeat("5", fasPortalSessionIDSize*2),
	)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("got HTTP %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if f.resolveCalls != 0 || f.authCalls != 0 {
		t.Fatalf("invalid browser ID reached FAS/auth: resolve=%d auth=%d", f.resolveCalls, f.authCalls)
	}
}
