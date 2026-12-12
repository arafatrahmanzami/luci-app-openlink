package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	maxLocalIdentityFlows = 256
	localIdentityFlowTTL  = 10 * time.Minute
	maxIdentityBindings   = 512
	maxIdentitySignals    = 256
	maxPendingDHCPSignals = 128
	pendingDHCPSignalTTL  = 10 * time.Minute
	identitySignalTTL     = 7 * 24 * time.Hour
	identityBindingTTL    = 365 * 24 * time.Hour
)

var identitySignalCredentialKeyPath = "/etc/openlink/credential.key"

type localIdentityFlow struct {
	BrokerID     string
	Factor       string
	FASSessionID string
	ClientIP     string
	ClientMAC    string
	ExpiresAt    time.Time
}

type localIdentityProof struct {
	Factor      string
	FlowID      string
	SubjectHash string
	ClientIP    string
	ClientMAC   string
	ExpiresAt   time.Time
}

var localIdentityMu sync.Mutex
var localIdentityFlows = make(map[string]localIdentityFlow)
var localIdentityProofs = make(map[string]map[string]localIdentityProof)

func identityFeatureEnabled(option string) bool {
	switch option {
	case "identity_sms_otp_enabled", "identity_google_account_enabled",
		"identity_facebook_account_enabled", "identity_dhcp_fingerprint_enabled",
		"identity_browser_fingerprint_enabled":
	default:
		return false
	}
	output, err := exec.Command("uci", "-q", "get", "openlink.settings."+option).Output()
	return err == nil && strings.TrimSpace(string(output)) == "1"
}

func identityRiskHybridEnabled() bool {
	mode, err := openLinkDeviceIdentityModeReader()
	return err == nil && mode == deviceIdentityRiskHybrid
}

func requiredIdentityFactors() []string {
	if !identityRiskHybridEnabled() {
		return nil
	}
	var factors []string
	if identityFeatureEnabled("identity_sms_otp_enabled") {
		factors = append(factors, "sms")
	}
	if identityFeatureEnabled("identity_google_account_enabled") {
		factors = append(factors, "google")
	}
	if identityFeatureEnabled("identity_facebook_account_enabled") {
		factors = append(factors, "facebook")
	}
	return factors
}

func pruneLocalIdentityStateLocked(now time.Time) {
	for id, flow := range localIdentityFlows {
		if !now.Before(flow.ExpiresAt) {
			delete(localIdentityFlows, id)
		}
	}
	for sessionID, proofs := range localIdentityProofs {
		for factor, proof := range proofs {
			if !now.Before(proof.ExpiresAt) {
				delete(proofs, factor)
			}
		}
		if len(proofs) == 0 {
			delete(localIdentityProofs, sessionID)
		}
	}
}

func saveLocalIdentityFlow(id string, flow localIdentityFlow) error {
	localIdentityMu.Lock()
	defer localIdentityMu.Unlock()
	now := time.Now()
	pruneLocalIdentityStateLocked(now)
	if len(localIdentityFlows) >= maxLocalIdentityFlows {
		return errors.New("local identity flow capacity is full")
	}
	if !flow.ExpiresAt.After(now) || flow.ExpiresAt.After(now.Add(localIdentityFlowTTL+time.Minute)) {
		return errors.New("identity broker returned an invalid flow expiry")
	}
	localIdentityFlows[id] = flow
	return nil
}

func getLocalIdentityFlow(id, fasSessionID string, client ndsClientInfo) (localIdentityFlow, error) {
	localIdentityMu.Lock()
	defer localIdentityMu.Unlock()
	pruneLocalIdentityStateLocked(time.Now())
	flow, ok := localIdentityFlows[id]
	if !ok || flow.FASSessionID != fasSessionID {
		return localIdentityFlow{}, errors.New("identity flow is missing, expired or belongs to another guest session")
	}
	if flow.ClientIP != client.IP || !strings.EqualFold(flow.ClientMAC, client.MAC) {
		delete(localIdentityFlows, id)
		return localIdentityFlow{}, errors.New("guest client changed while identity verification was pending")
	}
	return flow, nil
}

func completeLocalIdentityFlow(id, fasSessionID string, result brokerIdentityFlow) error {
	localIdentityMu.Lock()
	defer localIdentityMu.Unlock()
	now := time.Now()
	pruneLocalIdentityStateLocked(now)
	flow, ok := localIdentityFlows[id]
	if !ok || flow.FASSessionID != fasSessionID || flow.BrokerID != result.FlowID ||
		flow.Factor != result.Factor || result.Status != "verified" ||
		!validBrokerIdentitySubjectHash(result.SubjectHash) {
		return errors.New("verified identity result does not match the pending guest flow")
	}
	proofs := localIdentityProofs[fasSessionID]
	if proofs == nil {
		proofs = make(map[string]localIdentityProof)
		localIdentityProofs[fasSessionID] = proofs
	}
	proofs[flow.Factor] = localIdentityProof{
		Factor: flow.Factor, FlowID: result.FlowID, SubjectHash: result.SubjectHash,
		ClientIP: flow.ClientIP, ClientMAC: flow.ClientMAC,
		ExpiresAt: now.Add(localIdentityFlowTTL),
	}
	delete(localIdentityFlows, id)
	return nil
}

func identityProofsForSession(fasSessionID string) map[string]localIdentityProof {
	localIdentityMu.Lock()
	defer localIdentityMu.Unlock()
	pruneLocalIdentityStateLocked(time.Now())
	out := make(map[string]localIdentityProof)
	for factor, proof := range localIdentityProofs[fasSessionID] {
		out[factor] = proof
	}
	return out
}

func consumeIdentityProofs(fasSessionID string) {
	localIdentityMu.Lock()
	delete(localIdentityProofs, fasSessionID)
	for id, flow := range localIdentityFlows {
		if flow.FASSessionID == fasSessionID {
			delete(localIdentityFlows, id)
		}
	}
	localIdentityMu.Unlock()
}

func enforceRequiredIdentityFactors(fasSessionID string, client ndsClientInfo) (map[string]localIdentityProof, error) {
	proofs := identityProofsForSession(fasSessionID)
	for _, factor := range requiredIdentityFactors() {
		proof, ok := proofs[factor]
		if !ok || !validBrokerIdentitySubjectHash(proof.SubjectHash) {
			return proofs, fmt.Errorf("identity verification required: complete %s verification and retry", factor)
		}
		if proof.ClientIP != client.IP || !strings.EqualFold(proof.ClientMAC, client.MAC) {
			return proofs, errors.New("verified identity proof belongs to a different guest device")
		}
	}
	return proofs, nil
}

type identityBindingRecord struct {
	Factor       string    `json:"factor"`
	SubjectHash  string    `json:"subject_hash"`
	DeviceHash   string    `json:"device_hash"`
	FirstBoundAt time.Time `json:"first_bound_at"`
	LastVerified time.Time `json:"last_verified_at"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type identityBindingState struct {
	Version  int                     `json:"version"`
	Bindings []identityBindingRecord `json:"bindings"`
}

var identityBindingMu sync.Mutex

func identityBindingPath() string {
	return filepath.Join(dataDir, "device_identity_bindings.json")
}

func loadIdentityBindingsLocked() (identityBindingState, error) {
	data, err := os.ReadFile(identityBindingPath())
	if errors.Is(err, os.ErrNotExist) {
		return identityBindingState{Version: 1, Bindings: []identityBindingRecord{}}, nil
	}
	if err != nil {
		return identityBindingState{}, err
	}
	var state identityBindingState
	if err := json.Unmarshal(data, &state); err != nil {
		return identityBindingState{}, err
	}
	if state.Version != 1 || len(state.Bindings) > maxIdentityBindings {
		return identityBindingState{}, errors.New("identity account-binding store has an unsupported schema or size")
	}
	if state.Bindings == nil {
		state.Bindings = []identityBindingRecord{}
	}
	for _, binding := range state.Bindings {
		if (binding.Factor != "google" && binding.Factor != "facebook") ||
			!validBrokerIdentitySubjectHash(binding.SubjectHash) ||
			!validStoredDeviceHash(binding.DeviceHash) ||
			binding.FirstBoundAt.IsZero() || binding.LastVerified.IsZero() ||
			!binding.ExpiresAt.After(binding.LastVerified) {
			return identityBindingState{}, errors.New("identity account-binding store contains an invalid record")
		}
	}
	return state, nil
}

func saveIdentityBindingsLocked(state identityBindingState) error {
	if len(state.Bindings) > maxIdentityBindings {
		return errors.New("identity account-binding store is full")
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	state.Version = 1
	if state.Bindings == nil {
		state.Bindings = []identityBindingRecord{}
	}
	return writeJSONAtomic(identityBindingPath(), state, 0600)
}

func identityAccountFactors(proofs map[string]localIdentityProof) []localIdentityProof {
	out := make([]localIdentityProof, 0, 2)
	for _, factor := range []string{"google", "facebook"} {
		if proof, ok := proofs[factor]; ok {
			out = append(out, proof)
		}
	}
	return out
}

// validateIdentityAccountBindings prevents a verified provider account from
// silently moving between two previously linked device records.
func validateIdentityAccountBindings(deviceHash string, proofs map[string]localIdentityProof) error {
	if !validStoredDeviceHash(deviceHash) {
		return errors.New("device hash is invalid for account binding")
	}
	factors := identityAccountFactors(proofs)
	if len(factors) == 0 {
		return nil
	}
	identityBindingMu.Lock()
	defer identityBindingMu.Unlock()
	state, err := loadIdentityBindingsLocked()
	if err != nil {
		return fmt.Errorf("load verified account bindings: %w", err)
	}
	now := time.Now()
	for _, proof := range factors {
		for _, record := range state.Bindings {
			if record.Factor == proof.Factor && record.SubjectHash == proof.SubjectHash &&
				now.Before(record.ExpiresAt) && record.DeviceHash != deviceHash {
				return errors.New("verified account is already bound to a different saved device")
			}
		}
	}
	return nil
}

func commitIdentityAccountBindings(deviceHash string, proofs map[string]localIdentityProof) error {
	factors := identityAccountFactors(proofs)
	if len(factors) == 0 {
		return nil
	}
	if !validStoredDeviceHash(deviceHash) {
		return errors.New("device hash is invalid for account binding")
	}
	identityBindingMu.Lock()
	defer identityBindingMu.Unlock()
	state, err := loadIdentityBindingsLocked()
	if err != nil {
		return fmt.Errorf("load verified account bindings: %w", err)
	}
	now := time.Now().UTC()
	retained := make([]identityBindingRecord, 0, len(state.Bindings)+len(factors))
	for _, record := range state.Bindings {
		if !now.Before(record.ExpiresAt) {
			continue
		}
		retained = append(retained, record)
	}
	state.Bindings = retained
	for _, proof := range factors {
		found := false
		for i := range state.Bindings {
			record := &state.Bindings[i]
			if record.Factor != proof.Factor || record.SubjectHash != proof.SubjectHash {
				continue
			}
			if record.DeviceHash != deviceHash {
				return errors.New("verified account is already bound to a different saved device")
			}
			record.LastVerified = now
			record.ExpiresAt = now.Add(identityBindingTTL)
			found = true
			break
		}
		if !found {
			state.Bindings = append(state.Bindings, identityBindingRecord{
				Factor: proof.Factor, SubjectHash: proof.SubjectHash, DeviceHash: deviceHash,
				FirstBoundAt: now, LastVerified: now, ExpiresAt: now.Add(identityBindingTTL),
			})
		}
	}
	return saveIdentityBindingsLocked(state)
}

type identityPortalRequest struct {
	FASSessionID   string `json:"fas_session"`
	Factor         string `json:"factor,omitempty"`
	Phone          string `json:"phone,omitempty"`
	FlowID         string `json:"flow_id,omitempty"`
	Code           string `json:"code,omitempty"`
	ProviderConsent bool  `json:"provider_consent,omitempty"`
}

func decodeIdentityPortalRequest(w http.ResponseWriter, r *http.Request, target *identityPortalRequest) bool {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, `{"error":"POST required"}`, http.StatusMethodNotAllowed)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		http.Error(w, `{"error":"Invalid identity request"}`, http.StatusBadRequest)
		return false
	}
	target.FASSessionID = strings.TrimSpace(target.FASSessionID)
	if target.FASSessionID == "" {
		http.Error(w, `{"error":"Reconnect to the guest Wi-Fi portal before verifying identity"}`, http.StatusUnauthorized)
		return false
	}
	return true
}

func openLinkIdentityBrokerClient() (*paymentBrokerClient, error) {
	return loadPaymentBrokerClient()
}

func identityStartHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	var request identityPortalRequest
	if !decodeIdentityPortalRequest(w, r, &request) {
		return
	}
	if !identityRiskHybridEnabled() {
		http.Error(w, `{"error":"Select Risk-based Hybrid in the administrator settings before enabling optional identity verification"}`, http.StatusConflict)
		return
	}
	option := map[string]string{"sms": "identity_sms_otp_enabled", "google": "identity_google_account_enabled", "facebook": "identity_facebook_account_enabled"}[request.Factor]
	if option == "" || !identityFeatureEnabled(option) {
		http.Error(w, `{"error":"This identity verification factor is disabled by the hotspot administrator"}`, http.StatusForbidden)
		return
	}
	if !request.ProviderConsent {
		http.Error(w, `{"error":"Explicit consent is required before sending a phone number or redirecting to an external account provider"}`, http.StatusForbidden)
		return
	}
	session, client, err := resolveOpenLinkFASSession(request.FASSessionID, r.RemoteAddr)
	if err != nil || session.RHID == "" {
		http.Error(w, `{"error":"FAS session is missing, expired, or no longer valid"}`, http.StatusUnauthorized)
		return
	}
	if request.Factor == "google" || request.Factor == "facebook" {
		if gardenErr := identityOAuthWalledGardenReady(); gardenErr != nil {
			_ = recordIdentityReviewUnavailable("voucher", "", client.MAC, client.IP)
			log.Printf("OAuth identity sign-in is not reachable from the preauthenticated network: %v", gardenErr)
			http.Error(w, `{"error":"Google/Facebook sign-in is not ready on this hotspot. The operator must configure the OpenNDS OAuth walled garden and dnsmasq nftset support."}`, http.StatusServiceUnavailable)
			return
		}
	}
	broker, err := openLinkIdentityBrokerClient()
	if err != nil {
		_ = recordIdentityReviewUnavailable("voucher", "", client.MAC, client.IP)
		http.Error(w, `{"error":"Hosted identity verification is not configured"}`, http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 14*time.Second)
	defer cancel()
	flow, err := broker.createIdentityFlow(ctx, request.Factor, request.Phone, client.IP)
	if err != nil {
		_ = recordIdentityReviewUnavailable("voucher", "", client.MAC, client.IP)
		http.Error(w, `{"error":"Could not start identity verification. Check provider configuration or try again later."}`, http.StatusBadGateway)
		return
	}
	local := localIdentityFlow{
		BrokerID: flow.FlowID, Factor: flow.Factor, FASSessionID: request.FASSessionID,
		ClientIP: client.IP, ClientMAC: client.MAC, ExpiresAt: flow.ExpiresAt,
	}
	if err := saveLocalIdentityFlow(flow.FlowID, local); err != nil {
		_ = recordIdentityReviewUnavailable("voucher", "", client.MAC, client.IP)
		http.Error(w, `{"error":"Identity verification capacity is full; try again later"}`, http.StatusServiceUnavailable)
		return
	}
	_ = json.NewEncoder(w).Encode(flow)
}

func identityFlowStatusHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	var request identityPortalRequest
	if !decodeIdentityPortalRequest(w, r, &request) {
		return
	}
	request.FlowID = strings.TrimSpace(request.FlowID)
	if !validBrokerIdentityFlowID(request.FlowID) {
		http.Error(w, `{"error":"Identity flow ID is invalid"}`, http.StatusBadRequest)
		return
	}
	_, client, err := resolveOpenLinkFASSession(request.FASSessionID, r.RemoteAddr)
	if err != nil {
		http.Error(w, `{"error":"FAS session is missing, expired, or no longer valid"}`, http.StatusUnauthorized)
		return
	}
	local, err := getLocalIdentityFlow(request.FlowID, request.FASSessionID, client)
	if err != nil {
		for _, proof := range identityProofsForSession(request.FASSessionID) {
			if proof.FlowID == request.FlowID && proof.ClientIP == client.IP && strings.EqualFold(proof.ClientMAC, client.MAC) {
				_ = json.NewEncoder(w).Encode(map[string]string{"factor": proof.Factor, "status": "verified"})
				return
			}
		}
		http.Error(w, `{"error":"Identity flow is expired or belongs to another guest session"}`, http.StatusConflict)
		return
	}
	broker, err := openLinkIdentityBrokerClient()
	if err != nil {
		_ = recordIdentityReviewUnavailable("voucher", "", client.MAC, client.IP)
		http.Error(w, `{"error":"Hosted identity verification is unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	result, err := broker.identityFlow(ctx, local.BrokerID)
	if err != nil {
		_ = recordIdentityReviewUnavailable("voucher", "", client.MAC, client.IP)
		http.Error(w, `{"error":"Could not read identity verification status"}`, http.StatusBadGateway)
		return
	}
	if result.Status == "failed" {
		_ = recordIdentityReviewUnavailable("voucher", "", client.MAC, client.IP)
	}
	if result.Status == "verified" {
		if err := completeLocalIdentityFlow(request.FlowID, request.FASSessionID, result); err != nil {
			_ = recordIdentityReviewUnavailable("voucher", "", client.MAC, client.IP)
			http.Error(w, `{"error":"Verified identity result could not be attached to this guest session"}`, http.StatusConflict)
			return
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"factor": result.Factor, "status": result.Status})
}

func identitySMSVerifyHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	var request identityPortalRequest
	if !decodeIdentityPortalRequest(w, r, &request) {
		return
	}
	request.FlowID = strings.TrimSpace(request.FlowID)
	if !validBrokerIdentityFlowID(request.FlowID) {
		http.Error(w, `{"error":"Identity flow ID is invalid"}`, http.StatusBadRequest)
		return
	}
	_, client, err := resolveOpenLinkFASSession(request.FASSessionID, r.RemoteAddr)
	if err != nil {
		http.Error(w, `{"error":"FAS session is missing, expired, or no longer valid"}`, http.StatusUnauthorized)
		return
	}
	local, err := getLocalIdentityFlow(request.FlowID, request.FASSessionID, client)
	if err != nil {
		for _, proof := range identityProofsForSession(request.FASSessionID) {
			if proof.Factor == "sms" && proof.FlowID == request.FlowID &&
				proof.ClientIP == client.IP && strings.EqualFold(proof.ClientMAC, client.MAC) {
				_ = json.NewEncoder(w).Encode(map[string]string{"factor": "sms", "status": "verified"})
				return
			}
		}
		http.Error(w, `{"error":"SMS verification flow is expired or invalid"}`, http.StatusConflict)
		return
	}
	if local.Factor != "sms" {
		http.Error(w, `{"error":"SMS verification flow is expired or invalid"}`, http.StatusConflict)
		return
	}
	broker, err := openLinkIdentityBrokerClient()
	if err != nil {
		_ = recordIdentityReviewUnavailable("voucher", "", client.MAC, client.IP)
		http.Error(w, `{"error":"Hosted identity verification is unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	result, err := broker.checkIdentitySMS(ctx, local.BrokerID, request.Code)
	if err != nil {
		status, statusErr := broker.identityFlow(ctx, local.BrokerID)
		if statusErr != nil || status.Status == "failed" {
			_ = recordIdentityReviewUnavailable("voucher", "", client.MAC, client.IP)
		}
		http.Error(w, `{"error":"SMS code was not accepted. Check the code or request a new one."}`, http.StatusBadRequest)
		return
	}
	if err := completeLocalIdentityFlow(request.FlowID, request.FASSessionID, result); err != nil {
		_ = recordIdentityReviewUnavailable("voucher", "", client.MAC, client.IP)
		http.Error(w, `{"error":"Verified SMS result could not be attached to this guest session"}`, http.StatusConflict)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"factor": "sms", "status": "verified"})
}

func identityReturnPageHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	_, _ = io.WriteString(w, "<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>Identity verification</title><body style=\"font-family:system-ui;max-width:34rem;margin:10vh auto;padding:1rem\"><h1>Verification step finished</h1><p>Return to the OpenLink Wi-Fi sign-in page. It will verify the result with the secure broker.</p><script>try{if(window.opener){window.opener.postMessage({type:'openlink-identity-return'},window.location.origin);window.close();}}catch(e){}</script></body></html>")
}

// Identity signal storage contains only short-lived keyed digests. It never
// persists raw DHCP option data or raw browser characteristics.
type identitySignalRecord struct {
	MAC       string    `json:"mac"`
	Factor    string    `json:"factor"`
	Digest    string    `json:"digest"`
	UpdatedAt time.Time `json:"updated_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type identitySignalState struct {
	Version int                    `json:"version"`
	Signals []identitySignalRecord `json:"signals"`
}

var identitySignalMu sync.Mutex

type pendingDHCPSignal struct {
	MAC       string
	IP        string
	Canonical string
	SeenAt    time.Time
	ExpiresAt time.Time
}

var pendingDHCPSignals = make(map[string]pendingDHCPSignal)

func pendingDHCPSignalKey(mac, ip string) string {
	return mac + "|" + ip
}

// prunePendingDHCPSignalsLocked is called only while identitySignalMu is held.
func prunePendingDHCPSignalsLocked(now time.Time) {
	for key, signal := range pendingDHCPSignals {
		if !now.Before(signal.ExpiresAt) {
			delete(pendingDHCPSignals, key)
		}
	}
}

func recordPendingDHCPSignal(clientMAC, clientIP, vendorClass, userClass, requestedOptions string) error {
	mac, err := canonicalOpenLinkClientMAC(clientMAC)
	if err != nil {
		return err
	}
	ip := net.ParseIP(strings.TrimSpace(clientIP))
	if ip == nil || ip.To4() == nil {
		return errors.New("pending DHCP signal IP is invalid")
	}
	vendorClass = boundedSignalField(vendorClass, 160)
	userClass = boundedSignalField(userClass, 160)
	requestedOptions = boundedSignalField(requestedOptions, 256)
	if vendorClass == "" && userClass == "" && requestedOptions == "" {
		return errors.New("pending DHCP signal is empty")
	}
	canonical := strings.Join([]string{vendorClass, userClass, requestedOptions}, "|")
	now := time.Now().UTC()
	key := pendingDHCPSignalKey(mac, ip.To4().String())

	identitySignalMu.Lock()
	defer identitySignalMu.Unlock()
	prunePendingDHCPSignalsLocked(now)
	if _, exists := pendingDHCPSignals[key]; !exists && len(pendingDHCPSignals) >= maxPendingDHCPSignals {
		oldestKey := ""
		var oldest time.Time
		for candidate, signal := range pendingDHCPSignals {
			if oldestKey == "" || signal.SeenAt.Before(oldest) {
				oldestKey, oldest = candidate, signal.SeenAt
			}
		}
		if oldestKey != "" {
			delete(pendingDHCPSignals, oldestKey)
		}
	}
	pendingDHCPSignals[key] = pendingDHCPSignal{
		MAC: mac, IP: ip.To4().String(), Canonical: canonical,
		SeenAt: now, ExpiresAt: now.Add(pendingDHCPSignalTTL),
	}
	return nil
}

// commitPendingDHCPSignal is called only after the guest has explicitly
// consented in the captive portal. Raw DHCP option strings are removed from
// RAM before the keyed digest is persisted.
func commitPendingDHCPSignal(clientMAC, clientIP string) (bool, error) {
	mac, err := canonicalOpenLinkClientMAC(clientMAC)
	if err != nil {
		return false, err
	}
	ip := net.ParseIP(strings.TrimSpace(clientIP))
	if ip == nil || ip.To4() == nil {
		return false, errors.New("pending DHCP signal IP is invalid")
	}
	key := pendingDHCPSignalKey(mac, ip.To4().String())
	now := time.Now().UTC()

	identitySignalMu.Lock()
	prunePendingDHCPSignalsLocked(now)
	pending, ok := pendingDHCPSignals[key]
	if ok {
		delete(pendingDHCPSignals, key)
	}
	identitySignalMu.Unlock()
	if !ok {
		return false, nil
	}
	if err := recordIdentitySignal("dhcp", pending.MAC, pending.IP, pending.Canonical); err != nil {
		return true, err
	}
	return true, nil
}

func identitySignalPath() string {
	return filepath.Join(dataDir, "device_identity_signals.json")
}

func identitySignalKey() ([]byte, error) {
	path := identitySignalCredentialKeyPath
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 ||
		info.Mode().Perm()&0077 != 0 || info.Size() != 32 {
		return nil, errors.New("OpenLink credential key is unavailable for private identity-signal hashing")
	}
	key, err := os.ReadFile(path)
	if err != nil || len(key) != 32 {
		return nil, errors.New("OpenLink credential key could not be read")
	}
	return key, nil
}

func keyedIdentitySignalDigest(factor, canonical string) (string, error) {
	key, err := identitySignalKey()
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("openlink-identity-signal-v1\n" + factor + "\n" + canonical))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func recordIdentitySignal(factor, clientMAC, clientIP, canonical string) error {
	mac, err := canonicalOpenLinkClientMAC(clientMAC)
	if err != nil {
		return err
	}
	digest, err := keyedIdentitySignalDigest(factor, canonical)
	if err != nil {
		return err
	}
	identitySignalMu.Lock()
	defer identitySignalMu.Unlock()
	data, readErr := os.ReadFile(identitySignalPath())
	state := identitySignalState{Version: 1, Signals: []identitySignalRecord{}}
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return readErr
	}
	if readErr == nil {
		if err := json.Unmarshal(data, &state); err != nil || state.Version != 1 || len(state.Signals) > maxIdentitySignals {
			return errors.New("identity signal store is invalid")
		}
		if state.Signals == nil {
			state.Signals = []identitySignalRecord{}
		}
	}
	now := time.Now().UTC()
	retained := make([]identitySignalRecord, 0, len(state.Signals)+1)
	changed := false
	for _, old := range state.Signals {
		if !now.Before(old.ExpiresAt) {
			continue
		}
		if old.Factor == factor && old.MAC == mac {
			if old.Digest != digest {
				changed = true
			}
			continue
		}
		retained = append(retained, old)
	}
	state.Signals = retained
	state.Signals = append(state.Signals, identitySignalRecord{
		MAC: mac, Factor: factor, Digest: digest,
		UpdatedAt: now, ExpiresAt: now.Add(identitySignalTTL),
	})
	if len(state.Signals) > maxIdentitySignals {
		// Preserve the most recent signals and discard only the oldest weak signals.
		for len(state.Signals) > maxIdentitySignals {
			oldest := 0
			for i := 1; i < len(state.Signals); i++ {
				if state.Signals[i].UpdatedAt.Before(state.Signals[oldest].UpdatedAt) {
					oldest = i
				}
			}
			state.Signals = append(state.Signals[:oldest], state.Signals[oldest+1:]...)
		}
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	if err := writeJSONAtomic(identitySignalPath(), state, 0600); err != nil {
		return err
	}
	if changed {
		return errors.New("weak identity signal differs from its recent saved value")
	}
	_ = clientIP // IP is validated by the caller and intentionally not stored.
	return nil
}

type browserIdentitySignalRequest struct {
	FASSessionID string `json:"fas_session"`
	Consent      bool   `json:"consent"`
	Browser      string `json:"browser"`
	Platform     string `json:"platform"`
	Language     string `json:"language"`
	ScreenClass  string `json:"screen_class"`
	CPUClass     string `json:"cpu_class"`
}

func validSignalChoice(value string, allowed ...string) bool {
	for _, choice := range allowed {
		if value == choice {
			return true
		}
	}
	return false
}

func browserIdentitySignalHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, `{"error":"POST required"}`, http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	var request browserIdentitySignalRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || decoder.Decode(&struct{}{}) != io.EOF ||
		!request.Consent || strings.TrimSpace(request.FASSessionID) == "" {
		http.Error(w, `{"error":"Explicit consent and a valid FAS session are required"}`, http.StatusBadRequest)
		return
	}
	browserEnabled := identityFeatureEnabled("identity_browser_fingerprint_enabled")
	dhcpEnabled := identityFeatureEnabled("identity_dhcp_fingerprint_enabled")
	if !identityRiskHybridEnabled() || (!browserEnabled && !dhcpEnabled) {
		http.Error(w, `{"error":"Consent-based weak identity signals are disabled"}`, http.StatusForbidden)
		return
	}
	_, client, err := resolveOpenLinkFASSession(request.FASSessionID, r.RemoteAddr)
	if err != nil {
		http.Error(w, `{"error":"FAS session is missing, expired, or no longer valid"}`, http.StatusUnauthorized)
		return
	}

	browserStatus := "disabled"
	if browserEnabled {
		if !validSignalChoice(request.Browser, "chromium", "firefox", "safari", "other") ||
			!validSignalChoice(request.Platform, "android", "ios", "windows", "macos", "linux", "other") ||
			!validSignalChoice(request.Language, "bn", "en", "other") ||
			!validSignalChoice(request.ScreenClass, "small", "medium", "large") ||
			!validSignalChoice(request.CPUClass, "low", "medium", "high", "unknown") {
			http.Error(w, `{"error":"Browser signal fields are outside the supported coarse categories"}`, http.StatusBadRequest)
			return
		}
		canonical := strings.Join([]string{
			request.Browser, request.Platform, request.Language, request.ScreenClass, request.CPUClass,
		}, "|")
		if err := recordIdentitySignal("browser", client.MAC, client.IP, canonical); err != nil {
			if strings.Contains(err.Error(), "differs") {
				_ = recordIdentityReviewEvent("voucher", "conflicting_signals", "consented-browser-signal", client.MAC, client.IP)
				browserStatus = "changed_review"
			} else {
				_ = recordIdentityReviewUnavailable("voucher", "consented-browser-signal", client.MAC, client.IP)
				browserStatus = "unavailable"
			}
		} else {
			browserStatus = "recorded"
		}
	} else if request.Browser != "" || request.Platform != "" || request.Language != "" ||
		request.ScreenClass != "" || request.CPUClass != "" {
		http.Error(w, `{"error":"Browser attributes were supplied while browser signals are disabled"}`, http.StatusBadRequest)
		return
	}

	dhcpStatus := "disabled"
	if dhcpEnabled {
		available, commitErr := commitPendingDHCPSignal(client.MAC, client.IP)
		switch {
		case commitErr != nil && strings.Contains(commitErr.Error(), "differs"):
			_ = recordIdentityReviewEvent("voucher", "conflicting_signals", "", client.MAC, client.IP)
			dhcpStatus = "changed_review"
		case commitErr != nil:
			_ = recordIdentityReviewUnavailable("voucher", "", client.MAC, client.IP)
			dhcpStatus = "unavailable"
		case available:
			dhcpStatus = "recorded"
		default:
			dhcpStatus = "not_available"
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "recorded", "strength": "weak",
		"browser_signal": browserStatus, "dhcp_signal": dhcpStatus,
	})
}

func isLoopbackIdentityHookRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func dhcpIdentityEventHandler(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackIdentityHookRequest(r) {
		http.Error(w, "loopback only", http.StatusForbidden)
		return
	}
	if !identityRiskHybridEnabled() || !identityFeatureEnabled("identity_dhcp_fingerprint_enabled") {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid DHCP identity event", http.StatusBadRequest)
		return
	}
	action := r.PostFormValue("action")
	if action != "add" && action != "old" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	mac, err := canonicalOpenLinkClientMAC(r.PostFormValue("mac"))
	ip := net.ParseIP(strings.TrimSpace(r.PostFormValue("ip")))
	if err != nil || ip == nil || ip.To4() == nil {
		http.Error(w, "invalid DHCP client identity", http.StatusBadRequest)
		return
	}
	iface := strings.TrimSpace(r.PostFormValue("interface"))
	expectedInterface, _ := exec.Command("uci", "-q", "get", "openlink.settings.interface").Output()
	if iface == "" || iface != strings.TrimSpace(string(expectedInterface)) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	err = recordPendingDHCPSignal(
		mac, ip.To4().String(),
		r.PostFormValue("vendor_class"),
		r.PostFormValue("user_class"),
		r.PostFormValue("requested_options"),
	)
	if err != nil {
		// This hook must never interfere with DHCP or persist personal signal
		// data before the guest has seen and accepted the portal notice.
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func boundedSignalField(value string, max int) string {
	value = strings.TrimSpace(value)
	if len(value) > max {
		value = value[:max]
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	return value
}
