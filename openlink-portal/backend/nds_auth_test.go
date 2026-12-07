package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestFindNDSUCISection(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "named section",
			data: "opennds.setup=opennds\nopennds.setup.enabled='1'\n",
			want: "setup",
		},
		{
			name: "anonymous section",
			data: "opennds.@opennds[0]=opennds\n",
			want: "@opennds[0]",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := findNDSUCISection([]byte(tt.data))
			if err != nil {
				t.Fatalf("findNDSUCISection: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got section %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFindNDSUCISectionRejectsMissingSection(t *testing.T) {
	if _, err := findNDSUCISection([]byte("opennds.setup.enabled='1'\n")); err == nil {
		t.Fatal("expected missing section error")
	}
}

func TestSelectNDSAuthLimitsPreservesDefaults(t *testing.T) {
	defaults := ndsAuthLimits{
		UploadRate:    11,
		DownloadRate:  22,
		UploadQuota:   333,
		DownloadQuota: 444,
	}

	got := selectNDSAuthLimits(0, 0, defaults)
	if got != defaults {
		t.Fatalf("OpenNDS defaults changed: got %#v, want %#v", got, defaults)
	}

	got = selectNDSAuthLimits(100, 0, defaults)
	want := ndsAuthLimits{
		UploadRate:    100,
		DownloadRate:  0,
		UploadQuota:   333,
		DownloadQuota: 444,
	}
	if got != want {
		t.Fatalf("OpenLink override mismatch: got %#v, want %#v", got, want)
	}
}

func TestBuildNDSAuthArgsIncludesVoucherIdentityAndAllLimits(t *testing.T) {
	hash := strings.Repeat("a", 64)
	voucher := Voucher{ID: 27, Duration: 90, IdleTimeout: 45}
	limits := ndsAuthLimits{
		UploadRate:    128,
		DownloadRate:  256,
		UploadQuota:   1024,
		DownloadQuota: 2048,
	}

	got, err := buildNDSAuthArgs("0123456789abcdef", voucher, limits, hash)
	if err != nil {
		t.Fatalf("buildNDSAuthArgs: %v", err)
	}

	want := []string{
		"auth",
		"0123456789abcdef",
		"90",
		"128",
		"256",
		"1024",
		"2048",
		"ol1:27:" + hash,
		"45",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("arguments mismatch:\ngot:  %#v\nwant: %#v", got, want)
	}
}

func TestBuildNDSAuthArgsUsesZeroForGlobalIdleTimeout(t *testing.T) {
	hash := strings.Repeat("d", 64)
	got, err := buildNDSAuthArgs("valid-token", Voucher{ID: 9, Duration: 60}, ndsAuthLimits{}, hash)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 9 || got[8] != "0" {
		t.Fatalf("zero idle timeout must be ninth argument for global inheritance: %#v", got)
	}
}

func TestBuildNDSAuthArgsRejectsInvalidValues(t *testing.T) {
	hash := strings.Repeat("b", 64)
	validVoucher := Voucher{ID: 1, Duration: 60}
	validLimits := ndsAuthLimits{}

	tests := []struct {
		name    string
		target  string
		voucher Voucher
		limits  ndsAuthLimits
		hash    string
	}{
		{"comma in target", "token,extra", validVoucher, validLimits, hash},
		{"zero voucher ID", "valid-token", Voucher{Duration: 60}, validLimits, hash},
		{"zero duration", "valid-token", Voucher{ID: 1}, validLimits, hash},
		{"invalid hash length", "valid-token", validVoucher, validLimits, "abcd"},
		{"negative upload rate", "valid-token", validVoucher, ndsAuthLimits{UploadRate: -1}, hash},
		{"rate exceeds C int", "valid-token", validVoucher, ndsAuthLimits{DownloadRate: 2147483648}, hash},
		{"negative quota", "valid-token", validVoucher, ndsAuthLimits{UploadQuota: -1}, hash},
		{"negative idle timeout", "valid-token", Voucher{ID: 1, Duration: 60, IdleTimeout: -1}, validLimits, hash},
		{"idle timeout seconds overflow", "valid-token", Voucher{ID: 1, Duration: 60, IdleTimeout: maxNDSIdleTimeoutMinutes + 1}, validLimits, hash},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := buildNDSAuthArgs(tt.target, tt.voucher, tt.limits, tt.hash); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestSelectVoucherNDSAuthLimitsAppliesIndependentVoucherOverrides(t *testing.T) {
	inherited := ndsAuthLimits{
		UploadRate:    111,
		DownloadRate:  222,
		UploadQuota:   333,
		DownloadQuota: 444,
	}
	tests := []struct {
		name         string
		voucher      Voucher
		wantUpload   int64
		wantDownload int64
	}{
		{"inherit both", Voucher{}, 111, 222},
		{"override upload only", Voucher{UploadLimit: 50}, 50, 222},
		{"override download only", Voucher{DownloadLimit: 80}, 111, 80},
		{"override both", Voucher{UploadLimit: 50, DownloadLimit: 80}, 50, 80},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := selectVoucherNDSAuthLimits(tt.voucher, inherited)
			if got.UploadRate != tt.wantUpload || got.DownloadRate != tt.wantDownload {
				t.Fatalf("got upload/download %d/%d, want %d/%d",
					got.UploadRate, got.DownloadRate, tt.wantUpload, tt.wantDownload)
			}
			if got.UploadQuota != inherited.UploadQuota || got.DownloadQuota != inherited.DownloadQuota {
				t.Fatalf("voucher rate override changed inherited quotas: %#v", got)
			}
		})
	}
}

func TestBuildNDSAuthArgsRejectsInvalidVoucherSpeedLimits(t *testing.T) {
	hash := strings.Repeat("c", 64)
	for _, voucher := range []Voucher{
		{ID: 1, Duration: 60, UploadLimit: -1},
		{ID: 1, Duration: 60, DownloadLimit: -1},
	} {
		if _, err := buildNDSAuthArgs("valid-token", voucher, ndsAuthLimits{}, hash); err == nil {
			t.Fatalf("expected invalid voucher speed limit to be rejected: %#v", voucher)
		}
	}
}

func TestParseNDSAuthLimitsFromOneUCIShowSnapshot(t *testing.T) {
	data := []byte(`opennds.setup='opennds'
opennds.setup.enabled='1'
opennds.setup.uploadrate='128'
opennds.setup.downloadrate='256'
opennds.setup.uploadquota='1048576'
opennds.setup.downloadquota='2097152'
opennds.other='opennds'
opennds.other.uploadrate='999'
`)

	got, err := parseNDSAuthLimits(data)
	if err != nil {
		t.Fatalf("parseNDSAuthLimits: %v", err)
	}
	want := ndsAuthLimits{
		UploadRate:    128,
		DownloadRate:  256,
		UploadQuota:   1048576,
		DownloadQuota: 2097152,
	}
	if got != want {
		t.Fatalf("limits = %#v, want %#v", got, want)
	}
}

func TestParseNDSAuthLimitsUsesZeroForUnsetOptions(t *testing.T) {
	got, err := parseNDSAuthLimits([]byte(`opennds.@opennds[0]='opennds'
opennds.@opennds[0].enabled='1'
opennds.@opennds[0].uploadrate='64'
`))
	if err != nil {
		t.Fatalf("parseNDSAuthLimits: %v", err)
	}
	want := ndsAuthLimits{UploadRate: 64}
	if got != want {
		t.Fatalf("limits = %#v, want %#v", got, want)
	}
}

func TestParseNDSAuthLimitsRejectsMalformedOrDuplicateValues(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{
			name: "malformed numeric value",
			data: "opennds.setup='opennds'\nopennds.setup.uploadrate='fast'\n",
		},
		{
			name: "negative value",
			data: "opennds.setup='opennds'\nopennds.setup.downloadquota='-1'\n",
		},
		{
			name: "rate exceeds C int",
			data: "opennds.setup='opennds'\nopennds.setup.uploadrate='2147483648'\n",
		},
		{
			name: "duplicate option",
			data: "opennds.setup='opennds'\nopennds.setup.uploadrate='10'\nopennds.setup.uploadrate='20'\n",
		},
		{
			name: "unquoted option",
			data: "opennds.setup='opennds'\nopennds.setup.uploadrate=10\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseNDSAuthLimits([]byte(tt.data)); err == nil {
				t.Fatal("invalid OpenNDS UCI data was accepted")
			}
		})
	}
}

func TestParseNDSClientJSONAnyStateValidatesIdentityAndRecognizedStates(t *testing.T) {
	base := `{"token":"valid-token-123","ip":"192.0.2.10","mac":"02:00:00:00:00:10","state":"Authenticated"}`
	client, err := parseNDSClientJSONAnyState([]byte(base), "valid-token-123")
	if err != nil {
		t.Fatalf("parse authenticated client: %v", err)
	}
	if client.State != ndsStateAuthenticated || client.IP != "192.0.2.10" ||
		client.MAC != "02:00:00:00:00:10" {
		t.Fatalf("unexpected parsed client: %#v", client)
	}

	preauth := strings.Replace(base, "Authenticated", "Preauthenticated", 1)
	client, err = parseNDSClientJSONAnyState([]byte(preauth), "valid-token-123")
	if err != nil || client.State != ndsStatePreauthenticated {
		t.Fatalf("parse preauthenticated client = %#v, %v", client, err)
	}

	unknown := strings.Replace(base, "Authenticated", "Trusted", 1)
	if _, err := parseNDSClientJSONAnyState([]byte(unknown), "valid-token-123"); err == nil {
		t.Fatal("unknown OpenNDS state was accepted")
	}
	if _, err := parseNDSClientJSONAnyState([]byte(base), "different-token-123"); err == nil {
		t.Fatal("mismatched OpenNDS token was accepted")
	}
}

func TestAuthorizeNDSClientWithRetryAcceptsAuthoritativeAuthenticatedState(t *testing.T) {
	client := ndsClientInfo{
		Token: "valid-token-123",
		IP:    "192.0.2.10",
		MAC:   "02:00:00:00:00:10",
		State: ndsStatePreauthenticated,
	}
	calls := 0
	authorized, verified, err := authorizeNDSClientWithRetry(
		client,
		[]string{"auth", "rhid", "5", "128", "256", "0", "0", "olt1:test"},
		func(_ string, args ...string) ([]byte, error) {
			calls++
			return []byte("No"), errors.New("response lost after command timeout")
		},
		func(token string) (ndsClientInfo, error) {
			if token != client.Token {
				t.Fatalf("state lookup token = %q, want %q", token, client.Token)
			}
			actual := client
			actual.State = ndsStateAuthenticated
			return actual, nil
		},
		func(time.Duration) {},
	)
	if !authorized || !verified || err != nil {
		t.Fatalf("got authorized=%v verified=%v err=%v, want confirmed authenticated", authorized, verified, err)
	}
	if calls != ndsAuthAttempts {
		t.Fatalf("auth attempts = %d, want %d", calls, ndsAuthAttempts)
	}
}

func TestAuthorizeNDSClientWithRetryVerifiesPreauthenticatedFailure(t *testing.T) {
	client := ndsClientInfo{
		Token: "valid-token-123",
		IP:    "192.0.2.10",
		MAC:   "02:00:00:00:00:10",
		State: ndsStatePreauthenticated,
	}
	deauthCalls := 0
	authorized, verified, err := authorizeNDSClientWithRetry(
		client,
		[]string{"auth", "rhid", "5", "128", "256", "0", "0", "olt1:test"},
		func(_ string, args ...string) ([]byte, error) {
			if args[0] == "auth" {
				return []byte("No"), nil
			}
			deauthCalls++
			return []byte("Client 192.0.2.10 deauthenticated.\n"), nil
		},
		func(string) (ndsClientInfo, error) { return client, nil },
		func(time.Duration) {},
	)
	if authorized || !verified || err == nil {
		t.Fatalf("got authorized=%v verified=%v err=%v, want verified captive rejection", authorized, verified, err)
	}
	if deauthCalls != 0 {
		t.Fatalf("deauth called %d times despite authoritative Preauthenticated state", deauthCalls)
	}
}

func TestAuthorizeNDSClientWithRetryUsesConfirmedDeauthAsFallback(t *testing.T) {
	client := ndsClientInfo{
		Token: "valid-token-123",
		IP:    "192.0.2.10",
		MAC:   "02:00:00:00:00:10",
		State: ndsStatePreauthenticated,
	}
	deauthCalls := 0
	authorized, verified, err := authorizeNDSClientWithRetry(
		client,
		[]string{"auth", "rhid", "5", "128", "256", "0", "0", "olt1:test"},
		func(_ string, args ...string) ([]byte, error) {
			if args[0] == "auth" {
				return []byte("No"), errors.New("auth command timeout")
			}
			deauthCalls++
			return []byte("Yes"), nil
		},
		func(string) (ndsClientInfo, error) {
			return ndsClientInfo{}, errors.New("state query timed out")
		},
		func(time.Duration) {},
	)
	if authorized || !verified || err == nil {
		t.Fatalf("got authorized=%v verified=%v err=%v, want confirmed deauth", authorized, verified, err)
	}
	if deauthCalls != 1 {
		t.Fatalf("deauth calls = %d, want 1", deauthCalls)
	}
}

func TestAuthorizeNDSClientWithRetryRetainsUnknownOutcome(t *testing.T) {
	client := ndsClientInfo{
		Token: "valid-token-123",
		IP:    "192.0.2.10",
		MAC:   "02:00:00:00:00:10",
		State: ndsStatePreauthenticated,
	}
	deauthCalls := 0
	authorized, verified, err := authorizeNDSClientWithRetry(
		client,
		[]string{"auth", "rhid", "5", "128", "256", "0", "0", "olt1:test"},
		func(_ string, args ...string) ([]byte, error) {
			if args[0] == "auth" {
				return []byte("No"), errors.New("auth command timeout")
			}
			deauthCalls++
			return []byte("No"), nil
		},
		func(string) (ndsClientInfo, error) {
			return ndsClientInfo{}, errors.New("state query unavailable")
		},
		func(time.Duration) {},
	)
	if authorized || verified || err == nil {
		t.Fatalf("got authorized=%v verified=%v err=%v, want unknown outcome", authorized, verified, err)
	}
	if deauthCalls != 1 {
		t.Fatalf("deauth calls = %d, want 1", deauthCalls)
	}
}

func TestAuthorizeNDSClientWithRetryRejectsDifferentClientIdentity(t *testing.T) {
	client := ndsClientInfo{
		Token: "valid-token-123",
		IP:    "192.0.2.10",
		MAC:   "02:00:00:00:00:10",
		State: ndsStatePreauthenticated,
	}
	actual := client
	actual.State = ndsStateAuthenticated
	actual.IP = "192.0.2.11"
	deauthCalls := 0
	authorized, verified, err := authorizeNDSClientWithRetry(
		client,
		[]string{"auth", "rhid", "5", "128", "256", "0", "0", "olt1:test"},
		func(_ string, args ...string) ([]byte, error) {
			if args[0] == "auth" {
				return []byte("No"), nil
			}
			deauthCalls++
			return []byte("Yes"), nil
		},
		func(string) (ndsClientInfo, error) { return actual, nil },
		func(time.Duration) {},
	)
	if authorized || !verified || err == nil {
		t.Fatalf("got authorized=%v verified=%v err=%v, want confirmed deauth for mismatched identity", authorized, verified, err)
	}
	if deauthCalls != 1 {
		t.Fatalf("deauth calls = %d, want 1", deauthCalls)
	}
}

func TestNDSCTLDeauthSucceededUsesDeauthenticatedResponse(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   bool
	}{
		{name: "compact affirmative", output: "Yes", want: true},
		{name: "formatted deauth affirmative", output: "Client 192.0.2.10 deauthenticated.\n", want: true},
		{name: "not found", output: "Client 192.0.2.10 not found.\n", want: false},
		{name: "auth sentence is not deauth", output: "Client 192.0.2.10 authenticated.\n", want: false},
		{name: "negative response", output: "No", want: false},
		{name: "empty response", output: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ndsctlDeauthSucceeded([]byte(tt.output)); got != tt.want {
				t.Fatalf("ndsctlDeauthSucceeded(%q) = %v, want %v", tt.output, got, tt.want)
			}
		})
	}
}

func TestNDSCTLAuthSucceededRejectsDeauthSentence(t *testing.T) {
	if ndsctlAuthSucceeded([]byte("Client 192.0.2.10 deauthenticated.\n")) {
		t.Fatal("deauth response was incorrectly accepted as an auth response")
	}
}

func TestVoucherReconnectSessionDoesNotExtendOriginalExpiry(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	hash := strings.Repeat("d", 64)
	voucher := Voucher{
		ID:        51,
		Duration:  90,
		StartTime: now.Add(-30 * time.Minute),
	}

	got, err := voucherSessionMinutesRemaining(voucher, now)
	if err != nil {
		t.Fatalf("remaining session duration: %v", err)
	}
	if got != 60 {
		t.Fatalf("remaining session = %d minutes, want 60", got)
	}

	args, err := buildNDSAuthArgsAt("valid-token", voucher, ndsAuthLimits{}, hash, now)
	if err != nil {
		t.Fatalf("build reconnect auth args: %v", err)
	}
	if args[2] != "60" {
		t.Fatalf("OpenNDS session duration = %q, want remaining 60 minutes", args[2])
	}

	// If less than one whole minute remains, do not accidentally grant a new
	// one-minute session that extends beyond the voucher's original expiry.
	voucher.StartTime = now.Add(-89*time.Minute - 1*time.Second)
	if _, err := voucherSessionMinutesRemaining(voucher, now); err == nil {
		t.Fatal("voucher with less than one minute remaining was accepted")
	}

	voucher.StartTime = now.Add(-90 * time.Minute)
	if _, err := voucherSessionMinutesRemaining(voucher, now); err == nil {
		t.Fatal("voucher at its original expiry was accepted")
	}

	// A backwards wall-clock adjustment must not grant more than the original
	// duration on a reconnect.
	voucher.StartTime = now.Add(10 * time.Minute)
	got, err = voucherSessionMinutesRemaining(voucher, now)
	if err != nil {
		t.Fatalf("future start time: %v", err)
	}
	if got != 90 {
		t.Fatalf("clock rollback extended grant: got %d minutes, want 90", got)
	}
}
