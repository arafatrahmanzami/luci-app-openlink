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

func newFreeTrialHTTPTestHandler(
	t *testing.T,
	enabled int64,
	authOutput []byte,
	authError error,
) (http.HandlerFunc, *int, *[][]string, *freeTrialHandlerDeps) {
	t.Helper()
	isolateFreeTrialDatabase(t)

	authCalls := 0
	var captured [][]string

	deps := freeTrialHandlerDeps{
		readSetting: func(option string, _ int) (int64, error) {
			values := map[string]int64{
				"free_trial_enabled":       enabled,
				"free_trial_duration":      7,
				"free_trial_upload_rate":   128,
				"free_trial_download_rate": 256,
				"free_trial_data_limit":    0,
			}
			value, ok := values[option]
			if !ok {
				return 0, errors.New("unexpected setting: " + option)
			}
			return value, nil
		},
		resolveClient: func(token string) (ndsClientInfo, error) {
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
		readNDSLimits: func() (ndsAuthLimits, error) {
			return ndsAuthLimits{
				UploadQuota:   11,
				DownloadQuota: 22,
			}, nil
		},
		runCommand: func(name string, args ...string) ([]byte, error) {
			if name != "/usr/bin/ndsctl" {
				t.Errorf("unexpected command: %s", name)
			}
			captured = append(captured, append([]string(nil), args...))
			if len(args) > 0 && args[0] == "auth" {
				authCalls++
				return authOutput, authError
			}
			return []byte("Yes"), nil
		},
		sleep:          func(time.Duration) {},
		claim:          claimFreeTrialWithSession,
		claimWithQuota: claimFreeTrialWithAccessQuota,
	}

	return func(w http.ResponseWriter, r *http.Request) {
		freeTrialStageHandlerWithDeps(w, r, deps)
	}, &authCalls, &captured, &deps
}

func freeTrialTestRequest(handler http.HandlerFunc, deviceID string) *httptest.ResponseRecorder {
	return freeTrialTestRequestWithToken(handler, deviceID, "valid-token-123")
}

func freeTrialTestRequestWithToken(
	handler http.HandlerFunc,
	deviceID string,
	token string,
) *httptest.ResponseRecorder {
	form := url.Values{
		"device_id": {deviceID},
		"tok":       {token},
	}
	req := httptest.NewRequest(
		http.MethodPost,
		"/trial-stage",
		strings.NewReader(form.Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func TestFreeTrialHTTPRejectsNonPost(t *testing.T) {
	handler, _, _, _ := newFreeTrialHTTPTestHandler(t, 1, []byte("Yes"), nil)
	req := httptest.NewRequest(http.MethodGet, "/trial-stage", nil)
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("got HTTP %d, want 405", rec.Code)
	}
	if rec.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("unexpected Allow header: %q", rec.Header().Get("Allow"))
	}
}

func TestFreeTrialHTTPRejectsWhenDisabled(t *testing.T) {
	handler, calls, _, _ := newFreeTrialHTTPTestHandler(t, 0, []byte("Yes"), nil)
	rec := freeTrialTestRequest(handler, strings.Repeat("a", 64))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("got HTTP %d, want 403: %s", rec.Code, rec.Body.String())
	}
	if *calls != 0 {
		t.Fatalf("ndsctl called %d times while trial disabled", *calls)
	}
}

func TestFreeTrialHTTPRejectsInvalidDeviceID(t *testing.T) {
	handler, calls, _, _ := newFreeTrialHTTPTestHandler(t, 1, []byte("Yes"), nil)
	rec := freeTrialTestRequest(handler, "invalid")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("got HTTP %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if *calls != 0 {
		t.Fatalf("ndsctl called %d times for invalid device ID", *calls)
	}
}

func TestFreeTrialHTTPSuccessAndPreservesNDSQuotas(t *testing.T) {
	handler, calls, captured, _ := newFreeTrialHTTPTestHandler(t, 1, []byte("Yes\n"), nil)
	rec := freeTrialTestRequest(handler, strings.Repeat("a", 64))

	if rec.Code != http.StatusOK {
		t.Fatalf("got HTTP %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if payload["status"] != "success" || payload["duration"] != float64(7) {
		t.Fatalf("unexpected success response: %#v", payload)
	}
	if *calls != 1 {
		t.Fatalf("ndsctl auth called %d times, want 1", *calls)
	}
	if len(*captured) != 1 {
		t.Fatalf("captured %d commands, want 1", len(*captured))
	}

	args := (*captured)[0]
	if len(args) != 8 || args[0] != "auth" {
		t.Fatalf("unexpected ndsctl arguments: %#v", args)
	}
	if args[2] != "7" {
		t.Fatalf("trial duration not passed to ndsctl in minutes: got %q, want %q; args=%#v", args[2], "7", args)
	}
	if args[3] != "128" || args[4] != "256" {
		t.Fatalf("trial rates not passed: %#v", args)
	}
	if args[5] != "11" || args[6] != "22" {
		t.Fatalf("OpenNDS quotas not preserved: %#v", args)
	}
	if !strings.HasPrefix(args[7], "olt1:") {
		t.Fatalf("trial identity missing: %q", args[7])
	}
}

func TestFreeTrialHTTPDuplicateClaimDoesNotReauthorize(t *testing.T) {
	handler, calls, captured, _ := newFreeTrialHTTPTestHandler(t, 1, []byte("Yes"), nil)
	deviceID := strings.Repeat("b", 64)

	first := freeTrialTestRequest(handler, deviceID)
	if first.Code != http.StatusOK {
		t.Fatalf("first claim got HTTP %d: %s", first.Code, first.Body.String())
	}

	second := freeTrialTestRequest(handler, deviceID)
	if second.Code != http.StatusConflict {
		t.Fatalf("duplicate claim got HTTP %d, want 409: %s",
			second.Code, second.Body.String())
	}
	if *calls != 1 {
		t.Fatalf("ndsctl auth called %d times, want 1", *calls)
	}

	if len(*captured) != 1 || len((*captured)[0]) == 0 ||
		(*captured)[0][0] != "auth" {
		t.Fatalf("pre-authorization duplicate unexpectedly issued extra commands: %#v", *captured)
	}
}

func TestFreeTrialHTTPAuthorizationFailureDoesNotConsumeClaim(t *testing.T) {
	handler, calls, _, _ := newFreeTrialHTTPTestHandler(
		t,
		1,
		[]byte("No"),
		errors.New("simulated ndsctl failure"),
	)
	deviceID := strings.Repeat("c", 64)

	rec := freeTrialTestRequest(handler, deviceID)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got HTTP %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if *calls != 3 {
		t.Fatalf("ndsctl auth called %d times, want 3", *calls)
	}
	if len(freeTrialClaimsCache) != 0 {
		t.Fatalf("failed authorization consumed claim: %#v", freeTrialClaimsCache)
	}
}

func TestFreeTrialHTTPSettingReadFailures(t *testing.T) {
	options := []string{
		"free_trial_enabled",
		"free_trial_duration",
		"free_trial_upload_rate",
		"free_trial_download_rate",
		"free_trial_data_limit",
	}

	for _, option := range options {
		t.Run(option, func(t *testing.T) {
			handler, calls, _, deps := newFreeTrialHTTPTestHandler(
				t, 1, []byte("Yes"), nil,
			)

			originalRead := deps.readSetting
			deps.readSetting = func(name string, bitSize int) (int64, error) {
				if name == option {
					return 0, errors.New("simulated UCI read failure")
				}
				return originalRead(name, bitSize)
			}

			rec := freeTrialTestRequest(handler, strings.Repeat("d", 64))
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("got HTTP %d, want 500: %s",
					rec.Code, rec.Body.String())
			}
			if *calls != 0 {
				t.Fatalf("ndsctl called %d times after setting read failure", *calls)
			}
		})
	}
}

func TestFreeTrialHTTPRejectsInvalidEnableSetting(t *testing.T) {
	handler, calls, _, _ := newFreeTrialHTTPTestHandler(
		t, 2, []byte("Yes"), nil,
	)

	rec := freeTrialTestRequest(handler, strings.Repeat("e", 64))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got HTTP %d, want 500: %s", rec.Code, rec.Body.String())
	}
	if *calls != 0 {
		t.Fatalf("ndsctl called %d times for invalid enable setting", *calls)
	}
}

func TestFreeTrialHTTPRejectsInvalidToken(t *testing.T) {
	handler, calls, _, _ := newFreeTrialHTTPTestHandler(
		t, 1, []byte("Yes"), nil,
	)

	rec := freeTrialTestRequestWithToken(
		handler,
		strings.Repeat("f", 64),
		"invalid-token",
	)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got HTTP %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if *calls != 0 {
		t.Fatalf("ndsctl auth called %d times for invalid token", *calls)
	}
}

func TestFreeTrialHTTPRejectsWrongNDSClientState(t *testing.T) {
	handler, calls, _, deps := newFreeTrialHTTPTestHandler(
		t, 1, []byte("Yes"), nil,
	)

	deps.resolveClient = func(string) (ndsClientInfo, error) {
		return ndsClientInfo{}, errors.New(
			"openNDS client is Authenticated, not Preauthenticated",
		)
	}

	rec := freeTrialTestRequest(handler, strings.Repeat("1", 64))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got HTTP %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if *calls != 0 {
		t.Fatalf("ndsctl auth called %d times for wrong client state", *calls)
	}
}

func TestFreeTrialHTTPNDSLimitsReadFailure(t *testing.T) {
	handler, calls, _, deps := newFreeTrialHTTPTestHandler(
		t, 1, []byte("Yes"), nil,
	)

	deps.readNDSLimits = func() (ndsAuthLimits, error) {
		return ndsAuthLimits{}, errors.New("simulated OpenNDS config read failure")
	}

	rec := freeTrialTestRequest(handler, strings.Repeat("2", 64))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got HTTP %d, want 500: %s", rec.Code, rec.Body.String())
	}
	if *calls != 0 {
		t.Fatalf("ndsctl auth called %d times after OpenNDS limits read failure", *calls)
	}
}

func TestFreeTrialHTTPDeauthsWhenClaimPersistenceFails(t *testing.T) {
	handler, calls, captured, deps := newFreeTrialHTTPTestHandler(
		t, 1, []byte("Yes\n"), nil,
	)

	deps.claimWithQuota = func(_ string, authorize func() (AccessQuotaClaim, error)) error {
		if _, err := authorize(); err != nil {
			return err
		}
		return errors.New("simulated claim persistence failure")
	}

	rec := freeTrialTestRequest(handler, strings.Repeat("3", 64))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got HTTP %d, want 500: %s", rec.Code, rec.Body.String())
	}

	if *calls != 1 {
		t.Fatalf("ndsctl auth called %d times, want 1", *calls)
	}
	if len(*captured) != 2 {
		t.Fatalf("captured %d commands, want auth followed by deauth: %#v",
			len(*captured), *captured)
	}
	if len((*captured)[0]) == 0 || (*captured)[0][0] != "auth" {
		t.Fatalf("first command was not auth: %#v", (*captured)[0])
	}
	if len((*captured)[1]) != 2 ||
		(*captured)[1][0] != "deauth" ||
		(*captured)[1][1] != "valid-token-123" {
		t.Fatalf("second command was not deauth for the authorized client: %#v",
			(*captured)[1])
	}
}

func TestFreeTrialHTTPFASSessionSuccess(t *testing.T) {
	handler, calls, captured, deps := newFreeTrialHTTPTestHandler(
		t, 1, []byte("Yes\n"), nil,
	)

	const sessionID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	rhid := strings.Repeat("d", 64)
	deleted := ""

	deps.resolveFASSession = func(id, remoteAddr string) (fasPortalSession, ndsClientInfo, error) {
		if id != sessionID {
			return fasPortalSession{}, ndsClientInfo{}, errors.New("wrong session ID")
		}
		if !strings.HasPrefix(remoteAddr, "192.0.2.10:") {
			return fasPortalSession{}, ndsClientInfo{}, errors.New("wrong source address")
		}
		return fasPortalSession{RHID: rhid}, ndsClientInfo{
			Token: "valid-token-123",
			IP:    "192.0.2.10",
			MAC:   "02:00:00:00:00:10",
			State: ndsStatePreauthenticated,
		}, nil
	}
	deps.deleteFASSession = func(id string) {
		deleted = id
	}

	// Rebind the test handler to the updated dependency set.
	handler = func(w http.ResponseWriter, r *http.Request) {
		freeTrialStageHandlerWithDeps(w, r, *deps)
	}

	form := url.Values{
		"device_id":   {strings.Repeat("a", 64)},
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

	if rec.Code != http.StatusOK {
		t.Fatalf("got HTTP %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if *calls != 1 {
		t.Fatalf("ndsctl auth called %d times, want 1", *calls)
	}
	if len(*captured) != 1 || len((*captured)[0]) < 2 {
		t.Fatalf("unexpected ndsctl commands: %#v", *captured)
	}
	if (*captured)[0][1] != rhid {
		t.Fatalf("ndsctl auth target = %q, want RHID %q", (*captured)[0][1], rhid)
	}
	if deleted != sessionID {
		t.Fatalf("deleted FAS session %q, want %q", deleted, sessionID)
	}
}

func TestFreeTrialHTTPFASSessionRetainedAfterAuthorizationFailure(t *testing.T) {
	handler, calls, _, deps := newFreeTrialHTTPTestHandler(
		t, 1, []byte("No"), errors.New("simulated ndsctl failure"),
	)

	const sessionID = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	deleted := ""

	deps.resolveFASSession = func(id, remoteAddr string) (fasPortalSession, ndsClientInfo, error) {
		return fasPortalSession{RHID: strings.Repeat("e", 64)}, ndsClientInfo{
			Token: "valid-token-123",
			IP:    "192.0.2.10",
			MAC:   "02:00:00:00:00:10",
			State: ndsStatePreauthenticated,
		}, nil
	}
	deps.deleteFASSession = func(id string) {
		deleted = id
	}

	handler = func(w http.ResponseWriter, r *http.Request) {
		freeTrialStageHandlerWithDeps(w, r, *deps)
	}

	form := url.Values{
		"device_id":   {strings.Repeat("f", 64)},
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

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got HTTP %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if *calls != 3 {
		t.Fatalf("ndsctl auth called %d times, want 3", *calls)
	}
	if deleted != "" {
		t.Fatalf("FAS session %q was consumed after failed authorization", deleted)
	}
}

func TestFreeTrialHTTPDeauthsWhenDuplicateFoundAfterAuthorization(t *testing.T) {
	handler, calls, captured, deps := newFreeTrialHTTPTestHandler(
		t, 1, []byte("Yes"), nil,
	)

	deps.claimWithQuota = func(_ string, authorize func() (AccessQuotaClaim, error)) error {
		if _, err := authorize(); err != nil {
			return err
		}
		return errFreeTrialAlreadyClaimed
	}

	rec := freeTrialTestRequest(handler, strings.Repeat("9", 64))
	if rec.Code != http.StatusConflict {
		t.Fatalf("got HTTP %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if *calls != 1 {
		t.Fatalf("ndsctl auth called %d times, want 1", *calls)
	}
	if len(*captured) != 2 {
		t.Fatalf("captured %d commands, want auth followed by deauth: %#v",
			len(*captured), *captured)
	}
	if len((*captured)[0]) == 0 || (*captured)[0][0] != "auth" {
		t.Fatalf("first command was not auth: %#v", (*captured)[0])
	}
	if len((*captured)[1]) != 2 ||
		(*captured)[1][0] != "deauth" ||
		(*captured)[1][1] != "valid-token-123" {
		t.Fatalf("second command was not deauth for the authorized client: %#v",
			(*captured)[1])
	}
}

func TestFreeTrialHTTPEnforcesCombinedDataQuota(t *testing.T) {
	handler, calls, _, deps := newFreeTrialHTTPTestHandler(t, 1, []byte("Yes"), nil)
	(*deps).readSetting = func(option string, _ int) (int64, error) {
		values := map[string]int64{
			"free_trial_enabled":       1,
			"free_trial_duration":      7,
			"free_trial_upload_rate":   128,
			"free_trial_download_rate": 256,
			"free_trial_data_limit":    25,
		}
		value, ok := values[option]
		if !ok {
			return 0, errors.New("unexpected setting: " + option)
		}
		return value, nil
	}
	rollbackCalls := 0
	(*deps).prepareQuota = func(hash string, client ndsClientInfo, name string, limit int64) (AccessQuotaClaim, func() error, error) {
		if limit != 25 || client.IP != "192.0.2.10" || client.Token != "valid-token-123" {
			t.Fatalf("unexpected quota preparation input: limit=%d client=%#v", limit, client)
		}
		wantName, err := nftTrialQuotaName(hash)
		if err != nil || name != wantName {
			t.Fatalf("quota name = %q, want %q (err=%v)", name, wantName, err)
		}
		return AccessQuotaClaim{
			DataLimitMB:  limit,
			IP:           client.IP,
			MAC:          strings.ToLower(client.MAC),
			SessionToken: client.Token,
			QuotaName:    name,
		}, func() error {
			rollbackCalls++
			return nil
		}, nil
	}
	(*deps).claimWithQuota = claimFreeTrialWithAccessQuota

	rec := freeTrialTestRequest(handler, strings.Repeat("e", 64))
	if rec.Code != http.StatusOK {
		t.Fatalf("got HTTP %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if *calls != 1 {
		t.Fatalf("ndsctl auth calls = %d, want 1", *calls)
	}
	if rollbackCalls != 0 {
		t.Fatalf("successful trial unexpectedly rolled back its quota %d times", rollbackCalls)
	}
	if len(freeTrialClaimsCache) != 1 {
		t.Fatalf("stored trial claims = %d, want 1", len(freeTrialClaimsCache))
	}
	claim := freeTrialClaimsCache[0]
	if claim.DataLimitMB != 25 || claim.IP != "192.0.2.10" ||
		claim.MAC != "02:00:00:00:00:10" || claim.SessionToken != "valid-token-123" ||
		!strings.HasPrefix(claim.QuotaName, "olt_") {
		t.Fatalf("combined quota/session binding not persisted: %#v", claim.AccessQuotaClaim)
	}
}

func TestFreeTrialHTTPRollsBackQuotaWhenAuthorizationFails(t *testing.T) {
	handler, calls, _, deps := newFreeTrialHTTPTestHandler(
		t, 1, []byte("No"), errors.New("simulated ndsctl failure"),
	)
	(*deps).readSetting = func(option string, _ int) (int64, error) {
		values := map[string]int64{
			"free_trial_enabled":       1,
			"free_trial_duration":      7,
			"free_trial_upload_rate":   128,
			"free_trial_download_rate": 256,
			"free_trial_data_limit":    10,
		}
		value, ok := values[option]
		if !ok {
			return 0, errors.New("unexpected setting: " + option)
		}
		return value, nil
	}
	rollbackCalls := 0
	(*deps).prepareQuota = func(hash string, client ndsClientInfo, name string, limit int64) (AccessQuotaClaim, func() error, error) {
		return AccessQuotaClaim{
			DataLimitMB: limit, IP: client.IP, MAC: strings.ToLower(client.MAC),
			SessionToken: client.Token, QuotaName: name,
		}, func() error { rollbackCalls++; return nil }, nil
	}
	(*deps).claimWithQuota = claimFreeTrialWithAccessQuota

	rec := freeTrialTestRequest(handler, strings.Repeat("f", 64))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got HTTP %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if *calls != 3 {
		t.Fatalf("ndsctl auth calls = %d, want 3", *calls)
	}
	if rollbackCalls != 1 {
		t.Fatalf("quota rollback calls = %d, want 1", rollbackCalls)
	}
	if len(freeTrialClaimsCache) != 0 {
		t.Fatalf("failed authorization consumed a trial claim: %#v", freeTrialClaimsCache)
	}
}
