package main

import (
	"errors"
	"testing"
	"time"
)

func TestBuildAdminDashboardDeviceSummaryCountsOnlyAuthoritativeStates(t *testing.T) {
	now := time.Now().UTC()
	allowlist := emptyMACAllowlistState()
	allowlist.Enabled = true
	allowlist.Devices = []MACAllowlistDevice{
		{Name: "Allowed phone", MAC: "02:00:00:00:00:01", Enabled: true},
		{Name: "Disabled tablet", MAC: "02:00:00:00:00:02", Enabled: false},
		{Name: "Allowed laptop", MAC: "02:00:00:00:00:03", Enabled: true},
	}
	allowlist.AppliedEntries = []string{
		"mac=02:00:00:00:00:01;sessiontimeout=0;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0",
	}
	clients := []adminOpenNDSClientRecord{
		{MAC: "02:00:00:00:00:01", IP: "192.168.254.10", State: ndsStateAuthenticated},
		{MAC: "02:00:00:00:00:02", IP: "192.168.254.11", State: ndsStateAuthenticated},
		{MAC: "02:00:00:00:00:03", IP: "192.168.254.12", State: ndsStatePreauthenticated},
		{MAC: "02:00:00:00:00:04", IP: "192.168.254.13", State: ndsStateTrusted},
	}
	blocked := emptyBlockedDeviceState()
	blocked.Enabled = true
	blocked.Applied = true
	blocked.AppliedBridge = "br-voucher"
	blocked.AppliedMACs = []string{"02:00:00:00:00:09"}
	blocked.AppliedPorts = []string{"eth0.3", "wlan1-2"}
	blocked.Devices = []blockedDeviceRecord{
		{MAC: "02:00:00:00:00:09", Name: "Blocked phone", CreatedAt: now, UpdatedAt: now},
	}
	summary := buildAdminDashboardDeviceSummary(clients, true, allowlist, nil, blocked, nil)
	if !summary.OpenNDSAvailable || summary.OpenNDSClientCount != 4 ||
		summary.AuthenticatedClients != 2 || summary.PreauthenticatedClients != 1 {
		t.Fatalf("OpenNDS counts = %#v", summary)
	}
	if !summary.AllowlistAvailable || !summary.AllowlistEnabled ||
		summary.AllowlistSavedCount != 2 || summary.AllowlistAppliedCount != 1 ||
		summary.AllowlistedOnlineCount != 1 || summary.AllowlistPendingRestart {
		t.Fatalf("allowlist summary = %#v", summary)
	}
	if !summary.BlockedStateAvailable || !summary.BlockedEnabled ||
		summary.BlockedSavedCount != 1 || summary.BlockedPendingApply ||
		!summary.BlockedApplyRecorded {
		t.Fatalf("blocked summary = %#v", summary)
	}
}

func TestBuildAdminDashboardDeviceSummaryMarksPendingPolicies(t *testing.T) {
	now := time.Now().UTC()
	allowlist := emptyMACAllowlistState()
	allowlist.Enabled = true
	allowlist.PendingRestart = true
	allowlist.Devices = []MACAllowlistDevice{
		{Name: "Pending allowed phone", MAC: "02:00:00:00:00:01", Enabled: true},
	}
	allowlist.AppliedEntries = []string{
		"mac=02:00:00:00:00:02;sessiontimeout=0;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0",
	}
	blocked := emptyBlockedDeviceState()
	blocked.Enabled = true
	blocked.Devices = []blockedDeviceRecord{
		{MAC: "02:00:00:00:00:03", Name: "Pending blocked device", CreatedAt: now, UpdatedAt: now},
	}
	summary := buildAdminDashboardDeviceSummary([]adminOpenNDSClientRecord{
		{MAC: "02:00:00:00:00:02", IP: "192.168.254.20", State: ndsStateAuthenticated},
	}, true, allowlist, nil, blocked, nil)
	if summary.AllowlistSavedCount != 1 || !summary.AllowlistPendingRestart ||
		summary.AllowlistedOnlineCount != 0 {
		t.Fatalf("pending allowlist must not count as active access: %#v", summary)
	}
	if summary.BlockedSavedCount != 1 || !summary.BlockedPendingApply ||
		summary.BlockedApplyRecorded {
		t.Fatalf("saved but unapplied denylist must not appear active: %#v", summary)
	}
}

func TestBuildAdminDashboardDeviceSummaryDistinguishesUnavailableSources(t *testing.T) {
	summary := buildAdminDashboardDeviceSummary(
		nil, false,
		emptyMACAllowlistState(), errors.New("allowlist read failed"),
		emptyBlockedDeviceState(), errors.New("blocked state read failed"),
	)
	if summary.OpenNDSAvailable || summary.AllowlistAvailable || summary.BlockedStateAvailable {
		t.Fatalf("unavailable sources marked available: %#v", summary)
	}
	if summary.OpenNDSClientCount != 0 || summary.AllowlistSavedCount != 0 ||
		summary.AllowlistedOnlineCount != 0 || summary.BlockedSavedCount != 0 {
		t.Fatalf("unavailable data must not fabricate counts: %#v", summary)
	}
}

func TestReadAdminDashboardDeviceSummaryLoadsPersistentPolicies(t *testing.T) {
	previous := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = previous })
	now := time.Now().UTC()

	allowlist := emptyMACAllowlistState()
	allowlist.Enabled = true
	allowlist.Devices = []MACAllowlistDevice{
		{Name: "Saved allowed", MAC: "02:00:00:00:00:01", Enabled: true},
	}
	allowlist.AppliedEntries = []string{
		"mac=02:00:00:00:00:01;sessiontimeout=0;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0",
	}
	macAllowlistMu.Lock()
	allowSaveErr := saveMACAllowlistStateLocked(allowlist)
	macAllowlistMu.Unlock()
	if allowSaveErr != nil {
		t.Fatal(allowSaveErr)
	}

	blocked := emptyBlockedDeviceState()
	blocked.Enabled = true
	blocked.Devices = []blockedDeviceRecord{
		{MAC: "02:00:00:00:00:02", Name: "Saved block", CreatedAt: now, UpdatedAt: now},
	}
	blockedDeviceMu.Lock()
	blockSaveErr := saveBlockedDeviceStateLocked(blocked)
	blockedDeviceMu.Unlock()
	if blockSaveErr != nil {
		t.Fatal(blockSaveErr)
	}

	summary := readAdminDashboardDeviceSummary([]adminOpenNDSClientRecord{
		{MAC: "02:00:00:00:00:01", IP: "192.168.254.30", State: ndsStateAuthenticated},
	}, true)
	if !summary.AllowlistAvailable || summary.AllowlistSavedCount != 1 ||
		summary.AllowlistAppliedCount != 1 || summary.AllowlistedOnlineCount != 1 {
		t.Fatalf("persistent allowlist summary = %#v", summary)
	}
	if !summary.BlockedStateAvailable || summary.BlockedSavedCount != 1 ||
		!summary.BlockedPendingApply || summary.BlockedApplyRecorded {
		t.Fatalf("persistent blocked summary = %#v", summary)
	}
}
