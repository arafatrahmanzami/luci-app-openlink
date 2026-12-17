package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func isolateNftIntegrationVoucher(t *testing.T, voucher Voucher) {
	t.Helper()
	oldPath := voucherDBPath
	oldCache := vouchersCache
	voucherDBPath = filepath.Join(t.TempDir(), "voucher.json")
	vouchersCache = []Voucher{voucher}
	t.Cleanup(func() {
		voucherDBPath = oldPath
		vouchersCache = oldCache
	})
}

func TestReconcileVoucherQuotaSessionsRestoresChangedDHCPAddress(t *testing.T) {
	const token = "session-token-dhcp"
	hash := strings.Repeat("b", 64)
	voucher := Voucher{ID: 62, DataLimit: 10, DeviceBindings: []DeviceBinding{{
		DeviceHash: hash, IP: "192.0.2.62", MAC: "02:00:00:00:00:62", SessionToken: token,
	}}}
	isolateNftIntegrationVoucher(t, voucher)
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_62","bytes":10000000,"used":500,"inv":false}}`),
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_62","bytes":10000000,"used":500,"inv":false}}`),
		{output: testNftClientQuotaMap("", "")}, {},
		{output: testNftClientQuotaMap("olq_62", "192.0.2.62")}, {},
	}}
	resolve := func(gotToken string) (ndsClientInfo, error) {
		if gotToken != token {
			t.Fatalf("resolve token = %q", gotToken)
		}
		return ndsClientInfo{Token: token, IP: "192.0.2.63", MAC: "02:00:00:00:00:63", State: ndsStateAuthenticated}, nil
	}
	deauth := func(string) ([]byte, error) { t.Fatal("valid session deauthenticated"); return nil, nil }
	finalize := func(string, *nftRuntime) error { t.Fatal("valid session finalized"); return nil }
	if err := reconcileVoucherQuotaSessions(context.Background(), []Voucher{voucher}, newNftRuntimeWithRunner(fake), resolve, deauth, finalize); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(fake.calls) != 8 {
		t.Fatalf("nft calls = %d, want 8", len(fake.calls))
	}
	if got := vouchersCache[0].DeviceBindings[0].IP; got != "192.0.2.63" {
		t.Fatalf("persisted IP = %q", got)
	}
	if !strings.Contains(string(fake.calls[5].input), `192.0.2.63 : "olq_62"`) {
		t.Fatalf("new mapping not installed: %s", fake.calls[5].input)
	}
	if !strings.Contains(string(fake.calls[7].input), "destroy element inet openlink_quota client_quota { 192.0.2.62 }") {
		t.Fatalf("old mapping not removed: %s", fake.calls[7].input)
	}
}

func TestReconcileVoucherQuotaSessionsFinalizesConfirmedAbsentToken(t *testing.T) {
	const token = "session-token-confirmed-absent"
	voucher := Voucher{ID: 64, DataLimit: 1, DeviceBindings: []DeviceBinding{{
		DeviceHash:   strings.Repeat("d", 64),
		IP:           "192.0.2.64",
		MAC:          "02:00:00:00:00:64",
		SessionToken: token,
	}}}
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_64","bytes":1000000,"used":100,"inv":false}}`),
	}}
	finalized := false
	resolve := func(got string) (ndsClientInfo, error) {
		if got != token {
			t.Fatalf("resolved token=%q", got)
		}
		return ndsClientInfo{}, errNDSClientAbsent
	}
	deauth := func(string) ([]byte, error) {
		t.Fatal("deauth must not be needed after full-list absence confirmation")
		return nil, nil
	}
	finalize := func(got string, _ *nftRuntime) error {
		if got != token {
			t.Fatalf("finalized token=%q", got)
		}
		finalized = true
		return nil
	}
	err := reconcileVoucherQuotaSessions(
		context.Background(),
		[]Voucher{voucher},
		newNftRuntimeWithRunner(fake),
		resolve,
		deauth,
		finalize,
	)
	if err != nil {
		t.Fatalf("reconcile confirmed-absent token: %v", err)
	}
	if !finalized {
		t.Fatal("confirmed-absent voucher session was not finalized")
	}
	if len(fake.calls) != 2 {
		t.Fatalf("nft calls=%d, want 2", len(fake.calls))
	}
}

func TestReconcileVoucherQuotaSessionsDeauthenticatesExhaustedCounter(t *testing.T) {
	const token = "session-token-exhausted"
	hash := strings.Repeat("c", 64)
	voucher := Voucher{ID: 63, DataLimit: 1, DeviceBindings: []DeviceBinding{{
		DeviceHash: hash, IP: "192.0.2.63", MAC: "02:00:00:00:00:63", SessionToken: token,
	}}}
	isolateNftIntegrationVoucher(t, voucher)
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_63","bytes":1000000,"used":1000000,"inv":false}}`),
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_63","bytes":1000000,"used":1000000,"inv":false}}`),
		{output: testNftClientQuotaMap("olq_63", "192.0.2.63")}, {},
	}}
	var didDeauth, didFinalize bool
	resolve := func(string) (ndsClientInfo, error) {
		return ndsClientInfo{Token: token, IP: "192.0.2.63", MAC: "02:00:00:00:00:63", State: ndsStateAuthenticated}, nil
	}
	deauth := func(got string) ([]byte, error) {
		if got != token {
			t.Fatalf("token=%q", got)
		}
		didDeauth = true
		return []byte("Yes"), nil
	}
	finalize := func(got string, _ *nftRuntime) error {
		if got != token {
			t.Fatalf("token=%q", got)
		}
		didFinalize = true
		return nil
	}
	if err := reconcileVoucherQuotaSessions(context.Background(), []Voucher{voucher}, newNftRuntimeWithRunner(fake), resolve, deauth, finalize); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if !didDeauth || !didFinalize {
		t.Fatalf("deauthenticated=%v finalized=%v", didDeauth, didFinalize)
	}
	if len(fake.calls) != 6 {
		t.Fatalf("nft calls = %d, want 6", len(fake.calls))
	}
}

func TestNftRuntimeMapsExhaustedQuotaForRecovery(t *testing.T) {
	fake := &nftFakeRunner{
		responses: []nftFakeResponse{
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_42","bytes":100,"used":100,"inv":false
			}}`),
			{},
		},
	}

	err := newNftRuntimeWithRunner(fake).addClientMapping(
		context.Background(), "192.0.2.42", 42,
	)
	if err != nil {
		t.Fatalf("exhausted quota mapping should still be installed: %v", err)
	}
	if len(fake.calls) != 3 {
		t.Fatalf("got %d nft commands, want 3", len(fake.calls))
	}
	script := string(fake.calls[2].input)
	if !strings.Contains(script, `192.0.2.42 : "olq_42"`) ||
		!strings.Contains(script, "clients { 192.0.2.42 }") {
		t.Fatalf("exhausted client was not mapped:\n%s", script)
	}
}

func TestPrepareVoucherQuotaMappingAddsBeforeAuthorization(t *testing.T) {
	fake := &nftFakeRunner{
		responses: []nftFakeResponse{
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_50","bytes":1000000,"used":0,"inv":false
			}}`),
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_50","bytes":1000000,"used":0,"inv":false
			}}`),
			{output: testNftClientQuotaMap("", "")},
			{},
			{output: testNftClientQuotaMap("olq_50", "192.0.2.50")},
			{},
		},
	}
	voucher := Voucher{ID: 50, DataLimit: 1}
	rollback, err := prepareVoucherQuotaMappingWithRuntime(
		voucher, strings.Repeat("a", 64), "192.0.2.50",
		newNftRuntimeWithRunner(fake),
	)
	if err != nil {
		t.Fatalf("prepare mapping: %v", err)
	}
	if rollback == nil {
		t.Fatal("expected mapping rollback callback")
	}
	if len(fake.calls) != 6 {
		t.Fatalf("got %d commands before rollback, want 6", len(fake.calls))
	}
	if !strings.Contains(string(fake.calls[5].input), "add element") {
		t.Fatalf("mapping was not installed: %s", fake.calls[5].input)
	}
	if err := rollback(); err != nil {
		t.Fatalf("rollback mapping: %v", err)
	}
	if len(fake.calls) != 8 ||
		!strings.Contains(string(fake.calls[7].input), "destroy element") {
		t.Fatalf("mapping rollback was not performed: %#v", fake.calls)
	}
}

func TestPrepareVoucherQuotaMappingKeepsSameActiveIP(t *testing.T) {
	fake := &nftFakeRunner{
		responses: []nftFakeResponse{
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_51","bytes":1000000,"used":0,"inv":false
			}}`),
		},
	}
	voucher := Voucher{
		ID: 51, DataLimit: 1,
		DeviceBindings: []DeviceBinding{{
			DeviceHash:   strings.Repeat("b", 64),
			IP:           "192.0.2.51",
			SessionToken: "existing-session-token",
		}},
	}
	rollback, err := prepareVoucherQuotaMappingWithRuntime(
		voucher, strings.Repeat("b", 64), "192.0.2.51",
		newNftRuntimeWithRunner(fake),
	)
	if err != nil {
		t.Fatalf("prepare same-IP mapping: %v", err)
	}
	if rollback != nil {
		t.Fatal("same active IP should not create a new mapping")
	}
	if len(fake.calls) != 2 {
		t.Fatalf("same IP unexpectedly changed nftables: %d calls", len(fake.calls))
	}
}

func TestFinalizeVoucherNDSDeauthPersistsUsageAndRemovesMapping(t *testing.T) {
	const token = "session-token-41"
	isolateNftIntegrationVoucher(t, Voucher{
		ID: 41, DataLimit: 20, DataUsedBytes: 100,
		DeviceBindings: []DeviceBinding{{
			DeviceHash:   strings.Repeat("a", 64),
			IP:           "192.0.2.41",
			MAC:          "02:00:00:00:00:41",
			SessionToken: token,
		}},
	})

	fake := &nftFakeRunner{
		responses: []nftFakeResponse{
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_41","bytes":20000000,"used":12345,"inv":false
			}}`),
			{output: testNftClientQuotaMap("olq_41", "192.0.2.41")},
			{},
		},
	}

	if err := finalizeVoucherNDSDeauth(token, newNftRuntimeWithRunner(fake)); err != nil {
		t.Fatalf("finalize deauthentication: %v", err)
	}
	got := vouchersCache[0]
	if got.DataUsedBytes != 12345 {
		t.Fatalf("stored usage is %d, want 12345", got.DataUsedBytes)
	}
	binding := got.DeviceBindings[0]
	if binding.IP != "" || binding.MAC != "" || binding.SessionToken != "" {
		t.Fatalf("session binding was not cleared: %#v", binding)
	}
	if len(fake.calls) != 4 {
		t.Fatalf("got %d nft commands, want 4", len(fake.calls))
	}
	if !strings.Contains(string(fake.calls[3].input), "destroy element") {
		t.Fatalf("deauthentication did not remove mapping: %s", fake.calls[3].input)
	}
}

func TestFinalizeVoucherNDSDeauthExhaustsWhenQuotaCounterIsMissing(t *testing.T) {
	const token = "session-token-44"
	isolateNftIntegrationVoucher(t, Voucher{
		ID: 44, DataLimit: 3,
		DeviceBindings: []DeviceBinding{{
			DeviceHash:   strings.Repeat("b", 64),
			IP:           "192.0.2.44",
			SessionToken: token,
		}},
	})
	fake := &nftFakeRunner{
		responses: []nftFakeResponse{
			tableListResponse(true),
			quotaListResponse(""),
			{output: testNftClientQuotaMap("olq_44", "192.0.2.44")},
			{},
		},
	}

	if err := finalizeVoucherNDSDeauth(token, newNftRuntimeWithRunner(fake)); err != nil {
		t.Fatalf("finalize missing quota: %v", err)
	}
	if vouchersCache[0].DataUsedBytes != 3000000 {
		t.Fatalf("missing quota was not failed closed: %d", vouchersCache[0].DataUsedBytes)
	}
	if vouchersCache[0].DeviceBindings[0].SessionToken != "" {
		t.Fatal("deauthenticated binding was not cleared")
	}
}

func TestFinalizeVoucherNDSDeauthUnlimitedVoucherSkipsNft(t *testing.T) {
	const token = "session-token-45"
	isolateNftIntegrationVoucher(t, Voucher{
		ID: 45,
		DeviceBindings: []DeviceBinding{{
			DeviceHash:   strings.Repeat("c", 64),
			IP:           "192.0.2.45",
			SessionToken: token,
		}},
	})
	fake := &nftFakeRunner{}
	if err := finalizeVoucherNDSDeauth(token, newNftRuntimeWithRunner(fake)); err != nil {
		t.Fatalf("finalize unlimited voucher: %v", err)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("unlimited voucher invoked nft: %d calls", len(fake.calls))
	}
	if vouchersCache[0].DeviceBindings[0].SessionToken != "" {
		t.Fatal("unlimited voucher binding was not cleared")
	}
}

func TestPrepareVoucherQuotaMappingMovesIPAtomically(t *testing.T) {
	fake := &nftFakeRunner{
		responses: []nftFakeResponse{
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_52","bytes":1000000,"used":0,"inv":false
			}}`),
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_52","bytes":1000000,"used":0,"inv":false
			}}`),
			{output: testNftClientQuotaMap("olq_52", "192.0.2.52")},
			{output: testNftClientQuotaMap("", "")},
			{},
		},
	}
	hash := strings.Repeat("d", 64)
	voucher := Voucher{
		ID:        52,
		DataLimit: 1,
		DeviceBindings: []DeviceBinding{{
			DeviceHash:   hash,
			IP:           "192.0.2.52",
			MAC:          "02:00:00:00:00:52",
			SessionToken: "old-session-token",
		}},
	}

	rollback, err := prepareVoucherQuotaMappingWithRuntime(
		voucher, hash, "192.0.2.53",
		newNftRuntimeWithRunner(fake),
	)
	if err != nil {
		t.Fatalf("move voucher mapping: %v", err)
	}
	if rollback == nil {
		t.Fatal("expected rollback function for moved mapping")
	}
	if len(fake.calls) != 7 {
		t.Fatalf("got %d nft commands, want 7", len(fake.calls))
	}

	script := string(fake.calls[6].input)
	for _, fragment := range []string{
		"destroy element inet openlink_quota client_quota { 192.0.2.52 }",
		"destroy element inet openlink_quota clients { 192.0.2.52 }",
		`add element inet openlink_quota client_quota { 192.0.2.53 : "olq_52" }`,
		"add element inet openlink_quota clients { 192.0.2.53 }",
	} {
		if !strings.Contains(script, fragment) {
			t.Errorf("atomic IP move missing %q:\n%s", fragment, script)
		}
	}
}

func TestPrepareUnlimitedVoucherSkipsNft(t *testing.T) {
	fake := &nftFakeRunner{}
	rollback, err := prepareVoucherQuotaMappingWithRuntime(
		Voucher{ID: 53, DataLimit: 0},
		strings.Repeat("e", 64),
		"192.0.2.54",
		newNftRuntimeWithRunner(fake),
	)
	if err != nil {
		t.Fatalf("unlimited voucher preparation: %v", err)
	}
	if rollback != nil {
		t.Fatal("unlimited voucher unexpectedly returned a quota rollback")
	}
	if len(fake.calls) != 0 {
		t.Fatalf("unlimited voucher invoked nft %d times", len(fake.calls))
	}
}

func makeNDSDeauthTestRequest(
	method string,
	remote string,
	queryToken string,
	bodyToken string,
) *http.Request {
	form := url.Values{}
	if bodyToken != "" {
		form.Set("token", bodyToken)
	}
	target := "/nds-deauth"
	if queryToken != "" {
		target += "?token=" + url.QueryEscape(queryToken)
	}
	req := httptest.NewRequest(
		method, target, strings.NewReader(form.Encode()),
	)
	req.RemoteAddr = remote
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func TestNDSDeauthHandlerRejectsRemoteRequests(t *testing.T) {
	calls := 0
	finalize := func(string) error {
		calls++
		return nil
	}

	req := makeNDSDeauthTestRequest(
		http.MethodPost, "192.0.2.10:1234", "", "valid-session-token",
	)
	rec := httptest.NewRecorder()
	ndsDeauthHandlerWithFinalize(rec, req, finalize)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("got HTTP %d, want 403", rec.Code)
	}
	if calls != 0 {
		t.Fatalf("cleanup called %d times for remote request", calls)
	}
}

func TestNDSDeauthHandlerRejectsNonPost(t *testing.T) {
	calls := 0
	req := makeNDSDeauthTestRequest(
		http.MethodGet, "127.0.0.1:1234", "", "valid-session-token",
	)
	rec := httptest.NewRecorder()
	ndsDeauthHandlerWithFinalize(rec, req, func(string) error {
		calls++
		return nil
	})

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("got HTTP %d, want 405", rec.Code)
	}
	if rec.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("unexpected Allow header: %q", rec.Header().Get("Allow"))
	}
	if calls != 0 {
		t.Fatalf("cleanup called %d times for GET", calls)
	}
}

func TestNDSDeauthHandlerAcceptsOnlyValidLoopbackPostBodyToken(t *testing.T) {
	calls := 0
	var received string
	finalize := func(token string) error {
		calls++
		received = token
		return nil
	}

	tests := []struct {
		name       string
		queryToken string
		bodyToken  string
		wantStatus int
		wantCalls  int
	}{
		{
			name:       "valid POST body token",
			bodyToken:  "valid-session-token",
			wantStatus: http.StatusNoContent,
			wantCalls:  1,
		},
		{
			name:       "query token is not accepted",
			queryToken: "valid-session-token",
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid token",
			bodyToken:  "bad",
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls = 0
			received = ""
			req := makeNDSDeauthTestRequest(
				http.MethodPost, "127.0.0.1:1234",
				tt.queryToken, tt.bodyToken,
			)
			rec := httptest.NewRecorder()
			ndsDeauthHandlerWithFinalize(rec, req, finalize)

			if rec.Code != tt.wantStatus {
				t.Fatalf("got HTTP %d, want %d: %s",
					rec.Code, tt.wantStatus, rec.Body.String())
			}
			if calls != tt.wantCalls {
				t.Fatalf("finalize called %d times, want %d",
					calls, tt.wantCalls)
			}
			if tt.wantCalls == 1 && received != tt.bodyToken {
				t.Fatalf("received token %q, want %q", received, tt.bodyToken)
			}
		})
	}
}

func TestNDSDeauthHandlerReportsCleanupFailure(t *testing.T) {
	req := makeNDSDeauthTestRequest(
		http.MethodPost, "[::1]:1234", "", "valid-session-token",
	)
	rec := httptest.NewRecorder()
	ndsDeauthHandlerWithFinalize(rec, req, func(string) error {
		return context.DeadlineExceeded
	})

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got HTTP %d, want 500", rec.Code)
	}
}
