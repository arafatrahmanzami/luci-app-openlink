package main

import (
	"context"
	"encoding/json"
	"fmt"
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

func TestTelegramSafeDisplayTextAndMaskedMAC(t *testing.T) {
	if got := telegramSafeDisplayText("  Phone\n<script>  ", 20); strings.ContainsAny(got, "\r\n") || got != "Phone<script>" {
		t.Fatalf("safe display text = %q", got)
	}
	if got := telegramSafeDisplayText("Very long device name", 4); got != "Very" {
		t.Fatalf("bounded display text = %q", got)
	}
	if got := telegramMaskedMAC("02:11:22:33:44:55"); got != "**:**:**:33:44:55" {
		t.Fatalf("masked MAC = %q", got)
	}
	if got := telegramMaskedMAC("not-a-mac"); got != "MAC unavailable" {
		t.Fatalf("invalid MAC display = %q", got)
	}
}

func TestBuildTelegramUsersReplyIsBoundedAndRedacted(t *testing.T) {
	views := make([]adminSessionView, 12)
	labels := make(map[string]string)
	for i := range views {
		mac := fmt.Sprintf("02:00:00:00:00:%02x", i+1)
		views[i] = adminSessionView{
			MAC: mac, IP: fmt.Sprintf("192.168.254.%d", i+10),
			State: ndsStateAuthenticated, Authorized: true,
		}
		labels[mac] = fmt.Sprintf("Guest phone %d", i+1)
	}
	views[0].VoucherLinked = true
	views[0].VoucherID = 42
	views[0].VoucherName = "Daily plan"
	expiry := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	views[0].ExpiresAt = &expiry
	views[1].Allowlisted = true
	reply := buildTelegramUsersReply(views, labels, true)
	if !strings.Contains(reply, "Current OpenNDS clients: 12") ||
		!strings.Contains(reply, "voucher #42") ||
		!strings.Contains(reply, "OpenLink allowlist") ||
		!strings.Contains(reply, "Showing 10 of 12 clients.") {
		t.Fatalf("user reply missing safe session metadata: %s", reply)
	}
	if strings.Contains(reply, "02:00:00:00:00:01") || strings.Contains(reply, "02:00:00:00:00:0c") {
		t.Fatal("user reply exposed a full MAC address")
	}
	if strings.Contains(reply, "raw-session-token") || strings.Contains(reply, "REDEEMABLE-CODE") {
		t.Fatal("user reply exposed session or voucher credentials")
	}
	if missing := buildTelegramUsersReply(views[:1], nil, false); !strings.Contains(missing, "labels were unavailable") {
		t.Fatalf("missing device metadata should be disclosed as unavailable: %s", missing)
	}
}

func TestTelegramVoucherStatusAndReplyNeverExposeCodes(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	active := Voucher{
		ID: 1, Code: "SECRET-CODE-1", Name: "Daily package",
		IsUsed: true, StartTime: now.Add(-time.Hour), Duration: 1440,
	}
	unused := Voucher{
		ID: 2, Code: "SECRET-CODE-2", Name: "Unused package",
		Expiration: now.Add(24 * time.Hour), Duration: 60,
	}
	expired := Voucher{
		ID: 3, Code: "SECRET-CODE-3", Name: "Expired package",
		IsUsed: true, StartTime: now.Add(-48 * time.Hour), Duration: 60,
	}
	if status, _ := telegramVoucherStatus(active, now); status != "active" {
		t.Fatalf("active voucher status = %q", status)
	}
	if status, _ := telegramVoucherStatus(unused, now); status != "unused" {
		t.Fatalf("unused voucher status = %q", status)
	}
	if status, _ := telegramVoucherStatus(expired, now); status != "expired" {
		t.Fatalf("expired voucher status = %q", status)
	}
	reply := buildTelegramVouchersReply([]Voucher{active, unused, expired}, now)
	for _, want := range []string{"active: 1", "unused: 1", "expired: 1", "Voucher codes are intentionally not returned."} {
		if !strings.Contains(reply, want) {
			t.Errorf("voucher reply missing %q: %s", want, reply)
		}
	}
	for _, secret := range []string{active.Code, unused.Code, expired.Code} {
		if strings.Contains(reply, secret) {
			t.Errorf("voucher reply exposed redeemable code %q", secret)
		}
	}
}

func TestTelegramTopReplyUsesDailyVoucherAccountingNotDeviceRanking(t *testing.T) {
	report := adminDataReportResponse{
		PeriodUsageAvailable: true,
		TopDailyVoucherUsage: []adminVoucherPeriodUsage{
			{VoucherID: 9, PlanName: "Daily plan", DailyUploadUsedBytes: 4 * 1024 * 1024, DailyDownloadUsedBytes: 8 * 1024 * 1024},
		},
	}
	reply := buildTelegramTopVoucherUsageReply(report)
	if !strings.Contains(reply, "voucher-level, not a per-device ranking") ||
		!strings.Contains(reply, "Daily plan") ||
		!strings.Contains(reply, "4.00 MiB") ||
		!strings.Contains(reply, "8.00 MiB") {
		t.Fatalf("daily voucher top reply = %s", reply)
	}
	report.PeriodUsageAvailable = false
	report.PeriodUsageReason = "test ledger unavailable"
	reply = buildTelegramTopVoucherUsageReply(report)
	if !strings.Contains(reply, "Daily quota ledger unavailable") ||
		!strings.Contains(reply, "test ledger unavailable") {
		t.Fatalf("unavailable daily ledger reply = %s", reply)
	}
}

func TestTelegramFormatBytes(t *testing.T) {
	tests := []struct {
		value uint64
		want  string
	}{
		{value: 12, want: "12 B"},
		{value: 1536, want: "1.5 KiB"},
		{value: 3 * 1024 * 1024, want: "3.00 MiB"},
	}
	for _, test := range tests {
		if got := telegramFormatBytes(test.value); got != test.want {
			t.Errorf("telegramFormatBytes(%d) = %q, want %q", test.value, got, test.want)
		}
	}
}

func TestBuildTelegramSpeedReplyShowsOnlyCurrentAuthenticatedPolicy(t *testing.T) {
	downloadLimit := uint64(12000)
	uploadLimit := uint64(4000)
	downloadQuota := uint64(204800)
	uploadQuota := uint64(102400)
	clients := []adminOpenNDSClientRecord{
		{
			MAC: "02:00:00:00:00:01", State: ndsStateAuthenticated,
			DownloadRateLimitKbps: &downloadLimit, UploadRateLimitKbps: &uploadLimit,
			DownloadQuotaKB: &downloadQuota, UploadQuotaKB: &uploadQuota,
		},
		{
			MAC: "02:00:00:00:00:02", State: ndsStatePreauthenticated,
			DownloadRateLimitKbps: &downloadLimit,
		},
		{
			MAC: "02:00:00:00:00:03", State: ndsStateAuthenticated,
		},
	}
	reply := buildTelegramSpeedReply(clients)
	for _, want := range []string{
		"2 authenticated sessions",
		"**:**:**:00:00:01",
		"12000 kbit/s",
		"4000 kbit/s",
		"204800 kB",
		"102400 kB",
		"unlimited/not reported",
		"configured session thresholds/quotas",
	} {
		if !strings.Contains(reply, want) {
			t.Errorf("speed reply missing %q: %s", want, reply)
		}
	}
	if strings.Contains(reply, "02:00:00:00:00:01") || strings.Contains(reply, "02:00:00:00:00:02") {
		t.Fatal("speed reply exposed a full client MAC address")
	}
}

func TestBuildTelegramSpeedReplyBoundsRowsAndHandlesNoAuthenticatedClients(t *testing.T) {
	clients := make([]adminOpenNDSClientRecord, 12)
	for i := range clients {
		clients[i] = adminOpenNDSClientRecord{
			MAC:   fmt.Sprintf("02:00:00:00:00:%02x", i+1),
			State: ndsStateAuthenticated,
		}
	}
	reply := buildTelegramSpeedReply(clients)
	if !strings.Contains(reply, "12 authenticated sessions") ||
		!strings.Contains(reply, "Showing 10 of 12 sessions.") {
		t.Fatalf("bounded speed reply = %s", reply)
	}
	if got := buildTelegramSpeedReply([]adminOpenNDSClientRecord{{State: ndsStatePreauthenticated}}); got != "No authenticated OpenNDS sessions are present." {
		t.Fatalf("no authenticated session reply = %q", got)
	}
}

func TestTelegramCommandNameIncludesReadOnlyAliases(t *testing.T) {
	for _, command := range []string{"/list", "/voucher", "/speed"} {
		if got := telegramCommandName(command); got != strings.TrimPrefix(command, "/") {
			t.Errorf("telegramCommandName(%q) = %q", command, got)
		}
	}
}
