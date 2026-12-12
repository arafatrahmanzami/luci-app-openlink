package main

import (
	"strings"
	"testing"
)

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

func TestOpenLinkMACDeviceHashIsStableAndDomainSeparated(t *testing.T) {
	mac, err := canonicalOpenLinkClientMAC("02:00:00:00:00:01")
	if err != nil {
		t.Fatal(err)
	}
	first := hashOpenLinkClientMAC(mac)
	second := hashOpenLinkClientMAC("02:00:00:00:00:01")
	if first != second || !validStoredDeviceHash(first) {
		t.Fatalf("MAC hash is not stable/valid: %q %q", first, second)
	}
	if first == strings.Repeat("0", 64) {
		t.Fatal("MAC hash unexpectedly equals an empty sentinel")
	}
}

func TestOpenLinkDeviceHashReusesHistoricalVoucherBindingForMAC(t *testing.T) {
	isolateVoucherDatabase(t)
	const legacyHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	dataMutex.Lock()
	vouchersCache = []Voucher{{
		ID: 7, Code: "LEGACY",
		DeviceBindings: []DeviceBinding{{
			DeviceHash: legacyHash,
			MAC:        "02:00:00:00:00:07",
		}},
	}}
	dataMutex.Unlock()

	got, mac, err := openLinkDeviceHashForVoucherMAC("LEGACY", "02:00:00:00:00:07")
	if err != nil {
		t.Fatal(err)
	}
	if got != legacyHash || mac != "02:00:00:00:00:07" {
		t.Fatalf("identity migration did not preserve existing binding: hash=%q mac=%q", got, mac)
	}
}

func TestOpenLinkDeviceHashUsesMACWhenNoHistoricalBindingExists(t *testing.T) {
	isolateVoucherDatabase(t)
	got, mac, err := openLinkDeviceHashForVoucherMAC("NEW", "02:00:00:00:00:09")
	if err != nil {
		t.Fatal(err)
	}
	want := hashOpenLinkClientMAC(mac)
	if got != want {
		t.Fatalf("new device hash = %q, want deterministic MAC hash %q", got, want)
	}
}
