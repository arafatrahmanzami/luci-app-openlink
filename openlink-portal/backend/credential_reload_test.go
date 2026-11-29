package main

import "testing"

func TestReloadCredentialSettingsPreservesOtherSettings(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"brand_name":   "Keep-This-Brand",
		"active_theme": "old-theme",
	})

	const password = "OpenLink-Reload-Test-2026"
	hash, err := hashAdminPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := encryptAdminPassword(password)
	if err != nil {
		t.Fatal(err)
	}

	disk := map[string]string{
		"admin_password_hash":            hash,
		"admin_password_encrypted":       encrypted,
		"admin_password_change_required": "1",
	}
	if err := writeJSONAtomic(settingsPath, disk, 0600); err != nil {
		t.Fatal(err)
	}

	if err := reloadCredentialSettingsFromDisk(); err != nil {
		t.Fatal(err)
	}
	if settingsCache["admin_password_hash"] != hash {
		t.Fatal("password hash was not reloaded")
	}
	if settingsCache["admin_password_encrypted"] != encrypted {
		t.Fatal("encrypted password was not reloaded")
	}
	if settingsCache["admin_password_change_required"] != "1" {
		t.Fatal("password-change requirement was not reloaded")
	}
	if settingsCache["brand_name"] != "Keep-This-Brand" {
		t.Fatal("unrelated setting was changed")
	}
	if settingsCache["active_theme"] != "old-theme" {
		t.Fatal("unrelated theme setting was changed")
	}
}

func TestReloadRejectsMismatchedCredentials(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"admin_password_hash":      "old-hash",
		"admin_password_encrypted": "old-encrypted",
		"brand_name":               "Preserve",
	})

	hash, err := hashAdminPassword("First-Password-2026")
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := encryptAdminPassword("Different-Password-2026")
	if err != nil {
		t.Fatal(err)
	}

	if err := writeJSONAtomic(settingsPath, map[string]string{
		"admin_password_hash":      hash,
		"admin_password_encrypted": encrypted,
	}, 0600); err != nil {
		t.Fatal(err)
	}

	if err := reloadCredentialSettingsFromDisk(); err == nil {
		t.Fatal("mismatched credentials were accepted")
	}
	if settingsCache["admin_password_hash"] != "old-hash" {
		t.Fatal("failed reload changed the existing hash")
	}
	if settingsCache["admin_password_encrypted"] != "old-encrypted" {
		t.Fatal("failed reload changed the existing encrypted value")
	}
	if settingsCache["brand_name"] != "Preserve" {
		t.Fatal("failed reload changed an unrelated setting")
	}
}

func TestReloadPortalThemeFromDiskUpdatesOnlyActiveTheme(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"active_theme":    "default",
		"brand_name":      "Keep-This-Brand",
		"currency_symbol": "$",
	})

	disk := map[string]string{
		"active_theme": "music",
		"brand_name":   "Disk-Brand-Must-Not-Replace-Cache",
	}
	if err := writeJSONAtomic(settingsPath, disk, 0600); err != nil {
		t.Fatal(err)
	}
	if err := reloadPortalThemeFromDisk(); err != nil {
		t.Fatal(err)
	}
	if settingsCache["active_theme"] != "music" {
		t.Fatalf("active theme was not refreshed: %q", settingsCache["active_theme"])
	}
	if settingsCache["brand_name"] != "Keep-This-Brand" {
		t.Fatalf("theme refresh changed brand_name: %q", settingsCache["brand_name"])
	}
	if settingsCache["currency_symbol"] != "$" {
		t.Fatalf("theme refresh changed currency_symbol: %q", settingsCache["currency_symbol"])
	}
}

func TestReloadPortalThemeRejectsUnsupportedValueWithoutChangingCache(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"active_theme": "modern",
		"brand_name":   "Preserve",
	})
	if err := writeJSONAtomic(settingsPath, map[string]string{
		"active_theme": "../../etc/passwd",
	}, 0600); err != nil {
		t.Fatal(err)
	}
	if err := reloadPortalThemeFromDisk(); err == nil {
		t.Fatal("unsupported theme was accepted")
	}
	if settingsCache["active_theme"] != "modern" {
		t.Fatalf("failed theme reload changed cache: %q", settingsCache["active_theme"])
	}
	if settingsCache["brand_name"] != "Preserve" {
		t.Fatal("failed theme reload changed unrelated settings")
	}
}
