package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLegacyAuthenticationEndpointsReturnGone(t *testing.T) {
	handlers := []struct {
		name    string
		handler func(http.ResponseWriter, *http.Request)
	}{
		{name: "auth", handler: authHandler},
		{name: "binauth-check", handler: binauthCheckHandler},
	}

	for _, tc := range handlers {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/"+tc.name, nil)
			rec := httptest.NewRecorder()

			tc.handler(rec, req)

			if rec.Code != http.StatusGone {
				t.Fatalf(
					"got HTTP %d, want %d; body: %s",
					rec.Code,
					http.StatusGone,
					rec.Body.String(),
				)
			}

			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q, want no-store", got)
			}
		})
	}
}
