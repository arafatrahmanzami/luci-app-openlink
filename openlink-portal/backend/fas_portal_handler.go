package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type fasPortalHandlerDeps struct {
	readFASKey                func() (string, error)
	resolveClient             func(string) (ndsClientInfo, error)
	createSession             func(string, ndsClientInfo, string) (string, error)
	deleteSession             func(string)
	getSetting                func(string) (string, error)
	isFreeTrialEnabled        func() bool
	readPortalDisplaySettings func() portalDisplaySettings
	readTheme                 func(string) ([]byte, error)
}

func productionFASPortalHandlerDeps() fasPortalHandlerDeps {
	return fasPortalHandlerDeps{
		readFASKey:    readNDSFASKey,
		resolveClient: resolveNDSClientByRHID,
		createSession: openlinkFASessions.Create,
		deleteSession: openlinkFASessions.Delete,
		getSetting:    getSetting,
		isFreeTrialEnabled: func() bool {
			return freeTrialEnabledFromReader(readOpenLinkTrialInteger)
		},
		readPortalDisplaySettings: readPortalDisplaySettings,
		readTheme:                 os.ReadFile,
	}
}

func fasPortalHandler(w http.ResponseWriter, r *http.Request) {
	fasPortalHandlerWithDeps(w, r, productionFASPortalHandlerDeps())
}

func fasPortalHandlerWithDeps(
	w http.ResponseWriter,
	r *http.Request,
	deps fasPortalHandlerDeps,
) {
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}

	if deps.readFASKey == nil ||
		deps.resolveClient == nil ||
		deps.createSession == nil ||
		deps.deleteSession == nil ||
		deps.getSetting == nil ||
		deps.isFreeTrialEnabled == nil ||
		deps.readTheme == nil {
		http.Error(w, "FAS handler is not configured", http.StatusServiceUnavailable)
		return
	}

	fasPayload, err := extractOpenNDSFASParameter(r.URL.RawQuery)
	if err != nil {
		log.Printf("OpenLink FAS query rejected: %v", err)
		http.Error(w, "Invalid OpenNDS FAS request", http.StatusBadRequest)
		return
	}

	params, err := decodeOpenNDSFAS(fasPayload)
	if err != nil {
		log.Printf("OpenLink FAS payload rejected: %v", err)
		http.Error(w, "Invalid OpenNDS FAS request", http.StatusBadRequest)
		return
	}

	remoteIP, err := requestRemoteIPv4(r.RemoteAddr)
	if err != nil || remoteIP != params.ClientIP {
		http.Error(w, "FAS client address does not match this connection", http.StatusForbidden)
		return
	}

	// OpenNDS owns this key. It is read locally and never returned to a client.
	fasKey, err := deps.readFASKey()
	if err != nil || fasKey == "" {
		log.Printf("Could not read the OpenNDS FAS key: %v", err)
		http.Error(w, "OpenNDS FAS is not configured", http.StatusServiceUnavailable)
		return
	}

	rhid, err := deriveOpenNDSRHID(params.HID, fasKey)
	if err != nil {
		http.Error(w, "Could not validate OpenNDS FAS identity", http.StatusBadRequest)
		return
	}

	// Only the router-local OpenNDS resolver receives the RHID.
	// The raw client token remains on the router.
	client, err := deps.resolveClient(rhid)
	if err != nil {
		log.Printf("Could not resolve OpenNDS FAS client: %v", err)
		http.Error(w, "OpenNDS client session is unavailable", http.StatusUnauthorized)
		return
	}

	if client.IP != params.ClientIP ||
		!strings.EqualFold(client.MAC, params.ClientMAC) {
		http.Error(w, "OpenNDS client identity does not match the FAS request", http.StatusForbidden)
		return
	}

	sessionID, err := deps.createSession(rhid, client, params.OriginURL)
	if err != nil {
		log.Printf("Could not create OpenLink FAS session: %v", err)
		http.Error(w, "Could not create portal session", http.StatusInternalServerError)
		return
	}

	brand, err := deps.getSetting("brand_name")
	if err != nil || brand == "" {
		brand = "OpenLink"
	}

	theme, err := deps.getSetting("active_theme")
	if err != nil || theme == "" {
		theme = "default"
	}

	if !isSupportedPortalTheme(theme) {
		theme = "default"
	}

	themePath := filepath.Join(frontendDir, "themes", theme+".html")
	content, err := deps.readTheme(themePath)
	if err != nil {
		deps.deleteSession(sessionID)
		http.Error(w, "Portal unavailable", http.StatusInternalServerError)
		return
	}

	redirectURL := params.OriginURL
	if redirectURL == "" {
		redirectURL = "http://neverssl.com"
	}

	sessionJSON, err := json.Marshal(sessionID)
	if err != nil {
		deps.deleteSession(sessionID)
		http.Error(w, "Could not create portal response", http.StatusInternalServerError)
		return
	}

	redirectJSON, err := json.Marshal(redirectURL)
	if err != nil {
		deps.deleteSession(sessionID)
		http.Error(w, "Could not create portal response", http.StatusInternalServerError)
		return
	}

	// Browser-visible data contains only an opaque random session handle
	// and a validated redirect URL. Never expose HID, RHID, faskey or token.
	bootstrap := "<script>window.OPENLINK_FAS_SESSION=" +
		string(sessionJSON) +
		";window.OPENLINK_FAS_REDIRECT=" +
		string(redirectJSON) +
		";</script>"

	var displaySettings portalDisplaySettings
	if deps.readPortalDisplaySettings != nil {
		// Production uses one batched UCI read for all portal display settings.
		displaySettings = deps.readPortalDisplaySettings()
	} else if deps.isFreeTrialEnabled != nil {
		// Retain the legacy dependency fallback for existing isolated tests.
		displaySettings.FreeTrialEnabled = deps.isFreeTrialEnabled()
	}
	htmlContent := renderPortalThemeWithSettings(content, brand, displaySettings)

	if strings.Contains(htmlContent, "</body>") {
		htmlContent = strings.Replace(
			htmlContent,
			"</body>",
			bootstrap+"</body>",
			1,
		)
	} else {
		htmlContent += bootstrap
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(htmlContent))
}
