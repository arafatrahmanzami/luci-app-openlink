package main

import (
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
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	maxMACAllowlistDevices       = 32
	maxMACAllowlistBodyBytes     = 32 << 10
	maxMACAllowlistNameBytes     = 64
	maxMACAllowlistTimeoutMinute = 10080
	maxMACAllowlistRateKbps      = 10000000
	maxMACAllowlistQuotaKB       = 2147483647
)

var macAllowlistMu sync.Mutex

// MACAllowlistDevice is a named device entry. A zero policy value inherits the
// corresponding OpenNDS gateway default; it does not mean trustedmac/full bypass.
type MACAllowlistDevice struct {
	Name                 string `json:"name"`
	MAC                  string `json:"mac"`
	Enabled              bool   `json:"enabled"`
	SessionTimeoutMinute int    `json:"session_timeout_minutes"`
	UploadRateKbps       int    `json:"upload_rate_kbps"`
	DownloadRateKbps     int    `json:"download_rate_kbps"`
	UploadQuotaKB        int    `json:"upload_quota_kb"`
	DownloadQuotaKB      int    `json:"download_quota_kb"`
}

// macAllowlistState is private persistent state. AppliedEntries contains only
// values OpenLink itself inserted into OpenNDS, so unrelated administrator
// preemptivemac entries can be preserved during subsequent changes.
type macAllowlistState struct {
	Enabled            bool                 `json:"enabled"`
	Devices            []MACAllowlistDevice `json:"devices"`
	AppliedEntries     []string             `json:"applied_entries"`
	PendingRestart     bool                 `json:"pending_restart"`
	PendingDeauthMACs  []string             `json:"pending_deauth_macs,omitempty"`
	UpdatedAt          time.Time            `json:"updated_at,omitempty"`
}

type macAllowlistResponse struct {
	Enabled        bool                 `json:"enabled"`
	Devices        []MACAllowlistDevice `json:"devices"`
	PendingRestart bool                 `json:"pending_restart"`
	MaxDevices     int                  `json:"max_devices"`
	Source         string               `json:"source"`
}

type macAllowlistUpdateRequest struct {
	Enabled *bool                 `json:"enabled"`
	Devices *[]MACAllowlistDevice `json:"devices"`
}

func macAllowlistPath() string {
	return dataDir + "/mac_allowlist.json"
}

func emptyMACAllowlistState() macAllowlistState {
	return macAllowlistState{
		Devices:           []MACAllowlistDevice{},
		AppliedEntries:    []string{},
		PendingDeauthMACs: []string{},
	}
}

func validateAppliedMACAllowlistEntries(entries []string) ([]string, error) {
	if len(entries) > maxMACAllowlistDevices {
		return nil, errors.New("persisted MAC allowlist ownership metadata exceeds the device limit")
	}
	validated := make([]string, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		parts := strings.Split(entry, ";")
		if len(parts) != 6 {
			return nil, errors.New("persisted MAC allowlist entry has an unexpected parameter count")
		}
		readValue := func(index int, key string) (string, error) {
			prefix := key + "="
			if !strings.HasPrefix(parts[index], prefix) {
				return "", fmt.Errorf("persisted MAC allowlist entry has an invalid %s parameter", key)
			}
			return strings.TrimPrefix(parts[index], prefix), nil
		}
		macText, err := readValue(0, "mac")
		if err != nil {
			return nil, err
		}
		mac, err := net.ParseMAC(macText)
		if err != nil || len(mac) != 6 || mac[0]&1 != 0 ||
			mac[0]|mac[1]|mac[2]|mac[3]|mac[4]|mac[5] == 0 {
			return nil, errors.New("persisted MAC allowlist entry contains an invalid unicast MAC")
		}
		canonicalMAC := strings.ToLower(mac.String())
		if _, exists := seen[canonicalMAC]; exists {
			return nil, errors.New("persisted MAC allowlist entries contain a duplicate MAC")
		}
		seen[canonicalMAC] = struct{}{}

		values := make([]int, 5)
		keys := []string{"sessiontimeout", "uploadrate", "downloadrate", "uploadquota", "downloadquota"}
		limits := []int{
			maxMACAllowlistTimeoutMinute,
			maxMACAllowlistRateKbps,
			maxMACAllowlistRateKbps,
			maxMACAllowlistQuotaKB,
			maxMACAllowlistQuotaKB,
		}
		for i, key := range keys {
			valueText, valueErr := readValue(i+1, key)
			if valueErr != nil {
				return nil, valueErr
			}
			value, parseErr := strconv.Atoi(valueText)
			if parseErr != nil || value < 0 || value > limits[i] {
				return nil, fmt.Errorf("persisted MAC allowlist entry has an invalid %s value", key)
			}
			values[i] = value
		}
		canonical := fmt.Sprintf(
			"mac=%s;sessiontimeout=%d;uploadrate=%d;downloadrate=%d;uploadquota=%d;downloadquota=%d",
			canonicalMAC, values[0], values[1], values[2], values[3], values[4],
		)
		if entry != canonical {
			return nil, errors.New("persisted MAC allowlist entry is not in canonical OpenLink format")
		}
		validated = append(validated, canonical)
	}
	sort.Strings(validated)
	return validated, nil
}

func validatePendingMACAllowlistDeauth(entries []string) ([]string, error) {
	if len(entries) > maxMACAllowlistDevices*2 {
		return nil, errors.New("pending MAC allowlist deauthentication metadata exceeds the device limit")
	}
	validated := make([]string, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		mac, err := net.ParseMAC(strings.TrimSpace(entry))
		if err != nil || len(mac) != 6 || mac[0]&1 != 0 ||
			mac[0]|mac[1]|mac[2]|mac[3]|mac[4]|mac[5] == 0 {
			return nil, errors.New("pending MAC allowlist deauthentication metadata contains an invalid unicast MAC")
		}
		canonical := strings.ToLower(mac.String())
		if _, exists := seen[canonical]; exists {
			return nil, errors.New("pending MAC allowlist deauthentication metadata contains a duplicate MAC")
		}
		seen[canonical] = struct{}{}
		validated = append(validated, canonical)
	}
	sort.Strings(validated)
	return validated, nil
}

func loadMACAllowlistStateLocked() (macAllowlistState, error) {
	data, err := os.ReadFile(macAllowlistPath())
	if errors.Is(err, os.ErrNotExist) {
		return emptyMACAllowlistState(), nil
	}
	if err != nil {
		return macAllowlistState{}, fmt.Errorf("read MAC allowlist: %w", err)
	}
	var state macAllowlistState
	if err := json.Unmarshal(data, &state); err != nil {
		return macAllowlistState{}, fmt.Errorf("decode MAC allowlist: %w", err)
	}
	if state.Devices == nil {
		state.Devices = []MACAllowlistDevice{}
	}
	devices, err := normalizeAndValidateMACAllowlistDevices(state.Devices)
	if err != nil {
		return macAllowlistState{}, fmt.Errorf("validate persisted MAC allowlist devices: %w", err)
	}
	state.Devices = devices
	applied, err := validateAppliedMACAllowlistEntries(state.AppliedEntries)
	if err != nil {
		return macAllowlistState{}, fmt.Errorf("validate OpenNDS ownership metadata: %w", err)
	}
	state.AppliedEntries = applied
	pendingDeauth, err := validatePendingMACAllowlistDeauth(state.PendingDeauthMACs)
	if err != nil {
		return macAllowlistState{}, fmt.Errorf("validate pending deauthentication metadata: %w", err)
	}
	state.PendingDeauthMACs = pendingDeauth
	return state, nil
}

func saveMACAllowlistStateLocked(state macAllowlistState) error {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return fmt.Errorf("create OpenLink data directory: %w", err)
	}
	if state.Devices == nil {
		state.Devices = []MACAllowlistDevice{}
	}
	if state.AppliedEntries == nil {
		state.AppliedEntries = []string{}
	}
	if err := writeJSONAtomic(macAllowlistPath(), state, 0600); err != nil {
		return fmt.Errorf("persist MAC allowlist: %w", err)
	}
	return nil
}

func normalizeAndValidateMACAllowlistDevices(devices []MACAllowlistDevice) ([]MACAllowlistDevice, error) {
	if len(devices) > maxMACAllowlistDevices {
		return nil, fmt.Errorf("the MAC allowlist supports at most %d devices", maxMACAllowlistDevices)
	}

	result := make([]MACAllowlistDevice, 0, len(devices))
	seen := make(map[string]struct{}, len(devices))
	for _, device := range devices {
		device.Name = strings.TrimSpace(device.Name)
		if device.Name == "" || len(device.Name) > maxMACAllowlistNameBytes {
			return nil, errors.New("each allowlisted device needs a name of 1 to 64 bytes")
		}
		for _, r := range device.Name {
			if unicode.IsControl(r) {
				return nil, errors.New("device names cannot contain control characters")
			}
		}

		mac, err := net.ParseMAC(strings.TrimSpace(device.MAC))
		if err != nil || len(mac) != 6 {
			return nil, fmt.Errorf("device %q must have a valid six-byte MAC address", device.Name)
		}
		// Private/randomized unicast MACs are allowed. Multicast and all-zero
		// addresses are not valid client identities.
		if mac[0]&1 != 0 || mac[0]|mac[1]|mac[2]|mac[3]|mac[4]|mac[5] == 0 {
			return nil, fmt.Errorf("device %q must use a unicast, non-zero MAC address", device.Name)
		}
		device.MAC = strings.ToLower(mac.String())
		if _, exists := seen[device.MAC]; exists {
			return nil, fmt.Errorf("duplicate MAC address: %s", device.MAC)
		}
		seen[device.MAC] = struct{}{}

		if device.SessionTimeoutMinute < 0 || device.SessionTimeoutMinute > maxMACAllowlistTimeoutMinute {
			return nil, fmt.Errorf("session timeout for %s must be between 0 and %d minutes", device.MAC, maxMACAllowlistTimeoutMinute)
		}
		if device.UploadRateKbps < 0 || device.UploadRateKbps > maxMACAllowlistRateKbps ||
			device.DownloadRateKbps < 0 || device.DownloadRateKbps > maxMACAllowlistRateKbps {
			return nil, fmt.Errorf("upload/download rates for %s must be between 0 and %d kbit/s", device.MAC, maxMACAllowlistRateKbps)
		}
		if device.UploadQuotaKB < 0 || device.UploadQuotaKB > maxMACAllowlistQuotaKB ||
			device.DownloadQuotaKB < 0 || device.DownloadQuotaKB > maxMACAllowlistQuotaKB {
			return nil, fmt.Errorf("upload/download quotas for %s must be between 0 and %d kB", device.MAC, maxMACAllowlistQuotaKB)
		}
		result = append(result, device)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].MAC < result[j].MAC
	})
	return result, nil
}

func renderOpenNDSPreemptiveMACEntries(state macAllowlistState) []string {
	if !state.Enabled {
		return []string{}
	}
	entries := make([]string, 0, len(state.Devices))
	for _, device := range state.Devices {
		if !device.Enabled {
			continue
		}
		entries = append(entries, fmt.Sprintf(
			"mac=%s;sessiontimeout=%d;uploadrate=%d;downloadrate=%d;uploadquota=%d;downloadquota=%d",
			device.MAC,
			device.SessionTimeoutMinute,
			device.UploadRateKbps,
			device.DownloadRateKbps,
			device.UploadQuotaKB,
			device.DownloadQuotaKB,
		))
	}
	sort.Strings(entries)
	return entries
}

func publicMACAllowlistState(state macAllowlistState) macAllowlistResponse {
	devices := append([]MACAllowlistDevice(nil), state.Devices...)
	if devices == nil {
		devices = []MACAllowlistDevice{}
	}
	return macAllowlistResponse{
		Enabled:        state.Enabled,
		Devices:        devices,
		PendingRestart: state.PendingRestart,
		MaxDevices:     maxMACAllowlistDevices,
		Source:         "opennds_preemptivemac",
	}
}

func adminMACAllowlistHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	switch r.Method {
	case http.MethodGet:
		macAllowlistMu.Lock()
		state, err := loadMACAllowlistStateLocked()
		macAllowlistMu.Unlock()
		if err != nil {
			log.Printf("OpenLink MAC allowlist read failed: %v", err)
			http.Error(w, `{"error":"MAC allowlist data is unavailable"}`, http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(publicMACAllowlistState(state))

	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, maxMACAllowlistBodyBytes)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var request macAllowlistUpdateRequest
		if err := decoder.Decode(&request); err != nil || decoder.Decode(&struct{}{}) != io.EOF ||
			request.Enabled == nil || request.Devices == nil {
			http.Error(w, `{"error":"A boolean enabled field and a devices array are required"}`, http.StatusBadRequest)
			return
		}
		devices, err := normalizeAndValidateMACAllowlistDevices(*request.Devices)
		if err != nil {
			http.Error(w, `{"error":`+strconv.Quote(err.Error())+`}`, http.StatusBadRequest)
			return
		}

		macAllowlistMu.Lock()
		state, loadErr := loadMACAllowlistStateLocked()
		if loadErr == nil {
			changed := state.Enabled != *request.Enabled || !reflect.DeepEqual(state.Devices, devices)
			state.Enabled = *request.Enabled
			state.Devices = devices
			if changed {
				desiredEntries := renderOpenNDSPreemptiveMACEntries(state)
				if !reflect.DeepEqual(desiredEntries, state.AppliedEntries) {
					// Desired policy differs from the UCI list owned by OpenLink.
					state.PendingRestart = true
				} else if len(state.PendingDeauthMACs) == 0 {
					// The edit affected only labels/disabled entries, or it reverted
					// an unapplied change. Preserve any already-pending restart that
					// has deauthentication work attached to it.
					state.PendingRestart = false
				}
				state.UpdatedAt = time.Now().UTC()
				loadErr = saveMACAllowlistStateLocked(state)
				if loadErr == nil {
					log.Printf("OpenLink MAC allowlist saved: enabled=%t devices=%d pending_restart=%t", state.Enabled, len(state.Devices), state.PendingRestart)
				}
			}
		}
		macAllowlistMu.Unlock()
		if loadErr != nil {
			log.Printf("OpenLink MAC allowlist update failed: %v", loadErr)
			http.Error(w, `{"error":"Could not save the MAC allowlist"}`, http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":          "saved",
			"pending_restart": state.PendingRestart,
			"device_count":    len(state.Devices),
		})

	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

type macAllowlistUCIPlan struct {
	Section          string
	Commands         [][]string
	PreservedEntries []string
	ServiceEnabled   bool
}

func unquoteUCIValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		value = value[1 : len(value)-1]
		value = strings.ReplaceAll(value, `'\''`, "'")
	}
	return value
}

func uciSnapshotValue(snapshot, key string) (string, bool) {
	prefix := key + "="
	for _, line := range strings.Split(snapshot, "\n") {
		if strings.HasPrefix(line, prefix) {
			return unquoteUCIValue(strings.TrimPrefix(line, prefix)), true
		}
	}
	return "", false
}

func openNDSSectionFromSnapshot(snapshot string) (string, error) {
	section := ""
	for _, line := range strings.Split(snapshot, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "opennds.") || !strings.HasSuffix(line, "=opennds") {
			continue
		}
		candidate := strings.TrimSuffix(strings.TrimPrefix(line, "opennds."), "=opennds")
		if candidate == "" {
			continue
		}
		validSection := true
		for _, r := range candidate {
			if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') &&
				!(r >= '0' && r <= '9') && r != '_' {
				validSection = false
				break
			}
		}
		if !validSection {
			return "", errors.New("OpenNDS main section has an invalid UCI section identifier")
		}
		if section != "" && section != candidate {
			return "", errors.New("multiple OpenNDS main sections were found; refusing to change ambiguous configuration")
		}
		section = candidate
	}
	if section == "" {
		return "", errors.New("OpenNDS configuration section was not found")
	}
	return section, nil
}

func preemptiveMACFromUCIValue(value string) string {
	for _, parameter := range strings.Split(value, ";") {
		parameter = strings.TrimSpace(parameter)
		if !strings.HasPrefix(parameter, "mac=") {
			continue
		}
		mac, err := net.ParseMAC(strings.TrimSpace(strings.TrimPrefix(parameter, "mac=")))
		if err == nil && len(mac) == 6 {
			return strings.ToLower(mac.String())
		}
	}
	return ""
}

func planMACAllowlistUCI(snapshot string, oldEntries, desiredEntries []string) (macAllowlistUCIPlan, error) {
	section, err := openNDSSectionFromSnapshot(snapshot)
	if err != nil {
		return macAllowlistUCIPlan{}, err
	}

	preauthKey := "opennds." + section + ".allow_preemptive_authentication"
	if value, exists := uciSnapshotValue(snapshot, preauthKey); exists && value == "0" && len(desiredEntries) > 0 {
		return macAllowlistUCIPlan{}, errors.New("OpenNDS pre-emptive authentication is disabled; enable allow_preemptive_authentication before applying the allowlist")
	} else if exists && value != "0" && value != "1" {
		return macAllowlistUCIPlan{}, errors.New("OpenNDS allow_preemptive_authentication has an invalid value")
	}

	enabled := true // OpenNDS defaults this option to enabled when it is absent.
	if value, exists := uciSnapshotValue(snapshot, "opennds."+section+".enabled"); exists {
		switch value {
		case "0":
			enabled = false
		case "1":
			enabled = true
		default:
			return macAllowlistUCIPlan{}, errors.New("OpenNDS enabled option has an invalid value")
		}
	}

	autoRun := false // OpenNDS 11.2 defaults auto_run to dormant.
	if value, exists := uciSnapshotValue(snapshot, "opennds."+section+".auto_run"); exists {
		switch value {
		case "0":
			autoRun = false
		case "1":
			autoRun = true
		default:
			return macAllowlistUCIPlan{}, errors.New("OpenNDS auto_run option has an invalid value")
		}
	}

	var currentEntries []string
	for _, line := range strings.Split(snapshot, "\n") {
		prefix := "opennds." + section + ".preemptivemac="
		if strings.HasPrefix(line, prefix) {
			currentEntries = append(currentEntries, unquoteUCIValue(strings.TrimPrefix(line, prefix)))
		}
	}

	// Exclude the exact entries OpenLink previously wrote. Anything remaining
	// is administrator-owned and must never be silently replaced or removed.
	remainingCounts := make(map[string]int, len(currentEntries))
	for _, value := range currentEntries {
		remainingCounts[value]++
	}
	for _, value := range oldEntries {
		if remainingCounts[value] > 0 {
			remainingCounts[value]--
		}
	}

	manualByMAC := make(map[string]string)
	for value, count := range remainingCounts {
		if count <= 0 {
			continue
		}
		if mac := preemptiveMACFromUCIValue(value); mac != "" {
			manualByMAC[mac] = value
		}
	}
	for _, value := range desiredEntries {
		mac := preemptiveMACFromUCIValue(value)
		if _, exists := manualByMAC[mac]; exists {
			return macAllowlistUCIPlan{}, fmt.Errorf("MAC %s already has a manually managed OpenNDS preemptive entry; resolve that entry before managing it in OpenLink", mac)
		}
	}

	preservedEntries := make([]string, 0, len(currentEntries))
	for value, count := range remainingCounts {
		for i := 0; i < count; i++ {
			preservedEntries = append(preservedEntries, value)
		}
	}
	sort.Strings(preservedEntries)

	desiredSet := make(map[string]struct{}, len(desiredEntries))
	for _, value := range desiredEntries {
		desiredSet[value] = struct{}{}
	}

	commands := make([][]string, 0, len(oldEntries)+len(desiredEntries))
	for _, value := range oldEntries {
		if _, stillDesired := desiredSet[value]; stillDesired {
			continue
		}
		if remainingCounts[value] > 0 {
			// A duplicate administrator-owned value exists. Preserve it.
			continue
		}
		if countString(currentEntries, value) > 0 {
			commands = append(commands, []string{"del_list", "opennds." + section + ".preemptivemac=" + value})
		}
	}
	for _, value := range desiredEntries {
		if countString(currentEntries, value) == 0 {
			commands = append(commands, []string{"add_list", "opennds." + section + ".preemptivemac=" + value})
		}
	}
	return macAllowlistUCIPlan{Section: section, Commands: commands, PreservedEntries: preservedEntries, ServiceEnabled: enabled && autoRun}, nil
}

func countString(values []string, target string) int {
	count := 0
	for _, value := range values {
		if value == target {
			count++
		}
	}
	return count
}

func runMACAllowlistUCI(args ...string) ([]byte, error) {
	cmd := exec.Command("/sbin/uci", args...)
	return cmd.CombinedOutput()
}

func applyMACAllowlistUCI(oldEntries, desiredEntries []string) (bool, bool, error) {
	return applyMACAllowlistUCIWithRollback(oldEntries, desiredEntries, true)
}

func applyMACAllowlistUCIWithRollback(oldEntries, desiredEntries []string, rollbackOnVerifyFailure bool) (bool, bool, error) {
	changes, err := runMACAllowlistUCI("-q", "changes", "opennds")
	if err != nil {
		return false, false, fmt.Errorf("inspect pending OpenNDS UCI changes: %w: %s", err, strings.TrimSpace(string(changes)))
	}
	if strings.TrimSpace(string(changes)) != "" {
		return false, false, errors.New("OpenNDS has unrelated uncommitted UCI changes; commit or revert those changes before applying the allowlist")
	}

	snapshot, err := runMACAllowlistUCI("-q", "show", "opennds")
	if err != nil {
		return false, false, fmt.Errorf("read OpenNDS UCI configuration: %w: %s", err, strings.TrimSpace(string(snapshot)))
	}
	plan, err := planMACAllowlistUCI(string(snapshot), oldEntries, desiredEntries)
	if err != nil {
		return false, false, err
	}
	if len(plan.Commands) == 0 {
		return plan.ServiceEnabled, false, nil
	}

	for _, args := range plan.Commands {
		output, commandErr := runMACAllowlistUCI(args...)
		if commandErr != nil {
			_, _ = runMACAllowlistUCI("-q", "revert", "opennds")
			return false, false, fmt.Errorf("update OpenNDS preemptive MAC list: %w: %s", commandErr, strings.TrimSpace(string(output)))
		}
	}
	output, err := runMACAllowlistUCI("-q", "commit", "opennds")
	if err != nil {
		_, _ = runMACAllowlistUCI("-q", "revert", "opennds")
		return false, false, fmt.Errorf("commit OpenNDS allowlist configuration: %w: %s", err, strings.TrimSpace(string(output)))
	}

	verified, err := runMACAllowlistUCI("-q", "show", "opennds")
	if err != nil {
		verifyErr := fmt.Errorf("verify committed OpenNDS allowlist configuration: %w", err)
		if rollbackOnVerifyFailure {
			if _, _, rollbackErr := applyMACAllowlistUCIWithRollback(desiredEntries, oldEntries, false); rollbackErr != nil {
				return false, false, fmt.Errorf("%v; restoring the previous OpenNDS allowlist also failed: %w", verifyErr, rollbackErr)
			}
		}
		return false, false, verifyErr
	}
	verifiedEntries := make(map[string]int)
	key := "opennds." + plan.Section + ".preemptivemac="
	for _, line := range strings.Split(string(verified), "\n") {
		if strings.HasPrefix(line, key) {
			verifiedEntries[unquoteUCIValue(strings.TrimPrefix(line, key))]++
		}
	}
	entriesToVerify := append(append([]string(nil), desiredEntries...), plan.PreservedEntries...)
	for _, value := range entriesToVerify {
		if verifiedEntries[value] > 0 {
			continue
		}
		verifyErr := fmt.Errorf("OpenNDS did not retain the expected preemptive entry for %s", preemptiveMACFromUCIValue(value))
		if rollbackOnVerifyFailure {
			if _, _, rollbackErr := applyMACAllowlistUCIWithRollback(desiredEntries, oldEntries, false); rollbackErr != nil {
				return false, false, fmt.Errorf("%v; restoring the previous OpenNDS allowlist also failed: %w", verifyErr, rollbackErr)
			}
		}
		return false, false, verifyErr
	}
	return plan.ServiceEnabled, true, nil
}

func macAllowlistChangedMACs(oldEntries, newEntries []string) []string {
	oldByMAC := make(map[string]string, len(oldEntries))
	newByMAC := make(map[string]string, len(newEntries))
	for _, entry := range oldEntries {
		if mac := preemptiveMACFromUCIValue(entry); mac != "" {
			oldByMAC[mac] = entry
		}
	}
	for _, entry := range newEntries {
		if mac := preemptiveMACFromUCIValue(entry); mac != "" {
			newByMAC[mac] = entry
		}
	}

	changed := make(map[string]struct{})
	for mac, oldValue := range oldByMAC {
		if newValue, exists := newByMAC[mac]; !exists || newValue != oldValue {
			changed[mac] = struct{}{}
		}
	}
	for mac, newValue := range newByMAC {
		if oldValue, exists := oldByMAC[mac]; !exists || oldValue != newValue {
			changed[mac] = struct{}{}
		}
	}

	result := make([]string, 0, len(changed))
	for mac := range changed {
		result = append(result, mac)
	}
	sort.Strings(result)
	return result
}

func restartOpenNDSService() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/etc/init.d/opennds", "restart")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("restart OpenNDS: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func adminMACAllowlistApplyHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, `{"error":"POST required"}`, http.StatusMethodNotAllowed)
		return
	}

	macAllowlistMu.Lock()
	defer macAllowlistMu.Unlock()

	state, err := loadMACAllowlistStateLocked()
	if err != nil {
		http.Error(w, `{"error":"MAC allowlist data is unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	desiredEntries := renderOpenNDSPreemptiveMACEntries(state)
	oldEntries := append([]string(nil), state.AppliedEntries...)

	serviceEnabled, configChanged, err := applyMACAllowlistUCI(oldEntries, desiredEntries)
	if err != nil {
		log.Printf("OpenLink MAC allowlist OpenNDS configuration update failed: %v", err)
		http.Error(w, `{"error":`+strconv.Quote(err.Error())+`}`, http.StatusConflict)
		return
	}

	if configChanged {
		state.AppliedEntries = append([]string(nil), desiredEntries...)
		state.PendingRestart = true
		state.PendingDeauthMACs = macAllowlistChangedMACs(oldEntries, desiredEntries)
		if err := saveMACAllowlistStateLocked(state); err != nil {
			// Roll back the UCI list if OpenLink cannot durably remember which
			// values it owns. Never leave an untracked managed entry behind.
			if _, _, rollbackErr := applyMACAllowlistUCI(desiredEntries, oldEntries); rollbackErr != nil {
				log.Printf("CRITICAL: MAC allowlist state save failed (%v) and OpenNDS UCI rollback failed (%v)", err, rollbackErr)
			}
			http.Error(w, `{"error":"Could not persist applied allowlist state"}`, http.StatusInternalServerError)
			return
		}
	} else if !state.PendingRestart {
		// Nothing changed in UCI and no previous restart is awaiting retry.
		// Persist reconciled ownership metadata, then return without a daemon
		// restart or a flash write when the state is already identical.
		if !reflect.DeepEqual(state.AppliedEntries, desiredEntries) {
			state.AppliedEntries = append([]string(nil), desiredEntries...)
			if err := saveMACAllowlistStateLocked(state); err != nil {
				http.Error(w, `{"error":"Could not persist the no-change allowlist status"}`, http.StatusInternalServerError)
				return
			}
		}
		log.Printf("OpenLink MAC allowlist Apply found no OpenNDS configuration changes; restart skipped")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":          "already_applied",
			"pending_restart": false,
			"message":         "No OpenNDS allowlist changes were needed; the hotspot was not restarted.",
		})
		return
	}

	if !serviceEnabled {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":          "saved_service_disabled",
			"pending_restart": true,
			"message":         "OpenNDS is disabled or configured to remain dormant. The allowlist is saved and will take effect when OpenNDS is enabled and started; Apply can be retried later.",
		})
		return
	}

	if err := restartOpenNDSService(); err != nil {
		log.Printf("OpenLink MAC allowlist committed but OpenNDS restart failed; retry remains pending: %v", err)
		http.Error(w, `{"error":"The allowlist is saved in OpenNDS configuration, but the service restart was not confirmed. Retry Apply; do not assume the new list is active."}`, http.StatusBadGateway)
		return
	}

	deauthenticated := 0
	for _, mac := range state.PendingDeauthMACs {
		output, deauthErr := exec.Command("/usr/bin/ndsctl", "deauth", mac).CombinedOutput()
		if deauthErr != nil {
			// The device may not currently be connected. The next connection
			// will use the new preemptive policy; do not fail the whole apply.
			log.Printf("OpenLink allowlist policy changed for %s; active-session deauth was not confirmed: %v: %s",
				mac, deauthErr, strings.TrimSpace(string(output)))
			continue
		}
		deauthenticated++
	}

	state.PendingRestart = false
	state.PendingDeauthMACs = []string{}
	if err := saveMACAllowlistStateLocked(state); err != nil {
		log.Printf("OpenLink MAC allowlist is active but its apply-status update failed: %v", err)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":                  "applied_status_unconfirmed",
			"pending_restart":         true,
			"deauthentication_count": deauthenticated,
		})
		return
	}

	log.Printf("OpenLink MAC allowlist applied: enabled=%t devices=%d deauthenticated=%d", state.Enabled, len(state.Devices), deauthenticated)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":                  "applied",
		"pending_restart":         false,
		"deauthentication_count": deauthenticated,
	})
}
