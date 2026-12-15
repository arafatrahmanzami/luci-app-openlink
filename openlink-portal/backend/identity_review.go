package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	identityReviewSchema       = 1
	maxIdentityReviewRecords   = 200
	maxIdentityReviewPending   = 100
	identityReviewDedupeWindow = 15 * time.Minute
	identityReviewRetention    = 30 * 24 * time.Hour
)

var identityReviewMu sync.Mutex

type identityReviewItem struct {
	ID                   string    `json:"id"`
	Feature              string    `json:"feature"`
	Reason               string    `json:"reason"`
	Policy               string    `json:"policy"`
	BrowserSignalPresent bool      `json:"browser_signal_present"`
	MAC                  string    `json:"mac,omitempty"`
	IP                   string    `json:"ip,omitempty"`
	Status               string    `json:"status"`
	CreatedAt            time.Time `json:"created_at"`
	ReviewedAt           time.Time `json:"reviewed_at,omitempty"`
	ReviewNote           string    `json:"review_note,omitempty"`
}

type identityReviewState struct {
	Version int                  `json:"version"`
	Items   []identityReviewItem `json:"items"`
}

type identityReviewResponse struct {
	Items        []identityReviewItem `json:"items"`
	PendingCount int                  `json:"pending_count"`
	MaxRecords   int                  `json:"max_records"`
	Enabled      bool                 `json:"enabled"`
	PopupEnabled bool                 `json:"popup_enabled"`
}

var openLinkIdentityReviewEnabledReader = func() bool {
	return readOpenLinkIdentityReviewFlag("identity_review_enabled", true)
}

var openLinkIdentityReviewPopupEnabledReader = func() bool {
	return readOpenLinkIdentityReviewFlag("identity_review_popup_enabled", true)
}

func readOpenLinkIdentityReviewFlag(option string, defaultValue bool) bool {
	if option != "identity_review_enabled" && option != "identity_review_popup_enabled" {
		return defaultValue
	}
	output, err := exec.Command("uci", "-q", "get", "openlink.settings."+option).Output()
	if err != nil {
		return defaultValue
	}
	switch strings.TrimSpace(string(output)) {
	case "1":
		return true
	case "0":
		return false
	default:
		return defaultValue
	}
}

type identityReviewRequest struct {
	Action string `json:"action"`
	ID     string `json:"id"`
	Note   string `json:"note"`
}

func identityReviewPath() string {
	return filepath.Join(dataDir, "device_identity_reviews.json")
}

func emptyIdentityReviewState() identityReviewState {
	return identityReviewState{Version: identityReviewSchema, Items: []identityReviewItem{}}
}

func normalizeIdentityReviewItem(item identityReviewItem) (identityReviewItem, error) {
	item.ID = strings.TrimSpace(item.ID)
	switch item.Feature {
	case "voucher", "free_trial", "provider_pass":
	default:
		return identityReviewItem{}, errors.New("identity review feature is invalid")
	}
	switch item.Reason {
	case "conflicting_signals", "multiple_saved_matches", "missing_required_signal", "identity_unavailable":
	default:
		return identityReviewItem{}, errors.New("identity review reason is invalid")
	}
	switch item.Policy {
	case deviceIdentityBrowser, deviceIdentityMAC, deviceIdentityHybrid, deviceIdentityRiskHybrid, "unknown":
	default:
		return identityReviewItem{}, errors.New("identity review policy is invalid")
	}
	switch item.Status {
	case "pending", "reviewed", "dismissed":
	default:
		return identityReviewItem{}, errors.New("identity review status is invalid")
	}
	if item.ID == "" || len(item.ID) > 64 || item.CreatedAt.IsZero() {
		return identityReviewItem{}, errors.New("identity review item is missing an identifier or timestamp")
	}
	if item.MAC != "" {
		mac, err := canonicalOpenLinkClientMAC(item.MAC)
		if err != nil {
			return identityReviewItem{}, errors.New("identity review MAC is invalid")
		}
		item.MAC = mac
	}
	if item.IP != "" {
		ip := net.ParseIP(item.IP)
		if ip == nil {
			return identityReviewItem{}, errors.New("identity review IP is invalid")
		}
		item.IP = ip.String()
	}
	if item.Status == "pending" {
		item.ReviewedAt = time.Time{}
		item.ReviewNote = ""
	} else {
		if item.ReviewedAt.IsZero() {
			return identityReviewItem{}, errors.New("reviewed identity item is missing its review timestamp")
		}
		if len(item.ReviewNote) > 300 {
			return identityReviewItem{}, errors.New("identity review note is too long")
		}
	}
	for _, r := range item.ReviewNote {
		if r < 0x20 && r != '\n' && r != '\t' || r == 0x7f {
			return identityReviewItem{}, errors.New("identity review note contains control characters")
		}
	}
	return item, nil
}

func loadIdentityReviewStateLocked() (identityReviewState, error) {
	data, err := os.ReadFile(identityReviewPath())
	if errors.Is(err, os.ErrNotExist) {
		return emptyIdentityReviewState(), nil
	}
	if err != nil {
		return identityReviewState{}, fmt.Errorf("read identity review queue: %w", err)
	}
	var state identityReviewState
	if err := json.Unmarshal(data, &state); err != nil {
		return identityReviewState{}, fmt.Errorf("decode identity review queue: %w", err)
	}
	if state.Version != identityReviewSchema || len(state.Items) > maxIdentityReviewRecords {
		return identityReviewState{}, errors.New("identity review queue has an unsupported schema or exceeds its size limit")
	}
	if state.Items == nil {
		state.Items = []identityReviewItem{}
	}
	seen := make(map[string]struct{}, len(state.Items))
	pending := 0
	for i := range state.Items {
		item, err := normalizeIdentityReviewItem(state.Items[i])
		if err != nil {
			return identityReviewState{}, fmt.Errorf("validate identity review item %d: %w", i, err)
		}
		if _, ok := seen[item.ID]; ok {
			return identityReviewState{}, errors.New("identity review queue contains a duplicate ID")
		}
		seen[item.ID] = struct{}{}
		state.Items[i] = item
		if item.Status == "pending" {
			pending++
		}
	}
	if pending > maxIdentityReviewPending {
		return identityReviewState{}, errors.New("identity review pending queue exceeds its limit")
	}
	return state, nil
}

func saveIdentityReviewStateLocked(state identityReviewState) error {
	if len(state.Items) > maxIdentityReviewRecords {
		return errors.New("identity review queue is full")
	}
	pending := 0
	for i := range state.Items {
		item, err := normalizeIdentityReviewItem(state.Items[i])
		if err != nil {
			return err
		}
		state.Items[i] = item
		if item.Status == "pending" {
			pending++
		}
	}
	if pending > maxIdentityReviewPending {
		return errors.New("identity review pending queue is full")
	}
	state.Version = identityReviewSchema
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return fmt.Errorf("create identity review storage: %w", err)
	}
	if err := writeJSONAtomic(identityReviewPath(), state, 0600); err != nil {
		return fmt.Errorf("persist identity review queue: %w", err)
	}
	return nil
}

func identityReviewReason(err error) string {
	if err == nil {
		return "identity_unavailable"
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "different saved"),
		strings.Contains(message, "differs"),
		strings.Contains(message, "conflict"):
		return "conflicting_signals"
	case strings.Contains(message, "aliases match"),
		strings.Contains(message, "multiple existing"),
		strings.Contains(message, "multiple stored"):
		return "multiple_saved_matches"
	case strings.Contains(message, "required"),
		strings.Contains(message, "neither browser"):
		return "missing_required_signal"
	default:
		return "identity_unavailable"
	}
}

// recordIdentityReviewFailure stores only the presence of a browser signal,
// never the raw browser token, phone number, OAuth token or fingerprint data.
// MAC/IP are included only to help the authenticated operator inspect the
// current OpenNDS guest session. Repeated failures are coalesced to limit flash writes.
func recordIdentityReviewFailure(feature string, identityErr error, browserID, clientMAC, clientIP string) error {
	if identityErr == nil || !openLinkIdentityReviewEnabledReader() {
		return nil
	}
	status := deviceIdentityHTTPStatus(identityErr)
	// Only queue identity-resolver outcomes from a trusted FAS session.
	// Provider-service outages use recordIdentityReviewUnavailable separately.
	if status != http.StatusBadRequest && status != http.StatusUnauthorized && status != http.StatusConflict {
		return nil
	}
	return recordIdentityReviewEvent(feature, identityReviewReason(identityErr), browserID, clientMAC, clientIP)
}

// recordVoucherDeviceConflictReview queues only a verified-FAS voucher device
// conflict for manual inspection. Ordinary expiry, quota and authorization
// failures are deliberately excluded. The browser ID itself is never stored.
func recordVoucherDeviceConflictReview(fasSessionID string, redemptionErr error, browserID, clientMAC, clientIP string) error {
    if redemptionErr == nil || len(fasSessionID) != fasPortalSessionIDSize*2 {
        return nil
    }
    for _, ch := range fasSessionID {
        if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
            return nil
        }
    }

    message := strings.ToLower(redemptionErr.Error())
    if !strings.Contains(message, "voucher is already used by another device") &&
        !strings.Contains(message, "voucher device limit reached") {
        return nil
    }
    return recordIdentityReviewFailure("voucher", redemptionErr, browserID, clientMAC, clientIP)
}

// recordIdentityReviewUnavailable records a provider/verifier outage after the
// router has already resolved the current trusted OpenNDS FAS session. It does
// not include provider responses, phone numbers, OTPs or account identifiers.
func recordIdentityReviewUnavailable(feature, browserID, clientMAC, clientIP string) error {
	return recordIdentityReviewEvent(feature, "identity_unavailable", browserID, clientMAC, clientIP)
}

// recordIdentityReviewEvent stores only bounded presence/context metadata.
// MAC/IP help the authenticated operator inspect the current OpenNDS session;
// no raw browser token, phone, OAuth token or fingerprint data is retained.
func recordIdentityReviewEvent(feature, reason, browserID, clientMAC, clientIP string) error {
	if !openLinkIdentityReviewEnabledReader() {
		return nil
	}
	if reason != "conflicting_signals" && reason != "multiple_saved_matches" &&
		reason != "missing_required_signal" && reason != "identity_unavailable" {
		return errors.New("identity review reason is invalid")
	}
	policy, err := openLinkDeviceIdentityModeReader()
	if err != nil || policy == "" {
		policy = "unknown"
	}
	item := identityReviewItem{
		Feature:              feature,
		Reason:               reason,
		Policy:               policy,
		BrowserSignalPresent: strings.TrimSpace(browserID) != "",
		Status:               "pending",
		CreatedAt:            time.Now().UTC(),
	}
	if canonical, macErr := canonicalOpenLinkClientMAC(clientMAC); macErr == nil {
		item.MAC = canonical
	}
	if parsed := net.ParseIP(strings.TrimSpace(clientIP)); parsed != nil {
		item.IP = parsed.String()
	}

	identityReviewMu.Lock()
	defer identityReviewMu.Unlock()
	state, err := loadIdentityReviewStateLocked()
	if err != nil {
		return err
	}
	now := item.CreatedAt
	pending := 0
	for _, existing := range state.Items {
		if existing.Status == "pending" {
			pending++
			if existing.Feature == item.Feature &&
				existing.Reason == item.Reason &&
				existing.Policy == item.Policy &&
				existing.BrowserSignalPresent == item.BrowserSignalPresent &&
				existing.MAC == item.MAC && existing.IP == item.IP &&
				now.Sub(existing.CreatedAt) >= 0 && now.Sub(existing.CreatedAt) < identityReviewDedupeWindow {
				return nil
			}
		}
	}
	if pending >= maxIdentityReviewPending {
		return errors.New("identity review queue is full; no new review item was stored")
	}
	id, err := newAdminNotificationID()
	if err != nil {
		return err
	}
	item.ID = id
	state.Items = append(state.Items, item)

	retained := make([]identityReviewItem, 0, len(state.Items))
	for _, existing := range state.Items {
		if existing.Status != "pending" && now.Sub(existing.CreatedAt) > identityReviewRetention {
			continue
		}
		retained = append(retained, existing)
	}
	state.Items = retained
	if len(state.Items) > maxIdentityReviewRecords {
		return errors.New("identity review history is full; older records were preserved")
	}
	sort.Slice(state.Items, func(i, j int) bool { return state.Items[i].CreatedAt.After(state.Items[j].CreatedAt) })
	return saveIdentityReviewStateLocked(state)
}

func adminIdentityReviewHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		identityReviewMu.Lock()
		state, err := loadIdentityReviewStateLocked()
		identityReviewMu.Unlock()
		if err != nil {
			http.Error(w, `{"error":"Identity review queue is unavailable"}`, http.StatusInternalServerError)
			return
		}
		response := identityReviewResponse{
			Items:        state.Items,
			MaxRecords:   maxIdentityReviewRecords,
			Enabled:      openLinkIdentityReviewEnabledReader(),
			PopupEnabled: openLinkIdentityReviewPopupEnabledReader(),
		}
		for _, item := range state.Items {
			if item.Status == "pending" {
				response.PendingCount++
			}
		}
		_ = json.NewEncoder(w).Encode(response)
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var request identityReviewRequest
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			http.Error(w, `{"error":"Invalid identity review request"}`, http.StatusBadRequest)
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			http.Error(w, `{"error":"Identity review request must contain one JSON object"}`, http.StatusBadRequest)
			return
		}
		if request.Action != "inspect" && request.Action != "dismiss" {
			http.Error(w, `{"error":"Action must be inspect or dismiss"}`, http.StatusBadRequest)
			return
		}
		request.ID = strings.TrimSpace(request.ID)
		request.Note = strings.TrimSpace(request.Note)
		if request.ID == "" || len(request.ID) > 64 || len(request.Note) > 300 {
			http.Error(w, `{"error":"Identity review ID or note is invalid"}`, http.StatusBadRequest)
			return
		}
		if request.Action == "inspect" && len(request.Note) < 8 {
			http.Error(w, `{"error":"Add a short note describing the manual inspection"}`, http.StatusBadRequest)
			return
		}
		if request.Action == "dismiss" && len(request.Note) < 4 {
			http.Error(w, `{"error":"Add a short reason for dismissing this review"}`, http.StatusBadRequest)
			return
		}

		identityReviewMu.Lock()
		state, err := loadIdentityReviewStateLocked()
		if err == nil {
			found := false
			for i := range state.Items {
				if state.Items[i].ID != request.ID {
					continue
				}
				found = true
				if state.Items[i].Status != "pending" {
					err = errors.New("identity review item is already resolved")
					break
				}
				state.Items[i].Status = "reviewed"
				if request.Action == "dismiss" {
					state.Items[i].Status = "dismissed"
				}
				state.Items[i].ReviewedAt = time.Now().UTC()
				state.Items[i].ReviewNote = request.Note
				err = saveIdentityReviewStateLocked(state)
				break
			}
			if !found && err == nil {
				err = os.ErrNotExist
			}
		}
		identityReviewMu.Unlock()
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, `{"error":"Identity review item was not found"}`, http.StatusNotFound)
			return
		}
		if err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "already resolved") {
				status = http.StatusConflict
			}
			http.Error(w, `{"error":"Identity review action could not be saved"}`, status)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "status": request.Action + "ed"})
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
	}
}
