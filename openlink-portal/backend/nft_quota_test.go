package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func TestNftQuotaName(t *testing.T) {
	got, err := nftQuotaName(42)
	if err != nil {
		t.Fatalf("nftQuotaName: %v", err)
	}
	if got != "olq_42" {
		t.Fatalf("got %q, want olq_42", got)
	}
	if _, err := nftQuotaName(0); err == nil {
		t.Fatal("expected zero ID to fail")
	}
}

func TestVoucherQuotaLimitBytesUsesDecimalMB(t *testing.T) {
	got, err := voucherQuotaLimitBytes(Voucher{DataLimit: 25})
	if err != nil {
		t.Fatalf("voucherQuotaLimitBytes: %v", err)
	}
	if got != 25000000 {
		t.Fatalf("got %d bytes, want 25000000", got)
	}
	if got, err := voucherQuotaLimitBytes(Voucher{}); err != nil || got != 0 {
		t.Fatalf("unlimited voucher: got %d, err %v", got, err)
	}
	if _, err := voucherQuotaLimitBytes(Voucher{DataLimit: -1}); err == nil {
		t.Fatal("negative limit must fail")
	}
}

func TestBuildNftQuotaBootstrapUsesDirectionalSharedQuota(t *testing.T) {
	commands, err := buildNftQuotaBootstrap([]Voucher{
		{
			ID: 5, Code: "LIMITED", DataLimit: 100, DataUsedBytes: 4096,
			DeviceBindings: []DeviceBinding{
				{DeviceHash: "hash-a", IP: "192.0.2.10", SessionToken: "token-a"},
				{DeviceHash: "hash-old", IP: "192.0.2.11"},
			},
		},
		{ID: 6, Code: "UNLIMITED", DataLimit: 0},
	}, "br-voucher")
	if err != nil {
		t.Fatalf("buildNftQuotaBootstrap: %v", err)
	}

	required := []string{
		"add table inet openlink_quota",
		"add map inet openlink_quota client_quota { type ipv4_addr : quota; }",
		"add set inet openlink_quota clients { type ipv4_addr; }",
		"priority 1; policy accept;",
		"add quota inet openlink_quota olq_5 { until 100000000 bytes used 4096 bytes; }",
		`add element inet openlink_quota client_quota { 192.0.2.10 : "olq_5" }`,
		"add element inet openlink_quota clients { 192.0.2.10 }",
		`quota name ip saddr map @client_quota accept`,
		`quota name ip daddr map @client_quota accept`,
		`iifname "br-voucher" oifname != "br-voucher" ip saddr @clients drop`,
		`oifname "br-voucher" iifname != "br-voucher" ip daddr @clients drop`,
	}
	for _, fragment := range required {
		if !strings.Contains(commands, fragment) {
			t.Errorf("generated ruleset missing %q\n%s", fragment, commands)
		}
	}
	if strings.Contains(commands, "olq_6") {
		t.Fatalf("unlimited voucher unexpectedly got a quota:\n%s", commands)
	}
	if strings.Contains(commands, "192.0.2.11") {
		t.Fatalf("historical binding unexpectedly became active:\n%s", commands)
	}
}

func TestBuildNftQuotaBootstrapRejectsInvalidInterface(t *testing.T) {
	for _, name := range []string{
		"", "br voucher", "br-voucher;flush", "interface-name-too-long",
	} {
		if _, err := buildNftQuotaBootstrap([]Voucher{
			{ID: 1, DataLimit: 10},
		}, name); err == nil {
			t.Errorf("invalid interface %q was accepted", name)
		}
	}
}

func TestBuildNftQuotaBootstrapRejectsDuplicateIDs(t *testing.T) {
	_, err := buildNftQuotaBootstrap([]Voucher{
		{ID: 9, DataLimit: 10},
		{ID: 9, DataLimit: 20},
	}, "br-voucher")
	if err == nil {
		t.Fatal("duplicate voucher IDs must fail")
	}
}

func TestBuildNftQuotaBootstrapEmptyForUnlimitedOnly(t *testing.T) {
	commands, err := buildNftQuotaBootstrap([]Voucher{
		{ID: 1, DataLimit: 0},
	}, "br-voucher")
	if err != nil {
		t.Fatalf("build unlimited-only table: %v", err)
	}
	if commands != "" {
		t.Fatalf("expected no nft table for unlimited vouchers, got:\n%s", commands)
	}
}

func TestParseNftQuotaListJSON(t *testing.T) {
	input := []byte(`{
		"nftables": [
			{"metainfo":{"json_schema_version":1}},
			{"quota":{
				"family":"inet",
				"table":"openlink_quota",
				"name":"olq_12",
				"bytes":104857600,
				"used":4096,
				"inv":false
			}}
		]
	}`)

	got, err := parseNftQuotaListJSON(input)
	if err != nil {
		t.Fatalf("parse quota JSON: %v", err)
	}
	quota, ok := got["olq_12"]
	if !ok {
		t.Fatalf("quota olq_12 missing: %#v", got)
	}
	if quota.LimitBytes != 104857600 || quota.UsedBytes != 4096 ||
		quota.MatchOver || quota.Exceeded {
		t.Fatalf("unexpected quota snapshot: %#v", quota)
	}
}

func TestParseNftQuotaListJSONExhaustionBoundary(t *testing.T) {
	for _, used := range []uint64{100, 101} {
		input := []byte(`{
			"nftables": [
				{"quota":{
					"family":"inet",
					"table":"openlink_quota",
					"name":"olq_14",
					"bytes":100,
					"used":` + strconv.FormatUint(used, 10) + `,
					"inv":false
				}}
			]
		}`)

		got, err := parseNftQuotaListJSON(input)
		if err != nil {
			t.Fatalf("parse usage %d: %v", used, err)
		}
		if !got["olq_14"].Exceeded {
			t.Errorf("usage %d was not marked exhausted", used)
		}
	}
}

func TestParseNftQuotaListJSONFiltersOtherTables(t *testing.T) {
	input := []byte(`{
		"nftables": [
			{"quota":{
				"family":"inet",
				"table":"other_table",
				"name":"olq_99",
				"bytes":100,
				"used":20
			}}
		]
	}`)

	got, err := parseNftQuotaListJSON(input)
	if err != nil {
		t.Fatalf("parse quota JSON: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("unexpected quotas from other table: %#v", got)
	}
}

func TestParseNftQuotaListJSONRejectsInvalidData(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{"invalid JSON", "{"},
		{"missing array", `{"not_nftables":[]}`},
		{"missing threshold", `{"nftables":[{"quota":{"family":"inet","table":"openlink_quota","name":"olq_1"}}]}`},
		{"invalid name", `{"nftables":[{"quota":{"family":"inet","table":"openlink_quota","name":"olq_bad","bytes":100}}]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseNftQuotaListJSON([]byte(tt.data)); err == nil {
				t.Fatal("expected parsing error")
			}
		})
	}
}

func TestNftQuotaJSONRecordDecodes(t *testing.T) {
	var record nftQuotaJSONRecord
	if err := json.Unmarshal([]byte(`{"name":"olq_1","bytes":100,"used":10}`), &record); err != nil {
		t.Fatalf("decode quota record: %v", err)
	}
	if record.Name != "olq_1" || record.Bytes == nil || *record.Bytes != 100 {
		t.Fatalf("unexpected decoded record: %#v", record)
	}
}

func TestBuildNftQuotaBootstrapRejectsInvalidActiveIP(t *testing.T) {
	_, err := buildNftQuotaBootstrap([]Voucher{{
		ID: 20, DataLimit: 10,
		DeviceBindings: []DeviceBinding{
			{IP: "not-an-ip", SessionToken: "token-a"},
		},
	}}, "br-voucher")
	if err == nil {
		t.Fatal("invalid active IP must be rejected")
	}
}

func TestBuildNftQuotaBootstrapRejectsIPAssignedToDifferentVouchers(t *testing.T) {
	_, err := buildNftQuotaBootstrap([]Voucher{
		{ID: 21, DataLimit: 10, DeviceBindings: []DeviceBinding{
			{IP: "192.0.2.20", SessionToken: "token-a"},
		}},
		{ID: 22, DataLimit: 20, DeviceBindings: []DeviceBinding{
			{IP: "192.0.2.20", SessionToken: "token-b"},
		}},
	}, "br-voucher")
	if err == nil {
		t.Fatal("same active IP assigned to different vouchers must be rejected")
	}
}
