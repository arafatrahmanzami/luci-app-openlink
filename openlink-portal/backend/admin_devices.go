package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	maxAdminDeviceRecords        = 128
	maxAdminDeviceBodyBytes      = 4096
	maxAdminDeviceNameBytes      = 64
	maxAdminDeviceNotesBytes     = 160
	adminDeviceSeenWriteInterval = 5 * time.Minute
)

var adminDevicesMu sync.Mutex

type adminDeviceRecord struct {
	MAC                         string    `json:"mac"`
	Name                        string    `json:"name"`
	Notes                       string    `json:"notes,omitempty"`
	NextSessionUploadRateKbps   int64     `json:"next_session_upload_rate_kbps,omitempty"`
	NextSessionDownloadRateKbps int64     `json:"next_session_download_rate_kbps,omitempty"`
	LastKnownIP                 string    `json:"last_known_ip,omitempty"`
	FirstSeenAt                 time.Time `json:"first_seen_at,omitempty"`
	LastSeenAt                  time.Time `json:"last_seen_at,omitempty"`
	CreatedAt                   time.Time `json:"created_at"`
	UpdatedAt                   time.Time `json:"updated_at"`
}

type adminDeviceRegistry struct {
	Version int                 `json:"version"`
	Devices []adminDeviceRecord `json:"devices"`
}

type adminDeviceView struct {
	MAC                         string                        `json:"mac"`
	Name                        string                        `json:"name,omitempty"`
	Notes                       string                        `json:"notes,omitempty"`
	NextSessionUploadRateKbps   int64                         `json:"next_session_upload_rate_kbps,omitempty"`
	NextSessionDownloadRateKbps int64                         `json:"next_session_download_rate_kbps,omitempty"`
	IP                          string                        `json:"ip,omitempty"`
	LastKnownIP                 string                        `json:"last_known_ip,omitempty"`
	State                       string                        `json:"state,omitempty"`
	OnlineState                 string                        `json:"online_state"`
	Registered                  bool                          `json:"registered"`
	ClientInterface             string                        `json:"client_interface,omitempty"`
	ClientType                  string                        `json:"client_type,omitempty"`
	SessionStartedAt            *time.Time                    `json:"session_started_at,omitempty"`
	SessionEndsAt               *time.Time                    `json:"session_ends_at,omitempty"`
	LastActiveAt                *time.Time                    `json:"last_active_at,omitempty"`
	SessionUsageAvailable       bool                          `json:"session_usage_available"`
	LifetimeUsageAvailable      bool                          `json:"lifetime_usage_available"`
	LifetimeUploadBytes         string                        `json:"lifetime_upload_bytes,omitempty"`
	LifetimeDownloadBytes       string                        `json:"lifetime_download_bytes,omitempty"`
	LifetimeUploadLabel         string                        `json:"lifetime_upload_label,omitempty"`
	LifetimeDownloadLabel       string                        `json:"lifetime_download_label,omitempty"`
	RecordedSessions            uint64                        `json:"recorded_sessions,omitempty"`
	FirstRecordedSessionAt      *time.Time                    `json:"first_recorded_session_at,omitempty"`
	LastRecordedSessionAt       *time.Time                    `json:"last_recorded_session_at,omitempty"`
	RecentUsageSessions         []adminDeviceUsageSessionView `json:"recent_usage_sessions,omitempty"`
	SessionDownloadKB           uint64                        `json:"session_download_kb,omitempty"`
	SessionUploadKB             uint64                        `json:"session_upload_kb,omitempty"`
	SessionDownloadAverageKbps  *float64                      `json:"session_download_average_kbps,omitempty"`
	SessionUploadAverageKbps    *float64                      `json:"session_upload_average_kbps,omitempty"`
	DownloadRateLimitKbps       *uint64                       `json:"download_rate_limit_kbps,omitempty"`
	UploadRateLimitKbps         *uint64                       `json:"upload_rate_limit_kbps,omitempty"`
	DownloadQuotaKB             *uint64                       `json:"download_quota_kb,omitempty"`
	UploadQuotaKB               *uint64                       `json:"upload_quota_kb,omitempty"`
	FirstSeenAt                 time.Time                     `json:"first_seen_at,omitempty"`
	LastSeenAt                  time.Time                     `json:"last_seen_at,omitempty"`
	CreatedAt                   time.Time                     `json:"created_at,omitempty"`
	UpdatedAt                   time.Time                     `json:"updated_at,omitempty"`
}

type adminDevicesResponse struct {
	Source                string            `json:"source"`
	CapturedAt            time.Time         `json:"captured_at"`
	OnlineStatusAvailable bool              `json:"online_status_available"`
	OnlineCount           int               `json:"online_count"`
	OfflineCount          int               `json:"offline_count"`
	UnknownCount          int               `json:"unknown_count"`
	RegisteredCount       int               `json:"registered_count"`
	UsageHistoryAvailable bool              `json:"usage_history_available"`
	Devices               []adminDeviceView `json:"devices"`
}

type adminDeviceUpdateRequest struct {
	MAC                         string `json:"mac"`
	Name                        string `json:"name"`
	Notes                       string `json:"notes,omitempty"`
	NextSessionUploadRateKbps   *int64 `json:"next_session_upload_rate_kbps,omitempty"`
	NextSessionDownloadRateKbps *int64 `json:"next_session_download_rate_kbps,omitempty"`
}

type adminDeviceDeleteRequest struct {
	MAC string `json:"mac"`
}

func adminDevicesPath() string {
	return strings.TrimRight(dataDir, "/") + "/devices.json"
}

func emptyAdminDeviceRegistry() adminDeviceRegistry {
	return adminDeviceRegistry{Version: 1, Devices: []adminDeviceRecord{}}
}

func canonicalAdminDeviceMAC(value string) (string, error) {
	mac, err := net.ParseMAC(strings.TrimSpace(value))
	if err != nil || len(mac) != 6 {
		return "", errors.New("a valid six-byte MAC address is required")
	}
	if mac[0]&1 != 0 || mac[0]|mac[1]|mac[2]|mac[3]|mac[4]|mac[5] == 0 {
		return "", errors.New("MAC address must be a non-zero unicast address")
	}
	return strings.ToLower(mac.String()), nil
}

func validateAdminDeviceText(value string, maxBytes int, required bool, field string) (string, error) {
	value = strings.TrimSpace(value)
	if required && value == "" {
		return "", fmt.Errorf("%s is required", field)
	}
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

func normalizeAdminDeviceRecords(records []adminDeviceRecord) ([]adminDeviceRecord, error) {
	if len(records) > maxAdminDeviceRecords {
		return nil, fmt.Errorf("device directory supports at most %d saved devices", maxAdminDeviceRecords)
	}
	result := make([]adminDeviceRecord, 0, len(records))
	seen := make(map[string]struct{}, len(records))
	for _, record := range records {
		mac, err := canonicalAdminDeviceMAC(record.MAC)
		if err != nil {
			return nil, fmt.Errorf("device directory entry: %w", err)
		}
		record.MAC = mac
		record.Name, err = validateAdminDeviceText(record.Name, maxAdminDeviceNameBytes, true, "device name")
		if err != nil {
			return nil, err
		}
		record.Notes, err = validateAdminDeviceText(record.Notes, maxAdminDeviceNotesBytes, false, "device notes")
		if err != nil {
			return nil, err
		}
		if record.NextSessionUploadRateKbps < 0 || record.NextSessionUploadRateKbps > 2147483647 || record.NextSessionDownloadRateKbps < 0 || record.NextSessionDownloadRateKbps > 2147483647 {
			return nil, errors.New("next-session device rate caps out of range")
		}
		if record.LastKnownIP != "" {
			ip := net.ParseIP(strings.TrimSpace(record.LastKnownIP)).To4()
			if ip == nil {
				return nil, errors.New("last known device address must be valid IPv4")
			}
			record.LastKnownIP = ip.String()
		}
		if record.CreatedAt.IsZero() || record.UpdatedAt.IsZero() {
			return nil, errors.New("device directory entry is missing creation/update timestamps")
		}
		if _, exists := seen[mac]; exists {
			return nil, fmt.Errorf("duplicate device MAC address: %s", mac)
		}
		seen[mac] = struct{}{}
		result = append(result, record)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].MAC < result[j].MAC })
	return result, nil
}

func loadAdminDeviceRegistryLocked() (adminDeviceRegistry, error) {
	data, err := os.ReadFile(adminDevicesPath())
	if errors.Is(err, os.ErrNotExist) {
		return emptyAdminDeviceRegistry(), nil
	}
	if err != nil {
		return adminDeviceRegistry{}, fmt.Errorf("read device directory: %w", err)
	}
	var registry adminDeviceRegistry
	if err := json.Unmarshal(data, &registry); err != nil {
		return adminDeviceRegistry{}, fmt.Errorf("decode device directory: %w", err)
	}
	if registry.Version != 1 {
		return adminDeviceRegistry{}, fmt.Errorf("unsupported device directory schema version %d", registry.Version)
	}
	devices, err := normalizeAdminDeviceRecords(registry.Devices)
	if err != nil {
		return adminDeviceRegistry{}, fmt.Errorf("validate device directory: %w", err)
	}
	registry.Devices = devices
	return registry, nil
}

// capNDSRate never relaxes an inherited OpenNDS/voucher speed limit.
func capNDSRate(inherited, deviceCap int64) int64 {
	if deviceCap <= 0 {
		return inherited
	}
	if inherited <= 0 || deviceCap < inherited {
		return deviceCap
	}
	return inherited
}

// applyAdminDeviceSpeedCaps modifies only the arguments for a future ndsctl auth.
// It does not change or disconnect an already-Authenticated OpenNDS client.
func applyAdminDeviceSpeedCaps(mac string, limits ndsAuthLimits) (ndsAuthLimits, error) {
	canonical, err := canonicalAdminDeviceMAC(mac)
	if err != nil {
		return ndsAuthLimits{}, err
	}
	if limits.UploadRate < 0 || limits.DownloadRate < 0 || limits.UploadRate > 2147483647 || limits.DownloadRate > 2147483647 {
		return ndsAuthLimits{}, errors.New("inherited OpenNDS rate outside supported range")
	}
	adminDevicesMu.Lock()
	registry, err := loadAdminDeviceRegistryLocked()
	adminDevicesMu.Unlock()
	if err != nil {
		return ndsAuthLimits{}, fmt.Errorf("read saved device speed policy: %w", err)
	}
	for _, device := range registry.Devices {
		if device.MAC == canonical {
			limits.UploadRate = capNDSRate(limits.UploadRate, device.NextSessionUploadRateKbps)
			limits.DownloadRate = capNDSRate(limits.DownloadRate, device.NextSessionDownloadRateKbps)
			break
		}
	}
	return limits, nil
}
func saveAdminDeviceRegistryLocked(registry adminDeviceRegistry) error {
	devices, err := normalizeAdminDeviceRecords(registry.Devices)
	if err != nil {
		return err
	}
	registry.Version = 1
	registry.Devices = devices
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return fmt.Errorf("create device directory storage: %w", err)
	}
	if err := writeJSONAtomic(adminDevicesPath(), registry, 0600); err != nil {
		return fmt.Errorf("persist device directory: %w", err)
	}
	return nil
}

func refreshAdminDeviceLastSeen(records []adminDeviceRecord, clients []adminOpenNDSClientRecord, now time.Time) ([]adminDeviceRecord, bool) {
	byMAC := make(map[string]adminOpenNDSClientRecord, len(clients))
	for _, client := range clients {
		byMAC[strings.ToLower(client.MAC)] = client
	}
	updated := append([]adminDeviceRecord(nil), records...)
	changed := false
	for i := range updated {
		client, exists := byMAC[updated[i].MAC]
		if !exists {
			continue
		}
		if updated[i].LastSeenAt.IsZero() ||
			now.Sub(updated[i].LastSeenAt) >= adminDeviceSeenWriteInterval ||
			updated[i].LastKnownIP != client.IP {
			updated[i].LastSeenAt = now.UTC()
			if client.IP != "" {
				updated[i].LastKnownIP = client.IP
			}
			updated[i].UpdatedAt = now.UTC()
			changed = true
		}
	}
	return updated, changed
}

func buildAdminDevicesResponse(records []adminDeviceRecord, clients []adminOpenNDSClientRecord, onlineAvailable bool) adminDevicesResponse {
	views := make(map[string]adminDeviceView, len(records)+len(clients))
	for _, record := range records {
		onlineState := "unknown"
		if onlineAvailable {
			onlineState = "offline"
		}
		views[record.MAC] = adminDeviceView{
			MAC: record.MAC, Name: record.Name, Notes: record.Notes,
			NextSessionUploadRateKbps:   record.NextSessionUploadRateKbps,
			NextSessionDownloadRateKbps: record.NextSessionDownloadRateKbps,
			LastKnownIP:                 record.LastKnownIP, OnlineState: onlineState, Registered: true,
			FirstSeenAt: record.FirstSeenAt, LastSeenAt: record.LastSeenAt,
			CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
		}
	}
	for _, client := range clients {
		mac := strings.ToLower(client.MAC)
		view, exists := views[mac]
		view.MAC = mac
		view.IP = client.IP
		view.State = client.State
		view.ClientInterface = client.ClientInterface
		view.ClientType = client.ClientType
		view.SessionStartedAt = client.SessionStartedAt
		view.SessionEndsAt = client.SessionEndsAt
		view.LastActiveAt = client.LastActiveAt
		view.SessionUsageAvailable = client.SessionUsageAvailable
		view.SessionDownloadKB = client.SessionDownloadKB
		view.SessionUploadKB = client.SessionUploadKB
		view.SessionDownloadAverageKbps = client.SessionDownloadAverageKbps
		view.SessionUploadAverageKbps = client.SessionUploadAverageKbps
		view.DownloadRateLimitKbps = client.DownloadRateLimitKbps
		view.UploadRateLimitKbps = client.UploadRateLimitKbps
		view.DownloadQuotaKB = client.DownloadQuotaKB
		view.UploadQuotaKB = client.UploadQuotaKB
		view.OnlineState = "online"
		if !exists {
			view.Registered = false
		}
		views[mac] = view
	}
	result := adminDevicesResponse{
		Source:                "opennds",
		CapturedAt:            time.Now().UTC(),
		OnlineStatusAvailable: onlineAvailable,
		Devices:               make([]adminDeviceView, 0, len(views)),
	}
	for _, view := range views {
		switch view.OnlineState {
		case "online":
			result.OnlineCount++
		case "offline":
			result.OfflineCount++
		default:
			result.UnknownCount++
		}
		if view.Registered {
			result.RegisteredCount++
		}
		result.Devices = append(result.Devices, view)
	}
	sort.Slice(result.Devices, func(i, j int) bool {
		left, right := result.Devices[i], result.Devices[j]
		if left.OnlineState != right.OnlineState {
			order := map[string]int{"online": 0, "offline": 1, "unknown": 2}
			return order[left.OnlineState] < order[right.OnlineState]
		}
		if left.Name != right.Name {
			return strings.ToLower(left.Name) < strings.ToLower(right.Name)
		}
		return left.MAC < right.MAC
	})
	return result
}

func attachAdminDeviceUsageSummaries(response *adminDevicesResponse) {
	if response == nil {
		return
	}
	summaries, err := readAdminDeviceUsageSummaries()
	if err != nil {
		log.Printf("OpenLink device usage history read failed: %v", err)
		return
	}
	response.UsageHistoryAvailable = true
	seen := make(map[string]struct{}, len(response.Devices))
	for i := range response.Devices {
		device := &response.Devices[i]
		seen[device.MAC] = struct{}{}
		device.LifetimeUsageAvailable = true
		device.LifetimeUploadBytes = "0"
		device.LifetimeDownloadBytes = "0"
		device.LifetimeUploadLabel = "0 B"
		device.LifetimeDownloadLabel = "0 B"
		summary, exists := summaries[device.MAC]
		if !exists {
			continue
		}
		if summary.LastKnownIP != "" {
			device.LastKnownIP = summary.LastKnownIP
		}
		device.LifetimeUploadBytes = summary.LifetimeUploadBytes
		device.LifetimeDownloadBytes = summary.LifetimeDownloadBytes
		device.LifetimeUploadLabel = summary.LifetimeUploadLabel
		device.LifetimeDownloadLabel = summary.LifetimeDownloadLabel
		device.RecordedSessions = summary.RecordedSessions
		device.RecentUsageSessions = summary.RecentSessions
		if !summary.FirstRecordedSessionAt.IsZero() {
			first := summary.FirstRecordedSessionAt
			device.FirstRecordedSessionAt = &first
		}
		if !summary.LastRecordedSessionAt.IsZero() {
			last := summary.LastRecordedSessionAt
			device.LastRecordedSessionAt = &last
		}
	}
	// Preserve offline usage history for clients that never received a saved label.
	macs := make([]string, 0, len(summaries))
	for mac := range summaries {
		if _, exists := seen[mac]; !exists {
			macs = append(macs, mac)
		}
	}
	sort.Strings(macs)
	for _, mac := range macs {
		summary := summaries[mac]
		state := "unknown"
		if response.OnlineStatusAvailable {
			state = "offline"
		}
		device := adminDeviceView{
			MAC: mac, LastKnownIP: summary.LastKnownIP, OnlineState: state,
			Registered: false, LifetimeUsageAvailable: true,
			LifetimeUploadBytes:   summary.LifetimeUploadBytes,
			LifetimeDownloadBytes: summary.LifetimeDownloadBytes,
			LifetimeUploadLabel:   summary.LifetimeUploadLabel,
			LifetimeDownloadLabel: summary.LifetimeDownloadLabel,
			RecordedSessions:      summary.RecordedSessions,
			RecentUsageSessions:   summary.RecentSessions,
		}
		if !summary.FirstRecordedSessionAt.IsZero() {
			first := summary.FirstRecordedSessionAt
			device.FirstRecordedSessionAt = &first
		}
		if !summary.LastRecordedSessionAt.IsZero() {
			last := summary.LastRecordedSessionAt
			device.LastRecordedSessionAt = &last
		}
		response.Devices = append(response.Devices, device)
		if state == "offline" {
			response.OfflineCount++
		} else {
			response.UnknownCount++
		}
	}
	sort.Slice(response.Devices, func(i, j int) bool {
		left, right := response.Devices[i], response.Devices[j]
		if left.OnlineState != right.OnlineState {
			order := map[string]int{"online": 0, "offline": 1, "unknown": 2}
			return order[left.OnlineState] < order[right.OnlineState]
		}
		if left.Name != right.Name {
			return strings.ToLower(left.Name) < strings.ToLower(right.Name)
		}
		return left.MAC < right.MAC
	})
}

func decodeAdminDeviceJSON(w http.ResponseWriter, r *http.Request, target interface{}) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminDeviceBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("request must contain exactly one JSON object")
	}
	return nil
}

func adminDevicesHandler(w http.ResponseWriter, r *http.Request) {
	adminDevicesHandlerWithDeps(w, r, readAdminOpenNDSClients)
}

func adminDevicesHandlerWithDeps(w http.ResponseWriter, r *http.Request, readClients func() ([]adminOpenNDSClientRecord, error)) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	switch r.Method {
	case http.MethodGet:
		adminDevicesMu.Lock()
		registry, err := loadAdminDeviceRegistryLocked()
		adminDevicesMu.Unlock()
		if err != nil {
			log.Printf("OpenLink device directory read failed: %v", err)
			http.Error(w, `{"error":"Device directory is unavailable"}`, http.StatusServiceUnavailable)
			return
		}

		var clients []adminOpenNDSClientRecord
		onlineAvailable := false
		if readClients != nil {
			current, readErr := readClients()
			if readErr == nil {
				clients = current
				onlineAvailable = true
				adminDevicesMu.Lock()
				latest, loadErr := loadAdminDeviceRegistryLocked()
				if loadErr == nil {
					updated, changed := refreshAdminDeviceLastSeen(latest.Devices, clients, time.Now())
					if changed {
						latest.Devices = updated
						if saveErr := saveAdminDeviceRegistryLocked(latest); saveErr != nil {
							log.Printf("OpenLink device directory last-seen update failed: %v", saveErr)
						} else {
							registry = latest
						}
					} else {
						registry = latest
					}
				}
				adminDevicesMu.Unlock()
			}
		}
		response := buildAdminDevicesResponse(registry.Devices, clients, onlineAvailable)
		attachAdminDeviceUsageSummaries(&response)
		_ = json.NewEncoder(w).Encode(response)

	case http.MethodPost:
		var request adminDeviceUpdateRequest
		if err := decodeAdminDeviceJSON(w, r, &request); err != nil {
			http.Error(w, `{"error":"Invalid device directory request"}`, http.StatusBadRequest)
			return
		}
		mac, err := canonicalAdminDeviceMAC(request.MAC)
		if err != nil {
			http.Error(w, `{"error":"A valid six-byte unicast MAC address is required"}`, http.StatusBadRequest)
			return
		}
		name, err := validateAdminDeviceText(request.Name, maxAdminDeviceNameBytes, true, "device name")
		if err != nil {
			http.Error(w, `{"error":"Device name must contain 1 to 64 printable bytes"}`, http.StatusBadRequest)
			return
		}
		notes, err := validateAdminDeviceText(request.Notes, maxAdminDeviceNotesBytes, false, "device notes")
		if err != nil {
			http.Error(w, `{"error":"Device notes must not exceed 160 printable bytes"}`, http.StatusBadRequest)
			return
		}
		if (request.NextSessionUploadRateKbps != nil && (*request.NextSessionUploadRateKbps < 0 || *request.NextSessionUploadRateKbps > 2147483647)) || (request.NextSessionDownloadRateKbps != nil && (*request.NextSessionDownloadRateKbps < 0 || *request.NextSessionDownloadRateKbps > 2147483647)) {
			http.Error(w, `{"error":"Next-session rate caps out of range"}`, http.StatusBadRequest)
			return
		}

		now := time.Now().UTC()
		adminDevicesMu.Lock()
		registry, loadErr := loadAdminDeviceRegistryLocked()
		if loadErr == nil {
			index := -1
			for i := range registry.Devices {
				if registry.Devices[i].MAC == mac {
					index = i
					break
				}
			}
			if index < 0 {
				if len(registry.Devices) >= maxAdminDeviceRecords {
					loadErr = fmt.Errorf("device directory is limited to %d saved devices", maxAdminDeviceRecords)
				} else {
					up, down := int64(0), int64(0)
					if request.NextSessionUploadRateKbps != nil {
						up = *request.NextSessionUploadRateKbps
					}
					if request.NextSessionDownloadRateKbps != nil {
						down = *request.NextSessionDownloadRateKbps
					}
					registry.Devices = append(registry.Devices, adminDeviceRecord{MAC: mac, Name: name, Notes: notes, NextSessionUploadRateKbps: up, NextSessionDownloadRateKbps: down, FirstSeenAt: now, CreatedAt: now, UpdatedAt: now})
				}
			} else {
				registry.Devices[index].Name = name
				registry.Devices[index].Notes = notes
				if request.NextSessionUploadRateKbps != nil {
					registry.Devices[index].NextSessionUploadRateKbps = *request.NextSessionUploadRateKbps
				}
				if request.NextSessionDownloadRateKbps != nil {
					registry.Devices[index].NextSessionDownloadRateKbps = *request.NextSessionDownloadRateKbps
				}
				registry.Devices[index].UpdatedAt = now
			}
			if loadErr == nil {
				loadErr = saveAdminDeviceRegistryLocked(registry)
			}
		}
		adminDevicesMu.Unlock()
		if loadErr != nil {
			log.Printf("OpenLink device directory save failed: %v", loadErr)
			http.Error(w, `{"error":"Could not save device label"}`, http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "saved", "mac": mac, "registered": true,
			"access_policy_changed": false, "active_session_changed": false,
		})

	case http.MethodDelete:
		var request adminDeviceDeleteRequest
		if err := decodeAdminDeviceJSON(w, r, &request); err != nil {
			http.Error(w, `{"error":"Invalid device directory delete request"}`, http.StatusBadRequest)
			return
		}
		mac, err := canonicalAdminDeviceMAC(request.MAC)
		if err != nil {
			http.Error(w, `{"error":"A valid six-byte unicast MAC address is required"}`, http.StatusBadRequest)
			return
		}
		adminDevicesMu.Lock()
		registry, loadErr := loadAdminDeviceRegistryLocked()
		found := false
		if loadErr == nil {
			remaining := make([]adminDeviceRecord, 0, len(registry.Devices))
			for _, device := range registry.Devices {
				if device.MAC == mac {
					found = true
					continue
				}
				remaining = append(remaining, device)
			}
			if found {
				registry.Devices = remaining
				loadErr = saveAdminDeviceRegistryLocked(registry)
			}
		}
		adminDevicesMu.Unlock()
		if loadErr != nil {
			http.Error(w, `{"error":"Could not update device directory"}`, http.StatusServiceUnavailable)
			return
		}
		if !found {
			http.Error(w, `{"error":"Saved device label not found"}`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "removed", "mac": mac, "access_policy_changed": false,
		})

	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
	}
}
