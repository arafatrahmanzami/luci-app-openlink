package main

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

var voucherAuditPath = "data/voucher_history.jsonl"

func init() {
	if _, err := os.Stat("/data"); err == nil {
		voucherAuditPath = "/data/voucher_history.jsonl"
	}
}

// The in-memory head avoids rescanning the complete ledger on every voucher
// mutation. A process restart verifies the ledger once before accepting writes.
var voucherAuditHeadMu sync.Mutex
var voucherAuditHeadPath string
var voucherAuditHeadHash string
var voucherAuditHeadLoaded bool
var voucherAuditHeadSize int64
var voucherAuditHeadModTime time.Time

const voucherAuditSchemaVersion = 2
const voucherAuditZeroHash = "0000000000000000000000000000000000000000000000000000000000000000"

// voucherAuditSnapshot deliberately excludes voucher codes, browser hashes,
// IP/MAC addresses, session tokens and administrator credentials.
type voucherAuditSnapshot struct {
	Name               string  `json:"name,omitempty"`
	PriceBDT           float64 `json:"price_bdt"`
	DurationMinutes    int     `json:"duration_minutes"`
	DataLimitMB        int     `json:"data_limit_mb"`
	UploadKbit         int     `json:"upload_kbit_s"`
	DownloadKbit       int     `json:"download_kbit_s"`
	IdleTimeoutMinutes int     `json:"idle_timeout_minutes,omitempty"`
	Reusable           bool    `json:"reusable"`
	MaxDevices         int     `json:"max_devices,omitempty"`
	PaymentOrderID     string  `json:"payment_order_id,omitempty"`
	Used               bool    `json:"used"`
	DataUsedBytes      uint64  `json:"data_used_bytes"`
	DeviceCount        int     `json:"device_count"`
}

// voucherAuditEvent is one append-only JSONL record. Hash is SHA-256 over the
// canonical JSON encoding of the other fields in voucherAuditHashPayload.
type voucherAuditEvent struct {
	SchemaVersion int                   `json:"schema_version,omitempty"`
	EventID       string                `json:"event_id,omitempty"`
	PreviousHash  string                `json:"previous_hash,omitempty"`
	Hash          string                `json:"hash,omitempty"`
	Timestamp     time.Time             `json:"timestamp"`
	Action        string                `json:"action"`
	VoucherID     int                   `json:"voucher_id"`
	Before        *voucherAuditSnapshot `json:"before,omitempty"`
	After         *voucherAuditSnapshot `json:"after,omitempty"`
}

type voucherAuditHashPayload struct {
	SchemaVersion int                   `json:"schema_version"`
	EventID       string                `json:"event_id"`
	PreviousHash  string                `json:"previous_hash"`
	Timestamp     time.Time             `json:"timestamp"`
	Action        string                `json:"action"`
	VoucherID     int                   `json:"voucher_id"`
	Before        *voucherAuditSnapshot `json:"before,omitempty"`
	After         *voucherAuditSnapshot `json:"after,omitempty"`
}

func voucherAuditPayload(event voucherAuditEvent) voucherAuditHashPayload {
	return voucherAuditHashPayload{
		SchemaVersion: event.SchemaVersion,
		EventID:       event.EventID,
		PreviousHash:  event.PreviousHash,
		Timestamp:     event.Timestamp,
		Action:        event.Action,
		VoucherID:     event.VoucherID,
		Before:        event.Before,
		After:         event.After,
	}
}

func voucherAuditEventHash(event voucherAuditEvent) (string, error) {
	encoded, err := json.Marshal(voucherAuditPayload(event))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func auditLineHash(line []byte) string {
	sum := sha256.Sum256(line)
	return hex.EncodeToString(sum[:])
}

func newVoucherAuditEventID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate voucher audit event ID: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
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
		Name: v.Name, PriceBDT: v.Price, DurationMinutes: v.Duration,
		DataLimitMB: v.DataLimit, UploadKbit: v.UploadLimit,
		DownloadKbit: v.DownloadLimit, IdleTimeoutMinutes: v.IdleTimeout, Reusable: v.IsReusable,
		MaxDevices: func() int {
			if v.MaxDevices > 0 {
				return v.MaxDevices
			}
			return 1
		}(),
		PaymentOrderID: v.PaymentOrderID,
		Used:           v.IsUsed, DataUsedBytes: v.DataUsedBytes,
		DeviceCount: len(v.DeviceHashes),
	}
}

// scanVoucherAuditLedger verifies every v2 record and returns the hash of the
// last complete raw line. Legacy records are accepted as an unverified prefix;
// the first v2 record anchors itself to the SHA-256 of that exact legacy line.
// This provides tamper evidence for new records, not retroactive integrity.
func scanVoucherAuditLedger(path string, retain int) ([]voucherAuditEvent, string, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []voucherAuditEvent{}, voucherAuditZeroHash, nil
		}
		return nil, "", fmt.Errorf("open voucher audit ledger: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	events := make([]voucherAuditEvent, 0, retain)
	previousLineHash := voucherAuditZeroHash
	lineNumber := 0
	seenIDs := make(map[string]struct{})

	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		lineNumber++
		var event voucherAuditEvent
		if err := json.Unmarshal(line, &event); err != nil {
			return nil, "", fmt.Errorf("decode voucher audit ledger line %d: %w", lineNumber, err)
		}
		if event.VoucherID <= 0 || event.Timestamp.IsZero() || event.Action == "" {
			return nil, "", fmt.Errorf("voucher audit ledger line %d is invalid", lineNumber)
		}
		if event.SchemaVersion != 0 {
			if event.SchemaVersion != voucherAuditSchemaVersion ||
				len(event.EventID) != 32 || event.PreviousHash != previousLineHash ||
				len(event.Hash) != 64 {
				return nil, "", fmt.Errorf("voucher audit hash-chain metadata is invalid at line %d", lineNumber)
			}
			if _, err := hex.DecodeString(event.EventID); err != nil {
				return nil, "", fmt.Errorf("voucher audit event ID is invalid at line %d", lineNumber)
			}
			if _, err := hex.DecodeString(event.Hash); err != nil {
				return nil, "", fmt.Errorf("voucher audit hash is invalid at line %d", lineNumber)
			}
			if _, duplicate := seenIDs[event.EventID]; duplicate {
				return nil, "", fmt.Errorf("duplicate voucher audit event ID at line %d", lineNumber)
			}
			expected, err := voucherAuditEventHash(event)
			if err != nil || expected != event.Hash {
				return nil, "", fmt.Errorf("voucher audit hash verification failed at line %d", lineNumber)
			}
			seenIDs[event.EventID] = struct{}{}
		}
		if retain > 0 {
			if len(events) < retain {
				events = append(events, event)
			} else {
				copy(events, events[1:])
				events[len(events)-1] = event
			}
		}
		previousLineHash = auditLineHash(line)
	}
	if err := scanner.Err(); err != nil {
		return nil, "", fmt.Errorf("read voucher audit ledger: %w", err)
	}
	return events, previousLineHash, nil
}

// loadVoucherAuditHead verifies the existing ledger once per process/path.
func loadVoucherAuditHead(path string) (string, error) {
	voucherAuditHeadMu.Lock()
	defer voucherAuditHeadMu.Unlock()
	if voucherAuditHeadLoaded && voucherAuditHeadPath == path {
		info, statErr := os.Stat(path)
		if os.IsNotExist(statErr) && voucherAuditHeadSize == 0 {
			return voucherAuditHeadHash, nil
		}
		if statErr == nil && info.Size() == voucherAuditHeadSize && info.ModTime().Equal(voucherAuditHeadModTime) {
			return voucherAuditHeadHash, nil
		}
	}
	_, head, err := scanVoucherAuditLedger(path, 0)
	if err != nil {
		return "", err
	}
	voucherAuditHeadPath = path
	voucherAuditHeadHash = head
	voucherAuditHeadSize = 0
	voucherAuditHeadModTime = time.Time{}
	if info, statErr := os.Stat(path); statErr == nil {
		voucherAuditHeadSize = info.Size()
		voucherAuditHeadModTime = info.ModTime()
	}
	voucherAuditHeadLoaded = true
	return head, nil
}

// writeVoucherAuditRecord handles short writes and restores the original
// file length if any part of the record cannot be written.
func writeVoucherAuditRecord(w io.Writer, record []byte, rollback func() error) error {
	fail := func(cause error) error {
		if rollbackErr := rollback(); rollbackErr != nil {
			return fmt.Errorf("%w (rollback failed: %v)", cause, rollbackErr)
		}
		return cause
	}
	for len(record) > 0 {
		n, err := w.Write(record)
		if n < 0 || n > len(record) {
			return fail(fmt.Errorf("invalid write count %d", n))
		}
		record = record[n:]
		if err != nil {
			return fail(err)
		}
		if n == 0 {
			return fail(io.ErrShortWrite)
		}
	}
	return nil
}

// invalidateVoucherAuditHead forces the next append to re-scan the ledger
// after an unsuccessful write or fsync attempt.
func invalidateVoucherAuditHead(path string) {
	voucherAuditHeadMu.Lock()
	if voucherAuditHeadPath == path {
		voucherAuditHeadLoaded = false
		voucherAuditHeadSize = 0
		voucherAuditHeadModTime = time.Time{}
	}
	voucherAuditHeadMu.Unlock()
}

// appendVoucherAuditLocked appends and fsyncs one hash-chained event. The
// caller must hold dataMutex so voucher changes and audit ordering serialize.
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
		SchemaVersion: voucherAuditSchemaVersion,
		Timestamp:     time.Now().UTC(),
		Action:        action,
		VoucherID:     current.ID,
		After:         makeVoucherAuditSnapshot(current),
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
	eventID, err := newVoucherAuditEventID()
	if err != nil {
		return err
	}
	event.EventID = eventID
	head, err := loadVoucherAuditHead(voucherAuditPath)
	if err != nil {
		return fmt.Errorf("verify existing voucher audit ledger before append: %w", err)
	}
	event.PreviousHash = head
	event.Hash, err = voucherAuditEventHash(event)
	if err != nil {
		return fmt.Errorf("hash voucher audit event: %w", err)
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode voucher audit event: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(voucherAuditPath), 0755); err != nil {
		return fmt.Errorf("create voucher audit directory: %w", err)
	}
	file, err := os.OpenFile(voucherAuditPath, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("open voucher audit ledger: %w", err)
	}
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return fmt.Errorf("set voucher audit permissions: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return fmt.Errorf("stat voucher audit ledger: %w", err)
	}
	originalSize := info.Size()
	var separator []byte
	if originalSize > 0 {
		var lastByte [1]byte
		if _, err := file.ReadAt(lastByte[:], originalSize-1); err != nil {
			_ = file.Close()
			return fmt.Errorf("inspect voucher audit ledger terminator: %w", err)
		}
		if lastByte[0] != '\n' {
			// Preserve valid legacy JSONL that has no final line delimiter.
			separator = []byte{'\n'}
		}
	}
	line := make([]byte, 0, len(separator)+len(encoded)+1)
	line = append(line, separator...)
	line = append(line, encoded...)
	line = append(line, '\n')
	rollback := func() error {
		if err := file.Truncate(originalSize); err != nil {
			return fmt.Errorf("truncate partial voucher audit append: %w", err)
		}
		if err := file.Sync(); err != nil {
			return fmt.Errorf("sync voucher audit rollback: %w", err)
		}
		return nil
	}
	if err := writeVoucherAuditRecord(file, line, rollback); err != nil {
		invalidateVoucherAuditHead(voucherAuditPath)
		_ = file.Close()
		return fmt.Errorf("append voucher audit event: %w", err)
	}
	if err := file.Sync(); err != nil {
		rollbackErr := rollback()
		invalidateVoucherAuditHead(voucherAuditPath)
		_ = file.Close()
		if rollbackErr != nil {
			return fmt.Errorf("sync voucher audit ledger: %w (rollback also failed: %v)", err, rollbackErr)
		}
		return fmt.Errorf("sync voucher audit ledger: %w", err)
	}
	if err := file.Close(); err != nil {
		// The event is durable; reporting failure now could cause callers to
		// undo voucher state while the audit record remains on disk.
		log.Printf("OpenLink voucher audit close warning after successful sync: %v", err)
	}
	voucherAuditHeadMu.Lock()
	voucherAuditHeadPath = voucherAuditPath
	voucherAuditHeadHash = auditLineHash(encoded)
	voucherAuditHeadSize = 0
	voucherAuditHeadModTime = time.Time{}
	if info, statErr := os.Stat(voucherAuditPath); statErr == nil {
		voucherAuditHeadSize = info.Size()
		voucherAuditHeadModTime = info.ModTime()
	}
	voucherAuditHeadLoaded = true
	voucherAuditHeadMu.Unlock()
	return nil
}

func readVoucherAudit(limit int) ([]voucherAuditEvent, error) {
	if limit < 1 || limit > 200 {
		return nil, errors.New("audit limit must be between 1 and 200")
	}
	dataMutex.RLock()
	defer dataMutex.RUnlock()
	events, _, err := scanVoucherAuditLedger(voucherAuditPath, limit)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
		events[i], events[j] = events[j], events[i]
	}
	return events, nil
}

func verifyVoucherAuditLedger() error {
	dataMutex.RLock()
	defer dataMutex.RUnlock()
	_, _, err := scanVoucherAuditLedger(voucherAuditPath, 0)
	return err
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
		http.Error(w, `{"error":"Voucher history integrity check failed"}`, http.StatusInternalServerError)
		return
	}
	if err := json.NewEncoder(w).Encode(events); err != nil {
		return
	}
}

func adminVoucherAuditVerifyHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	if err := verifyVoucherAuditLedger(); err != nil {
		http.Error(w, `{"status":"corrupt","error":"Audit integrity verification failed"}`, http.StatusConflict)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "verified", "integrity": "sha256-chain"})
}

func adminVoucherAuditExportHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dataMutex.RLock()
	defer dataMutex.RUnlock()
	if _, _, err := scanVoucherAuditLedger(voucherAuditPath, 0); err != nil {
		http.Error(w, "Audit integrity verification failed", http.StatusConflict)
		return
	}
	file, err := os.Open(voucherAuditPath)
	if err != nil {
		if os.IsNotExist(err) {
			w.Header().Set("Content-Type", "application/x-ndjson")
			return
		}
		http.Error(w, "Audit export unavailable", http.StatusInternalServerError)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", `attachment; filename="openlink-voucher-history.jsonl"`)
	if _, err := io.Copy(w, file); err != nil {
		return
	}
}
