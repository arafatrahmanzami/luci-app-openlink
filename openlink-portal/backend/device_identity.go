package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"sort"
	"strings"
)

// canonicalOpenLinkClientMAC accepts only a six-byte unicast MAC reported by
// OpenNDS. A MAC is a network identifier, not a cryptographically immutable
// hardware identity; private/randomized MACs and spoofing remain possible.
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

// openLinkDeviceHashForMAC returns a stable hash of the MAC resolved from the
// OpenNDS session. It first reuses an existing hash already associated with
// that MAC so voucher records created by the previous browser-ID implementation
// continue to match after this migration.
func openLinkDeviceHashForMAC(value string) (string, string, error) {
	mac, err := canonicalOpenLinkClientMAC(value)
	if err != nil {
		return "", "", err
	}

	candidates := make([]string, 0, 4)
	vouchers, voucherErr := getVouchers()
	if voucherErr == nil {
		for _, voucher := range vouchers {
			for _, binding := range voucher.DeviceBindings {
				if strings.EqualFold(binding.MAC, mac) && validStoredDeviceHash(binding.DeviceHash) {
					candidates = append(candidates, binding.DeviceHash)
				}
			}
		}
	}
	dataMutex.RLock()
	for _, claim := range freeTrialClaimsCache {
		if strings.EqualFold(claim.MAC, mac) && validStoredDeviceHash(claim.DeviceHash) {
			candidates = append(candidates, claim.DeviceHash)
		}
	}
	for _, claim := range providerPassClaimsCache {
		if strings.EqualFold(claim.MAC, mac) && validStoredDeviceHash(claim.DeviceHash) {
			candidates = append(candidates, claim.DeviceHash)
		}
	}
	dataMutex.RUnlock()

	if len(candidates) > 0 {
		sort.Strings(candidates)
		return candidates[0], mac, nil
	}
	return hashOpenLinkClientMAC(mac), mac, nil
}

// openLinkDeviceHashForVoucherMAC is voucher-specific because historical
// vouchers may have been redeemed from different browser profiles before this
// MAC-based identity migration. Reuse the hash already bound to this voucher
// and MAC; otherwise use the new deterministic MAC-derived hash.
func openLinkDeviceHashForVoucherMAC(voucherCode, value string) (string, string, error) {
	mac, err := canonicalOpenLinkClientMAC(value)
	if err != nil {
		return "", "", err
	}
	voucher, err := getVoucherByCode(voucherCode)
	if err == nil {
		for _, binding := range voucher.DeviceBindings {
			if strings.EqualFold(binding.MAC, mac) && validStoredDeviceHash(binding.DeviceHash) {
				return binding.DeviceHash, mac, nil
			}
		}
	}
	return hashOpenLinkClientMAC(mac), mac, nil
}
