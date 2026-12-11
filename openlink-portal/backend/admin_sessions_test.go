package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseAdminOpenNDSClients(t *testing.T) {
	data := []byte(`{
		"client_list_length":"2",
		"clients":{
			"02:00:00:00:00:01":{
				"mac":"02:00:00:00:00:01",
				"ip":"192.168.254.10",
				"token":"session-token-0001",
				"state":"Authenticated"
			},
			"02:00:00:00:00:02":{
				"mac":"02:00:00:00:00:02",
				"ip":"192.168.254.11",
				"state":"Preauthenticated"
			}
		}
	}`)
	clients, err := parseAdminOpenNDSClients(data)
	if err != nil {
		t.Fatalf("parseAdminOpenNDSClients() error = %v", err)
	}
	if len(clients) != 2 || clients[0].MAC != "02:00:00:00:00:01" ||
		clients[0].State != ndsStateAuthenticated {
		t.Fatalf("clients = %#v, want sorted authenticated first record", clients)
	}
	if clients[0].Token != "session-token-0001" {
		t.Fatal("session token must remain available internally for exact matching")
	}
}

func TestParseAdminOpenNDSClientsRejectsInvalidSnapshots(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{name: "invalid JSON", data: "not-json"},
		{name: "missing clients", data: `{"client_list_length":"0"}`},
		{name: "length mismatch", data: `{"client_list_length":"2","clients":{}}`},
		{name: "mismatched MAC", data: `{"clients":{"02:00:00:00:00:01":{"mac":"02:00:00:00:00:02","ip":"192.168.1.2","state":"Authenticated"}}}`},
		{name: "invalid IP", data: `{"clients":{"02:00:00:00:00:01":{"mac":"02:00:00:00:00:01","ip":"not-an-ip","state":"Authenticated"}}}`},
		{name: "unknown state", data: `{"clients":{"02:00:00:00:00:01":{"mac":"02:00:00:00:00:01","ip":"192.168.1.2","state":"Unexpected"}}}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseAdminOpenNDSClients([]byte(test.data)); err == nil {
				t.Fatal("expected invalid snapshot to be rejected")
			}
		})
	}
}

func TestBuildAdminSessionViewsMatchesTokenAndHidesSecrets(t *testing.T) {
	started := time.Now().UTC().Add(-5 * time.Minute)
	clients := []adminOpenNDSClientRecord{{
		MAC: "02:00:00:00:00:01", IP: "192.168.254.10",
		Token: "session-token-0001", State: ndsStateAuthenticated,
	}}
	vouchers := []Voucher{{
		ID: 42, Code: "PRIVATE-CODE", Name: "One hour",
		Duration: 60, StartTime: started,
		DeviceBindings: []DeviceBinding{{
			MAC: clients[0].MAC, IP: clients[0].IP, SessionToken: clients[0].Token,
		}},
	}}
	views := buildAdminSessionViews(clients, vouchers, time.Now())
	if len(views) != 1 || !views[0].VoucherLinked || views[0].VoucherID != 42 {
		t.Fatalf("session view = %#v, want exact voucher association", views)
	}
	encoded, err := json.Marshal(views)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), clients[0].Token) || strings.Contains(string(encoded), "PRIVATE-CODE") {
		t.Fatal("session response must not expose token or voucher code")
	}
	if views[0].RemainingSeconds <= 0 {
		t.Fatalf("remaining seconds = %d, want positive", views[0].RemainingSeconds)
	}
}

func TestAnnotateAdminSessionAllowlistStateUsesAppliedEntries(t *testing.T) {
	views := []adminSessionView{
		{MAC: "02:00:00:00:00:01"},
		{MAC: "02:00:00:00:00:02"},
	}
	state := macAllowlistState{
		AppliedEntries: []string{
			"mac=02:00:00:00:00:01;sessiontimeout=0;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0",
		},
	}
	annotateAdminSessionAllowlistState(views, state)
	if !views[0].Allowlisted || views[1].Allowlisted {
		t.Fatalf("allowlist session labels = %#v, want only first device allowlisted", views)
	}
}

func TestAnnotateAdminSessionAllowlistStateHidesPendingApply(t *testing.T) {
	views := []adminSessionView{{MAC: "02:00:00:00:00:01"}}
	state := macAllowlistState{
		PendingRestart: true,
		AppliedEntries: []string{
			"mac=02:00:00:00:00:01;sessiontimeout=0;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0",
		},
	}
	annotateAdminSessionAllowlistState(views, state)
	if views[0].Allowlisted {
		t.Fatal("session must not be labeled allowlisted before OpenNDS restart is confirmed")
	}
}

func TestAdminSessionsDeauthenticateRequiresAuthenticatedSnapshot(t *testing.T) {
	for _, test := range []struct {
		name       string
		state      string
		wantStatus int
	}{
		{name: "preauthenticated is not disconnectible through admin session action", state: ndsStatePreauthenticated, wantStatus: 409},
		{name: "authenticated session can be disconnected", state: ndsStateAuthenticated, wantStatus: 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/admin/sessions/deauthenticate", strings.NewReader("{\"mac\":\"02:00:00:00:00:01\"}"))
			rec := httptest.NewRecorder()
			called := false
			adminSessionsDeauthenticateHandlerWithDeps(rec, req,
				func() ([]adminOpenNDSClientRecord, error) {
					return []adminOpenNDSClientRecord{{MAC: "02:00:00:00:00:01", State: test.state}}, nil
				},
				func(mac string) error {
					called = true
					if mac != "02:00:00:00:00:01" {
						t.Fatalf("deauthentication target = %q", mac)
					}
					return nil
				},
			)
			if rec.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d: %s", rec.Code, test.wantStatus, rec.Body.String())
			}
			if called != (test.state == ndsStateAuthenticated) {
				t.Fatalf("deauthentication called = %v for state %q", called, test.state)
			}
		})
	}
}
