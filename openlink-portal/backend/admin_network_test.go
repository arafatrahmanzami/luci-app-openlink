package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdminRequestAllowedBlocksGuestVoucherSubnet(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"portal_ip": "192.168.254.1",
		"netmask":   "255.255.255.0",
	})

	for _, remote := range []string{
		"192.168.254.2:1234",
		"192.168.254.100:5555",
		"192.168.254.254:9876",
	} {
		if adminRequestAllowed(remote) {
			t.Errorf("guest subnet peer %q was allowed to access admin", remote)
		}
	}
}

func TestAdminRequestAllowedPermitsOtherIPv4Subnet(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"portal_ip": "192.168.254.1",
		"netmask":   "255.255.255.0",
	})

	for _, remote := range []string{
		"192.168.5.2:1234",
		"10.20.30.40:2345",
		"127.0.0.1:3456",
	} {
		if !adminRequestAllowed(remote) {
			t.Errorf("non-guest IPv4 peer %q was incorrectly blocked", remote)
		}
	}
}

func TestAdminNetworkOnlyIgnoresForwardedHeaders(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"portal_ip": "192.168.254.1",
		"netmask":   "255.255.255.0",
	})

	called := false
	handler := adminNetworkOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodGet, "/admin/settings", nil)
	req.RemoteAddr = "192.168.5.10:1234"
	req.Header.Set("X-Forwarded-For", "192.168.254.99")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || !called {
		t.Fatalf("trusted direct peer was blocked because of an untrusted forwarded header: status=%d", rec.Code)
	}
}

func TestAdminRequestFailsClosedWhenGuestNetworkSettingsAreUnavailable(t *testing.T) {
	setupMigrationTest(t, map[string]string{})
	if adminRequestAllowed("192.168.5.10:1234") {
		t.Fatal("admin access was permitted without a known guest subnet")
	}
}
