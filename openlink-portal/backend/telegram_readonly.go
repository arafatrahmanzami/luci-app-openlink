package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	telegramConfigPath       = "/etc/openlink/telegram-bot.json"
	telegramStateFile        = "telegram_bot_state.json"
	telegramAPIBase          = "https://api.telegram.org"
	telegramLongPollSeconds  = 20
	telegramHTTPTimeout      = 30 * time.Second
	telegramMaxResponseBytes = 1 << 20
	telegramMaxUpdates       = 20
	telegramMaxAdmins        = 8
	telegramRateInterval     = 2 * time.Second
	telegramMaxReplyBytes    = 3500
)

type telegramBotConfig struct {
	Enabled             bool    `json:"enabled"`
	BotToken            string  `json:"bot_token"`
	AdminUserIDs        []int64 `json:"admin_user_ids"`
	RemoteAdminEnabled  bool    `json:"remote_admin_enabled"`
	ControlAdminUserIDs []int64 `json:"control_admin_user_ids"`
}

type telegramPersistedState struct {
	Version      int       `json:"version"`
	UpdateOffset int64     `json:"update_offset"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type telegramRuntimeStatus struct {
	Enabled             bool      `json:"enabled"`
	Connected           bool      `json:"connected"`
	AdminCount          int       `json:"admin_count"`
	RemoteAdminEnabled  bool      `json:"remote_admin_enabled"`
	ControlAdminCount   int       `json:"control_admin_count"`
	LastPollAt          time.Time `json:"last_poll_at,omitempty"`
	LastError           string    `json:"last_error,omitempty"`
	Commands            []string  `json:"commands"`
}

type telegramAPIClient struct {
	HTTPClient *http.Client
	BaseURL    string
	Token      string
}

type telegramAPIEnvelope struct {
	OK        bool            `json:"ok"`
	Result    json.RawMessage `json:"result"`
	ErrorCode int             `json:"error_code"`
}

type telegramUpdate struct {
	UpdateID int64            `json:"update_id"`
	Message  *telegramMessage `json:"message,omitempty"`
}

type telegramUser struct {
	ID    int64 `json:"id"`
	IsBot bool  `json:"is_bot"`
}

type telegramChat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type telegramMessage struct {
	From            *telegramUser   `json:"from,omitempty"`
	Chat            telegramChat    `json:"chat"`
	Text            string          `json:"text,omitempty"`
	ForwardDate     int64           `json:"forward_date,omitempty"`
	ForwardFrom     json.RawMessage `json:"forward_from,omitempty"`
	ForwardFromChat json.RawMessage `json:"forward_from_chat,omitempty"`
	ForwardOrigin   json.RawMessage `json:"forward_origin,omitempty"`
	ForwardSender   string          `json:"forward_sender_name,omitempty"`
}

var (
	telegramStatusMu sync.RWMutex
	telegramStatus   = telegramRuntimeStatus{Commands: []string{"/help", "/stats", "/online", "/list", "/users", "/voucher", "/vouchers", "/banned", "/speed", "/top", "/log"}}
)

func validateTelegramBotConfig(config telegramBotConfig) (telegramBotConfig, error) {
	if !config.Enabled {
		config.BotToken = ""
		config.AdminUserIDs = nil
		config.RemoteAdminEnabled = false
		config.ControlAdminUserIDs = nil
		return config, nil
	}
	token := strings.TrimSpace(config.BotToken)
	if len(token) < 20 || len(token) > 256 || !strings.Contains(token, ":") {
		return telegramBotConfig{}, errors.New("Telegram bot token is missing or malformed")
	}
	for _, r := range token {
		if r < 0x21 || r > 0x7e {
			return telegramBotConfig{}, errors.New("Telegram bot token contains invalid characters")
		}
	}
	if len(config.AdminUserIDs) == 0 || len(config.AdminUserIDs) > telegramMaxAdmins {
		return telegramBotConfig{}, fmt.Errorf("configure between 1 and %d Telegram administrator IDs", telegramMaxAdmins)
	}
	seen := make(map[int64]struct{}, len(config.AdminUserIDs))
	for _, id := range config.AdminUserIDs {
		if id <= 0 {
			return telegramBotConfig{}, errors.New("Telegram administrator IDs must be positive integers")
		}
		if _, exists := seen[id]; exists {
			return telegramBotConfig{}, errors.New("Telegram administrator IDs must be unique")
		}
		seen[id] = struct{}{}
	}
	if len(config.ControlAdminUserIDs) > telegramMaxAdmins {
		return telegramBotConfig{}, fmt.Errorf("configure no more than %d Telegram control administrator IDs", telegramMaxAdmins)
	}
	controlSeen := make(map[int64]struct{}, len(config.ControlAdminUserIDs))
	for _, id := range config.ControlAdminUserIDs {
		if id <= 0 {
			return telegramBotConfig{}, errors.New("Telegram control administrator IDs must be positive integers")
		}
		if _, exists := controlSeen[id]; exists {
			return telegramBotConfig{}, errors.New("Telegram control administrator IDs must be unique")
		}
		if _, allowed := seen[id]; !allowed {
			return telegramBotConfig{}, errors.New("each control administrator must also be in admin_user_ids")
		}
		controlSeen[id] = struct{}{}
	}
	if config.RemoteAdminEnabled && len(config.ControlAdminUserIDs) == 0 {
		return telegramBotConfig{}, errors.New("remote Telegram administration requires an explicit control_admin_user_ids allowlist")
	}
	config.BotToken = token
	return config, nil
}

func readTelegramBotConfig(path string) (telegramBotConfig, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return telegramBotConfig{Enabled: false}, nil
		}
		return telegramBotConfig{}, errors.New("could not inspect Telegram configuration file")
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		return telegramBotConfig{}, errors.New("Telegram configuration must be a regular mode-0600 secret file")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 {
		return telegramBotConfig{}, errors.New("Telegram configuration file must be owned by root")
	}
	file, err := os.Open(path)
	if err != nil {
		return telegramBotConfig{}, errors.New("could not open Telegram configuration file")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil || len(data) > 4096 {
		return telegramBotConfig{}, errors.New("Telegram configuration file is unreadable or too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var config telegramBotConfig
	if err := decoder.Decode(&config); err != nil {
		return telegramBotConfig{}, errors.New("Telegram configuration file is invalid JSON")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return telegramBotConfig{}, errors.New("Telegram configuration must contain exactly one JSON object")
	}
	return validateTelegramBotConfig(config)
}

func telegramStatePath() string {
	return filepath.Join(dataDir, telegramStateFile)
}

func loadTelegramPersistedState() (telegramPersistedState, error) {
	data, err := os.ReadFile(telegramStatePath())
	if errors.Is(err, os.ErrNotExist) {
		return telegramPersistedState{Version: 1}, nil
	}
	if err != nil {
		return telegramPersistedState{}, errors.New("could not read Telegram update state")
	}
	var state telegramPersistedState
	if err := json.Unmarshal(data, &state); err != nil || state.Version != 1 || state.UpdateOffset < 0 {
		return telegramPersistedState{}, errors.New("Telegram update state is invalid")
	}
	return state, nil
}

func saveTelegramPersistedState(state telegramPersistedState) error {
	state.Version = 1
	state.UpdatedAt = time.Now().UTC()
	if err := writeJSONAtomic(telegramStatePath(), state, 0600); err != nil {
		return errors.New("could not persist Telegram update offset")
	}
	return nil
}

func newTelegramAPIClient(token string, httpClient *http.Client, baseURL string) telegramAPIClient {
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: telegramHTTPTimeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	if baseURL == "" {
		baseURL = telegramAPIBase
	}
	return telegramAPIClient{HTTPClient: httpClient, BaseURL: strings.TrimRight(baseURL, "/"), Token: token}
}

func (client telegramAPIClient) call(ctx context.Context, method string, values url.Values, destination interface{}) error {
	if client.Token == "" || method == "" {
		return errors.New("Telegram API client is not configured")
	}
	endpoint := client.BaseURL + "/bot" + client.Token + "/" + method
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(values.Encode()))
	if err != nil {
		return errors.New("could not construct Telegram API request")
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client.HTTPClient.Do(request)
	if err != nil {
		return errors.New("Telegram API request failed")
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, telegramMaxResponseBytes+1))
	if err != nil || len(body) > telegramMaxResponseBytes {
		return errors.New("Telegram API response is unreadable or too large")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return errors.New("Telegram API returned an unsuccessful HTTP status")
	}
	var envelope telegramAPIEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil || !envelope.OK {
		return errors.New("Telegram API rejected the request")
	}
	if destination != nil {
		if err := json.Unmarshal(envelope.Result, destination); err != nil {
			return errors.New("Telegram API response format is invalid")
		}
	}
	return nil
}

func (client telegramAPIClient) getUpdates(ctx context.Context, offset int64) ([]telegramUpdate, error) {
	values := url.Values{}
	values.Set("offset", strconv.FormatInt(offset, 10))
	values.Set("limit", strconv.Itoa(telegramMaxUpdates))
	values.Set("timeout", strconv.Itoa(telegramLongPollSeconds))
	values.Set("allowed_updates", "[\"message\"]")
	var updates []telegramUpdate
	if err := client.call(ctx, "getUpdates", values, &updates); err != nil {
		return nil, err
	}
	return updates, nil
}

func (client telegramAPIClient) sendMessage(ctx context.Context, chatID int64, message string) error {
	if chatID <= 0 || strings.TrimSpace(message) == "" || len(message) > telegramMaxReplyBytes {
		return errors.New("Telegram reply is invalid")
	}
	values := url.Values{}
	values.Set("chat_id", strconv.FormatInt(chatID, 10))
	values.Set("text", message)
	values.Set("disable_web_page_preview", "true")
	return client.call(ctx, "sendMessage", values, nil)
}

func telegramAuthorizedAdmin(config telegramBotConfig, userID int64) bool {
	if userID <= 0 {
		return false
	}
	for _, id := range config.AdminUserIDs {
		if userID == id {
			return true
		}
	}
	return false
}

func telegramMessageIsForwarded(message telegramMessage) bool {
	return message.ForwardDate != 0 ||
		len(message.ForwardFrom) > 0 ||
		len(message.ForwardFromChat) > 0 ||
		len(message.ForwardOrigin) > 0 ||
		message.ForwardSender != ""
}

func telegramCommandName(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return ""
	}
	command := strings.TrimPrefix(fields[0], "/")
	if at := strings.IndexByte(command, '@'); at >= 0 {
		command = command[:at]
	}
	return strings.ToLower(command)
}

func telegramFormatBytes(value uint64) string {
	const kib = uint64(1024)
	const mib = kib * 1024
	const gib = mib * 1024
	switch {
	case value >= gib:
		return fmt.Sprintf("%.2f GiB", float64(value)/float64(gib))
	case value >= mib:
		return fmt.Sprintf("%.2f MiB", float64(value)/float64(mib))
	case value >= kib:
		return fmt.Sprintf("%.1f KiB", float64(value)/float64(kib))
	default:
		return fmt.Sprintf("%d B", value)
	}
}

func telegramSafeDisplayText(value string, maxRunes int) string {
	value = strings.TrimSpace(value)
	var builder strings.Builder
	count := 0
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if count >= maxRunes {
			break
		}
		builder.WriteRune(r)
		count++
	}
	return strings.TrimSpace(builder.String())
}

func telegramMaskedMAC(value string) string {
	mac, err := net.ParseMAC(strings.TrimSpace(value))
	if err != nil || len(mac) != 6 {
		return "MAC unavailable"
	}
	canonical := strings.ToLower(mac.String())
	return "**:**:**:" + canonical[9:]
}

func telegramVoucherStatus(voucher Voucher, now time.Time) (string, string) {
	if !voucher.IsUsed {
		if !voucher.Expiration.IsZero() {
			if now.After(voucher.Expiration) {
				return "expired unused", voucher.Expiration.UTC().Format(time.RFC3339)
			}
			return "unused", voucher.Expiration.UTC().Format(time.RFC3339)
		}
		return "unused", "not started"
	}
	if voucher.Duration > 0 && !voucher.StartTime.IsZero() {
		expires := voucher.StartTime.Add(time.Duration(voucher.Duration) * time.Minute)
		status := "active"
		if !now.Before(expires) {
			status = "expired"
		}
		return status, expires.UTC().Format(time.RFC3339)
	}
	if !voucher.Expiration.IsZero() {
		return "redeemed", voucher.Expiration.UTC().Format(time.RFC3339)
	}
	return "redeemed", "expiry unavailable"
}

func buildTelegramUsersReply(views []adminSessionView, labels map[string]string, labelsAvailable bool) string {
	if len(views) == 0 {
		return "No OpenNDS guest clients are present in the current snapshot."
	}
	lines := make([]string, 0, 10)
	for i, view := range views {
		if i >= 10 {
			break
		}
		name := telegramSafeDisplayText(labels[strings.ToLower(view.MAC)], 40)
		if name == "" {
			name = "Guest device"
		}
		address := view.IP
		if address == "" || net.ParseIP(address) == nil {
			address = "address unavailable"
		}
		details := view.State
		if view.VoucherLinked {
			details += " · voucher #" + strconv.Itoa(view.VoucherID)
			if view.ExpiresAt != nil {
				details += " · expires " + view.ExpiresAt.UTC().Format(time.RFC3339)
			}
		} else if view.Allowlisted {
			details += " · OpenLink allowlist"
		} else {
			details += " · no verified voucher link"
		}
		lines = append(lines, fmt.Sprintf("%s (%s) — %s — %s",
			name, telegramMaskedMAC(view.MAC), address, details))
	}
	reply := fmt.Sprintf("Current OpenNDS clients: %d\n%s", len(views), strings.Join(lines, "\n"))
	if len(views) > len(lines) {
		reply += fmt.Sprintf("\nShowing %d of %d clients.", len(lines), len(views))
	}
	if !labelsAvailable {
		reply += "\nSome saved device/allowlist labels were unavailable."
	}
	return reply
}

func telegramUsersReply() string {
	clients, err := readAdminOpenNDSClients()
	if err != nil {
		return "OpenNDS user snapshot is unavailable."
	}
	vouchers, err := getVouchers()
	if err != nil {
		return "Voucher/session metadata is unavailable."
	}
	views := buildAdminSessionViews(clients, vouchers, time.Now())
	macAllowlistMu.Lock()
	allowlist, allowlistErr := loadMACAllowlistStateLocked()
	macAllowlistMu.Unlock()
	if allowlistErr == nil {
		annotateAdminSessionAllowlistState(views, allowlist)
	}
	labels := make(map[string]string)
	adminDevicesMu.Lock()
	registry, registryErr := loadAdminDeviceRegistryLocked()
	adminDevicesMu.Unlock()
	if registryErr == nil {
		for _, device := range registry.Devices {
			labels[strings.ToLower(device.MAC)] = device.Name
		}
	}
	return buildTelegramUsersReply(views, labels, allowlistErr == nil && registryErr == nil)
}

func buildTelegramVouchersReply(vouchers []Voucher, now time.Time) string {
	if len(vouchers) == 0 {
		return "No voucher records are stored."
	}
	active, unused, expired := 0, 0, 0
	lines := make([]string, 0, 10)
	for _, voucher := range vouchers {
		status, expiry := telegramVoucherStatus(voucher, now)
		switch status {
		case "active":
			active++
		case "unused":
			unused++
		case "expired", "expired unused":
			expired++
		}
		if len(lines) < 10 {
			name := telegramSafeDisplayText(voucher.Name, 40)
			if name == "" {
				name = "Voucher plan"
			}
			lines = append(lines, fmt.Sprintf("#%d %s — %s — %d min — %s",
				voucher.ID, name, status, voucher.Duration, expiry))
		}
	}
	reply := fmt.Sprintf("Voucher records: %d · active: %d · unused: %d · expired: %d\nVoucher codes are intentionally not returned.\n%s",
		len(vouchers), active, unused, expired, strings.Join(lines, "\n"))
	if len(vouchers) > len(lines) {
		reply += fmt.Sprintf("\nShowing %d of %d records.", len(lines), len(vouchers))
	}
	return reply
}

func telegramVouchersReply(now time.Time) string {
	vouchers, err := getVouchers()
	if err != nil {
		return "Voucher records are unavailable."
	}
	return buildTelegramVouchersReply(vouchers, now)
}

func telegramBlockedReply() string {
	blockedDeviceMu.Lock()
	state, err := loadBlockedDeviceStateLocked()
	blockedDeviceMu.Unlock()
	if err != nil {
		return "Blocked-device state is unavailable."
	}
	enforcement := "disabled"
	if state.Enabled {
		switch {
		case blockedStateNeedsApply(state):
			enforcement = "pending Apply"
		case !state.Applied || state.AppliedBridge == "" || len(state.AppliedPorts) == 0:
			enforcement = "not applied"
		default:
			bridge, bridgeErr := readOpenNDSGatewayBridge(blockedExecRunner{}, nil)
			if bridgeErr != nil || bridge != state.AppliedBridge {
				enforcement = "stale — OpenNDS bridge unavailable or changed"
			} else {
				ports, portsErr := readOpenNDSBridgePorts(bridge, nil)
				if portsErr != nil || !equalBlockedPorts(ports, state.AppliedPorts) {
					enforcement = "stale — guest bridge ports changed"
				} else if _, verifyErr := inspectBlockedNFTTable(blockedExecRunner{}, ports, state.AppliedMACs); verifyErr != nil {
					enforcement = "unverified — active nftables policy could not be confirmed"
				} else {
					enforcement = "active"
				}
			}
		}
	}
	if len(state.Devices) == 0 {
		return "Saved blocked devices: 0\nEnforcement: " + enforcement
	}
	lines := make([]string, 0, 10)
	for i, device := range state.Devices {
		if i >= 10 {
			break
		}
		name := telegramSafeDisplayText(device.Name, 40)
		if name == "" {
			name = "Unnamed device"
		}
		reason := telegramSafeDisplayText(device.Reason, 48)
		line := name + " (" + telegramMaskedMAC(device.MAC) + ")"
		if reason != "" {
			line += " — " + reason
		}
		lines = append(lines, line)
	}
	reply := fmt.Sprintf("Saved blocked devices: %d\nPolicy: %s\n%s",
		len(state.Devices), enforcement, strings.Join(lines, "\n"))
	if len(state.Devices) > len(lines) {
		reply += fmt.Sprintf("\nShowing %d of %d devices.", len(lines), len(state.Devices))
	}
	return reply
}

func buildTelegramTopVoucherUsageReply(report adminDataReportResponse) string {
	if !report.PeriodUsageAvailable {
		return "Daily quota ledger unavailable: " + report.PeriodUsageReason
	}
	if len(report.TopDailyVoucherUsage) == 0 {
		return "No daily recurring quota policies are currently configured."
	}
	lines := make([]string, 0, 5)
	for i, row := range report.TopDailyVoucherUsage {
		if i >= 5 {
			break
		}
		name := telegramSafeDisplayText(row.PlanName, 36)
		if name == "" {
			name = "Voucher #" + strconv.Itoa(row.VoucherID)
		}
		lines = append(lines, fmt.Sprintf("%s — ↑ %s / ↓ %s (settled)",
			name, telegramFormatBytes(row.DailyUploadUsedBytes), telegramFormatBytes(row.DailyDownloadUsedBytes)))
	}
	return "Top daily voucher quota usage (voucher-level, not a per-device ranking):\n" + strings.Join(lines, "\n")
}

func telegramTopVoucherUsageReply() string {
	report, err := readAdminDataReport(time.Now())
	if err != nil {
		return "Voucher data report is unavailable."
	}
	return buildTelegramTopVoucherUsageReply(report)
}

func telegramRateLimitText(value *uint64) string {
	if value == nil {
		return "unlimited/not reported"
	}
	return strconv.FormatUint(*value, 10) + " kbit/s"
}

func telegramQuotaText(value *uint64) string {
	if value == nil {
		return "unlimited/not reported"
	}
	return strconv.FormatUint(*value, 10) + " kB"
}

func buildTelegramSpeedReply(clients []adminOpenNDSClientRecord) string {
	lines := make([]string, 0, 10)
	authenticated := 0
	for _, client := range clients {
		if client.State != ndsStateAuthenticated {
			continue
		}
		authenticated++
		if len(lines) >= 10 {
			continue
		}
		lines = append(lines, fmt.Sprintf(
			"%s — ↓ %s · ↑ %s — quota ↓ %s · ↑ %s",
			telegramMaskedMAC(client.MAC),
			telegramRateLimitText(client.DownloadRateLimitKbps),
			telegramRateLimitText(client.UploadRateLimitKbps),
			telegramQuotaText(client.DownloadQuotaKB),
			telegramQuotaText(client.UploadQuotaKB),
		))
	}
	if authenticated == 0 {
		return "No authenticated OpenNDS sessions are present."
	}
	reply := fmt.Sprintf("Current OpenNDS session policy (read-only): %d authenticated sessions\n%s",
		authenticated, strings.Join(lines, "\n"))
	if authenticated > len(lines) {
		reply += fmt.Sprintf("\nShowing %d of %d sessions.", len(lines), authenticated)
	}
	reply += "\nThese are configured session thresholds/quotas, not measured Wi-Fi link speed. This command does not change policy."
	return reply
}

func telegramSpeedReply() string {
	clients, err := readAdminOpenNDSClients()
	if err != nil {
		return "OpenNDS session policy is unavailable."
	}
	return buildTelegramSpeedReply(clients)
}

func telegramReadOnlyReply(command string) (string, error) {
	switch command {
	case "help":
		return "OpenLink administrator bot\n/help — show commands\n/stats — voucher and guest status counts\n/online — current OpenNDS guest clients\n/list — alias for the current user/session list\n/users — current clients and verified session summary\n/voucher — alias for voucher metadata (no codes)\n/vouchers — voucher metadata and lifecycle states (no codes)\n/speed — read current OpenNDS session rate/quota policy\n/banned — saved denylist and verified enforcement state\n/top — daily voucher quota usage (not per-device)\n/log — latest local operational events\n/panel — show remote OpenLink panel access and command reference\n/get <resource> — read an allowed admin-panel resource\n/post <action> <JSON> — prepare an approved panel change (control admins only)\n/confirm <code> — execute the prepared change once\n/cancel — discard your pending change\n\nRemote writes are separately disabled by default and require a control-admin allowlist. No arbitrary shell or router commands are exposed.", nil

	case "stats":
		vouchers, err := getVouchers()
		if err != nil {
			return "OpenLink status is partially unavailable: voucher data could not be read.", nil
		}
		used := 0
		for _, voucher := range vouchers {
			if voucher.IsUsed {
				used++
			}
		}
		clients, clientErr := readAdminOpenNDSClients()
		if clientErr != nil {
			return fmt.Sprintf("Voucher records: %d\nRedeemed: %d\nUnused: %d\nOpenNDS clients: unavailable", len(vouchers), used, len(vouchers)-used), nil
		}
		authenticated, preauthenticated := 0, 0
		for _, client := range clients {
			switch client.State {
			case ndsStateAuthenticated:
				authenticated++
			case ndsStatePreauthenticated:
				preauthenticated++
			}
		}
		summary := readAdminDashboardDeviceSummary(clients, true)
		allowed := "unavailable"
		if summary.AllowlistAvailable {
			allowed = strconv.Itoa(summary.AllowlistSavedCount)
		}
		blocked := "unavailable"
		if summary.BlockedStateAvailable {
			blocked = strconv.Itoa(summary.BlockedSavedCount)
		}
		return fmt.Sprintf("Voucher records: %d\nRedeemed: %d\nUnused: %d\nOpenNDS authenticated: %d\nOpenNDS pre-authenticated: %d\nSaved allowed devices: %s\nSaved blocked devices: %s\nSnapshot: %s",
			len(vouchers), used, len(vouchers)-used, authenticated, preauthenticated, allowed, blocked, time.Now().UTC().Format(time.RFC3339)), nil

	case "online":
		clients, err := readAdminOpenNDSClients()
		if err != nil {
			return "OpenNDS client snapshot is unavailable.", nil
		}
		authenticated, preauthenticated := 0, 0
		lines := make([]string, 0, 12)
		for _, client := range clients {
			switch client.State {
			case ndsStateAuthenticated:
				authenticated++
			case ndsStatePreauthenticated:
				preauthenticated++
			}
			if len(lines) < 10 {
				address := client.IP
				if address == "" || net.ParseIP(address) == nil {
					address = "address unavailable"
				}
				lines = append(lines, fmt.Sprintf("%s — %s", address, client.State))
			}
		}
		header := fmt.Sprintf("OpenNDS clients: %d\nAuthenticated: %d\nPre-authenticated: %d", len(clients), authenticated, preauthenticated)
		if len(lines) == 0 {
			return header + "\nNo clients in the current snapshot.", nil
		}
		return header + "\n\n" + strings.Join(lines, "\n"), nil

	case "list", "users":
		return telegramUsersReply(), nil

	case "voucher", "vouchers":
		return telegramVouchersReply(time.Now()), nil

	case "banned":
		return telegramBlockedReply(), nil

	case "speed":
		return telegramSpeedReply(), nil

	case "top":
		return telegramTopVoucherUsageReply(), nil

	case "log":
		adminNotificationsMu.Lock()
		state, err := loadAdminNotificationStateLocked()
		adminNotificationsMu.Unlock()
		if err != nil {
			return "Local notification feed is unavailable.", nil
		}
		response := adminNotificationsResponseForState(state)
		if len(response.Notifications) == 0 {
			return "No local operational events are stored.", nil
		}
		lines := make([]string, 0, 5)
		for i, item := range response.Notifications {
			if i >= 5 {
				break
			}
			lines = append(lines, item.CreatedAt.UTC().Format("01-02 15:04")+" "+item.Type+": "+item.Message)
		}
		return strings.Join(lines, "\n"), nil
	default:
		return "Unknown command. Use /help for the read-only command list.", nil
	}
}

func recordTelegramReadOnlyAction(command string) {
	safeCommand := "unrecognized"
	switch command {
	case "help", "stats", "online", "list", "users", "voucher", "vouchers", "banned", "speed", "top", "log", "panel", "get":
		safeCommand = command
	}
	if err := recordAdminNotification(adminNotification{
		Type:     "telegram_readonly_command",
		Severity: "info",
		Message:  "An allowlisted Telegram administrator requested the read-only command /" + safeCommand + ".",
		Source:   "telegram_admin",
	}); err != nil {
		log.Printf("OpenLink Telegram command audit notification could not be saved")
	}
}

func processTelegramUpdate(
	ctx context.Context,
	client telegramAPIClient,
	config telegramBotConfig,
	state *telegramPersistedState,
	update telegramUpdate,
	lastCommand map[int64]time.Time,
	now time.Time,
) error {
	if state == nil || update.UpdateID < 0 {
		return errors.New("Telegram update state or identifier is invalid")
	}
	if update.UpdateID < state.UpdateOffset {
		return nil
	}
	message := update.Message
	if message != nil && message.From != nil && !message.From.IsBot &&
		message.Chat.Type == "private" && message.Chat.ID == message.From.ID &&
		telegramAuthorizedAdmin(config, message.From.ID) &&
		!telegramMessageIsForwarded(*message) && len(message.Text) <= telegramMaxCommandBytes {
		if last, exists := lastCommand[message.From.ID]; exists && now.Sub(last) < telegramRateInterval {
			if err := client.sendMessage(ctx, message.Chat.ID, "Please wait before sending another command."); err != nil {
				return err
			}
		} else {
			command := telegramCommandName(message.Text)
			reply, handled, err := telegramRemoteAdminCommand(config, message.From.ID, message.Text, now)
			if err != nil {
				return errors.New("could not process Telegram administrator command")
			}
			if !handled {
				reply, err = telegramReadOnlyReply(command)
				if err != nil {
					return errors.New("could not build Telegram status response")
				}
				recordTelegramReadOnlyAction(command)
			}
			if err := client.sendMessage(ctx, message.Chat.ID, reply); err != nil {
				return err
			}
			lastCommand[message.From.ID] = now
		}
	}
	state.UpdateOffset = update.UpdateID + 1
	if err := saveTelegramPersistedState(*state); err != nil {
		return err
	}
	return nil
}

func updateTelegramRuntimeStatus(enabled, connected bool, adminCount int, lastPoll time.Time, lastError string) {
	telegramStatusMu.Lock()
	telegramStatus = telegramRuntimeStatus{
		Enabled: enabled, Connected: connected, AdminCount: adminCount,
		LastPollAt: lastPoll, LastError: lastError,
		Commands: []string{"/help", "/stats", "/online", "/list", "/users", "/voucher", "/vouchers", "/banned", "/speed", "/top", "/log", "/panel", "/get", "/post", "/confirm", "/cancel"},
	}
	telegramStatusMu.Unlock()
}

func getTelegramRuntimeStatus() telegramRuntimeStatus {
	telegramStatusMu.RLock()
	defer telegramStatusMu.RUnlock()
	status := telegramStatus
	status.Commands = append([]string(nil), status.Commands...)
	return status
}

func waitTelegramBackoff(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func runTelegramRemoteControl(ctx context.Context, config telegramBotConfig, client telegramAPIClient) {
	state, err := loadTelegramPersistedState()
	if err != nil {
		updateTelegramRuntimeStatus(true, false, len(config.AdminUserIDs), time.Time{}, "Telegram state unavailable")
		log.Printf("OpenLink Telegram remote status disabled: update state unavailable")
		return
	}
	lastCommand := make(map[int64]time.Time)
	backoff := 2 * time.Second
	lastPoll := time.Time{}
	updateTelegramRuntimeStatus(true, false, len(config.AdminUserIDs), lastPoll, "")
	for {
		updates, pollErr := client.getUpdates(ctx, state.UpdateOffset)
		if pollErr != nil {
			updateTelegramRuntimeStatus(true, false, len(config.AdminUserIDs), lastPoll, "Telegram connection unavailable")
			if !waitTelegramBackoff(ctx, backoff) {
				return
			}
			backoff *= 2
			if backoff > 2*time.Minute {
				backoff = 2 * time.Minute
			}
			continue
		}
		lastPoll = time.Now().UTC()
		updateTelegramRuntimeStatus(true, true, len(config.AdminUserIDs), lastPoll, "")
		processFailed := false
		for _, update := range updates {
			if err := processTelegramUpdate(ctx, client, config, &state, update, lastCommand, time.Now()); err != nil {
				updateTelegramRuntimeStatus(true, false, len(config.AdminUserIDs), lastPoll, "Telegram update could not be processed")
				processFailed = true
				break
			}
		}
		if processFailed {
			if !waitTelegramBackoff(ctx, backoff) {
				return
			}
			backoff *= 2
			if backoff > 2*time.Minute {
				backoff = 2 * time.Minute
			}
			continue
		}
		backoff = 2 * time.Second
	}
}

func startTelegramRemoteControl() {
	config, err := readTelegramBotConfig(telegramConfigPath)
	if err != nil {
		updateTelegramRuntimeStatus(false, false, 0, time.Time{}, "Telegram configuration is invalid")
		log.Printf("OpenLink Telegram remote control remains disabled: configuration validation failed")
		return
	}
	if !config.Enabled {
		updateTelegramRuntimeStatus(false, false, 0, time.Time{}, "")
		return
	}
	updateTelegramRuntimeStatus(true, false, len(config.AdminUserIDs), time.Time{}, "")
	client := newTelegramAPIClient(config.BotToken, nil, "")
	go runTelegramRemoteControl(context.Background(), config, client)
	log.Printf("OpenLink optional Telegram bot enabled for %d monitoring administrators (remote writes enabled: %t)", len(config.AdminUserIDs), config.RemoteAdminEnabled)
}

func adminTelegramStatusHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"GET required"}`, http.StatusMethodNotAllowed)
		return
	}
	status := getTelegramRuntimeStatus()
	if config, err := readTelegramBotConfig(telegramConfigPath); err == nil {
		status.RemoteAdminEnabled = config.RemoteAdminEnabled
		status.ControlAdminCount = len(config.ControlAdminUserIDs)
	}
	_ = json.NewEncoder(w).Encode(status)
}
