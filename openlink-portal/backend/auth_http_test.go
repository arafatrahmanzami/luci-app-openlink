package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func setupSecureHTTPTest(t *testing.T, settings map[string]string) {
	t.Helper()

	setupMigrationTest(t, settings)

	oldSessions := adminSessions
	oldLogins := adminLogins

	adminSessions = newAdminSessionStore(adminSessionTTL)
	adminLogins = newAdminLoginGuard()

	t.Cleanup(func() {
		adminSessions = oldSessions
		adminLogins = oldLogins
	})
}

func TestSecureLoginCreatesRandomSessionCookie(t *testing.T) {
	setupSecureHTTPTest(t, map[string]string{})

	hash, err := hashAdminPassword("Existing-Admin-Password-2026")
	if err != nil {
		t.Fatal(err)
	}
	settingsCache["admin_password_hash"] = hash

	req := httptest.NewRequest(
		http.MethodPost,
		"/admin/login",
		strings.NewReader(`{"password":"Existing-Admin-Password-2026"}`),
	)
	req.RemoteAddr = "192.0.2.55:1234"

	rec := httptest.NewRecorder()
	adminLoginSecureHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected one cookie, got %d", len(cookies))
	}

	cookie := cookies[0]
	if cookie.Value == "" || cookie.Value == "admin-is-logged-in" {
		t.Fatal("login returned a predictable session value")
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("session cookie security attributes are missing")
	}
	if !adminSessions.Validate(cookie.Value) {
		t.Fatal("issued cookie is not a valid server session")
	}

	var response struct {
		Status                 string `json:"status"`
		PasswordChangeRequired bool   `json:"password_change_required"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Status != "success" || response.PasswordChangeRequired {
		t.Fatalf("unexpected normal-login response: %+v", response)
	}
}

func TestSecureLoginRejectsWrongPassword(t *testing.T) {
	setupSecureHTTPTest(t, map[string]string{})

	hash, err := hashAdminPassword("Correct-Admin-Password-2026")
	if err != nil {
		t.Fatal(err)
	}
	settingsCache["admin_password_hash"] = hash

	req := httptest.NewRequest(
		http.MethodPost,
		"/admin/login",
		strings.NewReader(`{"password":"Wrong-Password"}`),
	)
	req.RemoteAddr = "192.0.2.56:1234"

	rec := httptest.NewRecorder()
	adminLoginSecureHandler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatal("failed login issued a session cookie")
	}
}

func TestSecureLogoutRevokesSession(t *testing.T) {
	setupSecureHTTPTest(t, map[string]string{})

	token, _, err := adminSessions.Create()
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/admin/logout", nil)
	req.AddCookie(&http.Cookie{
		Name:  sessionCookieName,
		Value: token,
	})

	rec := httptest.NewRecorder()
	adminLogoutSecureHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if adminSessions.Validate(token) {
		t.Fatal("logout did not revoke the session")
	}
}

func TestSecurePasswordChangePreservesCurrentSession(t *testing.T) {
	setupSecureHTTPTest(t, map[string]string{
		"admin_password_change_required": "1",
		"brand_name":                     "OpenLink",
	})

	oldHash, err := hashAdminPassword("Existing-Admin-Password-2026")
	if err != nil {
		t.Fatal(err)
	}
	settingsCache["admin_password_hash"] = oldHash

	current, _, err := adminSessions.Create()
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := adminSessions.Create()
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(
		http.MethodPost,
		"/admin/change-password",
		strings.NewReader(
			`{"old_password":"Existing-Admin-Password-2026","new_password":"Replacement-Admin-Password-2026"}`,
		),
	)
	req.RemoteAddr = "192.0.2.57:1234"
	req.AddCookie(&http.Cookie{
		Name:  sessionCookieName,
		Value: current,
	})

	rec := httptest.NewRecorder()
	adminChangePasswordSecureHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	newHash := settingsCache["admin_password_hash"]
	if !verifyAdminPassword(newHash, "Replacement-Admin-Password-2026") {
		t.Fatal("new password was not saved correctly")
	}
	if verifyAdminPassword(newHash, "Existing-Admin-Password-2026") {
		t.Fatal("old password still works")
	}
	if _, exists := settingsCache["admin_password_change_required"]; exists {
		t.Fatal("forced password-change flag remains")
	}
	if !adminSessions.Validate(current) {
		t.Fatal("current session was revoked")
	}
	if adminSessions.Validate(other) {
		t.Fatal("other session was not revoked")
	}
	if settingsCache["brand_name"] != "OpenLink" {
		t.Fatal("unrelated setting was lost")
	}
}

func TestSecureLoginRejectsRequestsWhenHashSlotBusy(t *testing.T) {
	setupSecureHTTPTest(t, map[string]string{
		"admin_password_hash": "test-hash",
	})

	if !adminLogins.TryAcquireHash() {
		t.Fatal("could not reserve hash slot")
	}
	defer adminLogins.ReleaseHash()

	req := httptest.NewRequest(
		http.MethodPost,
		"/admin/login",
		strings.NewReader(`{"password":"test"}`),
	)
	req.RemoteAddr = "192.0.2.58:1234"

	rec := httptest.NewRecorder()
	adminLoginSecureHandler(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	if rec.Result().Header.Get("Retry-After") == "" {
		t.Fatal("missing Retry-After header")
	}

	_ = time.Second
}
func TestSecureLoginReportsPasswordChangeRequired(t *testing.T) {
	setupSecureHTTPTest(t, map[string]string{"admin_password_change_required": "1"})
	hash, err := hashAdminPassword("Existing-Admin-Password-2026")
	if err != nil {
		t.Fatal(err)
	}
	settingsCache["admin_password_hash"] = hash
	req := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(`{"password":"Existing-Admin-Password-2026"}`))
	req.RemoteAddr = "192.0.2.57:1234"
	rec := httptest.NewRecorder()
	adminLoginSecureHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var response struct {
		Status                 string `json:"status"`
		PasswordChangeRequired bool   `json:"password_change_required"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Status != "success" || !response.PasswordChangeRequired {
		t.Fatalf("unexpected forced-change login response: %+v", response)
	}
}
