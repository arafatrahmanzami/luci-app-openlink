package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

var errProviderPassAlreadyClaimed = errors.New("provider pass already claimed in this renewal period")

// ProviderPassClaim stores only the hashed browser identity and its most
// recent successful claim time. One record per identity supports every
// renewal policy without accumulating a daily history.
type ProviderPassClaim struct {
	DeviceHash string    `json:"device_hash"`
	ClaimedAt  time.Time `json:"claimed_at"`
}

func validProviderPassRenewalPolicy(policy string) bool {
	switch policy {
	case "once", "daily", "monthly", "yearly":
		return true
	default:
		return false
	}
}

func loadProviderPassClaims(path string) ([]ProviderPassClaim, error) {
	claims := []ProviderPassClaim{}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return claims, nil
		}
		return nil, err
	}

	if err := json.Unmarshal(data, &claims); err != nil {
		return nil, fmt.Errorf("decode provider-pass claims database: %w", err)
	}
	if claims == nil {
		return nil, errors.New("provider-pass claims database must contain a JSON array")
	}

	seen := make(map[string]struct{}, len(claims))
	for i, claim := range claims {
		if err := validateFreeTrialDeviceHash(claim.DeviceHash); err != nil {
			return nil, fmt.Errorf("provider-pass claim %d: %w", i, err)
		}
		if claim.ClaimedAt.IsZero() {
			return nil, fmt.Errorf("provider-pass claim %d has no claim timestamp", i)
		}
		if _, exists := seen[claim.DeviceHash]; exists {
			return nil, fmt.Errorf("duplicate browser hash in provider-pass claim %d", i)
		}
		seen[claim.DeviceHash] = struct{}{}
	}

	return claims, nil
}

// saveProviderPassClaimsLocked requires the caller to hold dataMutex.
func saveProviderPassClaimsLocked() error {
	return writeJSONAtomic(providerPassClaimsPath, providerPassClaimsCache, 0600)
}

// providerPassClaimIsCurrent evaluates calendar renewal periods in the
// supplied time's location. Production passes time.Now(), which uses the
// router's configured local timezone. Stored timestamps remain UTC.
func providerPassClaimIsCurrent(
	claim ProviderPassClaim,
	policy string,
	now time.Time,
) bool {
	if policy == "once" {
		return true
	}

	claimed := claim.ClaimedAt.In(now.Location())
	current := now.In(now.Location())

	claimedYear, claimedMonth, claimedDay := claimed.Date()
	currentYear, currentMonth, currentDay := current.Date()

	switch policy {
	case "daily":
		return claimedYear == currentYear &&
			claimedMonth == currentMonth &&
			claimedDay == currentDay
	case "monthly":
		return claimedYear == currentYear && claimedMonth == currentMonth
	case "yearly":
		return claimedYear == currentYear
	default:
		return false
	}
}

// claimProviderPassWithSession serializes claims for this browser identity.
// OpenNDS authorization runs without holding dataMutex; cache reads and
// persistence remain protected by dataMutex. A successful renewal updates the
// existing device record. The callback must not recursively claim the same
// browser identity.
func claimProviderPassWithSession(
	deviceHash string,
	policy string,
	now time.Time,
	authorize func() error,
) error {
	if err := validateFreeTrialDeviceHash(deviceHash); err != nil {
		return err
	}
	if !validProviderPassRenewalPolicy(policy) {
		return errors.New("invalid provider-pass renewal policy")
	}
	if now.IsZero() {
		return errors.New("missing provider-pass claim time")
	}
	if authorize == nil {
		return errors.New("missing provider-pass authorization callback")
	}

	unlockClaim := claimDeviceLocks.lock(deviceHash)
	defer unlockClaim()

	dataMutex.RLock()
	alreadyClaimed := false
	for _, claim := range providerPassClaimsCache {
		if claim.DeviceHash == deviceHash &&
			providerPassClaimIsCurrent(claim, policy, now) {
			alreadyClaimed = true
			break
		}
	}
	dataMutex.RUnlock()

	if alreadyClaimed {
		return errProviderPassAlreadyClaimed
	}

	if err := authorize(); err != nil {
		return fmt.Errorf("provider-pass authorization failed: %w", err)
	}

	dataMutex.Lock()
	defer dataMutex.Unlock()

	// Recheck after authorization in case the cache was reloaded or changed.
	index := -1
	for i, claim := range providerPassClaimsCache {
		if claim.DeviceHash == deviceHash {
			if providerPassClaimIsCurrent(claim, policy, now) {
				return errProviderPassAlreadyClaimed
			}
			index = i
			break
		}
	}

	oldClaims := providerPassClaimsCache
	updated := append([]ProviderPassClaim(nil), oldClaims...)
	newClaim := ProviderPassClaim{
		DeviceHash: deviceHash,
		ClaimedAt:  now.UTC(),
	}

	if index >= 0 {
		updated[index] = newClaim
	} else {
		updated = append(updated, newClaim)
	}

	providerPassClaimsCache = updated
	if err := saveProviderPassClaimsLocked(); err != nil {
		providerPassClaimsCache = oldClaims
		return fmt.Errorf("persist provider-pass claim: %w", err)
	}

	return nil
}
