package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

var errFreeTrialAlreadyClaimed = errors.New("free trial already claimed on this browser")

// FreeTrialClaim stores only the server-side browser identity hash and claim
// time. It deliberately contains no raw browser ID, IP, MAC, or voucher data.
type AccessQuotaClaim struct {
	DataLimitMB   int64  `json:"data_limit_mb,omitempty"`
	DataUsedBytes uint64 `json:"data_used_bytes,omitempty"`
	IP            string `json:"ip,omitempty"`
	MAC           string `json:"mac,omitempty"`
	SessionToken  string `json:"session_token,omitempty"`
	QuotaName     string `json:"quota_name,omitempty"`
}

type FreeTrialClaim struct {
	DeviceHash string    `json:"device_hash"`
	ClaimedAt  time.Time `json:"claimed_at"`
	AccessQuotaClaim
}

func validateFreeTrialDeviceHash(hash string) error {
	if len(hash) != 64 {
		return errors.New("invalid device hash")
	}
	if hash != strings.ToLower(hash) {
		return errors.New("device hash must use lowercase hexadecimal")
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return errors.New("invalid device hash")
	}
	if authorizationErr != nil {
		// Reserve the browser identity and persist the session/quota binding.
		// Startup recovery can then restore an authenticated session or
		// safely finalize a session that remained captive.
		return fmt.Errorf("Free Trial claim reserved for OpenNDS reconciliation: %w", authorizationErr)
	}
	return nil
}

func loadFreeTrialClaims(path string) ([]FreeTrialClaim, error) {
	claims := []FreeTrialClaim{}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return claims, nil
		}
		return nil, err
	}

	if err := json.Unmarshal(data, &claims); err != nil {
		return nil, fmt.Errorf("decode claims database: %w", err)
	}
	if claims == nil {
		return nil, errors.New("claims database must contain a JSON array")
	}

	seen := make(map[string]struct{}, len(claims))
	for i, claim := range claims {
		if err := validateFreeTrialDeviceHash(claim.DeviceHash); err != nil {
			return nil, fmt.Errorf("claim %d: %w", i, err)
		}
		if claim.ClaimedAt.IsZero() {
			return nil, fmt.Errorf("claim %d has no claim timestamp", i)
		}
		if err := validateAccessQuotaClaim(claim.AccessQuotaClaim); err != nil {
			return nil, fmt.Errorf("claim %d access quota: %w", i, err)
		}
		if _, exists := seen[claim.DeviceHash]; exists {
			return nil, fmt.Errorf("duplicate device hash in claim %d", i)
		}
		seen[claim.DeviceHash] = struct{}{}
	}

	return claims, nil
}

// saveFreeTrialClaimsLocked requires the caller to hold dataMutex.
func saveFreeTrialClaimsLocked() error {
	return writeJSONAtomic(freeTrialClaimsPath, freeTrialClaimsCache, 0600)
}

// claimFreeTrialWithSession serializes claims for this browser identity.
// OpenNDS authorization runs without holding dataMutex; cache reads and
// persistence remain protected by dataMutex. The callback must not recursively
// claim the same browser identity.
func claimFreeTrialWithSession(deviceHash string, authorize func() error) error {
	return claimFreeTrialWithAccessQuota(deviceHash, func() (AccessQuotaClaim, error) {
		if err := authorize(); err != nil {
			return AccessQuotaClaim{}, err
		}
		return AccessQuotaClaim{}, nil
	})
}

// claimFreeTrialWithAccessQuota records the verified session binding and its
// optional cumulative upload+download quota with the one-time browser claim.
func claimFreeTrialWithAccessQuota(
	deviceHash string,
	authorize func() (AccessQuotaClaim, error),
) error {
	if err := validateFreeTrialDeviceHash(deviceHash); err != nil {
		return err
	}
	if authorize == nil {
		return errors.New("missing authorization callback")
	}

	unlockClaim := claimDeviceLocks.lock(deviceHash)
	defer unlockClaim()

	dataMutex.RLock()
	alreadyClaimed := false
	for _, claim := range freeTrialClaimsCache {
		if claim.DeviceHash == deviceHash {
			alreadyClaimed = true
			break
		}
	}
	dataMutex.RUnlock()

	if alreadyClaimed {
		return errFreeTrialAlreadyClaimed
	}

	quota, authorizationErr := authorize()
	if authorizationErr != nil && !errors.Is(authorizationErr, errNDSAuthOutcomeUnknown) {
		return fmt.Errorf("free-trial authorization failed: %w", authorizationErr)
	}
	if err := validateAccessQuotaClaim(quota); err != nil {
		return fmt.Errorf("invalid Free Trial quota binding: %w", err)
	}

	dataMutex.Lock()
	defer dataMutex.Unlock()

	// Recheck after authorization in case the cache was reloaded or changed.
	for _, claim := range freeTrialClaimsCache {
		if claim.DeviceHash == deviceHash {
			return errFreeTrialAlreadyClaimed
		}
	}

	oldClaims := freeTrialClaimsCache
	updated := append([]FreeTrialClaim(nil), oldClaims...)
	updated = append(updated, FreeTrialClaim{
		DeviceHash:       deviceHash,
		ClaimedAt:        time.Now().UTC(),
		AccessQuotaClaim: quota,
	})

	freeTrialClaimsCache = updated
	if err := saveFreeTrialClaimsLocked(); err != nil {
		freeTrialClaimsCache = oldClaims
		return fmt.Errorf("persist free-trial claim: %w", err)
	}

	return nil
}
