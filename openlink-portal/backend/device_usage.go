package main

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	deviceUsageLedgerVersion        = 1
	maxDeviceUsageDevices           = 512
	maxDeviceUsageRecentSessions    = 10
	maxDeviceUsageSeenSessionHashes = 32
	maxDeviceUsageLedgerBytes       = 4 << 20
)

var deviceUsageMu sync.Mutex

type deviceUsageLedger struct {
	Version int                 `json:"version"`
	Devices []deviceUsageRecord `json:"devices"`
}

type deviceUsageRecord struct {
	MAC                string               `json:"mac"`
	LastKnownIP        string               `json:"last_known_ip,omitempty"`
	TotalUploadBytes   uint64               `json:"total_upload_bytes"`
	TotalDownloadBytes uint64               `json:"total_download_bytes"`
	SessionCount       uint64               `json:"session_count"`
	FirstSessionAt     time.Time            `json:"first_session_at"`
	LastSessionAt      time.Time            `json:"last_session_at"`
	RecentSessions     []deviceUsageSession `json:"recent_sessions"`
	SeenSessionHashes  []string             `json:"seen_session_hashes"`
}

type deviceUsageSession struct {
	SessionHash       string    `json:"session_hash"`
	StartedAt         time.Time `json:"started_at"`
	EndedAt           time.Time `json:"ended_at"`
	TimesAvailable    bool      `json:"times_available"`
	CountersAvailable bool      `json:"counters_available"`
	UploadBytes       uint64    `json:"upload_bytes"`
	DownloadBytes     uint64    `json:"download_bytes"`
	DeauthReason      string    `json:"deauth_reason"`
}

type adminDeviceUsageSessionView struct {
	StartedAt         time.Time `json:"started_at"`
	EndedAt           time.Time `json:"ended_at"`
	TimesAvailable    bool      `json:"times_available"`
	CountersAvailable bool      `json:"counters_available"`
	UploadBytes       string    `json:"upload_bytes"`
	DownloadBytes     string    `json:"download_bytes"`
	UploadLabel       string    `json:"upload_label"`
	DownloadLabel     string    `json:"download_label"`
	DeauthReason      string    `json:"deauth_reason"`
}

type adminDeviceUsageSummary struct {
	LastKnownIP             string
	LifetimeUploadBytes     string
	LifetimeDownloadBytes   string
	LifetimeUploadLabel     string
	LifetimeDownloadLabel   string
	RecordedSessions        uint64
	FirstRecordedSessionAt  time.Time
	LastRecordedSessionAt   time.Time
	RecentSessions          []adminDeviceUsageSessionView
}

func deviceUsageLedgerPath() string {
	return filepath.Join(dataDir, "device_usage.json")
}

func emptyDeviceUsageLedger() deviceUsageLedger {
	return deviceUsageLedger{Version: deviceUsageLedgerVersion, Devices: []deviceUsageRecord{}}
}

func validDeviceUsageReason(reason string) bool {
	switch reason {
	case "client_deauth", "idle_deauth", "timeout_deauth",
		"upquota_deauth", "downquota_deauth",
		"upload_quota_deauth", "download_quota_deauth",
		"uprate_deauth", "downrate_deauth", "shutdown_deauth",
		"ndsctl_deauth":
		return true
	default:
		return false
	}
}

func validDeviceUsageHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && strings.ToLower(value) == value && len(decoded) == 32
}

func normalizeDeviceUsageLedger(ledger deviceUsageLedger) (deviceUsageLedger, error) {
	if ledger.Version != deviceUsageLedgerVersion || len(ledger.Devices) > maxDeviceUsageDevices {
		return deviceUsageLedger{}, errors.New("device usage ledger version or device count is invalid")
	}
	result := make([]deviceUsageRecord, 0, len(ledger.Devices))
	seenMAC := make(map[string]struct{}, len(ledger.Devices))
	seenSession := make(map[string]string)
	for _, record := range ledger.Devices {
		mac, err := canonicalAdminDeviceMAC(record.MAC)
		if err != nil || record.MAC != mac {
			return deviceUsageLedger{}, errors.New("device usage ledger contains an invalid MAC address")
		}
		if _, exists := seenMAC[mac]; exists {
			return deviceUsageLedger{}, errors.New("device usage ledger contains a duplicate MAC address")
		}
		seenMAC[mac] = struct{}{}
		if record.LastKnownIP != "" {
			ip := net.ParseIP(record.LastKnownIP).To4()
			if ip == nil || ip.String() != record.LastKnownIP {
				return deviceUsageLedger{}, errors.New("device usage ledger contains an invalid IPv4 address")
			}
		}
		if record.SessionCount == 0 || record.FirstSessionAt.IsZero() ||
			record.LastSessionAt.IsZero() || record.FirstSessionAt.After(record.LastSessionAt) ||
			len(record.RecentSessions) > maxDeviceUsageRecentSessions ||
			len(record.SeenSessionHashes) > maxDeviceUsageSeenSessionHashes ||
			uint64(len(record.RecentSessions)) > record.SessionCount {
			return deviceUsageLedger{}, errors.New("device usage ledger contains invalid session totals")
		}
		seenHashes := make(map[string]struct{}, len(record.SeenSessionHashes))
		for _, hash := range record.SeenSessionHashes {
			if !validDeviceUsageHash(hash) {
				return deviceUsageLedger{}, errors.New("device usage ledger contains an invalid session digest")
			}
			if _, exists := seenHashes[hash]; exists {
				return deviceUsageLedger{}, errors.New("device usage ledger contains a duplicate session digest")
			}
			seenHashes[hash] = struct{}{}
			if priorMAC, exists := seenSession[hash]; exists && priorMAC != mac {
				return deviceUsageLedger{}, errors.New("device usage session digest is assigned to multiple devices")
			}
			seenSession[hash] = mac
		}
		for _, session := range record.RecentSessions {
			if !validDeviceUsageHash(session.SessionHash) || session.StartedAt.IsZero() ||
				session.EndedAt.IsZero() || session.StartedAt.After(session.EndedAt) ||
				!validDeviceUsageReason(session.DeauthReason) {
				return deviceUsageLedger{}, errors.New("device usage ledger contains an invalid recent session")
			}
			if _, exists := seenHashes[session.SessionHash]; !exists {
				return deviceUsageLedger{}, errors.New("recent device session is missing its deduplication digest")
			}
		}
		record.RecentSessions = append([]deviceUsageSession(nil), record.RecentSessions...)
		record.SeenSessionHashes = append([]string(nil), record.SeenSessionHashes...)
		result = append(result, record)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].MAC < result[j].MAC })
	ledger.Devices = result
	return ledger, nil
}

func loadDeviceUsageLedgerLocked() (deviceUsageLedger, error) {
	path := deviceUsageLedgerPath()
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return emptyDeviceUsageLedger(), nil
	}
	if err != nil {
		return deviceUsageLedger{}, fmt.Errorf("inspect device usage ledger: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 ||
		info.Mode().Perm()&0077 != 0 || info.Size() <= 0 || info.Size() > maxDeviceUsageLedgerBytes {
		return deviceUsageLedger{}, errors.New("device usage ledger must be a private regular file within its size limit")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return deviceUsageLedger{}, fmt.Errorf("read device usage ledger: %w", err)
	}
	var ledger deviceUsageLedger
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&ledger); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return deviceUsageLedger{}, errors.New("device usage ledger JSON is invalid")
	}
	return normalizeDeviceUsageLedger(ledger)
}

func saveDeviceUsageLedgerLocked(ledger deviceUsageLedger) error {
	normalized, err := normalizeDeviceUsageLedger(ledger)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return fmt.Errorf("encode device usage ledger: %w", err)
	}
	if len(data) > maxDeviceUsageLedgerBytes {
		return errors.New("device usage ledger exceeds its storage limit")
	}
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return fmt.Errorf("create device usage directory: %w", err)
	}
	if err := writeJSONAtomic(deviceUsageLedgerPath(), normalized, 0600); err != nil {
		return fmt.Errorf("persist device usage ledger: %w", err)
	}
	return nil
}

func parseOpenNDSDeauthCounters(incomingText, outgoingText string) (download, upload uint64, available bool, err error) {
	incomingText = strings.TrimSpace(incomingText)
	outgoingText = strings.TrimSpace(outgoingText)
	if incomingText == "" && outgoingText == "" {
		return 0, 0, false, nil
	}
	if incomingText == "" || outgoingText == "" {
		return 0, 0, false, errors.New("OpenNDS deauthentication callback supplied only one byte counter")
	}
	incoming, parseErr := strconv.ParseUint(incomingText, 10, 64)
	if parseErr != nil {
		return 0, 0, false, errors.New("invalid OpenNDS incoming byte counter")
	}
	outgoing, parseErr := strconv.ParseUint(outgoingText, 10, 64)
	if parseErr != nil {
		return 0, 0, false, errors.New("invalid OpenNDS outgoing byte counter")
	}
	// OpenNDS counts client-to-network bytes as outgoing and network-to-client
	// bytes as incoming. Preserve the upload/download convention used by the
	// recurring quota settlement code.
	return incoming, outgoing, true, nil
}

func parseOpenNDSSessionTimes(startText, endText string, fallbackStart, now time.Time) (time.Time, time.Time, bool, error) {
	startText = strings.TrimSpace(startText)
	endText = strings.TrimSpace(endText)
	if startText == "" && endText == "" {
		if fallbackStart.IsZero() || fallbackStart.After(now) {
			fallbackStart = now
		}
		return fallbackStart.UTC(), now.UTC(), false, nil
	}
	if startText == "" || endText == "" {
		return time.Time{}, time.Time{}, false, errors.New("OpenNDS deauthentication callback supplied only one session timestamp")
	}
	startUnix, err := strconv.ParseInt(startText, 10, 64)
	if err != nil || startUnix <= 0 {
		return time.Time{}, time.Time{}, false, errors.New("invalid OpenNDS session start timestamp")
	}
	endUnix, err := strconv.ParseInt(endText, 10, 64)
	if err != nil || endUnix <= 0 {
		return time.Time{}, time.Time{}, false, errors.New("invalid OpenNDS session end timestamp")
	}
	started := time.Unix(startUnix, 0).UTC()
	ended := time.Unix(endUnix, 0).UTC()
	if started.After(ended) || ended.After(now.Add(5*time.Minute)) {
		return time.Time{}, time.Time{}, false, errors.New("OpenNDS session timestamps are inconsistent")
	}
	return started, ended, true, nil
}

func parseDeviceUsageVoucherCustom(custom string) (int, string, bool, error) {
	custom = strings.TrimSpace(custom)
	if custom == "" {
		return 0, "", false, nil
	}
	decoded := custom
	if !strings.HasPrefix(decoded, "ol1:") {
		decodedBytes, decodeErr := base64.StdEncoding.DecodeString(custom)
		if decodeErr != nil {
			decodedBytes, decodeErr = base64.RawStdEncoding.DecodeString(custom)
		}
		if decodeErr != nil {
			return 0, "", false, nil
		}
		decoded = string(decodedBytes)
	}
	if !strings.HasPrefix(decoded, "ol1:") {
		return 0, "", false, nil
	}
	id, deviceHash, err := parseVoucherPeriodQuotaCustom(custom)
	if err != nil {
		return 0, "", false, err
	}
	return id, deviceHash, true, nil
}

// recordOpenNDSDeauthUsage persists the final session counters before the
// voucher binding is cleared. A session token is used only as a SHA-256
// idempotency digest and is never written to persistent history.
func recordOpenNDSDeauthUsage(
	sessionToken, macText, incomingText, outgoingText,
	sessionStartText, sessionEndText, reason, custom string,
	now time.Time,
) error {
	sessionHash, err := voucherPeriodQuotaTokenHash(sessionToken)
	if err != nil {
		return err
	}
	if !validDeviceUsageReason(reason) {
		return errors.New("unsupported OpenNDS deauthentication reason")
	}
	downloadBytes, uploadBytes, countersAvailable, err := parseOpenNDSDeauthCounters(incomingText, outgoingText)
	if err != nil {
		return err
	}

	var binding DeviceBinding
	var voucherID int
	bindingMatches := 0
	dataMutex.RLock()
	for _, voucher := range vouchersCache {
		for _, candidate := range voucher.DeviceBindings {
			if candidate.SessionToken == sessionToken {
				binding = candidate
				voucherID = voucher.ID
				bindingMatches++
			}
		}
	}
	dataMutex.RUnlock()
	if bindingMatches > 1 {
		return errors.New("OpenNDS session token matches multiple voucher bindings")
	}

	customVoucherID, customDeviceHash, hasVoucherCustom, err := parseDeviceUsageVoucherCustom(custom)
	if err != nil {
		return err
	}
	if bindingMatches == 1 {
		if !hasVoucherCustom || customVoucherID != voucherID ||
			(binding.DeviceHash != "" && customDeviceHash != strings.ToLower(binding.DeviceHash)) {
			return errors.New("OpenNDS custom data does not match the active voucher binding")
		}
	} else if hasVoucherCustom {
		voucherID = customVoucherID
	}

	macValue := strings.TrimSpace(macText)
	if macValue == "" && bindingMatches == 1 {
		macValue = binding.MAC
	}
	mac, err := canonicalAdminDeviceMAC(macValue)
	if err != nil {
		return fmt.Errorf("OpenNDS deauthentication MAC: %w", err)
	}
	if bindingMatches == 1 && binding.MAC != "" {
		boundMAC, boundErr := canonicalAdminDeviceMAC(binding.MAC)
		if boundErr != nil || boundMAC != mac {
			return errors.New("OpenNDS deauthentication MAC does not match the active voucher binding")
		}
	}

	lastIP := ""
	if bindingMatches == 1 && binding.IP != "" {
		if ip := net.ParseIP(strings.TrimSpace(binding.IP)).To4(); ip != nil {
			lastIP = ip.String()
		}
	}
	fallbackStart := binding.UpdatedAt
	started, ended, timesAvailable, err := parseOpenNDSSessionTimes(
		sessionStartText, sessionEndText, fallbackStart, now,
	)
	if err != nil {
		return err
	}

	deviceUsageMu.Lock()
	defer deviceUsageMu.Unlock()
	ledger, err := loadDeviceUsageLedgerLocked()
	if err != nil {
		return err
	}
	deviceIndex := -1
	for i := range ledger.Devices {
		if ledger.Devices[i].MAC == mac {
			deviceIndex = i
			break
		}
	}
	for i := range ledger.Devices {
		for _, seen := range ledger.Devices[i].SeenSessionHashes {
			if seen != sessionHash {
				continue
			}
			if ledger.Devices[i].MAC != mac {
				return errors.New("OpenNDS session digest is already assigned to another MAC")
			}
			// A retry of the same BinAuth callback must not add the bytes twice.
			return nil
		}
	}

	if deviceIndex < 0 {
		if len(ledger.Devices) >= maxDeviceUsageDevices {
			return fmt.Errorf("device usage history is limited to %d MAC addresses", maxDeviceUsageDevices)
		}
		ledger.Devices = append(ledger.Devices, deviceUsageRecord{
			MAC: mac, RecentSessions: []deviceUsageSession{}, SeenSessionHashes: []string{},
		})
		deviceIndex = len(ledger.Devices) - 1
	}
	record := &ledger.Devices[deviceIndex]
	if record.SessionCount == ^uint64(0) {
		return errors.New("device usage session counter is exhausted")
	}
	if record.SessionCount == 0 || started.Before(record.FirstSessionAt) {
		record.FirstSessionAt = started
	}
	record.LastSessionAt = ended
	if lastIP != "" {
		record.LastKnownIP = lastIP
	}
	record.SessionCount++
	if countersAvailable {
		record.TotalUploadBytes = saturatingQuotaAdd(record.TotalUploadBytes, uploadBytes)
		record.TotalDownloadBytes = saturatingQuotaAdd(record.TotalDownloadBytes, downloadBytes)
	}
	session := deviceUsageSession{
		SessionHash: sessionHash, StartedAt: started, EndedAt: ended,
		TimesAvailable: timesAvailable, CountersAvailable: countersAvailable,
		UploadBytes: uploadBytes, DownloadBytes: downloadBytes,
		DeauthReason: reason,
	}
	record.RecentSessions = append(record.RecentSessions, session)
	if len(record.RecentSessions) > maxDeviceUsageRecentSessions {
		record.RecentSessions = append([]deviceUsageSession(nil), record.RecentSessions[len(record.RecentSessions)-maxDeviceUsageRecentSessions:]...)
	}
	record.SeenSessionHashes = append(record.SeenSessionHashes, sessionHash)
	if len(record.SeenSessionHashes) > maxDeviceUsageSeenSessionHashes {
		record.SeenSessionHashes = append([]string(nil), record.SeenSessionHashes[len(record.SeenSessionHashes)-maxDeviceUsageSeenSessionHashes:]...)
	}
	return saveDeviceUsageLedgerLocked(ledger)
}

func formatDeviceUsageBytes(value uint64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	amount := float64(value)
	unit := 0
	for amount >= 1024 && unit < len(units)-1 {
		amount /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d %s", value, units[unit])
	}
	return fmt.Sprintf("%.1f %s", amount, units[unit])
}

func readAdminDeviceUsageSummaries() (map[string]adminDeviceUsageSummary, error) {
	deviceUsageMu.Lock()
	defer deviceUsageMu.Unlock()
	ledger, err := loadDeviceUsageLedgerLocked()
	if err != nil {
		return nil, err
	}
	result := make(map[string]adminDeviceUsageSummary, len(ledger.Devices))
	for _, record := range ledger.Devices {
		sessions := make([]adminDeviceUsageSessionView, 0, len(record.RecentSessions))
		for _, session := range record.RecentSessions {
			sessions = append(sessions, adminDeviceUsageSessionView{
				StartedAt: session.StartedAt, EndedAt: session.EndedAt,
				TimesAvailable: session.TimesAvailable, CountersAvailable: session.CountersAvailable,
				UploadBytes:   strconv.FormatUint(session.UploadBytes, 10),
				DownloadBytes: strconv.FormatUint(session.DownloadBytes, 10),
				UploadLabel:   formatDeviceUsageBytes(session.UploadBytes),
				DownloadLabel: formatDeviceUsageBytes(session.DownloadBytes),
				DeauthReason:  session.DeauthReason,
			})
		}
		result[record.MAC] = adminDeviceUsageSummary{
			LastKnownIP:             record.LastKnownIP,
			LifetimeUploadBytes:    strconv.FormatUint(record.TotalUploadBytes, 10),
			LifetimeDownloadBytes:  strconv.FormatUint(record.TotalDownloadBytes, 10),
			LifetimeUploadLabel:    formatDeviceUsageBytes(record.TotalUploadBytes),
			LifetimeDownloadLabel:  formatDeviceUsageBytes(record.TotalDownloadBytes),
			RecordedSessions:       record.SessionCount,
			FirstRecordedSessionAt: record.FirstSessionAt,
			LastRecordedSessionAt:  record.LastSessionAt,
			RecentSessions:         sessions,
		}
	}
	return result, nil
}
