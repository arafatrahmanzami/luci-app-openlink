package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestValidatePendingMACAllowlistDeauth(t *testing.T) {
	got, err := validatePendingMACAllowlistDeauth([]string{"02:AA:BB:CC:DD:EE"})
	if err != nil {
		t.Fatalf("valid pending MAC rejected: %v", err)
	}
	if !reflect.DeepEqual(got, []string{"02:aa:bb:cc:dd:ee"}) {
		t.Fatalf("normalized pending MACs = %#v", got)
	}
	for _, invalid := range [][]string{
		{"not-a-mac"},
		{"01:00:5e:00:00:01"},
		{"00:00:00:00:00:00"},
		{"02:00:00:00:00:01", "02:00:00:00:00:01"},
	} {
		if _, err := validatePendingMACAllowlistDeauth(invalid); err == nil {
			t.Errorf("invalid pending deauthentication metadata accepted: %#v", invalid)
		}
	}
}

func TestNormalizeAndValidateMACAllowlistDevices(t *testing.T) {
	devices, err := normalizeAndValidateMACAllowlistDevices([]MACAllowlistDevice{
		{
			Name:                 "  Tablet  ",
			MAC:                  "02:AA:BB:CC:DD:EE",
			Enabled:              true,
			SessionTimeoutMinute: 120,
			UploadRateKbps:       256,
			DownloadRateKbps:     1024,
			UploadQuotaKB:        4096,
			DownloadQuotaKB:      8192,
		},
	})
	if err != nil {
		t.Fatalf("valid private unicast MAC rejected: %v", err)
	}
	if len(devices) != 1 || devices[0].Name != "Tablet" || devices[0].MAC != "02:aa:bb:cc:dd:ee" {
		t.Fatalf("device was not normalized: %#v", devices)
	}

	tests := []struct {
		name    string
		devices []MACAllowlistDevice
	}{
		{
			name: "duplicate after normalization",
			devices: []MACAllowlistDevice{
				{Name: "Tablet", MAC: "02:AA:BB:CC:DD:EE"},
				{Name: "Laptop", MAC: "02:aa:bb:cc:dd:ee"},
			},
		},
		{name: "multicast MAC", devices: []MACAllowlistDevice{{Name: "Invalid", MAC: "01:00:5e:00:00:01"}}},
		{name: "all-zero MAC", devices: []MACAllowlistDevice{{Name: "Invalid", MAC: "00:00:00:00:00:00"}}},
		{name: "empty name", devices: []MACAllowlistDevice{{MAC: "02:00:00:00:00:01"}}},
		{name: "negative timeout", devices: []MACAllowlistDevice{{Name: "Invalid", MAC: "02:00:00:00:00:01", SessionTimeoutMinute: -1}}},
		{name: "timeout too high", devices: []MACAllowlistDevice{{Name: "Invalid", MAC: "02:00:00:00:00:01", SessionTimeoutMinute: maxMACAllowlistTimeoutMinute + 1}}},
		{name: "negative rate", devices: []MACAllowlistDevice{{Name: "Invalid", MAC: "02:00:00:00:00:01", UploadRateKbps: -1}}},
		{name: "negative quota", devices: []MACAllowlistDevice{{Name: "Invalid", MAC: "02:00:00:00:00:01", DownloadQuotaKB: -1}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := normalizeAndValidateMACAllowlistDevices(tt.devices); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}

	tooMany := make([]MACAllowlistDevice, maxMACAllowlistDevices+1)
	for i := range tooMany {
		tooMany[i] = MACAllowlistDevice{
			Name: "Device",
			MAC: []string{
				"02:00:00:00:00:01", "02:00:00:00:00:02",
				"02:00:00:00:00:03", "02:00:00:00:00:04",
				"02:00:00:00:00:05", "02:00:00:00:00:06",
				"02:00:00:00:00:07", "02:00:00:00:00:08",
				"02:00:00:00:00:09", "02:00:00:00:00:0a",
				"02:00:00:00:00:0b", "02:00:00:00:00:0c",
				"02:00:00:00:00:0d", "02:00:00:00:00:0e",
				"02:00:00:00:00:0f", "02:00:00:00:00:10",
				"02:00:00:00:00:11", "02:00:00:00:00:12",
				"02:00:00:00:00:13", "02:00:00:00:00:14",
				"02:00:00:00:00:15", "02:00:00:00:00:16",
				"02:00:00:00:00:17", "02:00:00:00:00:18",
				"02:00:00:00:00:19", "02:00:00:00:00:1a",
				"02:00:00:00:00:1b", "02:00:00:00:00:1c",
				"02:00:00:00:00:1d", "02:00:00:00:00:1e",
				"02:00:00:00:00:1f", "02:00:00:00:00:20",
				"02:00:00:00:00:21",
			}[i],
		}
	}
	if _, err := normalizeAndValidateMACAllowlistDevices(tooMany); err == nil {
		t.Fatal("expected max-device validation error")
	}
}

func TestRenderOpenNDSPreemptiveMACEntries(t *testing.T) {
	state := macAllowlistState{
		Enabled: true,
		Devices: []MACAllowlistDevice{
			{
				MAC: "02:00:00:00:00:02", Enabled: true,
				SessionTimeoutMinute: 120, UploadRateKbps: 256,
				DownloadRateKbps: 1024, UploadQuotaKB: 4096, DownloadQuotaKB: 8192,
			},
			{MAC: "02:00:00:00:00:01", Enabled: false},
		},
	}
	want := []string{
		"mac=02:00:00:00:00:02;sessiontimeout=120;uploadrate=256;downloadrate=1024;uploadquota=4096;downloadquota=8192",
	}
	if got := renderOpenNDSPreemptiveMACEntries(state); !reflect.DeepEqual(got, want) {
		t.Fatalf("rendered entries = %#v, want %#v", got, want)
	}
	state.Enabled = false
	if got := renderOpenNDSPreemptiveMACEntries(state); len(got) != 0 {
		t.Fatalf("disabled master switch must render no entries, got %#v", got)
	}
}

func TestPlanMACAllowlistUCIReplacesOnlyOpenLinkOwnedEntries(t *testing.T) {
	oldEntry := "mac=02:00:00:00:00:01;sessiontimeout=60;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0"
	manualEntry := "mac=02:00:00:00:00:09;sessiontimeout=0;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0"
	newEntry := "mac=02:00:00:00:00:02;sessiontimeout=120;uploadrate=256;downloadrate=512;uploadquota=1000;downloadquota=2000"
	snapshot := strings.Join([]string{
		"opennds.cfg001=opennds",
		"opennds.cfg001.enabled='1'",
		"opennds.cfg001.auto_run='1'",
		"opennds.cfg001.allow_preemptive_authentication='1'",
		"opennds.cfg001.preemptivemac='" + oldEntry + "'",
		"opennds.cfg001.preemptivemac='" + manualEntry + "'",
	}, "\n")

	plan, err := planMACAllowlistUCI(snapshot, []string{oldEntry}, []string{newEntry})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Section != "cfg001" || !plan.ServiceEnabled {
		t.Fatalf("unexpected plan metadata: %#v", plan)
	}
	want := [][]string{
		{"del_list", "opennds.cfg001.preemptivemac=" + oldEntry},
		{"add_list", "opennds.cfg001.preemptivemac=" + newEntry},
	}
	if !reflect.DeepEqual(plan.Commands, want) {
		t.Fatalf("commands = %#v, want %#v", plan.Commands, want)
	}
}

func TestPlanMACAllowlistUCIUnchangedEntryDoesNotCreateCommands(t *testing.T) {
	entry := "mac=02:00:00:00:00:01;sessiontimeout=60;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0"
	snapshot := strings.Join([]string{
		"opennds.cfg001=opennds",
		"opennds.cfg001.enabled='1'",
		"opennds.cfg001.auto_run='1'",
		"opennds.cfg001.preemptivemac='" + entry + "'",
	}, "\n")
	plan, err := planMACAllowlistUCI(snapshot, []string{entry}, []string{entry})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Commands) != 0 {
		t.Fatalf("unchanged entry must not cause UCI writes or an OpenNDS restart: %#v", plan.Commands)
	}
	if !plan.ServiceEnabled {
		t.Fatal("expected enabled, non-dormant OpenNDS")
	}
}

func TestPlanMACAllowlistUCIRejectsUnsafeOrAmbiguousConfig(t *testing.T) {
	entry := "mac=02:00:00:00:00:02;sessiontimeout=0;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0"
	base := "opennds.cfg001=opennds\nopennds.cfg001.enabled='1'\nopennds.cfg001.auto_run='1'\n"
	tests := []struct {
		name     string
		snapshot string
		old      []string
		desired  []string
	}{
		{
			name:     "preemptive authentication disabled",
			snapshot: base + "opennds.cfg001.allow_preemptive_authentication='0'\n",
			desired:  []string{entry},
		},
		{
			name:     "conflicting manually managed MAC",
			snapshot: base + "opennds.cfg001.preemptivemac='mac=02:00:00:00:00:02;sessiontimeout=10'\n",
			desired:  []string{entry},
		},
		{
			name:     "multiple main sections",
			snapshot: base + "opennds.cfg002=opennds\n",
			desired:  []string{entry},
		},
		{
			name:     "invalid service enabled value",
			snapshot: "opennds.cfg001=opennds\nopennds.cfg001.enabled='maybe'\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := planMACAllowlistUCI(tt.snapshot, tt.old, tt.desired); err == nil {
				t.Fatal("expected configuration safety error")
			}
		})
	}
}

func TestPlanMACAllowlistUCIDoesNotRestartDormantOpenNDS(t *testing.T) {
	snapshot := "opennds.cfg001=opennds\nopennds.cfg001.enabled='1'\nopennds.cfg001.auto_run='0'\n"
	plan, err := planMACAllowlistUCI(snapshot, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.ServiceEnabled {
		t.Fatal("auto_run=0 must be treated as dormant; Apply must not restart OpenNDS")
	}
}

func TestPlanMACAllowlistUCIDoesNotRemoveManualDuplicate(t *testing.T) {
	entry := "mac=02:00:00:00:00:01;sessiontimeout=60;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0"
	snapshot := strings.Join([]string{
		"opennds.cfg001=opennds",
		"opennds.cfg001.enabled='1'",
		"opennds.cfg001.preemptivemac='" + entry + "'",
		"opennds.cfg001.preemptivemac='" + entry + "'",
	}, "\n")
	plan, err := planMACAllowlistUCI(snapshot, []string{entry}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Commands) != 0 {
		t.Fatalf("duplicate administrator entry must be preserved, commands: %#v", plan.Commands)
	}
}

func TestValidateAppliedMACAllowlistEntriesRejectsMalformedState(t *testing.T) {
	valid := "mac=02:00:00:00:00:01;sessiontimeout=120;uploadrate=256;downloadrate=512;uploadquota=1000;downloadquota=2000"
	got, err := validateAppliedMACAllowlistEntries([]string{valid})
	if err != nil {
		t.Fatalf("valid owned entry rejected: %v", err)
	}
	if len(got) != 1 || got[0] != valid {
		t.Fatalf("validated entries = %#v, want %#v", got, []string{valid})
	}

	for _, invalid := range []string{
		valid + ";custom=arbitrary",
		"mac=02:00:00:00:00:01;sessiontimeout=-1;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0",
		"mac=01:00:00:00:00:01;sessiontimeout=0;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0",
		"mac=02:00:00:00:00:01;sessiontimeout=0;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0;extra=x",
	} {
		if _, err := validateAppliedMACAllowlistEntries([]string{invalid}); err == nil {
			t.Errorf("malformed persisted entry accepted: %q", invalid)
		}
	}
	if _, err := validateAppliedMACAllowlistEntries([]string{valid, valid}); err == nil {
		t.Fatal("duplicate owned entry accepted")
	}
}

func TestMACAllowlistChangedMACs(t *testing.T) {
	old := []string{
		"mac=02:00:00:00:00:01;sessiontimeout=60;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0",
		"mac=02:00:00:00:00:02;sessiontimeout=60;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0",
	}
	current := []string{
		"mac=02:00:00:00:00:02;sessiontimeout=120;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0",
		"mac=02:00:00:00:00:03;sessiontimeout=60;uploadrate=128;downloadrate=256;uploadquota=500;downloadquota=1000",
	}
	want := []string{"02:00:00:00:00:01", "02:00:00:00:00:02", "02:00:00:00:00:03"}
	if got := macAllowlistChangedMACs(old, current); !reflect.DeepEqual(got, want) {
		t.Fatalf("changed MACs = %#v, want %#v", got, want)
	}
}

func TestAdminMACAllowlistMetadataOnlyEditsDoNotRequestRestart(t *testing.T) {
	oldDataDir := dataDir
	dataDir = t.TempDir()
	defer func() { dataDir = oldDataDir }()

	post := func(enabled bool, devices []MACAllowlistDevice) {
		body, err := json.Marshal(macAllowlistUpdateRequest{Enabled: &enabled, Devices: &devices})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		adminMACAllowlistHandler(rec, httptest.NewRequest(http.MethodPost, "/admin/allowlist", bytes.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("POST status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
	read := func() macAllowlistState {
		state, err := loadMACAllowlistStateLocked()
		if err != nil {
			t.Fatal(err)
		}
		return state
	}

	// Enabling an empty allowlist changes only the saved label, not OpenNDS UCI.
	post(true, []MACAllowlistDevice{})
	state := read()
	if state.PendingRestart {
		t.Fatal("enabling an empty allowlist must not request an OpenNDS restart")
	}

	// A newly saved device requires Apply because the UCI list differs.
	post(true, []MACAllowlistDevice{{Name: "Tablet", MAC: "02:00:00:00:00:01", Enabled: true}})
	state = read()
	if !state.PendingRestart {
		t.Fatal("adding a device must mark the desired UCI policy as pending")
	}

	// Reverting the unapplied edit to the currently applied empty list cancels it.
	post(true, []MACAllowlistDevice{})
	state = read()
	if state.PendingRestart {
		t.Fatal("reverting an unapplied change must clear the pending Apply marker")
	}

	// Renaming a disabled device is metadata-only and must not trigger a restart.
	post(false, []MACAllowlistDevice{{Name: "Old label", MAC: "02:00:00:00:00:02", Enabled: false}})
	state = read()
	if state.PendingRestart {
		t.Fatal("changing a label while the allowlist is disabled must not request a restart")
	}
}

func TestAdminMACAllowlistPersistsPrivatelyAndDoesNotExposeAppliedEntries(t *testing.T) {
	oldDataDir := dataDir
	dataDir = t.TempDir()
	defer func() { dataDir = oldDataDir }()

	enabled := true
	devices := []MACAllowlistDevice{{
		Name: "Router-tablet", MAC: "02:00:00:00:00:01", Enabled: true,
	}}
	body, err := json.Marshal(macAllowlistUpdateRequest{
		Enabled: &enabled,
		Devices: &devices,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/admin/allowlist", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	adminMACAllowlistHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST status=%d body=%s", rec.Code, rec.Body.String())
	}
	state, err := loadMACAllowlistStateLocked()
	if err != nil {
		t.Fatal(err)
	}
	if !state.Enabled || len(state.Devices) != 1 || !state.PendingRestart {
		t.Fatalf("unexpected persisted state: %#v", state)
	}
	info, err := os.Stat(filepath.Join(dataDir, "mac_allowlist.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("allowlist file mode = %o, want 600", info.Mode().Perm())
	}

	state.AppliedEntries = []string{"mac=02:00:00:00:00:09;sessiontimeout=0;uploadrate=0;downloadrate=0;uploadquota=0;downloadquota=0"}
	if err := saveMACAllowlistStateLocked(state); err != nil {
		t.Fatal(err)
	}
	getReq := httptest.NewRequest(http.MethodGet, "/admin/allowlist", nil)
	getRec := httptest.NewRecorder()
	adminMACAllowlistHandler(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET status=%d body=%s", getRec.Code, getRec.Body.String())
	}
	if strings.Contains(getRec.Body.String(), "applied_entries") || strings.Contains(getRec.Body.String(), "02:00:00:00:00:09") {
		t.Fatalf("internal UCI ownership metadata leaked: %s", getRec.Body.String())
	}
}
