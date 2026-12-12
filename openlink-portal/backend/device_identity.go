package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"os/exec"
	"strings"
)

// Device identity modes intentionally preserve the original browser behavior
// unless the operator explicitly chooses another policy.
const (
	deviceIdentityBrowser    = "browser"
	deviceIdentityMAC        = "mac"
	deviceIdentityHybrid     = "hybrid"
	deviceIdentityRiskHybrid = "risk_hybrid"
)

var openLinkDeviceIdentityModeReader = readOpenLinkDeviceIdentityMode

func readOpenLinkDeviceIdentityMode() (string, error) {
	output, err := exec.Command("uci", "-q", "get", "openlink.settings.device_identity_mode").Output()
	if err != nil {
		// Firmware upgraded from a package without this option keeps the
		// original browser-only behavior.
		return deviceIdentityBrowser, nil
	}
	mode := strings.TrimSpace(string(output))
	if mode == "" {
		mode = deviceIdentityBrowser
	}
	switch mode {
	case deviceIdentityBrowser, deviceIdentityMAC, deviceIdentityHybrid, deviceIdentityRiskHybrid:
		return mode, nil
	default:
		return "", errors.New("OpenLink device identity mode is invalid")
	}
}

func browserDeviceIdentityHash(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) != 64 {
		return "", errors.New("browser device identifier is missing or invalid")
	}
	if _, err := hex.DecodeString(value); err != nil {
		return "", errors.New("browser device identifier is invalid")
	}
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:]), nil
}

// canonicalOpenLinkClientMAC accepts only a six-byte unicast MAC reported by
// OpenNDS. A MAC is a network identifier, not immutable hardware attestation;
// private/randomized MACs and spoofing remain possible.
func canonicalOpenLinkClientMAC(value string) (string, error) {
	mac, err := net.ParseMAC(strings.TrimSpace(value))
	if err != nil || len(mac) != 6 {
		return "", errors.New("OpenNDS did not provide a valid six-byte client MAC")
	}
	allZero := true
	for _, b := range mac {
		if b != 0 {
			allZero = false
			break
		}
	}
	if allZero || mac[0]&1 != 0 {
		return "", errors.New("OpenNDS client MAC must be a non-zero unicast address")
	}
	return strings.ToLower(mac.String()), nil
}

func hashOpenLinkClientMAC(canonicalMAC string) string {
	sum := sha256.Sum256([]byte("openlink-client-mac-v1:" + canonicalMAC))
	return hex.EncodeToString(sum[:])
}

func validStoredDeviceHash(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func uniqueDeviceHash(values []string) (string, error) {
	unique := make(map[string]struct{}, len(values))
	for _, value := range values {
		if validStoredDeviceHash(value) {
			unique[value] = struct{}{}
		}
	}
	if len(unique) > 1 {
		return "", errors.New("device identity aliases match multiple existing records; refusing to merge them automatically")
	}
	for value := range unique {
		return value, nil
	}
	return "", nil
}

func voucherContainsDeviceHash(voucher Voucher, hash string) bool {
	if !validStoredDeviceHash(hash) {
		return false
	}
	for _, existing := range voucher.DeviceHashes {
		if existing == hash {
			return true
		}
	}
	for _, binding := range voucher.DeviceBindings {
		if binding.DeviceHash == hash {
			return true
		}
	}
	return false
}

func voucherHashesForMAC(voucher Voucher, mac string) []string {
	var matches []string
	if mac == "" {
		return matches
	}
	for _, binding := range voucher.DeviceBindings {
		if strings.EqualFold(binding.MAC, mac) && validStoredDeviceHash(binding.DeviceHash) {
			matches = append(matches, binding.DeviceHash)
		}
	}
	return matches
}

func accessClaimHashesForMAC(mac string) []string {
	var matches []string
	if mac == "" {
		return matches
	}
	dataMutex.RLock()
	defer dataMutex.RUnlock()
	for _, claim := range freeTrialClaimsCache {
		if strings.EqualFold(claim.MAC, mac) && validStoredDeviceHash(claim.DeviceHash) {
			matches = append(matches, claim.DeviceHash)
		}
	}
	for _, claim := range providerPassClaimsCache {
		if strings.EqualFold(claim.MAC, mac) && validStoredDeviceHash(claim.DeviceHash) {
			matches = append(matches, claim.DeviceHash)
		}
	}
	return matches
}

func accessClaimContainsBrowserHash(hash string) bool {
	if !validStoredDeviceHash(hash) {
		return false
	}
	dataMutex.RLock()
	defer dataMutex.RUnlock()
	for _, claim := range freeTrialClaimsCache {
		if claim.DeviceHash == hash {
			return true
		}
	}
	for _, claim := range providerPassClaimsCache {
		if claim.DeviceHash == hash {
			return true
		}
	}
	return false
}

// The logical identity is shared across voucher, Free Trial and Provider Pass
// records. A known alias in one feature must therefore be reusable by another.
func openLinkDeviceHashesForMAC(mac string, currentVoucher *Voucher) []string {
	if mac == "" {
		return nil
	}
	matches := accessClaimHashesForMAC(mac)
	if currentVoucher != nil {
		matches = append(matches, voucherHashesForMAC(*currentVoucher, mac)...)
	}
	vouchers, err := getVouchers()
	if err == nil {
		for _, voucher := range vouchers {
			matches = append(matches, voucherHashesForMAC(voucher, mac)...)
		}
	}
	return matches
}

func openLinkDeviceHashKnown(hash string) bool {
	if !validStoredDeviceHash(hash) {
		return false
	}
	if accessClaimContainsBrowserHash(hash) {
		return true
	}
	vouchers, err := getVouchers()
	if err != nil {
		return false
	}
	for _, voucher := range vouchers {
		if voucherContainsDeviceHash(voucher, hash) {
			return true
		}
	}
	return false
}

func deviceIdentityHTTPStatus(err error) int {
	if err == nil {
		return 401
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "device identity mode is invalid"):
		return 500
	case strings.Contains(message, "aliases match multiple existing records"),
		strings.Contains(message, "refer to different saved"):
		return 409
	case strings.Contains(message, "identity is required"),
		strings.Contains(message, "neither browser nor opends"),
		strings.Contains(message, "required in mac-only mode"):
		return 400
	default:
		return 401
	}
}

// resolveVoucherDeviceIdentity links the submitted browser identifier and the
// MAC verified by OpenNDS to the logical identity already stored on a voucher.
// In hybrid mode either stable alias can recover the same record. If they
// point to different records, the request fails closed rather than merging.
func resolveVoucherDeviceIdentity(browserID, clientMAC string, voucher Voucher, mode string) (string, string, error) {
	browserHash, browserErr := browserDeviceIdentityHash(browserID)
	if browserErr != nil {
		browserHash = ""
	}
	mac := ""
	if strings.TrimSpace(clientMAC) != "" {
		if canonical, err := canonicalOpenLinkClientMAC(clientMAC); err == nil {
			mac = canonical
		}
	}
	if mode == deviceIdentityBrowser {
		if browserHash == "" {
			return "", "", errors.New("browser identity is required in Browser-only mode")
		}
		return browserHash, mac, nil
	}
	macMatches, err := uniqueDeviceHash(openLinkDeviceHashesForMAC(mac, &voucher))
	if err != nil {
		return "", "", err
	}
	browserKnown := browserHash != "" && (voucherContainsDeviceHash(voucher, browserHash) || openLinkDeviceHashKnown(browserHash))

	switch mode {
	case deviceIdentityMAC:
		if mac == "" {
			return "", "", errors.New("OpenNDS client MAC is required in MAC-only mode")
		}
		if macMatches != "" {
			return macMatches, mac, nil
		}
		return hashOpenLinkClientMAC(mac), mac, nil
	case deviceIdentityHybrid, deviceIdentityRiskHybrid:
		if browserHash == "" && mac == "" {
			return "", "", errors.New("neither browser nor OpenNDS MAC identity is available")
		}
		if browserKnown && macMatches != "" && browserHash != macMatches {
			return "", "", errors.New("browser and MAC identities refer to different saved voucher devices")
		}
		if macMatches != "" {
			return macMatches, mac, nil
		}
		if browserHash != "" {
			if browserKnown && mac != "" {
				if err := backfillAccessClaimMAC(browserHash, mac); err != nil {
					return "", "", errors.New("could not persist the hybrid device identity link")
				}
			}
			return browserHash, mac, nil
		}
		return hashOpenLinkClientMAC(mac), mac, nil
	default:
		return "", "", errors.New("unsupported OpenLink device identity mode")
	}
}

// backfillAccessClaimMAC upgrades a legacy browser-only access claim when
// the same browser identity is seen after Hybrid mode is enabled. Older
// unlimited Free Trial/Provider Pass claims did not always persist a MAC;
// attaching the OpenNDS-observed MAC here lets later storage resets recover
// the existing claim instead of silently granting a second one.
func backfillAccessClaimMAC(deviceHash, mac string) error {
	if !validStoredDeviceHash(deviceHash) || mac == "" {
		return nil
	}
	dataMutex.Lock()
	defer dataMutex.Unlock()

	updatedFreeTrials := append([]FreeTrialClaim(nil), freeTrialClaimsCache...)
	freeChanged := false
	for i := range updatedFreeTrials {
		if updatedFreeTrials[i].DeviceHash != deviceHash || updatedFreeTrials[i].MAC == mac {
			continue
		}
		updatedFreeTrials[i].MAC = mac
		freeChanged = true
	}
	if freeChanged {
		old := freeTrialClaimsCache
		freeTrialClaimsCache = updatedFreeTrials
		if err := saveFreeTrialClaimsLocked(); err != nil {
			freeTrialClaimsCache = old
			return err
		}
	}

	updatedProviderPasses := append([]ProviderPassClaim(nil), providerPassClaimsCache...)
	providerChanged := false
	for i := range updatedProviderPasses {
		if updatedProviderPasses[i].DeviceHash != deviceHash || updatedProviderPasses[i].MAC == mac {
			continue
		}
		updatedProviderPasses[i].MAC = mac
		providerChanged = true
	}
	if providerChanged {
		old := providerPassClaimsCache
		providerPassClaimsCache = updatedProviderPasses
		if err := saveProviderPassClaimsLocked(); err != nil {
			providerPassClaimsCache = old
			return err
		}
	}
	return nil
}

// resolveAccessDeviceIdentity uses the same alias rules for Free Trial and
// Provider Pass claims. A MAC match can recover a record after browser storage
// is cleared; a browser match can recover it after a MAC randomization change.
func resolveAccessDeviceIdentity(browserID, clientMAC, mode string) (string, string, error) {
	browserHash, browserErr := browserDeviceIdentityHash(browserID)
	if browserErr != nil {
		browserHash = ""
	}
	mac := ""
	if strings.TrimSpace(clientMAC) != "" {
		if canonical, err := canonicalOpenLinkClientMAC(clientMAC); err == nil {
			mac = canonical
		}
	}
	if mode == deviceIdentityBrowser {
		if browserHash == "" {
			return "", "", errors.New("browser identity is required in Browser-only mode")
		}
		return browserHash, mac, nil
	}
	macMatches, err := uniqueDeviceHash(openLinkDeviceHashesForMAC(mac, nil))
	if err != nil {
		return "", "", err
	}
	browserKnown := openLinkDeviceHashKnown(browserHash)

	switch mode {
	case deviceIdentityMAC:
		if mac == "" {
			return "", "", errors.New("OpenNDS client MAC is required in MAC-only mode")
		}
		if macMatches != "" {
			return macMatches, mac, nil
		}
		return hashOpenLinkClientMAC(mac), mac, nil
	case deviceIdentityHybrid, deviceIdentityRiskHybrid:
		if browserHash == "" && mac == "" {
			return "", "", errors.New("neither browser nor OpenNDS MAC identity is available")
		}
		if browserKnown && macMatches != "" && browserHash != macMatches {
			return "", "", errors.New("browser and MAC identities refer to different saved access claims")
		}
		if macMatches != "" {
			return macMatches, mac, nil
		}
		if browserHash != "" {
			if browserKnown && mac != "" {
				if err := backfillAccessClaimMAC(browserHash, mac); err != nil {
					return "", "", errors.New("could not persist the hybrid device identity link")
				}
			}
			return browserHash, mac, nil
		}
		return hashOpenLinkClientMAC(mac), mac, nil
	default:
		return "", "", errors.New("unsupported OpenLink device identity mode")
	}
}

func openLinkDeviceHashForVoucherIdentity(browserID, clientMAC, voucherCode string) (string, string, error) {
	mode, err := openLinkDeviceIdentityModeReader()
	if err != nil {
		return "", "", err
	}
	voucher, err := getVoucherByCode(voucherCode)
	if err != nil {
		return "", "", err
	}
	return resolveVoucherDeviceIdentity(browserID, clientMAC, *voucher, mode)
}

func openLinkDeviceHashForAccessIdentity(browserID, clientMAC string) (string, string, error) {
	mode, err := openLinkDeviceIdentityModeReader()
	if err != nil {
		return "", "", err
	}
	return resolveAccessDeviceIdentity(browserID, clientMAC, mode)
}
