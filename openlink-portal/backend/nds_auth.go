package main

import (
	"bufio"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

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

// buildNDSAuthArgs always supplies all positional values before custom data.
// The custom string is intentionally comma-free because ndsctl parses
// arguments using commas. It identifies the voucher and hashed browser ID.
func buildNDSAuthArgs(
	target string,
	voucher Voucher,
	limits ndsAuthLimits,
	deviceHash string,
) ([]string, error) {
	if target == "" || len(target) > 256 ||
		strings.ContainsAny(target, ",\r\n\t ") ||
		target == "undefined" || target == "null" {
		return nil, errors.New("invalid openNDS authorization target")
	}
	if voucher.ID <= 0 || voucher.Duration <= 0 {
		return nil, errors.New("invalid voucher ID or duration")
	}
	if err := validateVoucherSpeedLimits(voucher); err != nil {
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
		strconv.Itoa(voucher.Duration),
		strconv.FormatInt(limits.UploadRate, 10),
		strconv.FormatInt(limits.DownloadRate, 10),
		strconv.FormatInt(limits.UploadQuota, 10),
		strconv.FormatInt(limits.DownloadQuota, 10),
		custom,
	}, nil
}
