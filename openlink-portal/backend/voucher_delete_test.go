package main

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestDeleteVoucherWithCleanupRevokesSessionsAndRemovesNFTState(t *testing.T) {
	isolateVoucherDatabase(t)
	vouchersCache = []Voucher{{
		ID: 73, Code: "DELETE-ME", DataLimit: 10, DataUsedBytes: 100,
		DeviceBindings: []DeviceBinding{{
			DeviceHash: strings.Repeat("a", 64),
			IP:         "192.0.2.73", MAC: "02:00:00:00:00:73", SessionToken: "session-token-73",
		}},
	}}

	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_73","bytes":10000000,"used":123456,"inv":false}}`),
		{},
	}}
	var deauthenticated []string
	deauth := func(token string) error {
		deauthenticated = append(deauthenticated, token)
		return nil
	}

	if err := deleteVoucherWithCleanup(73, newNftRuntimeWithRunner(fake), deauth); err != nil {
		t.Fatalf("delete voucher: %v", err)
	}
	if len(deauthenticated) != 1 || deauthenticated[0] != "session-token-73" {
		t.Fatalf("deauthenticated sessions = %#v", deauthenticated)
	}
	if len(vouchersCache) != 0 {
		t.Fatalf("voucher remained after deletion: %#v", vouchersCache)
	}
	if len(fake.calls) != 3 {
		t.Fatalf("got %d nft commands, want inspect-table, inspect-quota, cleanup", len(fake.calls))
	}
	script := string(fake.calls[2].input)
	for _, want := range []string{
		"destroy element inet openlink_quota client_quota { 192.0.2.73 }",
		"destroy element inet openlink_quota clients { 192.0.2.73 }",
		"destroy quota inet openlink_quota olq_73",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("cleanup transaction missing %q:\n%s", want, script)
		}
	}
}

func TestDeleteVoucherWithCleanupDoesNotDeleteWhenDeauthFails(t *testing.T) {
	isolateVoucherDatabase(t)
	original := Voucher{
		ID: 74, Code: "KEEP-ME", DataLimit: 5,
		DeviceBindings: []DeviceBinding{{
			DeviceHash: strings.Repeat("b", 64), IP: "192.0.2.74", SessionToken: "session-token-74",
		}},
	}
	vouchersCache = []Voucher{original}
	fake := &nftFakeRunner{}
	wantErr := errors.New("OpenNDS unavailable")

	err := deleteVoucherWithCleanup(74, newNftRuntimeWithRunner(fake), func(string) error {
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("got %v, want %v", err, wantErr)
	}
	if len(vouchersCache) != 1 || vouchersCache[0].Code != original.Code ||
		vouchersCache[0].DeviceBindings[0].SessionToken != original.DeviceBindings[0].SessionToken {
		t.Fatalf("voucher changed after failed deauthentication: %#v", vouchersCache)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("nftables modified before successful deauthentication: %d calls", len(fake.calls))
	}
}

func TestDeleteVoucherWithCleanupKeepsRetryableRecordOnNftFailure(t *testing.T) {
	isolateVoucherDatabase(t)
	vouchersCache = []Voucher{{
		ID: 75, Code: "RETRY-ME", DataLimit: 4, DataUsedBytes: 200,
		DeviceBindings: []DeviceBinding{{
			DeviceHash: strings.Repeat("c", 64), IP: "192.0.2.75", SessionToken: "session-token-75",
		}},
	}}
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_75","bytes":4000000,"used":8765,"inv":false}}`),
		{err: errors.New("nft transaction rejected")},
	}}

	err := deleteVoucherWithCleanup(75, newNftRuntimeWithRunner(fake), func(string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "remove voucher nftables state") {
		t.Fatalf("expected NFT cleanup failure, got %v", err)
	}
	if len(vouchersCache) != 1 {
		t.Fatalf("voucher was removed despite NFT cleanup failure: %#v", vouchersCache)
	}
	got := vouchersCache[0]
	if got.DataUsedBytes != 8765 || got.DeviceBindings[0].SessionToken != "" ||
		got.DeviceBindings[0].IP != "192.0.2.75" {
		t.Fatalf("retryable voucher state not preserved: %#v", got)
	}
	data, err := os.ReadFile(voucherDBPath)
	if err != nil {
		t.Fatalf("read persisted voucher: %v", err)
	}
	if !strings.Contains(string(data), `"data_used_bytes": 8765`) || !strings.Contains(string(data), `"ip": "192.0.2.75"`) {
		t.Fatalf("persisted retry state missing usage/IP: %s", data)
	}
}

func TestDeleteUnlimitedVoucherAlsoDestroysOrphanQuota(t *testing.T) {
	isolateVoucherDatabase(t)
	vouchersCache = []Voucher{{ID: 76, Code: "UNLIMITED", DataLimit: 0}}
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_76","bytes":1000000,"used":77,"inv":false}}`),
		{},
	}}

	if err := deleteVoucherWithCleanup(76, newNftRuntimeWithRunner(fake), func(string) error { return nil }); err != nil {
		t.Fatalf("delete unlimited voucher: %v", err)
	}
	if len(fake.calls) != 3 || !strings.Contains(string(fake.calls[2].input), "destroy quota inet openlink_quota olq_76") {
		t.Fatalf("orphan quota was not removed: %#v", fake.calls)
	}
}

func TestDeleteVoucherRejectsInvalidID(t *testing.T) {
	if err := deleteVoucherWithCleanup(0, newNftRuntimeWithRunner(&nftFakeRunner{}), func(string) error { return nil }); err == nil {
		t.Fatal("expected invalid voucher ID to fail")
	}
}

// Compile-time guard that the test fake remains a valid nft command runner.
var _ nftCommandRunner = (*nftFakeRunner)(nil)
