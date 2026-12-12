package main

import (
	"strings"
	"testing"
	"time"
)

func setDeviceIdentityModeForTest(t *testing.T, mode string) {
	t.Helper()
	old := openLinkDeviceIdentityModeReader
	openLinkDeviceIdentityModeReader = func() (string, error) { return mode, nil }
	t.Cleanup(func() { openLinkDeviceIdentityModeReader = old })
}

func TestCanonicalOpenLinkClientMAC(t *testing.T) {
	got, err := canonicalOpenLinkClientMAC("02:00:00:00:00:7A")
	if err != nil {
		t.Fatal(err)
	}
	if got != "02:00:00:00:00:7a" {
		t.Fatalf("canonical MAC = %q", got)
	}
	for _, value := range []string{
		"", "02:00:00:00:00", "00:00:00:00:00:00",
		"01:00:5e:00:00:01", "not-a-mac",
	} {
		if _, err := canonicalOpenLinkClientMAC(value); err == nil {
			t.Errorf("invalid MAC %q was accepted", value)
		}
	}
}

func TestOpenLinkIdentityHashesAreStableAndSeparated(t *testing.T) {
	mac, err := canonicalOpenLinkClientMAC("02:00:00:00:00:01")
	if err != nil {
		t.Fatal(err)
	}
	macHash := hashOpenLinkClientMAC(mac)
	macHashAgain := hashOpenLinkClientMAC("02:00:00:00:00:01")
	browserHash, err := browserDeviceIdentityHash(strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	if macHash != macHashAgain || !validStoredDeviceHash(macHash) {
		t.Fatalf("MAC hash is not stable/valid: %q %q", macHash, macHashAgain)
	}
	if !validStoredDeviceHash(browserHash) || browserHash == macHash {
		t.Fatalf("browser/MAC identities were not independently derived: %q %q", browserHash, macHash)
	}
}

func TestBrowserOnlyModePreservesOriginalBrowserIdentity(t *testing.T) {
	browserID := strings.Repeat("a", 64)
	want, err := browserDeviceIdentityHash(browserID)
	if err != nil {
		t.Fatal(err)
	}
	got, mac, err := resolveVoucherDeviceIdentity(browserID, "02:00:00:00:00:07",
		Voucher{DeviceHashes: []string{strings.Repeat("b", 64)}}, deviceIdentityBrowser)
	if err != nil {
		t.Fatal(err)
	}
	if got != want || mac != "02:00:00:00:00:07" {
		t.Fatalf("browser-only identity = %q MAC=%q, want %q", got, mac, want)
	}
}

func TestMACOnlyModeUsesOpenNDSMACAndRequiresIt(t *testing.T) {
	got, mac, err := resolveVoucherDeviceIdentity("", "02:00:00:00:00:09",
		Voucher{}, deviceIdentityMAC)
	if err != nil {
		t.Fatal(err)
	}
	if mac != "02:00:00:00:00:09" || got != hashOpenLinkClientMAC(mac) {
		t.Fatalf("MAC-only identity = %q MAC=%q", got, mac)
	}
	if _, _, err := resolveVoucherDeviceIdentity(strings.Repeat("a", 64), "",
		Voucher{}, deviceIdentityMAC); err == nil {
		t.Fatal("MAC-only mode accepted a missing OpenNDS MAC")
	}
}

func TestRiskHybridUsesHybridIdentityAliases(t *testing.T) {
	browserID := strings.Repeat("9", 64)
	browserHash, err := browserDeviceIdentityHash(browserID)
	if err != nil {
		t.Fatal(err)
	}
	voucher := Voucher{DeviceBindings: []DeviceBinding{{
		DeviceHash: browserHash,
		MAC:        "02:00:00:00:00:61",
	}}}
	got, mac, err := resolveVoucherDeviceIdentity("", "02:00:00:00:00:61", voucher, deviceIdentityRiskHybrid)
	if err != nil {
		t.Fatal(err)
	}
	if got != browserHash || mac != "02:00:00:00:00:61" {
		t.Fatalf("risk-hybrid identity = hash %q MAC %q", got, mac)
	}

	conflictingVoucher := Voucher{DeviceBindings: []DeviceBinding{
		{DeviceHash: browserHash, MAC: "02:00:00:00:00:61"},
		{DeviceHash: strings.Repeat("8", 64), MAC: "02:00:00:00:00:62"},
	}}
	if _, _, err := resolveVoucherDeviceIdentity(browserID, "02:00:00:00:00:62",
		conflictingVoucher, deviceIdentityRiskHybrid); err == nil {
		t.Fatal("risk-hybrid accepted conflicting browser and MAC aliases")
	}
}

func TestHybridRecoversExistingDeviceAfterBrowserStorageIsCleared(t *testing.T) {
	const priorHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	voucher := Voucher{DeviceBindings: []DeviceBinding{{
		DeviceHash: priorHash,
		MAC:        "02:00:00:00:00:07",
	}}}
	got, mac, err := resolveVoucherDeviceIdentity("", "02:00:00:00:00:07", voucher, deviceIdentityHybrid)
	if err != nil {
		t.Fatal(err)
	}
	if got != priorHash || mac != "02:00:00:00:00:07" {
		t.Fatalf("cleared-browser recovery got hash=%q MAC=%q", got, mac)
	}
}

func TestHybridRecoversExistingDeviceAfterMACChanges(t *testing.T) {
	browserID := strings.Repeat("b", 64)
	browserHash, err := browserDeviceIdentityHash(browserID)
	if err != nil {
		t.Fatal(err)
	}
	voucher := Voucher{
		DeviceHashes: []string{browserHash},
		DeviceBindings: []DeviceBinding{{
			DeviceHash: browserHash,
			MAC:        "02:00:00:00:00:08",
		}},
	}
	got, mac, err := resolveVoucherDeviceIdentity(browserID, "02:00:00:00:00:18", voucher, deviceIdentityHybrid)
	if err != nil {
		t.Fatal(err)
	}
	if got != browserHash || mac != "02:00:00:00:00:18" {
		t.Fatalf("MAC-change recovery got hash=%q MAC=%q", got, mac)
	}
}

func TestHybridRejectsConflictingBrowserAndMACAliases(t *testing.T) {
	browserID := strings.Repeat("c", 64)
	browserHash, err := browserDeviceIdentityHash(browserID)
	if err != nil {
		t.Fatal(err)
	}
	voucher := Voucher{
		DeviceHashes: []string{browserHash},
		DeviceBindings: []DeviceBinding{{
			DeviceHash: strings.Repeat("d", 64),
			MAC:        "02:00:00:00:00:19",
		}},
	}
	if _, _, err := resolveVoucherDeviceIdentity(browserID, "02:00:00:00:00:19", voucher, deviceIdentityHybrid); err == nil {
		t.Fatal("hybrid mode silently merged conflicting aliases")
	}
}

func TestHybridFallsBackToEitherAvailableIdentifier(t *testing.T) {
	browserID := strings.Repeat("e", 64)
	browserHash, err := browserDeviceIdentityHash(browserID)
	if err != nil {
		t.Fatal(err)
	}
	gotBrowser, macBrowser, err := resolveVoucherDeviceIdentity(browserID, "", Voucher{}, deviceIdentityHybrid)
	if err != nil || gotBrowser != browserHash || macBrowser != "" {
		t.Fatalf("browser fallback got hash=%q MAC=%q err=%v", gotBrowser, macBrowser, err)
	}
	gotMAC, mac, err := resolveVoucherDeviceIdentity("", "02:00:00:00:00:21", Voucher{}, deviceIdentityHybrid)
	if err != nil || gotMAC != hashOpenLinkClientMAC(mac) {
		t.Fatalf("MAC fallback got hash=%q MAC=%q err=%v", gotMAC, mac, err)
	}
}

func TestAccessIdentityUsesStoredMACAliasWhenBrowserIDChanges(t *testing.T) {
	isolateVoucherDatabase(t)
	oldFreeTrial := freeTrialClaimsCache
	oldProviderPass := providerPassClaimsCache
	dataMutex.Lock()
	freeTrialClaimsCache = []FreeTrialClaim{{
		DeviceHash: strings.Repeat("f", 64),
		ClaimedAt:  time.Now().UTC(),
		AccessQuotaClaim: AccessQuotaClaim{
			MAC: "02:00:00:00:00:31",
		},
	}}
	providerPassClaimsCache = nil
	dataMutex.Unlock()
	t.Cleanup(func() {
		dataMutex.Lock()
		freeTrialClaimsCache = oldFreeTrial
		providerPassClaimsCache = oldProviderPass
		dataMutex.Unlock()
	})

	got, mac, err := resolveAccessDeviceIdentity(strings.Repeat("1", 64), "02:00:00:00:00:31", deviceIdentityHybrid)
	if err != nil {
		t.Fatal(err)
	}
	if got != strings.Repeat("f", 64) || mac != "02:00:00:00:00:31" {
		t.Fatalf("access identity alias recovery got hash=%q MAC=%q", got, mac)
	}
}

func TestHybridRejectsMultipleStoredMACAliases(t *testing.T) {
	isolateVoucherDatabase(t)
	oldFreeTrial := freeTrialClaimsCache
	oldProviderPass := providerPassClaimsCache
	dataMutex.Lock()
	freeTrialClaimsCache = []FreeTrialClaim{{
		DeviceHash:       strings.Repeat("2", 64),
		ClaimedAt:        time.Now().UTC(),
		AccessQuotaClaim: AccessQuotaClaim{MAC: "02:00:00:00:00:41"},
	}}
	providerPassClaimsCache = []ProviderPassClaim{{
		DeviceHash:       strings.Repeat("3", 64),
		ClaimedAt:        time.Now().UTC(),
		AccessQuotaClaim: AccessQuotaClaim{MAC: "02:00:00:00:00:41"},
	}}
	dataMutex.Unlock()
	t.Cleanup(func() {
		dataMutex.Lock()
		freeTrialClaimsCache = oldFreeTrial
		providerPassClaimsCache = oldProviderPass
		dataMutex.Unlock()
	})

	if _, _, err := resolveAccessDeviceIdentity("", "02:00:00:00:00:41", deviceIdentityHybrid); err == nil {
		t.Fatal("hybrid mode silently selected one of multiple stored MAC aliases")
	}
}

func TestHybridBackfillsMACForLegacyBrowserOnlyAccessClaim(t *testing.T) {
	isolateVoucherDatabase(t)
	isolateFreeTrialDatabase(t)
	isolateProviderPassDatabase(t)

	browserID := strings.Repeat("4", 64)
	browserHash, err := browserDeviceIdentityHash(browserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := claimFreeTrialWithSession(browserHash, func() error { return nil }); err != nil {
		t.Fatalf("create legacy browser-only claim: %v", err)
	}

	const mac = "02:00:00:00:00:51"
	got, canonical, err := resolveAccessDeviceIdentity(browserID, mac, deviceIdentityHybrid)
	if err != nil {
		t.Fatal(err)
	}
	if got != browserHash || canonical != mac {
		t.Fatalf("hybrid migration got hash=%q MAC=%q", got, canonical)
	}

	dataMutex.RLock()
	persistedMAC := freeTrialClaimsCache[0].MAC
	dataMutex.RUnlock()
	if persistedMAC != mac {
		t.Fatalf("legacy access claim MAC = %q, want %q", persistedMAC, mac)
	}

	recovered, recoveredMAC, err := resolveAccessDeviceIdentity("", mac, deviceIdentityHybrid)
	if err != nil {
		t.Fatal(err)
	}
	if recovered != browserHash || recoveredMAC != mac {
		t.Fatalf("cleared-browser recovery got hash=%q MAC=%q", recovered, recoveredMAC)
	}
}


func TestRiskHybridAccessIdentityUsesHybridResolver(t *testing.T) {
	isolateVoucherDatabase(t)
	isolateFreeTrialDatabase(t)
	isolateProviderPassDatabase(t)

	browserID := strings.Repeat("a", 64)
	browserHash, err := browserDeviceIdentityHash(browserID)
	if err != nil {
		t.Fatal(err)
	}
	got, mac, err := resolveAccessDeviceIdentity(browserID, "02:00:00:00:00:72", deviceIdentityRiskHybrid)
	if err != nil {
		t.Fatal(err)
	}
	if got != browserHash || mac != "02:00:00:00:00:72" {
		t.Fatalf("risk-hybrid access identity = hash %q MAC %q, want %q and the observed MAC", got, mac, browserHash)
	}
}
