package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestAdminSettingsDoesNotExposeCredentials(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"brand_name":                     "OpenLink",
		"currency_symbol":                "$",
		"active_theme":                   "default",
		"admin_password":                 "legacy-secret",
		"admin_password_hash":            "argon2id-secret",
		"admin_password_change_required": "1",
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/settings", nil)
	rec := httptest.NewRecorder()

	adminGetSettingsHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var result map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{
		"admin_password",
		"admin_password_hash",
		"admin_password_change_required",
	} {
		if _, exists := result[key]; exists {
			t.Errorf("sensitive setting %q was exposed", key)
		}
	}

	if result["brand_name"] != "OpenLink" ||
		result["currency_symbol"] != "BDT " ||
		result["active_theme"] != "default" {
		t.Fatal("frontend settings were not returned correctly")
	}
}

func TestAdminSettingsRejectsWrongMethod(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/admin/settings", nil)
	rec := httptest.NewRecorder()

	adminGetSettingsHandler(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rec.Code)
	}
}

func TestAdminSettingsAlwaysUsesBDTForVoucherAccounting(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"currency_symbol": "৳",
		"active_theme":    "default",
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/settings", nil)
	rec := httptest.NewRecorder()
	adminGetSettingsHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var result map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["currency_symbol"] != "BDT " {
		t.Fatalf("dashboard currency = %q, want BDT", result["currency_symbol"])
	}
}

func TestAdminUpdateSettingsRequiresPost(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/admin/update-settings", nil)
	rec := httptest.NewRecorder()
	adminUpdateSettingsHandler(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rec.Code)
	}
	if got := rec.Header().Get("Allow"); got != http.MethodPost {
		t.Fatalf("Allow header = %q, want POST", got)
	}
}

func TestAdminUpdateSettingsBatchesAndPersistsSupportedFields(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"brand_name":      "Old name",
		"active_theme":    "default",
		"currency_symbol": "USD",
		"unrelated":       "keep",
	})

	body := `{"brand_name":"New name","active_theme":"modern","currency_symbol":"USD","ignored":"value"}`
	req := httptest.NewRequest(http.MethodPost, "/admin/update-settings", strings.NewReader(body))
	rec := httptest.NewRecorder()
	adminUpdateSettingsHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var disk map[string]string
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"brand_name":      "New name",
		"active_theme":    "modern",
		"currency_symbol": "BDT ",
		"unrelated":       "keep",
	} {
		if got := disk[key]; got != want {
			t.Errorf("persisted %s = %q, want %q", key, got, want)
		}
	}
	if _, exists := disk["ignored"]; exists {
		t.Fatal("unsupported setting was persisted")
	}
}

func TestAdminUpdateSettingsReportsPersistenceFailureAndRollsBackCache(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"brand_name":   "Original",
		"active_theme": "default",
	})
	oldPath := settingsPath
	settingsPath = dataDir // Renaming a temp file over the existing directory must fail.
	t.Cleanup(func() { settingsPath = oldPath })

	req := httptest.NewRequest(http.MethodPost, "/admin/update-settings",
		strings.NewReader(`{"brand_name":"Changed","active_theme":"modern"}`))
	rec := httptest.NewRecorder()
	adminUpdateSettingsHandler(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", rec.Code, rec.Body.String())
	}
	if settingsCache["brand_name"] != "Original" || settingsCache["active_theme"] != "default" {
		t.Fatalf("in-memory settings changed after failed persistence: %#v", settingsCache)
	}
}

func TestAdminUpdateSettingsRejectsInvalidThemeAndUnsupportedOnlyPayload(t *testing.T) {
	setupMigrationTest(t, map[string]string{"active_theme": "default"})

	for _, body := range []string{
		`{"active_theme":"../../etc"}`,
		`{"unknown":"value"}`,
		`null`,
		`{"brand_name":"valid"} {"brand_name":"trailing"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/admin/update-settings", strings.NewReader(body))
		rec := httptest.NewRecorder()
		adminUpdateSettingsHandler(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %q: expected 400, got %d: %s", body, rec.Code, rec.Body.String())
		}
	}
	if settingsCache["active_theme"] != "default" {
		t.Fatal("invalid setting payload changed the cached theme")
	}
}
