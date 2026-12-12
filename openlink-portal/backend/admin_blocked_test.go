package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type blockedTestRunner struct {
	output []byte
	err    error
	calls  []string
}

func (r *blockedTestRunner) Run(_ context.Context, name string, args []string, _ []byte) ([]byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	return append([]byte(nil), r.output...), r.err
}

func useTemporaryBlockedDirectory(t *testing.T) {
	t.Helper()
	previous := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = previous })
}

func blockedTestRecord(mac, name string, now time.Time) blockedDeviceRecord {
	return blockedDeviceRecord{MAC: mac, Name: name, Reason: "Test entry", CreatedAt: now, UpdatedAt: now}
}

func TestCanonicalBlockedDeviceMAC(t *testing.T) {
	got, err := canonicalBlockedDeviceMAC("02:AA:BB:CC:DD:EE")
	if err != nil || got != "02:aa:bb:cc:dd:ee" {
		t.Fatalf("canonicalBlockedDeviceMAC() = %q, %v", got, err)
	}
	for _, value := range []string{
		"not-a-mac",
		"01:00:5e:00:00:01",
		"00:00:00:00:00:00",
		"02:00:00:00:00:01:02",
	} {
		if _, err := canonicalBlockedDeviceMAC(value); err == nil {
			t.Errorf("invalid MAC %q was accepted", value)
		}
	}
}

func TestNormalizeBlockedDevices(t *testing.T) {
	now := time.Now().UTC()
	got, err := normalizeBlockedDevices([]blockedDeviceRecord{
		blockedTestRecord("02:AA:BB:CC:DD:EE", "  Guest phone  ", now),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].MAC != "02:aa:bb:cc:dd:ee" || got[0].Name != "Guest phone" {
		t.Fatalf("normalized records = %#v", got)
	}
	duplicate := []blockedDeviceRecord{
		blockedTestRecord("02:AA:BB:CC:DD:EE", "Phone", now),
		blockedTestRecord("02:aa:bb:cc:dd:ee", "Tablet", now),
	}
	if _, err := normalizeBlockedDevices(duplicate); err == nil {
		t.Fatal("duplicate normalized MACs were accepted")
	}
	control := []blockedDeviceRecord{blockedTestRecord("02:00:00:00:00:01", strings.Join([]string{"Bad", "Name"}, string(rune(10))), now)}
	if _, err := normalizeBlockedDevices(control); err == nil {
		t.Fatal("control characters in device name were accepted")
	}
}

func TestRenderBlockedDeviceNFTUsesActualGuestBridgePorts(t *testing.T) {
	macs := []string{"02:AA:BB:CC:DD:EE", "02:00:00:00:00:02"}
	ports := []string{"wlan1-2", "eth0.3"}
	got, err := renderBlockedDeviceNFT(ports, macs)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"destroy table bridge openlink_device_deny",
		"table bridge openlink_device_deny",
		"set guest_ports",
		"type ifname",
		"elements = { \"eth0.3\", \"wlan1-2\" }",
		"set blocked_macs",
		"elements = { 02:00:00:00:00:02, 02:aa:bb:cc:dd:ee }",
		"type filter hook prerouting priority -200",
		"ibrname @guest_ports ether saddr @blocked_macs counter drop",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendered deny policy missing %q: %s", want, got)
		}
	}
	if strings.Contains(got, "ibrname \"br-voucher\"") || strings.Contains(got, "table inet fw4") {
		t.Fatal("deny policy must match bridge member ports and must not replace the normal fw4 table")
	}
	if _, err := renderBlockedDeviceNFT([]string{"wlan1-2; drop"}, macs); err == nil {
		t.Fatal("unsafe bridge port name was accepted")
	}
}

func TestRenderBlockedDeviceNFTAllowsEmptyMACSet(t *testing.T) {
	got, err := renderBlockedDeviceNFT([]string{"wlan1-2"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "set blocked_macs") || strings.Contains(got, "elements = { }") {
		t.Fatalf("empty deny set should be represented without elements: %s", got)
	}
}

func TestNormalizeBlockedPorts(t *testing.T) {
	got, err := normalizeBlockedPorts([]string{"wlan1-2", "eth0.3"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "eth0.3,wlan1-2" {
		t.Fatalf("normalized ports = %#v", got)
	}
	for _, invalid := range [][]string{
		{},
		{"wlan1-2", "wlan1-2"},
		{"wlan1-2;drop"},
		{"1234567890123456"},
	} {
		if _, err := normalizeBlockedPorts(invalid); err == nil {
			t.Errorf("invalid bridge ports %#v were accepted", invalid)
		}
	}
}

func TestReadOpenNDSBridgePorts(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"wlan1-2", "eth0.3"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	readDir := func(path string) ([]os.DirEntry, error) {
		if path != "/sys/class/net/br-voucher/brif" {
			t.Fatalf("unexpected bridge membership path %q", path)
		}
		return os.ReadDir(dir)
	}
	got, err := readOpenNDSBridgePorts("br-voucher", readDir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "eth0.3,wlan1-2" {
		t.Fatalf("bridge ports = %#v", got)
	}
	if _, err := readOpenNDSBridgePorts("br-voucher", func(string) ([]os.DirEntry, error) {
		return []os.DirEntry{}, nil
	}); err == nil {
		t.Fatal("empty bridge port list must fail closed")
	}
}

func TestInspectBlockedNFTTableVerifiesBridgePortsAndMACs(t *testing.T) {
	output := []byte(`table bridge openlink_device_deny {
 set guest_ports {
  type ifname
  elements = { "eth0.3", "wlan1-2" }
 }
 set blocked_macs {
  type ether_addr
  elements = { 02:00:00:00:00:01 }
 }
 chain deny_guest_clients {
  type filter hook prerouting priority -200; policy accept;
  ibrname @guest_ports ether saddr @blocked_macs counter drop
 }
}`)
	runner := &blockedTestRunner{output: output}
	ok, err := inspectBlockedNFTTable(runner, []string{"eth0.3", "wlan1-2"}, []string{"02:00:00:00:00:01"})
	if err != nil || !ok {
		t.Fatalf("expected active table verification success: ok=%t err=%v", ok, err)
	}
	if _, err := inspectBlockedNFTTable(runner, []string{"br-voucher"}, []string{"02:00:00:00:00:01"}); err == nil {
		t.Fatal("wrong bridge port set was accepted")
	}
	if _, err := inspectBlockedNFTTable(runner, []string{"eth0.3"}, []string{"02:00:00:00:00:02"}); err == nil {
		t.Fatal("missing blocked MAC was accepted")
	}
}
func TestParseBlockedFirewallIncludeOwnership(t *testing.T) {
	valid := strings.Join([]string{
		"firewall.openlink_device_deny=include",
		"firewall.openlink_device_deny.type='nftables'",
		"firewall.openlink_device_deny.path='/data/openlink_device_deny.nft'",
		"firewall.openlink_device_deny.position='ruleset-pre'",
		"firewall.openlink_device_deny.enabled='1'",
	}, string(rune(10)))
	include, err := parseBlockedFirewallInclude(valid)
	if err != nil || !blockedFirewallIncludeOwned(include) {
		t.Fatalf("valid managed include not recognized: %#v, %v", include, err)
	}
	conflict := strings.Replace(valid, "/data/openlink_device_deny.nft", "/etc/custom.nft", 1)
	other, err := parseBlockedFirewallInclude(conflict)
	if err != nil || blockedFirewallIncludeOwned(other) {
		t.Fatalf("unowned include treated as OpenLink-owned: %#v, %v", other, err)
	}
	unexpected := valid + string(rune(10)) + "firewall.openlink_device_deny.extra='custom'"
	if _, err := parseBlockedFirewallInclude(unexpected); err == nil {
		t.Fatal("unexpected extra option was accepted")
	}
}

func TestParseUCIChangesOnlyBlockedSection(t *testing.T) {
	if err := parseUCIChangesOnlyBlockedSection(""); err != nil {
		t.Fatal(err)
	}
	if err := parseUCIChangesOnlyBlockedSection("firewall.openlink_device_deny.enabled='1'"); err != nil {
		t.Fatal(err)
	}
	if err := parseUCIChangesOnlyBlockedSection("+firewall.openlink_device_deny.enabled='1'"); err != nil {
		t.Fatalf("UCI add diff should be accepted: %v", err)
	}
	if err := parseUCIChangesOnlyBlockedSection("-firewall.openlink_device_deny.enabled='0'"); err != nil {
		t.Fatalf("UCI delete diff should be accepted: %v", err)
	}
	if err := parseUCIChangesOnlyBlockedSection("firewall.openlink_device_deny_extra.enabled='1'"); err == nil {
		t.Fatal("lookalike section must not be treated as owned")
	}
	mixed := "firewall.lan.input='DROP'" + string(rune(10)) + "firewall.openlink_device_deny.enabled='1'"
	if err := parseUCIChangesOnlyBlockedSection(mixed); err == nil {
		t.Fatal("unrelated pending firewall changes were accepted")
	}
}

func TestBlockedStatePendingApply(t *testing.T) {
	state := emptyBlockedDeviceState()
	if blockedStateNeedsApply(state) {
		t.Fatal("empty disabled state should not be pending")
	}
	now := time.Now().UTC()
	state.Enabled = true
	state.Devices = []blockedDeviceRecord{blockedTestRecord("02:00:00:00:00:01", "Phone", now)}
	if !blockedStateNeedsApply(state) {
		t.Fatal("new desired block entry should require Apply")
	}
	state.Applied = true
	state.AppliedMACs = []string{"02:00:00:00:00:01"}
	state.AppliedPorts = []string{"eth0.3", "wlan1-2"}
	if blockedStateNeedsApply(state) {
		t.Fatal("matching applied block policy should not be pending")
	}
	state.Enabled = false
	if !blockedStateNeedsApply(state) {
		t.Fatal("disabling an applied policy should require Apply")
	}
}

func TestBlockedDeviceStatePersistsPrivately(t *testing.T) {
	useTemporaryBlockedDirectory(t)
	now := time.Now().UTC()
	state := emptyBlockedDeviceState()
	state.Enabled = true
	state.Devices = []blockedDeviceRecord{blockedTestRecord("02:00:00:00:00:01", "Phone", now)}
	blockedDeviceMu.Lock()
	err := saveBlockedDeviceStateLocked(state)
	loaded, loadErr := loadBlockedDeviceStateLocked()
	blockedDeviceMu.Unlock()
	if err != nil || loadErr != nil {
		t.Fatalf("save/load blocked state: save=%v load=%v", err, loadErr)
	}
	if len(loaded.Devices) != 1 || loaded.Devices[0].Name != "Phone" {
		t.Fatalf("loaded state = %#v", loaded)
	}
	info, err := os.Stat(blockedDevicesPath())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("blocked state mode = %o, want 600", info.Mode().Perm())
	}
}

func TestWriteBlockedNFTAtomicUsesPrivateMode(t *testing.T) {
	path := t.TempDir() + "/policy.nft"
	content := "table bridge test {}" + string(rune(10))
	if err := writeBlockedNFTAtomic(path, content); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("nft snippet mode = %o, want 600", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != content {
		t.Fatalf("snippet content = %q, err=%v", data, err)
	}
}

func TestReadOpenNDSGatewayBridgeRequiresBridgeSysfs(t *testing.T) {
	runner := &blockedTestRunner{output: []byte("br-voucher")}
	got, err := readOpenNDSGatewayBridge(runner, func(path string) error {
		if path != "/sys/class/net/br-voucher/bridge" {
			t.Fatalf("bridge sysfs path = %q", path)
		}
		return nil
	})
	if err != nil || got != "br-voucher" {
		t.Fatalf("read gateway bridge = %q, %v", got, err)
	}
	if _, err := readOpenNDSGatewayBridge(runner, func(string) error { return errors.New("not a bridge") }); err == nil {
		t.Fatal("non-bridge gateway interface was accepted")
	}
}

func TestAdminBlockedDevicesHandlerSaveAndGet(t *testing.T) {
	useTemporaryBlockedDirectory(t)
	now := time.Now().UTC()
	enabled := true
	body, err := json.Marshal(blockedDeviceUpdateRequest{
		Enabled: &enabled,
		Devices: []blockedDeviceRecord{blockedTestRecord("02:00:00:00:00:01", "Guest phone", now)},
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/admin/blocked", strings.NewReader(string(body)))
	result := httptest.NewRecorder()
	adminBlockedDevicesHandler(result, request)
	if result.Code != 200 || !strings.Contains(result.Body.String(), "access_policy_changed") {
		t.Fatalf("save response = %d %s", result.Code, result.Body.String())
	}
	get := httptest.NewRequest("GET", "/admin/blocked", nil)
	getResult := httptest.NewRecorder()
	adminBlockedDevicesHandler(getResult, get)
	var response blockedDeviceResponse
	if err := json.Unmarshal(getResult.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if getResult.Code != 200 || !response.Enabled || len(response.Devices) != 1 ||
		response.Devices[0].Name != "Guest phone" || !response.PendingApply || response.Active {
		t.Fatalf("blocked-device response = %#v status=%d", response, getResult.Code)
	}
}
