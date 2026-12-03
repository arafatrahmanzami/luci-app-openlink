package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func TestAdminSettingsPreservesExplicitCustomCurrency(t *testing.T) {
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
	if result["currency_symbol"] != "৳" {
		t.Fatalf("explicit currency setting changed: got %q, want %q", result["currency_symbol"], "৳")
	}
}
