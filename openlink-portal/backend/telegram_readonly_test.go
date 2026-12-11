package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func useTemporaryTelegramDirectory(t *testing.T) {
	t.Helper()
	previous := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = previous })
}

func validTelegramConfig() telegramBotConfig {
	return telegramBotConfig{
		Enabled:      true,
		BotToken:     "12345:abcdefghijklmnopqrstuvwxyz123456",
		AdminUserIDs: []int64{123456789},
	}
}

func TestValidateTelegramBotConfig(t *testing.T) {
	if _, err := validateTelegramBotConfig(validTelegramConfig()); err != nil {
		t.Fatalf("valid Telegram config rejected: %v", err)
	}
	disabled, err := validateTelegramBotConfig(telegramBotConfig{Enabled: false, BotToken: "ignored"})
	if err != nil || disabled.Enabled || disabled.BotToken != "" {
		t.Fatalf("disabled config should not require a token: %#v err=%v", disabled, err)
	}
	tests := []telegramBotConfig{
		{Enabled: true, BotToken: "short", AdminUserIDs: []int64{1}},
		{Enabled: true, BotToken: "12345:token", AdminUserIDs: []int64{1}},
		{Enabled: true, BotToken: validTelegramConfig().BotToken, AdminUserIDs: nil},
		{Enabled: true, BotToken: validTelegramConfig().BotToken, AdminUserIDs: []int64{0}},
		{Enabled: true, BotToken: validTelegramConfig().BotToken, AdminUserIDs: []int64{1, 1}},
		{Enabled: true, BotToken: validTelegramConfig().BotToken, AdminUserIDs: []int64{1, 2, 3, 4, 5, 6, 7, 8, 9}},
	}
	for i, config := range tests {
		if _, err := validateTelegramBotConfig(config); err == nil {
			t.Errorf("invalid Telegram config %d was accepted", i)
		}
	}
}

func TestTelegramAdminAuthorizationAndForwardedMessageDetection(t *testing.T) {
	config := validTelegramConfig()
	if !telegramAuthorizedAdmin(config, 123456789) {
		t.Fatal("allowlisted administrator was rejected")
	}
	if telegramAuthorizedAdmin(config, 123456780) || telegramAuthorizedAdmin(config, 0) {
		t.Fatal("unknown or invalid user was authorized")
	}
	if !telegramMessageIsForwarded(telegramMessage{ForwardDate: 1}) ||
		!telegramMessageIsForwarded(telegramMessage{ForwardOrigin: json.RawMessage([]byte("{\"type\":\"user\"}"))}) {
		t.Fatal("forwarded message detection failed")
	}
	if telegramMessageIsForwarded(telegramMessage{}) {
		t.Fatal("ordinary message was interpreted as forwarded")
	}
}

func TestTelegramCommandName(t *testing.T) {
	tests := map[string]string{
		"/help":              "help",
		"/STATS@OpenLinkBot": "stats",
		"/online extra":      "online",
		"help":               "",
		"":                   "",
	}
	for input, expected := range tests {
		if got := telegramCommandName(input); got != expected {
			t.Errorf("telegramCommandName(%q) = %q, want %q", input, got, expected)
		}
	}
}

func TestTelegramGetUpdatesUsesBoundedLongPolling(t *testing.T) {
	var requestValues url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bot"+validTelegramConfig().BotToken+"/getUpdates" {
			t.Errorf("unexpected Telegram API path: %s", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		requestValues = r.PostForm
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"ok": true,
			"result": []map[string]interface{}{
				{"update_id": 77, "message": map[string]interface{}{
					"from": map[string]interface{}{"id": 123456789, "is_bot": false},
					"chat": map[string]interface{}{"id": 123456789, "type": "private"},
					"text": "/help",
				}},
			},
		})
	}))
	defer server.Close()

	client := newTelegramAPIClient(validTelegramConfig().BotToken, server.Client(), server.URL)
	updates, err := client.getUpdates(context.Background(), 42)
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 1 || updates[0].UpdateID != 77 || updates[0].Message == nil {
		t.Fatalf("updates = %#v", updates)
	}
	if requestValues.Get("offset") != "42" ||
		requestValues.Get("limit") != "20" ||
		requestValues.Get("timeout") != "20" ||
		requestValues.Get("allowed_updates") != "[\"message\"]" {
		t.Fatalf("long-poll parameters = %#v", requestValues)
	}
}

func TestProcessTelegramUpdateAuthorizesAndPersistsOffset(t *testing.T) {
	useTemporaryTelegramDirectory(t)
	config := validTelegramConfig()
	sent := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bot"+config.BotToken+"/sendMessage" {
			t.Errorf("unexpected Telegram API path: %s", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.PostForm.Get("chat_id") != "123456789" ||
			!strings.Contains(r.PostForm.Get("text"), "/stats") {
			t.Errorf("sent Telegram reply = %#v", r.PostForm)
		}
		sent++
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "result": map[string]interface{}{}})
	}))
	defer server.Close()

	client := newTelegramAPIClient(config.BotToken, server.Client(), server.URL)
	state := telegramPersistedState{Version: 1, UpdateOffset: 10}
	lastCommand := map[int64]time.Time{}
	update := telegramUpdate{
		UpdateID: 10,
		Message: &telegramMessage{
			From: &telegramUser{ID: 123456789},
			Chat: telegramChat{ID: 123456789, Type: "private"},
			Text: "/help",
		},
	}
	if err := processTelegramUpdate(context.Background(), client, config, &state, update, lastCommand, time.Now()); err != nil {
		t.Fatal(err)
	}
	if sent != 1 || state.UpdateOffset != 11 {
		t.Fatalf("sent=%d offset=%d", sent, state.UpdateOffset)
	}
	adminNotificationsMu.Lock()
	notificationState, notificationErr := loadAdminNotificationStateLocked()
	adminNotificationsMu.Unlock()
	if notificationErr != nil || len(notificationState.Items) != 1 ||
		notificationState.Items[0].Source != "telegram_admin" ||
		!strings.Contains(notificationState.Items[0].Message, "/help") {
		t.Fatalf("privacy-minimised Telegram action record = %#v err=%v", notificationState.Items, notificationErr)
	}
	if strings.Contains(notificationState.Items[0].Message, config.BotToken) ||
		strings.Contains(notificationState.Items[0].Message, "123456789") {
		t.Fatal("Telegram action audit must not include token or administrator ID")
	}
	saved, err := loadTelegramPersistedState()
	if err != nil || saved.UpdateOffset != 11 {
		t.Fatalf("persisted Telegram state = %#v err=%v", saved, err)
	}
	info, err := os.Stat(telegramStatePath())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("Telegram state file mode = %o, want 600", info.Mode().Perm())
	}
}

func TestProcessTelegramUpdateIgnoresUnknownGroupAndForwardedMessages(t *testing.T) {
	useTemporaryTelegramDirectory(t)
	config := validTelegramConfig()
	sent := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent++
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "result": map[string]interface{}{}})
	}))
	defer server.Close()
	client := newTelegramAPIClient(config.BotToken, server.Client(), server.URL)
	now := time.Now()
	cases := []telegramMessage{
		{From: &telegramUser{ID: 999}, Chat: telegramChat{ID: 999, Type: "private"}, Text: "/help"},
		{From: &telegramUser{ID: 123456789}, Chat: telegramChat{ID: -100, Type: "group"}, Text: "/help"},
		{From: &telegramUser{ID: 123456789}, Chat: telegramChat{ID: 123456789, Type: "private"}, Text: "/help", ForwardDate: 1},
		{From: &telegramUser{ID: 123456789}, Chat: telegramChat{ID: 123456789, Type: "private"}, Text: "/help", ForwardOrigin: json.RawMessage([]byte("{\"type\":\"user\"}"))},
	}
	state := telegramPersistedState{Version: 1}
	lastCommand := map[int64]time.Time{}
	for i, message := range cases {
		if err := processTelegramUpdate(context.Background(), client, config, &state,
			telegramUpdate{UpdateID: int64(i + 1), Message: &message}, lastCommand, now); err != nil {
			t.Fatal(err)
		}
	}
	if sent != 0 {
		t.Fatalf("unauthorized, group or forwarded updates produced %d replies", sent)
	}
	if state.UpdateOffset != 5 {
		t.Fatalf("ignored update offset = %d, want 5", state.UpdateOffset)
	}
}

func TestTelegramAPIErrorDoesNotExposeBotToken(t *testing.T) {
	config := validTelegramConfig()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rejected", http.StatusInternalServerError)
	}))
	defer server.Close()
	client := newTelegramAPIClient(config.BotToken, server.Client(), server.URL)
	err := client.sendMessage(context.Background(), 123456789, "test")
	if err == nil {
		t.Fatal("expected Telegram API failure")
	}
	if strings.Contains(err.Error(), config.BotToken) {
		t.Fatal("Telegram API error exposed the bot token")
	}
}

func TestTelegramStatePathStaysInPersistentDataDirectory(t *testing.T) {
	previous := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = previous })
	if filepath.Dir(telegramStatePath()) != dataDir {
		t.Fatalf("Telegram state path escaped persistent data directory: %s", telegramStatePath())
	}
}
