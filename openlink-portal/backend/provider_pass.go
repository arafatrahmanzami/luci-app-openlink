package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const maxProviderPassRenewalInterval = 10000

var errProviderPassAlreadyClaimed = errors.New("provider pass already claimed in this renewal period")

// ProviderPassClaim stores only the hashed browser identity and its most
// recent successful claim time. One record per identity supports every
// renewal policy without accumulating a history of every claim.
type ProviderPassClaim struct {
	DeviceHash string    `json:"device_hash"`
	ClaimedAt  time.Time `json:"claimed_at"`
	ClaimCount int       `json:"claim_count,omitempty"`
	AccessQuotaClaim
}

// providerPassRenewalPolicyFromSettings normalizes the persisted UCI options
// into a policy string. Legacy once/daily/monthly/yearly values remain valid;
// custom intervals are represented as interval:<count>:<unit>.
func providerPassRenewalPolicyFromSettings(values map[string]string) (string, error) {
	policy, exists := values["provider_pass_renewal"]
	if !exists {
		return "once", nil
	}
	policy = strings.TrimSpace(policy)
	if policy != "interval" {
		if !validProviderPassRenewalPolicy(policy) {
			return "", errors.New("invalid provider-pass renewal policy")
		}
		return policy, nil
	}

	countText := strings.TrimSpace(values["provider_pass_renewal_interval"])
	unit := strings.TrimSpace(values["provider_pass_renewal_unit"])
	count, err := strconv.Atoi(countText)
	if err != nil || count < 1 || count > maxProviderPassRenewalInterval {
		return "", errors.New("provider-pass renewal interval must be between 1 and 10000")
	}
	normalized := fmt.Sprintf("interval:%d:%s", count, unit)
	if !validProviderPassRenewalPolicy(normalized) {
		return "", errors.New("invalid provider-pass renewal interval unit")
	}
	return normalized, nil
}

func parseProviderPassRenewalInterval(policy string) (int, string, bool) {
	parts := strings.Split(policy, ":")
	if len(parts) != 3 || parts[0] != "interval" {
		return 0, "", false
	}
	count, err := strconv.Atoi(parts[1])
	if err != nil || count < 1 || count > maxProviderPassRenewalInterval {
		return 0, "", false
	}
	switch parts[2] {
	case "minutes", "hours", "days", "weeks", "months", "years":
		return count, parts[2], true
	default:
		return 0, "", false
	}
}

func validProviderPassRenewalPolicy(policy string) bool {
	switch policy {
	case "once", "daily", "monthly", "yearly":
		return true
	default:
		_, _, ok := parseProviderPassRenewalInterval(policy)
		return ok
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
		if err := validateAccessQuotaClaim(claim.AccessQuotaClaim); err != nil {
			return nil, fmt.Errorf("claim %d access quota: %w", i, err)
		}
		if claim.ClaimCount < 0 || claim.ClaimCount > 1000000000 {
			return nil, fmt.Errorf("provider-pass claim %d has an invalid claim count", i)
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

// addCalendarMonthsClamped advances in the router's local timezone while
// clamping month-end dates (for example, Jan 31 + 1 month becomes Feb 28/29).
func addCalendarMonthsClamped(value time.Time, months int) time.Time {
	location := value.Location()
	year, month, day := value.Date()
	hour, minute, second := value.Clock()
	nanosecond := value.Nanosecond()

	firstOfTargetMonth := time.Date(year, month, 1, hour, minute, second, nanosecond, location).
		AddDate(0, months, 0)
	lastDay := time.Date(
		firstOfTargetMonth.Year(),
		firstOfTargetMonth.Month()+1,
		0, 0, 0, 0, 0, location,
	).Day()
	if day > lastDay {
		day = lastDay
	}
	return time.Date(
		firstOfTargetMonth.Year(),
		firstOfTargetMonth.Month(),
		day,
		hour, minute, second, nanosecond, location,
	)
}

func providerPassRenewalExpiry(claimed time.Time, policy string) (time.Time, bool) {
	count, unit, ok := parseProviderPassRenewalInterval(policy)
	if !ok {
		return time.Time{}, false
	}
	switch unit {
	case "minutes":
		return claimed.Add(time.Duration(count) * time.Minute), true
	case "hours":
		return claimed.Add(time.Duration(count) * time.Hour), true
	case "days":
		return claimed.AddDate(0, 0, count), true
	case "weeks":
		return claimed.AddDate(0, 0, count*7), true
	case "months":
		return addCalendarMonthsClamped(claimed, count), true
	case "years":
		return addCalendarMonthsClamped(claimed, count*12), true
	default:
		return time.Time{}, false
	}
}

// providerPassClaimIsCurrent evaluates legacy daily/monthly/yearly policies
// at router-local calendar boundaries. Custom intervals are rolling periods
// anchored at the successful claim time, using the router's local timezone.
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
		expiresAt, ok := providerPassRenewalExpiry(claimed, policy)
		return ok && current.Before(expiresAt)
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
	return claimProviderPassWithAccessQuota(
		deviceHash, policy, now, func() (AccessQuotaClaim, error) {
			if err := authorize(); err != nil {
				return AccessQuotaClaim{}, err
			}
			return AccessQuotaClaim{}, nil
		},
	)
}

// claimProviderPassWithAccessQuota records the current renewal-cycle quota.
// A new cycle gets a new nft quota object so old kernel counters are never
// reset or reused across successful renewals.
func claimProviderPassWithAccessQuota(
	deviceHash string,
	policy string,
	now time.Time,
	authorize func() (AccessQuotaClaim, error),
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
		if claim.DeviceHash != deviceHash {
			continue
		}
		if providerPassClaimIsCurrent(claim, policy, now) {
			alreadyClaimed = true
			break
		}
		if claim.SessionToken != "" {
			dataMutex.RUnlock()
			return errProviderPassSessionCleanupPending
		}
	}
	dataMutex.RUnlock()

	if alreadyClaimed {
		return errProviderPassAlreadyClaimed
	}

	quota, authorizationErr := authorize()
	if authorizationErr != nil && !errors.Is(authorizationErr, errNDSAuthOutcomeUnknown) {
		return fmt.Errorf("provider-pass authorization failed: %w", authorizationErr)
	}
	if err := validateAccessQuotaClaim(quota); err != nil {
		return fmt.Errorf("invalid Provider Pass quota binding: %w", err)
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
			if claim.SessionToken != "" {
				return errProviderPassSessionCleanupPending
			}
			index = i
			break
		}
	}

	oldClaims := providerPassClaimsCache
	updated := append([]ProviderPassClaim(nil), oldClaims...)
	claimNumber := 1
	if index >= 0 {
		claimNumber = oldClaims[index].ClaimCount + 1
		if claimNumber < 2 {
			// Legacy claim records predate the durable renewal counter.
			// Their first recorded renewal is therefore event number two.
			claimNumber = 2
		}
	}
	newClaim := ProviderPassClaim{
		DeviceHash:       deviceHash,
		ClaimedAt:        now.UTC(),
		ClaimCount:       claimNumber,
		AccessQuotaClaim: quota,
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

	historyAction := "claimed"
	if index >= 0 {
		historyAction = "renewed"
	}
	if authorizationErr != nil {
		if index >= 0 {
			historyAction = "renewal_reserved"
		} else {
			historyAction = "claim_reserved"
		}
	}
	if err := appendProviderPassHistoryLocked(historyAction, policy, newClaim); err != nil {
		// Do not roll back a possibly authorized or reserved OpenNDS session.
		// The durable claim remains to prevent duplicate use; surface the
		// missing history event for operator reconciliation.
		return fmt.Errorf("Provider Pass claim persisted but history append failed: %w", err)
	}

	if authorizationErr != nil {
		// Reserve this renewal period and persist the session/quota binding.
		// Startup recovery can restore an authenticated session or finalize
		// a session that remained captive.
		return fmt.Errorf("Provider Pass claim reserved for OpenNDS reconciliation: %w", authorizationErr)
	}
	return nil
}
