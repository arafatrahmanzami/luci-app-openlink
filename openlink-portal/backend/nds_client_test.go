package main

import "testing"

func TestParseNDSClientJSON(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef"

	tests := []struct {
		name    string
		token   string
		payload string
		wantErr bool
	}{
		{
			name:  "valid preauthenticated client",
			token: token,
			payload: `{
				"mac":"02:AA:BB:CC:DD:EE",
				"ip":"192.0.2.44",
				"token":"0123456789abcdef0123456789abcdef",
				"state":"Preauthenticated"
			}`,
		},
		{
			name:    "token mismatch",
			token:   token,
			payload: `{"mac":"02:00:00:00:00:01","ip":"192.0.2.1","token":"different-token-123","state":"Preauthenticated"}`,
			wantErr: true,
		},
		{
			name:    "already authenticated",
			token:   token,
			payload: `{"mac":"02:00:00:00:00:01","ip":"192.0.2.1","token":"0123456789abcdef0123456789abcdef","state":"Authenticated"}`,
			wantErr: true,
		},
		{
			name:    "invalid IPv4",
			token:   token,
			payload: `{"mac":"02:00:00:00:00:01","ip":"not-an-ip","token":"0123456789abcdef0123456789abcdef","state":"Preauthenticated"}`,
			wantErr: true,
		},
		{
			name:    "IPv6 rejected",
			token:   token,
			payload: `{"mac":"02:00:00:00:00:01","ip":"2001:db8::1","token":"0123456789abcdef0123456789abcdef","state":"Preauthenticated"}`,
			wantErr: true,
		},
		{
			name:    "invalid MAC",
			token:   token,
			payload: `{"mac":"invalid","ip":"192.0.2.1","token":"0123456789abcdef0123456789abcdef","state":"Preauthenticated"}`,
			wantErr: true,
		},
		{
			name:    "invalid JSON",
			token:   token,
			payload: `{`,
			wantErr: true,
		},
		{
			name:    "short token",
			token:   "short",
			payload: `{"mac":"02:00:00:00:00:01","ip":"192.0.2.1","token":"short","state":"Preauthenticated"}`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseNDSClientJSON([]byte(tt.payload), tt.token)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got client: %#v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.IP != "192.0.2.44" {
				t.Fatalf("got IP %q, want 192.0.2.44", got.IP)
			}
			if got.MAC != "02:aa:bb:cc:dd:ee" {
				t.Fatalf("got MAC %q, want normalized lowercase MAC", got.MAC)
			}
			if got.Token != tt.token || got.State != "Preauthenticated" {
				t.Fatalf("unexpected client identity: %#v", got)
			}
		})
	}
}

func TestParseNDSAuthenticatedClientJSON(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef"

	valid := []byte(`{
		"mac":"02:AA:BB:CC:DD:EE",
		"ip":"192.0.2.44",
		"token":"0123456789abcdef0123456789abcdef",
		"state":"Authenticated"
	}`)

	got, err := parseNDSClientJSONState(
		valid, token, ndsStateAuthenticated,
	)
	if err != nil {
		t.Fatalf("authenticated client rejected: %v", err)
	}
	if got.State != ndsStateAuthenticated ||
		got.IP != "192.0.2.44" ||
		got.MAC != "02:aa:bb:cc:dd:ee" {
		t.Fatalf("unexpected authenticated client: %#v", got)
	}
}

func TestNDSClientStateSeparation(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef"

	tests := []struct {
		name          string
		state         string
		expectedState string
		wantErr       bool
	}{
		{
			name:          "preauthenticated accepted for redemption",
			state:         ndsStatePreauthenticated,
			expectedState: ndsStatePreauthenticated,
		},
		{
			name:          "authenticated rejected for redemption",
			state:         ndsStateAuthenticated,
			expectedState: ndsStatePreauthenticated,
			wantErr:       true,
		},
		{
			name:          "authenticated accepted for recovery",
			state:         ndsStateAuthenticated,
			expectedState: ndsStateAuthenticated,
		},
		{
			name:          "preauthenticated rejected for recovery",
			state:         ndsStatePreauthenticated,
			expectedState: ndsStateAuthenticated,
			wantErr:       true,
		},
		{
			name:          "unknown state rejected",
			state:         "Unknown",
			expectedState: ndsStateAuthenticated,
			wantErr:       true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := []byte(
				`{"mac":"02:00:00:00:00:01",` +
					`"ip":"192.0.2.1",` +
					`"token":"` + token + `",` +
					`"state":"` + tt.state + `"}`,
			)

			_, err := parseNDSClientJSONState(
				payload, token, tt.expectedState,
			)
			if tt.wantErr && err == nil {
				t.Fatal("expected state validation to fail")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected state validation error: %v", err)
			}
		})
	}
}

func TestParseNDSClientListPresenceConfirmsAbsentToken(t *testing.T) {
	const target = "0123456789abcdef0123456789abcdef"
	payload := []byte(`{
		"client_list_length":"1",
		"clients":{
			"02:00:00:00:00:01":{
				"mac":"02:00:00:00:00:01",
				"ip":"192.0.2.1",
				"token":"fedcba9876543210fedcba9876543210",
				"state":"Authenticated"
			}
		}
	}`)
	client, present, err := parseNDSClientListPresence(payload, target)
	if err != nil {
		t.Fatalf("valid list rejected: %v", err)
	}
	if present || client.Token != "" {
		t.Fatalf("expected validated absence, got present=%v client=%#v", present, client)
	}
}

func TestParseNDSClientListPresenceFindsTargetToken(t *testing.T) {
	const target = "0123456789abcdef0123456789abcdef"
	payload := []byte(`{
		"client_list_length":"1",
		"clients":{
			"02:AA:BB:CC:DD:EE":{
				"mac":"02:AA:BB:CC:DD:EE",
				"ip":"192.0.2.44",
				"token":"0123456789abcdef0123456789abcdef",
				"state":"Authenticated"
			}
		}
	}`)
	client, present, err := parseNDSClientListPresence(payload, target)
	if err != nil {
		t.Fatalf("valid target record rejected: %v", err)
	}
	if !present || client.Token != target || client.State != ndsStateAuthenticated ||
		client.IP != "192.0.2.44" || client.MAC != "02:aa:bb:cc:dd:ee" {
		t.Fatalf("unexpected client-list match: present=%v client=%#v", present, client)
	}
}

func TestParseNDSClientListPresenceAllowsOtherKnownOpenNDSStates(t *testing.T) {
	const target = "0123456789abcdef0123456789abcdef"
	payload := []byte(`{
		"client_list_length":"2",
		"clients":{
			"02:00:00:00:00:01":{
				"mac":"02:00:00:00:00:01",
				"ip":"192.0.2.1",
				"token":"fedcba9876543210fedcba9876543210",
				"state":"Trusted"
			},
			"02:00:00:00:00:02":{
				"mac":"02:00:00:00:00:02",
				"ip":"192.0.2.2",
				"token":"none",
				"state":"AuthBlocked"
			}
		}
	}`)
	_, present, err := parseNDSClientListPresence(payload, target)
	if err != nil {
		t.Fatalf("known unrelated OpenNDS states invalidated the full list: %v", err)
	}
	if present {
		t.Fatal("unrelated trusted/blocked clients must not match the target voucher token")
	}
}

func TestParseNDSClientListPresenceRejectsIncompleteOrAmbiguousList(t *testing.T) {
	const target = "0123456789abcdef0123456789abcdef"
	tests := []struct {
		name    string
		payload string
	}{
		{
			name:    "count mismatch",
			payload: `{"client_list_length":"1","clients":{}}`,
		},
		{
			name:    "missing clients object",
			payload: `{"client_list_length":"0"}`,
		},
		{
			name:    "invalid record",
			payload: `{"client_list_length":"1","clients":{"02:00:00:00:00:01":{"mac":"02:00:00:00:00:01","ip":"bad","token":"other-token-123","state":"Authenticated"}}}`,
		},
		{
			name:    "bad JSON",
			payload: `{`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := parseNDSClientListPresence([]byte(tt.payload), target); err == nil {
				t.Fatal("incomplete or invalid client list was accepted")
			}
		})
	}
}

func TestParseNDSClientJSONStateRejectsUnexpectedExpectedState(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef"

	_, err := parseNDSClientJSONState(
		[]byte(`{}`), token, "AnyState",
	)
	if err == nil {
		t.Fatal("unsupported expected state must be rejected")
	}
}
