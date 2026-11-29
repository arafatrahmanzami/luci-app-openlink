package main

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const (
	fasPortalTestIP    = "192.0.2.10"
	fasPortalTestMAC   = "02:00:00:00:00:10"
	fasPortalTestToken = "secret-opennds-token-123"
	fasPortalTestKey   = "private-opennds-fas-key"
	fasPortalTestHID   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	fasPortalTestID    = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func fasPortalTestClient() ndsClientInfo {
	return ndsClientInfo{
		IP:    fasPortalTestIP,
		MAC:   fasPortalTestMAC,
		Token: fasPortalTestToken,
		State: ndsStatePreauthenticated,
	}
}

func fasPortalTestRequest(t *testing.T, method string) *http.Request {
	t.Helper()

	payload := "hid=" + fasPortalTestHID +
		", clientip=" + fasPortalTestIP +
		", clientmac=" + fasPortalTestMAC +
		", originurl=https://example.test/original?source=portal"

	encoded := base64.StdEncoding.EncodeToString([]byte(payload))
	req := httptest.NewRequest(
		method,
		"/portal?fas="+url.QueryEscape(encoded),
		nil,
	)
	req.RemoteAddr = fasPortalTestIP + ":45678"
	return req
}

func fasPortalTestDeps() fasPortalHandlerDeps {
	expectedRHID, _ := deriveOpenNDSRHID(fasPortalTestHID, fasPortalTestKey)

	return fasPortalHandlerDeps{
		readFASKey: func() (string, error) {
			return fasPortalTestKey, nil
		},
		resolveClient: func(rhid string) (ndsClientInfo, error) {
			if rhid != expectedRHID {
				return ndsClientInfo{}, errors.New("unexpected RHID")
			}
			return fasPortalTestClient(), nil
		},
		createSession: func(
			rhid string,
			client ndsClientInfo,
			origin string,
		) (string, error) {
			if rhid != expectedRHID {
				return "", errors.New("incorrect RHID")
			}
			if client.Token != fasPortalTestToken {
				return "", errors.New("incorrect OpenNDS client")
			}
			if origin != "https://example.test/original?source=portal" {
				return "", errors.New("incorrect origin URL")
			}
			return fasPortalTestID, nil
		},
		deleteSession: func(string) {},
		getSetting: func(name string) (string, error) {
			switch name {
			case "brand_name":
				return "Test <Portal>", nil
			case "active_theme":
				return "default", nil
			default:
				return "", errors.New("unexpected setting")
			}
		},
		isFreeTrialEnabled: func() bool {
			return true
		},
		readTheme: func(string) ([]byte, error) {
			return []byte(`<html><body>{{BRAND}}<div id="freeTrialSection" style="{{FREE_TRIAL_DISPLAY}}margin-top:16px;"></div></body></html>`), nil
		},
	}
}

func TestFASPortalHandlerSuccessDoesNotExposeSecrets(t *testing.T) {
	deps := fasPortalTestDeps()
	rec := httptest.NewRecorder()

	fasPortalHandlerWithDeps(rec, fasPortalTestRequest(t, http.MethodGet), deps)

	if rec.Code != http.StatusOK {
		t.Fatalf("got HTTP %d, want 200: %s", rec.Code, rec.Body.String())
	}

	body := rec.Body.String()
	for _, expected := range []string{
		"window.OPENLINK_FAS_SESSION=\"" + fasPortalTestID + "\"",
		"window.OPENLINK_FAS_REDIRECT=\"https://example.test/original?source=portal\"",
		"Test &lt;Portal&gt;",
		`id="freeTrialSection" style="margin-top:16px;`,
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("portal response missing %q", expected)
		}
	}

	for _, secret := range []string{
		fasPortalTestHID,
		fasPortalTestToken,
		fasPortalTestKey,
	} {
		if strings.Contains(body, secret) {
			t.Errorf("portal response exposed secret %q", secret)
		}
	}

	expectedRHID, _ := deriveOpenNDSRHID(fasPortalTestHID, fasPortalTestKey)
	if strings.Contains(body, expectedRHID) {
		t.Fatal("portal response exposed the RHID")
	}

	if rec.Header().Get("Cache-Control") == "" ||
		rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("missing portal security headers")
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("unexpected content type: %q", rec.Header().Get("Content-Type"))
	}
}

func TestFASPortalHandlerUsesBatchedDisplaySettings(t *testing.T) {
	deps := fasPortalTestDeps()
	legacyCalls := 0
	deps.isFreeTrialEnabled = func() bool {
		legacyCalls++
		return false
	}
	deps.readPortalDisplaySettings = func() portalDisplaySettings {
		return portalDisplaySettings{
			FreeTrialEnabled:    false,
			ProviderPassEnabled: true,
			ProviderInfoHTML:    `<section id="providerInfo">Test provider</section>`,
		}
	}
	deps.readTheme = func(string) ([]byte, error) {
		return []byte(`<html><body>{{BRAND}}<div id="freeTrialSection" style="{{FREE_TRIAL_DISPLAY}}margin-top:16px;"></div><div id="providerPassSection" style="{{PROVIDER_PASS_DISPLAY}}margin-top:16px;"></div>{{PROVIDER_INFO}}</body></html>`), nil
	}

	rec := httptest.NewRecorder()
	fasPortalHandlerWithDeps(rec, fasPortalTestRequest(t, http.MethodGet), deps)

	if rec.Code != http.StatusOK {
		t.Fatalf("got HTTP %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if legacyCalls != 0 {
		t.Fatalf("legacy free-trial reader called %d times; batched reader should replace it", legacyCalls)
	}

	body := rec.Body.String()
	for _, expected := range []string{
		`id="freeTrialSection" style="display:none;`,
		`id="providerPassSection" style="margin-top:16px;`,
		`<section id="providerInfo">Test provider</section>`,
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("FAS response missing expected rendered content %q", expected)
		}
	}
}

func TestFASPortalHandlerHidesDisabledTrialSection(t *testing.T) {
	deps := fasPortalTestDeps()
	deps.isFreeTrialEnabled = func() bool {
		return false
	}

	rec := httptest.NewRecorder()
	fasPortalHandlerWithDeps(rec, fasPortalTestRequest(t, http.MethodGet), deps)

	if rec.Code != http.StatusOK {
		t.Fatalf("got HTTP %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `id="freeTrialSection" style="display:none;`) {
		t.Fatal("disabled free-trial section was not rendered hidden")
	}
	if strings.Contains(rec.Body.String(), "{{FREE_TRIAL_DISPLAY}}") {
		t.Fatal("free-trial visibility marker was not replaced")
	}
}

func TestFASPortalHandlerRejectsNonGet(t *testing.T) {
	deps := fasPortalTestDeps()
	rec := httptest.NewRecorder()

	fasPortalHandlerWithDeps(rec, fasPortalTestRequest(t, http.MethodPost), deps)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("got HTTP %d, want 405", rec.Code)
	}
	if rec.Header().Get("Allow") != http.MethodGet {
		t.Fatalf("unexpected Allow header: %q", rec.Header().Get("Allow"))
	}
}

func TestFASPortalHandlerRejectsWrongSourceIP(t *testing.T) {
	deps := fasPortalTestDeps()
	req := fasPortalTestRequest(t, http.MethodGet)
	req.RemoteAddr = "192.0.2.11:45678"
	rec := httptest.NewRecorder()

	fasPortalHandlerWithDeps(rec, req, deps)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("got HTTP %d, want 403", rec.Code)
	}
}

func TestFASPortalHandlerRejectsInvalidFASPayload(t *testing.T) {
	deps := fasPortalTestDeps()
	req := httptest.NewRequest(http.MethodGet, "/portal?fas=invalid!", nil)
	req.RemoteAddr = fasPortalTestIP + ":45678"
	rec := httptest.NewRecorder()

	fasPortalHandlerWithDeps(rec, req, deps)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("got HTTP %d, want 400", rec.Code)
	}
}

func TestFASPortalHandlerRejectsMissingKey(t *testing.T) {
	deps := fasPortalTestDeps()
	deps.readFASKey = func() (string, error) {
		return "", errors.New("simulated missing key")
	}
	rec := httptest.NewRecorder()

	fasPortalHandlerWithDeps(rec, fasPortalTestRequest(t, http.MethodGet), deps)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got HTTP %d, want 503", rec.Code)
	}
}

func TestFASPortalHandlerRejectsUnresolvedClient(t *testing.T) {
	deps := fasPortalTestDeps()
	deps.resolveClient = func(string) (ndsClientInfo, error) {
		return ndsClientInfo{}, errors.New("simulated ndsctl failure")
	}
	rec := httptest.NewRecorder()

	fasPortalHandlerWithDeps(rec, fasPortalTestRequest(t, http.MethodGet), deps)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got HTTP %d, want 401", rec.Code)
	}
}

func TestFASPortalHandlerRejectsChangedClientIdentity(t *testing.T) {
	deps := fasPortalTestDeps()
	deps.resolveClient = func(string) (ndsClientInfo, error) {
		client := fasPortalTestClient()
		client.MAC = "02:00:00:00:00:99"
		return client, nil
	}
	rec := httptest.NewRecorder()

	fasPortalHandlerWithDeps(rec, fasPortalTestRequest(t, http.MethodGet), deps)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("got HTTP %d, want 403", rec.Code)
	}
}

func TestFASPortalHandlerDeletesSessionIfThemeCannotBeRead(t *testing.T) {
	deps := fasPortalTestDeps()
	deleted := ""

	deps.deleteSession = func(id string) {
		deleted = id
	}
	deps.readTheme = func(string) ([]byte, error) {
		return nil, errors.New("simulated missing theme")
	}

	rec := httptest.NewRecorder()
	fasPortalHandlerWithDeps(rec, fasPortalTestRequest(t, http.MethodGet), deps)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got HTTP %d, want 500", rec.Code)
	}
	if deleted != fasPortalTestID {
		t.Fatalf("deleted session %q, want %q", deleted, fasPortalTestID)
	}
}
