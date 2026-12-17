package main

import (
	"bufio"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const ndsAuthAttempts = 3

// OpenNDS 12 stores the timeout as seconds in a signed C int.
const maxNDSIdleTimeoutMinutes = 2147483647 / 60

var errNDSAuthOutcomeUnknown = errors.New("OpenNDS authorization outcome could not be verified")

// ndsctlClientCommandSucceeded parses the formatted affirmative response
// emitted by ndsctl for a successful client operation. OpenNDS may return the
// compact socket response ("Yes") or the command-specific success sentence.
func ndsctlClientCommandSucceeded(output []byte, suffix string) bool {
	response := strings.TrimSpace(string(output))
	if response == "Yes" {
		return true
	}
	const prefix = "Client "
	if !strings.HasPrefix(response, prefix) || !strings.HasSuffix(response, suffix) {
		return false
	}
	clientInfo := strings.TrimSpace(strings.TrimSuffix(
		strings.TrimPrefix(response, prefix), suffix,
	))
	return clientInfo != "" && !strings.ContainsAny(clientInfo, "\r\n")
}

// ndsctlAuthSucceeded recognizes the affirmative response from OpenNDS auth.
func ndsctlAuthSucceeded(output []byte) bool {
	return ndsctlClientCommandSucceeded(output, " authenticated.")
}

// ndsctlDeauthSucceeded recognizes the distinct successful deauth sentence.
// It must not reuse the auth suffix: ndsctl prints "deauthenticated".
func ndsctlDeauthSucceeded(output []byte) bool {
	return ndsctlClientCommandSucceeded(output, " deauthenticated.")
}

func sameNDSClientIdentity(expected, actual ndsClientInfo) bool {
	expectedToken, err := validateNDSClientToken(expected.Token)
	if err != nil || actual.Token != expectedToken {
		return false
	}
	expectedIP := net.ParseIP(strings.TrimSpace(expected.IP))
	actualIP := net.ParseIP(strings.TrimSpace(actual.IP))
	if expectedIP == nil || actualIP == nil ||
		expectedIP.To4() == nil || actualIP.To4() == nil ||
		expectedIP.To4().String() != actualIP.To4().String() {
		return false
	}
	expectedMAC, err := net.ParseMAC(strings.TrimSpace(expected.MAC))
	if err != nil || len(expectedMAC) != 6 {
		return false
	}
	actualMAC, err := net.ParseMAC(strings.TrimSpace(actual.MAC))
	if err != nil || len(actualMAC) != 6 {
		return false
	}
	return strings.EqualFold(expectedMAC.String(), actualMAC.String())
}

// authorizeNDSClientWithRetry reconciles the outcome of ndsctl auth. A timeout
// or lost response does not prove authorization failed: OpenNDS may already
// have moved the client to Authenticated. The final state query must match the
// exact token, IPv4 address and MAC for which quota enforcement was prepared.
// StateVerified is false when neither the state query nor a confirmed deauth
// establishes whether the client can still access the network; callers must
// retain any prepared quota mapping in that case.
func authorizeNDSClientWithRetry(
	client ndsClientInfo,
	authArgs []string,
	runCommand func(string, ...string) ([]byte, error),
	resolveState func(string) (ndsClientInfo, error),
	sleep func(time.Duration),
) (authorized bool, stateVerified bool, err error) {
	if runCommand == nil || resolveState == nil {
		return false, false, errors.New("OpenNDS authorization reconciliation is unavailable")
	}
	if _, tokenErr := validateNDSClientToken(client.Token); tokenErr != nil {
		return false, false, tokenErr
	}
	if len(authArgs) == 0 || authArgs[0] != "auth" {
		return false, false, errors.New("invalid OpenNDS authorization command")
	}

	var lastError error
	for attempt := 1; attempt <= ndsAuthAttempts; attempt++ {
		output, commandErr := runCommand("/usr/bin/ndsctl", authArgs...)
		if ndsctlAuthSucceeded(output) {
			return true, true, nil
		}
		lastError = commandErr
		if commandErr == nil {
			lastError = errors.New("OpenNDS did not return an affirmative authorization response")
		}
		if attempt < ndsAuthAttempts && sleep != nil {
			sleep(time.Second)
		}
	}

	actual, stateErr := resolveState(client.Token)
	if stateErr == nil && sameNDSClientIdentity(client, actual) {
		switch actual.State {
		case ndsStateAuthenticated:
			// OpenNDS accepted the session even though ndsctl's response was lost.
			return true, true, nil
		case ndsStatePreauthenticated:
			// The exact client remains captive; removing a preinstalled quota is safe.
			return false, true, lastError
		}
	}

	// Do not remove a quota mapping while the outcome is ambiguous. A confirmed
	// deauth is the only fallback that proves a possibly authorized client was
	// revoked. Otherwise the mapping is deliberately retained (fail closed).
	deauthOutput, deauthErr := runCommand("/usr/bin/ndsctl", "deauth", client.Token)
	if deauthErr == nil && ndsctlDeauthSucceeded(deauthOutput) {
		return false, true, lastError
	}
	if stateErr != nil {
		return false, false, fmt.Errorf(
			"%w (auth: %v; state lookup: %v; deauth: %v)",
			errNDSAuthOutcomeUnknown, lastError, stateErr, deauthErr,
		)
	}
	return false, false, fmt.Errorf(
		"%w (auth: %v; client identity/state did not match; deauth: %v)",
		errNDSAuthOutcomeUnknown, lastError, deauthErr,
	)
}

type ndsAuthLimits struct {
	UploadRate    int64
	DownloadRate  int64
	UploadQuota   int64
	DownloadQuota int64
}

// findNDSUCISection finds the first UCI section whose type is "opennds".
// It supports both named sections such as "setup" and anonymous sections
// such as "@opennds[0]".
func findNDSUCISection(data []byte) (string, error) {
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.Trim(strings.TrimSpace(value), `"'`) != "opennds" {
			continue
		}

		prefix, section, ok := strings.Cut(key, ".")
		if ok && prefix == "opennds" && section != "" &&
			!strings.ContainsAny(section, " \t\r\n") {
			return section, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", errors.New("no OpenNDS UCI section found")
}

func readNDSUCIInteger(section, option string, bitSize int) (int64, error) {
	key := "opennds." + section + "." + option
	output, err := exec.Command("uci", "-q", "get", key).Output()
	if err != nil {
		// UCI exit status 1 means the optional setting is unset. OpenNDS
		// documents zero as the default for these four options.
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return 0, nil
		}
		return 0, fmt.Errorf("read %s: %w", key, err)
	}

	value := strings.TrimSpace(string(output))
	if value == "" {
		return 0, fmt.Errorf("%s is set but empty", key)
	}

	number, err := strconv.ParseInt(value, 10, bitSize)
	if err != nil || number < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer", key)
	}
	return number, nil
}

// parseNDSAuthLimits reads only the first configured OpenNDS instance from
// one "uci show opennds" snapshot. Unset options retain OpenNDS' documented
// zero defaults; malformed configured values fail closed.
func parseNDSAuthLimits(data []byte) (ndsAuthLimits, error) {
	section, err := findNDSUCISection(data)
	if err != nil {
		return ndsAuthLimits{}, err
	}

	prefix := "opennds." + section + "."
	limits := ndsAuthLimits{}
	seen := make(map[string]bool, 4)

	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		key, raw, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if !strings.HasPrefix(key, prefix) {
			continue
		}

		option := strings.TrimPrefix(key, prefix)
		bitSize := 0
		switch option {
		case "uploadrate", "downloadrate":
			bitSize = 32
		case "uploadquota", "downloadquota":
			bitSize = 64
		default:
			continue
		}
		if seen[option] {
			return ndsAuthLimits{}, fmt.Errorf("duplicate OpenNDS option %s", option)
		}
		seen[option] = true

		value, decodeErr := decodeUCIShowValue(raw)
		if decodeErr != nil {
			return ndsAuthLimits{}, fmt.Errorf("decode OpenNDS option %s: %w", option, decodeErr)
		}
		number, parseErr := strconv.ParseInt(strings.TrimSpace(value), 10, bitSize)
		if parseErr != nil || number < 0 {
			return ndsAuthLimits{}, fmt.Errorf("OpenNDS option %s must be a non-negative integer", option)
		}

		switch option {
		case "uploadrate":
			limits.UploadRate = number
		case "downloadrate":
			limits.DownloadRate = number
		case "uploadquota":
			limits.UploadQuota = number
		case "downloadquota":
			limits.DownloadQuota = number
		}
	}
	if err := scanner.Err(); err != nil {
		return ndsAuthLimits{}, err
	}
	return limits, nil
}

// readNDSAuthLimits reads values that ndsctl auth would otherwise inherit.
// One UCI snapshot replaces the previous five subprocesses per authorization.
func readNDSAuthLimits() (ndsAuthLimits, error) {
	output, err := exec.Command("uci", "-q", "show", "opennds").Output()
	if err != nil {
		return ndsAuthLimits{}, fmt.Errorf("read OpenNDS UCI configuration: %w", err)
	}
	return parseNDSAuthLimits(output)
}

// selectNDSAuthLimits preserves the existing OpenLink override semantics.
// If either OpenLink global rate is nonzero, both directions use OpenLink's
// configured values. Otherwise, both retain OpenNDS's configured defaults.
func selectNDSAuthLimits(
	openlinkUpload, openlinkDownload int64,
	ndsDefaults ndsAuthLimits,
) ndsAuthLimits {
	result := ndsDefaults
	if openlinkUpload != 0 || openlinkDownload != 0 {
		result.UploadRate = openlinkUpload
		result.DownloadRate = openlinkDownload
	}
	return result
}

// validateVoucherSpeedLimits validates optional per-voucher rate overrides.
// Zero means inherit the already-resolved global OpenLink/openNDS rate.
func validateVoucherSpeedLimits(voucher Voucher) error {
	const maxRate = 2147483647
	if voucher.UploadLimit < 0 || voucher.UploadLimit > maxRate {
		return errors.New("voucher upload limit must be between 0 and 2147483647")
	}
	if voucher.DownloadLimit < 0 || voucher.DownloadLimit > maxRate {
		return errors.New("voucher download limit must be between 0 and 2147483647")
	}
	return nil
}

// selectVoucherNDSAuthLimits overlays each non-zero voucher rate independently.
// Unspecified directions retain the existing global OpenLink/openNDS result.
func selectVoucherNDSAuthLimits(voucher Voucher, inherited ndsAuthLimits) ndsAuthLimits {
	result := inherited
	if voucher.UploadLimit > 0 {
		result.UploadRate = int64(voucher.UploadLimit)
	}
	if voucher.DownloadLimit > 0 {
		result.DownloadRate = int64(voucher.DownloadLimit)
	}
	return result
}

// voucherSessionMinutesRemaining returns the maximum session duration that
// can be granted without extending a voucher beyond its original first-use
// expiry. OpenNDS ndsctl auth accepts this explicit duration in minutes.
func voucherSessionMinutesRemaining(voucher Voucher, now time.Time) (int, error) {
	if voucher.Duration <= 0 {
		return 0, errors.New("voucher duration must be greater than zero")
	}
	if voucher.StartTime.IsZero() {
		return voucher.Duration, nil
	}

	// Voucher duration is bounded to a signed 32-bit minute count by the
	// package's input validators, so this seconds conversion is safe.
	durationSeconds := int64(voucher.Duration) * 60
	remainingSeconds := voucher.StartTime.Unix() + durationSeconds - now.Unix()
	if remainingSeconds < 60 {
		return 0, errors.New("voucher duration has expired or less than one minute remains")
	}

	remainingMinutes := remainingSeconds / 60
	if remainingMinutes > int64(voucher.Duration) {
		// A backwards system-clock adjustment must not extend the original
		// grant beyond its configured total duration.
		remainingMinutes = int64(voucher.Duration)
	}
	return int(remainingMinutes), nil
}

// buildNDSAuthArgs uses the current wall-clock time when calculating a
// reconnect's remaining session duration.
func buildNDSAuthArgs(
	target string,
	voucher Voucher,
	limits ndsAuthLimits,
	deviceHash string,
) ([]string, error) {
	return buildNDSAuthArgsAt(target, voucher, limits, deviceHash, time.Now())
}

// buildNDSAuthArgsAt always supplies all positional values before custom data.
// The custom string is intentionally comma-free because ndsctl parses
// arguments using commas. It identifies the voucher and hashed browser ID.
func buildNDSAuthArgsAt(
	target string,
	voucher Voucher,
	limits ndsAuthLimits,
	deviceHash string,
	now time.Time,
) ([]string, error) {
	if target == "" || len(target) > 256 ||
		strings.ContainsAny(target, ",\r\n\t ") ||
		target == "undefined" || target == "null" {
		return nil, errors.New("invalid openNDS authorization target")
	}
	if voucher.ID <= 0 || voucher.Duration <= 0 {
		return nil, errors.New("invalid voucher ID or duration")
	}
	sessionMinutes, err := voucherSessionMinutesRemaining(voucher, now)
	if err != nil {
		return nil, err
	}
	if err := validateVoucherSpeedLimits(voucher); err != nil {
		return nil, err
	}
	if err := validateVoucherIdleTimeout(voucher.IdleTimeout); err != nil {
		return nil, err
	}
	if len(deviceHash) != 64 {
		return nil, errors.New("invalid device hash")
	}
	if _, err := hex.DecodeString(deviceHash); err != nil {
		return nil, errors.New("invalid device hash")
	}
	if limits.UploadRate < 0 || limits.UploadRate > 2147483647 ||
		limits.DownloadRate < 0 || limits.DownloadRate > 2147483647 ||
		limits.UploadQuota < 0 || limits.DownloadQuota < 0 {
		return nil, errors.New("invalid OpenNDS rate or quota value")
	}

	custom := fmt.Sprintf("ol1:%d:%s", voucher.ID, strings.ToLower(deviceHash))
	if len(custom) > 256 || strings.Contains(custom, ",") {
		return nil, errors.New("OpenNDS custom data is invalid or too long")
	}

	return []string{
		"auth",
		target,
		strconv.Itoa(sessionMinutes),
		strconv.FormatInt(limits.UploadRate, 10),
		strconv.FormatInt(limits.DownloadRate, 10),
		strconv.FormatInt(limits.UploadQuota, 10),
		strconv.FormatInt(limits.DownloadQuota, 10),
		custom,
		// openNDS 12 consumes the trailing ninth argument. openNDS 11.2 ignores it.
		strconv.Itoa(voucher.IdleTimeout),
	}, nil
}
