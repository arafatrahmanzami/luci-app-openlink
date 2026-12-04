package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func makeAdminTestCertificate(t *testing.T, dir string, now time.Time, ip string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "OpenLink management"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP(ip)},
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(dir, "server.crt")
	keyPath := filepath.Join(dir, "server.key")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0600); err != nil {
		t.Fatal(err)
	}
	return certPath, keyPath
}

func TestHTTPAdminBlockPolicyFailsClosedWhenHTTPSIsRequestedOrInvalid(t *testing.T) {
	cases := []struct {
		name        string
		config      adminHTTPSConfig
		configErr   error
		listenerErr error
		wantBlocked bool
	}{
		{name: "HTTPS disabled", wantBlocked: false},
		{name: "HTTPS enabled", config: adminHTTPSConfig{Enabled: true}, wantBlocked: true},
		{name: "invalid requested config", configErr: errors.New("invalid certificate"), wantBlocked: true},
		{name: "UCI unavailable", configErr: errors.New("uci unavailable"), wantBlocked: true},
		{name: "listener bind failed", config: adminHTTPSConfig{Enabled: true}, listenerErr: errors.New("address in use"), wantBlocked: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldBlockHTTPAdmin(tc.config, tc.configErr, tc.listenerErr); got != tc.wantBlocked {
				t.Fatalf("shouldBlockHTTPAdmin() = %v, want %v", got, tc.wantBlocked)
			}
		})
	}
}

func TestPortalMuxKeepsFASRoutesAndBlocksAdminWhenHTTPSUnavailable(t *testing.T) {
	admin := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	blockHTTPAdmin := shouldBlockHTTPAdmin(adminHTTPSConfig{}, errors.New("bad cert"), nil)
	mux := newPortalMux(admin, blockHTTPAdmin)

	adminRecorder := httptest.NewRecorder()
	mux.ServeHTTP(adminRecorder, httptest.NewRequest(http.MethodGet, "/admin/", nil))
	if adminRecorder.Code != http.StatusNotFound {
		t.Fatalf("plaintext admin status = %d, want 404", adminRecorder.Code)
	}
	portalRecorder := httptest.NewRecorder()
	mux.ServeHTTP(portalRecorder, httptest.NewRequest(http.MethodGet, "/portal", nil))
	if portalRecorder.Code == http.StatusNotFound {
		t.Fatal("FAS route was removed when HTTPS management configuration was invalid")
	}
}

func TestAdminHTTPSDisabledByDefault(t *testing.T) {
	cfg, err := adminHTTPSConfigFromValues(map[string]string{}, nil, time.Now())
	if err != nil || cfg.Enabled {
		t.Fatalf("HTTPS should be disabled by default: cfg=%#v err=%v", cfg, err)
	}
}

func TestAdminHTTPSRequiresLocalExplicitBindAndValidKeyPermissions(t *testing.T) {
	now := time.Now()
	dir := t.TempDir()
	certPath, keyPath := makeAdminTestCertificate(t, dir, now, "192.0.2.10")
	values := map[string]string{
		"admin_https_enabled": "1",
		"admin_https_bind":    "192.0.2.10:8443",
		"admin_https_cert":    certPath,
		"admin_https_key":     keyPath,
	}
	cfg, err := adminHTTPSConfigFromValues(values, []net.IP{net.ParseIP("192.0.2.10")}, now)
	if err != nil || !cfg.Enabled || cfg.TLS == nil || cfg.TLS.MinVersion != tls.VersionTLS12 {
		t.Fatalf("valid HTTPS config rejected: cfg=%#v err=%v", cfg, err)
	}
	if err := os.Chmod(keyPath, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := adminHTTPSConfigFromValues(values, []net.IP{net.ParseIP("192.0.2.10")}, now); err == nil {
		t.Fatal("group/world-readable private key was accepted")
	}
}

func TestAdminHTTPSFailsClosedForInvalidConfiguration(t *testing.T) {
	now := time.Now()
	dir := t.TempDir()
	certPath, keyPath := makeAdminTestCertificate(t, dir, now, "192.0.2.10")
	base := map[string]string{
		"admin_https_enabled": "1",
		"admin_https_bind":    "192.0.2.10:8443",
		"admin_https_cert":    certPath,
		"admin_https_key":     keyPath,
	}
	cases := []struct {
		name  string
		field string
		value string
		local []net.IP
	}{
		{"not local", "admin_https_bind", "192.0.2.11:8443", []net.IP{net.ParseIP("192.0.2.10")}},
		{"loopback", "admin_https_bind", "127.0.0.1:8443", []net.IP{net.ParseIP("127.0.0.1")}},
		{"missing port", "admin_https_bind", "192.0.2.10", []net.IP{net.ParseIP("192.0.2.10")}},
		{"wrong SAN", "admin_https_bind", "192.0.2.12:8443", []net.IP{net.ParseIP("192.0.2.12")}},
		{"invalid enabled value", "admin_https_enabled", "yes", []net.IP{net.ParseIP("192.0.2.10")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			values := map[string]string{}
			for k, v := range base {
				values[k] = v
			}
			values[tc.field] = tc.value
			if _, err := adminHTTPSConfigFromValues(values, tc.local, now); err == nil {
				t.Fatal("invalid HTTPS configuration was accepted")
			}
		})
	}
}

func TestPortalMuxKeepsFASHTTPAndBlocksPlaintextAdminWhenHTTPSEnabled(t *testing.T) {
	admin := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	secure := newPortalMux(admin, true)
	if _, pattern := secure.Handler(httptest.NewRequest(http.MethodGet, "/portal", nil)); pattern != "/portal" {
		t.Fatalf("FAS portal route missing from HTTP mux: %q", pattern)
	}
	if _, pattern := secure.Handler(httptest.NewRequest(http.MethodPost, "/admin/login", nil)); pattern != "/admin/" {
		t.Fatalf("admin HTTP block missing: %q", pattern)
	}
	plain := newPortalMux(admin, false)
	if _, pattern := plain.Handler(httptest.NewRequest(http.MethodPost, "/admin/login", nil)); pattern != "/admin/" {
		t.Fatalf("admin route not mounted when HTTPS disabled: %q", pattern)
	}
}
