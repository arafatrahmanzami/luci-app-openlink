package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	maxBlockedDevices       = 128
	maxBlockedDeviceBody    = 16 * 1024
	maxBlockedDeviceName    = 64
	maxBlockedDeviceReason  = 160
	blockedFirewallSection  = "openlink_device_deny"
	blockedFirewallPath     = "/data/openlink_device_deny.nft"
	blockedFirewallTable    = "openlink_device_deny"
	blockedFirewallSet      = "blocked_macs"
	blockedFirewallPortsSet = "guest_ports"
	blockedFirewallChain    = "deny_guest_clients"
	blockedStateSchema      = 1
	blockedMaxCommandOutput = 2 * 1024 * 1024
)

var blockedDeviceMu sync.Mutex

type blockedDeviceRecord struct {
	MAC       string    `json:"mac"`
	Name      string    `json:"name,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type blockedDeviceState struct {
	Version       int                   `json:"version"`
	Enabled       bool                  `json:"enabled"`
	Devices       []blockedDeviceRecord `json:"devices"`
	Applied       bool                  `json:"applied"`
	AppliedBridge string                `json:"applied_bridge,omitempty"`
	AppliedMACs   []string              `json:"applied_macs,omitempty"`
	AppliedPorts  []string              `json:"applied_ports,omitempty"`
	UpdatedAt     time.Time             `json:"updated_at,omitempty"`
}

type blockedDeviceResponse struct {
	Enabled        bool                  `json:"enabled"`
	Devices        []blockedDeviceRecord `json:"devices"`
	PendingApply   bool                  `json:"pending_apply"`
	Enforcement    string                `json:"enforcement"`
	EnforcementMsg string                `json:"enforcement_message,omitempty"`
	Active         bool                  `json:"active"`
	AppliedBridge  string                `json:"applied_bridge,omitempty"`
	AppliedPorts   []string              `json:"applied_ports,omitempty"`
	MaxDevices     int                   `json:"max_devices"`
	Source         string                `json:"source"`
}

type blockedDeviceUpdateRequest struct {
	Enabled *bool                 `json:"enabled"`
	Devices []blockedDeviceRecord `json:"devices"`
}

type blockedFirewallInclude struct {
	Exists      bool
	SectionType string
	Type        string
	Path        string
	Position    string
	Enabled     string
}

type blockedCommandRunner interface {
	Run(context.Context, string, []string, []byte) ([]byte, error)
}

type blockedExecRunner struct{}

func (blockedExecRunner) Run(ctx context.Context, name string, args []string, input []byte) ([]byte, error) {
	if name == "" {
		return nil, errors.New("empty command name")
	}
	commandCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(commandCtx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if len(input) > 0 {
		cmd.Stdin = bytes.NewReader(input)
	}
	err := cmd.Run()
	if stdout.Len()+stderr.Len() > blockedMaxCommandOutput {
		return nil, errors.New("blocked-device command output exceeds size limit")
	}
	output := stdout.Bytes()
	if ctxErr := commandCtx.Err(); ctxErr != nil {
		return output, fmt.Errorf("command %s timed out: %w", name, ctxErr)
	}
	if err != nil {
		return output, fmt.Errorf("command %s failed: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return output, nil
}

func blockedDevicesPath() string {
	return filepath.Join(dataDir, "device_denylist.json")
}

func emptyBlockedDeviceState() blockedDeviceState {
	return blockedDeviceState{
		Version:     blockedStateSchema,
		Devices:     []blockedDeviceRecord{},
		AppliedMACs: []string{},
	}
}

func canonicalBlockedDeviceMAC(value string) (string, error) {
	mac, err := net.ParseMAC(strings.TrimSpace(value))
	if err != nil || len(mac) != 6 {
		return "", errors.New("a valid six-byte MAC address is required")
	}
	if mac[0]&1 != 0 || mac[0]|mac[1]|mac[2]|mac[3]|mac[4]|mac[5] == 0 {
		return "", errors.New("MAC address must be a non-zero unicast address")
	}
	return strings.ToLower(mac.String()), nil
}

func validateBlockedDeviceText(value string, maxBytes int, field string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) > maxBytes {
		return "", fmt.Errorf("%s must not exceed %d bytes", field, maxBytes)
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%s must not contain control characters", field)
		}
	}
	return value, nil
}

func normalizeBlockedDevices(devices []blockedDeviceRecord) ([]blockedDeviceRecord, error) {
	if len(devices) > maxBlockedDevices {
		return nil, fmt.Errorf("blocked-device list supports at most %d devices", maxBlockedDevices)
	}
	result := make([]blockedDeviceRecord, 0, len(devices))
	seen := make(map[string]struct{}, len(devices))
	for _, device := range devices {
		mac, err := canonicalBlockedDeviceMAC(device.MAC)
		if err != nil {
			return nil, err
		}
		device.MAC = mac
		device.Name, err = validateBlockedDeviceText(device.Name, maxBlockedDeviceName, "device name")
		if err != nil {
			return nil, err
		}
		device.Reason, err = validateBlockedDeviceText(device.Reason, maxBlockedDeviceReason, "block reason")
		if err != nil {
			return nil, err
		}
		if device.CreatedAt.IsZero() || device.UpdatedAt.IsZero() {
			return nil, errors.New("blocked-device record is missing creation/update timestamps")
		}
		if _, exists := seen[mac]; exists {
			return nil, fmt.Errorf("duplicate blocked MAC address: %s", mac)
		}
		seen[mac] = struct{}{}
		result = append(result, device)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].MAC < result[j].MAC })
	return result, nil
}

func normalizeBlockedMACs(macs []string) ([]string, error) {
	result := make([]string, 0, len(macs))
	seen := make(map[string]struct{}, len(macs))
	for _, value := range macs {
		mac, err := canonicalBlockedDeviceMAC(value)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[mac]; exists {
			return nil, fmt.Errorf("duplicate blocked MAC address: %s", mac)
		}
		seen[mac] = struct{}{}
		result = append(result, mac)
	}
	sort.Strings(result)
	return result, nil
}

func equalBlockedMACs(a, b []string) bool {
	left, errLeft := normalizeBlockedMACs(a)
	right, errRight := normalizeBlockedMACs(b)
	if errLeft != nil || errRight != nil || len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func desiredBlockedMACs(state blockedDeviceState) []string {
	if !state.Enabled {
		return []string{}
	}
	macs := make([]string, 0, len(state.Devices))
	for _, device := range state.Devices {
		macs = append(macs, device.MAC)
	}
	result, _ := normalizeBlockedMACs(macs)
	return result
}

func blockedPolicyMatches(state blockedDeviceState, bridge string, ports, macs []string) bool {
	return state.Enabled &&
		state.Applied &&
		state.AppliedBridge == bridge &&
		equalBlockedPorts(state.AppliedPorts, ports) &&
		equalBlockedMACs(state.AppliedMACs, macs)
}

func blockedStateNeedsApply(state blockedDeviceState) bool {
	if !state.Applied {
		return state.Enabled
	}
	if state.Applied && len(state.AppliedPorts) == 0 {
		return true
	}
	return !state.Enabled || !equalBlockedMACs(desiredBlockedMACs(state), state.AppliedMACs)
}

func loadBlockedDeviceStateLocked() (blockedDeviceState, error) {
	data, err := os.ReadFile(blockedDevicesPath())
	if errors.Is(err, os.ErrNotExist) {
		return emptyBlockedDeviceState(), nil
	}
	if err != nil {
		return blockedDeviceState{}, fmt.Errorf("read blocked-device state: %w", err)
	}
	var state blockedDeviceState
	if err := json.Unmarshal(data, &state); err != nil {
		return blockedDeviceState{}, fmt.Errorf("decode blocked-device state: %w", err)
	}
	if state.Version != blockedStateSchema {
		return blockedDeviceState{}, fmt.Errorf("unsupported blocked-device schema version %d", state.Version)
	}
	if state.Devices == nil {
		state.Devices = []blockedDeviceRecord{}
	}
	devices, err := normalizeBlockedDevices(state.Devices)
	if err != nil {
		return blockedDeviceState{}, fmt.Errorf("validate blocked-device state: %w", err)
	}
	applied, err := normalizeBlockedMACs(state.AppliedMACs)
	if err != nil {
		return blockedDeviceState{}, fmt.Errorf("validate applied blocked MACs: %w", err)
	}
	state.Devices = devices
	state.AppliedMACs = applied
	if state.Applied && len(state.AppliedPorts) > 0 {
		ports, err := normalizeBlockedPorts(state.AppliedPorts)
		if err != nil {
			return blockedDeviceState{}, fmt.Errorf("validate applied guest bridge ports: %w", err)
		}
		state.AppliedPorts = ports
	} else if state.AppliedPorts == nil {
		state.AppliedPorts = []string{}
	}
	if state.Applied && state.AppliedBridge != "" {
		if _, err := validateLinuxInterfaceName(state.AppliedBridge); err != nil {
			return blockedDeviceState{}, errors.New("persisted applied bridge name is invalid")
		}
	}
	return state, nil
}

func saveBlockedDeviceStateLocked(state blockedDeviceState) error {
	devices, err := normalizeBlockedDevices(state.Devices)
	if err != nil {
		return err
	}
	applied, err := normalizeBlockedMACs(state.AppliedMACs)
	if err != nil {
		return err
	}
	state.Version = blockedStateSchema
	state.Devices = devices
	state.AppliedMACs = applied
	if state.Applied {
		ports, err := normalizeBlockedPorts(state.AppliedPorts)
		if err != nil {
			return err
		}
		state.AppliedPorts = ports
	} else {
		state.AppliedPorts = []string{}
	}
	if state.Devices == nil {
		state.Devices = []blockedDeviceRecord{}
	}
	if state.AppliedMACs == nil {
		state.AppliedMACs = []string{}
	}
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return fmt.Errorf("create blocked-device data directory: %w", err)
	}
	if err := writeJSONAtomic(blockedDevicesPath(), state, 0600); err != nil {
		return fmt.Errorf("persist blocked-device state: %w", err)
	}
	return nil
}

func normalizeBlockedPorts(ports []string) ([]string, error) {
	result := make([]string, 0, len(ports))
	seen := make(map[string]struct{}, len(ports))
	for _, value := range ports {
		name, err := validateLinuxInterfaceName(value)
		if err != nil {
			return nil, fmt.Errorf("invalid guest bridge port name: %w", err)
		}
		if _, exists := seen[name]; exists {
			return nil, fmt.Errorf("duplicate guest bridge port %q", name)
		}
		seen[name] = struct{}{}
		result = append(result, name)
	}
	sort.Strings(result)
	if len(result) == 0 {
		return nil, errors.New("OpenNDS guest bridge has no attached ports")
	}
	return result, nil
}

func equalBlockedPorts(a, b []string) bool {
	left, errLeft := normalizeBlockedPorts(a)
	right, errRight := normalizeBlockedPorts(b)
	if errLeft != nil || errRight != nil || len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func readOpenNDSBridgePorts(bridge string, readDir func(string) ([]os.DirEntry, error)) ([]string, error) {
	bridge, err := validateLinuxInterfaceName(bridge)
	if err != nil {
		return nil, err
	}
	if readDir == nil {
		readDir = os.ReadDir
	}
	entries, err := readDir(filepath.Join("/sys/class/net", bridge, "brif"))
	if err != nil {
		return nil, fmt.Errorf("read attached ports for OpenNDS bridge %s: %w", bridge, err)
	}
	ports := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry == nil {
			return nil, errors.New("bridge port listing contains an invalid entry")
		}
		ports = append(ports, entry.Name())
	}
	return normalizeBlockedPorts(ports)
}

func renderBlockedDeviceNFT(ports []string, macs []string) (string, error) {
	normalizedPorts, err := normalizeBlockedPorts(ports)
	if err != nil {
		return "", err
	}
	normalizedMACs, err := normalizeBlockedMACs(macs)
	if err != nil {
		return "", err
	}
	quote := string(rune(34))
	quotedPorts := make([]string, 0, len(normalizedPorts))
	for _, port := range normalizedPorts {
		quotedPorts = append(quotedPorts, quote+port+quote)
	}
	lines := []string{
		"# OpenLink managed device denylist v1. Do not edit manually.",
		"destroy table bridge " + blockedFirewallTable,
		"table bridge " + blockedFirewallTable + " {",
		"    set " + blockedFirewallPortsSet + " {",
		"        type ifname",
		"        elements = { " + strings.Join(quotedPorts, ", ") + " }",
		"    }",
		"    set " + blockedFirewallSet + " {",
		"        type ether_addr",
	}
	if len(normalizedMACs) > 0 {
		lines = append(lines, "        elements = { "+strings.Join(normalizedMACs, ", ")+" }")
	}
	lines = append(lines,
		"    }",
		"    chain "+blockedFirewallChain+" {",
		"        type filter hook prerouting priority -200; policy accept;",
		"        ibrname @"+blockedFirewallPortsSet+" ether saddr @"+blockedFirewallSet+" counter drop comment "+quote+"OpenLink persistent guest-device denylist"+quote,
		"    }",
		"}",
	)
	return strings.Join(lines, string(rune(10))) + string(rune(10)), nil
}
func writeBlockedNFTAtomic(path, content string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".openlink-deny-*.tmp")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.WriteString(content); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if directory, err := os.Open(dir); err == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	return nil
}

func runBlockedCommand(runner blockedCommandRunner, name string, args []string, input []byte) ([]byte, error) {
	if runner == nil {
		runner = blockedExecRunner{}
	}
	return runner.Run(context.Background(), name, args, input)
}

func readBlockedUCI(runner blockedCommandRunner, args ...string) ([]byte, error) {
	return runBlockedCommand(runner, "/sbin/uci", args, nil)
}

func readOpenNDSGatewayBridge(runner blockedCommandRunner, stat func(string) error) (string, error) {
	output, err := readBlockedUCI(runner, "-q", "get", "opennds.@opennds[0].gatewayinterface")
	if err != nil {
		return "", fmt.Errorf("read the OpenNDS gateway interface: %w", err)
	}
	bridge, err := validateLinuxInterfaceName(string(output))
	if err != nil {
		return "", errors.New("OpenNDS gateway interface is missing or invalid")
	}
	if stat == nil {
		stat = func(path string) error {
			_, err := os.Stat(path)
			return err
		}
	}
	if err := stat(filepath.Join("/sys/class/net", bridge, "bridge")); err != nil {
		return "", fmt.Errorf("OpenNDS gateway interface %s is not a verified Linux bridge: %w", bridge, err)
	}
	return bridge, nil
}

func parseBlockedFirewallInclude(snapshot string) (blockedFirewallInclude, error) {
	prefix := "firewall." + blockedFirewallSection
	include := blockedFirewallInclude{}
	for _, rawLine := range strings.Split(snapshot, string(rune(10))) {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, prefix+"=") {
			if include.Exists {
				return blockedFirewallInclude{}, errors.New("duplicate OpenLink device-deny firewall sections")
			}
			include.Exists = true
			include.SectionType = strings.TrimPrefix(line, prefix+"=")
			continue
		}
		if !strings.HasPrefix(line, prefix+".") {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(line, prefix+"."), "=")
		if !ok {
			continue
		}
		value = unquoteUCIValue(value)
		switch key {
		case "type":
			include.Type = value
		case "path":
			include.Path = value
		case "position":
			include.Position = value
		case "enabled":
			include.Enabled = value
		default:
			return blockedFirewallInclude{}, fmt.Errorf("OpenLink device-deny firewall section contains an unexpected option %q", key)
		}
	}
	return include, nil
}

func blockedFirewallIncludeOwned(include blockedFirewallInclude) bool {
	return include.Exists &&
		include.SectionType == "include" &&
		include.Type == "nftables" &&
		include.Path == blockedFirewallPath &&
		include.Position == "ruleset-pre" &&
		include.Enabled == "1"
}

func parseUCIChangesOnlyBlockedSection(changes string) error {
	for _, rawLine := range strings.Split(strings.TrimSpace(changes), string(rune(10))) {
		line := strings.TrimSpace(rawLine)
		line = strings.TrimLeft(line, "+-")
		if line == "" {
			continue
		}
		prefix := "firewall." + blockedFirewallSection
		if line != prefix && !strings.HasPrefix(line, prefix+".") && !strings.HasPrefix(line, prefix+"=") {
			return errors.New("firewall has unrelated pending UCI changes; commit or revert them before applying the device denylist")
		}
	}
	return nil
}

func setBlockedFirewallInclude(runner blockedCommandRunner) error {
	commands := [][]string{
		{"set", "firewall." + blockedFirewallSection + "=include"},
		{"set", "firewall." + blockedFirewallSection + ".type=nftables"},
		{"set", "firewall." + blockedFirewallSection + ".path=" + blockedFirewallPath},
		{"set", "firewall." + blockedFirewallSection + ".position=ruleset-pre"},
		{"set", "firewall." + blockedFirewallSection + ".enabled=1"},
	}
	for _, args := range commands {
		if _, err := runBlockedCommand(runner, "/sbin/uci", args, nil); err != nil {
			return fmt.Errorf("configure OpenLink firewall include: %w", err)
		}
	}
	changes, err := readBlockedUCI(runner, "-q", "changes", "firewall")
	if err != nil {
		return fmt.Errorf("verify pending firewall UCI changes: %w", err)
	}
	if err := parseUCIChangesOnlyBlockedSection(string(changes)); err != nil {
		return err
	}
	if _, err := runBlockedCommand(runner, "/sbin/uci", []string{"-q", "commit", "firewall"}, nil); err != nil {
		return fmt.Errorf("commit OpenLink firewall include: %w", err)
	}
	return nil
}

func deleteBlockedFirewallInclude(runner blockedCommandRunner) error {
	if _, err := runBlockedCommand(runner, "/sbin/uci", []string{"-q", "delete", "firewall." + blockedFirewallSection}, nil); err != nil {
		return fmt.Errorf("remove OpenLink firewall include: %w", err)
	}
	changes, err := readBlockedUCI(runner, "-q", "changes", "firewall")
	if err != nil {
		return err
	}
	if err := parseUCIChangesOnlyBlockedSection(string(changes)); err != nil {
		return err
	}
	if _, err := runBlockedCommand(runner, "/sbin/uci", []string{"-q", "commit", "firewall"}, nil); err != nil {
		return fmt.Errorf("commit OpenLink firewall include removal: %w", err)
	}
	return nil
}

func inspectBlockedNFTTable(runner blockedCommandRunner, expectedPorts, expectedMACs []string) (bool, error) {
	ports, err := normalizeBlockedPorts(expectedPorts)
	if err != nil {
		return false, err
	}
	macs, err := normalizeBlockedMACs(expectedMACs)
	if err != nil {
		return false, err
	}
	output, err := runBlockedCommand(runner, "/usr/sbin/nft", []string{"list", "table", "bridge", blockedFirewallTable}, nil)
	if err != nil {
		return false, err
	}
	text := string(output)
	quote := string(rune(34))
	if !strings.Contains(text, "table bridge "+blockedFirewallTable) ||
		!strings.Contains(text, "set "+blockedFirewallPortsSet) ||
		!strings.Contains(text, "set "+blockedFirewallSet) ||
		!strings.Contains(text, "chain "+blockedFirewallChain) ||
		!strings.Contains(text, "ibrname @"+blockedFirewallPortsSet+" ether saddr @"+blockedFirewallSet) {
		return false, errors.New("active nftables table does not contain the expected bridge-port-scoped OpenLink deny rule")
	}
	for _, port := range ports {
		if !strings.Contains(text, quote+port+quote) {
			return false, fmt.Errorf("active nftables guest-port set is missing expected bridge port %s", port)
		}
	}
	for _, mac := range macs {
		if !strings.Contains(text, mac) {
			return false, fmt.Errorf("active nftables deny set is missing expected MAC %s", mac)
		}
	}
	return true, nil
}
func validateBlockedRuleset(runner blockedCommandRunner) error {
	output, err := runBlockedCommand(runner, "/sbin/fw4", []string{"print"}, nil)
	if err != nil {
		return fmt.Errorf("render complete fw4 ruleset: %w", err)
	}
	if len(output) == 0 || len(output) > blockedMaxCommandOutput {
		return errors.New("fw4 rendered an empty or oversized ruleset")
	}
	if _, err := runBlockedCommand(runner, "/usr/sbin/nft", []string{"-c", "-f", "-"}, output); err != nil {
		return fmt.Errorf("nftables bridge-family validation failed; firewall was not reloaded: %w", err)
	}
	return nil
}

func reloadBlockedFirewall(runner blockedCommandRunner) error {
	if _, err := runBlockedCommand(runner, "/etc/init.d/firewall", []string{"reload"}, nil); err != nil {
		return fmt.Errorf("reload firewall after device-deny change: %w", err)
	}
	return nil
}

func restoreBlockedFirewallInclude(runner blockedCommandRunner, original blockedFirewallInclude) error {
	if original.Exists {
		if !blockedFirewallIncludeOwned(original) {
			return errors.New("refusing to restore an unowned firewall include")
		}
		return nil
	}
	changes, err := readBlockedUCI(runner, "-q", "changes", "firewall")
	if err != nil {
		return err
	}
	if err := parseUCIChangesOnlyBlockedSection(string(changes)); err != nil {
		return err
	}
	if _, err := runBlockedCommand(runner, "/sbin/uci", []string{"-q", "delete", "firewall." + blockedFirewallSection}, nil); err != nil {
		return err
	}
	if _, err := runBlockedCommand(runner, "/sbin/uci", []string{"-q", "commit", "firewall"}, nil); err != nil {
		return err
	}
	return nil
}

func writeBlockedJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func adminBlockedDevicesHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		blockedDeviceMu.Lock()
		state, err := loadBlockedDeviceStateLocked()
		blockedDeviceMu.Unlock()
		if err != nil {
			log.Printf("OpenLink blocked-device state read failed: %v", err)
			writeBlockedJSONError(w, http.StatusServiceUnavailable, "Blocked-device state is unavailable")
			return
		}
		pending := blockedStateNeedsApply(state)
		enforcement := "disabled"
		active := false
		message := ""
		if state.Enabled {
			if pending {
				enforcement = "pending_apply"
				message = "Saved block entries or bridge-port membership have changed. Apply is required before enforcement can be reported active."
			} else if state.Applied && state.AppliedBridge != "" {
				currentBridge, bridgeErr := readOpenNDSGatewayBridge(blockedExecRunner{}, nil)
				var currentPorts []string
				var portsErr error
				if bridgeErr == nil {
					currentPorts, portsErr = readOpenNDSBridgePorts(currentBridge, nil)
				}
				if bridgeErr != nil || portsErr != nil || currentBridge != state.AppliedBridge || !equalBlockedPorts(currentPorts, state.AppliedPorts) {
					pending = true
					enforcement = "stale"
					message = "The OpenNDS bridge or its attached ports changed. Re-apply the policy to cover the current guest ports."
				} else {
					active, err = inspectBlockedNFTTable(blockedExecRunner{}, state.AppliedPorts, state.AppliedMACs)
					if err != nil {
						enforcement = "unverified"
						message = "The saved policy exists, but its active firewall state could not be verified."
					} else {
						enforcement = "active"
					}
				}
			} else {
				enforcement = "inactive"
				message = "No persistent deny policy has been applied."
			}
		}
		_ = json.NewEncoder(w).Encode(blockedDeviceResponse{
			Enabled: state.Enabled, Devices: state.Devices, PendingApply: pending,
			Enforcement: enforcement, EnforcementMsg: message, Active: active,
			AppliedBridge: state.AppliedBridge, AppliedPorts: state.AppliedPorts,
			MaxDevices: maxBlockedDevices, Source: "openlink_owned_firewall4_bridge_ports",
		})

	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, maxBlockedDeviceBody)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var request blockedDeviceUpdateRequest
		if err := decoder.Decode(&request); err != nil || decoder.Decode(&struct{}{}) != io.EOF || request.Enabled == nil || request.Devices == nil {
			writeBlockedJSONError(w, http.StatusBadRequest, "A boolean enabled field and devices array are required")
			return
		}
		now := time.Now().UTC()
		for i := range request.Devices {
			if request.Devices[i].CreatedAt.IsZero() {
				request.Devices[i].CreatedAt = now
			}
			request.Devices[i].UpdatedAt = now
		}
		devices, err := normalizeBlockedDevices(request.Devices)
		if err != nil {
			writeBlockedJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		blockedDeviceMu.Lock()
		state, err := loadBlockedDeviceStateLocked()
		if err == nil {
			existing := make(map[string]blockedDeviceRecord, len(state.Devices))
			for _, device := range state.Devices {
				existing[device.MAC] = device
			}
			for i := range devices {
				if old, exists := existing[devices[i].MAC]; exists {
					devices[i].CreatedAt = old.CreatedAt
				}
			}
			state.Enabled = *request.Enabled
			state.Devices = devices
			state.UpdatedAt = now
			err = saveBlockedDeviceStateLocked(state)
		}
		blockedDeviceMu.Unlock()
		if err != nil {
			log.Printf("OpenLink blocked-device save failed: %v", err)
			writeBlockedJSONError(w, http.StatusServiceUnavailable, "Could not save blocked-device entries")
			return
		}
		if err := recordAdminNotification(adminNotification{
			Type: "blocked_device_list_saved", Severity: "info",
			Message: "The persistent blocked-device list was saved. Apply is required before firewall enforcement changes.",
			Source:  "openlink_admin",
		}); err != nil {
			log.Printf("OpenLink blocked-device notification could not be saved: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "saved", "pending_apply": blockedStateNeedsApply(state), "access_policy_changed": false,
		})

	default:
		w.Header().Set("Allow", "GET, POST")
		writeBlockedJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func adminBlockedDevicesApplyHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeBlockedJSONError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}

	blockedDeviceMu.Lock()
	defer blockedDeviceMu.Unlock()

	state, err := loadBlockedDeviceStateLocked()
	if err != nil {
		writeBlockedJSONError(w, http.StatusServiceUnavailable, "Blocked-device state is unavailable")
		return
	}
	desiredMACs := desiredBlockedMACs(state)
	runner := blockedExecRunner{}

	pending, err := readBlockedUCI(runner, "-q", "changes", "firewall")
	if err != nil {
		writeBlockedJSONError(w, http.StatusServiceUnavailable, "Could not inspect firewall UCI state")
		return
	}
	if err := parseUCIChangesOnlyBlockedSection(string(pending)); err != nil && strings.TrimSpace(string(pending)) != "" {
		writeBlockedJSONError(w, http.StatusConflict, "Firewall has unrelated pending UCI changes; resolve them before applying the blocked-device policy")
		return
	}
	snapshot, err := readBlockedUCI(runner, "-q", "show", "firewall")
	if err != nil {
		writeBlockedJSONError(w, http.StatusServiceUnavailable, "Could not read firewall UCI configuration")
		return
	}
	include, err := parseBlockedFirewallInclude(string(snapshot))
	if err != nil {
		writeBlockedJSONError(w, http.StatusConflict, "Firewall include state is ambiguous")
		return
	}
	if include.Exists && !blockedFirewallIncludeOwned(include) {
		writeBlockedJSONError(w, http.StatusConflict, "The reserved OpenLink device-deny include name is already used by another firewall configuration")
		return
	}
	tables, tablesErr := runBlockedCommand(runner, "/usr/sbin/nft", []string{"-j", "list", "tables"}, nil)
	if tablesErr != nil {
		writeBlockedJSONError(w, http.StatusServiceUnavailable, "Could not inspect active nftables tables; deny policy was not changed")
		return
	}
	tableExists, tableErr := parseNftTableExistsJSON(tables, "bridge", blockedFirewallTable)
	if tableErr != nil {
		writeBlockedJSONError(w, http.StatusServiceUnavailable, "Could not parse active nftables table state; deny policy was not changed")
		return
	}
	if tableExists && !include.Exists {
		writeBlockedJSONError(w, http.StatusConflict, "The reserved OpenLink bridge table exists without its owned firewall include; manual review is required")
		return
	}

	if !state.Enabled {
		if !include.Exists {
			state.Applied = false
			state.AppliedBridge = ""
			state.AppliedMACs = []string{}
			state.AppliedPorts = []string{}
			state.UpdatedAt = time.Now().UTC()
			if err := saveBlockedDeviceStateLocked(state); err != nil {
				writeBlockedJSONError(w, http.StatusInternalServerError, "Could not persist disabled blocked-device state")
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "already_disabled", "pending_apply": false, "active": false})
			return
		}
		if err := deleteBlockedFirewallInclude(runner); err != nil {
			writeBlockedJSONError(w, http.StatusConflict, "Could not remove the owned firewall include")
			return
		}
		if err := reloadBlockedFirewall(runner); err != nil {
			_ = setBlockedFirewallInclude(runner)
			_ = reloadBlockedFirewall(runner)
			writeBlockedJSONError(w, http.StatusBadGateway, "Firewall reload failed while disabling the blocked-device policy; the previous include was restored")
			return
		}
		tables, tableErr := runBlockedCommand(runner, "/usr/sbin/nft", []string{"-j", "list", "tables"}, nil)
		exists := false
		if tableErr == nil {
			exists, _ = parseNftTableExistsJSON(tables, "bridge", blockedFirewallTable)
		}
		if tableErr != nil || exists {
			_ = setBlockedFirewallInclude(runner)
			_ = reloadBlockedFirewall(runner)
			writeBlockedJSONError(w, http.StatusBadGateway, "Firewall reloaded but removal of the OpenLink deny table could not be confirmed; the previous include was restored")
			return
		}
		_ = os.Remove(blockedFirewallPath)
		state.Applied = false
		state.AppliedBridge = ""
		state.AppliedMACs = []string{}
		state.AppliedPorts = []string{}
		state.UpdatedAt = time.Now().UTC()
		if err := saveBlockedDeviceStateLocked(state); err != nil {
			writeBlockedJSONError(w, http.StatusInternalServerError, "Policy was disabled but the saved state could not be updated")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "disabled", "pending_apply": false, "active": false})
		return
	}

	bridge, err := readOpenNDSGatewayBridge(runner, nil)
	if err != nil {
		writeBlockedJSONError(w, http.StatusConflict, "OpenNDS gateway interface is not a verified Linux bridge; the policy was not applied")
		return
	}
	ports, err := readOpenNDSBridgePorts(bridge, nil)
	if err != nil {
		writeBlockedJSONError(w, http.StatusConflict, "Could not enumerate the attached OpenNDS guest bridge ports; policy was not applied")
		return
	}
	snippet, err := renderBlockedDeviceNFT(ports, desiredMACs)
	if err != nil {
		writeBlockedJSONError(w, http.StatusBadRequest, "Could not generate the blocked-device policy")
		return
	}
	if len(desiredMACs) == 0 && !state.Applied {
		writeBlockedJSONError(w, http.StatusConflict, "Add at least one blocked device before enabling the deny policy")
		return
	}
	if blockedPolicyMatches(state, bridge, ports, desiredMACs) {
		currentSnippet, fileErr := os.ReadFile(blockedFirewallPath)
		if fileErr == nil && string(currentSnippet) == snippet {
			if _, verifyErr := inspectBlockedNFTTable(runner, ports, desiredMACs); verifyErr == nil {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"status": "unchanged", "active": true, "pending_apply": false,
					"bridge": bridge, "bridge_ports": ports,
					"blocked_devices": len(desiredMACs), "deauthentication_cleanup_count": 0,
				})
				return
			}
		}
	}

	oldFile, oldFileErr := os.ReadFile(blockedFirewallPath)
	if oldFileErr == nil && !strings.HasPrefix(string(oldFile), "# OpenLink managed device denylist v1.") {
		writeBlockedJSONError(w, http.StatusConflict, "The OpenLink denylist nftables path is occupied by a file it does not own")
		return
	}
	if oldFileErr != nil && !errors.Is(oldFileErr, os.ErrNotExist) {
		writeBlockedJSONError(w, http.StatusServiceUnavailable, "Could not inspect the managed nftables snippet")
		return
	}
	fileExisted := oldFileErr == nil
	if err := writeBlockedNFTAtomic(blockedFirewallPath, snippet); err != nil {
		writeBlockedJSONError(w, http.StatusInternalServerError, "Could not write the managed nftables policy")
		return
	}

	rollback := func() {
		if fileExisted {
			_ = writeBlockedNFTAtomic(blockedFirewallPath, string(oldFile))
		} else {
			_ = os.Remove(blockedFirewallPath)
		}
		_ = restoreBlockedFirewallInclude(runner, include)
		_ = reloadBlockedFirewall(runner)
	}

	if err := setBlockedFirewallInclude(runner); err != nil {
		rollback()
		writeBlockedJSONError(w, http.StatusConflict, "Could not commit the OpenLink firewall include; changes were rolled back")
		return
	}
	rendered, err := runBlockedCommand(runner, "/sbin/fw4", []string{"print"}, nil)
	if err != nil || len(rendered) == 0 || !strings.Contains(string(rendered), blockedFirewallPath) {
		rollback()
		writeBlockedJSONError(w, http.StatusBadGateway, "fw4 did not include the OpenLink device-deny snippet; configuration was rolled back")
		return
	}
	if _, err := runBlockedCommand(runner, "/usr/sbin/nft", []string{"-c", "-f", "-"}, rendered); err != nil {
		rollback()
		writeBlockedJSONError(w, http.StatusBadGateway, "nftables bridge-family syntax or kernel support check failed; policy was not activated")
		return
	}
	if err := reloadBlockedFirewall(runner); err != nil {
		rollback()
		writeBlockedJSONError(w, http.StatusBadGateway, "Firewall reload failed; OpenLink attempted to restore its previous owned include")
		return
	}
	if _, err := inspectBlockedNFTTable(runner, ports, desiredMACs); err != nil {
		rollback()
		writeBlockedJSONError(w, http.StatusBadGateway, "Active nftables deny rule could not be verified; OpenLink attempted rollback")
		return
	}

	state.Applied = true
	state.AppliedBridge = bridge
	state.AppliedMACs = append([]string(nil), desiredMACs...)
	state.AppliedPorts = append([]string(nil), ports...)
	state.UpdatedAt = time.Now().UTC()
	if err := saveBlockedDeviceStateLocked(state); err != nil {
		rollback()
		writeBlockedJSONError(w, http.StatusInternalServerError, "Firewall policy activated but its state could not be persisted; rollback was attempted")
		return
	}

	deauthenticated := 0
	for _, mac := range desiredMACs {
		output, deauthErr := runNDSCommand("/usr/bin/ndsctl", "deauth", mac)
		if deauthErr == nil {
			deauthenticated++
		} else {
			log.Printf("OpenLink device deny policy is active for %s; ndsctl deauth cleanup was not confirmed: %v: %s",
				mac, deauthErr, strings.TrimSpace(string(output)))
		}
	}
	if err := recordAdminNotification(adminNotification{
		Type: "blocked_device_policy_applied", Severity: "warning",
		Message: fmt.Sprintf("The persistent device deny policy was applied to %d MAC entries on the OpenNDS guest bridge.", len(desiredMACs)),
		Source:  "openlink_admin",
	}); err != nil {
		log.Printf("OpenLink blocked-device apply notification could not be saved: %v", err)
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "applied", "active": true, "pending_apply": false,
		"bridge": bridge, "bridge_ports": ports, "blocked_devices": len(desiredMACs),
		"deauthentication_cleanup_count": deauthenticated,
	})
}
