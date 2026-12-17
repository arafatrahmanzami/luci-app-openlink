package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestNextVoucherIDUsesAuditHighWaterAndDoesNotReuseDeletedIDs(t *testing.T) {
	isolateVoucherDatabase(t)

	legacyEvent := voucherAuditEvent{
		Timestamp: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
		Action:    "deleted",
		VoucherID: 90,
	}
	line, err := json.Marshal(legacyEvent)
	if err != nil {
		t.Fatalf("marshal legacy audit event: %v", err)
	}
	if err := os.WriteFile(voucherAuditPath, append(line, '\n'), 0600); err != nil {
		t.Fatalf("write legacy audit event: %v", err)
	}

	dataMutex.Lock()
	vouchersCache = []Voucher{{ID: 3}, {ID: 7}}
	first, err := nextVoucherIDLocked()
	dataMutex.Unlock()
	if err != nil {
		t.Fatalf("allocate first voucher ID: %v", err)
	}
	if first != 91 {
		t.Fatalf("first allocated ID = %d, want 91 from audit high-water", first)
	}

	// Simulate deleting the highest live record. The durable reservation must
	// remain authoritative even when the deleted ID is no longer in vouchersCache.
	dataMutex.Lock()
	vouchersCache = []Voucher{{ID: 3}, {ID: 7}}
	second, err := nextVoucherIDLocked()
	dataMutex.Unlock()
	if err != nil {
		t.Fatalf("allocate ID after deletion: %v", err)
	}
	if second != 92 {
		t.Fatalf("ID after deletion = %d, want 92 (no reuse)", second)
	}

	info, err := os.Stat(voucherIDSequencePath)
	if err != nil {
		t.Fatalf("stat sequence file: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("sequence file mode = %o, want 600", info.Mode().Perm())
	}

	var state struct {
		LastID int `json:"last_id"`
	}
	data, err := os.ReadFile(voucherIDSequencePath)
	if err != nil {
		t.Fatalf("read sequence state: %v", err)
	}
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("decode sequence state: %v", err)
	}
	if state.LastID != 92 {
		t.Fatalf("persisted last_id = %d, want 92", state.LastID)
	}
}

func TestNextVoucherIDHonorsPersistedHighWater(t *testing.T) {
	isolateVoucherDatabase(t)
	lastID := 500
	data, err := json.Marshal(map[string]int{"last_id": lastID})
	if err != nil {
		t.Fatalf("marshal sequence state: %v", err)
	}
	if err := os.WriteFile(voucherIDSequencePath, data, 0600); err != nil {
		t.Fatalf("write sequence state: %v", err)
	}

	dataMutex.Lock()
	vouchersCache = []Voucher{{ID: 2}, {ID: 12}}
	next, err := nextVoucherIDLocked()
	dataMutex.Unlock()
	if err != nil {
		t.Fatalf("allocate ID from saved high-water: %v", err)
	}
	if next != 501 {
		t.Fatalf("allocated ID = %d, want 501", next)
	}
}

func TestNextVoucherIDFailsClosedForCorruptSequence(t *testing.T) {
	isolateVoucherDatabase(t)
	if err := os.WriteFile(voucherIDSequencePath, []byte("{}"), 0600); err != nil {
		t.Fatalf("write invalid sequence state: %v", err)
	}

	dataMutex.Lock()
	_, err := nextVoucherIDLocked()
	dataMutex.Unlock()
	if err == nil {
		t.Fatal("expected invalid sequence state to fail closed")
	}
	if _, statErr := os.Stat(voucherIDSequencePath); statErr != nil {
		t.Fatalf("invalid sequence state should not be overwritten: %v", statErr)
	}
}

func TestNextVoucherIDFailsClosedForCorruptAuditBeforeInitialization(t *testing.T) {
	isolateVoucherDatabase(t)
	if err := os.WriteFile(voucherAuditPath, []byte("{invalid}\n"), 0600); err != nil {
		t.Fatalf("write invalid audit state: %v", err)
	}

	dataMutex.Lock()
	_, err := nextVoucherIDLocked()
	dataMutex.Unlock()
	if err == nil {
		t.Fatal("expected corrupt audit history to block ID initialization")
	}
	if _, statErr := os.Stat(voucherIDSequencePath); !os.IsNotExist(statErr) {
		t.Fatalf("sequence file should not be created after audit verification failure: %v", statErr)
	}
}
