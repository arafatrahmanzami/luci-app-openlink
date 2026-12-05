package main

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func testDeviceHash(n int) string {
	return fmt.Sprintf("%064x", n)
}

func addTestVoucher(t *testing.T, v Voucher) {
	t.Helper()
	dataMutex.Lock()
	vouchersCache = []Voucher{v}
	dataMutex.Unlock()
}

func TestRedeemVoucherFirstUseAndSameBrowserReconnect(t *testing.T) {
	isolateVoucherDatabase(t)
	addTestVoucher(t, Voucher{
		ID:       1,
		Code:     "FIRST-USE",
		Duration: 60,
	})

	hash := testDeviceHash(1)
	calls := 0
	authorize := func(Voucher) error {
		calls++
		return nil
	}

	first, err := redeemVoucher("FIRST-USE", hash, "192.0.2.1", "02:00:00:00:00:01", 1, authorize)
	if err != nil {
		t.Fatalf("first redemption failed: %v", err)
	}
	if !first.IsUsed || first.StartTime.IsZero() {
		t.Fatalf("first redemption did not mark voucher used: %#v", first)
	}
	if len(first.DeviceHashes) != 1 || first.DeviceHashes[0] != hash {
		t.Fatalf("device hash not recorded: %#v", first.DeviceHashes)
	}

	originalStart := first.StartTime
	time.Sleep(10 * time.Millisecond)

	reconnected, err := redeemVoucher("FIRST-USE", hash, "192.0.2.2", "02:00:00:00:00:02", 1, authorize)
	if err != nil {
		t.Fatalf("same-browser reconnect failed: %v", err)
	}
	if !reconnected.StartTime.Equal(originalStart) {
		t.Fatalf("reconnect reset StartTime: got %v, want %v", reconnected.StartTime, originalStart)
	}
	if reconnected.UserIP != "192.0.2.1" || reconnected.UserMAC != "02:00:00:00:00:01" {
		t.Fatalf("reconnect overwrote original usage identity: %#v", reconnected)
	}
	if len(reconnected.DeviceBindings) != 1 {
		t.Fatalf("got %d device bindings, want 1: %#v",
			len(reconnected.DeviceBindings), reconnected.DeviceBindings)
	}
	binding := reconnected.DeviceBindings[0]
	if binding.DeviceHash != hash ||
		binding.IP != "192.0.2.2" ||
		binding.MAC != "02:00:00:00:00:02" {
		t.Fatalf("reconnect did not update the current device binding: %#v", binding)
	}

	// Confirm the new binding survives JSON persistence and reload.
	if err := loadData(); err != nil {
		t.Fatalf("reload voucher database: %v", err)
	}
	persisted, err := getVoucherByCode("FIRST-USE")
	if err != nil {
		t.Fatalf("get persisted voucher: %v", err)
	}
	if len(persisted.DeviceBindings) != 1 ||
		persisted.DeviceBindings[0].IP != "192.0.2.2" ||
		persisted.DeviceBindings[0].MAC != "02:00:00:00:00:02" {
		t.Fatalf("current device binding was not persisted: %#v", persisted.DeviceBindings)
	}

	if calls != 2 {
		t.Fatalf("authorize called %d times, want 2", calls)
	}
}

func TestRedeemVoucherSingleUseRejectsDifferentBrowser(t *testing.T) {
	isolateVoucherDatabase(t)
	addTestVoucher(t, Voucher{ID: 2, Code: "SINGLE", Duration: 60})

	authorize := func(Voucher) error { return nil }
	if _, err := redeemVoucher("SINGLE", testDeviceHash(1), "192.0.2.1", "02:00:00:00:00:01", 1, authorize); err != nil {
		t.Fatalf("first redemption failed: %v", err)
	}

	called := false
	otherAuthorize := func(Voucher) error {
		called = true
		return nil
	}
	if _, err := redeemVoucher("SINGLE", testDeviceHash(2), "192.0.2.2", "02:00:00:00:00:02", 1, otherAuthorize); err == nil {
		t.Fatal("different browser unexpectedly redeemed a single-use voucher")
	}
	if called {
		t.Fatal("authorization ran for a rejected browser")
	}
}

func TestRedeemVoucherReusableDeviceLimit(t *testing.T) {
	isolateVoucherDatabase(t)
	addTestVoucher(t, Voucher{
		ID:         3,
		Code:       "REUSABLE",
		Duration:   60,
		IsReusable: true,
	})

	authorize := func(Voucher) error { return nil }
	for i := 1; i <= 2; i++ {
		if _, err := redeemVoucher("REUSABLE", testDeviceHash(i), "192.0.2.1", "02:00:00:00:00:01", 2, authorize); err != nil {
			t.Fatalf("device %d should be allowed: %v", i, err)
		}
	}

	if _, err := redeemVoucher("REUSABLE", testDeviceHash(3), "192.0.2.3", "02:00:00:00:00:03", 2, authorize); err == nil {
		t.Fatal("third browser exceeded reusable voucher device limit")
	}

	got, err := getVoucherByCode("REUSABLE")
	if err != nil {
		t.Fatalf("get voucher: %v", err)
	}
	if len(got.DeviceHashes) != 2 {
		t.Fatalf("got %d device hashes, want 2", len(got.DeviceHashes))
	}
}

func TestLegacyVoucherUpdatePreservesConcurrentDeviceLimit(t *testing.T) {
	isolateVoucherDatabase(t)
	addTestVoucher(t, Voucher{
		ID: 73, Code: "PRESERVE-DEVICE-LIMIT", Duration: 60,
		Price: 5, IsReusable: true, MaxDevices: 4,
	})
	updated, err := updateVoucherWithQuotaAndRates(
		73, "", "", 60, 5, 0, 0, 0, true, nil, "",
	)
	if err != nil {
		t.Fatalf("legacy update failed: %v", err)
	}
	if updated.MaxDevices != 4 {
		t.Fatalf("legacy update changed max_devices to %d; want 4", updated.MaxDevices)
	}
}

func TestRedeemVoucherUsesConfiguredConcurrentDeviceLimit(t *testing.T) {
	isolateVoucherDatabase(t)
	addTestVoucher(t, Voucher{
		ID: 31, Code: "CONFIGURED-LIMIT", Duration: 60,
		IsReusable: true, MaxDevices: 2,
	})

	authorizeCalls := 0
	authorize := func(Voucher) error { authorizeCalls++; return nil }
	for i := 1; i <= 2; i++ {
		if _, err := redeemVoucherWithSession(
			"CONFIGURED-LIMIT", testDeviceHash(i), fmt.Sprintf("192.0.2.%d", i),
			fmt.Sprintf("02:00:00:00:00:%02x", i), fmt.Sprintf("session-token-%d", i),
			1, authorize,
		); err != nil {
			t.Fatalf("configured device %d should be allowed: %v", i, err)
		}
	}
	if _, err := redeemVoucherWithSession(
		"CONFIGURED-LIMIT", testDeviceHash(3), "192.0.2.3", "02:00:00:00:00:03",
		"session-token-3", 1, authorize,
	); err == nil {
		t.Fatal("third device unexpectedly exceeded configured limit of two")
	}
	if authorizeCalls != 2 {
		t.Fatalf("authorization called %d times, want 2", authorizeCalls)
	}

	dataMutex.Lock()
	for i := range vouchersCache[0].DeviceBindings {
		if vouchersCache[0].DeviceBindings[i].DeviceHash == testDeviceHash(1) {
			vouchersCache[0].DeviceBindings[i].SessionToken = ""
			vouchersCache[0].DeviceBindings[i].IP = ""
			vouchersCache[0].DeviceBindings[i].MAC = ""
		}
	}
	dataMutex.Unlock()
	if _, err := redeemVoucherWithSession(
		"CONFIGURED-LIMIT", testDeviceHash(4), "192.0.2.4", "02:00:00:00:00:04",
		"session-token-4", 1, authorize,
	); err != nil {
		t.Fatalf("new device should use released slot: %v", err)
	}
	got, err := getVoucherByCode("CONFIGURED-LIMIT")
	if err != nil {
		t.Fatal(err)
	}
	if got.MaxDevices != 2 || len(got.DeviceHashes) != 3 || activeVoucherDeviceCount(*got, time.Now()) != 2 {
		t.Fatalf("configured limit or history/active state is wrong: %#v", got)
	}
}

func TestRedeemVoucherAuthorizationFailureDoesNotConsume(t *testing.T) {
	isolateVoucherDatabase(t)
	addTestVoucher(t, Voucher{ID: 4, Code: "AUTH-FAIL", Duration: 60})

	wantErr := errors.New("ndsctl rejected")
	_, err := redeemVoucher("AUTH-FAIL", testDeviceHash(1), "192.0.2.1", "02:00:00:00:00:01", 1,
		func(Voucher) error { return wantErr })
	if !errors.Is(err, wantErr) {
		t.Fatalf("got error %v, want wrapped authorization error %v", err, wantErr)
	}

	got, getErr := getVoucherByCode("AUTH-FAIL")
	if getErr != nil {
		t.Fatalf("get voucher: %v", getErr)
	}
	if got.IsUsed || !got.StartTime.IsZero() || len(got.DeviceHashes) != 0 {
		t.Fatalf("failed authorization consumed voucher: %#v", got)
	}
}

func TestRedeemVoucherConcurrentSingleUse(t *testing.T) {
	isolateVoucherDatabase(t)
	addTestVoucher(t, Voucher{ID: 5, Code: "RACE", Duration: 60})

	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0

	for i := 1; i <= 2; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			<-start
			_, err := redeemVoucher("RACE", testDeviceHash(id), "192.0.2.1", "02:00:00:00:00:01", 1,
				func(Voucher) error { return nil })
			if err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}(i)
	}

	close(start)
	wg.Wait()

	if successes != 1 {
		t.Fatalf("concurrent redemptions succeeded %d times, want exactly 1", successes)
	}

	got, err := getVoucherByCode("RACE")
	if err != nil {
		t.Fatalf("get voucher: %v", err)
	}
	if !got.IsUsed || len(got.DeviceHashes) != 1 {
		t.Fatalf("unexpected final voucher state: %#v", got)
	}
}

func TestRedeemVoucherWithSessionUpdatesCurrentSessionOnly(t *testing.T) {
	isolateVoucherDatabase(t)
	addTestVoucher(t, Voucher{
		ID:       71,
		Code:     "SESSION-BINDING",
		Duration: 60,
	})

	hash := testDeviceHash(71)
	authorize := func(Voucher) error { return nil }

	first, err := redeemVoucherWithSession(
		"SESSION-BINDING",
		hash,
		"192.0.2.71",
		"02:00:00:00:00:71",
		"session-token-first",
		1,
		authorize,
	)
	if err != nil {
		t.Fatalf("first redemption: %v", err)
	}

	originalStart := first.StartTime
	reconnected, err := redeemVoucherWithSession(
		"SESSION-BINDING",
		hash,
		"192.0.2.72",
		"02:00:00:00:00:72",
		"session-token-second",
		1,
		authorize,
	)
	if err != nil {
		t.Fatalf("same-browser reconnect: %v", err)
	}

	if !reconnected.StartTime.Equal(originalStart) {
		t.Fatalf("reconnect changed original StartTime: got %v, want %v",
			reconnected.StartTime, originalStart)
	}
	if reconnected.UserIP != "192.0.2.71" ||
		reconnected.UserMAC != "02:00:00:00:00:71" {
		t.Fatalf("reconnect changed original redemption history: %#v", reconnected)
	}
	if len(reconnected.DeviceBindings) != 1 {
		t.Fatalf("got %d device bindings, want 1", len(reconnected.DeviceBindings))
	}

	binding := reconnected.DeviceBindings[0]
	if binding.DeviceHash != hash ||
		binding.IP != "192.0.2.72" ||
		binding.MAC != "02:00:00:00:00:72" ||
		binding.SessionToken != "session-token-second" {
		t.Fatalf("current session binding is incorrect: %#v", binding)
	}

	if err := loadData(); err != nil {
		t.Fatalf("reload database: %v", err)
	}
	persisted, err := getVoucherByCode("SESSION-BINDING")
	if err != nil {
		t.Fatalf("read persisted voucher: %v", err)
	}
	if len(persisted.DeviceBindings) != 1 ||
		persisted.DeviceBindings[0].SessionToken != "session-token-second" {
		t.Fatalf("session token was not persisted: %#v", persisted.DeviceBindings)
	}
}

func TestRedeemVoucherSessionDeviceLimitCountsOnlyActiveBindings(t *testing.T) {
	isolateVoucherDatabase(t)
	addTestVoucher(t, Voucher{
		ID: 91, Code: "ACTIVE-DEVICE-LIMIT", Duration: 60, IsReusable: true,
	})
	authorize := func(Voucher) error { return nil }
	firstHash := testDeviceHash(91)
	if _, err := redeemVoucherWithSession(
		"ACTIVE-DEVICE-LIMIT", firstHash, "192.0.2.91", "02:00:00:00:00:91",
		"session-token-first", 1, authorize,
	); err != nil {
		t.Fatalf("first device authorization: %v", err)
	}
	if _, err := redeemVoucherWithSession(
		"ACTIVE-DEVICE-LIMIT", testDeviceHash(92), "192.0.2.92", "02:00:00:00:00:92",
		"session-token-second", 1, authorize,
	); err == nil {
		t.Fatal("second simultaneous device exceeded the active-device limit")
	}

	if err := recordVoucherQuotaUsage(91, firstHash, "session-token-first", 0); err != nil {
		t.Fatalf("finalize first device session: %v", err)
	}
	reconnected, err := redeemVoucherWithSession(
		"ACTIVE-DEVICE-LIMIT", testDeviceHash(92), "192.0.2.92", "02:00:00:00:00:92",
		"session-token-second", 1, authorize,
	)
	if err != nil {
		t.Fatalf("new device should use the released concurrent slot: %v", err)
	}
	if len(reconnected.DeviceHashes) != 2 {
		t.Fatalf("historical device identities were not retained: %#v", reconnected.DeviceHashes)
	}
	if got := activeVoucherDeviceCount(reconnected, time.Now()); got != 1 {
		t.Fatalf("active device count = %d, want 1", got)
	}
}

func TestRecordVoucherQuotaUsageIsMonotonicAndSessionSafe(t *testing.T) {
	isolateVoucherDatabase(t)

	hash := testDeviceHash(81)
	addTestVoucher(t, Voucher{
		ID:            81,
		Code:          "NFT-USAGE",
		Duration:      60,
		DataUsedBytes: 500,
		DeviceHashes:  []string{hash},
		DeviceBindings: []DeviceBinding{{
			DeviceHash:   hash,
			IP:           "192.0.2.81",
			MAC:          "02:00:00:00:00:81",
			SessionToken: "new-session-token",
		}},
	})

	// A delayed event from the old session must record the shared quota
	// observation without clearing the newer session's binding.
	if err := recordVoucherQuotaUsage(
		81, hash, "old-session-token", 800,
	); err != nil {
		t.Fatalf("record old-session quota observation: %v", err)
	}

	got, err := getVoucherByCode("NFT-USAGE")
	if err != nil {
		t.Fatalf("get voucher: %v", err)
	}
	if got.DataUsedBytes != 800 {
		t.Fatalf("got usage %d, want 800", got.DataUsedBytes)
	}
	if len(got.DeviceBindings) != 1 {
		t.Fatalf("got %d bindings, want 1", len(got.DeviceBindings))
	}
	binding := got.DeviceBindings[0]
	if binding.SessionToken != "new-session-token" ||
		binding.IP != "192.0.2.81" ||
		binding.MAC != "02:00:00:00:00:81" {
		t.Fatalf("old event cleared or changed the new session: %#v", binding)
	}

	// Duplicate/stale observations cannot add bytes or lower usage.
	if err := recordVoucherQuotaUsage(
		81, hash, "old-session-token", 700,
	); err != nil {
		t.Fatalf("record duplicate old-session event: %v", err)
	}
	got, err = getVoucherByCode("NFT-USAGE")
	if err != nil {
		t.Fatalf("get voucher after duplicate: %v", err)
	}
	if got.DataUsedBytes != 800 {
		t.Fatalf("duplicate event changed usage to %d, want 800", got.DataUsedBytes)
	}

	// The matching current-session event may clear only that binding.
	if err := recordVoucherQuotaUsage(
		81, hash, "new-session-token", 900,
	); err != nil {
		t.Fatalf("record current-session quota observation: %v", err)
	}
	got, err = getVoucherByCode("NFT-USAGE")
	if err != nil {
		t.Fatalf("get voucher after current event: %v", err)
	}
	if got.DataUsedBytes != 900 {
		t.Fatalf("got usage %d, want 900", got.DataUsedBytes)
	}
	binding = got.DeviceBindings[0]
	if binding.SessionToken != "" || binding.IP != "" || binding.MAC != "" {
		t.Fatalf("matching deauth event did not clear ended session: %#v", binding)
	}

	// Confirm the authoritative counter value survives JSON reload.
	if err := loadData(); err != nil {
		t.Fatalf("reload database: %v", err)
	}
	persisted, err := getVoucherByCode("NFT-USAGE")
	if err != nil {
		t.Fatalf("read persisted voucher: %v", err)
	}
	if persisted.DataUsedBytes != 900 {
		t.Fatalf("persisted usage is %d, want 900", persisted.DataUsedBytes)
	}
}

func TestRecordVoucherQuotaUsageRejectsUnknownBinding(t *testing.T) {
	isolateVoucherDatabase(t)
	addTestVoucher(t, Voucher{
		ID:   82,
		Code: "NO-BINDING",
	})

	err := recordVoucherQuotaUsage(
		82,
		testDeviceHash(82),
		"session-token-82",
		100,
	)
	if err == nil {
		t.Fatal("expected unknown device binding to be rejected")
	}
}

func TestRedeemVoucherPersistsBindingWhenAuthorizationOutcomeIsUnknown(t *testing.T) {
	isolateVoucherDatabase(t)
	addTestVoucher(t, Voucher{
		ID:        80,
		Code:      "PENDING-AUTH",
		Duration:  45,
		DataLimit: 128,
	})

	hash := testDeviceHash(80)
	voucher, err := redeemVoucherWithSession(
		"PENDING-AUTH",
		hash,
		"192.0.2.80",
		"02:00:00:00:00:80",
		"valid-token-80",
		1,
		func(Voucher) error { return errNDSAuthOutcomeUnknown },
	)
	if !errors.Is(err, errNDSAuthOutcomeUnknown) {
		t.Fatalf("got %v, want unresolved OpenNDS authorization error", err)
	}
	if !voucher.IsUsed || len(voucher.DeviceHashes) != 1 || len(voucher.DeviceBindings) != 1 {
		t.Fatalf("unknown authorization did not reserve voucher redemption: %#v", voucher)
	}
	binding := voucher.DeviceBindings[0]
	if binding.DeviceHash != hash || binding.IP != "192.0.2.80" ||
		binding.MAC != "02:00:00:00:00:80" || binding.SessionToken != "valid-token-80" {
		t.Fatalf("pending voucher binding was not retained: %#v", binding)
	}

	persisted, getErr := getVoucherByCode("PENDING-AUTH")
	if getErr != nil {
		t.Fatalf("read persisted voucher: %v", getErr)
	}
	if !persisted.IsUsed || len(persisted.DeviceBindings) != 1 ||
		persisted.DeviceBindings[0].SessionToken != "valid-token-80" {
		t.Fatalf("pending voucher binding did not survive reload: %#v", persisted)
	}
}
