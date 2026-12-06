package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPortalMuxBlocksPlaintextAdminButKeepsFASRoute(t *testing.T) {
	admin := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	secureMux := newPortalMux(admin, true)
	adminRequest := httptest.NewRequest(http.MethodPost, "/admin/login", nil)
	adminResponse := httptest.NewRecorder()
	secureMux.ServeHTTP(adminResponse, adminRequest)
	if adminResponse.Code != http.StatusNotFound {
		t.Fatalf("plaintext admin status = %d, want 404", adminResponse.Code)
	}
	_, fasPattern := secureMux.Handler(httptest.NewRequest(http.MethodGet, "/portal", nil))
	if fasPattern != "/portal" {
		t.Fatalf("FAS route pattern = %q, want /portal", fasPattern)
	}

	plainMux := newPortalMux(admin, false)
	plainResponse := httptest.NewRecorder()
	plainMux.ServeHTTP(plainResponse, httptest.NewRequest(http.MethodPost, "/admin/login", nil))
	if plainResponse.Code != http.StatusNoContent {
		t.Fatalf("admin route when HTTPS disabled = %d, want 204", plainResponse.Code)
	}
}
