package main

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func TestDecodeOpenNDSFAS(t *testing.T) {
	hid := strings.Repeat("a", 64)
	payload := "clientip=192.0.2.25, clientmac=AA:BB:CC:DD:EE:FF, hid=" +
		hid +
		", gatewayaddress=192.0.2.1:2050, authdir=/opennds_auth/, originurl=https%3a%2f%2fexample.test%2fpage"

	encoded := base64.StdEncoding.EncodeToString([]byte(payload))
	got, err := decodeOpenNDSFAS(encoded)
	if err != nil {
		t.Fatalf("valid FAS payload rejected: %v", err)
	}
	if got.HID != hid {
		t.Fatalf("HID = %q", got.HID)
	}
	if got.ClientIP != "192.0.2.25" {
		t.Fatalf("client IP = %q", got.ClientIP)
	}
	if got.ClientMAC != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("client MAC = %q", got.ClientMAC)
	}
	if got.OriginURL != "https://example.test/page" {
		t.Fatalf("origin URL = %q", got.OriginURL)
	}
}

func TestDecodeOpenNDSFASPreservesPlusInOriginURL(t *testing.T) {
	hid := strings.Repeat("c", 64)
	origin := "http%3a%2f%2fexample.test%2fpath+part%3fq%3done+two"
	payload := "clientip=192.0.2.25, clientmac=AA:BB:CC:DD:EE:FF, hid=" +
		hid + ", originurl=" + origin

	encoded := base64.StdEncoding.EncodeToString([]byte(payload))
	got, err := decodeOpenNDSFAS(encoded)
	if err != nil {
		t.Fatalf("valid FAS payload rejected: %v", err)
	}

	want := "http://example.test/path+part?q=one+two"
	if got.OriginURL != want {
		t.Fatalf("origin URL = %q, want %q", got.OriginURL, want)
	}
}

func TestDecodeOpenNDSFASRejectsInvalidPayloads(t *testing.T) {
	hid := strings.Repeat("b", 64)
	tests := []struct {
		name string
		data string
	}{
		{"empty", ""},
		{"invalid base64", "not-base64!"},
		{"missing HID", "clientip=192.0.2.1, clientmac=aa:bb:cc:dd:ee:ff"},
		{"invalid HID", "clientip=192.0.2.1, clientmac=aa:bb:cc:dd:ee:ff, hid=xyz"},
		{"invalid IP", "clientip=bad-ip, clientmac=aa:bb:cc:dd:ee:ff, hid=" + hid},
		{"invalid MAC", "clientip=192.0.2.1, clientmac=bad-mac, hid=" + hid},
		{"invalid redirect", "clientip=192.0.2.1, clientmac=aa:bb:cc:dd:ee:ff, hid=" + hid + ", originurl=javascript:alert(1)"},
		{"malformed origin percent-encoding", "clientip=192.0.2.1, clientmac=aa:bb:cc:dd:ee:ff, hid=" + hid + ", originurl=http%3"},
		{"duplicate HID", "clientip=192.0.2.1, clientmac=aa:bb:cc:dd:ee:ff, hid=" + hid + ", hid=" + hid},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encoded := base64.StdEncoding.EncodeToString([]byte(tt.data))
			if _, err := decodeOpenNDSFAS(encoded); err == nil {
				t.Fatal("invalid FAS payload was accepted")
			}
		})
	}
}

func TestDeriveOpenNDSRHID(t *testing.T) {
	hid := strings.Repeat("a", 64)
	key := "private-opennds-key"

	got, err := deriveOpenNDSRHID(hid, key)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 64 {
		t.Fatalf("RHID length = %d", len(got))
	}
	if _, err := hex.DecodeString(got); err != nil {
		t.Fatalf("RHID is not hexadecimal: %v", err)
	}

	other, err := deriveOpenNDSRHID(hid, "different-key")
	if err != nil {
		t.Fatal(err)
	}
	if got == other {
		t.Fatal("different FAS keys produced the same RHID")
	}

	for _, invalidHID := range []string{"", strings.Repeat("z", 64), strings.Repeat("a", 63)} {
		if _, err := deriveOpenNDSRHID(invalidHID, key); err == nil {
			t.Errorf("invalid HID accepted: %q", invalidHID)
		}
	}
	if _, err := deriveOpenNDSRHID(hid, "bad key"); err == nil {
		t.Fatal("FAS key containing whitespace was accepted")
	}
}

func TestFASPortalSessionStoreIPBindingAndExpiry(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	store := newFASPortalSessionStore()
	store.now = func() time.Time { return now }

	client := ndsClientInfo{
		MAC:   "AA:BB:CC:DD:EE:FF",
		IP:    "192.0.2.25",
		Token: "1234abcd",
		State: ndsStatePreauthenticated,
	}
	rhid := strings.Repeat("c", 64)

	id, err := store.Create(rhid, client, "https://example.test/")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if len(id) != fasPortalSessionIDSize*2 {
		t.Fatalf("unexpected session handle length: %d", len(id))
	}

	got, err := store.Get(id, "192.0.2.25:50000")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if got.RHID != rhid || got.Client.Token != client.Token {
		t.Fatal("session contents were not preserved")
	}
	if got.Client.MAC != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("MAC not normalized: %q", got.Client.MAC)
	}

	if _, err := store.Get(id, "192.0.2.26:50000"); err == nil {
		t.Fatal("session was usable from a different client IP")
	}

	now = now.Add(fasPortalSessionTTL + time.Second)
	if _, err := store.Get(id, "192.0.2.25:50000"); err == nil {
		t.Fatal("expired session was accepted")
	}
}

func TestFASPortalSessionStoreRejectsInvalidClient(t *testing.T) {
	store := newFASPortalSessionStore()
	client := ndsClientInfo{
		MAC:   "aa:bb:cc:dd:ee:ff",
		IP:    "192.0.2.25",
		Token: "1234abcd",
		State: ndsStateAuthenticated,
	}
	if _, err := store.Create(strings.Repeat("d", 64), client, ""); err == nil {
		t.Fatal("authenticated client accepted for a new preauth FAS session")
	}

	client.State = ndsStatePreauthenticated
	if _, err := store.Create("bad-rhid", client, ""); err == nil {
		t.Fatal("invalid RHID accepted")
	}
	if _, err := store.Create(strings.Repeat("d", 64), client, "javascript:alert(1)"); err == nil {
		t.Fatal("unsafe redirect URL accepted")
	}
}
