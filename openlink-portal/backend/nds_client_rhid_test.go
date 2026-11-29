package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateNDSClientRHID(t *testing.T) {
	valid := strings.Repeat("A", 64)

	got, err := validateNDSClientRHID(valid)
	if err != nil {
		t.Fatalf("valid RHID rejected: %v", err)
	}
	if got != strings.ToLower(valid) {
		t.Fatalf("RHID not normalized: got %q", got)
	}

	for _, invalid := range []string{
		"",
		strings.Repeat("a", 63),
		strings.Repeat("a", 65),
		strings.Repeat("g", 64),
		strings.Repeat("a", 32) + strings.Repeat(" ", 32),
	} {
		if _, err := validateNDSClientRHID(invalid); err == nil {
			t.Errorf("invalid RHID accepted: %q", invalid)
		}
	}
}

func TestParseNDSClientRHIDJSONValidatesAuthoritativeRecord(t *testing.T) {
	data, err := json.Marshal(ndsClientInfo{
		MAC:   "AA:BB:CC:DD:EE:FF",
		IP:    "192.0.2.25",
		Token: "1234abcd",
		State: ndsStatePreauthenticated,
	})
	if err != nil {
		t.Fatal(err)
	}

	client, err := parseNDSClientRHIDJSON(data, ndsStatePreauthenticated)
	if err != nil {
		t.Fatalf("valid client record rejected: %v", err)
	}
	if client.Token != "1234abcd" {
		t.Fatalf("unexpected resolved token: %q", client.Token)
	}
	if client.MAC != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("MAC was not normalized: %q", client.MAC)
	}
	if client.IP != "192.0.2.25" {
		t.Fatalf("unexpected normalized IP: %q", client.IP)
	}
}

func TestParseNDSClientRHIDJSONRejectsInvalidRecords(t *testing.T) {
	valid := ndsClientInfo{
		MAC:   "aa:bb:cc:dd:ee:ff",
		IP:    "192.0.2.25",
		Token: "1234abcd",
		State: ndsStatePreauthenticated,
	}

	tests := []struct {
		name  string
		value ndsClientInfo
		state string
	}{
		{
			name: "wrong state",
			value: func() ndsClientInfo {
				v := valid
				v.State = ndsStateAuthenticated
				return v
			}(),
			state: ndsStatePreauthenticated,
		},
		{
			name: "invalid token",
			value: func() ndsClientInfo {
				v := valid
				v.Token = "bad token"
				return v
			}(),
			state: ndsStatePreauthenticated,
		},
		{
			name: "invalid IP",
			value: func() ndsClientInfo {
				v := valid
				v.IP = "not-an-ip"
				return v
			}(),
			state: ndsStatePreauthenticated,
		},
		{
			name: "invalid MAC",
			value: func() ndsClientInfo {
				v := valid
				v.MAC = "not-a-mac"
				return v
			}(),
			state: ndsStatePreauthenticated,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.value)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := parseNDSClientRHIDJSON(data, tt.state); err == nil {
				t.Fatal("invalid client record was accepted")
			}
		})
	}

	if _, err := parseNDSClientRHIDJSON([]byte(`not-json`), ndsStatePreauthenticated); err == nil {
		t.Fatal("malformed JSON was accepted")
	}
	if _, err := parseNDSClientRHIDJSON([]byte(`{}`), "Unknown"); err == nil {
		t.Fatal("invalid expected state was accepted")
	}
}

func TestResolveNDSPortalClientRejectsRemoteRHID(t *testing.T) {
	req := httptest.NewRequest("POST", "http://127.0.0.1:7891/binauth-stage", nil)
	req.RemoteAddr = "192.0.2.45:54321"

	called := false
	_, _, err := resolveNDSPortalClient(
		req, "", strings.Repeat("a", 64),
		nil,
		func(string) (ndsClientInfo, error) {
			called = true
			return ndsClientInfo{}, nil
		},
	)
	if err == nil {
		t.Fatal("remote RHID request was accepted")
	}
	if called {
		t.Fatal("RHID resolver ran for a remote request")
	}
}

func TestResolveNDSPortalClientUsesRHIDOnLoopback(t *testing.T) {
	req := httptest.NewRequest("POST", "http://127.0.0.1:7891/binauth-stage", nil)
	req.RemoteAddr = "127.0.0.1:43122"

	rhid := strings.Repeat("A", 64)
	client := ndsClientInfo{
		MAC:   "aa:bb:cc:dd:ee:ff",
		IP:    "192.0.2.25",
		Token: "1234abcd",
		State: ndsStatePreauthenticated,
	}

	tokenResolverCalled := false
	rhidResolverCalled := false
	gotClient, target, err := resolveNDSPortalClient(
		req,
		"",
		rhid,
		func(string) (ndsClientInfo, error) {
			tokenResolverCalled = true
			return ndsClientInfo{}, nil
		},
		func(got string) (ndsClientInfo, error) {
			rhidResolverCalled = true
			if got != strings.ToLower(rhid) {
				t.Fatalf("resolver received RHID %q", got)
			}
			return client, nil
		},
	)
	if err != nil {
		t.Fatalf("loopback RHID request rejected: %v", err)
	}
	if tokenResolverCalled {
		t.Fatal("legacy token resolver was used for RHID request")
	}
	if !rhidResolverCalled {
		t.Fatal("RHID resolver was not called")
	}
	if target != strings.ToLower(rhid) {
		t.Fatalf("authorization target = %q, want normalized RHID", target)
	}
	if gotClient.Token != client.Token {
		t.Fatalf("resolved session token = %q, want %q", gotClient.Token, client.Token)
	}
}

func TestResolveNDSPortalClientRejectsBothCredentials(t *testing.T) {
	req := httptest.NewRequest("POST", "http://127.0.0.1:7891/binauth-stage", nil)
	req.RemoteAddr = "127.0.0.1:43122"

	_, _, err := resolveNDSPortalClient(
		req, "1234abcd", strings.Repeat("a", 64),
		func(string) (ndsClientInfo, error) { return ndsClientInfo{}, nil },
		func(string) (ndsClientInfo, error) { return ndsClientInfo{}, nil },
	)
	if err == nil {
		t.Fatal("request containing both token and RHID was accepted")
	}
}

func TestResolveNDSPortalClientKeepsLegacyTokenTarget(t *testing.T) {
	req := httptest.NewRequest("POST", "http://192.0.2.1:7891/binauth-stage", nil)
	req.RemoteAddr = "192.0.2.1:43122"

	client := ndsClientInfo{
		MAC:   "aa:bb:cc:dd:ee:ff",
		IP:    "192.0.2.25",
		Token: "1234abcd",
		State: ndsStatePreauthenticated,
	}
	gotClient, target, err := resolveNDSPortalClient(
		req, client.Token, "",
		func(token string) (ndsClientInfo, error) {
			if token != client.Token {
				t.Fatalf("legacy resolver received token %q", token)
			}
			return client, nil
		},
		nil,
	)
	if err != nil {
		t.Fatalf("legacy token request rejected: %v", err)
	}
	if target != client.Token || gotClient.Token != client.Token {
		t.Fatalf("legacy target/client token mismatch: target=%q client=%q",
			target, gotClient.Token)
	}
}
