package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func nftMapListResponse(elements string) nftFakeResponse {
	if elements == "" {
		return nftFakeResponse{output: []byte(`{"nftables":[{"map":{"family":"inet","table":"openlink_quota","name":"client_quota","type":"ipv4_addr : quota"}}]}`)}
	}
	return nftFakeResponse{output: []byte(`{"nftables":[{"map":{"family":"inet","table":"openlink_quota","name":"client_quota","type":"ipv4_addr : quota","elem":[` + elements + `]}}]}`)}
}

func TestSyncVoucherQuotaReplacesLimitPreservingKernelUsage(t *testing.T) {
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_81","bytes":1000000,"used":456789,"inv":false}}`),
		nftMapListResponse(""),
		{},
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_81","bytes":3000000,"used":456789,"inv":false}}`),
	}}

	used, err := newNftRuntimeWithRunner(fake).syncVoucherQuota(
		context.Background(), Voucher{ID: 81, DataLimit: 3, DataUsedBytes: 100},
		[]Voucher{{ID: 81, DataLimit: 3, DataUsedBytes: 100}}, "br-voucher",
	)
	if err != nil {
		t.Fatalf("sync quota: %v", err)
	}
	if used != 456789 {
		t.Fatalf("preserved usage = %d, want kernel high-water mark 456789", used)
	}
	if len(fake.calls) != 6 {
		t.Fatalf("got %d nft calls, want 6", len(fake.calls))
	}
	script := string(fake.calls[3].input)
	if !strings.Contains(script, "destroy quota inet openlink_quota olq_81") ||
		!strings.Contains(script, "add quota inet openlink_quota olq_81 { until 3000000 bytes used 456789 bytes; }") {
		t.Fatalf("quota replacement did not preserve counter:\n%s", script)
	}
}

func TestSyncVoucherQuotaRefusesMappedClient(t *testing.T) {
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_82","bytes":1000000,"used":100,"inv":false}}`),
		nftMapListResponse(`["192.0.2.82","olq_82"]`),
	}}

	_, err := newNftRuntimeWithRunner(fake).syncVoucherQuota(
		context.Background(), Voucher{ID: 82, DataLimit: 2, DataUsedBytes: 100},
		[]Voucher{{ID: 82, DataLimit: 2, DataUsedBytes: 100}}, "br-voucher",
	)
	if !errors.Is(err, errVoucherHasActiveClients) {
		t.Fatalf("got %v, want active-client conflict", err)
	}
	if len(fake.calls) != 3 {
		t.Fatalf("quota was modified despite active map entry: %d calls", len(fake.calls))
	}
}

func TestSyncVoucherQuotaIgnoresOtherVoucherMappings(t *testing.T) {
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_83","bytes":1000000,"used":0,"inv":false}}`),
		nftMapListResponse(`["192.0.2.99","olq_99"]`),
		{},
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_83","bytes":2000000,"used":0,"inv":false}}`),
	}}

	_, err := newNftRuntimeWithRunner(fake).syncVoucherQuota(
		context.Background(), Voucher{ID: 83, DataLimit: 2},
		[]Voucher{{ID: 83, DataLimit: 2}}, "br-voucher",
	)
	if err != nil {
		t.Fatalf("other voucher mapping should not block quota change: %v", err)
	}
	if len(fake.calls) != 6 {
		t.Fatalf("got %d nft calls, want 6", len(fake.calls))
	}
}

func TestSyncVoucherQuotaRemovesUnlimitedQuotaAndKeepsUsage(t *testing.T) {
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_84","bytes":4000000,"used":987654,"inv":false}}`),
		nftMapListResponse(""),
		{},
		tableListResponse(true),
		quotaListResponse(""),
	}}

	used, err := newNftRuntimeWithRunner(fake).syncVoucherQuota(
		context.Background(), Voucher{ID: 84, DataLimit: 0, DataUsedBytes: 500},
		[]Voucher{{ID: 84, DataLimit: 0, DataUsedBytes: 500}}, "",
	)
	if err != nil {
		t.Fatalf("remove unlimited quota: %v", err)
	}
	if used != 987654 {
		t.Fatalf("usage high-water mark = %d, want 987654", used)
	}
	if len(fake.calls) != 6 || !strings.Contains(string(fake.calls[3].input), "destroy quota inet openlink_quota olq_84") {
		t.Fatalf("quota removal transaction missing: %#v", fake.calls)
	}
}

func TestSyncVoucherQuotaBootstrapsMissingTableWithoutLiveBindings(t *testing.T) {
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(false),
		{},
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_85","bytes":5000000,"used":1234,"inv":false}}`),
	}}

	used, err := newNftRuntimeWithRunner(fake).syncVoucherQuota(
		context.Background(), Voucher{ID: 85, DataLimit: 5, DataUsedBytes: 1234},
		[]Voucher{{ID: 85, DataLimit: 5, DataUsedBytes: 1234}}, "br-voucher",
	)
	if err != nil {
		t.Fatalf("bootstrap quota table: %v", err)
	}
	if used != 1234 || len(fake.calls) != 4 {
		t.Fatalf("unexpected bootstrap result used=%d calls=%d", used, len(fake.calls))
	}
	if !strings.Contains(string(fake.calls[1].input), "add quota inet openlink_quota olq_85 { until 5000000 bytes used 1234 bytes; }") {
		t.Fatalf("bootstrap did not preserve database usage:\n%s", fake.calls[1].input)
	}
}

func TestSyncVoucherQuotaRefusesMissingTableWithOtherActiveVoucher(t *testing.T) {
	fake := &nftFakeRunner{responses: []nftFakeResponse{tableListResponse(false)}}

	_, err := newNftRuntimeWithRunner(fake).syncVoucherQuota(
		context.Background(), Voucher{ID: 86, DataLimit: 5},
		[]Voucher{
			{ID: 86, DataLimit: 5},
			{ID: 87, DataLimit: 10, DeviceBindings: []DeviceBinding{{IP: "192.0.2.87"}}},
		}, "br-voucher",
	)
	if !errors.Is(err, errVoucherHasActiveClients) {
		t.Fatalf("expected fail-closed active-client conflict, got %v", err)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("unexpected nft mutation while another voucher is active: %d calls", len(fake.calls))
	}
}

func TestValidateVoucherIdleTimeoutUsesOpenNDSMinuteBounds(t *testing.T) {
	for _, value := range []int{0, 1, maxNDSIdleTimeoutMinutes} {
		if err := validateVoucherIdleTimeout(value); err != nil {
			t.Errorf("valid idle timeout %d rejected: %v", value, err)
		}
	}
	for _, value := range []int{-1, maxNDSIdleTimeoutMinutes + 1} {
		if err := validateVoucherIdleTimeout(value); err == nil {
			t.Errorf("invalid idle timeout %d accepted", value)
		}
	}
}

func TestAddVoucherWithQuotaCreatesKernelQuotaBeforePersisting(t *testing.T) {
	isolateVoucherDatabase(t)
	vouchersCache = []Voucher{{ID: 3, Code: "EXISTING", DataLimit: 0}}
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(true),
		quotaListResponse(""),
		nftMapListResponse(""),
		{},
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_4","bytes":2000000,"used":0,"inv":false}}`),
	}}

	created, err := addVoucherWithQuota(
		Voucher{Code: "NEW-LIMITED", Duration: 60, DataLimit: 2},
		newNftRuntimeWithRunner(fake), "br-voucher",
	)
	if err != nil {
		t.Fatalf("add limited voucher: %v", err)
	}
	if created.ID != 4 || created.DataLimit != 2 || len(vouchersCache) != 2 {
		t.Fatalf("unexpected created voucher/cache: %#v / %#v", created, vouchersCache)
	}
	if len(fake.calls) != 6 || !strings.Contains(string(fake.calls[3].input), "add quota inet openlink_quota olq_4") {
		t.Fatalf("kernel quota was not created before persistence: %#v", fake.calls)
	}
	data, err := os.ReadFile(voucherDBPath)
	if err != nil {
		t.Fatalf("read persisted voucher database: %v", err)
	}
	var persisted []Voucher
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatalf("decode persisted voucher database: %v", err)
	}
	if len(persisted) != 2 || persisted[1].ID != 4 {
		t.Fatalf("new voucher was not persisted: %#v", persisted)
	}
}

func TestUpdateVoucherWithQuotaRejectsActiveBindingBeforeNFTChanges(t *testing.T) {
	isolateVoucherDatabase(t)
	vouchersCache = []Voucher{{
		ID: 88, Code: "ACTIVE", Duration: 60, DataLimit: 1,
		DeviceBindings: []DeviceBinding{{IP: "192.0.2.88", SessionToken: "active-token"}},
	}}
	fake := &nftFakeRunner{}

	_, err := updateVoucherWithQuota(
		88, "", "", 60, 0, 2, false,
		newNftRuntimeWithRunner(fake), "br-voucher",
	)
	if !errors.Is(err, errVoucherHasActiveClients) {
		t.Fatalf("got %v, want active-client conflict", err)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("NFT touched despite active voucher binding: %d calls", len(fake.calls))
	}
	if vouchersCache[0].DataLimit != 1 {
		t.Fatalf("voucher changed after rejected quota edit: %#v", vouchersCache[0])
	}
}

func TestUpdateVoucherWithQuotaPersistsKernelUsageHighWaterMark(t *testing.T) {
	isolateVoucherDatabase(t)
	vouchersCache = []Voucher{{
		ID: 89, Code: "EDIT-LIMIT", Duration: 60, DataLimit: 1, DataUsedBytes: 100,
	}}
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_89","bytes":1000000,"used":456789,"inv":false}}`),
		nftMapListResponse(""),
		{},
		tableListResponse(true),
		quotaListResponse(`{"quota":{"family":"inet","table":"openlink_quota","name":"olq_89","bytes":2000000,"used":456789,"inv":false}}`),
	}}

	updated, err := updateVoucherWithQuota(
		89, "", "", 60, 0, 2, false,
		newNftRuntimeWithRunner(fake), "br-voucher",
	)
	if err != nil {
		t.Fatalf("update voucher quota: %v", err)
	}
	if updated.DataLimit != 2 || updated.DataUsedBytes != 456789 {
		t.Fatalf("updated voucher did not preserve usage: %#v", updated)
	}
	data, err := os.ReadFile(voucherDBPath)
	if err != nil {
		t.Fatalf("read persisted voucher database: %v", err)
	}
	var persisted []Voucher
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatalf("decode persisted voucher database: %v", err)
	}
	if len(persisted) != 1 || persisted[0].DataLimit != 2 || persisted[0].DataUsedBytes != 456789 {
		t.Fatalf("updated limit/high-water mark not persisted: %#v", persisted)
	}
}
