package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

func loginRetryAfter(w http.ResponseWriter, duration time.Duration) {
	seconds := int64(duration.Seconds())
	if time.Duration(seconds)*time.Second < duration {
		seconds++
	}
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
}

func adminLoginSecureHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var creds struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&creds); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}

	address := clientAddress(r.RemoteAddr)
	allowed, wait := adminLogins.Allowed(address)
	if !allowed {
		loginRetryAfter(w, wait)
		http.Error(w, `{"error":"Too many login attempts"}`, http.StatusTooManyRequests)
		return
	}

	if !adminLogins.TryAcquireHash() {
		loginRetryAfter(w, 3*time.Second)
		http.Error(w, `{"error":"Authentication busy, retry shortly"}`, http.StatusServiceUnavailable)
		return
	}
	defer adminLogins.ReleaseHash()

	encoded, err := getSetting("admin_password_hash")
	if err != nil {
		http.Error(w, `{"error":"Administrator credentials unavailable"}`, http.StatusInternalServerError)
		return
	}

	if !verifyAdminPassword(encoded, creds.Password) {
		adminLogins.RecordFailure(address)
		http.Error(w, `{"error":"Invalid credentials"}`, http.StatusUnauthorized)
		return
	}

	adminLogins.RecordSuccess(address)

	token, expiry, err := adminSessions.Create()
	if err != nil {
		http.Error(w, `{"error":"Could not create administrator session"}`, http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiry,
		MaxAge:   int(adminSessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
	passwordChangeRequired, _ := getSetting("admin_password_change_required")
	response := struct {
		Status                 string `json:"status"`
		PasswordChangeRequired bool   `json:"password_change_required"`
	}{Status: "success", PasswordChangeRequired: passwordChangeRequired == "1"}
	_ = json.NewEncoder(w).Encode(response)
}

func adminLogoutSecureHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		adminSessions.Revoke(cookie.Value)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(1, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
	w.Write([]byte(`{"status":"success"}`))
}

func adminChangePasswordSecureHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var payload struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, `{"error":"Invalid request body"}`, http.StatusBadRequest)
		return
	}
	if payload.OldPassword == "" ||
		len(payload.NewPassword) < 12 ||
		len(payload.NewPassword) > adminPasswordMaxBytes {
		http.Error(w, `{"error":"New password must be between 12 and 72 bytes"}`, http.StatusBadRequest)
		return
	}

	address := clientAddress(r.RemoteAddr)
	allowed, wait := adminLogins.Allowed(address)
	if !allowed {
		loginRetryAfter(w, wait)
		http.Error(w, `{"error":"Too many password attempts"}`, http.StatusTooManyRequests)
		return
	}

	if !adminLogins.TryAcquireHash() {
		loginRetryAfter(w, 3*time.Second)
		http.Error(w, `{"error":"Authentication busy, retry shortly"}`, http.StatusServiceUnavailable)
		return
	}
	defer adminLogins.ReleaseHash()

	currentHash, err := getSetting("admin_password_hash")
	if err != nil {
		http.Error(w, `{"error":"Administrator credentials unavailable"}`, http.StatusInternalServerError)
		return
	}
	if !verifyAdminPassword(currentHash, payload.OldPassword) {
		adminLogins.RecordFailure(address)
		http.Error(w, `{"error":"Incorrect old password"}`, http.StatusUnauthorized)
		return
	}

	newHash, err := hashAdminPassword(payload.NewPassword)
	if err != nil {
		http.Error(w, `{"error":"Could not hash new password"}`, http.StatusInternalServerError)
		return
	}
	if err := replaceAdminPasswordHash(newHash, payload.NewPassword); err != nil {
		http.Error(w, `{"error":"Could not save new password"}`, http.StatusInternalServerError)
		return
	}

	adminLogins.RecordSuccess(address)

	currentToken := ""
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		currentToken = cookie.Value
	}
	adminSessions.RevokeAllExcept(currentToken)

	w.Write([]byte(`{"status":"success"}`))
}
