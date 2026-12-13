package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func resetTelegramRemoteAdminPending(t *testing.T) {
	t.Helper()
	telegramRemoteAdminPending.Lock()
	telegramRemoteAdminPending.ByAdmin = make(map[int64]telegramRemoteAdminPendingAction)
	telegramRemoteAdminPending.Unlock()
	t.Cleanup(func() {
		telegramRemoteAdminPending.Lock()
		telegramRemoteAdminPending.ByAdmin = make(map[int64]telegramRemoteAdminPendingAction)
		telegramRemoteAdminPending.Unlock()
	})
}

func TestTelegramRemoteAdminConfigRequiresSeparateControlAllowlist(t *testing.T) {
	config := validTelegramConfig()
	if telegramAuthorizedControlAdmin(config, 123456789) {
		t.Fatal("ordinary status administrator unexpectedly has control access")
	}
	config.RemoteAdminEnabled = true
	if _, err := validateTelegramBotConfig(config); err == nil {
		t.Fatal("remote administration without a control allowlist was accepted")
	}
	config.ControlAdminUserIDs = []int64{123456789}
	if _, err := validateTelegramBotConfig(config); err != nil {
		t.Fatalf("valid control allowlist rejected: %v", err)
	}
	if !telegramAuthorizedControlAdmin(config, 123456789) {
		t.Fatal("explicitly allowlisted control administrator was rejected")
	}
	if telegramAuthorizedControlAdmin(config, 123456780) {
		t.Fatal("unlisted administrator received remote-control access")
	}
	config.ControlAdminUserIDs = []int64{999}
	if _, err := validateTelegramBotConfig(config); err == nil {
		t.Fatal("control ID outside the main admin allowlist was accepted")
	}
	config.ControlAdminUserIDs = []int64{123456789, 123456789}
	if _, err := validateTelegramBotConfig(config); err == nil {
		t.Fatal("duplicate control administrator IDs were accepted")
	}
}

func TestTelegramRemoteAdminJSONValidation(t *testing.T) {
	valid := []string{"{}", "{\"enabled\":true,\"devices\":[]}", "{\"active_theme\":\"modern\"}"}
	for _, body := range valid {
		if err := validateTelegramRemoteAdminJSON(body); err != nil {
			t.Errorf("valid object %q rejected: %v", body, err)
		}
	}
	invalid := []string{"", "null", "[]", "{\"id\":1} {\"id\":2}", "{\"id\":1", strings.Repeat("x", telegramMaxRemoteAdminBodyBytes+1)}
	for _, body := range invalid {
		if err := validateTelegramRemoteAdminJSON(body); err == nil {
			t.Errorf("invalid JSON body was accepted: %q", body)
		}
	}
}

func TestTelegramRemoteAdminNotificationActionsAreNarrowlyAllowlisted(t *testing.T) {
	valid := []string{
		"{\"action\":\"ack\",\"id\":\"event-1\"}",
		"{\"action\":\"ack_all\"}",
	}
	for _, body := range valid {
		if err := validateTelegramRemoteAdminPayload("notification-action", body); err != nil {
			t.Errorf("valid notification acknowledgement rejected (%s): %v", body, err)
		}
	}
	invalid := []string{
		"{\"action\":\"clear\"}",
		"{\"action\":\"clear_all\"}",
		"{\"action\":\"delete\"}",
		"{\"action\":\"ack\"}",
		"{\"action\":\"ack\",\"id\":\"\"}",
		"{\"action\":\"ack_all\",\"id\":\"event-1\"}",
		"{\"action\":\"ack\",\"id\":\"event-1\",\"unexpected\":true}",
	}
	for _, body := range invalid {
		if err := validateTelegramRemoteAdminPayload("notification-action", body); err == nil {
			t.Errorf("unsupported notification operation was accepted: %s", body)
		}
	}
}

func TestTelegramRemoteAdminPaymentPlanArrayValidation(t *testing.T) {
	if err := validateTelegramRemoteAdminJSONArray("[{\"id\":\"plan-a\",\"enabled\":false}]"); err != nil {
		t.Fatalf("valid payment-plan array rejected: %v", err)
	}
	if err := validateTelegramRemoteAdminPayload("payment-plans-save", "[{\"id\":\"plan-a\"}]"); err != nil {
		t.Fatalf("payment-plan action payload rejected: %v", err)
	}
	if err := validateTelegramRemoteAdminPayload("settings-update", "[{\"id\":1}]"); err == nil {
		t.Fatal("array was accepted for an object-only action")
	}
	if err := validateTelegramRemoteAdminJSONArray("{}"); err == nil {
		t.Fatal("object was accepted where a payment-plan array is required")
	}
}

func TestTelegramRemoteAdminConfirmationIsUserBoundAndOneShot(t *testing.T) {
	resetTelegramRemoteAdminPending(t)
	now := time.Date(2026, 12, 13, 6, 0, 0, 0, time.UTC)
	code, err := stageTelegramRemoteAdminAction(123456789, "settings-update", "{\"brand_name\":\"Remote test\"}", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 32 {
		t.Fatalf("confirmation code length = %d, want 32 hex characters", len(code))
	}
	if _, err := takeTelegramRemoteAdminAction(123456780, code, now); err == nil {
		t.Fatal("a different Telegram user consumed the pending action")
	}
	if _, err := takeTelegramRemoteAdminAction(123456789, "WRONGCODE", now); err == nil {
		t.Fatal("incorrect confirmation code was accepted")
	}
	pending, err := takeTelegramRemoteAdminAction(123456789, code, now.Add(time.Second))
	if err != nil {
		t.Fatalf("correct confirmation code rejected: %v", err)
	}
	if pending.Resource != "settings-update" || pending.Body != "{\"brand_name\":\"Remote test\"}" {
		t.Fatalf("consumed action changed: %#v", pending)
	}
	if _, err := takeTelegramRemoteAdminAction(123456789, code, now.Add(2*time.Second)); err == nil {
		t.Fatal("confirmation code was reusable")
	}
}

func TestTelegramRemoteAdminConfirmationExpiresAndLimitsBadCodes(t *testing.T) {
	resetTelegramRemoteAdminPending(t)
	now := time.Date(2026, 12, 13, 6, 0, 0, 0, time.UTC)
	code, err := stageTelegramRemoteAdminAction(123456789, "settings-update", "{\"brand_name\":\"test\"}", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := takeTelegramRemoteAdminAction(123456789, code, now.Add(telegramRemoteAdminActionTTL)); err == nil {
		t.Fatal("expired action was accepted")
	}
	code, err = stageTelegramRemoteAdminAction(123456789, "settings-update", "{\"brand_name\":\"test\"}", now)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < telegramRemoteAdminMaxBadCodes; i++ {
		if _, err := takeTelegramRemoteAdminAction(123456789, "BAD", now); err == nil {
			t.Fatalf("bad confirmation %d was accepted", i+1)
		}
	}
	if _, err := takeTelegramRemoteAdminAction(123456789, code, now); err == nil {
		t.Fatal("pending action survived the bad-code attempt limit")
	}
}

func TestTelegramRemoteAdminReadRoutesAvoidSideEffectingDashboardHandlers(t *testing.T) {
	if telegramRemoteAdminReadRoutes["devices"].Handler == nil ||
		reflect.ValueOf(telegramRemoteAdminReadRoutes["devices"].Handler).Pointer() ==
			reflect.ValueOf(adminDevicesHandler).Pointer() {
		t.Fatal("Telegram device GET must use the non-persisting read handler")
	}
	if telegramRemoteAdminReadRoutes["stats"].Handler == nil ||
		reflect.ValueOf(telegramRemoteAdminReadRoutes["stats"].Handler).Pointer() ==
			reflect.ValueOf(adminStatsHandler).Pointer() {
		t.Fatal("Telegram stats GET must bypass the snapshot-writing dashboard handler")
	}
}

func TestTelegramRemoteAdminRoutesAreExplicitAndNarrow(t *testing.T) {
	for name, route := range telegramRemoteAdminReadRoutes {
		if !strings.HasPrefix(route.Path, "/admin/") || route.Handler == nil {
			t.Errorf("invalid read route %q: %#v", name, route)
		}
	}
	for name, route := range telegramRemoteAdminWriteRoutes {
		if !strings.HasPrefix(route.Path, "/admin/") || route.Handler == nil {
			t.Errorf("invalid write route %q: %#v", name, route)
		}
	}
	if _, ok := telegramRemoteAdminWriteRoutes["identity-review"]; !ok {
		t.Fatal("manual identity review action is missing")
	}
	if _, ok := telegramRemoteAdminWriteRoutes["payment-plans-save"]; !ok {
		t.Fatal("confirmed payment-plan editing is missing")
	}
	for _, forbidden := range []string{"shell", "exec", "reboot", "wifi", "wan", "firewall", "sysupgrade", "payment-refund", "payment-manual-review", "credential-set", "password-change", "provider-credential"} {
		if _, ok := telegramRemoteAdminWriteRoutes[forbidden]; ok {
			t.Errorf("unreviewed operation %q was exposed", forbidden)
		}
	}
	if _, ok := telegramRemoteAdminReadRoutes["vouchers"]; ok {
		t.Fatal("raw voucher records must not be exposed through the generic panel read route")
	}
}

func TestTelegramRemoteAdminInvocationUsesMappedHandler(t *testing.T) {
	called := false
	route := telegramRemoteAdminRoute{
		Path: "/admin/test",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			called = true
			if r.Method != http.MethodPost || r.RemoteAddr != "" {
				t.Errorf("unexpected synthetic request: method=%s remote=%q", r.Method, r.RemoteAddr)
			}
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["name"] != "safe" {
				t.Errorf("request body was not forwarded: %#v err=%v", body, err)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte("{\"status\":\"accepted\"}"))
		},
	}
	status, body := invokeTelegramRemoteAdminHandler(route, http.MethodPost, "{\"name\":\"safe\"}")
	if !called || status != http.StatusAccepted || !strings.Contains(body, "accepted") {
		t.Fatalf("handler invocation failed: called=%t status=%d body=%q", called, status, body)
	}
}

func TestTelegramRemoteAdminReadRedactionHidesPaymentLinksAndIdempotencyKeys(t *testing.T) {
	input := map[string]interface{}{
		"idempotency_key":         "idempotency-secret",
		"checkout_url":            "https://payments.example/checkout/bearer-token",
		"payment_url":             "https://payments.example/pay/bearer-token",
		"provider_transaction_id": "txn-visible-to-admin",
	}
	got, ok := redactTelegramRemoteAdminValue(input).(map[string]interface{})
	if !ok {
		t.Fatal("redaction did not return a JSON object")
	}
	for _, key := range []string{"idempotency_key", "checkout_url", "payment_url"} {
		if got[key] != "[hidden]" {
			t.Errorf("%s was not hidden: %#v", key, got[key])
		}
	}
	if got["provider_transaction_id"] != "txn-visible-to-admin" {
		t.Fatal("non-secret payment audit reference was unexpectedly hidden")
	}
}

func TestTelegramRemoteAdminPreviewRedactsSecrets(t *testing.T) {
	preview := describeTelegramRemoteAdminAction("voucher-add", "{\"code\":\"SECRET-CODE\",\"name\":\"Plan\",\"duration\":60}")
	if strings.Contains(preview, "SECRET-CODE") || !strings.Contains(preview, "[hidden]") {
		t.Fatalf("preview did not redact voucher code: %s", preview)
	}
}

func TestTelegramRemoteAdminVoucherAddReplyNeverEchoesVoucherCode(t *testing.T) {
	const secretCode = "DO-NOT-ECHO-THIS-CODE"
	body := `{"id":42,"code":"DO-NOT-ECHO-THIS-CODE","name":"Test plan"}`
	reply := telegramRemoteAdminVoucherAddReply(body, nil)
	if strings.Contains(reply, secretCode) {
		t.Fatalf("voucher code was disclosed in Telegram response: %s", reply)
	}
	if !strings.Contains(reply, "Voucher ID: 42") {
		t.Fatalf("voucher ID missing from Telegram response: %s", reply)
	}
	if !strings.Contains(reply, "not echoed in Telegram") {
		t.Fatalf("response does not explain voucher-code handling: %s", reply)
	}
}

func TestTelegramRemoteAdminAuditFailureIsSurfaced(t *testing.T) {
	warning := telegramRemoteAdminAuditWarning(errors.New("storage unavailable"))
	if warning == "" || !strings.Contains(warning, "final outcome could not be saved") {
		t.Fatalf("audit failure warning is missing or unclear: %q", warning)
	}
	reply := telegramRemoteAdminVoucherAddReply(`{"id":7,"code":"HIDDEN"}`, errors.New("storage unavailable"))
	if strings.Contains(reply, "HIDDEN") || !strings.Contains(reply, "final outcome could not be saved") {
		t.Fatalf("voucher response did not hide code or surface audit failure: %s", reply)
	}
}

func TestTelegramRemoteAdminDispatcherRequiresMonitoringAuthorization(t *testing.T) {
	config := validTelegramConfig()
	reply, handled, err := telegramRemoteAdminCommand(config, 987654321, "/get system", time.Now())
	if err != nil || !handled || !strings.Contains(reply, "not authorized") {
		t.Fatalf("unlisted user response = %q handled=%t err=%v", reply, handled, err)
	}
	if _, ok := telegramRemoteAdminReadRoutes["telegram-status"]; !ok {
		t.Fatal("Telegram health/status resource is missing")
	}
}

func TestTelegramRemoteAdminPanelSeparatesMonitorAndControlAdmins(t *testing.T) {
	config := validTelegramConfig()
	reply, handled, err := telegramRemoteAdminCommand(config, 123456789, "/panel", time.Now())
	if err != nil || !handled || !strings.Contains(reply, "disabled") {
		t.Fatalf("disabled panel response = %q handled=%t err=%v", reply, handled, err)
	}
	config.RemoteAdminEnabled = true
	config.AdminUserIDs = append(config.AdminUserIDs, 123456780)
	config.ControlAdminUserIDs = []int64{123456789}
	reply, handled, err = telegramRemoteAdminCommand(config, 123456780, "/panel", time.Now())
	if err != nil || !handled || !strings.Contains(reply, "monitoring only") {
		t.Fatalf("monitor-only response = %q handled=%t err=%v", reply, handled, err)
	}
	reply, handled, err = telegramRemoteAdminCommand(config, 123456789, "/panel", time.Now())
	if err != nil || !handled || !strings.Contains(reply, "/post voucher-add") {
		t.Fatalf("control-admin response = %q handled=%t err=%v", reply, handled, err)
	}
}
