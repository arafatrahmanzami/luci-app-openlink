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
	Enabled       bool    `json:"enabled"`
	BotToken      string  `json:"bot_token"`
	AdminUserIDs  []int64 `json:"admin_user_ids"`
}

type telegramPersistedState struct {
	Version      int       `json:"version"`
	UpdateOffset int64     `json:"update_offset"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type telegramRuntimeStatus struct {
	Enabled       bool      `json:"enabled"`
	Connected     bool      `json:"connected"`
	AdminCount    int       `json:"admin_count"`
	LastPollAt    time.Time `json:"last_poll_at,omitempty"`
	LastError     string    `json:"last_error,omitempty"`
	Commands      []string  `json:"commands"`
}

type telegramAPIClient struct {
	HTTPClient *http.Client
	BaseURL    string
	Token      string
}

type telegramAPIEnvelope struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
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
	From             *telegramUser   `json:"from,omitempty"`
	Chat             telegramChat    `json:"chat"`
	Text             string          `json:"text,omitempty"`
	ForwardDate      int64           `json:"forward_date,omitempty"`
	ForwardFrom      json.RawMessage `json:"forward_from,omitempty"`
	ForwardFromChat  json.RawMessage `json:"forward_from_chat,omitempty"`
	ForwardOrigin    json.RawMessage `json:"forward_origin,omitempty"`
	ForwardSender    string          `json:"forward_sender_name,omitempty"`
}

var (
	telegramStatusMu sync.RWMutex
	telegramStatus   = telegramRuntimeStatus{Commands: []string{"/help", "/stats", "/online", "/log"}}
)

func validateTelegramBotConfig(config telegramBotConfig) (telegramBotConfig, error) {
	if !config.Enabled {
		config.BotToken = ""
		config.AdminUserIDs = nil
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

func telegramReadOnlyReply(command string) (string, error) {
	switch command {
	case "help":
		return "OpenLink read-only remote status\n/help — show commands\n/stats — voucher and guest status counts\n/online — current OpenNDS guest clients\n/log — latest local operational events\n\nThis bot cannot change router configuration, vouchers, firewall policy, payments or reboot the router.", nil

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
		return fmt.Sprintf("Voucher records: %d\nRedeemed: %d\nUnused: %d\nOpenNDS authenticated: %d\nOpenNDS pre-authenticated: %d\nSnapshot: %s",
			len(vouchers), used, len(vouchers)-used, authenticated, preauthenticated, time.Now().UTC().Format(time.RFC3339)), nil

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
	case "help", "stats", "online", "log":
		safeCommand = command
	}
	if err := recordAdminNotification(adminNotification{
		Type: "telegram_readonly_command",
		Severity: "info",
		Message: "An allowlisted Telegram administrator requested the read-only command /" + safeCommand + ".",
		Source: "telegram_admin",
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
		!telegramMessageIsForwarded(*message) && len(message.Text) <= 512 {
		if last, exists := lastCommand[message.From.ID]; exists && now.Sub(last) < telegramRateInterval {
			if err := client.sendMessage(ctx, message.Chat.ID, "Please wait before sending another command."); err != nil {
				return err
			}
		} else {
			lastCommand[message.From.ID] = now
			command := telegramCommandName(message.Text)
			reply, err := telegramReadOnlyReply(command)
			if err != nil {
				return errors.New("could not build Telegram status response")
			}
			if err := client.sendMessage(ctx, message.Chat.ID, reply); err != nil {
				return err
			}
			recordTelegramReadOnlyAction(command)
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
		Commands: []string{"/help", "/stats", "/online", "/log"},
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
	log.Printf("OpenLink optional Telegram read-only remote status enabled for %d administrator IDs", len(config.AdminUserIDs))
}

func adminTelegramStatusHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"GET required"}`, http.StatusMethodNotAllowed)
		return
	}
	_ = json.NewEncoder(w).Encode(getTelegramRuntimeStatus())
}
