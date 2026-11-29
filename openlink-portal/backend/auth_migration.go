package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func generateInitialAdminPassword() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func writeInitialAdminPassword(password string) error {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return err
	}

	path := filepath.Join(dataDir, "admin-initial-password")
	f, err := os.CreateTemp(dataDir, ".admin-initial-*.tmp")
	if err != nil {
		return err
	}

	tmp := f.Name()
	defer os.Remove(tmp)

	if err := f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err := io.WriteString(f, password+"\n"); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}

	if d, err := os.Open(dataDir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

func migrateAdminCredentials(defaultPassword string) error {
	dataMutex.Lock()
	defer dataMutex.Unlock()
	return migrateAdminCredentialsLocked(defaultPassword)
}

// Caller must hold dataMutex.
func migrateAdminCredentialsLocked(defaultPassword string) error {
	if settingsCache == nil {
		settingsCache = make(map[string]string)
	}

	storedHash, hasHash := settingsCache["admin_password_hash"]
	legacyPassword, hasLegacy := settingsCache["admin_password"]

	if hasHash {
		if !validAdminPasswordHash(storedHash) {
			return errors.New("stored administrator password hash is invalid")
		}

		storedEncrypted, hasEncrypted := settingsCache["admin_password_encrypted"]
		if hasEncrypted {
			recovered, decryptErr := decryptAdminPassword(storedEncrypted)
			if decryptErr == nil && verifyAdminPassword(storedHash, recovered) {
				if hasLegacy {
					if !verifyAdminPassword(storedHash, legacyPassword) {
						return errors.New("legacy administrator password does not match stored hash")
					}
					delete(settingsCache, "admin_password")
					if err := saveSettingsLocked(); err != nil {
						settingsCache["admin_password"] = legacyPassword
						return fmt.Errorf("remove legacy administrator password: %w", err)
					}
				}
				return nil
			}
		}

		if !hasLegacy || !verifyAdminPassword(storedHash, legacyPassword) {
			return errors.New("encrypted administrator password is unavailable and no matching legacy password exists")
		}

		encrypted, err := encryptAdminPassword(legacyPassword)
		if err != nil {
			return fmt.Errorf("encrypt legacy administrator password: %w", err)
		}

		settingsCache["admin_password_encrypted"] = encrypted
		delete(settingsCache, "admin_password")
		if err := saveSettingsLocked(); err != nil {
			settingsCache["admin_password"] = legacyPassword
			if hasEncrypted {
				settingsCache["admin_password_encrypted"] = storedEncrypted
			} else {
				delete(settingsCache, "admin_password_encrypted")
			}
			return fmt.Errorf("persist encrypted administrator password: %w", err)
		}
		return nil
	}

	initialPassword := !hasLegacy ||
		legacyPassword == "" ||
		legacyPassword == defaultPassword

	password := legacyPassword
	if initialPassword {
		var err error
		password, err = generateInitialAdminPassword()
		if err != nil {
			return fmt.Errorf("generate initial administrator password: %w", err)
		}
	}

	hash, err := hashAdminPassword(password)
	if err != nil {
		return fmt.Errorf("hash administrator password: %w", err)
	}
	encrypted, err := encryptAdminPassword(password)
	if err != nil {
		return fmt.Errorf("encrypt administrator password: %w", err)
	}

	if initialPassword {
		if err := writeInitialAdminPassword(password); err != nil {
			return fmt.Errorf("save initial administrator password: %w", err)
		}
	}

	oldSettings := make(map[string]string, len(settingsCache))
	for key, value := range settingsCache {
		oldSettings[key] = value
	}

	settingsCache["admin_password_hash"] = hash
	settingsCache["admin_password_encrypted"] = encrypted
	delete(settingsCache, "admin_password")

	if initialPassword {
		settingsCache["admin_password_change_required"] = "1"
	}

	if err := saveSettingsLocked(); err != nil {
		settingsCache = oldSettings
		if initialPassword {
			_ = os.Remove(filepath.Join(dataDir, "admin-initial-password"))
		}
		return fmt.Errorf("persist administrator credential migration: %w", err)
	}

	return nil
}

// replaceAdminPasswordHash atomically saves the new hash and removes legacy
// credential fields. Existing settings are restored if persistence fails.
func replaceAdminPasswordHash(encoded, password string) error {
	if !validAdminPasswordHash(encoded) {
		return errors.New("invalid administrator password hash")
	}
	encrypted, err := encryptAdminPassword(password)
	if err != nil {
		return fmt.Errorf("encrypt administrator password: %w", err)
	}

	dataMutex.Lock()
	defer dataMutex.Unlock()

	oldSettings := make(map[string]string, len(settingsCache))
	for key, value := range settingsCache {
		oldSettings[key] = value
	}

	settingsCache["admin_password_hash"] = encoded
	settingsCache["admin_password_encrypted"] = encrypted
	delete(settingsCache, "admin_password")
	delete(settingsCache, "admin_password_change_required")

	if err := saveSettingsLocked(); err != nil {
		settingsCache = oldSettings
		return fmt.Errorf("persist administrator password change: %w", err)
	}

	// The settings update is committed. Failure to remove this root-only
	// bootstrap file must not falsely report that the password change failed.
	_ = os.Remove(filepath.Join(dataDir, "admin-initial-password"))
	return nil
}
