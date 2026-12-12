package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	adminNotificationsSchema      = 1
	maxAdminNotifications         = 200
	maxAdminNotificationBodyBytes = 1024
	maxAdminNotificationClients   = 512
)

var adminNotificationsMu sync.Mutex

type adminNotification struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Severity  string    `json:"severity"`
	Message   string    `json:"message"`
	MAC       string    `json:"mac,omitempty"`
	IP        string    `json:"ip,omitempty"`
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"created_at"`
	Read      bool      `json:"read"`
}

type adminNotificationClient struct {
	MAC   string `json:"mac"`
	IP    string `json:"ip,omitempty"`
	State string `json:"state"`
}

type adminNotificationState struct {
	Version             int                                `json:"version"`
	Items               []adminNotification                `json:"items"`
	SnapshotInitialized bool                               `json:"snapshot_initialized"`
	LastClients         map[string]adminNotificationClient `json:"last_clients,omitempty"`
}

type adminNotificationsResponse struct {
	Notifications []adminNotification `json:"notifications"`
	UnreadCount   int                 `json:"unread_count"`
	MaxEntries    int                 `json:"max_entries"`
	Source        string              `json:"source"`
}

type adminNotificationActionRequest struct {
	Action string `json:"action"`
	ID     string `json:"id,omitempty"`
}

func adminNotificationsPath() string {
	return filepath.Join(dataDir, "admin_notifications.json")
}

func emptyAdminNotificationState() adminNotificationState {
	return adminNotificationState{
		Version:     adminNotificationsSchema,
		Items:       []adminNotification{},
		LastClients: map[string]adminNotificationClient{},
	}
}

func newAdminNotificationID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate notification identifier: %w", err)
	}
	return hex.EncodeToString(value[:]), nil
}

func normalizeAdminNotification(item adminNotification) (adminNotification, error) {
	item.ID = strings.TrimSpace(item.ID)
	item.Type = strings.TrimSpace(item.Type)
	item.Severity = strings.TrimSpace(item.Severity)
	item.Message = strings.TrimSpace(item.Message)
	item.Source = strings.TrimSpace(item.Source)
	if item.ID == "" || len(item.ID) > 64 || item.Type == "" || len(item.Type) > 64 ||
		item.Message == "" || len(item.Message) > 512 || item.Source == "" || len(item.Source) > 64 ||
		item.CreatedAt.IsZero() {
		return adminNotification{}, errors.New("notification contains a missing or invalid required field")
	}
	switch item.Severity {
	case "info", "warning", "error":
	default:
		return adminNotification{}, errors.New("notification severity is invalid")
	}
	for _, value := range []string{item.ID, item.Type, item.Message, item.Source} {
		for _, r := range value {
			if r < 0x20 || r == 0x7f {
				return adminNotification{}, errors.New("notification contains control characters")
			}
		}
	}
	if item.MAC != "" {
		mac, err := net.ParseMAC(item.MAC)
		if err != nil || len(mac) != 6 {
			return adminNotification{}, errors.New("notification MAC is invalid")
		}
		item.MAC = strings.ToLower(mac.String())
	}
	if item.IP != "" {
		ip := net.ParseIP(item.IP)
		if ip == nil {
			return adminNotification{}, errors.New("notification IP address is invalid")
		}
		item.IP = ip.String()
	}
	return item, nil
}

func loadAdminNotificationStateLocked() (adminNotificationState, error) {
	data, err := os.ReadFile(adminNotificationsPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return emptyAdminNotificationState(), nil
		}
		return adminNotificationState{}, fmt.Errorf("read notifications: %w", err)
	}
	var state adminNotificationState
	if err := json.Unmarshal(data, &state); err != nil {
		return adminNotificationState{}, fmt.Errorf("decode notifications: %w", err)
	}
	if state.Version != adminNotificationsSchema {
		return adminNotificationState{}, fmt.Errorf("unsupported notification schema version %d", state.Version)
	}
	if state.Items == nil {
		state.Items = []adminNotification{}
	}
	if len(state.Items) > maxAdminNotifications {
		return adminNotificationState{}, errors.New("notification store exceeds its record limit")
	}
	seen := make(map[string]struct{}, len(state.Items))
	for i := range state.Items {
		item, err := normalizeAdminNotification(state.Items[i])
		if err != nil {
			return adminNotificationState{}, fmt.Errorf("validate notification %d: %w", i, err)
		}
		if _, exists := seen[item.ID]; exists {
			return adminNotificationState{}, errors.New("notification store contains a duplicate identifier")
		}
		seen[item.ID] = struct{}{}
		state.Items[i] = item
	}
	if state.LastClients == nil {
		state.LastClients = map[string]adminNotificationClient{}
	}
	if len(state.LastClients) > maxAdminNotificationClients {
		return adminNotificationState{}, errors.New("notification client snapshot exceeds its record limit")
	}
	for key, client := range state.LastClients {
		mac, err := net.ParseMAC(key)
		if err != nil || len(mac) != 6 || strings.ToLower(mac.String()) != key ||
			!strings.EqualFold(client.MAC, key) {
			return adminNotificationState{}, errors.New("notification snapshot contains an invalid MAC key")
		}
		if client.IP != "" {
			ip := net.ParseIP(client.IP)
			if ip == nil {
				return adminNotificationState{}, errors.New("notification snapshot contains an invalid IP")
			}
			client.IP = ip.String()
		}
		switch client.State {
		case ndsStateAuthenticated, ndsStatePreauthenticated, ndsStateAuthBlocked, ndsStateTrusted:
		default:
			return adminNotificationState{}, errors.New("notification snapshot contains an invalid OpenNDS state")
		}
		state.LastClients[key] = client
	}
	return state, nil
}

func saveAdminNotificationStateLocked(state adminNotificationState) error {
	state.Version = adminNotificationsSchema
	if state.Items == nil {
		state.Items = []adminNotification{}
	}
	if state.LastClients == nil {
		state.LastClients = map[string]adminNotificationClient{}
	}
	if len(state.Items) > maxAdminNotifications || len(state.LastClients) > maxAdminNotificationClients {
		return errors.New("notification state exceeds configured limits")
	}
	if err := writeJSONAtomic(adminNotificationsPath(), state, 0600); err != nil {
		return fmt.Errorf("persist notifications: %w", err)
	}
	return nil
}

func appendAdminNotificationLocked(state *adminNotificationState, item adminNotification) error {
	if state == nil {
		return errors.New("notification state is unavailable")
	}
	if item.ID == "" {
		id, err := newAdminNotificationID()
		if err != nil {
			return err
		}
		item.ID = id
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now().UTC()
	}
	normalized, err := normalizeAdminNotification(item)
	if err != nil {
		return err
	}
	state.Items = append(state.Items, normalized)
	if len(state.Items) > maxAdminNotifications {
		state.Items = append([]adminNotification(nil), state.Items[len(state.Items)-maxAdminNotifications:]...)
	}
	return nil
}

func recordAdminNotification(item adminNotification) error {
	adminNotificationsMu.Lock()
	defer adminNotificationsMu.Unlock()
	state, err := loadAdminNotificationStateLocked()
	if err != nil {
		return err
	}
	if err := appendAdminNotificationLocked(&state, item); err != nil {
		return err
	}
	return saveAdminNotificationStateLocked(state)
}

func buildAdminNotificationClientSnapshot(clients []adminOpenNDSClientRecord) (map[string]adminNotificationClient, error) {
	if len(clients) > maxAdminNotificationClients {
		return nil, errors.New("OpenNDS client snapshot exceeds notification limit")
	}
	result := make(map[string]adminNotificationClient, len(clients))
	for _, client := range clients {
		mac, err := net.ParseMAC(strings.TrimSpace(client.MAC))
		if err != nil || len(mac) != 6 {
			return nil, errors.New("OpenNDS snapshot contains an invalid MAC")
		}
		key := strings.ToLower(mac.String())
		if _, exists := result[key]; exists {
			return nil, errors.New("OpenNDS snapshot contains a duplicate MAC")
		}
		if client.IP != "" {
			ip := net.ParseIP(client.IP)
			if ip == nil {
				return nil, errors.New("OpenNDS snapshot contains an invalid IP")
			}
		}
		switch client.State {
		case ndsStateAuthenticated, ndsStatePreauthenticated, ndsStateAuthBlocked, ndsStateTrusted:
		default:
			return nil, errors.New("OpenNDS snapshot contains an unknown state")
		}
		result[key] = adminNotificationClient{MAC: key, IP: client.IP, State: client.State}
	}
	return result, nil
}

func buildOpenNDSNotifications(previous, current map[string]adminNotificationClient, now time.Time) []adminNotification {
	events := make([]adminNotification, 0)
	currentMACs := make([]string, 0, len(current))
	for mac := range current {
		currentMACs = append(currentMACs, mac)
	}
	sort.Strings(currentMACs)
	for _, mac := range currentMACs {
		client := current[mac]
		old, existed := previous[mac]
		switch {
		case !existed:
			events = append(events, adminNotification{
				Type: "guest_device_connected", Severity: "info",
				Message: "A device appeared in the OpenNDS guest client list (" + client.State + ").",
				MAC:     client.MAC, IP: client.IP, Source: "opennds_snapshot", CreatedAt: now,
			})
		case old.State != client.State:
			severity := "info"
			if client.State == ndsStateAuthBlocked {
				severity = "warning"
			}
			events = append(events, adminNotification{
				Type: "guest_device_state_changed", Severity: severity,
				Message: "A guest device changed OpenNDS state from " + old.State + " to " + client.State + ".",
				MAC:     client.MAC, IP: client.IP, Source: "opennds_snapshot", CreatedAt: now,
			})
		}
	}
	previousMACs := make([]string, 0, len(previous))
	for mac := range previous {
		previousMACs = append(previousMACs, mac)
	}
	sort.Strings(previousMACs)
	for _, mac := range previousMACs {
		if _, stillPresent := current[mac]; stillPresent {
			continue
		}
		old := previous[mac]
		events = append(events, adminNotification{
			Type: "guest_device_disconnected", Severity: "info",
			Message: "A device is no longer present in the OpenNDS guest client list.",
			MAC:     old.MAC, IP: old.IP, Source: "opennds_snapshot", CreatedAt: now,
		})
	}
	return events
}

func observeAdminOpenNDSClientSnapshot(clients []adminOpenNDSClientRecord, now time.Time) error {
	current, err := buildAdminNotificationClientSnapshot(clients)
	if err != nil {
		return err
	}
	adminNotificationsMu.Lock()
	defer adminNotificationsMu.Unlock()
	state, err := loadAdminNotificationStateLocked()
	if err != nil {
		return err
	}
	if !state.SnapshotInitialized {
		state.LastClients = current
		state.SnapshotInitialized = true
		return saveAdminNotificationStateLocked(state)
	}
	events := buildOpenNDSNotifications(state.LastClients, current, now.UTC())
	for _, event := range events {
		if err := appendAdminNotificationLocked(&state, event); err != nil {
			return err
		}
	}
	state.LastClients = current
	return saveAdminNotificationStateLocked(state)
}

func adminNotificationsResponseForState(state adminNotificationState) adminNotificationsResponse {
	items := append([]adminNotification(nil), state.Items...)
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})
	unread := 0
	for _, item := range items {
		if !item.Read {
			unread++
		}
	}
	return adminNotificationsResponse{
		Notifications: items,
		UnreadCount:   unread,
		MaxEntries:    maxAdminNotifications,
		Source:        "openlink_local_event_feed",
	}
}

func writeAdminNotificationError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func adminNotificationsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		adminNotificationsMu.Lock()
		state, err := loadAdminNotificationStateLocked()
		adminNotificationsMu.Unlock()
		if err != nil {
			log.Printf("OpenLink notification read failed: %v", err)
			writeAdminNotificationError(w, http.StatusServiceUnavailable, "Notification feed is unavailable")
			return
		}
		_ = json.NewEncoder(w).Encode(adminNotificationsResponseForState(state))

	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, maxAdminNotificationBodyBytes)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var request adminNotificationActionRequest
		if err := decoder.Decode(&request); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
			writeAdminNotificationError(w, http.StatusBadRequest, "A valid notification action is required")
			return
		}
		switch request.Action {
		case "ack":
			if request.ID == "" || len(request.ID) > 64 {
				writeAdminNotificationError(w, http.StatusBadRequest, "A notification ID is required")
				return
			}
		case "ack_all", "clear":
			if request.ID != "" {
				writeAdminNotificationError(w, http.StatusBadRequest, "This action does not accept a notification ID")
				return
			}
		default:
			writeAdminNotificationError(w, http.StatusBadRequest, "Unsupported notification action")
			return
		}

		adminNotificationsMu.Lock()
		state, err := loadAdminNotificationStateLocked()
		if err == nil {
			switch request.Action {
			case "ack":
				found := false
				for i := range state.Items {
					if state.Items[i].ID == request.ID {
						state.Items[i].Read = true
						found = true
						break
					}
				}
				if !found {
					err = errors.New("notification not found")
				}
			case "ack_all":
				for i := range state.Items {
					state.Items[i].Read = true
				}
			case "clear":
				state.Items = []adminNotification{}
			}
			if err == nil {
				err = saveAdminNotificationStateLocked(state)
			}
		}
		adminNotificationsMu.Unlock()
		if err != nil {
			status := http.StatusServiceUnavailable
			if err.Error() == "notification not found" {
				status = http.StatusNotFound
			}
			writeAdminNotificationError(w, status, "Could not update the notification feed")
			return
		}
		_ = json.NewEncoder(w).Encode(adminNotificationsResponseForState(state))

	default:
		w.Header().Set("Allow", "GET, POST")
		writeAdminNotificationError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}
