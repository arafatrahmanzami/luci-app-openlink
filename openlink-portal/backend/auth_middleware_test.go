package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdminMiddlewareRequiresRealSession(t *testing.T) {
	setupMigrationTest(t, map[string]string{})

	token, _, err := adminSessions.Create()
	if err != nil {
		t.Fatal(err)
	}
	defer adminSessions.RevokeAll()

	handler := authMiddleware(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	for _, value := range []string{"", "admin-is-logged-in"} {
		req := httptest.NewRequest(http.MethodGet, "/admin/vouchers", nil)
		if value != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: value})
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("cookie %q: expected 401, got %d", value, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/admin/vouchers", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("valid session: expected 204, got %d", rec.Code)
	}
}

func TestAdminMiddlewareRestrictsFirstLogin(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"admin_password_change_required": "1",
	})

	token, _, err := adminSessions.Create()
	if err != nil {
		t.Fatal(err)
	}
	defer adminSessions.RevokeAll()

	handler := authMiddleware(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	for _, path := range []string{"/admin/settings", "/admin/change-password"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Errorf("%s: expected 204, got %d", path, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/admin/vouchers", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("voucher access during first login: expected 403, got %d", rec.Code)
	}
}
