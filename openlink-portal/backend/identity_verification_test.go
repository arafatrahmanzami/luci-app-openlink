package main

import (
	"net/http/httptest"
	"os"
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
