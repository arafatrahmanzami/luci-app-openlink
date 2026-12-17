package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func isolateVoucherDatabase(t *testing.T) {
	t.Helper()

	dir := t.TempDir()

	dataMutex.Lock()
	oldVoucherPath := voucherDBPath
	oldSettingsPath := settingsPath
	oldAuditPath := voucherAuditPath
	oldSequencePath := voucherIDSequencePath
	oldDataDir := dataDir
	oldVouchers := vouchersCache
	oldSettings := settingsCache

	voucherDBPath = filepath.Join(dir, "voucher.json")
	settingsPath = filepath.Join(dir, "settings.json")
	voucherAuditPath = filepath.Join(dir, "voucher_history.jsonl")
	voucherIDSequencePath = filepath.Join(dir, "voucher_id_sequence.json")
	dataDir = dir
	vouchersCache = nil
	settingsCache = make(map[string]string)
	dataMutex.Unlock()

	t.Cleanup(func() {
		dataMutex.Lock()
		voucherDBPath = oldVoucherPath
		settingsPath = oldSettingsPath
		voucherAuditPath = oldAuditPath
		voucherIDSequencePath = oldSequencePath
		dataDir = oldDataDir
		vouchersCache = oldVouchers
		settingsCache = oldSettings
		dataMutex.Unlock()
	})
}

func TestUpdateVoucherPreservesIdentityAndUsageHistory(t *testing.T) {
	isolateVoucherDatabase(t)

	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	expiration := time.Date(2026, 2, 2, 3, 4, 5, 0, time.UTC)
	started := time.Date(2026, 1, 3, 4, 5, 6, 0, time.UTC)

	original := Voucher{
		ID:         41,
		Code:       "OLD-CODE",
		Name:       "Original plan",
		Duration:   600,
		Price:      1.50,
		CreatedAt:  created,
		Expiration: expiration,
		DataLimit:  500,
		IsReusable: false,
		IsUsed:     true,
		StartTime:  started,
		UserIP:     "192.0.2.10",
		UserMAC:    "02:00:00:00:00:41",
	}

	dataMutex.Lock()
	vouchersCache = []Voucher{original}
	dataMutex.Unlock()

	got, err := updateVoucher(
		41,
		"NEW-CODE",
		"",
		1200,
		4.25,
		900,
		true,
	)
	if err != nil {
		t.Fatalf("updateVoucher returned error: %v", err)
	}

	want := original
	want.Code = "NEW-CODE"
	want.Duration = 1200
	want.Price = 4.25
	want.DataLimit = 900
	want.IsReusable = true
	want.MaxDevices = 1 // Legacy vouchers materialize the default concurrent-device policy on update.

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("updated voucher mismatch:\n got: %#v\nwant: %#v", got, want)
	}

	data, err := os.ReadFile(voucherDBPath)
	if err != nil {
		t.Fatalf("read persisted voucher database: %v", err)
	}

	var persisted []Voucher
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatalf("decode persisted voucher database: %v", err)
	}

	if len(persisted) != 1 || !reflect.DeepEqual(persisted[0], want) {
		t.Fatalf("persisted voucher did not preserve expected fields: %#v", persisted)
	}
}

func TestUpdateVoucherRejectsDuplicateCodeWithoutChangingRecords(t *testing.T) {
	isolateVoucherDatabase(t)

	original := []Voucher{
		{ID: 1, Code: "FIRST", Name: "First", Duration: 60},
		{ID: 2, Code: "SECOND", Name: "Second", Duration: 120},
	}

	dataMutex.Lock()
	vouchersCache = append([]Voucher(nil), original...)
	err := saveVouchersLocked()
	dataMutex.Unlock()
	if err != nil {
		t.Fatalf("save initial vouchers: %v", err)
	}

	before, err := os.ReadFile(voucherDBPath)
	if err != nil {
		t.Fatalf("read initial voucher database: %v", err)
	}

	_, err = updateVoucher(1, "SECOND", "Changed", 90, 2, 0, false)
	if err == nil || err.Error() != "voucher code already exists" {
		t.Fatalf("expected duplicate-code error, got %v", err)
	}

	dataMutex.RLock()
	afterCache := append([]Voucher(nil), vouchersCache...)
	dataMutex.RUnlock()

	if !reflect.DeepEqual(afterCache, original) {
		t.Fatalf("voucher cache changed after rejected update:\n got: %#v\nwant: %#v", afterCache, original)
	}

	after, err := os.ReadFile(voucherDBPath)
	if err != nil {
		t.Fatalf("read voucher database after rejected update: %v", err)
	}

	if string(after) != string(before) {
		t.Fatal("voucher database changed after rejected duplicate-code update")
	}
}
