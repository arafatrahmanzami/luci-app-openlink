package main

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func isolateLocalIdentityState(t *testing.T) {
	t.Helper()
	localIdentityMu.Lock()
	oldFlows := localIdentityFlows
	oldProofs := localIdentityProofs
	localIdentityFlows = make(map[string]localIdentityFlow)
	localIdentityProofs = make(map[string]map[string]localIdentityProof)
	localIdentityMu.Unlock()
	t.Cleanup(func() {
		localIdentityMu.Lock()
		localIdentityFlows = oldFlows
		localIdentityProofs = oldProofs
		localIdentityMu.Unlock()
	})
}

func isolateIdentityBindingStorage(t *testing.T) string {
	t.Helper()
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	return dataDir
}

func TestLocalIdentityFlowIsBoundToFASIPAndMAC(t *testing.T) {
	isolateLocalIdentityState(t)
	base := localIdentityFlow{
		BrokerID:     "broker-flow-000000000000000000000000000000",
		Factor:       "google",
		FASSessionID: "fas-opaque-session-one",
		ClientIP:     "192.0.2.10",
		ClientMAC:    "02:00:00:00:00:10",
		ExpiresAt:    time.Now().Add(5 * time.Minute),
	}
	save := func(id string) {
		t.Helper()
		if err := saveLocalIdentityFlow(id, base); err != nil {
			t.Fatal(err)
		}
	}
	const sameSessionFlow = "local-flow-same-session"
	save(sameSessionFlow)
	if _, err := getLocalIdentityFlow(sameSessionFlow,
		base.FASSessionID, ndsClientInfo{IP: base.ClientIP, MAC: base.ClientMAC}); err != nil {
		t.Fatalf("same FAS/IP/MAC could not read its own flow: %v", err)
	}
	if _, err := getLocalIdentityFlow(sameSessionFlow,
		"fas-opaque-session-two", ndsClientInfo{IP: base.ClientIP, MAC: base.ClientMAC}); err == nil {
		t.Fatal("identity flow was accepted from a different FAS session")
	}

	const wrongIPFlow = "local-flow-wrong-ip"
	save(wrongIPFlow)
	if _, err := getLocalIdentityFlow(wrongIPFlow,
		base.FASSessionID, ndsClientInfo{IP: "192.0.2.11", MAC: base.ClientMAC}); err == nil {
		t.Fatal("identity flow was accepted from a different client IP")
	}

	const wrongMACFlow = "local-flow-wrong-mac"
	save(wrongMACFlow)
	if _, err := getLocalIdentityFlow(wrongMACFlow,
		base.FASSessionID, ndsClientInfo{IP: base.ClientIP, MAC: "02:00:00:00:00:11"}); err == nil {
		t.Fatal("identity flow was accepted from a different OpenNDS MAC")
	}
}

func TestVerifiedIdentityFlowProducesOneSessionScopedProof(t *testing.T) {
	isolateLocalIdentityState(t)
	const flowID = "AbCdEf0123456789_-AbCdEf01234567"
	const subject = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	flow := localIdentityFlow{
		BrokerID: flowID, Factor: "google", FASSessionID: "fas-one",
		ClientIP: "192.0.2.20", ClientMAC: "02:00:00:00:00:20",
		ExpiresAt: time.Now().Add(5 * time.Minute),
	}
	if err := saveLocalIdentityFlow(flowID, flow); err != nil {
		t.Fatal(err)
	}
	result := brokerIdentityFlow{FlowID: flowID, Factor: "google", Status: "verified", SubjectHash: subject}
	if err := completeLocalIdentityFlow(flowID, flow.FASSessionID, result); err != nil {
		t.Fatal(err)
	}
	proofs := identityProofsForSession(flow.FASSessionID)
	proof, ok := proofs["google"]
	if !ok || proof.FlowID != flowID || proof.SubjectHash != subject || !time.Now().Before(proof.ExpiresAt) {
		t.Fatalf("verified proof was not saved correctly: %#v", proof)
	}
	if err := completeLocalIdentityFlow(flowID, flow.FASSessionID, result); err == nil {
		t.Fatal("completed flow was replayed")
	}
	if got := identityProofsForSession("fas-two"); len(got) != 0 {
		t.Fatalf("proof leaked to another FAS session: %#v", got)
	}
	consumeIdentityProofs(flow.FASSessionID)
	if got := identityProofsForSession(flow.FASSessionID); len(got) != 0 {
		t.Fatalf("identity proof was not consumed: %#v", got)
	}
}

func TestVerifiedAccountBindingPreventsSilentDeviceTransfer(t *testing.T) {
	isolateIdentityBindingStorage(t)
	subject := strings.Repeat("a", 64)
	deviceOne := strings.Repeat("1", 64)
	deviceTwo := strings.Repeat("2", 64)
	proofs := map[string]localIdentityProof{
		"google": {Factor: "google", FlowID: "verified-flow", SubjectHash: subject, ExpiresAt: time.Now().Add(5 * time.Minute)},
	}
	if err := validateIdentityAccountBindings(deviceOne, proofs); err != nil {
		t.Fatalf("new verified account binding unexpectedly conflicted: %v", err)
	}
	if err := commitIdentityAccountBindings(deviceOne, proofs); err != nil {
		t.Fatalf("could not persist verified account binding: %v", err)
	}
	path := identityBindingPath()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("account binding file mode = %04o, want 0600", info.Mode().Perm())
	}
	if err := validateIdentityAccountBindings(deviceOne, proofs); err != nil {
		t.Fatalf("same account and device should be accepted: %v", err)
	}
	if err := validateIdentityAccountBindings(deviceTwo, proofs); err == nil {
		t.Fatal("verified account was allowed to move to a different device without review")
	}
	if err := commitIdentityAccountBindings(deviceTwo, proofs); err == nil {
		t.Fatal("account binding transfer was committed despite a saved conflicting device")
	}
}

func TestWeakIdentitySignalInputBounds(t *testing.T) {
	if !validSignalChoice("chromium", "chromium", "firefox", "safari", "other") {
		t.Fatal("supported browser category was rejected")
	}
	if validSignalChoice("canvas-hash", "chromium", "firefox", "safari", "other") {
		t.Fatal("arbitrary browser fingerprint value was accepted")
	}
	if got := boundedSignalField(strings.Repeat("x", 500), 32); len(got) != 32 {
		t.Fatalf("bounded DHCP field length = %d, want 32", len(got))
	}
	if got := boundedSignalField("class\x00injection", 32); got != "" {
		t.Fatalf("control-character DHCP field was not rejected: %q", got)
	}
}

func TestDHCPIdentityHookIsLoopbackOnly(t *testing.T) {
	request := httptest.NewRequest("POST", "http://router.local/internal/dhcp-identity-event", strings.NewReader(""))
	request.RemoteAddr = "192.0.2.30:40000"
	response := httptest.NewRecorder()
	dhcpIdentityEventHandler(response, request)
	if response.Code != 403 {
		t.Fatalf("remote DHCP event status = %d, want 403", response.Code)
	}
}

func TestBrokerIdentityFlowIdentifiersAndHashes(t *testing.T) {
	if !validBrokerIdentityFlowID("AbCdEf0123456789_-AbCdEf01234567") {
		t.Fatal("valid broker flow ID was rejected")
	}
	for _, value := range []string{"", "bad", strings.Repeat("!", 32), strings.Repeat("a", 31)} {
		if validBrokerIdentityFlowID(value) {
			t.Fatalf("invalid broker flow ID was accepted: %q", value)
		}
	}
	if !validBrokerIdentitySubjectHash(strings.Repeat("b", 64)) {
		t.Fatal("valid subject digest was rejected")
	}
	for _, value := range []string{"", strings.Repeat("B", 64), strings.Repeat("g", 64), strings.Repeat("a", 63)} {
		if validBrokerIdentitySubjectHash(value) {
			t.Fatalf("invalid subject digest was accepted: %q", value)
		}
	}
}

func isolatePendingDHCPSignals(t *testing.T) {
	t.Helper()
	identitySignalMu.Lock()
	old := pendingDHCPSignals
	pendingDHCPSignals = make(map[string]pendingDHCPSignal)
	identitySignalMu.Unlock()
	t.Cleanup(func() {
		identitySignalMu.Lock()
		pendingDHCPSignals = old
		identitySignalMu.Unlock()
	})
}

func TestDHCPSignalStaysInMemoryUntilExplicitConsent(t *testing.T) {
	isolatePendingDHCPSignals(t)
	oldDataDir := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = oldDataDir })

	oldKeyPath := identitySignalCredentialKeyPath
	keyPath := filepath.Join(t.TempDir(), "credential.key")
	if err := os.WriteFile(keyPath, []byte(strings.Repeat("k", 32)), 0600); err != nil {
		t.Fatal(err)
	}
	identitySignalCredentialKeyPath = keyPath
	t.Cleanup(func() { identitySignalCredentialKeyPath = oldKeyPath })

	const mac = "02:00:00:00:00:31"
	const ip = "192.0.2.31"
	if err := recordPendingDHCPSignal(mac, ip, "vendor-sensitive", "user-class-sensitive", "1,3,6,15"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(identitySignalPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("DHCP signal was persisted before consent: %v", err)
	}
	identitySignalMu.Lock()
	pendingCount := len(pendingDHCPSignals)
	identitySignalMu.Unlock()
	if pendingCount != 1 {
		t.Fatalf("pending DHCP record count = %d, want 1", pendingCount)
	}
	if committed, err := commitPendingDHCPSignal(mac, ip); err != nil || committed {
		t.Fatalf("unconsented DHCP observation must not commit: committed=%v err=%v", committed, err)
	}
	if _, err := os.Stat(identitySignalPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unconsented DHCP observation created persistent signal data: %v", err)
	}
	if err := setIdentitySignalConsent(mac, true); err != nil {
		t.Fatalf("could not store explicit DHCP consent: %v", err)
	}

	committed, err := commitPendingDHCPSignal(mac, ip)
	if err != nil || !committed {
		t.Fatalf("consented DHCP signal commit = %v, %v", committed, err)
	}
	data, err := os.ReadFile(identitySignalPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"vendor-sensitive", "user-class-sensitive", "1,3,6,15"} {
		if strings.Contains(string(data), raw) {
			t.Fatalf("raw DHCP field %q was persisted", raw)
		}
	}
	var state identitySignalState
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	if state.Version != 1 || len(state.Signals) != 1 ||
		state.Signals[0].Factor != "dhcp" || len(state.Signals[0].Digest) != 64 {
		t.Fatalf("unexpected persisted DHCP digest state: %#v", state)
	}
	if committed, err := commitPendingDHCPSignal(mac, ip); err != nil || committed {
		t.Fatalf("same pending DHCP observation was committed more than once: committed=%v err=%v", committed, err)
	}
}

func TestUnconsentedPendingDHCPSignalExpiresWithoutPersistence(t *testing.T) {
	isolatePendingDHCPSignals(t)
	oldDataDir := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = oldDataDir })

	if err := recordPendingDHCPSignal("02:00:00:00:00:32", "192.0.2.32", "vendor", "user", "1,3,6"); err != nil {
		t.Fatal(err)
	}
	key := pendingDHCPSignalKey("02:00:00:00:00:32", "192.0.2.32")
	identitySignalMu.Lock()
	pending := pendingDHCPSignals[key]
	pending.ExpiresAt = time.Now().Add(-time.Second)
	pendingDHCPSignals[key] = pending
	identitySignalMu.Unlock()

	committed, err := commitPendingDHCPSignal(pending.MAC, pending.IP)
	if err != nil {
		t.Fatal(err)
	}
	if committed {
		t.Fatal("expired DHCP observation was committed without consent")
	}
	if _, err := os.Stat(identitySignalPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired, unconsented DHCP observation created persistent data: %v", err)
	}
}

func TestRequiredIdentityFactorsRemainMandatoryAfterModeChanges(t *testing.T) {
	oldModeReader := openLinkDeviceIdentityModeReader
	oldFeatureReader := identityFeatureEnabledReader
	openLinkDeviceIdentityModeReader = func() (string, error) {
		return deviceIdentityBrowser, nil
	}
	identityFeatureEnabledReader = func(option string) bool {
		return option == "identity_google_account_enabled" ||
			option == "identity_sms_otp_enabled"
	}
	t.Cleanup(func() {
		openLinkDeviceIdentityModeReader = oldModeReader
		identityFeatureEnabledReader = oldFeatureReader
	})

	if identityRiskHybridEnabled() {
		t.Fatal("test setup unexpectedly selected risk-hybrid mode")
	}
	got := requiredIdentityFactors()
	want := []string{"sms", "google"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("required factors after mode change = %#v, want %#v", got, want)
	}
	if _, err := enforceRequiredIdentityFactors("fas-new", ndsClientInfo{
		IP: "192.0.2.99", MAC: "02:00:00:00:00:99",
	}); err == nil {
		t.Fatal("missing proofs must still block access after switching the base mode")
	}
}

func TestOptionalIdentitySignalRevocationDeletesSavedAndPendingData(t *testing.T) {
	isolatePendingDHCPSignals(t)
	oldDataDir := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = oldDataDir })

	oldKeyPath := identitySignalCredentialKeyPath
	keyPath := filepath.Join(t.TempDir(), "credential.key")
	if err := os.WriteFile(keyPath, []byte(strings.Repeat("r", 32)), 0600); err != nil {
		t.Fatal(err)
	}
	identitySignalCredentialKeyPath = keyPath
	t.Cleanup(func() { identitySignalCredentialKeyPath = oldKeyPath })

	const mac = "02:00:00:00:00:41"
	const ip = "192.0.2.41"
	if err := setIdentitySignalConsent(mac, true); err != nil {
		t.Fatalf("could not create consent record: %v", err)
	}
	if err := recordIdentitySignal("browser", mac, ip, "chromium|android|en|small|medium"); err != nil {
		t.Fatalf("could not create browser signal: %v", err)
	}
	if err := recordIdentitySignal("dhcp", mac, ip, "vendor|user|1,3,6,15"); err != nil {
		t.Fatalf("could not create DHCP signal: %v", err)
	}
	if err := recordPendingDHCPSignal(mac, ip, "pending-vendor", "pending-user", "1,3,6"); err != nil {
		t.Fatalf("could not create pending DHCP signal: %v", err)
	}
	if consented, err := hasIdentitySignalConsent(mac); err != nil || !consented {
		t.Fatalf("precondition: consent record not active: consented=%v err=%v", consented, err)
	}

	if err := revokeOptionalIdentitySignals(mac); err != nil {
		t.Fatalf("optional identity signal revocation failed: %v", err)
	}
	if consented, err := hasIdentitySignalConsent(mac); err != nil || consented {
		t.Fatalf("consent remains active after revocation: consented=%v err=%v", consented, err)
	}
	identitySignalMu.Lock()
	pendingCount := len(pendingDHCPSignals)
	identitySignalMu.Unlock()
	if pendingCount != 0 {
		t.Fatalf("pending DHCP observations remain after revocation: %d", pendingCount)
	}
	data, err := os.ReadFile(identitySignalPath())
	if err != nil {
		t.Fatal(err)
	}
	var state identitySignalState
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Signals) != 0 {
		t.Fatalf("saved weak signal records remain after revocation: %#v", state.Signals)
	}
}
