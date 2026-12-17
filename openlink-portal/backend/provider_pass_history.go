package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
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
	"sync"
	"time"
)

var providerPassHistoryPath = "data/provider_pass_history.jsonl"

func init() {
	if _, err := os.Stat("/data"); err == nil {
		providerPassHistoryPath = "/data/provider_pass_history.jsonl"
	}
}

const (
	providerPassHistorySchemaVersion = 2
	providerPassHistoryZeroHash      = "0000000000000000000000000000000000000000000000000000000000000000"
)

var (
	providerPassHistoryHeadMu      sync.Mutex
	providerPassHistoryHeadPath    string
	providerPassHistoryHeadHash    string
	providerPassHistoryHeadLoaded  bool
	providerPassHistoryHeadSize    int64
	providerPassHistoryHeadModTime time.Time
)

type providerPassHistoryEvent struct {
	SchemaVersion  int       `json:"schema_version"`
	EventID        string    `json:"event_id"`
	PreviousHash   string    `json:"previous_hash,omitempty"`
	Hash           string    `json:"hash,omitempty"`
	Timestamp      time.Time `json:"timestamp"`
	Action         string    `json:"action"`
	ClaimNumber    int       `json:"claim_number"`
	RenewalPolicy  string    `json:"renewal_policy"`
	DurationMinute int64     `json:"duration_minutes"`
	DataLimitMB    int64     `json:"data_limit_mb"`
}

type providerPassHistoryHashPayload struct {
	SchemaVersion  int       `json:"schema_version"`
	EventID        string    `json:"event_id"`
	PreviousHash   string    `json:"previous_hash"`
	Timestamp      time.Time `json:"timestamp"`
	Action         string    `json:"action"`
	ClaimNumber    int       `json:"claim_number"`
	RenewalPolicy  string    `json:"renewal_policy"`
	DurationMinute int64     `json:"duration_minutes"`
	DataLimitMB    int64     `json:"data_limit_mb"`
}

func providerPassHistoryPayload(event providerPassHistoryEvent) providerPassHistoryHashPayload {
	return providerPassHistoryHashPayload{
		SchemaVersion:  event.SchemaVersion,
		EventID:        event.EventID,
		PreviousHash:   event.PreviousHash,
		Timestamp:      event.Timestamp,
		Action:         event.Action,
		ClaimNumber:    event.ClaimNumber,
		RenewalPolicy:  event.RenewalPolicy,
		DurationMinute: event.DurationMinute,
		DataLimitMB:    event.DataLimitMB,
	}
}

func providerPassHistoryEventHash(event providerPassHistoryEvent) (string, error) {
	encoded, err := json.Marshal(providerPassHistoryPayload(event))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func providerPassHistoryLineHash(line []byte) string {
	sum := sha256.Sum256(line)
	return hex.EncodeToString(sum[:])
}

// decodeProviderPassHistoryEvent validates one event. Version 1 is the
// unchained legacy format; version 2 carries an event hash and previous link.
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
	if (event.SchemaVersion != 1 && event.SchemaVersion != providerPassHistorySchemaVersion) ||
		len(event.EventID) != 32 || event.Timestamp.IsZero() ||
		event.ClaimNumber < 1 || !validProviderPassRenewalPolicy(event.RenewalPolicy) ||
		event.DurationMinute < 0 || event.DataLimitMB < 0 {
		return providerPassHistoryEvent{}, errors.New("Provider Pass history contains an invalid event")
	}
	if _, err := hex.DecodeString(event.EventID); err != nil {
		return providerPassHistoryEvent{}, errors.New("Provider Pass history contains an invalid event ID")
	}

	if event.SchemaVersion == 1 {
		if event.PreviousHash != "" || event.Hash != "" {
			return providerPassHistoryEvent{}, errors.New("legacy Provider Pass history unexpectedly contains hash metadata")
		}
		return event, nil
	}
	if len(event.PreviousHash) != 64 || len(event.Hash) != 64 {
		return providerPassHistoryEvent{}, errors.New("Provider Pass history hash-chain metadata is invalid")
	}
	if _, err := hex.DecodeString(event.PreviousHash); err != nil {
		return providerPassHistoryEvent{}, errors.New("Provider Pass history previous hash is invalid")
	}
	if _, err := hex.DecodeString(event.Hash); err != nil {
		return providerPassHistoryEvent{}, errors.New("Provider Pass history event hash is invalid")
	}
	expected, err := providerPassHistoryEventHash(event)
	if err != nil || expected != event.Hash {
		return providerPassHistoryEvent{}, errors.New("Provider Pass history event hash verification failed")
	}
	return event, nil
}

// scanProviderPassHistory verifies the complete chain and optionally retains
// only the newest records. Legacy v1 records are accepted only as a prefix;
// the first v2 event anchors to the exact final legacy record bytes.
func scanProviderPassHistory(path string, retain int) ([]providerPassHistoryEvent, string, error) {
	if retain < 0 || retain > 200 {
		return nil, "", errors.New("Provider Pass history retain count is invalid")
	}
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []providerPassHistoryEvent{}, providerPassHistoryZeroHash, nil
		}
		return nil, "", fmt.Errorf("open Provider Pass history: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, "", fmt.Errorf("stat Provider Pass history: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, "", errors.New("Provider Pass history is not a regular file")
	}

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 16*1024)
	events := make([]providerPassHistoryEvent, 0, retain)
	previousLineHash := providerPassHistoryZeroHash
	sawVersion2 := false
	lineNumber := 0

	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		lineNumber++
		event, err := decodeProviderPassHistoryEvent(line)
		if err != nil {
			return nil, "", fmt.Errorf("Provider Pass history line %d: %w", lineNumber, err)
		}
		if event.SchemaVersion == 1 {
			if sawVersion2 {
				return nil, "", fmt.Errorf("legacy Provider Pass history appears after the hash chain at line %d", lineNumber)
			}
		} else {
			sawVersion2 = true
			if event.PreviousHash != previousLineHash {
				return nil, "", fmt.Errorf("Provider Pass history chain link is invalid at line %d", lineNumber)
			}
		}

		if retain > 0 {
			if len(events) < retain {
				events = append(events, event)
			} else {
				copy(events, events[1:])
				events[len(events)-1] = event
			}
		}
		previousLineHash = providerPassHistoryLineHash(line)
	}
	if err := scanner.Err(); err != nil {
		return nil, "", fmt.Errorf("scan Provider Pass history: %w", err)
	}
	return events, previousLineHash, nil
}

// loadProviderPassHistoryHead verifies the existing ledger once per process
// and rechecks it when its size or modification time changes.
func loadProviderPassHistoryHead(path string) (string, error) {
	providerPassHistoryHeadMu.Lock()
	defer providerPassHistoryHeadMu.Unlock()

	if providerPassHistoryHeadLoaded && providerPassHistoryHeadPath == path {
		info, statErr := os.Stat(path)
		if os.IsNotExist(statErr) && providerPassHistoryHeadSize == 0 {
			return providerPassHistoryHeadHash, nil
		}
		if statErr == nil && info.Size() == providerPassHistoryHeadSize &&
			info.ModTime().Equal(providerPassHistoryHeadModTime) {
			return providerPassHistoryHeadHash, nil
		}
	}

	_, head, err := scanProviderPassHistory(path, 0)
	if err != nil {
		return "", err
	}
	providerPassHistoryHeadPath = path
	providerPassHistoryHeadHash = head
	providerPassHistoryHeadSize = 0
	providerPassHistoryHeadModTime = time.Time{}
	if info, statErr := os.Stat(path); statErr == nil {
		providerPassHistoryHeadSize = info.Size()
		providerPassHistoryHeadModTime = info.ModTime()
	}
	providerPassHistoryHeadLoaded = true
	return head, nil
}

func invalidateProviderPassHistoryHead(path string) {
	providerPassHistoryHeadMu.Lock()
	if providerPassHistoryHeadPath == path {
		providerPassHistoryHeadLoaded = false
		providerPassHistoryHeadSize = 0
		providerPassHistoryHeadModTime = time.Time{}
	}
	providerPassHistoryHeadMu.Unlock()
}

func cacheProviderPassHistoryHead(path string, head string) {
	providerPassHistoryHeadMu.Lock()
	providerPassHistoryHeadPath = path
	providerPassHistoryHeadHash = head
	providerPassHistoryHeadSize = 0
	providerPassHistoryHeadModTime = time.Time{}
	if info, err := os.Stat(path); err == nil {
		providerPassHistoryHeadSize = info.Size()
		providerPassHistoryHeadModTime = info.ModTime()
	}
	providerPassHistoryHeadLoaded = true
	providerPassHistoryHeadMu.Unlock()
}

// appendProviderPassHistoryLocked writes a privacy-minimized hash-chained
// event. It never stores browser IDs/hashes, IP/MAC addresses, session tokens,
// or voucher data. Caller holds dataMutex.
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
	head, err := loadProviderPassHistoryHead(providerPassHistoryPath)
	if err != nil {
		return fmt.Errorf("verify existing Provider Pass history before append: %w", err)
	}

	event := providerPassHistoryEvent{
		SchemaVersion: providerPassHistorySchemaVersion,
		EventID:       hex.EncodeToString(id[:]),
		PreviousHash:  head,
		Timestamp:     claim.ClaimedAt.UTC(),
		Action:        action,
		ClaimNumber:   claim.ClaimCount,
		RenewalPolicy: policy,
		DataLimitMB:   claim.DataLimitMB,
	}
	event.Hash, err = providerPassHistoryEventHash(event)
	if err != nil {
		return fmt.Errorf("hash Provider Pass history event: %w", err)
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode Provider Pass history: %w", err)
	}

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
			separator = []byte{'\n'}
		}
	}

	record := make([]byte, 0, len(separator)+len(encoded)+1)
	record = append(record, separator...)
	record = append(record, encoded...)
	record = append(record, '\n')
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
		invalidateProviderPassHistoryHead(providerPassHistoryPath)
		_ = file.Close()
		return fmt.Errorf("append Provider Pass history: %w", err)
	}
	if err := file.Sync(); err != nil {
		rollbackErr := rollback()
		invalidateProviderPassHistoryHead(providerPassHistoryPath)
		_ = file.Close()
		if rollbackErr != nil {
			return fmt.Errorf("sync Provider Pass history: %w (rollback also failed: %v)", err, rollbackErr)
		}
		return fmt.Errorf("sync Provider Pass history: %w", err)
	}
	if err := file.Close(); err != nil {
		log.Printf("OpenLink Provider Pass history close warning after successful sync: %v", err)
	}

	cacheProviderPassHistoryHead(providerPassHistoryPath, providerPassHistoryLineHash(encoded))
	return nil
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
	var previousRawLine []byte
	first := true
	sawVersion2 := false
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		event, err := decodeProviderPassHistoryEvent(line)
		if err != nil {
			return nil, err
		}
		if event.SchemaVersion == 1 && sawVersion2 {
			return nil, errors.New("legacy Provider Pass history appears after the hash chain")
		}
		if event.SchemaVersion == providerPassHistorySchemaVersion {
			sawVersion2 = true
			if !first && event.PreviousHash != providerPassHistoryLineHash(previousRawLine) {
				return nil, errors.New("Provider Pass history tail contains an invalid hash-chain link")
			}
			if first && start == 0 && event.PreviousHash != providerPassHistoryZeroHash {
				return nil, errors.New("Provider Pass history begins with an invalid hash-chain link")
			}
		}
		previousRawLine = line
		first = false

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

func verifyProviderPassHistoryLedger() error {
	dataMutex.RLock()
	defer dataMutex.RUnlock()
	_, _, err := scanProviderPassHistory(providerPassHistoryPath, 0)
	return err
}

// adminProviderPassHistoryExportHandler verifies and exports the complete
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
	if _, _, err := scanProviderPassHistory(providerPassHistoryPath, 0); err != nil {
		http.Error(w, "Provider Pass history failed integrity verification", http.StatusConflict)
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

func adminProviderPassHistoryVerifyHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "{\"error\":\"Method not allowed\"}", http.StatusMethodNotAllowed)
		return
	}
	if err := verifyProviderPassHistoryLedger(); err != nil {
		http.Error(w, "{\"status\":\"corrupt\",\"error\":\"Provider Pass history integrity verification failed\"}", http.StatusConflict)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":    "verified",
		"integrity": "sha256-chain",
	})
}

func adminProviderPassHistoryHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "{\"error\":\"Method not allowed\"}", http.StatusMethodNotAllowed)
		return
	}
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 200 {
			http.Error(w, "{\"error\":\"Limit must be between 1 and 200\"}", http.StatusBadRequest)
			return
		}
		limit = value
	}
	events, err := readProviderPassHistory(limit)
	if err != nil {
		http.Error(w, "{\"error\":\"Provider Pass history is unavailable or failed integrity checks\"}", http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(events)
}
