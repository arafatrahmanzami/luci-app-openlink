package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func readOpenLinkProviderPassInteger(option string, bitSize int) (int64, error) {
	defaults := map[string]string{
		"provider_pass_enabled":       "0",
		"provider_pass_duration":      "5",
		"provider_pass_upload_rate":   "0",
		"provider_pass_download_rate": "0",
		"provider_pass_data_limit":    "0",
	}
	fallback, ok := defaults[option]
	if !ok {
		return 0, errors.New("unsupported OpenLink provider-pass setting")
	}

	output, err := exec.Command("uci", "-q", "get", "openlink.settings."+option).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			output = []byte(fallback)
		} else {
			return 0, fmt.Errorf("read OpenLink setting %s: %w", option, err)
		}
	}

	value := strings.TrimSpace(string(output))
	if value == "" {
		return 0, fmt.Errorf("OpenLink setting %s is empty", option)
	}
	number, err := strconv.ParseInt(value, 10, bitSize)
	if err != nil || number < 0 {
		return 0, fmt.Errorf("OpenLink setting %s must be a non-negative integer", option)
	}
	return number, nil
}

func readOpenLinkProviderPassRenewalPolicy() (string, error) {
	// Read the settings section once so custom interval count/unit are captured
	// consistently with the selected renewal mode.
	output, err := exec.Command("uci", "-q", "show", "openlink").Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return "once", nil
		}
		return "", fmt.Errorf("read provider-pass renewal settings: %w", err)
	}

	values, err := parseOpenLinkUCIShow(output)
	if err != nil {
		return "", fmt.Errorf("parse provider-pass renewal settings: %w", err)
	}
	policy, err := providerPassRenewalPolicyFromSettings(values)
	if err != nil {
		return "", fmt.Errorf("invalid provider-pass renewal configuration: %w", err)
	}
	return policy, nil
}

func buildNDSProviderPassAuthArgs(
	target string,
	duration int64,
	limits ndsAuthLimits,
	deviceHash string,
) ([]string, error) {
	validatedTarget, err := validateNDSClientToken(target)
	if err != nil {
		return nil, fmt.Errorf("invalid openNDS provider-pass target: %w", err)
	}
	if duration < 1 || duration > maxNDSTrialDurationMinutes {
		return nil, errors.New("provider-pass duration is outside the safe openNDS range")
	}
	if err := validateFreeTrialDeviceHash(deviceHash); err != nil {
		return nil, err
	}
	// Zero means no OpenNDS rate cap (unlimited). Reject negative or out-of-range values.
	if limits.UploadRate < 0 || limits.UploadRate > 2147483647 ||
		limits.DownloadRate < 0 || limits.DownloadRate > 2147483647 {
		return nil, errors.New("provider-pass rates must be zero (unlimited) or positive")
	}
	if limits.UploadQuota < 0 || limits.DownloadQuota < 0 {
		return nil, errors.New("invalid OpenNDS provider-pass quota")
	}

	custom := "olp1:" + deviceHash
	if len(custom) > 256 || strings.Contains(custom, ",") {
		return nil, errors.New("invalid OpenNDS provider-pass custom data")
	}

	return []string{
		"auth",
		validatedTarget,
		strconv.FormatInt(duration, 10),
		strconv.FormatInt(limits.UploadRate, 10),
		strconv.FormatInt(limits.DownloadRate, 10),
		strconv.FormatInt(limits.UploadQuota, 10),
		strconv.FormatInt(limits.DownloadQuota, 10),
		custom,
	}, nil
}

type providerPassHandlerDeps struct {
	readInteger        func(string, int) (int64, error)
	readPolicy         func() (string, error)
	resolveFAS         func(string, string) (fasPortalSession, ndsClientInfo, error)
	resolveClientState func(string) (ndsClientInfo, error)
	deleteFAS          func(string)
	readNDSLimits      func() (ndsAuthLimits, error)
	runCommand         func(string, ...string) ([]byte, error)
	sleep              func(time.Duration)
	now                func() time.Time
	claim              func(string, string, time.Time, func() error) error
	claimWithQuota     func(string, string, time.Time, func() (AccessQuotaClaim, error)) error
	prepareQuota       func(string, ndsClientInfo, string, int64) (AccessQuotaClaim, func() error, error)
}

func productionProviderPassHandlerDeps() providerPassHandlerDeps {
	return providerPassHandlerDeps{
		readInteger:        readOpenLinkProviderPassInteger,
		readPolicy:         readOpenLinkProviderPassRenewalPolicy,
		resolveFAS:         resolveOpenLinkFASSession,
		resolveClientState: resolveNDSClientAnyState,
		deleteFAS:          openlinkFASessions.Delete,
		readNDSLimits:      readNDSAuthLimits,
		runCommand:         runNDSCommand,
		sleep:              time.Sleep,
		now:                time.Now,
		claim:              claimProviderPassWithSession,
		claimWithQuota:     claimProviderPassWithAccessQuota,
		prepareQuota:       prepareAccessQuotaMapping,
	}
}

func providerPassStageHandler(w http.ResponseWriter, r *http.Request) {
	providerPassStageHandlerWithDeps(w, r, productionProviderPassHandlerDeps())
}

func providerPassStageHandlerWithDeps(
	w http.ResponseWriter,
	r *http.Request,
	deps providerPassHandlerDeps,
) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeTrialJSONResponse(w, http.StatusMethodNotAllowed,
			map[string]interface{}{"error": "POST required"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		writeTrialJSONResponse(w, http.StatusBadRequest,
			map[string]interface{}{"error": "Invalid provider-pass request"})
		return
	}

	// Do not permit the legacy raw-token or RHID authentication path.
	if r.PostForm.Has("tok") || r.PostForm.Has("rhid") {
		writeTrialJSONResponse(w, http.StatusBadRequest,
			map[string]interface{}{"error": "Use the current FAS session only"})
		return
	}

	enabled, err := deps.readInteger("provider_pass_enabled", 32)
	if err != nil || (enabled != 0 && enabled != 1) {
		log.Printf("Invalid provider-pass enable setting: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Invalid provider-pass configuration"})
		return
	}
	if enabled != 1 {
		writeTrialJSONResponse(w, http.StatusForbidden,
			map[string]interface{}{"error": "Provider contact pass is disabled"})
		return
	}

	duration, err := deps.readInteger("provider_pass_duration", 32)
	if err != nil || duration < 1 || duration > maxNDSTrialDurationMinutes {
		log.Printf("Invalid provider-pass duration: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Invalid provider-pass duration configuration"})
		return
	}

	uploadRate, err := deps.readInteger("provider_pass_upload_rate", 32)
	if err != nil || uploadRate < 0 || uploadRate > 2147483647 {
		log.Printf("Invalid provider-pass upload rate: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Upload rate must be zero (unlimited) or a positive value"})
		return
	}
	downloadRate, err := deps.readInteger("provider_pass_download_rate", 32)
	if err != nil || downloadRate < 0 || downloadRate > 2147483647 {
		log.Printf("Invalid provider-pass download rate: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Download rate must be zero (unlimited) or a positive value"})
		return
	}

	dataLimitMB, err := deps.readInteger("provider_pass_data_limit", 32)
	if err != nil || dataLimitMB < 0 || dataLimitMB > maxAccessDataLimitMB {
		log.Printf("Invalid provider-pass data limit: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Invalid provider-pass data limit configuration"})
		return
	}

	policy, err := deps.readPolicy()
	if err != nil || !validProviderPassRenewalPolicy(policy) {
		log.Printf("Invalid provider-pass renewal policy: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Invalid provider-pass renewal configuration"})
		return
	}

	fasSessionID := strings.TrimSpace(r.PostFormValue("fas_session"))
	if fasSessionID == "" {
		writeTrialJSONResponse(w, http.StatusUnauthorized,
			map[string]interface{}{"error": "A valid FAS session is required"})
		return
	}
	if deps.resolveFAS == nil || deps.deleteFAS == nil {
		writeTrialJSONResponse(w, http.StatusServiceUnavailable,
			map[string]interface{}{"error": "FAS session authentication is unavailable"})
		return
	}

	session, client, resolveErr := deps.resolveFAS(fasSessionID, r.RemoteAddr)
	if resolveErr != nil {
		log.Printf("Could not resolve provider-pass FAS session: %v", resolveErr)
		writeTrialJSONResponse(w, http.StatusUnauthorized,
			map[string]interface{}{"error": "FAS session is missing, expired, or no longer valid"})
		return
	}

	browserID := strings.TrimSpace(r.PostFormValue("device_id"))
	identityProofs, proofErr := enforceRequiredIdentityFactors(fasSessionID, client)
	if proofErr != nil {
		_ = recordIdentityReviewFailure("provider_pass", proofErr, browserID, client.MAC, client.IP)
		writeTrialJSONResponse(w, http.StatusPreconditionRequired,
			map[string]interface{}{"error": "Additional identity verification is required before requesting a Provider Pass"})
		return
	}
	deviceHash, clientMAC, identityErr := openLinkDeviceHashForAccessIdentity(browserID, client.MAC)
	if identityErr != nil {
		if reviewErr := recordIdentityReviewFailure("provider_pass", identityErr, browserID, client.MAC, client.IP); reviewErr != nil {
			log.Printf("Could not persist Provider Pass identity review item: %v", reviewErr)
		}
		log.Printf("Could not resolve Provider Pass device identity: %v", identityErr)
		writeTrialJSONResponse(w, deviceIdentityHTTPStatus(identityErr),
			map[string]interface{}{"error": "The selected device identity could not be verified"})
		return
	}
	if err := validateIdentityAccountBindings(deviceHash, identityProofs); err != nil {
		_ = recordIdentityReviewFailure("provider_pass", err, browserID, client.MAC, client.IP)
		writeTrialJSONResponse(w, http.StatusConflict,
			map[string]interface{}{"error": "The verified account is already associated with a different saved device; administrator review is required"})
		return
	}
	ndsDefaults, err := deps.readNDSLimits()
	if err != nil {
		log.Printf("Could not read OpenNDS provider-pass defaults: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Could not read OpenNDS configuration"})
		return
	}

	limits := ndsAuthLimits{
		UploadRate:    uploadRate,
		DownloadRate:  downloadRate,
		UploadQuota:   ndsDefaults.UploadQuota,
		DownloadQuota: ndsDefaults.DownloadQuota,
	}
	limits, err = applyAdminDeviceSpeedCaps(clientMAC, limits)
	if err != nil {
		log.Printf("Could not read saved device rate policy for Provider Pass: %v", err)
		writeTrialJSONResponse(w, http.StatusServiceUnavailable, map[string]interface{}{"error": "Saved device rate policy is unavailable; contact the administrator"})
		return
	}
	args, err := buildNDSProviderPassAuthArgs(session.RHID, duration, limits, deviceHash)
	if err != nil {
		log.Printf("Could not build provider-pass authorization arguments: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Invalid provider-pass authorization configuration"})
		return
	}

	now := time.Now()
	if deps.now != nil {
		now = deps.now()
	}
	quotaTimestamp := now.UnixNano()
	quotaName := ""
	if dataLimitMB > 0 {
		quotaName, err = nftProviderPassQuotaName(deviceHash, quotaTimestamp)
		if err != nil {
			writeTrialJSONResponse(w, http.StatusInternalServerError,
				map[string]interface{}{"error": "Could not create provider-pass quota identity"})
			return
		}
	}

	authorized := false
	var quotaRollback func() error
	authorize := func() (AccessQuotaClaim, error) {
		var quota AccessQuotaClaim
		if dataLimitMB > 0 {
			var prepareErr error
			if deps.prepareQuota == nil {
				return AccessQuotaClaim{}, errors.New("Provider Pass quota preparation is unavailable")
			}
			quota, quotaRollback, prepareErr = deps.prepareQuota(
				deviceHash, client, quotaName, dataLimitMB,
			)
			if prepareErr != nil {
				return AccessQuotaClaim{}, fmt.Errorf("prepare Provider Pass data quota: %w", prepareErr)
			}
		}

		var stateVerified bool
		var authErr error
		authorized, stateVerified, authErr = authorizeNDSClientWithRetry(
			client, args, deps.runCommand, deps.resolveClientState, deps.sleep,
		)
		if authorized {
			quota.MAC = clientMAC
			if bindErr := commitIdentityAccountBindings(deviceHash, identityProofs); bindErr != nil {
				out, deauthErr := deps.runCommand("/usr/bin/ndsctl", "deauth", client.Token)
				deauthConfirmed := deauthErr == nil && ndsctlDeauthSucceeded(out)
				if !deauthConfirmed {
					return quota, fmt.Errorf("%w: Provider Pass identity-binding cleanup is unknown: %v", errNDSAuthOutcomeUnknown, bindErr)
				}
				authorized = false
				if quotaRollback != nil {
					if rollbackErr := quotaRollback(); rollbackErr != nil {
						log.Printf("Could not roll back Provider Pass quota after identity-binding failure: %v", rollbackErr)
					}
					quotaRollback = nil
				}
				return AccessQuotaClaim{}, fmt.Errorf("verified account binding rejected: %w", bindErr)
			}
			return quota, nil
		}
		if !stateVerified {
			// Keep the prepared quota when OpenNDS cannot prove the client is
			// captive or successfully deauthenticated after an ambiguous result.
			return quota, fmt.Errorf(
				"%w: Provider Pass quota binding retained for startup reconciliation: %v",
				errNDSAuthOutcomeUnknown, authErr,
			)
		}
		if quotaRollback != nil {
			if rollbackErr := quotaRollback(); rollbackErr != nil {
				log.Printf("Could not roll back rejected Provider Pass data quota: %v", rollbackErr)
			}
			quotaRollback = nil
		}
		return AccessQuotaClaim{}, fmt.Errorf("OpenNDS rejected Provider Pass authorization: %w", authErr)
	}

	// Persist the OpenNDS-observed MAC even when the pass has no data cap.
	// The durable claim store is the identity source, not browser storage.
	if deps.claimWithQuota == nil {
		err = errors.New("Provider Pass identity claim handler is unavailable")
	} else {
		err = deps.claimWithQuota(deviceHash, policy, now, authorize)
	}

	if err != nil {
		if errors.Is(err, errNDSAuthOutcomeUnknown) {
			if fasSessionID != "" {
				deps.deleteFAS(fasSessionID)
			}
			writeTrialJSONResponse(w, http.StatusServiceUnavailable,
				map[string]interface{}{"error": "OpenNDS could not confirm the provider pass. This renewal period is reserved and any configured data quota is retained for recovery. Reconnect before trying again."})
			return
		}
		if errors.Is(err, errProviderPassAlreadyClaimed) ||
			errors.Is(err, errProviderPassSessionCleanupPending) {
			if authorized {
				output, deauthErr := deps.runCommand(
					"/usr/bin/ndsctl", "deauth", client.Token,
				)
				deauthConfirmed := deauthErr == nil && ndsctlDeauthSucceeded(output)
				if !deauthConfirmed {
					log.Printf("Could not confirm deauthentication after duplicate Provider Pass; retaining quota mapping")
				}
				if deauthConfirmed && quotaRollback != nil {
					if rollbackErr := quotaRollback(); rollbackErr != nil {
						log.Printf("Could not roll back duplicate Provider Pass quota: %v", rollbackErr)
					}
					quotaRollback = nil
				}
			}
			message := "This browser has already claimed a provider pass in the current renewal period"
			if errors.Is(err, errProviderPassSessionCleanupPending) {
				message = "The previous provider-pass session is still active or awaiting cleanup"
			}
			writeTrialJSONResponse(w, http.StatusConflict,
				map[string]interface{}{"error": message})
			return
		}

		if authorized {
			output, deauthErr := deps.runCommand("/usr/bin/ndsctl", "deauth", client.Token)
			deauthConfirmed := deauthErr == nil && ndsctlDeauthSucceeded(output)
			if !deauthConfirmed {
				log.Printf("Could not confirm Provider Pass deauthentication after claim persistence failure; retaining quota mapping")
			}
			if deauthConfirmed && quotaRollback != nil {
				if rollbackErr := quotaRollback(); rollbackErr != nil {
					log.Printf("Could not roll back unrecorded Provider Pass quota: %v", rollbackErr)
				}
				quotaRollback = nil
			}
			log.Printf("Provider-pass authorization succeeded but claim persistence failed: %v", err)
			writeTrialJSONResponse(w, http.StatusInternalServerError,
				map[string]interface{}{"error": "Could not save the provider-pass claim"})
			return
		}

		log.Printf("Provider-pass authorization rejected: %v", err)
		writeTrialJSONResponse(w, http.StatusUnauthorized,
			map[string]interface{}{"error": "Provider-pass authorization failed"})
		return
	}

	consumeIdentityProofs(fasSessionID)
	deps.deleteFAS(fasSessionID)
	writeTrialJSONResponse(w, http.StatusOK, map[string]interface{}{
		"status":         "success",
		"duration":       duration,
		"renewal_policy": policy,
	})
}
