package main

import (
	"os"
	"path/filepath"
	"testing"
)

func setupMigrationTest(t *testing.T, initial map[string]string) {
	t.Helper()

	oldDir := dataDir
	oldPath := settingsPath
	oldCache := settingsCache
	oldCredentialKeyPath := credentialKeyPath

	dir := t.TempDir()
	dataDir = dir
	credentialKeyPath = filepath.Join(dir, "openlink", "credential.key")
	settingsPath = filepath.Join(dir, "settings.json")
	settingsCache = initial

	t.Cleanup(func() {
		dataDir = oldDir
		settingsPath = oldPath
		settingsCache = oldCache
		credentialKeyPath = oldCredentialKeyPath
	})
}

func TestMigrationPreservesCustomPassword(t *testing.T) {
	const password = "Existing-Custom-Admin-Password"

	setupMigrationTest(t, map[string]string{
		"admin_password": password,
		"brand_name":     "OpenLink-Test",
	})

	if err := migrateAdminCredentials("openlinkadmin"); err != nil {
		t.Fatal(err)
	}

	if _, exists := settingsCache["admin_password"]; exists {
		t.Fatal("plaintext administrator password remains")
	}

	hash := settingsCache["admin_password_hash"]
	if !verifyAdminPassword(hash, password) {
		t.Fatal("existing custom password was not preserved")
	}
	recovered, err := decryptAdminPassword(settingsCache["admin_password_encrypted"])
	if err != nil || recovered != password {
		t.Fatal("existing custom password cannot be recovered")
	}

	if settingsCache["brand_name"] != "OpenLink-Test" {
		t.Fatal("unrelated setting was not preserved")
	}

	if _, err := os.Stat(filepath.Join(dataDir, "admin-initial-password")); !os.IsNotExist(err) {
		t.Fatal("unexpected initial password file")
	}

	info, err := os.Stat(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("settings permissions are %04o", info.Mode().Perm())
	}
}

func TestMigrationCreatesFreshInitialPassword(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"brand_name": "OpenLink-Fresh",
	})

	if err := migrateAdminCredentials("openlinkadmin"); err != nil {
		t.Fatal(err)
	}

	initial, err := os.ReadFile(filepath.Join(dataDir, "admin-initial-password"))
	if err != nil {
		t.Fatal(err)
	}

	password := string(initial[:len(initial)-1])
	if !verifyAdminPassword(settingsCache["admin_password_hash"], password) {
		t.Fatal("initial password does not match stored hash")
	}
	recovered, err := decryptAdminPassword(settingsCache["admin_password_encrypted"])
	if err != nil || recovered != password {
		t.Fatal("initial password cannot be recovered")
	}

	if settingsCache["admin_password_change_required"] != "1" {
		t.Fatal("initial password change was not required")
	}

	firstHash := settingsCache["admin_password_hash"]
	firstEncrypted := settingsCache["admin_password_encrypted"]
	if err := migrateAdminCredentials("openlinkadmin"); err != nil {
		t.Fatal(err)
	}
	if settingsCache["admin_password_hash"] != firstHash {
		t.Fatal("second migration unexpectedly changed password hash")
	}
	if settingsCache["admin_password_encrypted"] != firstEncrypted {
		t.Fatal("second migration unexpectedly changed encrypted password")
	}

	info, err := os.Stat(filepath.Join(dataDir, "admin-initial-password"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("initial password file permissions are %04o", info.Mode().Perm())
	}
}

func TestMigrationRollsBackOnPersistenceFailure(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"admin_password": "Preserve-This-Password",
	})

	if err := os.Mkdir(settingsPath, 0700); err != nil {
		t.Fatal(err)
	}

	err := migrateAdminCredentials("openlinkadmin")
	if err == nil {
		t.Fatal("expected persistence failure")
	}

	if settingsCache["admin_password"] != "Preserve-This-Password" {
		t.Fatal("legacy password was not restored after failed persistence")
	}

	if _, exists := settingsCache["admin_password_hash"]; exists {
		t.Fatal("uncommitted password hash remained in memory")
	}
}

func TestReplaceAdminPasswordHash(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"admin_password":                 "Old-Custom-Password",
		"admin_password_change_required": "1",
		"brand_name":                     "OpenLink-Test",
	})

	initialPath := filepath.Join(dataDir, "admin-initial-password")
	if err := os.WriteFile(initialPath, []byte("temporary-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}

	const newPassword = "New-Strong-Password-2026"
	hash, err := hashAdminPassword(newPassword)
	if err != nil {
		t.Fatal(err)
	}

	if err := replaceAdminPasswordHash(hash, newPassword); err != nil {
		t.Fatal(err)
	}

	if !verifyAdminPassword(settingsCache["admin_password_hash"], newPassword) {
		t.Fatal("new password verification failed")
	}
	decrypted, err := decryptAdminPassword(settingsCache["admin_password_encrypted"])
	if err != nil || decrypted != newPassword {
		t.Fatal("new password recovery encryption failed")
	}
	if _, ok := settingsCache["admin_password"]; ok {
		t.Fatal("plaintext password remains")
	}
	if _, ok := settingsCache["admin_password_change_required"]; ok {
		t.Fatal("password-change flag remains")
	}
	if settingsCache["brand_name"] != "OpenLink-Test" {
		t.Fatal("unrelated setting was lost")
	}
	if _, err := os.Stat(initialPath); !os.IsNotExist(err) {
		t.Fatal("initial password file was not removed")
	}
}

func TestReplaceAdminPasswordHashRollsBack(t *testing.T) {
	setupMigrationTest(t, map[string]string{
		"admin_password": "Existing-Password",
		"brand_name":     "OpenLink-Test",
	})

	hash, err := hashAdminPassword("Replacement-Password")
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(settingsPath, 0700); err != nil {
		t.Fatal(err)
	}

	err = replaceAdminPasswordHash(hash, "Replacement-Password")
	if err == nil {
		t.Fatal("expected persistence failure")
	}

	if settingsCache["admin_password"] != "Existing-Password" {
		t.Fatal("original password was not restored")
	}
	if _, ok := settingsCache["admin_password_hash"]; ok {
		t.Fatal("failed replacement left a hash in memory")
	}
}

func TestMigrationAddsRecoveryToExistingHash(t *testing.T) {
	const password = "Existing-Bcrypt-Password-2026"

	hash, err := hashAdminPassword(password)
	if err != nil {
		t.Fatal(err)
	}

	setupMigrationTest(t, map[string]string{
		"admin_password":      password,
		"admin_password_hash": hash,
		"brand_name":          "OpenLink-Test",
	})

	if err := migrateAdminCredentials("openlinkadmin"); err != nil {
		t.Fatal(err)
	}

	if settingsCache["admin_password_hash"] != hash {
		t.Fatal("existing password hash was changed")
	}
	recovered, err := decryptAdminPassword(settingsCache["admin_password_encrypted"])
	if err != nil || recovered != password {
		t.Fatal("existing password recovery failed")
	}
	if _, exists := settingsCache["admin_password"]; exists {
		t.Fatal("legacy plaintext password remains")
	}
}
