package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNormalizeAdminLuCIOrigin(t *testing.T) {
	tests := []struct {
		name, value, want string
		ok                bool
	}{
		{"default", "", "https://192.168.5.1", true},
		{"default port", "https://192.168.5.1:443", "https://192.168.5.1", true},
		{"custom port", "https://192.168.5.1:8444", "https://192.168.5.1:8444", true},
		{"other IP", "https://192.168.5.2", "", false},
		{"HTTP", "http://192.168.5.1", "", false},
		{"path", "https://192.168.5.1/luci", "", false},
		{"query", "https://192.168.5.1?x=1", "", false},
		{"userinfo", "https://admin@192.168.5.1", "", false},
		{"bad port", "https://192.168.5.1:70000", "", false},
		{"noncanonical IP", "https://192.168.005.1", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeAdminLuCIOrigin(tc.value, "192.168.5.1")
			if tc.ok && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatalf("expected rejection, got %q", got)
			}
			if tc.ok && got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAdminFrameAncestorsUsesConfiguredOrigin(t *testing.T) {
	handler := adminFrameAncestors(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }), "https://192.168.5.1")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "https://192.168.5.1:8443/admin/", nil))
	if got, want := recorder.Header().Get("Content-Security-Policy"), "frame-ancestors 'self' https://192.168.5.1"; got != want {
		t.Fatalf("CSP = %q, want %q", got, want)
	}
}
