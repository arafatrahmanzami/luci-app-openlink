package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

var providerPassHistoryPath = "data/provider_pass_history.jsonl"

func init() {
	if _, err := os.Stat("/data"); err == nil {
		providerPassHistoryPath = "/data/provider_pass_history.jsonl"
	}
}

type providerPassHistoryEvent struct {
	SchemaVersion  int       `json:"schema_version"`
	EventID        string    `json:"event_id"`
	Timestamp      time.Time `json:"timestamp"`
	Action         string    `json:"action"`
	ClaimNumber    int       `json:"claim_number"`
	RenewalPolicy  string    `json:"renewal_policy"`
	DurationMinute int64     `json:"duration_minutes"`
	DataLimitMB    int64     `json:"data_limit_mb"`
}

// appendProviderPassHistoryLocked writes a privacy-minimized event. It never
// stores browser IDs/hashes, IP/MAC addresses, session tokens, or voucher data.
// Caller holds dataMutex; the event is durable before the claim returns.
func appendProviderPassHistoryLocked(action, policy string, claim ProviderPassClaim) error {
	switch action {
	case "claimed", "renewed", "claim_reserved", "renewal_reserved":
	default:
		return errors.New("unsupported Provider Pass history action")
	}
	if claim.ClaimCount < 1 || !validProviderPassRenewalPolicy(policy) {
		return errors.New("invalid Provider Pass history record")
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return fmt.Errorf("generate Provider Pass history ID: %w", err)
	}
	event := providerPassHistoryEvent{
		SchemaVersion: 1,
		EventID:       hex.EncodeToString(id[:]),
		Timestamp:     claim.ClaimedAt.UTC(),
		Action:        action,
		ClaimNumber:   claim.ClaimCount,
		RenewalPolicy: policy,
		DataLimitMB:   claim.DataLimitMB,
	}
	line, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode Provider Pass history: %w", err)
	}
	line = append(line, '\n')
	if err := os.MkdirAll(filepath.Dir(providerPassHistoryPath), 0755); err != nil {
		return fmt.Errorf("create Provider Pass history directory: %w", err)
	}
	file, err := os.OpenFile(providerPassHistoryPath, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("open Provider Pass history: %w", err)
	}
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return fmt.Errorf("secure Provider Pass history: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return fmt.Errorf("stat Provider Pass history: %w", err)
	}
	originalSize := info.Size()
	var separator []byte
	if originalSize > 0 {
		var lastByte [1]byte
		if _, err := file.ReadAt(lastByte[:], originalSize-1); err != nil {
			_ = file.Close()
			return fmt.Errorf("inspect Provider Pass history terminator: %w", err)
		}
		if lastByte[0] != '\n' {
			// Preserve a valid final legacy JSONL record without a delimiter.
			separator = []byte{'\n'}
		}
	}
	record := make([]byte, 0, len(separator)+len(line))
	record = append(record, separator...)
	record = append(record, line...)
	rollback := func() error {
		if err := file.Truncate(originalSize); err != nil {
			return fmt.Errorf("truncate partial Provider Pass history append: %w", err)
		}
		if err := file.Sync(); err != nil {
			return fmt.Errorf("sync Provider Pass history rollback: %w", err)
		}
		return nil
	}
	if err := writeVoucherAuditRecord(file, record, rollback); err != nil {
		_ = file.Close()
		return fmt.Errorf("append Provider Pass history: %w", err)
	}
	if err := file.Sync(); err != nil {
		rollbackErr := rollback()
		_ = file.Close()
		if rollbackErr != nil {
			return fmt.Errorf("sync Provider Pass history: %w (rollback also failed: %v)", err, rollbackErr)
		}
		return fmt.Errorf("sync Provider Pass history: %w", err)
	}
	if err := file.Close(); err != nil {
		// The event is already durable; do not report a failed claim and risk
		// rolling back claim state while leaving a history event on disk.
		log.Printf("OpenLink Provider Pass history close warning after successful sync: %v", err)
	}
	return nil
}

func decodeProviderPassHistoryEvent(line []byte) (providerPassHistoryEvent, error) {
	var event providerPassHistoryEvent
	if err := json.Unmarshal(line, &event); err != nil {
		return providerPassHistoryEvent{}, fmt.Errorf("decode Provider Pass history: %w", err)
	}
	switch event.Action {
	case "claimed", "renewed", "claim_reserved", "renewal_reserved":
	default:
		return providerPassHistoryEvent{}, errors.New("Provider Pass history contains an unsupported action")
	}
	if event.SchemaVersion != 1 || len(event.EventID) != 32 || event.Timestamp.IsZero() ||
		event.ClaimNumber < 1 || !validProviderPassRenewalPolicy(event.RenewalPolicy) ||
		event.DurationMinute < 0 || event.DataLimitMB < 0 {
		return providerPassHistoryEvent{}, errors.New("Provider Pass history contains an invalid event")
	}
	if _, err := hex.DecodeString(event.EventID); err != nil {
		return providerPassHistoryEvent{}, errors.New("Provider Pass history contains an invalid event ID")
	}
	return event, nil
}

func readProviderPassHistory(limit int) ([]providerPassHistoryEvent, error) {
	if limit < 1 || limit > 200 {
		return nil, errors.New("Provider Pass history limit must be between 1 and 200")
	}
	dataMutex.RLock()
	defer dataMutex.RUnlock()
	file, err := os.Open(providerPassHistoryPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []providerPassHistoryEvent{}, nil
		}
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat Provider Pass history: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("Provider Pass history is not a regular file")
	}
	const readWindow = 256 * 1024
	start := int64(0)
	if info.Size() > readWindow {
		start = info.Size() - readWindow
	}
	window := make([]byte, int(info.Size()-start))
	if len(window) > 0 {
		n, readErr := file.ReadAt(window, start)
		if n != len(window) || (readErr != nil && readErr != io.EOF) {
			if readErr == nil {
				readErr = io.ErrUnexpectedEOF
			}
			return nil, fmt.Errorf("read Provider Pass history tail: %w", readErr)
		}
	}
	if start > 0 {
		boundary := bytes.IndexByte(window, '\n')
		if boundary < 0 {
			return nil, errors.New("Provider Pass history tail contains no complete JSONL record")
		}
		window = window[boundary+1:]
	}
	scanner := bufio.NewScanner(bytes.NewReader(window))
	scanner.Buffer(make([]byte, 4096), 16*1024)
	events := make([]providerPassHistoryEvent, 0, limit)
	for scanner.Scan() {
		event, err := decodeProviderPassHistoryEvent(scanner.Bytes())
		if err != nil {
			return nil, err
		}
		if len(events) < limit {
			events = append(events, event)
		} else {
			copy(events, events[1:])
			events[len(events)-1] = event
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan Provider Pass history tail: %w", err)
	}
	for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
		events[i], events[j] = events[j], events[i]
	}
	return events, nil
}

// adminProviderPassHistoryExportHandler validates and exports the complete
// JSONL history for protected off-router backup. Export size is bounded.
func adminProviderPassHistoryExportHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dataMutex.RLock()
	defer dataMutex.RUnlock()
	file, err := os.Open(providerPassHistoryPath)
	if err != nil {
		if os.IsNotExist(err) {
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote("openlink-provider-pass-history.jsonl"))
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Error(w, "Provider Pass history is unavailable", http.StatusInternalServerError)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.Error(w, "Provider Pass history is unavailable", http.StatusInternalServerError)
		return
	}
	const maxExportBytes = 16 * 1024 * 1024
	if info.Size() > maxExportBytes {
		http.Error(w, "Provider Pass history exceeds the 16 MiB export limit; use the protected maintenance backup procedure", http.StatusRequestEntityTooLarge)
		return
	}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 16*1024)
	for scanner.Scan() {
		if _, err := decodeProviderPassHistoryEvent(scanner.Bytes()); err != nil {
			http.Error(w, "Provider Pass history failed validation", http.StatusConflict)
			return
		}
	}
	if err := scanner.Err(); err != nil {
		http.Error(w, "Provider Pass history failed validation", http.StatusConflict)
		return
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		http.Error(w, "Provider Pass history is unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote("openlink-provider-pass-history.jsonl"))
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.WriteHeader(http.StatusOK)
	if _, err := io.CopyN(w, file, info.Size()); err != nil {
		log.Printf("OpenLink Provider Pass history export interrupted: %v", err)
	}
}

func adminProviderPassHistoryHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 200 {
			http.Error(w, `{"error":"Limit must be between 1 and 200"}`, http.StatusBadRequest)
			return
		}
		limit = value
	}
	events, err := readProviderPassHistory(limit)
	if err != nil {
		http.Error(w, `{"error":"Provider Pass history is unavailable"}`, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(events)
}
