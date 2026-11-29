package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

type nftFakeResponse struct {
	output []byte
	err    error
}

type nftFakeCall struct {
	args  []string
	input []byte
}

type nftFakeRunner struct {
	responses []nftFakeResponse
	calls     []nftFakeCall
}

func (f *nftFakeRunner) Run(
	_ context.Context,
	args []string,
	input []byte,
) ([]byte, error) {
	f.calls = append(f.calls, nftFakeCall{
		args:  append([]string(nil), args...),
		input: append([]byte(nil), input...),
	})

	if len(f.calls) > len(f.responses) {
		return nil, errors.New("unexpected nft command")
	}

	response := f.responses[len(f.calls)-1]
	return append([]byte(nil), response.output...), response.err
}

func TestParseNftTableExistsJSON(t *testing.T) {
	input := []byte(`{
		"nftables": [
			{"metainfo":{"json_schema_version":1}},
			{"table":{"family":"inet","name":"filter"}},
			{"table":{"family":"inet","name":"openlink_quota"}}
		]
	}`)

	exists, err := parseNftTableExistsJSON(
		input, "inet", "openlink_quota",
	)
	if err != nil {
		t.Fatalf("parse table list: %v", err)
	}
	if !exists {
		t.Fatal("OpenLink table was not detected")
	}
}

func TestParseNftTableExistsJSONMissing(t *testing.T) {
	input := []byte(`{
		"nftables": [
			{"table":{"family":"inet","name":"filter"}}
		]
	}`)

	exists, err := parseNftTableExistsJSON(
		input, "inet", "openlink_quota",
	)
	if err != nil {
		t.Fatalf("parse table list: %v", err)
	}
	if exists {
		t.Fatal("unrelated table was mistaken for OpenLink table")
	}
}

func TestParseNftTableExistsJSONRejectsInvalidInput(t *testing.T) {
	tests := [][]byte{
		nil,
		[]byte("{"),
		[]byte(`{"other":[]}`),
	}

	for _, input := range tests {
		if _, err := parseNftTableExistsJSON(
			input, "inet", "openlink_quota",
		); err == nil {
			t.Errorf("expected invalid input to fail: %q", input)
		}
	}
}

func TestNftRuntimeInspectMissingTable(t *testing.T) {
	fake := &nftFakeRunner{
		responses: []nftFakeResponse{{
			output: []byte(`{"nftables":[{"table":{"family":"inet","name":"filter"}}]}`),
		}},
	}

	got, err := newNftRuntimeWithRunner(fake).inspect(context.Background())
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if got.TableExists || len(got.Quotas) != 0 {
		t.Fatalf("unexpected snapshot: %#v", got)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("got %d commands, want 1", len(fake.calls))
	}
}

func TestNftRuntimeInspectExistingTableAndCounters(t *testing.T) {
	fake := &nftFakeRunner{
		responses: []nftFakeResponse{
			{
				output: []byte(`{
					"nftables":[
						{"table":{"family":"inet","name":"openlink_quota"}}
					]
				}`),
			},
			{
				output: []byte(`{
					"nftables":[
						{"quota":{
							"family":"inet",
							"table":"openlink_quota",
							"name":"olq_12",
							"bytes":10000000,
							"used":4096,
							"inv":false
						}}
					]
				}`),
			},
		},
	}

	got, err := newNftRuntimeWithRunner(fake).inspect(context.Background())
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if !got.TableExists {
		t.Fatal("expected OpenLink table to exist")
	}

	quota, ok := got.Quotas["olq_12"]
	if !ok {
		t.Fatalf("quota missing: %#v", got.Quotas)
	}
	if quota.LimitBytes != 10000000 || quota.UsedBytes != 4096 {
		t.Fatalf("unexpected quota snapshot: %#v", quota)
	}

	wantCalls := [][]string{
		{"-j", "list", "tables"},
		{"-j", "list", "quotas", "table", "inet", "openlink_quota"},
	}
	if len(fake.calls) != len(wantCalls) {
		t.Fatalf("got %d calls, want %d", len(fake.calls), len(wantCalls))
	}
	for i := range wantCalls {
		if !reflect.DeepEqual(fake.calls[i].args, wantCalls[i]) {
			t.Errorf("call %d: got %#v, want %#v",
				i, fake.calls[i].args, wantCalls[i])
		}
		if len(fake.calls[i].input) != 0 {
			t.Errorf("inspection command %d unexpectedly had input", i)
		}
	}
}

func TestNftRuntimeInspectPropagatesCommandErrors(t *testing.T) {
	expected := errors.New("nft unavailable")
	fake := &nftFakeRunner{
		responses: []nftFakeResponse{{err: expected}},
	}

	_, err := newNftRuntimeWithRunner(fake).inspect(context.Background())
	if !errors.Is(err, expected) {
		t.Fatalf("got %v, want wrapped error %v", err, expected)
	}
}

func quotaInspectionResponses(used uint64) []nftFakeResponse {
	return []nftFakeResponse{
		{
			output: []byte(`{
				"nftables":[
					{"table":{"family":"inet","name":"openlink_quota"}}
				]
			}`),
		},
		{
			output: []byte(`{
				"nftables":[
					{"quota":{
						"family":"inet",
						"table":"openlink_quota",
						"name":"olq_12",
						"bytes":10000000,
						"used":` + strconv.FormatUint(used, 10) + `,
						"inv":false
					}}
				]
			}`),
		},
		{},
	}
}

func TestNftRuntimeAddClientMapping(t *testing.T) {
	fake := &nftFakeRunner{
		responses: quotaInspectionResponses(4096),
	}

	err := newNftRuntimeWithRunner(fake).addClientMapping(
		context.Background(), "192.0.2.12", 12,
	)
	if err != nil {
		t.Fatalf("add mapping: %v", err)
	}
	if len(fake.calls) != 3 {
		t.Fatalf("got %d commands, want 3", len(fake.calls))
	}

	script := string(fake.calls[2].input)
	for _, want := range []string{
		`add element inet openlink_quota client_quota { 192.0.2.12 : "olq_12" }`,
		`add element inet openlink_quota clients { 192.0.2.12 }`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("mapping transaction missing %q:\n%s", want, script)
		}
	}
}

func TestNftRuntimeMoveClientMapping(t *testing.T) {
	fake := &nftFakeRunner{
		responses: quotaInspectionResponses(4096),
	}

	err := newNftRuntimeWithRunner(fake).moveClientMapping(
		context.Background(), "192.0.2.12", "192.0.2.13", 12,
	)
	if err != nil {
		t.Fatalf("move mapping: %v", err)
	}
	if len(fake.calls) != 3 {
		t.Fatalf("got %d commands, want 3", len(fake.calls))
	}

	script := string(fake.calls[2].input)
	for _, want := range []string{
		`delete element inet openlink_quota client_quota { 192.0.2.12 }`,
		`delete element inet openlink_quota clients { 192.0.2.12 }`,
		`add element inet openlink_quota client_quota { 192.0.2.13 : "olq_12" }`,
		`add element inet openlink_quota clients { 192.0.2.13 }`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("move transaction missing %q:\n%s", want, script)
		}
	}
}

func TestNftRuntimeRemoveClientMapping(t *testing.T) {
	fake := &nftFakeRunner{responses: []nftFakeResponse{{}}}

	err := newNftRuntimeWithRunner(fake).removeClientMapping(
		context.Background(), "192.0.2.12",
	)
	if err != nil {
		t.Fatalf("remove mapping: %v", err)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("got %d commands, want 1", len(fake.calls))
	}

	script := string(fake.calls[0].input)
	for _, want := range []string{
		`destroy element inet openlink_quota client_quota { 192.0.2.12 }`,
		`destroy element inet openlink_quota clients { 192.0.2.12 }`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("remove transaction missing %q:\n%s", want, script)
		}
	}
}

func TestNftRuntimeRejectsExhaustedQuota(t *testing.T) {
	fake := &nftFakeRunner{
		responses: []nftFakeResponse{
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_43","bytes":100,"used":100,"inv":false
			}}`),
		},
	}

	err := newNftRuntimeWithRunner(fake).requireAvailableQuota(
		context.Background(), 43,
	)
	if err == nil || !strings.Contains(err.Error(), "exhausted") {
		t.Fatalf("expected exhausted quota to reject new authorization, got %v", err)
	}
	if len(fake.calls) != 2 {
		t.Fatalf("got %d inspection calls, want 2", len(fake.calls))
	}
}

func TestNftRuntimeRejectsInvalidClientIPv4(t *testing.T) {
	fake := &nftFakeRunner{}

	err := newNftRuntimeWithRunner(fake).addClientMapping(
		context.Background(), "192.0.2.12; flush ruleset", 12,
	)
	if err == nil {
		t.Fatal("expected invalid address to be rejected")
	}
	if len(fake.calls) != 0 {
		t.Fatal("invalid address reached nft command runner")
	}
}

func TestNftRuntimeMoveSameIPIsNoOp(t *testing.T) {
	fake := &nftFakeRunner{
		responses: quotaInspectionResponses(4096),
	}

	err := newNftRuntimeWithRunner(fake).moveClientMapping(
		context.Background(), "192.0.2.12", "192.0.2.12", 12,
	)
	if err != nil {
		t.Fatalf("same-IP move: %v", err)
	}
	if len(fake.calls) != 2 {
		t.Fatalf("got %d commands, want inspection only", len(fake.calls))
	}
}

func tableListResponse(exists bool) nftFakeResponse {
	if exists {
		return nftFakeResponse{
			output: []byte(`{
				"nftables":[
					{"table":{"family":"inet","name":"openlink_quota"}}
				]
			}`),
		}
	}
	return nftFakeResponse{
		output: []byte(`{
			"nftables":[
				{"table":{"family":"inet","name":"filter"}}
			]
		}`),
	}
}

func quotaListResponse(entries string) nftFakeResponse {
	return nftFakeResponse{
		output: []byte(`{"nftables":[` + entries + `]}`),
	}
}

func TestNftRuntimeReconcileCreatesMissingTable(t *testing.T) {
	fake := &nftFakeRunner{
		responses: []nftFakeResponse{
			tableListResponse(false),
			{},
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_31","bytes":20000000,
				"used":12345,"inv":false
			}}`),
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_31","bytes":20000000,
				"used":12345,"inv":false
			}}`),
		},
	}

	err := newNftRuntimeWithRunner(fake).reconcileVoucherQuotas(
		context.Background(),
		[]Voucher{{
			ID: 31, DataLimit: 20, DataUsedBytes: 12345,
			DeviceBindings: []DeviceBinding{{
				IP: "192.0.2.31", SessionToken: "old-session",
			}},
		}},
		"br-voucher",
	)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	if len(fake.calls) != 6 {
		t.Fatalf("got %d commands, want 6", len(fake.calls))
	}

	bootstrap := string(fake.calls[1].input)
	if !strings.Contains(bootstrap, "add quota inet openlink_quota olq_31") {
		t.Fatalf("bootstrap missing voucher quota:\n%s", bootstrap)
	}
	if strings.Contains(bootstrap, "192.0.2.31") {
		t.Fatalf("bootstrap unexpectedly restored an unverified active IP:\n%s", bootstrap)
	}
}

func TestNftRuntimeReconcilePreservesExistingQuota(t *testing.T) {
	fake := &nftFakeRunner{
		responses: []nftFakeResponse{
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_32","bytes":30000000,
				"used":7654321,"inv":false
			}}`),
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_32","bytes":30000000,
				"used":7654321,"inv":false
			}}`),
		},
	}

	err := newNftRuntimeWithRunner(fake).reconcileVoucherQuotas(
		context.Background(),
		[]Voucher{{ID: 32, DataLimit: 30, DataUsedBytes: 100}},
		"br-voucher",
	)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(fake.calls) != 4 {
		t.Fatalf("got %d commands, want 4 inspection commands only", len(fake.calls))
	}
	for _, call := range fake.calls {
		if len(call.input) != 0 {
			t.Fatalf("existing quota unexpectedly modified with input: %s", call.input)
		}
	}
}

func TestNftRuntimeReconcileAddsMissingQuota(t *testing.T) {
	fake := &nftFakeRunner{
		responses: []nftFakeResponse{
			tableListResponse(true),
			quotaListResponse(""),
			{},
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_33","bytes":40000000,
				"used":9000,"inv":false
			}}`),
		},
	}

	err := newNftRuntimeWithRunner(fake).reconcileVoucherQuotas(
		context.Background(),
		[]Voucher{{ID: 33, DataLimit: 40, DataUsedBytes: 9000}},
		"br-voucher",
	)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(fake.calls) != 5 {
		t.Fatalf("got %d commands, want 5", len(fake.calls))
	}

	script := string(fake.calls[2].input)
	if !strings.Contains(
		script,
		"add quota inet openlink_quota olq_33 { until 40000000 bytes used 9000 bytes; }",
	) {
		t.Fatalf("missing quota addition or persisted usage:\n%s", script)
	}
}

func TestNftRuntimeReconcileRejectsLimitMismatch(t *testing.T) {
	fake := &nftFakeRunner{
		responses: []nftFakeResponse{
			tableListResponse(true),
			quotaListResponse(`{"quota":{
				"family":"inet","table":"openlink_quota",
				"name":"olq_34","bytes":10000000,
				"used":9000,"inv":false
			}}`),
		},
	}

	err := newNftRuntimeWithRunner(fake).reconcileVoucherQuotas(
		context.Background(),
		[]Voucher{{ID: 34, DataLimit: 20}},
		"br-voucher",
	)
	if err == nil || !strings.Contains(err.Error(), "refusing to reset") {
		t.Fatalf("expected safe limit-mismatch error, got %v", err)
	}
	if len(fake.calls) != 2 {
		t.Fatalf("reconcile unexpectedly modified nftables: %d calls", len(fake.calls))
	}
}

func TestNftRuntimeReconcileUnlimitedDoesNothing(t *testing.T) {
	fake := &nftFakeRunner{}

	err := newNftRuntimeWithRunner(fake).reconcileVoucherQuotas(
		context.Background(),
		[]Voucher{{ID: 35, DataLimit: 0}},
		"br-voucher",
	)
	if err != nil {
		t.Fatalf("reconcile unlimited voucher: %v", err)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("unlimited-only reconciliation ran %d commands", len(fake.calls))
	}
}

func TestNftRuntimeReconcileRejectsInvalidBridge(t *testing.T) {
	fake := &nftFakeRunner{}

	err := newNftRuntimeWithRunner(fake).reconcileVoucherQuotas(
		context.Background(),
		[]Voucher{{ID: 36, DataLimit: 10}},
		"br-voucher;flush",
	)
	if err == nil {
		t.Fatal("expected invalid bridge to fail")
	}
	if len(fake.calls) != 0 {
		t.Fatal("invalid bridge reached nft command runner")
	}
}

func TestParseNftClientQuotaMapJSONValidatesAndExtractsOwnership(t *testing.T) {
	name := "olt_" + strings.Repeat("a", 64)
	data := testNftClientQuotaMap(name, "192.0.2.10")
	mappings, err := parseNftClientQuotaMapJSON(data)
	if err != nil {
		t.Fatalf("parse map: %v", err)
	}
	if mappings["192.0.2.10"] != name || len(mappings) != 1 {
		t.Fatalf("parsed mappings = %#v, want only 192.0.2.10 -> %s", mappings, name)
	}

	badJSON := []byte(`{"nftables":[{"map":{"family":"inet","table":"openlink_quota","name":"client_quota","elem":[["not-an-ip","` + name + `"]]}}]}`)
	if _, err := parseNftClientQuotaMapJSON(badJSON); err == nil {
		t.Fatal("invalid IPv4 key was accepted")
	}

	duplicateJSON := []byte(`{"nftables":[{"map":{"family":"inet","table":"openlink_quota","name":"client_quota","elem":[["192.0.2.10","` + name + `],["192.0.2.10","` + name + `"]]}}]}`)
	if _, err := parseNftClientQuotaMapJSON(duplicateJSON); err == nil {
		t.Fatal("duplicate IPv4 keys were accepted")
	}

	if _, err := parseNftClientQuotaMapJSON([]byte(`{"nftables":[]}`)); err == nil {
		t.Fatal("missing client-quota map was accepted")
	}
}

func testNftClientQuotaMap(name, ip string) []byte {
	elements := "[]"
	if ip != "" {
		elements = fmt.Sprintf("[[%q,%q]]", ip, name)
	}
	return []byte(fmt.Sprintf(
		`{"nftables":[{"map":{"family":"inet","table":"openlink_quota","name":"client_quota","elem":%s}}]}`,
		elements,
	))
}

func testNftAccessQuotaResponses(name, mappedIP, mappedName string) []nftFakeResponse {
	quotaList := []byte(fmt.Sprintf(
		`{"nftables":[{"quota":{"family":"inet","table":"openlink_quota","name":%q,"bytes":25000000,"used":4096,"inv":false}}]}`,
		name,
	))
	tableList := []byte(`{"nftables":[{"table":{"family":"inet","name":"openlink_quota"}}]}`)
	mapList := testNftClientQuotaMap(mappedName, mappedIP)
	return []nftFakeResponse{
		{output: tableList},
		{output: quotaList},
		{output: mapList},
		{output: nil},
	}
}

func TestEnsureClientMappingForQuotaAddsOnlyMissingMapEntry(t *testing.T) {
	name := "olt_" + strings.Repeat("a", 64)
	fake := &nftFakeRunner{responses: testNftAccessQuotaResponses(name, "", "")}
	runtime := newNftRuntimeWithRunner(fake)
	if err := runtime.ensureClientMappingForQuota(
		context.Background(), "192.0.2.10", name,
	); err != nil {
		t.Fatalf("ensure client mapping: %v", err)
	}
	if len(fake.calls) != 4 {
		t.Fatalf("got %d nft calls, want table/quota/map inspection plus one atomic update", len(fake.calls))
	}
	batch := string(fake.calls[3].input)
	for _, required := range []string{
		"add element inet openlink_quota client_quota { 192.0.2.10 : \\"" + name + "\\" }",
		"destroy element inet openlink_quota clients { 192.0.2.10 }",
		"add element inet openlink_quota clients { 192.0.2.10 }",
	} {
		if !strings.Contains(batch, required) {
			t.Errorf("mapping batch missing %q:\\n%s", required, batch)
		}
	}
	if strings.Contains(batch, "destroy element inet openlink_quota client_quota") {
		t.Fatalf("mapping update unnecessarily destroyed the ownership map entry:\\n%s", batch)
	}
}

func TestEnsureClientMappingForQuotaLeavesSameOwnerMapEntryUntouched(t *testing.T) {
	name := "olt_" + strings.Repeat("b", 64)
	fake := &nftFakeRunner{responses: testNftAccessQuotaResponses(name, "192.0.2.10", name)}
	runtime := newNftRuntimeWithRunner(fake)
	if err := runtime.ensureClientMappingForQuota(
		context.Background(), "192.0.2.10", name,
	); err != nil {
		t.Fatalf("ensure existing same-owner mapping: %v", err)
	}
	if len(fake.calls) != 4 {
		t.Fatalf("got %d nft calls, want 4", len(fake.calls))
	}
	batch := string(fake.calls[3].input)
	if strings.Contains(batch, "client_quota") {
		t.Fatalf("same-owner map entry should not be changed:\\n%s", batch)
	}
	if !strings.Contains(batch, "destroy element inet openlink_quota clients { 192.0.2.10 }") ||
		!strings.Contains(batch, "add element inet openlink_quota clients { 192.0.2.10 }") {
		t.Fatalf("clients set was not reconciled idempotently:\\n%s", batch)
	}
}

func TestEnsureClientMappingForQuotaRefusesDifferentOwner(t *testing.T) {
	name := "olt_" + strings.Repeat("c", 64)
	other := "olq_7"
	fake := &nftFakeRunner{responses: testNftAccessQuotaResponses(name, "192.0.2.10", other)}
	runtime := newNftRuntimeWithRunner(fake)
	err := runtime.ensureClientMappingForQuota(
		context.Background(), "192.0.2.10", name,
	)
	if err == nil || !strings.Contains(err.Error(), "refusing to replace") {
		t.Fatalf("got %v, want different-owner refusal", err)
	}
	if len(fake.calls) != 3 {
		t.Fatalf("different-owner refusal should not run an nft mutation, calls=%d", len(fake.calls))
	}
}

func TestRemoveClientMappingForQuotaRefusesDifferentOwner(t *testing.T) {
	name := "olt_" + strings.Repeat("d", 64)
	other := "olq_9"
	mapList := testNftClientQuotaMap(other, "192.0.2.10")
	fake := &nftFakeRunner{responses: []nftFakeResponse{{output: mapList}}}
	runtime := newNftRuntimeWithRunner(fake)
	err := runtime.removeClientMappingForQuota(
		context.Background(), "192.0.2.10", name,
	)
	if err == nil || !strings.Contains(err.Error(), "refusing to remove another session") {
		t.Fatalf("got %v, want different-owner removal refusal", err)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("different-owner removal must not run mutation, calls=%d", len(fake.calls))
	}
}

func TestRemoveClientMappingForQuotaRemovesSameOwner(t *testing.T) {
	name := "olt_" + strings.Repeat("e", 64)
	mapList := testNftClientQuotaMap(name, "192.0.2.10")
	fake := &nftFakeRunner{responses: []nftFakeResponse{
		{output: mapList},
		{output: nil},
	}}
	runtime := newNftRuntimeWithRunner(fake)
	if err := runtime.removeClientMappingForQuota(
		context.Background(), "192.0.2.10", name,
	); err != nil {
		t.Fatalf("remove same-owner mapping: %v", err)
	}
	if len(fake.calls) != 2 {
		t.Fatalf("got %d calls, want map inspection and cleanup", len(fake.calls))
	}
	if !strings.Contains(string(fake.calls[1].input), "destroy element inet openlink_quota client_quota { 192.0.2.10 }") {
		t.Fatalf("same-owner mapping was not removed: %s", fake.calls[1].input)
	}
}
