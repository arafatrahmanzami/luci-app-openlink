package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// subnetOf maps a client IP to its /24 zone label, e.g.
// "192.168.8.42" -> "192.168.8.0/24". Empty for blank/malformed IPs.
func subnetOf(ip string) string {
	p := strings.Split(ip, ".")
	if len(p) != 4 {
		return ""
	}
	return fmt.Sprintf("%s.%s.%s.0/24", p[0], p[1], p[2])
}

var sessionCookieName = "voucher-admin-session"
var frontendDir = "frontend"

func init() {
	// Check if we are on the router (production) or local (dev)
	if _, err := os.Stat("/www/voucher"); err == nil {
		frontendDir = "/www/voucher"
	}
}

func generateVoucherCode() (string, error) {
	bytes := make([]byte, 4) // 8 characters hex
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

func authMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || !adminSessions.Validate(cookie.Value) {
			http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}

		required, err := getSetting("admin_password_change_required")
		if err == nil && required == "1" {
			switch r.URL.Path {
			case "/admin/settings", "/admin/change-password":
				// Permit the settings read and mandatory password change.
			default:
				http.Error(w, `{"error":"Password change required","code":"password_change_required"}`, http.StatusForbidden)
				return
			}
		}

		next.ServeHTTP(w, r)
	}
}

func openPrivateLog(path string) (*os.File, error) {
	logFile, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	// OpenFile's mode does not tighten permissions on an existing file.
	// Force private permissions so logs from older builds cannot remain
	// readable by unprivileged local processes after an upgrade.
	if err := logFile.Chmod(0600); err != nil {
		_ = logFile.Close()
		return nil, err
	}
	return logFile, nil
}

func setupLogging() {
	// On OpenWrt, /tmp is a ramdisk. Keep voucher and client metadata private.
	logFile, err := openPrivateLog("/tmp/voucher.log")
	if err == nil {
		log.SetOutput(logFile)
	}
}

func main() {
	if len(os.Args) > 1 {
		if err := runAdminCLI(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	setupLogging()

	// Setup database
	if err := setupDatabase(); err != nil {
		log.Fatalf("Failed to setup database: %v", err)
	}

	// Enforce archive PII retention at startup and once per day, even if the
	// administrator never opens the archive page.
	startManualPaymentArchiveRetentionWorker()

	if existingVouchers, err := getVouchers(); err == nil {
		if recoveryErr := recoverVoucherPeriodQuotaSessions(existingVouchers); recoveryErr != nil {
			log.Printf("OpenLink recurring quota startup recovery failed; recurring voucher authorizations remain blocked: %v", recoveryErr)
			setVoucherPeriodQuotaRecoveryError(recoveryErr)
		} else {
			setVoucherPeriodQuotaRecoveryError(nil)
		}
	} else {
		recoveryErr := fmt.Errorf("load vouchers for recurring quota recovery: %w", err)
		log.Printf("OpenLink recurring quota startup recovery failed; recurring voucher authorizations remain blocked: %v", recoveryErr)
		setVoucherPeriodQuotaRecoveryError(recoveryErr)
	}

	if err := initializeVoucherQuotaRuntime(); err != nil {
		setVoucherQuotaRecoveryError(err)
		log.Printf("OpenLink nft quota initialization failed; limited voucher authorization will remain blocked until recovery succeeds: %v", err)
	} else {
		setVoucherQuotaRecoveryError(nil)
	}
	if err := initializeAccessQuotaRuntime(); err != nil {
		log.Printf("OpenLink Trial/Provider Pass quota initialization failed: %v", err)
	}

	// Initialize admin password if not set
	if err := migrateAdminCredentials("openlinkadmin"); err != nil {
		log.Fatalf("Failed to initialize admin password: %v", err)
	}

	if err := writeServerPID(); err != nil {
		log.Fatalf("Failed to write voucher server PID: %v", err)
	}
	defer removeServerPID()
	watchRuntimeReloadSignals()
	startTelegramRemoteControl()

	// Validate optional HTTPS management before exposing administrator routes.
	// A bad certificate, invalid bind or listener error must not take down the
	// captive portal/FAS server. If HTTPS was requested or its configuration
	// cannot be validated, keep plaintext /admin/ blocked until repaired.
	adminHTTPS, configErr := readAdminHTTPSConfig()
	blockHTTPAdmin := shouldBlockHTTPAdmin(adminHTTPS, configErr, nil)
	var adminMux http.Handler = newAdminMux()
	if adminHTTPS.Enabled {
		adminMux = adminFrameAncestors(adminMux, adminHTTPS.LuCIOrigin)
	}
	if configErr != nil {
		log.Printf("HTTPS management is unavailable; plaintext admin remains blocked while captive portal continues: %v", configErr)
	} else if adminHTTPS.Enabled {
		listenerErr := startAdminHTTPS(adminHTTPS, adminMux)
		blockHTTPAdmin = shouldBlockHTTPAdmin(adminHTTPS, nil, listenerErr)
		if listenerErr != nil {
			log.Printf("HTTPS management listener could not start; plaintext admin remains blocked while captive portal continues: %v", listenerErr)
		} else {
			log.Printf("HTTPS management listener started on %s", adminHTTPS.Address)
		}
	}

	portalMux := newPortalMux(adminMux, blockHTTPAdmin)

	log.Printf("Starting captive portal/FAS HTTP server on :7891, serving from %s", frontendDir)
	server := &http.Server{
		Addr:              ":7891",
		Handler:           portalMux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	if err := server.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}

func newAdminMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("/admin/login", adminNetworkOnly(http.HandlerFunc(adminLoginSecureHandler)))
	mux.Handle("/admin/add", adminNetworkOnly(authMiddleware(adminAddHandler)))
	mux.Handle("/admin/update", adminNetworkOnly(authMiddleware(adminUpdateHandler)))
	mux.Handle("/admin/delete", adminNetworkOnly(authMiddleware(adminDeleteHandler)))
	mux.Handle("/admin/vouchers", adminNetworkOnly(authMiddleware(adminVouchersHandler)))
	mux.Handle("/admin/sessions", adminNetworkOnly(authMiddleware(adminSessionsHandler)))
	mux.Handle("/admin/sessions/deauthenticate", adminNetworkOnly(authMiddleware(adminSessionsDeauthenticateHandler)))
	mux.Handle("/admin/devices", adminNetworkOnly(authMiddleware(adminDevicesHandler)))
	mux.Handle("/admin/system", adminNetworkOnly(authMiddleware(adminSystemHandler)))
	mux.Handle("/admin/blocked", adminNetworkOnly(authMiddleware(adminBlockedDevicesHandler)))
	mux.Handle("/admin/notifications", adminNetworkOnly(authMiddleware(adminNotificationsHandler)))
	mux.Handle("/admin/device-identity/reviews", adminNetworkOnly(authMiddleware(adminIdentityReviewHandler)))
	mux.Handle("/admin/telegram/status", adminNetworkOnly(authMiddleware(adminTelegramStatusHandler)))
	mux.Handle("/admin/reports", adminNetworkOnly(authMiddleware(adminDataReportHandler)))
	mux.Handle("/admin/blocked/apply", adminNetworkOnly(authMiddleware(adminBlockedDevicesApplyHandler)))
	mux.Handle("/admin/allowlist", adminNetworkOnly(authMiddleware(adminMACAllowlistHandler)))
	mux.Handle("/admin/allowlist/apply", adminNetworkOnly(authMiddleware(adminMACAllowlistApplyHandler)))
	mux.Handle("/admin/audit", adminNetworkOnly(authMiddleware(adminVoucherAuditHandler)))
	mux.Handle("/admin/audit/verify", adminNetworkOnly(authMiddleware(adminVoucherAuditVerifyHandler)))
	mux.Handle("/admin/audit/export", adminNetworkOnly(authMiddleware(adminVoucherAuditExportHandler)))
	mux.Handle("/admin/provider-pass/history", adminNetworkOnly(authMiddleware(adminProviderPassHistoryHandler)))
	mux.Handle("/admin/provider-pass/history/verify", adminNetworkOnly(authMiddleware(adminProviderPassHistoryVerifyHandler)))
	mux.Handle("/admin/provider-pass/history/export", adminNetworkOnly(authMiddleware(adminProviderPassHistoryExportHandler)))
	mux.Handle("/admin/payments/plans", adminNetworkOnly(authMiddleware(adminPaymentPlansHandler)))
	mux.Handle("/admin/payments/providers", adminNetworkOnly(authMiddleware(adminPaymentProvidersHandler)))
	mux.Handle("/admin/payments/provider-config", adminNetworkOnly(authMiddleware(adminPaymentProviderConfigHandler)))
	mux.Handle("/admin/payments/broker-config", adminNetworkOnly(authMiddleware(adminPaymentBrokerConfigHandler)))
	mux.Handle("/admin/payments/orders", adminNetworkOnly(authMiddleware(adminPaymentOrdersHandler)))
	mux.Handle("/admin/payments/orders/create", adminNetworkOnly(authMiddleware(adminCreatePaymentOrderHandler)))
	mux.Handle("/admin/payments/orders/reconcile", adminNetworkOnly(authMiddleware(adminRetryPaymentOrderHandler)))
	mux.Handle("/admin/payments/orders/refund", adminNetworkOnly(authMiddleware(adminPaymentRefundHandler)))
	mux.Handle("/admin/payments/orders/status", adminNetworkOnly(authMiddleware(adminPaymentOrderStatusHandler)))
	mux.Handle("/admin/payments/manual-requests", adminNetworkOnly(authMiddleware(adminManualPaymentRequestsHandler)))
	mux.Handle("/admin/payments/archive-backup", adminNetworkOnly(authMiddleware(adminManualPaymentArchiveBackupHandler)))
	mux.Handle("/admin/change-password", adminNetworkOnly(authMiddleware(adminChangePasswordSecureHandler)))
	mux.Handle("/admin/logout", adminNetworkOnly(http.HandlerFunc(adminLogoutSecureHandler)))
	mux.Handle("/admin/stats", adminNetworkOnly(authMiddleware(adminStatsHandler)))
	mux.Handle("/admin/settings", adminNetworkOnly(authMiddleware(adminGetSettingsHandler)))
	mux.Handle("/admin/update-settings", adminNetworkOnly(authMiddleware(adminUpdateSettingsHandler)))
	mux.Handle("/admin/", adminNetworkOnly(
		http.StripPrefix("/admin", http.FileServer(http.Dir(filepath.Join(frontendDir, "admin")))),
	))
	return mux
}

func newPortalMux(adminMux http.Handler, adminHTTPSEnabled bool) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/binauth-stage", binauthStageHandler)
	mux.HandleFunc("/trial-stage", freeTrialStageHandler)
	mux.HandleFunc("/provider-pass-stage", providerPassStageHandler)
	mux.HandleFunc("/identity/start", identityStartHandler)
	mux.HandleFunc("/identity/status", identityFlowStatusHandler)
	mux.HandleFunc("/identity/verify", identitySMSVerifyHandler)
	mux.HandleFunc("/identity/return", identityReturnPageHandler)
	mux.HandleFunc("/identity/browser-signal", browserIdentitySignalHandler)
	mux.HandleFunc("/internal/dhcp-identity-event", dhcpIdentityEventHandler)
	mux.HandleFunc("/nds-deauth", ndsDeauthHandler)
	mux.HandleFunc("/binauth-check", binauthCheckHandler)
	mux.HandleFunc("/auth", authHandler)
	mux.HandleFunc("/portal", fasPortalHandler)
	mux.HandleFunc("/payment", paymentPortalHandler)
	mux.HandleFunc("/payment/start", paymentStartHandler)
	mux.HandleFunc("/payment/return", paymentReturnHandler)
	mux.HandleFunc("/payment/status", paymentStatusHandler)
	mux.HandleFunc("/payment/manual", manualPaymentPortalHandler)
	mux.HandleFunc("/payment/manual/track", manualPaymentTrackingPageHandler)
	mux.HandleFunc("/payment/manual/request", manualPaymentRequestHandler)
	mux.HandleFunc("/payment/manual/status", manualPaymentCustomerStatusHandler)
	mux.HandleFunc("/payment/manual/cancel", manualPaymentCustomerCancelHandler)
	if adminHTTPSEnabled {
		mux.Handle("/admin/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "Administrator access requires HTTPS", http.StatusNotFound)
		}))
	} else {
		mux.Handle("/admin/", adminMux)
	}
	mux.HandleFunc("/", rootHandler)
	return mux
}

func rootHandler(w http.ResponseWriter, r *http.Request) {
	// Serve static files (admin.html, admin.js, etc.)
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		http.FileServer(http.Dir(frontendDir)).ServeHTTP(w, r)
		return
	}

	// For the root or index.html, serve the themed template
	theme, err := getSetting("active_theme")
	if err != nil || !isSupportedPortalTheme(theme) {
		theme = "default"
	}

	themePath := fmt.Sprintf("%s/themes/%s.html", frontendDir, theme)
	if _, err := os.Stat(themePath); os.IsNotExist(err) {
		themePath = fmt.Sprintf("%s/themes/default.html", frontendDir)
	}

	content, err := os.ReadFile(themePath)
	if err != nil {
		http.Error(w, "Portal unavailable", http.StatusInternalServerError)
		return
	}

	brand, err := getSetting("brand_name")
	if err != nil || brand == "" {
		brand = "OpenLink"
	}
	page := renderPortalThemeWithSettings(content, brand, readPortalDisplaySettings())

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(page))
}

func validateVoucher(voucherCode string) (*Voucher, string) {
	if voucherCode == "" {
		return nil, "Voucher code is required"
	}

	voucher, err := getVoucherByCode(voucherCode)
	if err != nil {
		return nil, "Invalid voucher code"
	}

	if !voucher.IsReusable && voucher.IsUsed {
		return nil, "Voucher has already been used"
	}

	// Only check absolute expiration if the voucher has actually been used
	if voucher.IsUsed && !voucher.Expiration.IsZero() && time.Now().After(voucher.Expiration) {
		return nil, "Voucher has expired"
	}

	if voucher.IsUsed && voucher.Duration > 0 {
		if time.Since(voucher.StartTime).Minutes() > float64(voucher.Duration) {
			return nil, "Voucher access duration has expired"
		}
	}

	return voucher, ""
}

// retiredLegacyAuthHandler rejects the old MAC-based authentication endpoints.
func retiredLegacyAuthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	http.Error(
		w,
		"This legacy endpoint is retired. Submit vouchers through the portal.",
		http.StatusGone,
	)
}

func authHandler(w http.ResponseWriter, r *http.Request) {
	retiredLegacyAuthHandler(w, r)
}

func adminAddHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	var v Voucher
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		http.Error(w, `{"error": "Invalid request body"}`, http.StatusBadRequest)
		return
	}

	newVoucher, err := addVoucherWithQuota(v, newNftRuntime(), "")
	if err != nil {
		status := http.StatusInternalServerError
		switch err.Error() {
		case "duration must be greater than zero",
			"data limit cannot be negative",
			"price must be a finite non-negative number",
			"price must have no more than two decimal places",
			"voucher concurrent device limit must be between 1 and 16",
			"single-use vouchers must have a concurrent device limit of 1",
			"voucher upload limit must be between 0 and 2147483647",
			"voucher download limit must be between 0 and 2147483647",
			fmt.Sprintf("voucher idle timeout must be between 0 and %d minutes", maxNDSIdleTimeoutMinutes),
			"daily/monthly voucher quota must be between 0 and 2147483647 MB",
			"a valid IANA timezone is required when daily/monthly quotas are enabled",
			"voucher quota timezone must be a valid IANA timezone":
			status = http.StatusBadRequest
		}
		if errors.Is(err, errVoucherCodeExists) || errors.Is(err, errVoucherHasActiveClients) {
			status = http.StatusConflict
		} else if strings.Contains(err.Error(), "quota") || strings.Contains(err.Error(), "nft") {
			status = http.StatusServiceUnavailable
		}
		http.Error(w, `{"error":`+strconv.Quote(err.Error())+`}`, status)
		return
	}
	if err := json.NewEncoder(w).Encode(newVoucher); err != nil {
		log.Printf("Could not encode new voucher response: %v", err)
	}
}

func adminUpdateHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	var payload struct {
		ID                     int      `json:"id"`
		Code                   string   `json:"code"`
		Name                   string   `json:"name"`
		Duration               *int     `json:"duration"`
		Price                  *float64 `json:"price"`
		DataLimit              *int     `json:"data_limit"`
		UploadLimit            *int     `json:"upload_limit"`
		DownloadLimit          *int     `json:"download_limit"`
		IdleTimeout            *int     `json:"idle_timeout"`
		DailyUploadLimitMB     *int     `json:"daily_upload_limit_mb"`
		DailyDownloadLimitMB   *int     `json:"daily_download_limit_mb"`
		MonthlyUploadLimitMB   *int     `json:"monthly_upload_limit_mb"`
		MonthlyDownloadLimitMB *int     `json:"monthly_download_limit_mb"`
		QuotaTimezone          *string  `json:"quota_timezone"`
		IsReusable             *bool    `json:"is_reusable"`
		MaxDevices             *int     `json:"max_devices"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}
	if payload.UploadLimit != nil && (*payload.UploadLimit < 0 || *payload.UploadLimit > 2147483647) {
		http.Error(w, `{"error":"voucher upload limit must be between 0 and 2147483647"}`, http.StatusBadRequest)
		return
	}
	if payload.DownloadLimit != nil && (*payload.DownloadLimit < 0 || *payload.DownloadLimit > 2147483647) {
		http.Error(w, `{"error":"voucher download limit must be between 0 and 2147483647"}`, http.StatusBadRequest)
		return
	}
	// All editable numeric and boolean values must be explicitly supplied.
	// Missing JSON fields must never silently reset existing voucher settings.
	if payload.ID <= 0 ||
		payload.Duration == nil || *payload.Duration <= 0 ||
		payload.DataLimit == nil || *payload.DataLimit < 0 ||
		payload.Price == nil || *payload.Price < 0 ||
		payload.IsReusable == nil {
		http.Error(w, `{"error":"All voucher fields are required and must be valid"}`, http.StatusBadRequest)
		return
	}

	if payload.MaxDevices != nil && (*payload.MaxDevices < 1 || *payload.MaxDevices > maxVoucherConcurrentDevices) {
		http.Error(w, `{"error":"voucher concurrent device limit must be between 1 and 16"}`, http.StatusBadRequest)
		return
	}

	// Older management clients may omit optional rate/device fields.
	// The updater preserves omitted device limits while holding its write lock.
	uploadLimit, downloadLimit := 0, 0
	maxDevices := 0
	idleTimeout := -1
	dailyUploadLimitMB, dailyDownloadLimitMB := -1, -1
	monthlyUploadLimitMB, monthlyDownloadLimitMB := -1, -1
	var quotaTimezone *string
	dataMutex.RLock()
	for _, current := range vouchersCache {
		if current.ID == payload.ID {
			uploadLimit = current.UploadLimit
			downloadLimit = current.DownloadLimit
			idleTimeout = current.IdleTimeout
			dailyUploadLimitMB = current.DailyUploadLimitMB
			dailyDownloadLimitMB = current.DailyDownloadLimitMB
			monthlyUploadLimitMB = current.MonthlyUploadLimitMB
			monthlyDownloadLimitMB = current.MonthlyDownloadLimitMB
			break
		}
	}
	dataMutex.RUnlock()
	if payload.MaxDevices != nil {
		maxDevices = *payload.MaxDevices
	}
	if payload.UploadLimit != nil {
		uploadLimit = *payload.UploadLimit
	}
	if payload.DownloadLimit != nil {
		downloadLimit = *payload.DownloadLimit
	}
	if payload.IdleTimeout != nil {
		idleTimeout = *payload.IdleTimeout
	}
	if payload.DailyUploadLimitMB != nil {
		dailyUploadLimitMB = *payload.DailyUploadLimitMB
	}
	if payload.DailyDownloadLimitMB != nil {
		dailyDownloadLimitMB = *payload.DailyDownloadLimitMB
	}
	if payload.MonthlyUploadLimitMB != nil {
		monthlyUploadLimitMB = *payload.MonthlyUploadLimitMB
	}
	if payload.MonthlyDownloadLimitMB != nil {
		monthlyDownloadLimitMB = *payload.MonthlyDownloadLimitMB
	}
	if payload.QuotaTimezone != nil {
		value := *payload.QuotaTimezone
		quotaTimezone = &value
	}

	updated, err := updateVoucherWithQuotaRatesDevicesIdleAndRecurring(
		payload.ID,
		payload.Code,
		payload.Name,
		*payload.Duration,
		*payload.Price,
		*payload.DataLimit,
		uploadLimit,
		downloadLimit,
		*payload.IsReusable,
		maxDevices,
		idleTimeout,
		dailyUploadLimitMB, dailyDownloadLimitMB, monthlyUploadLimitMB, monthlyDownloadLimitMB,
		quotaTimezone,
		newNftRuntime(),
		"",
	)
	if err != nil {
		status := http.StatusInternalServerError
		switch err.Error() {
		case "voucher not found":
			status = http.StatusNotFound
		case "voucher code already exists":
			status = http.StatusConflict
		case "duration must be greater than zero", "data limit cannot be negative",
			"price must be a finite non-negative number",
			"price must have no more than two decimal places",
			"voucher concurrent device limit must be between 1 and 16",
			"single-use vouchers must have a concurrent device limit of 1",
			"voucher upload limit must be between 0 and 2147483647",
			"voucher download limit must be between 0 and 2147483647",
			fmt.Sprintf("voucher idle timeout must be between 0 and %d minutes", maxNDSIdleTimeoutMinutes),
			"daily/monthly voucher quota must be between 0 and 2147483647 MB",
			"a valid IANA timezone is required when daily/monthly quotas are enabled",
			"voucher quota timezone must be a valid IANA timezone":
			status = http.StatusBadRequest
		}
		if errors.Is(err, errVoucherHasActiveClients) {
			status = http.StatusConflict
		} else if strings.Contains(err.Error(), "quota") || strings.Contains(err.Error(), "nft") {
			status = http.StatusServiceUnavailable
		}
		http.Error(w, `{"error":`+strconv.Quote(err.Error())+`}`, status)
		return
	}

	if err := json.NewEncoder(w).Encode(updated); err != nil {
		log.Printf("Could not encode updated voucher response: %v", err)
	}
}

func adminDeleteHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	var payload struct {
		ID int `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}
	if payload.ID <= 0 {
		http.Error(w, `{"error":"Voucher ID must be positive"}`, http.StatusBadRequest)
		return
	}

	if err := deleteVoucherWithCleanup(
		payload.ID, newNftRuntime(), deauthenticateVoucherSession,
	); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, errVoucherNotFound) {
			status = http.StatusNotFound
		}
		if status == http.StatusInternalServerError && strings.Contains(err.Error(), "deauthenticate voucher session") {
			status = http.StatusBadGateway
		}
		http.Error(w, `{"error":`+strconv.Quote(err.Error())+`}`, status)
		return
	}
	w.Write([]byte(`{"status":"success"}`))
}

func adminVouchersHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	vouchers, err := getVouchers()
	if err != nil {
		http.Error(w, `{"error": "Internal server error"}`, http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(vouchers)
}

func adminGetSettingsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	settings := make(map[string]string)
	dataMutex.RLock()
	for _, key := range []string{"brand_name", "currency_symbol", "active_theme"} {
		if value, ok := settingsCache[key]; ok {
			settings[key] = value
		}
	}
	dataMutex.RUnlock()

	// Voucher prices are stored and labelled in Bangladeshi taka. Keep
	// dashboard summaries in the same unit regardless of legacy settings.
	settings["currency_symbol"] = "BDT "
	if _, ok := settings["brand_name"]; !ok {
		settings["brand_name"] = "OpenLink"
	}
	json.NewEncoder(w).Encode(settings)
}

func adminUpdateSettingsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	var newSettings map[string]string
	if err := decoder.Decode(&newSettings); err != nil || newSettings == nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}
	var trailing interface{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}

	updates := make(map[string]string, len(newSettings))
	for key, value := range newSettings {
		switch key {
		case "currency_symbol":
			// BDT is the single accounting unit for voucher prices.
			updates[key] = "BDT "
		case "active_theme":
			if !isSupportedPortalTheme(value) {
				http.Error(w, `{"error":"Unsupported portal theme"}`, http.StatusBadRequest)
				return
			}
			updates[key] = value
		case "brand_name":
			if len(value) > 128 {
				http.Error(w, `{"error":"Brand name must be 128 bytes or fewer"}`, http.StatusBadRequest)
				return
			}
			updates[key] = value
		}
	}
	if len(updates) == 0 {
		http.Error(w, `{"error":"No supported settings were provided"}`, http.StatusBadRequest)
		return
	}

	// Batch all accepted fields into one atomic, fsynced settings-file update.
	if err := setSettings(updates); err != nil {
		log.Printf("Could not persist admin settings: %v", err)
		http.Error(w, `{"error":"Could not persist settings"}`, http.StatusInternalServerError)
		return
	}
	_, _ = w.Write([]byte(`{"status":"success"}`))
}

func adminStatsHandler(w http.ResponseWriter, r *http.Request) {
	clients, clientsErr := readAdminOpenNDSClients()
	if clientsErr == nil {
		if err := observeAdminOpenNDSClientSnapshot(clients, time.Now()); err != nil {
			log.Printf("OpenLink notification snapshot update failed: %v", err)
		}
	}
	liveUsers := 0
	if clientsErr == nil {
		for _, client := range clients {
			if client.State == ndsStateAuthenticated {
				liveUsers++
			}
		}
	}
	summary := readAdminDashboardDeviceSummary(clients, clientsErr == nil)
	adminStatsHandlerWithSnapshot(w, r, liveUsers, clientsErr == nil, summary)
}

func getOpenNDSLiveClientCountWithNotifications() (int, error) {
	clients, err := readAdminOpenNDSClients()
	if err != nil {
		return 0, err
	}
	if err := observeAdminOpenNDSClientSnapshot(clients, time.Now()); err != nil {
		log.Printf("OpenLink notification snapshot update failed: %v", err)
	}
	count := 0
	for _, client := range clients {
		if client.State == ndsStateAuthenticated {
			count++
		}
	}
	return count, nil
}

// adminStatsHandlerWithLiveUsers makes the OpenNDS snapshot dependency
// testable while keeping the production path request-scoped and non-polling.
func adminStatsHandlerWithLiveUsers(
	w http.ResponseWriter,
	r *http.Request,
	readLiveUsers func() (int, error),
) {
	liveUsersValue := interface{}(nil)
	liveUsersAvailable := false
	if readLiveUsers != nil {
		liveUsers, liveUsersErr := readLiveUsers()
		if liveUsersErr != nil {
			log.Printf("Could not read OpenNDS live client count for admin dashboard: %v", liveUsersErr)
		} else if liveUsers >= 0 {
			liveUsersValue = liveUsers
			liveUsersAvailable = true
		}
	}
	adminStatsHandlerWithSnapshot(w, r, liveUsersValue, liveUsersAvailable, adminDashboardDeviceSummary{})
}

func adminStatsHandlerWithSnapshot(
	w http.ResponseWriter,
	r *http.Request,
	liveUsersValue interface{},
	liveUsersAvailable bool,
	deviceSummary adminDashboardDeviceSummary,
) {
	w.Header().Set("Content-Type", "application/json")
	vouchers, _ := getVouchers()
	now := time.Now()
	var totalRevenue float64
	activeVouchers := 0
	expiredCount := 0
	unusedCount := 0

	salesByMonth := make(map[string]float64)
	sixMonthsAgo := now.AddDate(0, -6, 0)
	topPlans := make(map[string]int)
	zoneCounts := make(map[string]int) // redeemed sessions per /24 subnet

	for _, v := range vouchers {
		totalRevenue += v.Price
		if v.Name != "" {
			topPlans[v.Name]++
		}
		if v.IsUsed {
			if zone := subnetOf(v.UserIP); zone != "" {
				zoneCounts[zone]++
			}
		}
		if !v.CreatedAt.IsZero() && v.CreatedAt.After(sixMonthsAgo) {
			month := v.CreatedAt.Format("2006-01")
			salesByMonth[month] += v.Price
		}
		if v.IsUsed {
			expires := v.StartTime.Add(time.Duration(v.Duration) * time.Minute)
			if now.After(expires) {
				expiredCount++
			} else {
				activeVouchers++
			}
		} else {
			unusedCount++
		}
	}

	salesLabels := make([]string, 0)
	salesData := make([]float64, 0)
	for i := 5; i >= 0; i-- {
		month := now.AddDate(0, -i, 0)
		monthKey := month.Format("2006-01")
		salesLabels = append(salesLabels, month.Format("Jan"))
		salesData = append(salesData, salesByMonth[monthKey])
	}

	type plan struct {
		Name  string `json:"name"`
		Sales int    `json:"sales"`
	}
	planList := make([]plan, 0)
	for name, sales := range topPlans {
		planList = append(planList, plan{Name: name, Sales: sales})
	}

	// Sort zones by label so the dashboard radar stays stable across requests.
	zoneLabels := make([]string, 0, len(zoneCounts))
	for zone := range zoneCounts {
		zoneLabels = append(zoneLabels, zone)
	}
	sort.Strings(zoneLabels)
	zoneData := make([]int, 0, len(zoneLabels))
	for _, zone := range zoneLabels {
		zoneData = append(zoneData, zoneCounts[zone])
	}

	stats := map[string]interface{}{
		"total_revenue":        totalRevenue,
		"active_vouchers":      activeVouchers,
		"live_users":           liveUsersValue,
		"live_users_available": liveUsersAvailable,
		"device_summary":       deviceSummary,
		"sales_stats":          map[string]interface{}{"labels": salesLabels, "data": salesData},
		"voucher_status":       map[string]int{"active": activeVouchers, "expired": expiredCount, "unused": unusedCount},
		"top_plans":            planList,
		"traffic_by_zone":      map[string]interface{}{"labels": zoneLabels, "data": zoneData},
	}
	_ = json.NewEncoder(w).Encode(stats)
}

func binauthStageHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"POST required"}`, http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, `{"error":"Invalid authentication request"}`, http.StatusBadRequest)
		return
	}

	voucherCode := strings.TrimSpace(r.PostFormValue("voucher"))
	fasSessionID := strings.TrimSpace(r.PostFormValue("fas_session"))
	token := strings.TrimSpace(r.PostFormValue("tok"))
	rhid := strings.TrimSpace(r.PostFormValue("rhid"))
	// Preferred FAS flow: the browser submits only a random opaque handle.
	// The router resolves that handle, rechecks its IP binding, and asks
	// OpenNDS to resolve the stored RHID again before authorizing anything.
	var ndsClient ndsClientInfo
	var authTarget string

	if fasSessionID != "" {
		if token != "" || rhid != "" {
			http.Error(w, `{"error":"Do not combine FAS session and legacy credentials"}`, http.StatusBadRequest)
			return
		}

		session, resolvedClient, resolveErr := resolveOpenLinkFASSession(
			fasSessionID, r.RemoteAddr,
		)
		if resolveErr != nil {
			log.Printf("Could not resolve voucher FAS session: %v", resolveErr)
			http.Error(w, `{"error":"FAS session is missing, expired, or no longer valid"}`, http.StatusUnauthorized)
			return
		}
		ndsClient = resolvedClient
		authTarget = session.RHID
	} else {
		// Temporary compatibility path for older portal pages during theme
		// migration. New FAS pages never receive or submit these credentials.
		if rhid != "" && !isLoopbackRequest(r) {
			http.Error(w, `{"error":"Router-local authentication required"}`, http.StatusForbidden)
			return
		}
		var resolveErr error
		ndsClient, authTarget, resolveErr = resolveNDSPortalClient(
			r, token, rhid, resolveNDSClient, resolveNDSClientByRHID,
		)
		if resolveErr != nil {
			log.Printf("Could not resolve preauthenticated openNDS client: %v", resolveErr)
			http.Error(w, `{"error":"Client session is missing, stale, or not awaiting authentication"}`, http.StatusUnauthorized)
			return
		}
	}

	clientMAC := ndsClient.MAC
	clientIP := ndsClient.IP
	browserID := strings.TrimSpace(r.PostFormValue("device_id"))
	var identityProofs map[string]localIdentityProof
	if len(requiredIdentityFactors()) > 0 && fasSessionID == "" {
		http.Error(w, `{"error":"Reconnect through the current OpenNDS FAS portal to complete the required identity checks"}`, http.StatusPreconditionRequired)
		return
	}
	if fasSessionID != "" {
		var proofErr error
		identityProofs, proofErr = enforceRequiredIdentityFactors(fasSessionID, ndsClient)
		if proofErr != nil {
			_ = recordIdentityReviewFailure("voucher", proofErr, browserID, ndsClient.MAC, clientIP)
			http.Error(w, `{"error":"Additional identity verification is required before voucher redemption"}`, http.StatusPreconditionRequired)
			return
		}
	}
	deviceHash, clientMAC, err := openLinkDeviceHashForVoucherIdentity(browserID, clientMAC, voucherCode)
	if err != nil {
		if reviewErr := recordIdentityReviewFailure("voucher", err, browserID, ndsClient.MAC, clientIP); reviewErr != nil {
			log.Printf("Could not persist voucher identity review item: %v", reviewErr)
		}
		log.Printf("Could not resolve voucher device identity: %v", err)
		http.Error(w, `{"error":"The selected device identity could not be verified. Check the identity mode and reconnect."}`, deviceIdentityHTTPStatus(err))
		return
	}
	if err := validateIdentityAccountBindings(deviceHash, identityProofs); err != nil {
		_ = recordIdentityReviewFailure("voucher", err, browserID, ndsClient.MAC, clientIP)
		http.Error(w, `{"error":"The verified account is already associated with a different saved device; administrator review is required"}`, http.StatusConflict)
		return
	}
	uciUp, _ := exec.Command("uci", "get", "openlink.settings.upload_limit").Output()
	uciDown, _ := exec.Command("uci", "get", "openlink.settings.download_limit").Output()
	upLimit := strings.TrimSpace(string(uciUp))
	downLimit := strings.TrimSpace(string(uciDown))
	if upLimit == "" {
		upLimit = "0"
	}
	if downLimit == "" {
		downLimit = "0"
	}

	upValue, upErr := strconv.ParseInt(upLimit, 10, 32)
	downValue, downErr := strconv.ParseInt(downLimit, 10, 32)
	if upErr != nil || downErr != nil || upValue < 0 || downValue < 0 {
		http.Error(w, `{"error":"Invalid OpenLink bandwidth limit configuration"}`, http.StatusInternalServerError)
		return
	}

	// Read OpenNDS's own configured defaults. These must be supplied
	// explicitly because ndsctl auth requires positional arguments before
	// its custom-data field.
	ndsDefaults, err := readNDSAuthLimits()
	if err != nil {
		log.Printf("Could not read OpenNDS rate/quota defaults: %v", err)
		http.Error(w, `{"error":"Could not read OpenNDS bandwidth configuration"}`, http.StatusInternalServerError)
		return
	}

	// Preserve existing OpenLink behavior: if either OpenLink global rate
	// is configured, both OpenLink direction values override OpenNDS rates.
	// Otherwise retain the OpenNDS configured rates.
	effectiveLimits := selectNDSAuthLimits(upValue, downValue, ndsDefaults)

	authorized := false
	var rollbackQuotaMapping func() error

	authorize := func(voucher Voucher) error {
		if voucher.Duration <= 0 {
			return errors.New("voucher duration must be greater than zero")
		}
		if voucher.DataLimit < 0 {
			return errors.New("voucher data limit cannot be negative")
		}

		if recoveryErr := voucherPeriodQuotaRecoveryError(); recoveryErr != nil && voucherHasRecurringQuota(voucher) {
			return fmt.Errorf("recurring voucher quota startup recovery is incomplete: %w", recoveryErr)
		}
		voucherLimits := selectVoucherNDSAuthLimits(voucher, effectiveLimits)
		periodLimits, releasePeriodReservation, err := reserveVoucherPeriodQuotaForDevice(
			voucher, deviceHash, ndsClient.Token, voucherLimits, time.Now(),
		)
		if err != nil {
			return fmt.Errorf("reserve voucher recurring quota: %w", err)
		}
		periodLimits, err = applyAdminDeviceSpeedCaps(clientMAC, periodLimits)
		if err != nil {
			if releasePeriodReservation != nil {
				if releaseErr := releasePeriodReservation(); releaseErr != nil {
					log.Printf("Could not release voucher reservation after rate-policy lookup failure: %v", releaseErr)
				}
			}
			return fmt.Errorf("apply saved device rate caps: %w", err)
		}
		args, err := buildNDSAuthArgs(authTarget, voucher, periodLimits, deviceHash)
		if err != nil {
			if releasePeriodReservation != nil {
				if releaseErr := releasePeriodReservation(); releaseErr != nil {
					log.Printf("Could not release rejected recurring quota reservation: %v", releaseErr)
				}
			}
			return err
		}

		// Install cumulative lifetime quota enforcement before granting access.
		if voucher.DataLimit > 0 {
			if recoveryErr := voucherQuotaRecoveryError(); recoveryErr != nil {
				if releasePeriodReservation != nil {
					_ = releasePeriodReservation()
				}
				return fmt.Errorf("voucher quota runtime has not completed safe startup recovery: %w", recoveryErr)
			}
			rollback, mapErr := prepareVoucherQuotaMapping(
				voucher, deviceHash, clientIP,
			)
			if mapErr != nil {
				if releasePeriodReservation != nil {
					_ = releasePeriodReservation()
				}
				return fmt.Errorf("prepare voucher quota mapping: %w", mapErr)
			}
			rollbackQuotaMapping = rollback
		}

		var stateVerified bool
		authorized, stateVerified, err = authorizeNDSClientWithRetry(
			ndsClient, args, runNDSCommand, resolveNDSClientAnyState, time.Sleep,
		)
		if authorized {
			if bindErr := commitIdentityAccountBindings(deviceHash, identityProofs); bindErr != nil {
				out, deauthErr := runNDSCommand("/usr/bin/ndsctl", "deauth", ndsClient.Token)
				deauthConfirmed := deauthErr == nil && ndsctlDeauthSucceeded(out)
				if deauthConfirmed {
					authorized = false
					if releasePeriodReservation != nil {
						if releaseErr := releasePeriodReservation(); releaseErr != nil {
							log.Printf("Could not release voucher reservation after identity-binding failure: %v", releaseErr)
						}
					}
					if rollbackQuotaMapping != nil {
						if rollbackErr := rollbackQuotaMapping(); rollbackErr != nil {
							log.Printf("Could not roll back voucher quota after identity-binding failure: %v", rollbackErr)
						}
						rollbackQuotaMapping = nil
					}
					return fmt.Errorf("verified account binding rejected: %w", bindErr)
				}
				scheduleVoucherPeriodQuotaBoundary(voucher, ndsClient.Token, false)
				return fmt.Errorf("%w: identity binding cleanup outcome is unknown: %v", errNDSAuthOutcomeUnknown, bindErr)
			}
			scheduleVoucherPeriodQuotaBoundary(voucher, ndsClient.Token, false)
			return nil
		}

		if !stateVerified {
			// The client may already be authenticated. Keep both its lifetime
			// map and recurring reservation until BinAuth/startup recovery settles it.
			log.Printf("OpenNDS voucher authorization outcome is unknown; retaining quota reservations")
			scheduleVoucherPeriodQuotaBoundary(voucher, ndsClient.Token, false)
			return fmt.Errorf("%w: voucher quota binding retained for startup reconciliation", errNDSAuthOutcomeUnknown)
		}

		if releasePeriodReservation != nil {
			if releaseErr := releasePeriodReservation(); releaseErr != nil {
				log.Printf("Could not release rejected recurring quota reservation: %v", releaseErr)
			}
		}
		if rollbackQuotaMapping != nil {
			if cleanupErr := rollbackQuotaMapping(); cleanupErr != nil {
				log.Printf("Could not roll back rejected voucher quota mapping: %v", cleanupErr)
			}
			rollbackQuotaMapping = nil
		}
		return errors.New("openNDS rejected client authorization")
	}

	// Current policy remains one browser device per voucher. The database
	// method accepts a policy limit so configurable limits can be added later.
	voucher, err := redeemVoucherWithSession(
		voucherCode,
		deviceHash,
		clientIP,
		clientMAC,
		ndsClient.Token,
		1,
		authorize,
	)
	if err != nil {
		if errors.Is(err, errNDSAuthOutcomeUnknown) {
			if fasSessionID != "" {
				openlinkFASessions.Delete(fasSessionID)
			}
			http.Error(w, `{"error":"OpenNDS could not confirm this voucher session. The redemption is reserved and any configured quota is retained for recovery. Reconnect before trying again."}`, http.StatusServiceUnavailable)
			return
		}
		if reviewErr := recordVoucherDeviceConflictReview(fasSessionID, err, browserID, ndsClient.MAC, clientIP); reviewErr != nil {
			log.Printf("Could not queue voucher device-conflict identity review: %v", reviewErr)
		}
		if authorized {
			revokeOut, revokeErr := runNDSCommand("/usr/bin/ndsctl", "deauth", ndsClient.Token)
			revokeConfirmed := revokeErr == nil && ndsctlDeauthSucceeded(revokeOut)
			if !revokeConfirmed {
				log.Printf("Could not confirm voucher client deauthentication after redemption persistence failure; retaining quota mapping: output=%q error=%v",
					strings.TrimSpace(string(revokeOut)), revokeErr)
			}
			if revokeConfirmed && rollbackQuotaMapping != nil {
				if cleanupErr := rollbackQuotaMapping(); cleanupErr != nil {
					log.Printf("Could not roll back voucher quota mapping: %v", cleanupErr)
				}
				rollbackQuotaMapping = nil
			}
		}
		log.Printf("Voucher redemption rejected: %v", err)
		http.Error(w, `{"error":"Voucher redemption or client authorization failed"}`, http.StatusUnauthorized)
		return
	}

	if fasSessionID != "" {
		consumeIdentityProofs(fasSessionID)
		openlinkFASessions.Delete(fasSessionID)
	}

	log.Printf("Voucher authorization confirmed: voucher_id=%d duration=%d",
		voucher.ID, voucher.Duration)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":   "success",
		"duration": voucher.Duration,
	})
}

func binauthCheckHandler(w http.ResponseWriter, r *http.Request) {
	retiredLegacyAuthHandler(w, r)
}
