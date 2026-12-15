package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const maxNDSTrialDurationMinutes int64 = 35791394

func readOpenLinkTrialInteger(option string, bitSize int) (int64, error) {
	defaults := map[string]string{
		"free_trial_enabled":       "0",
		"free_trial_duration":      "5",
		"free_trial_upload_rate":   "0",
		"free_trial_download_rate": "0",
		"free_trial_data_limit":    "0",
	}
	fallback, ok := defaults[option]
	if !ok {
		return 0, errors.New("unsupported OpenLink trial setting")
	}

	output, err := exec.Command(
		"uci", "-q", "get", "openlink.settings."+option,
	).Output()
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

func buildNDSTrialAuthArgs(
	target string,
	duration int64,
	limits ndsAuthLimits,
	deviceHash string,
) ([]string, error) {
	validatedTarget, err := validateNDSClientToken(target)
	if err != nil {
		return nil, fmt.Errorf("invalid openNDS authorization target: %w", err)
	}
	if duration < 1 || duration > maxNDSTrialDurationMinutes {
		return nil, errors.New("trial duration is outside the safe openNDS range")
	}
	if err := validateFreeTrialDeviceHash(deviceHash); err != nil {
		return nil, err
	}
	if limits.UploadRate < 0 || limits.UploadRate > 2147483647 ||
		limits.DownloadRate < 0 || limits.DownloadRate > 2147483647 {
		return nil, errors.New("invalid OpenNDS trial rate")
	}
	if limits.UploadQuota < 0 || limits.UploadQuota > 2147483647 ||
		limits.DownloadQuota < 0 || limits.DownloadQuota > 2147483647 {
		return nil, errors.New("invalid OpenNDS trial quota")
	}

	// Trial sessions have their own identity and no separate data quota.
	custom := "olt1:" + deviceHash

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

func writeTrialJSONResponse(w http.ResponseWriter, status int, payload map[string]interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

type freeTrialHandlerDeps struct {
	readSetting         func(string, int) (int64, error)
	resolveClient       func(string) (ndsClientInfo, error)
	resolveClientByRHID func(string) (ndsClientInfo, error)
	resolveClientState  func(string) (ndsClientInfo, error)
	resolveFASSession   func(string, string) (fasPortalSession, ndsClientInfo, error)
	deleteFASSession    func(string)
	readNDSLimits       func() (ndsAuthLimits, error)
	runCommand          func(string, ...string) ([]byte, error)
	sleep               func(time.Duration)
	claim               func(string, func() error) error
	claimWithQuota      func(string, func() (AccessQuotaClaim, error)) error
	prepareQuota        func(string, ndsClientInfo, string, int64) (AccessQuotaClaim, func() error, error)
}

func productionFreeTrialHandlerDeps() freeTrialHandlerDeps {
	return freeTrialHandlerDeps{
		readSetting:         readOpenLinkTrialInteger,
		resolveClient:       resolveNDSClient,
		resolveClientByRHID: resolveNDSClientByRHID,
		resolveClientState:  resolveNDSClientAnyState,
		resolveFASSession:   resolveOpenLinkFASSession,
		deleteFASSession:    openlinkFASessions.Delete,
		readNDSLimits:       readNDSAuthLimits,
		runCommand:          runNDSCommand,
		sleep:               time.Sleep,
		claim:               claimFreeTrialWithSession,
		claimWithQuota:      claimFreeTrialWithAccessQuota,
		prepareQuota:        prepareAccessQuotaMapping,
	}
}

func freeTrialStageHandler(w http.ResponseWriter, r *http.Request) {
	freeTrialStageHandlerWithDeps(w, r, productionFreeTrialHandlerDeps())
}

func freeTrialStageHandlerWithDeps(
	w http.ResponseWriter,
	r *http.Request,
	deps freeTrialHandlerDeps,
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
			map[string]interface{}{"error": "Invalid trial request"})
		return
	}

	enabled, err := deps.readSetting("free_trial_enabled", 32)
	if err != nil || (enabled != 0 && enabled != 1) {
		log.Printf("Invalid OpenLink free-trial enable setting: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Invalid free-trial configuration"})
		return
	}
	if enabled != 1 {
		writeTrialJSONResponse(w, http.StatusForbidden,
			map[string]interface{}{"error": "Free Internet Trial is disabled"})
		return
	}

	duration, err := deps.readSetting("free_trial_duration", 32)
	if err != nil || duration < 1 || duration > maxNDSTrialDurationMinutes {
		log.Printf("Invalid OpenLink free-trial duration: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Invalid free-trial duration configuration"})
		return
	}
	uploadRate, err := deps.readSetting("free_trial_upload_rate", 32)
	if err != nil {
		log.Printf("Invalid OpenLink free-trial upload rate: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Invalid free-trial upload configuration"})
		return
	}
	downloadRate, err := deps.readSetting("free_trial_download_rate", 32)
	if err != nil {
		log.Printf("Invalid OpenLink free-trial download rate: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Invalid free-trial download configuration"})
		return
	}

	dataLimitMB, err := deps.readSetting("free_trial_data_limit", 32)
	if err != nil || dataLimitMB < 0 || dataLimitMB > maxAccessDataLimitMB {
		log.Printf("Invalid OpenLink free-trial data limit: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Invalid free-trial data limit configuration"})
		return
	}

	// Preferred FAS flow: resolve an opaque, IP-bound handle and revalidate
	// its RHID against OpenNDS. The browser never supplies the raw client token.
	fasSessionID := strings.TrimSpace(r.PostFormValue("fas_session"))
	token := strings.TrimSpace(r.PostFormValue("tok"))
	rhid := strings.TrimSpace(r.PostFormValue("rhid"))

	var client ndsClientInfo
	var authTarget string

	if fasSessionID != "" {
		if token != "" || rhid != "" {
			writeTrialJSONResponse(w, http.StatusBadRequest,
				map[string]interface{}{"error": "Do not combine FAS session and legacy credentials"})
			return
		}
		if deps.resolveFASSession == nil || deps.deleteFASSession == nil {
			writeTrialJSONResponse(w, http.StatusServiceUnavailable,
				map[string]interface{}{"error": "FAS session authentication is unavailable"})
			return
		}

		session, resolvedClient, resolveErr := deps.resolveFASSession(
			fasSessionID, r.RemoteAddr,
		)
		if resolveErr != nil {
			log.Printf("Could not resolve preauthenticated trial FAS session: %v", resolveErr)
			writeTrialJSONResponse(w, http.StatusUnauthorized,
				map[string]interface{}{"error": "FAS session is missing, expired, or no longer valid"})
			return
		}
		client = resolvedClient
		authTarget = session.RHID
	} else {
		// Temporary compatibility path for older portal pages during theme
		// migration. New FAS pages submit only fas_session.
		if rhid != "" && !isLoopbackRequest(r) {
			writeTrialJSONResponse(w, http.StatusForbidden,
				map[string]interface{}{"error": "Router-local authentication required"})
			return
		}
		var resolveErr error
		client, authTarget, resolveErr = resolveNDSPortalClient(
			r, token, rhid, deps.resolveClient, deps.resolveClientByRHID,
		)
		if resolveErr != nil {
			log.Printf("Could not resolve preauthenticated trial client: %v", resolveErr)
			writeTrialJSONResponse(w, http.StatusUnauthorized,
				map[string]interface{}{"error": "Client session is missing or not awaiting authentication"})
			return
		}
	}

	browserID := strings.TrimSpace(r.PostFormValue("device_id"))
	var identityProofs map[string]localIdentityProof
	if len(requiredIdentityFactors()) > 0 && fasSessionID == "" {
		writeTrialJSONResponse(w, http.StatusPreconditionRequired,
			map[string]interface{}{"error": "Reconnect through the current OpenNDS FAS portal to complete the required identity checks"})
		return
	}
	if fasSessionID != "" {
		identityProofs, err = enforceRequiredIdentityFactors(fasSessionID, client)
		if err != nil {
			_ = recordIdentityReviewFailure("free_trial", err, browserID, client.MAC, client.IP)
			writeTrialJSONResponse(w, http.StatusPreconditionRequired,
				map[string]interface{}{"error": "Additional identity verification is required before claiming a free trial"})
			return
		}
	}
	deviceHash, clientMAC, identityErr := openLinkDeviceHashForAccessIdentity(browserID, client.MAC)
	if identityErr != nil {
		if reviewErr := recordIdentityReviewFailure("free_trial", identityErr, browserID, client.MAC, client.IP); reviewErr != nil {
			log.Printf("Could not persist Free Trial identity review item: %v", reviewErr)
		}
		log.Printf("Could not resolve Free Trial device identity: %v", identityErr)
		writeTrialJSONResponse(w, deviceIdentityHTTPStatus(identityErr),
			map[string]interface{}{"error": "The selected device identity could not be verified"})
		return
	}
	if err := validateIdentityAccountBindings(deviceHash, identityProofs); err != nil {
		_ = recordIdentityReviewFailure("free_trial", err, browserID, client.MAC, client.IP)
		writeTrialJSONResponse(w, http.StatusConflict,
			map[string]interface{}{"error": "The verified account is already associated with a different saved device; administrator review is required"})
		return
	}
	trialNDSDefaults, trialNDSDefaultsErr := deps.readNDSLimits()
	if trialNDSDefaultsErr != nil {
		http.Error(w, "Could not read OpenNDS configuration", http.StatusInternalServerError)
		return
	}
	limits := ndsAuthLimits{
		UploadRate:    uploadRate,
		DownloadRate:  downloadRate,
		UploadQuota:   trialNDSDefaults.UploadQuota,
		DownloadQuota: trialNDSDefaults.DownloadQuota,
	}
	limits, err = applyAdminDeviceSpeedCaps(clientMAC, limits)
	if err != nil {
		log.Printf("Could not read saved device rate policy for Free Trial: %v", err)
		writeTrialJSONResponse(w, http.StatusServiceUnavailable, map[string]interface{}{"error": "Saved device rate policy is unavailable; contact the administrator"})
		return
	}
	args, err := buildNDSTrialAuthArgs(authTarget, duration, limits, deviceHash)
	if err != nil {
		log.Printf("Could not build trial authorization arguments: %v", err)
		writeTrialJSONResponse(w, http.StatusInternalServerError,
			map[string]interface{}{"error": "Invalid free-trial authorization configuration"})
		return
	}

	authorized := false
	var quotaRollback func() error
	authorize := func() (AccessQuotaClaim, error) {
		var quota AccessQuotaClaim
		if dataLimitMB > 0 {
			quotaName, nameErr := nftTrialQuotaName(deviceHash)
			if nameErr != nil {
				return AccessQuotaClaim{}, nameErr
			}
			var prepareErr error
			if deps.prepareQuota == nil {
				return AccessQuotaClaim{}, errors.New("Free Trial quota preparation is unavailable")
			}
			quota, quotaRollback, prepareErr = deps.prepareQuota(
				deviceHash, client, quotaName, dataLimitMB,
			)
			if prepareErr != nil {
				return AccessQuotaClaim{}, fmt.Errorf("prepare Free Trial data quota: %w", prepareErr)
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
					return quota, fmt.Errorf("%w: Free Trial identity-binding cleanup is unknown: %v", errNDSAuthOutcomeUnknown, bindErr)
				}
				authorized = false
				if quotaRollback != nil {
					if rollbackErr := quotaRollback(); rollbackErr != nil {
						log.Printf("Could not roll back Free Trial quota after identity-binding failure: %v", rollbackErr)
					}
					quotaRollback = nil
				}
				return AccessQuotaClaim{}, fmt.Errorf("verified account binding rejected: %w", bindErr)
			}
			return quota, nil
		}
		if !stateVerified {
			// The client may already be authenticated. Retain any prepared quota
			// so an ambiguous result cannot create an unmetered session.
			return quota, fmt.Errorf(
				"%w: Free Trial quota binding retained for startup reconciliation: %v",
				errNDSAuthOutcomeUnknown, authErr,
			)
		}
		if quotaRollback != nil {
			if rollbackErr := quotaRollback(); rollbackErr != nil {
				log.Printf("Could not roll back rejected Free Trial data quota: %v", rollbackErr)
			}
			quotaRollback = nil
		}
		return AccessQuotaClaim{}, fmt.Errorf("OpenNDS rejected Free Trial authorization: %w", authErr)
	}

	// Use the durable access-quota claim path even when the quota is unlimited.
	// This records the OpenNDS-observed MAC so the next request can resolve the
	// same network identity without browser storage.
	if deps.claimWithQuota == nil {
		err = errors.New("Free Trial identity claim handler is unavailable")
	} else {
		err = deps.claimWithQuota(deviceHash, authorize)
	}

	if err != nil {
		if errors.Is(err, errNDSAuthOutcomeUnknown) {
			if fasSessionID != "" {
				deps.deleteFASSession(fasSessionID)
			}
			writeTrialJSONResponse(w, http.StatusServiceUnavailable,
				map[string]interface{}{"error": "OpenNDS could not confirm the trial session. The trial identity is reserved and any configured data quota is retained for recovery. Reconnect before trying again."})
			return
		}
		if errors.Is(err, errFreeTrialAlreadyClaimed) {
			if authorized {
				output, deauthErr := deps.runCommand(
					"/usr/bin/ndsctl", "deauth", client.Token,
				)
				if deauthErr == nil && ndsctlDeauthSucceeded(output) {
					if quotaRollback != nil {
						if rollbackErr := quotaRollback(); rollbackErr != nil {
							log.Printf("Could not remove duplicate Free Trial quota: %v", rollbackErr)
						}
						quotaRollback = nil
					}
				} else {
					log.Printf("Could not confirm deauthentication after duplicate Free Trial claim; retaining quota mapping")
				}
			}
			writeTrialJSONResponse(w, http.StatusConflict,
				map[string]interface{}{"error": "This browser has already claimed its free trial"})
			return
		}

		if authorized {
			output, deauthErr := deps.runCommand("/usr/bin/ndsctl", "deauth", client.Token)
			deauthConfirmed := deauthErr == nil && ndsctlDeauthSucceeded(output)
			if !deauthConfirmed {
				log.Printf("Could not confirm trial deauthentication after claim persistence failure; retaining quota mapping")
			}
			if deauthConfirmed && quotaRollback != nil {
				if rollbackErr := quotaRollback(); rollbackErr != nil {
					log.Printf("Could not roll back unrecorded Free Trial quota: %v", rollbackErr)
				}
				quotaRollback = nil
			}
			log.Printf("Trial authorization succeeded but claim persistence failed: %v", err)
			writeTrialJSONResponse(w, http.StatusInternalServerError,
				map[string]interface{}{"error": "Could not save the free-trial claim"})
			return
		}

		log.Printf("Free-trial authorization rejected: %v", err)
		writeTrialJSONResponse(w, http.StatusUnauthorized,
			map[string]interface{}{"error": "Free-trial authorization failed"})
		return
	}

	if fasSessionID != "" {
		consumeIdentityProofs(fasSessionID)
		deps.deleteFASSession(fasSessionID)
	}

	writeTrialJSONResponse(w, http.StatusOK, map[string]interface{}{
		"status":   "success",
		"duration": duration,
	})
}
