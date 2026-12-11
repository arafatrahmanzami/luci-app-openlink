package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type adminOpenNDSClientRecord struct {
	MAC   string `json:"mac"`
	IP    string `json:"ip"`
	Token string `json:"token"`
	State string `json:"state"`

	ClientInterface           string `json:"clientif,omitempty"`
	ClientType                string `json:"client_type,omitempty"`
	SessionStartRaw           string `json:"session_start,omitempty"`
	SessionEndRaw             string `json:"session_end,omitempty"`
	LastActiveRaw             string `json:"last_active,omitempty"`
	SessionDownloadRawKB      string `json:"download_this_session,omitempty"`
	SessionUploadRawKB        string `json:"upload_this_session,omitempty"`
	SessionDownloadAverageRaw string `json:"download_session_avg,omitempty"`
	SessionUploadAverageRaw   string `json:"upload_session_avg,omitempty"`
	DownloadRateLimitRawKbps  string `json:"download_rate_limit_threshold,omitempty"`
	UploadRateLimitRawKbps    string `json:"upload_rate_limit_threshold,omitempty"`
	DownloadQuotaRawKB       string `json:"download_quota,omitempty"`
	UploadQuotaRawKB         string `json:"upload_quota,omitempty"`

	SessionStartedAt           *time.Time `json:"-"`
	SessionEndsAt              *time.Time `json:"-"`
	LastActiveAt               *time.Time `json:"-"`
	SessionUsageAvailable      bool       `json:"-"`
	SessionDownloadKB          uint64     `json:"-"`
	SessionUploadKB            uint64     `json:"-"`
	SessionDownloadAverageKbps *float64   `json:"-"`
	SessionUploadAverageKbps   *float64   `json:"-"`
	DownloadRateLimitKbps      *uint64    `json:"-"`
	UploadRateLimitKbps        *uint64    `json:"-"`
	DownloadQuotaKB            *uint64    `json:"-"`
	UploadQuotaKB              *uint64    `json:"-"`
}



type adminOpenNDSClientList struct {
	ClientListLength string                     `json:"client_list_length"`
	Clients          map[string]json.RawMessage `json:"clients"`
}

const maxAdminOpenNDSClientJSON = 1 << 20

func parseOpenNDSOptionalUint(value, field string) (*uint64, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "null" {
		return nil, nil
	}
	parsed, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("OpenNDS %s is not a valid non-negative integer", field)
	}
	return &parsed, nil
}

func parseOpenNDSOptionalFloat(value, field string) (*float64, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "null" {
		return nil, nil
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < 0 {
		return nil, fmt.Errorf("OpenNDS %s is not a valid non-negative rate", field)
	}
	return &parsed, nil
}

func parseOpenNDSOptionalTime(value, field string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "null" || value == "0" {
		return nil, nil
	}
	seconds, err := strconv.ParseInt(value, 10, 64)
	if err != nil || seconds < 0 {
		return nil, fmt.Errorf("OpenNDS %s is not a valid Unix timestamp", field)
	}
	result := time.Unix(seconds, 0).UTC()
	return &result, nil
}

func parseOpenNDSClientTelemetry(client *adminOpenNDSClientRecord) error {
	var err error
	client.SessionStartedAt, err = parseOpenNDSOptionalTime(client.SessionStartRaw, "session_start")
	if err != nil {
		return err
	}
	client.SessionEndsAt, err = parseOpenNDSOptionalTime(client.SessionEndRaw, "session_end")
	if err != nil {
		return err
	}
	client.LastActiveAt, err = parseOpenNDSOptionalTime(client.LastActiveRaw, "last_active")
	if err != nil {
		return err
	}

	if client.SessionDownloadRawKB != "" && client.SessionUploadRawKB != "" {
		download, parseErr := strconv.ParseUint(strings.TrimSpace(client.SessionDownloadRawKB), 10, 64)
		if parseErr != nil {
			return errors.New("OpenNDS download_this_session is not a valid kB counter")
		}
		upload, parseErr := strconv.ParseUint(strings.TrimSpace(client.SessionUploadRawKB), 10, 64)
		if parseErr != nil {
			return errors.New("OpenNDS upload_this_session is not a valid kB counter")
		}
		client.SessionDownloadKB = download
		client.SessionUploadKB = upload
		client.SessionUsageAvailable = client.State == ndsStateAuthenticated
	}
	client.SessionDownloadAverageKbps, err = parseOpenNDSOptionalFloat(client.SessionDownloadAverageRaw, "download_session_avg")
	if err != nil {
		return err
	}
	client.SessionUploadAverageKbps, err = parseOpenNDSOptionalFloat(client.SessionUploadAverageRaw, "upload_session_avg")
	if err != nil {
		return err
	}
	client.DownloadRateLimitKbps, err = parseOpenNDSOptionalUint(client.DownloadRateLimitRawKbps, "download_rate_limit_threshold")
	if err != nil {
		return err
	}
	client.UploadRateLimitKbps, err = parseOpenNDSOptionalUint(client.UploadRateLimitRawKbps, "upload_rate_limit_threshold")
	if err != nil {
		return err
	}
	client.DownloadQuotaKB, err = parseOpenNDSOptionalUint(client.DownloadQuotaRawKB, "download_quota")
	if err != nil {
		return err
	}
	client.UploadQuotaKB, err = parseOpenNDSOptionalUint(client.UploadQuotaRawKB, "upload_quota")
	if err != nil {
		return err
	}
	if len(client.ClientInterface) > 32 || len(client.ClientType) > 64 ||
		strings.ContainsAny(client.ClientInterface+client.ClientType, "\r\n\x00") {
		return errors.New("OpenNDS client interface/type metadata is invalid")
	}
	return nil
}

// parseAdminOpenNDSClients validates a single complete, bounded ndsctl snapshot.
// Tokens remain inside the backend solely to join OpenNDS clients to voucher
// bindings; they are never included in the administrator-facing JSON response.
func parseAdminOpenNDSClients(data []byte) ([]adminOpenNDSClientRecord, error) {
	if len(data) == 0 || len(data) > maxAdminOpenNDSClientJSON {
		return nil, errors.New("OpenNDS client-list JSON has an invalid size")
	}
	var listing adminOpenNDSClientList
	if err := json.Unmarshal(data, &listing); err != nil {
		return nil, fmt.Errorf("decode OpenNDS client list: %w", err)
	}
	if listing.Clients == nil {
		return nil, errors.New("OpenNDS client-list JSON has no clients object")
	}
	if listing.ClientListLength != "" {
		count, err := strconv.Atoi(listing.ClientListLength)
		if err != nil || count < 0 || count != len(listing.Clients) {
			return nil, errors.New("OpenNDS client-list length does not match its records")
		}
	}

	clients := make([]adminOpenNDSClientRecord, 0, len(listing.Clients))
	for macKey, raw := range listing.Clients {
		mac, err := net.ParseMAC(strings.TrimSpace(macKey))
		if err != nil || len(mac) != 6 {
			return nil, errors.New("OpenNDS client list contains an invalid MAC key")
		}
		var client adminOpenNDSClientRecord
		if err := json.Unmarshal(raw, &client); err != nil {
			return nil, fmt.Errorf("decode OpenNDS client record: %w", err)
		}
		clientMAC, err := net.ParseMAC(strings.TrimSpace(client.MAC))
		if err != nil || len(clientMAC) != 6 ||
			!strings.EqualFold(clientMAC.String(), mac.String()) {
			return nil, errors.New("OpenNDS client-list MAC key does not match client record")
		}
		switch client.State {
		case ndsStateAuthenticated, ndsStatePreauthenticated, ndsStateAuthBlocked, ndsStateTrusted:
		default:
			return nil, fmt.Errorf("OpenNDS client list contains an unknown state %q", client.State)
		}
		if ipText := strings.TrimSpace(client.IP); ipText != "" {
			ip := net.ParseIP(ipText)
			if ip == nil || ip.To4() == nil {
				return nil, errors.New("OpenNDS client list contains an invalid IPv4 address")
			}
			client.IP = ip.To4().String()
		} else {
			client.IP = ""
		}
		client.Token = strings.TrimSpace(client.Token)
		if client.Token == "none" {
			client.Token = ""
		}
		if client.Token != "" {
			if _, err := validateNDSClientToken(client.Token); err != nil {
				return nil, errors.New("OpenNDS client list contains an invalid session token")
			}
		}
		if err := parseOpenNDSClientTelemetry(&client); err != nil {
			return nil, fmt.Errorf("validate OpenNDS client telemetry: %w", err)
		}
		client.MAC = strings.ToLower(mac.String())
		clients = append(clients, client)
	}
	sort.Slice(clients, func(i, j int) bool {
		if clients[i].IP == clients[j].IP {
			return clients[i].MAC < clients[j].MAC
		}
		return clients[i].IP < clients[j].IP
	})
	return clients, nil
}

func readAdminOpenNDSClients() ([]adminOpenNDSClientRecord, error) {
	output, err := runNDSCommand("/usr/bin/ndsctl", "json")
	if err != nil {
		return nil, fmt.Errorf("query OpenNDS live clients: %w", err)
	}
	return parseAdminOpenNDSClients(output)
}

type adminSessionView struct {
	MAC                         string     `json:"mac"`
	IP                          string     `json:"ip,omitempty"`
	State                       string     `json:"state"`
	Authorized                  bool       `json:"authorized"`
	VoucherLinked               bool       `json:"voucher_linked"`
	Allowlisted                 bool       `json:"allowlisted"`
	VoucherID                   int        `json:"voucher_id,omitempty"`
	VoucherName                 string     `json:"voucher_name,omitempty"`
	DeviceName                  string     `json:"device_name,omitempty"`
	ClientInterface             string     `json:"client_interface,omitempty"`
	ClientType                  string     `json:"client_type,omitempty"`
	SessionStartedAt            *time.Time `json:"session_started_at,omitempty"`
	OpenNDSSessionEndsAt        *time.Time `json:"opennds_session_ends_at,omitempty"`
	LastActiveAt                *time.Time `json:"last_active_at,omitempty"`
	SessionUsageAvailable       bool       `json:"session_usage_available"`
	SessionDownloadKB           uint64     `json:"session_download_kb,omitempty"`
	SessionUploadKB             uint64     `json:"session_upload_kb,omitempty"`
	SessionDownloadAverageKbps  *float64   `json:"session_download_average_kbps,omitempty"`
	SessionUploadAverageKbps    *float64   `json:"session_upload_average_kbps,omitempty"`
	DownloadRateLimitKbps       *uint64    `json:"download_rate_limit_kbps,omitempty"`
	UploadRateLimitKbps         *uint64    `json:"upload_rate_limit_kbps,omitempty"`
	DownloadQuotaKB             *uint64    `json:"download_quota_kb,omitempty"`
	UploadQuotaKB               *uint64    `json:"upload_quota_kb,omitempty"`
	ExpiresAt                   *time.Time `json:"expires_at,omitempty"`
	RemainingSeconds            int64      `json:"remaining_seconds,omitempty"`
}



// buildAdminSessionViews joins by the exact OpenNDS token plus the recorded
// device identity. It never exposes the token or the voucher's redeemable code.
func buildAdminSessionViews(clients []adminOpenNDSClientRecord, vouchers []Voucher, now time.Time) []adminSessionView {
	result := make([]adminSessionView, 0, len(clients))
	for _, client := range clients {
		view := adminSessionView{
			MAC:                        client.MAC,
			IP:                         client.IP,
			State:                      client.State,
			Authorized:                 client.State == ndsStateAuthenticated,
			ClientInterface:            client.ClientInterface,
			ClientType:                 client.ClientType,
			SessionStartedAt:           client.SessionStartedAt,
			OpenNDSSessionEndsAt:       client.SessionEndsAt,
			LastActiveAt:               client.LastActiveAt,
			SessionUsageAvailable:      client.SessionUsageAvailable,
			SessionDownloadKB:          client.SessionDownloadKB,
			SessionUploadKB:            client.SessionUploadKB,
			SessionDownloadAverageKbps: client.SessionDownloadAverageKbps,
			SessionUploadAverageKbps:   client.SessionUploadAverageKbps,
			DownloadRateLimitKbps:      client.DownloadRateLimitKbps,
			UploadRateLimitKbps:        client.UploadRateLimitKbps,
			DownloadQuotaKB:            client.DownloadQuotaKB,
			UploadQuotaKB:              client.UploadQuotaKB,
			ExpiresAt:                  client.SessionEndsAt,
		}
		if client.Token != "" && client.State == ndsStateAuthenticated {
			matches := 0
			var matched Voucher
			for _, voucher := range vouchers {
				for _, binding := range voucher.DeviceBindings {
					if binding.SessionToken != client.Token ||
						!strings.EqualFold(binding.MAC, client.MAC) ||
						binding.IP != client.IP {
						continue
					}
					matches++
					matched = voucher
				}
			}
			if matches == 1 {
				view.VoucherLinked = true
				view.VoucherID = matched.ID
				view.VoucherName = matched.Name
				if view.SessionStartedAt == nil && !matched.StartTime.IsZero() {
					started := matched.StartTime
					view.SessionStartedAt = &started
				}
				if view.ExpiresAt == nil && !matched.StartTime.IsZero() && matched.Duration > 0 {
					expires := matched.StartTime.Add(time.Duration(matched.Duration) * time.Minute)
					view.ExpiresAt = &expires
				}
			}
		}
		if view.ExpiresAt != nil {
			if remaining := view.ExpiresAt.Sub(now); remaining > 0 {
				view.RemainingSeconds = int64(remaining.Seconds())
			}
		}
		result = append(result, view)
	}
	return result
}

// annotateAdminSessionAllowlistState labels sessions using the last
// successfully applied OpenLink-owned preemptivemac entries, not unsaved intent.
func annotateAdminSessionAllowlistState(views []adminSessionView, state macAllowlistState) {
	// A config update is not an active runtime policy until OpenNDS has
	// restarted successfully and the pending state has been cleared.
	if state.PendingRestart {
		return
	}
	applied := make(map[string]struct{}, len(state.AppliedEntries))
	for _, entry := range state.AppliedEntries {
		if mac := preemptiveMACFromUCIValue(entry); mac != "" {
			applied[mac] = struct{}{}
		}
	}
	for i := range views {
		_, views[i].Allowlisted = applied[strings.ToLower(views[i].MAC)]
	}
}

func annotateAdminSessionDeviceNames(views []adminSessionView, registry adminDeviceRegistry) {
	labels := make(map[string]string, len(registry.Devices))
	for _, device := range registry.Devices {
		labels[strings.ToLower(device.MAC)] = device.Name
	}
	for i := range views {
		views[i].DeviceName = labels[strings.ToLower(views[i].MAC)]
	}
}

func adminSessionsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "{\"error\":\"GET required\"}", http.StatusMethodNotAllowed)
		return
	}
	clients, err := readAdminOpenNDSClients()
	if err != nil {
		log.Printf("OpenLink admin live-session snapshot unavailable: %v", err)
		http.Error(w, "{\"error\":\"OpenNDS live-session data is unavailable\"}", http.StatusServiceUnavailable)
		return
	}
	vouchers, err := getVouchers()
	if err != nil {
		http.Error(w, "{\"error\":\"Voucher records are unavailable\"}", http.StatusServiceUnavailable)
		return
	}
	capturedAt := time.Now().UTC()
	views := buildAdminSessionViews(clients, vouchers, capturedAt)
	macAllowlistMu.Lock()
	allowlistState, allowlistErr := loadMACAllowlistStateLocked()
	macAllowlistMu.Unlock()
	allowlistAvailable := allowlistErr == nil
	if allowlistAvailable {
		annotateAdminSessionAllowlistState(views, allowlistState)
	} else {
		log.Printf("OpenLink MAC allowlist state unavailable for live-session labels: %v", allowlistErr)
	}
	adminDevicesMu.Lock()
	deviceRegistry, deviceRegistryErr := loadAdminDeviceRegistryLocked()
	adminDevicesMu.Unlock()
	if deviceRegistryErr == nil {
		annotateAdminSessionDeviceNames(views, deviceRegistry)
	} else {
		log.Printf("OpenLink device directory unavailable for live-session labels: %v", deviceRegistryErr)
	}
	authenticated, preauthenticated := 0, 0
	for _, client := range views {
		switch client.State {
		case ndsStateAuthenticated:
			authenticated++
		case ndsStatePreauthenticated:
			preauthenticated++
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"source":                    "opennds",
		"captured_at":               capturedAt,
		"clients":                   views,
		"authenticated_count":       authenticated,
		"preauthenticated_count":    preauthenticated,
		"allowlist_state_available": allowlistAvailable,
	})
}

func adminSessionsDeauthenticateHandler(w http.ResponseWriter, r *http.Request) {
	adminSessionsDeauthenticateHandlerWithDeps(w, r, readAdminOpenNDSClients, func(mac string) error {
		_, err := runNDSCommand("/usr/bin/ndsctl", "deauth", mac)
		return err
	})
}

func adminSessionsDeauthenticateHandlerWithDeps(
	w http.ResponseWriter,
	r *http.Request,
	readClients func() ([]adminOpenNDSClientRecord, error),
	deauthenticate func(string) error,
) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "{\"error\":\"POST required\"}", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var payload struct {
		MAC string `json:"mac"`
	}
	if err := decoder.Decode(&payload); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "{\"error\":\"A valid client MAC is required\"}", http.StatusBadRequest)
		return
	}
	mac, err := net.ParseMAC(strings.TrimSpace(payload.MAC))
	if err != nil || len(mac) != 6 {
		http.Error(w, "{\"error\":\"A valid client MAC is required\"}", http.StatusBadRequest)
		return
	}
	targetMAC := strings.ToLower(mac.String())
	if readClients == nil || deauthenticate == nil {
		http.Error(w, "{\"error\":\"OpenNDS session controls are unavailable\"}", http.StatusServiceUnavailable)
		return
	}
	clients, err := readClients()
	if err != nil {
		http.Error(w, "{\"error\":\"OpenNDS live-session data is unavailable\"}", http.StatusServiceUnavailable)
		return
	}
	foundAuthenticated := false
	for _, client := range clients {
		if client.MAC == targetMAC && client.State == ndsStateAuthenticated {
			foundAuthenticated = true
			break
		}
	}
	if !foundAuthenticated {
		http.Error(w, "{\"error\":\"No authenticated OpenNDS session exists for this device\"}", http.StatusConflict)
		return
	}
	if err := deauthenticate(targetMAC); err != nil {
		log.Printf("OpenLink admin deauthentication failed for %s: %v", targetMAC, err)
		http.Error(w, "{\"error\":\"OpenNDS could not disconnect this session\"}", http.StatusBadGateway)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status": "deauthentication_requested",
		"mac":    targetMAC,
	})
}
