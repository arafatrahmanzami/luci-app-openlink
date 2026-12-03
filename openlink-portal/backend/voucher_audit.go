package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

var voucherAuditPath = "data/voucher_history.jsonl"

func init() {
	if _, err := os.Stat("/data"); err == nil {
		voucherAuditPath = "/data/voucher_history.jsonl"
	}
}

// voucherAuditSnapshot deliberately excludes voucher codes, browser hashes,
// IP/MAC addresses, session tokens and administrator credentials. It records
// the business-relevant values needed to understand a voucher transaction.
type voucherAuditSnapshot struct {
	Name            string  `json:"name,omitempty"`
	PriceBDT        float64 `json:"price_bdt"`
	DurationMinutes int     `json:"duration_minutes"`
	DataLimitMB     int     `json:"data_limit_mb"`
	UploadKbit      int     `json:"upload_kbit_s"`
	DownloadKbit    int     `json:"download_kbit_s"`
	Reusable        bool    `json:"reusable"`
	Used            bool    `json:"used"`
	DataUsedBytes   uint64  `json:"data_used_bytes"`
	DeviceCount     int     `json:"device_count"`
}

// voucherAuditEvent is one append-only line. before/after snapshots make
// edits and deletions understandable without preserving redeemable codes.
type voucherAuditEvent struct {
	Timestamp time.Time             `json:"timestamp"`
	Action    string                `json:"action"`
	VoucherID int                   `json:"voucher_id"`
	Before    *voucherAuditSnapshot `json:"before,omitempty"`
	After     *voucherAuditSnapshot `json:"after,omitempty"`
}

func validateVoucherBDTPrice(price float64) error {
	if price < 0 || math.IsNaN(price) || math.IsInf(price, 0) {
		return errors.New("price must be a finite non-negative number")
	}
	scaled := price * 100
	if math.IsInf(scaled, 0) || math.Abs(scaled-math.Round(scaled)) > 1e-7 {
		return errors.New("price must have no more than two decimal places")
	}
	return nil
}

func makeVoucherAuditSnapshot(v Voucher) *voucherAuditSnapshot {
	return &voucherAuditSnapshot{
		Name:            v.Name,
		PriceBDT:        v.Price,
		DurationMinutes: v.Duration,
		DataLimitMB:     v.DataLimit,
		UploadKbit:      v.UploadLimit,
		DownloadKbit:    v.DownloadLimit,
		Reusable:        v.IsReusable,
		Used:            v.IsUsed,
		DataUsedBytes:   v.DataUsedBytes,
		DeviceCount:     len(v.DeviceHashes),
	}
}

// appendVoucherAuditLocked appends and fsyncs one event. The caller must hold
// dataMutex for writing so event ordering follows voucher database ordering.
func appendVoucherAuditLocked(action string, current Voucher, previous *Voucher) error {
	switch action {
	case "created", "updated", "redeemed", "redemption_pending", "device_added", "quota_exhausted", "deleted":
	default:
		return fmt.Errorf("unsupported voucher audit action %q", action)
	}
	if current.ID <= 0 {
		return errors.New("voucher audit requires a positive voucher ID")
	}

	event := voucherAuditEvent{
		Timestamp: time.Now().UTC(),
		Action:    action,
		VoucherID: current.ID,
		After:     makeVoucherAuditSnapshot(current),
	}
	if previous != nil {
		event.Before = makeVoucherAuditSnapshot(*previous)
	}
	if action == "deleted" {
		event.After = nil
		if previous == nil {
			return errors.New("voucher deletion audit requires the previous record")
		}
	}

	encoded, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode voucher audit event: %w", err)
	}
	encoded = append(encoded, '\n')

	if err := os.MkdirAll(filepath.Dir(voucherAuditPath), 0755); err != nil {
		return fmt.Errorf("create voucher audit directory: %w", err)
	}
	file, err := os.OpenFile(voucherAuditPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("open voucher audit ledger: %w", err)
	}
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return fmt.Errorf("set voucher audit permissions: %w", err)
	}
	if _, err := file.Write(encoded); err != nil {
		_ = file.Close()
		return fmt.Errorf("append voucher audit event: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync voucher audit ledger: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close voucher audit ledger: %w", err)
	}
	return nil
}

// readVoucherAudit returns only the newest bounded number of records. It
// streams the ledger and retains at most limit events in memory.
func readVoucherAudit(limit int) ([]voucherAuditEvent, error) {
	if limit < 1 || limit > 200 {
		return nil, errors.New("audit limit must be between 1 and 200")
	}

	dataMutex.RLock()
	defer dataMutex.RUnlock()

	file, err := os.Open(voucherAuditPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []voucherAuditEvent{}, nil
		}
		return nil, fmt.Errorf("open voucher audit ledger: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 16*1024)
	events := make([]voucherAuditEvent, 0, limit)
	for scanner.Scan() {
		var event voucherAuditEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			return nil, fmt.Errorf("decode voucher audit ledger: %w", err)
		}
		if event.VoucherID <= 0 || event.Timestamp.IsZero() || event.Action == "" {
			return nil, errors.New("voucher audit ledger contains an invalid event")
		}
		if len(events) < limit {
			events = append(events, event)
		} else {
			copy(events, events[1:])
			events[len(events)-1] = event
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read voucher audit ledger: %w", err)
	}

	// Newest entries first, matching the admin history view.
	for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
		events[i], events[j] = events[j], events[i]
	}
	return events, nil
}

func adminVoucherAuditHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			http.Error(w, `{"error":"Limit must be between 1 and 200"}`, http.StatusBadRequest)
			return
		}
		limit = parsed
	}

	events, err := readVoucherAudit(limit)
	if err != nil {
		http.Error(w, `{"error":"Voucher history is unavailable"}`, http.StatusInternalServerError)
		return
	}
	if err := json.NewEncoder(w).Encode(events); err != nil {
		// The response writer may already have been closed by the client.
		return
	}
}
