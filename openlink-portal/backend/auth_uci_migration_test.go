package main

import "testing"

func TestMigrationImportsSuppliedLegacyPassword(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"admin_password": "openlinkadmin",
		"brand_name":     "OpenLink-Test",
	})

	const password = "legacy8"

	if err := migrateAdminCredentialsWithLegacy("openlinkadmin", password); err != nil {
		t.Fatal(err)
	}

	if _, exists := settingsCache["admin_password"]; exists {
		t.Fatal("legacy plaintext password was not removed")
	}
	if !verifyAdminPassword(settingsCache["admin_password_hash"], password) {
		t.Fatal("imported UCI password does not match stored hash")
	}

	encrypted := settingsCache["admin_password_encrypted"]
	recovered, err := decryptAdminPassword(encrypted)
	if err != nil {
		t.Fatal(err)
	}
	if recovered != password {
		t.Fatal("recovered password does not match imported password")
	}
	if settingsCache["brand_name"] != "OpenLink-Test" {
		t.Fatal("unrelated setting was changed")
	}
}

func TestMigrationRejectsConflictingLegacyPasswords(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"admin_password": "Backend-Custom-Password",
	})

	err := migrateAdminCredentialsWithLegacy(
		"openlinkadmin",
		"Different-UCI-Password",
	)
	if err == nil {
		t.Fatal("expected conflicting passwords to be rejected")
	}

	if settingsCache["admin_password"] != "Backend-Custom-Password" {
		t.Fatal("backend legacy password was changed")
	}
	if _, exists := settingsCache["admin_password_hash"]; exists {
		t.Fatal("hash should not have been created after a conflict")
	}
}

func TestMigrationKeepsExistingBackendCredential(t *testing.T) {
	setupMigrationTest(t, map[string]string{})

	const backendPassword = "Existing-Backend-Password"

	hash, err := hashAdminPassword(backendPassword)
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := encryptAdminPassword(backendPassword)
	if err != nil {
		t.Fatal(err)
	}

	settingsCache["admin_password_hash"] = hash
	settingsCache["admin_password_encrypted"] = encrypted

	if err := migrateAdminCredentialsWithLegacy(
		"openlinkadmin",
		"Possibly-Stale-UCI-Password",
	); err != nil {
		t.Fatal(err)
	}

	if settingsCache["admin_password_hash"] != hash {
		t.Fatal("existing backend hash was changed")
	}
	if settingsCache["admin_password_encrypted"] != encrypted {
		t.Fatal("existing encrypted credential was changed")
	}
	if !verifyAdminPassword(settingsCache["admin_password_hash"], backendPassword) {
		t.Fatal("existing backend password no longer verifies")
	}
}
