package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAdminRequestAllowedBlocksGuestVoucherSubnet(t *testing.T) {
	for _, remote := range []string{
		"192.168.254.2:1234",
		"192.168.254.100:5555",
		"192.168.254.254:9876",
	} {
		if adminRequestAllowed(remote, "192.168.254.1", "255.255.255.0") {
			t.Errorf("guest subnet peer %q was allowed to access admin", remote)
		}
	}
}

func TestAdminRequestAllowedPermitsOtherIPv4Subnet(t *testing.T) {
	for _, remote := range []string{
		"192.168.5.2:1234",
		"10.20.30.40:2345",
		"127.0.0.1:3456",
	} {
		if !adminRequestAllowed(remote, "192.168.254.1", "255.255.255.0") {
			t.Errorf("non-guest IPv4 peer %q was incorrectly blocked", remote)
		}
	}
}

func TestAdminRequestAllowedFailsClosedOnInvalidNetworkSettingsOrPeer(t *testing.T) {
	cases := []struct {
		name, remote, portalIP, netmask string
	}{
		{"bad peer", "not-an-ip", "192.168.254.1", "255.255.255.0"},
		{"ipv6 peer", "[2001:db8::5]:1234", "192.168.254.1", "255.255.255.0"},
		{"bad portal ip", "192.168.5.2:1234", "bad", "255.255.255.0"},
		{"bad netmask", "192.168.5.2:1234", "192.168.254.1", "255.0.255.0"},
		{"zero netmask", "192.168.5.2:1234", "192.168.254.1", "0.0.0.0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if adminRequestAllowed(tc.remote, tc.portalIP, tc.netmask) {
				t.Fatal("invalid network or peer was allowed")
			}
		})
	}
}

func TestAdminNetworkOnlyUsesLiveUCIReaderAndIgnoresForwardedHeaders(t *testing.T) {
	called := false
	nextCalled := false
	handler := adminNetworkOnlyWithReader(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusNoContent)
	}), func() (string, string, error) {
		called = true
		return "192.168.254.1", "255.255.255.0", nil
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/settings", nil)
	req.RemoteAddr = "192.168.5.10:1234"
	req.Header.Set("X-Forwarded-For", "192.168.254.99")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if !called || !nextCalled || rec.Code != http.StatusNoContent {
		t.Fatalf("management peer was blocked or UCI reader was not called: read=%v next=%v status=%d", called, nextCalled, rec.Code)
	}
}

func TestAdminNetworkOnlyBlocksGuestPeer(t *testing.T) {
	nextCalled := false
	handler := adminNetworkOnlyWithReader(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusNoContent)
	}), func() (string, string, error) {
		return "192.168.254.1", "255.255.255.0", nil
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/settings", nil)
	req.RemoteAddr = "192.168.254.99:1234"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden || nextCalled {
		t.Fatalf("guest peer should be blocked: status=%d next=%v", rec.Code, nextCalled)
	}
}

func TestAdminNetworkOnlyFailsClosedWhenUCIReadFails(t *testing.T) {
	handler := adminNetworkOnlyWithReader(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("admin handler called even though UCI could not be read")
	}), func() (string, string, error) {
		return "", "", errors.New("simulated UCI read failure")
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/settings", nil)
	req.RemoteAddr = "192.168.5.10:1234"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("failed UCI read should fail closed, got %d", rec.Code)
	}
}
func TestReadAdminGuestNetworkParsesLiveUCISettings(t *testing.T) {
	dir := t.TempDir()
	uciPath := filepath.Join(dir, "uci")
	script := `#!/bin/sh
if [ "$1" = "-q" ] && [ "$2" = "show" ] && [ "$3" = "openlink" ]; then
	cat <<'EOF'
openlink.settings='settings'
openlink.settings.portal_ip='192.168.254.1'
openlink.settings.netmask='255.255.255.0'
EOF
	exit 0
fi
exit 1
`
	if err := os.WriteFile(uciPath, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	portalIP, netmask, err := readAdminGuestNetwork()
	if err != nil {
		t.Fatalf("read guest network from UCI: %v", err)
	}
	if portalIP != "192.168.254.1" || netmask != "255.255.255.0" {
		t.Fatalf("unexpected guest network values: ip=%q mask=%q", portalIP, netmask)
	}
}
