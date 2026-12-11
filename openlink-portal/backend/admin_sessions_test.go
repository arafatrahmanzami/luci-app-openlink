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

func TestAnnotateAdminSessionDeviceNamesUsesSavedRegistry(t *testing.T) {
	views := []adminSessionView{
		{MAC: "02:00:00:00:00:01"},
		{MAC: "02:00:00:00:00:02"},
	}
	registry := adminDeviceRegistry{
		Version: 1,
		Devices: []adminDeviceRecord{
			{MAC: "02:00:00:00:00:01", Name: "Living room phone"},
		},
	}
	annotateAdminSessionDeviceNames(views, registry)
	if views[0].DeviceName != "Living room phone" || views[1].DeviceName != "" {
		t.Fatalf("device labels = %#v", views)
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


func TestParseAdminOpenNDSClientsParsesOpenNDS112SessionTelemetry(t *testing.T) {
	data := []byte(\`{
		"client_list_length":"1",
		"clients":{
			"02:00:00:00:00:01":{
				"mac":"02:00:00:00:00:01",
				"ip":"192.168.254.20",
				"token":"session-token-0001",
				"state":"Authenticated",
				"clientif":"wlan1-2",
				"client_type":"cpd_can",
				"session_start":"1797030000",
				"session_end":"1797033600",
				"last_active":"1797030300",
				"download_this_session":"12345",
				"upload_this_session":"6789",
				"download_session_avg":"12.34",
				"upload_session_avg":"2.50",
				"download_rate_limit_threshold":"15000",
				"upload_rate_limit_threshold":"5000",
				"download_quota":"204800",
				"upload_quota":"102400"
			}
		}
	}\`)
	clients, err := parseAdminOpenNDSClients(data)
	if err != nil {
		t.Fatalf("parseAdminOpenNDSClients() error = %v", err)
	}
	if len(clients) != 1 {
		t.Fatalf("client count = %d, want 1", len(clients))
	}
	client := clients[0]
	if !client.SessionUsageAvailable || client.SessionDownloadKB != 12345 || client.SessionUploadKB != 6789 {
		t.Fatalf("session counters = %#v", client)
	}
	if client.ClientInterface != "wlan1-2" || client.ClientType != "cpd_can" {
		t.Fatalf("OpenNDS interface/type = %q / %q", client.ClientInterface, client.ClientType)
	}
	if client.SessionStartedAt == nil || client.SessionStartedAt.Unix() != 1797030000 ||
		client.SessionEndsAt == nil || client.SessionEndsAt.Unix() != 1797033600 ||
		client.LastActiveAt == nil || client.LastActiveAt.Unix() != 1797030300 {
		t.Fatalf("OpenNDS timestamps = %#v", client)
	}
	if client.SessionDownloadAverageKbps == nil || *client.SessionDownloadAverageKbps != 12.34 ||
		client.SessionUploadAverageKbps == nil || *client.SessionUploadAverageKbps != 2.5 {
		t.Fatalf("session averages = %#v / %#v", client.SessionDownloadAverageKbps, client.SessionUploadAverageKbps)
	}
	if client.DownloadRateLimitKbps == nil || *client.DownloadRateLimitKbps != 15000 ||
		client.UploadRateLimitKbps == nil || *client.UploadRateLimitKbps != 5000 {
		t.Fatalf("rate thresholds = %#v / %#v", client.DownloadRateLimitKbps, client.UploadRateLimitKbps)
	}
	if client.DownloadQuotaKB == nil || *client.DownloadQuotaKB != 204800 ||
		client.UploadQuotaKB == nil || *client.UploadQuotaKB != 102400 {
		t.Fatalf("quota limits = %#v / %#v", client.DownloadQuotaKB, client.UploadQuotaKB)
	}
}

func TestParseAdminOpenNDSClientsTreatsNullLimitsAsUnlimited(t *testing.T) {
	data := []byte(\`{
		"clients":{
			"02:00:00:00:00:01":{
				"mac":"02:00:00:00:00:01",
				"ip":"192.168.254.20",
				"state":"Authenticated",
				"session_end":"null",
				"download_rate_limit_threshold":"null",
				"upload_rate_limit_threshold":"null",
				"download_quota":"null",
				"upload_quota":"null",
				"download_this_session":"0",
				"upload_this_session":"0",
				"download_session_avg":"0.00",
				"upload_session_avg":"0.00"
			}
		}
	}\`)
	clients, err := parseAdminOpenNDSClients(data)
	if err != nil {
		t.Fatal(err)
	}
	client := clients[0]
	if client.SessionEndsAt != nil || client.DownloadRateLimitKbps != nil ||
		client.UploadRateLimitKbps != nil || client.DownloadQuotaKB != nil || client.UploadQuotaKB != nil {
		t.Fatalf("null OpenNDS limits must remain unlimited/unset: %#v", client)
	}
	if !client.SessionUsageAvailable || client.SessionDownloadKB != 0 || client.SessionUploadKB != 0 {
		t.Fatalf("zero session counters are valid recorded values: %#v", client)
	}
}

func TestParseAdminOpenNDSClientsRejectsMalformedTelemetry(t *testing.T) {
	base := \`{"clients":{"02:00:00:00:00:01":{"mac":"02:00:00:00:00:01","ip":"192.168.254.20","state":"Authenticated","download_this_session":"1","upload_this_session":"1","download_session_avg":"1.0","upload_session_avg":"1.0"}}}\`
	tests := []struct {
		name string
		old  string
		new  string
	}{
		{name: "download counter", old: \`"download_this_session":"1"\`, new: \`"download_this_session":"bad"\`},
		{name: "upload counter", old: \`"upload_this_session":"1"\`, new: \`"upload_this_session":"-1"\`},
		{name: "NaN average", old: \`"download_session_avg":"1.0"\`, new: \`"download_session_avg":"NaN"\`},
		{name: "negative rate limit", old: \`"upload_session_avg":"1.0"\`, new: \`"upload_session_avg":"-1.0"\`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := strings.Replace(base, test.old, test.new, 1)
			if _, err := parseAdminOpenNDSClients([]byte(input)); err == nil {
				t.Fatal("malformed telemetry was accepted")
			}
		})
	}
}

func TestBuildAdminSessionViewsIncludesSessionTelemetryWithoutSecrets(t *testing.T) {
	started := time.Unix(1797030000, 0).UTC()
	ends := time.Unix(1797033600, 0).UTC()
	lastActive := time.Unix(1797030300, 0).UTC()
	average := 12.34
	uploadAverage := 2.5
	downloadLimit := uint64(15000)
	uploadLimit := uint64(5000)
	downloadQuota := uint64(204800)
	uploadQuota := uint64(102400)
	clients := []adminOpenNDSClientRecord{{
		MAC: "02:00:00:00:00:01", IP: "192.168.254.20",
		Token: "session-token-0001", State: ndsStateAuthenticated,
		ClientInterface: "wlan1-2", ClientType: "cpd_can",
		SessionStartedAt: &started, SessionEndsAt: &ends, LastActiveAt: &lastActive,
		SessionUsageAvailable: true, SessionDownloadKB: 12345, SessionUploadKB: 6789,
		SessionDownloadAverageKbps: &average, SessionUploadAverageKbps: &uploadAverage,
		DownloadRateLimitKbps: &downloadLimit, UploadRateLimitKbps: &uploadLimit,
		DownloadQuotaKB: &downloadQuota, UploadQuotaKB: &uploadQuota,
	}}
	vouchers := []Voucher{{
		ID: 42, Code: "PRIVATE-CODE", Name: "One hour",
		Duration: 60, StartTime: started,
		DeviceBindings: []DeviceBinding{{
			MAC: clients[0].MAC, IP: clients[0].IP, SessionToken: clients[0].Token,
		}},
	}}
	views := buildAdminSessionViews(clients, vouchers, started.Add(5*time.Minute))
	if len(views) != 1 || !views[0].VoucherLinked || !views[0].SessionUsageAvailable {
		t.Fatalf("session view = %#v", views)
	}
	view := views[0]
	if view.ClientInterface != "wlan1-2" || view.ClientType != "cpd_can" ||
		view.SessionDownloadKB != 12345 || view.SessionUploadKB != 6789 ||
		view.SessionStartedAt == nil || !view.SessionStartedAt.Equal(started) ||
		view.ExpiresAt == nil || !view.ExpiresAt.Equal(ends) ||
		view.LastActiveAt == nil || !view.LastActiveAt.Equal(lastActive) ||
		view.RemainingSeconds != int64(55*time.Minute/time.Second) {
		t.Fatalf("session telemetry view = %#v", view)
	}
	encoded, err := json.Marshal(views)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{clients[0].Token, "PRIVATE-CODE"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("session telemetry response exposed %q", secret)
		}
	}
}
