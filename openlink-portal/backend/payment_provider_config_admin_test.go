package main

import (
	"crypto/tls"
	"net/http/httptest"
	"testing"
)

func TestSecureSameOriginAdminRequestRequiresHTTPSAndSameOrigin(t *testing.T) {
	tests := []struct {
		name      string
		tls       bool
		host      string
		origin    string
		wantValid bool
	}{
		{name: "same origin HTTPS", tls: true, host: "router.example.test", origin: "https://router.example.test", wantValid: true},
		{name: "plain HTTP", tls: false, host: "router.example.test", origin: "https://router.example.test", wantValid: false},
		{name: "cross origin", tls: true, host: "router.example.test", origin: "https://evil.example.test", wantValid: false},
		{name: "HTTP origin", tls: true, host: "router.example.test", origin: "http://router.example.test", wantValid: false},
		{name: "origin with credentials", tls: true, host: "router.example.test", origin: "https://admin:secret@router.example.test", wantValid: false},
		{name: "missing origin", tls: true, host: "router.example.test", origin: "", wantValid: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			scheme := "https"
			if !test.tls {
				scheme = "http"
			}
			request := httptest.NewRequest("POST", scheme+"://router.example.test/admin/payments/provider-config", nil)
			request.Host = test.host
			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
			}
			if test.tls {
				request.TLS = &tls.ConnectionState{}
			}
			if got := secureSameOriginAdminRequest(request); got != test.wantValid {
				t.Fatalf("secureSameOriginAdminRequest()=%v want %v", got, test.wantValid)
			}
		})
	}
}
