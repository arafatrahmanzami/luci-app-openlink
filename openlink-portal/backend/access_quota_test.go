package main

import (
	"strings"
	"testing"
)

func TestAccessQuotaLimitUsesDecimalMegabytes(t *testing.T) {
	bytes, err := accessQuotaLimitBytes(25)
	if err != nil {
		t.Fatalf("convert MB allowance: %v", err)
	}
	if bytes != 25_000_000 {
		t.Fatalf("25 MB = %d bytes, want 25000000", bytes)
	}
	for _, value := range []int64{-1, maxAccessDataLimitMB + 1} {
		if _, err := accessQuotaLimitBytes(value); err == nil {
			t.Errorf("invalid MB allowance %d was accepted", value)
		}
	}
}

func TestAccessQuotaNamesAreScopedAndValidated(t *testing.T) {
	hash := strings.Repeat("a", 64)
	trial, err := nftTrialQuotaName(hash)
	if err != nil || trial != "olt_"+hash {
		t.Fatalf("trial quota name = %q, err=%v", trial, err)
	}
	pass, err := nftProviderPassQuotaName(hash, 123456789)
	if err != nil || pass != "olp_"+hash+"_123456789" {
		t.Fatalf("provider-pass quota name = %q, err=%v", pass, err)
	}
	for _, name := range []string{
		"olt_bad",
		"olp_" + hash,
		"olp_" + hash + "_0",
		"olq_0",
		"unrelated_1",
	} {
		if err := validateOpenLinkQuotaName(name); err == nil {
			t.Errorf("invalid OpenLink quota name %q was accepted", name)
		}
	}
}

func TestValidateAccessQuotaClaim(t *testing.T) {
	if err := validateAccessQuotaClaim(AccessQuotaClaim{}); err != nil {
		t.Fatalf("unlimited claim should be valid: %v", err)
	}

	hash := strings.Repeat("b", 64)
	valid := AccessQuotaClaim{
		DataLimitMB:  25,
		IP:           "192.0.2.10",
		MAC:          "02:00:00:00:00:10",
		SessionToken: "valid-token-123",
		QuotaName:    "olt_" + hash,
	}
	if err := validateAccessQuotaClaim(valid); err != nil {
		t.Fatalf("valid active claim rejected: %v", err)
	}

	badCases := []struct {
		name  string
		claim AccessQuotaClaim
	}{
		{name: "negative limit", claim: AccessQuotaClaim{DataLimitMB: -1}},
		{name: "usage exceeds limit", claim: AccessQuotaClaim{
			DataLimitMB: 1, DataUsedBytes: 1_000_001,
		}},
		{name: "wrong quota prefix", claim: AccessQuotaClaim{
			DataLimitMB: 1, IP: valid.IP, MAC: valid.MAC,
			SessionToken: valid.SessionToken, QuotaName: "olq_2",
		}},
		{name: "invalid IP", claim: AccessQuotaClaim{
			DataLimitMB: 1, IP: "not-an-ip", MAC: valid.MAC,
			SessionToken: valid.SessionToken, QuotaName: valid.QuotaName,
		}},
		{name: "invalid MAC", claim: AccessQuotaClaim{
			DataLimitMB: 1, IP: valid.IP, MAC: "00:11",
			SessionToken: valid.SessionToken, QuotaName: valid.QuotaName,
		}},
		{name: "invalid token", claim: AccessQuotaClaim{
			DataLimitMB: 1, IP: valid.IP, MAC: valid.MAC,
			SessionToken: "null", QuotaName: valid.QuotaName,
		}},
		{name: "partial inactive binding", claim: AccessQuotaClaim{
			DataLimitMB: 1, DataUsedBytes: 10, IP: valid.IP,
		}},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateAccessQuotaClaim(tc.claim); err == nil {
				t.Fatal("invalid claim was accepted")
			}
		})
	}
}

func TestBuildNftQuotaBootstrapSharesUploadAndDownloadCounterForAccess(t *testing.T) {
	hash := strings.Repeat("c", 64)
	trialName, _ := nftTrialQuotaName(hash)
	passName, _ := nftProviderPassQuotaName(hash, 987654321)
	commands, err := buildNftQuotaBootstrapWithAccess(
		nil,
		[]nftAccessQuota{
			{Name: trialName, LimitBytes: 25_000_000, UsedBytes: 1000, IP: "192.0.2.10"},
			{Name: passName, LimitBytes: 50_000_000, UsedBytes: 2000, IP: "192.0.2.11"},
		},
		"br-voucher",
	)
	if err != nil {
		t.Fatalf("build identity quota rules: %v", err)
	}

	required := []string{
		"add quota inet openlink_quota " + trialName + " { until 25000000 bytes used 1000 bytes; }",
		"add quota inet openlink_quota " + passName + " { until 50000000 bytes used 2000 bytes; }",
		"192.0.2.10 : \"" + trialName + "\"",
		"192.0.2.11 : \"" + passName + "\"",
		"ip saddr map @client_quota",
		"ip daddr map @client_quota",
	}
	for _, fragment := range required {
		if !strings.Contains(commands, fragment) {
			t.Errorf("generated ruleset missing %q:\n%s", fragment, commands)
		}
	}
	if strings.Count(commands, "add quota inet openlink_quota ") != 2 {
		t.Fatalf("expected exactly two independent identity counters:\n%s", commands)
	}
}

func TestInitializeAccessQuotaRuntimeDoesNothingWithoutActiveLimitedSessions(t *testing.T) {
	isolateFreeTrialDatabase(t)
	isolateProviderPassDatabase(t)
	if err := initializeAccessQuotaRuntime(); err != nil {
		t.Fatalf("empty access quota startup should not require a guest interface: %v", err)
	}
}
