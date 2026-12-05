package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// voucherIDSequencePath stores the last reserved voucher ID. It is kept under
// /data, which is already preserved by OpenLink's sysupgrade keep rules.
var voucherIDSequencePath = "data/voucher_id_sequence.json"

type voucherIDSequenceState struct {
	LastID *int `json:"last_id"`
}

// maxVoucherAuditIDLocked verifies the existing append-only ledger, then finds
// its highest voucher ID. It is used only when the sequence state is first
// created or has to be reconstructed after being absent.
func maxVoucherAuditIDLocked() (int, error) {
	if _, err := loadVoucherAuditHead(voucherAuditPath); err != nil {
		return 0, fmt.Errorf("verify voucher audit history before initializing ID sequence: %w", err)
	}

	file, err := os.Open(voucherAuditPath)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("open voucher audit history for ID sequence: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	maxID := 0
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		var event struct {
			VoucherID int `json:"voucher_id"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			return 0, fmt.Errorf("decode voucher audit line %d while initializing ID sequence: %w", lineNumber, err)
		}
		if event.VoucherID <= 0 {
			return 0, fmt.Errorf("voucher audit line %d has an invalid voucher ID", lineNumber)
		}
		if event.VoucherID > maxID {
			maxID = event.VoucherID
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, fmt.Errorf("read voucher audit history for ID sequence: %w", err)
	}

	return maxID, nil
}

// nextVoucherIDLocked reserves and durably persists an ID before any new
// voucher or nftables quota state is created. The caller must hold dataMutex.
// Failed voucher creation may leave a harmless gap; an ID is never rolled back
// or reused. Existing IDs are not rewritten.
func nextVoucherIDLocked() (int, error) {
	maxLiveID := 0
	for _, voucher := range vouchersCache {
		if voucher.ID > maxLiveID {
			maxLiveID = voucher.ID
		}
	}

	data, err := os.ReadFile(voucherIDSequencePath)
	lastID := 0
	switch {
	case err == nil:
		var state voucherIDSequenceState
		if err := json.Unmarshal(data, &state); err != nil {
			return 0, fmt.Errorf("decode voucher ID sequence state: %w", err)
		}
		if state.LastID == nil || *state.LastID < 0 {
			return 0, errors.New("voucher ID sequence state is missing a valid last_id; refusing to risk ID reuse")
		}
		lastID = *state.LastID
		if maxLiveID > lastID {
			lastID = maxLiveID
		}
	case os.IsNotExist(err):
		maxAuditID, auditErr := maxVoucherAuditIDLocked()
		if auditErr != nil {
			return 0, auditErr
		}
		lastID = maxLiveID
		if maxAuditID > lastID {
			lastID = maxAuditID
		}
	default:
		return 0, fmt.Errorf("read voucher ID sequence state: %w", err)
	}

	maxInt := int(^uint(0) >> 1)
	if lastID >= maxInt {
		return 0, errors.New("voucher ID space exhausted")
	}

	nextID := lastID + 1
	state := struct {
		LastID int `json:"last_id"`
	}{LastID: nextID}
	if err := writeJSONAtomic(voucherIDSequencePath, state, 0600); err != nil {
		return 0, fmt.Errorf("persist voucher ID reservation: %w", err)
	}

	return nextID, nil
}
