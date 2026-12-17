package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
)

const (
	telegramMaxCommandBytes         = 4096
	telegramMaxRemoteAdminBodyBytes = 3072
	telegramRemoteAdminActionTTL    = 90 * time.Second
	telegramRemoteAdminMaxBadCodes  = 3
)

type telegramRemoteAdminRoute struct {
	Path    string
	Handler http.HandlerFunc
}

type telegramRemoteAdminPendingAction struct {
	Resource  string
	Body      string
	Code      string
	ExpiresAt time.Time
	BadCodes  int
}

var (
	telegramRemoteAdminReadRoutes = map[string]telegramRemoteAdminRoute{
		"system":                       {Path: "/admin/system", Handler: adminSystemHandler},
		"sessions":                     {Path: "/admin/sessions", Handler: adminSessionsHandler},
		"devices":                      {Path: "/admin/devices", Handler: telegramAdminDevicesReadHandler},
		"stats":                        {Path: "/admin/stats", Handler: telegramAdminStatsReadHandler},
		"settings":                     {Path: "/admin/settings", Handler: adminGetSettingsHandler},
		"blocked":                      {Path: "/admin/blocked", Handler: adminBlockedDevicesHandler},
		"allowlist":                    {Path: "/admin/allowlist", Handler: adminMACAllowlistHandler},
		"reports":                      {Path: "/admin/reports", Handler: adminDataReportHandler},
		"notifications":                {Path: "/admin/notifications", Handler: adminNotificationsHandler},
		"identity-reviews":             {Path: "/admin/device-identity/reviews", Handler: adminIdentityReviewHandler},
		"audit":                        {Path: "/admin/audit", Handler: adminVoucherAuditHandler},
		"audit-verify":                 {Path: "/admin/audit/verify", Handler: adminVoucherAuditVerifyHandler},
		"provider-pass-history":        {Path: "/admin/provider-pass/history", Handler: adminProviderPassHistoryHandler},
		"provider-pass-history-verify": {Path: "/admin/provider-pass/history/verify", Handler: adminProviderPassHistoryVerifyHandler},
		"payment-plans":                {Path: "/admin/payments/plans", Handler: adminPaymentPlansHandler},
		"payment-providers":            {Path: "/admin/payments/providers", Handler: adminPaymentProvidersHandler},
		"payment-orders":               {Path: "/admin/payments/orders", Handler: adminPaymentOrdersHandler},
		"manual-payment-requests":      {Path: "/admin/payments/manual-requests", Handler: adminManualPaymentRequestsHandler},
		"telegram-status":              {Path: "/admin/telegram/status", Handler: adminTelegramStatusHandler},
		"router-network":               {Path: "/admin/router/network", Handler: telegramAdminNetworkReadHandler},
		"router-wireless":              {Path: "/admin/router/wireless", Handler: telegramAdminWirelessReadHandler},
		"router-dhcp-leases":           {Path: "/admin/router/dhcp-leases", Handler: telegramAdminDHCPLeasesReadHandler},
		"router-firewall":              {Path: "/admin/router/firewall", Handler: telegramAdminFirewallReadHandler},
		"router-services":              {Path: "/admin/router/services", Handler: telegramAdminRouterServicesReadHandler},
	}
	telegramRemoteAdminWriteRoutes = map[string]telegramRemoteAdminRoute{
		"session-disconnect":  {Path: "/admin/sessions/deauthenticate", Handler: adminSessionsDeauthenticateHandler},
		"voucher-add":         {Path: "/admin/add", Handler: adminAddHandler},
		"voucher-update":      {Path: "/admin/update", Handler: adminUpdateHandler},
		"voucher-delete":      {Path: "/admin/delete", Handler: adminDeleteHandler},
		"device-save":         {Path: "/admin/devices", Handler: adminDevicesHandler},
		"settings-update":     {Path: "/admin/update-settings", Handler: adminUpdateSettingsHandler},
		"blocked-save":        {Path: "/admin/blocked", Handler: adminBlockedDevicesHandler},
		"blocked-apply":       {Path: "/admin/blocked/apply", Handler: adminBlockedDevicesApplyHandler},
		"allowlist-save":      {Path: "/admin/allowlist", Handler: adminMACAllowlistHandler},
		"allowlist-apply":     {Path: "/admin/allowlist/apply", Handler: adminMACAllowlistApplyHandler},
		"notification-action": {Path: "/admin/notifications", Handler: adminNotificationsHandler},
		"identity-review":     {Path: "/admin/device-identity/reviews", Handler: adminIdentityReviewHandler},
		"payment-plans-save":  {Path: "/admin/payments/plans", Handler: adminPaymentPlansHandler},
		"router-service":      {Path: "/admin/router/service", Handler: telegramAdminRouterServiceActionHandler},
	}
	telegramRemoteAdminPending = struct {
		sync.Mutex
		ByAdmin map[int64]telegramRemoteAdminPendingAction
	}{ByAdmin: make(map[int64]telegramRemoteAdminPendingAction)}
)

// telegramAdminDevicesReadHandler reads the saved device directory without
// invoking OpenNDS snapshot refresh/persistence. Live sessions remain available
// through the separate /online and /users commands.
func telegramAdminDevicesReadHandler(w http.ResponseWriter, r *http.Request) {
	adminDevicesHandlerWithDeps(w, r, nil)
}

// telegramAdminStatsReadHandler reads live OpenNDS state on demand but deliberately
// bypasses the normal dashboard snapshot observer, which persists notification
// snapshots. This keeps a Telegram GET from writing flash or altering the feed.
func telegramAdminStatsReadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"GET required"}`, http.StatusMethodNotAllowed)
		return
	}
	clients, err := readAdminOpenNDSClients()
	if err != nil {
		adminStatsHandlerWithSnapshot(w, r, nil, false, readAdminDashboardDeviceSummary(nil, false))
		return
	}
	liveUsers := 0
	for _, client := range clients {
		if client.State == ndsStateAuthenticated {
			liveUsers++
		}
	}
	summary := readAdminDashboardDeviceSummary(clients, true)
	adminStatsHandlerWithSnapshot(w, r, liveUsers, true, summary)
}

func telegramAuthorizedControlAdmin(config telegramBotConfig, userID int64) bool {
	if !config.Enabled || !config.RemoteAdminEnabled || !telegramAuthorizedAdmin(config, userID) {
		return false
	}
	for _, allowedID := range config.ControlAdminUserIDs {
		if userID == allowedID {
			return true
		}
	}
	return false
}

func telegramCommandArguments(text string) string {
	trimmed := strings.TrimSpace(text)
	fields := strings.Fields(trimmed)
	if len(fields) < 2 {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
}

func splitTelegramResourceAndPayload(arguments string) (string, string, bool) {
	arguments = strings.TrimSpace(arguments)
	if arguments == "" {
		return "", "", false
	}
	index := strings.IndexAny(arguments, " \t\r\n")
	if index < 0 {
		return strings.ToLower(arguments), "", true
	}
	resource := strings.ToLower(strings.TrimSpace(arguments[:index]))
	payload := strings.TrimSpace(arguments[index:])
	return resource, payload, resource != ""
}

func validateTelegramRemoteAdminJSON(body string) error {
	if len(body) == 0 || len(body) > telegramMaxRemoteAdminBodyBytes {
		return fmt.Errorf("JSON body must contain 1 to %d bytes", telegramMaxRemoteAdminBodyBytes)
	}
	decoder := json.NewDecoder(strings.NewReader(body))
	var object map[string]json.RawMessage
	if err := decoder.Decode(&object); err != nil || object == nil {
		return errors.New("request body must be one JSON object")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("request body must contain exactly one JSON object")
	}
	return nil
}

func validateTelegramRemoteAdminJSONArray(body string) error {
	if len(body) == 0 || len(body) > telegramMaxRemoteAdminBodyBytes {
		return fmt.Errorf("JSON array must contain 1 to %d bytes", telegramMaxRemoteAdminBodyBytes)
	}
	decoder := json.NewDecoder(strings.NewReader(body))
	var array []json.RawMessage
	if err := decoder.Decode(&array); err != nil || array == nil {
		return errors.New("request body must be one JSON array")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("request body must contain exactly one JSON array")
	}
	return nil
}

func validateTelegramRemoteAdminPayload(resource, body string) error {
	if resource == "router-service" {
		return validateTelegramRouterServicePayload(body)
	}
	if resource == "payment-plans-save" {
		return validateTelegramRemoteAdminJSONArray(body)
	}
	if err := validateTelegramRemoteAdminJSON(body); err != nil {
		return err
	}
	if resource == "notification-action" {
		var request struct {
			Action string `json:"action"`
			ID     string `json:"id"`
		}
		decoder := json.NewDecoder(strings.NewReader(body))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
			return errors.New("notification action is invalid")
		}
		switch request.Action {
		case "ack":
			if request.ID == "" || len(request.ID) > 64 {
				return errors.New("notification acknowledgement requires a valid ID")
			}
		case "ack_all":
			if request.ID != "" {
				return errors.New("ack_all does not accept a notification ID")
			}
		case "clear":
			return errors.New("remote notification clear is disabled so the Telegram security audit trail cannot be erased from the bot")
		default:
			return errors.New("notification action is not in the remote acknowledgement allowlist")
		}
	}
	return nil
}

func stageTelegramRemoteAdminAction(adminID int64, resource, body string, now time.Time) (string, error) {
	if adminID <= 0 {
		return "", errors.New("invalid Telegram administrator")
	}
	if _, ok := telegramRemoteAdminWriteRoutes[resource]; !ok {
		return "", errors.New("unsupported remote-admin action")
	}
	if err := validateTelegramRemoteAdminPayload(resource, body); err != nil {
		return "", err
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", errors.New("could not create a confirmation code")
	}
	code := strings.ToUpper(hex.EncodeToString(random))
	pending := telegramRemoteAdminPendingAction{
		Resource: resource, Body: body, Code: code,
		ExpiresAt: now.Add(telegramRemoteAdminActionTTL),
	}
	telegramRemoteAdminPending.Lock()
	telegramRemoteAdminPending.ByAdmin[adminID] = pending
	telegramRemoteAdminPending.Unlock()
	return code, nil
}

func takeTelegramRemoteAdminAction(adminID int64, code string, now time.Time) (telegramRemoteAdminPendingAction, error) {
	telegramRemoteAdminPending.Lock()
	defer telegramRemoteAdminPending.Unlock()
	pending, exists := telegramRemoteAdminPending.ByAdmin[adminID]
	if !exists {
		return telegramRemoteAdminPendingAction{}, errors.New("there is no pending change for this administrator")
	}
	if !now.Before(pending.ExpiresAt) {
		delete(telegramRemoteAdminPending.ByAdmin, adminID)
		return telegramRemoteAdminPendingAction{}, errors.New("the confirmation expired; prepare the change again")
	}
	if len(code) != len(pending.Code) || subtle.ConstantTimeCompare([]byte(strings.ToUpper(code)), []byte(pending.Code)) != 1 {
		pending.BadCodes++
		if pending.BadCodes >= telegramRemoteAdminMaxBadCodes {
			delete(telegramRemoteAdminPending.ByAdmin, adminID)
			return telegramRemoteAdminPendingAction{}, errors.New("too many incorrect confirmation codes; the pending change was discarded")
		}
		telegramRemoteAdminPending.ByAdmin[adminID] = pending
		return telegramRemoteAdminPendingAction{}, errors.New("confirmation code did not match")
	}
	delete(telegramRemoteAdminPending.ByAdmin, adminID)
	return pending, nil
}

func cancelTelegramRemoteAdminAction(adminID int64) (string, bool) {
	telegramRemoteAdminPending.Lock()
	defer telegramRemoteAdminPending.Unlock()
	pending, exists := telegramRemoteAdminPending.ByAdmin[adminID]
	delete(telegramRemoteAdminPending.ByAdmin, adminID)
	if !exists {
		return "", false
	}
	return pending.Resource, true
}

func invokeTelegramRemoteAdminHandler(route telegramRemoteAdminRoute, method, body string) (int, string) {
	if route.Handler == nil || !strings.HasPrefix(route.Path, "/admin/") {
		return http.StatusNotFound, "{\"error\":\"Remote admin route is unavailable\"}"
	}
	request := httptest.NewRequest(method, "http://127.0.0.1"+route.Path, strings.NewReader(body))
	request.RemoteAddr = ""
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	route.Handler.ServeHTTP(recorder, request)
	return recorder.Code, recorder.Body.String()
}

func redactTelegramRemoteAdminValue(value interface{}) interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		redacted := make(map[string]interface{}, len(typed))
		for key, item := range typed {
			normalized := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", ""), "_", ""))
			switch normalized {
			case "code", "vouchercode", "password", "adminpassword", "adminpasswordencrypted",
				"passwordhash", "token", "bottoken", "sessiontoken", "secret", "clientsecret",
				"apikey", "credential", "authorization", "signature", "privatekey", "faskey",
				"idempotencykey", "checkouturl", "paymenturl", "paymentlink", "redirecturl",
				"callbackurl", "webhookurl", "canceltokenhash", "nonce":
				redacted[key] = "[hidden]"
			default:
				redacted[key] = redactTelegramRemoteAdminValue(item)
			}
		}
		return redacted
	case []interface{}:
		result := make([]interface{}, len(typed))
		for i, item := range typed {
			result[i] = redactTelegramRemoteAdminValue(item)
		}
		return result
	default:
		return value
	}
}

func truncateTelegramRemoteAdminText(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	var builder strings.Builder
	bytesUsed := 0
	for _, r := range value {
		next := len(string(r))
		if bytesUsed+next > limit {
			break
		}
		builder.WriteRune(r)
		bytesUsed += next
	}
	return builder.String()
}

func formatTelegramRemoteAdminResponse(status int, body string) string {
	body = strings.TrimSpace(body)
	if body == "" {
		return fmt.Sprintf("Admin panel returned HTTP %d with an empty response.", status)
	}
	var decoded interface{}
	if json.Unmarshal([]byte(body), &decoded) == nil {
		decoded = redactTelegramRemoteAdminValue(decoded)
		if formatted, err := json.MarshalIndent(decoded, "", "  "); err == nil {
			body = string(formatted)
		}
	} else {
		body = telegramSafeDisplayText(body, 500)
	}
	const maxBodyBytes = telegramMaxReplyBytes - 180
	if len(body) > maxBodyBytes {
		body = truncateTelegramRemoteAdminText(body, maxBodyBytes) + "\n… output truncated; use a narrower admin-panel resource."
	}
	return fmt.Sprintf("Admin panel · HTTP %d\n%s", status, body)
}

func recordTelegramRemoteAdminAction(verb, resource, outcome string) error {
	if _, allowed := telegramRemoteAdminWriteRoutes[resource]; !allowed {
		return errors.New("remote admin audit resource is not allowlisted")
	}
	message := fmt.Sprintf("A Telegram control administrator %s the %s action (%s).", verb, resource, outcome)
	return recordAdminNotification(adminNotification{
		Type: "telegram_remote_admin_action", Severity: "warning",
		Message: message, Source: "telegram_admin",
	})
}

func telegramRemoteAdminAuditWarning(err error) string {
	if err == nil {
		return ""
	}
	return "\n\nWARNING: The final outcome could not be saved to the local audit feed. Earlier preparation/execution audit entries remain; inspect the local admin feed before retrying."
}

// telegramRemoteAdminVoucherAddReply deliberately never returns the voucher
// code from the underlying admin handler response to Telegram.
func telegramRemoteAdminVoucherAddReply(body string, auditErr error) string {
	var result struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &result); err == nil && result.ID > 0 {
		return fmt.Sprintf("Voucher created successfully.\nVoucher ID: %d\nThe voucher code is not echoed in Telegram; use the authenticated local admin panel to view the record.%s",
			result.ID, telegramRemoteAdminAuditWarning(auditErr))
	}
	return "Voucher creation succeeded, but the new record ID could not be parsed. Verify the record in the authenticated local admin panel; the voucher code is not echoed in Telegram." +
		telegramRemoteAdminAuditWarning(auditErr)
}

func describeTelegramRemoteAdminAction(resource, body string) string {
	var decoded interface{}
	if json.Unmarshal([]byte(body), &decoded) != nil {
		return resource
	}
	redacted := redactTelegramRemoteAdminValue(decoded)
	formatted, err := json.Marshal(redacted)
	if err != nil || len(formatted) > 900 {
		return resource + " (request details omitted from preview)"
	}
	return resource + " " + string(formatted)
}

// telegramRemoteAdminCommand accepts only panel actions from a verified private-chat administrator.
func telegramRemoteAdminCommand(config telegramBotConfig, adminID int64, text string, now time.Time) (string, bool, error) {
	if !telegramAuthorizedAdmin(config, adminID) {
		return "This Telegram account is not authorized for OpenLink administration.", true, nil
	}
	command := telegramCommandName(text)
	arguments := telegramCommandArguments(text)
	switch command {
	case "panel":
		recordTelegramReadOnlyAction("panel")
		if !config.RemoteAdminEnabled {
			return "Remote writes are disabled. Allowlisted admins can still use read-only /get resources and the monitoring commands. Enable remote_admin_enabled and configure control_admin_user_ids to opt in to changes.", true, nil
		}
		if !telegramAuthorizedControlAdmin(config, adminID) {
			return "This Telegram account is authorized for monitoring only; it is not in the remote-control administrator allowlist.", true, nil
		}
		return `OpenLink remote panel controls are enabled for this account.

READ:
/get system
/get sessions
/get devices
/get stats
/get settings
/get blocked
/get allowlist
/get reports
/get notifications
/get identity-reviews
/get audit
/get audit-verify
/get provider-pass-history
/get provider-pass-history-verify
/get payment-plans
/get payment-providers
/get payment-orders
/get manual-payment-requests
/get telegram-status
/get router-network
/get router-wireless
/get router-dhcp-leases
/get router-firewall
/get router-services

WRITE (each requires /confirm):
/post session-disconnect {"mac":"aa:bb:cc:dd:ee:ff"}
/post voucher-add {"name":"Plan","code":"YOUR-CODE","duration":60,"price":20}
/post voucher-update {"id":1,"name":"Updated plan","duration":60,"price":20,"data_limit":0,"is_reusable":false}
/post voucher-delete {"id":1}
/post device-save {"mac":"aa:bb:cc:dd:ee:ff","name":"Device","notes":""}
/post settings-update {"active_theme":"modern"}
/post blocked-save {"enabled":true,"devices":[]}
/post blocked-apply {}
/post allowlist-save {"enabled":true,"devices":[]}
/post allowlist-apply {}
/post notification-action {"action":"ack","id":"notification-id"}
/post identity-review {"action":"inspect","id":"review-id","note":"Verified manually with operator"}
/post payment-plans-save [{"id":"plan-demo","provider":"sslcommerz","name":"Demo plan","amount_minor":10000,"enabled":false,"voucher_spec":{"name":"Demo voucher","duration_minutes":60,"data_limit_mb":0,"upload_limit_kbit":0,"download_limit_kbit":0,"idle_timeout_minutes":0,"reusable":false,"max_devices":1}}]
/post router-service {"service":"dnsmasq","action":"restart"}

The pending change is private to this Telegram account, expires in 90 seconds and can be cancelled with /cancel. Router-wide interfaces, wireless status (no Wi-Fi keys), DHCP leases, firewall configuration and selected service state are readable. Restart is limited to an explicit service allowlist and requires /confirm; it can briefly interrupt the selected service. Wireless/WAN/LAN/firewall edits, firmware, SSH, credential changes and arbitrary shell commands remain local-LuCI/console operations only.`, true, nil

	case "get":
		resource := strings.ToLower(strings.TrimSpace(arguments))
		if resource == "" || strings.ContainsAny(resource, " \t\r\n") {
			return "Usage: /get <resource>. Use /panel to list available resources.", true, nil
		}
		route, ok := telegramRemoteAdminReadRoutes[resource]
		if !ok {
			return "That read-only admin resource is not exposed through Telegram. Use /panel for the allowlist.", true, nil
		}
		status, response := invokeTelegramRemoteAdminHandler(route, http.MethodGet, "")
		recordTelegramReadOnlyAction("get")
		return formatTelegramRemoteAdminResponse(status, response), true, nil

	case "post":
		if !telegramAuthorizedControlAdmin(config, adminID) {
			return "Remote changes are not enabled for this Telegram account.", true, nil
		}
		resource, body, ok := splitTelegramResourceAndPayload(arguments)
		if !ok || body == "" {
			return "Usage: /post <action> <JSON object>. Use /panel to list supported actions.", true, nil
		}
		if _, allowed := telegramRemoteAdminWriteRoutes[resource]; !allowed {
			return "That mutation is not exposed through Telegram. Use /panel for the explicit action allowlist.", true, nil
		}
		if err := validateTelegramRemoteAdminPayload(resource, body); err != nil {
			return "Change not prepared: " + err.Error(), true, nil
		}
		if resource == "voucher-add" {
			var fields map[string]json.RawMessage
			var code string
			if json.Unmarshal([]byte(body), &fields) != nil || json.Unmarshal(fields["code"], &code) != nil || strings.TrimSpace(code) == "" {
				return "Remote voucher creation requires an explicit code. This avoids creating an undisclosed auto-generated voucher.", true, nil
			}
		}
		code, err := stageTelegramRemoteAdminAction(adminID, resource, body, now)
		if err != nil {
			return "Change not prepared: " + err.Error(), true, nil
		}
		if err := recordTelegramRemoteAdminAction("prepared", resource, "awaiting confirmation"); err != nil {
			cancelTelegramRemoteAdminAction(adminID)
			return "Change was not prepared because the local audit feed is unavailable. No action was executed.", true, nil
		}
		return "PREVIEW — no change has been made.\n" + describeTelegramRemoteAdminAction(resource, body) +
			fmt.Sprintf("\n\nTo execute this exact change, send /confirm %s within 90 seconds. Send /cancel to discard it. A new prepared change replaces your previous pending change.", code), true, nil

	case "confirm":
		if !telegramAuthorizedControlAdmin(config, adminID) {
			return "Remote changes are not enabled for this Telegram account.", true, nil
		}
		fields := strings.Fields(arguments)
		if len(fields) != 1 {
			return "Usage: /confirm <code>", true, nil
		}
		pending, err := takeTelegramRemoteAdminAction(adminID, fields[0], now)
		if err != nil {
			return "No change was executed: " + err.Error(), true, nil
		}
		if err := recordTelegramRemoteAdminAction("executing", pending.Resource, "confirmation accepted; execution starting"); err != nil {
			return "No change was executed because the local audit feed is unavailable. Prepare the operation again after audit storage is restored.", true, nil
		}
		route := telegramRemoteAdminWriteRoutes[pending.Resource]
		status, response := invokeTelegramRemoteAdminHandler(route, http.MethodPost, pending.Body)
		if status < http.StatusOK || status >= http.StatusMultipleChoices {
			auditErr := recordTelegramRemoteAdminAction("attempted", pending.Resource, fmt.Sprintf("rejected with HTTP %d", status))
			return "The confirmation was accepted, but the admin handler rejected the change.\n" +
				formatTelegramRemoteAdminResponse(status, response) +
				telegramRemoteAdminAuditWarning(auditErr), true, nil
		}
		auditErr := recordTelegramRemoteAdminAction("completed", pending.Resource, fmt.Sprintf("HTTP %d", status))
		if pending.Resource == "voucher-add" {
			return telegramRemoteAdminVoucherAddReply(response, auditErr), true, nil
		}
		return fmt.Sprintf("Confirmed. %s completed successfully (HTTP %d).", pending.Resource, status) +
			telegramRemoteAdminAuditWarning(auditErr), true, nil

	case "cancel":
		if !telegramAuthorizedControlAdmin(config, adminID) {
			return "Remote changes are not enabled for this Telegram account.", true, nil
		}
		resource, exists := cancelTelegramRemoteAdminAction(adminID)
		if !exists {
			return "There is no pending remote change to cancel.", true, nil
		}
		auditErr := recordTelegramRemoteAdminAction("cancelled", resource, "pending change discarded")
		return "Your pending remote change was discarded. No action was executed." +
			telegramRemoteAdminAuditWarning(auditErr), true, nil
	default:
		return "", false, nil
	}
}
