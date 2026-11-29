package main

import (
	"errors"
	"strings"
)

// migrateAdminCredentialsWithLegacy imports a legacy UCI password atomically.
// Existing backend credentials remain authoritative.
func migrateAdminCredentialsWithLegacy(defaultPassword, suppliedLegacy string) error {
	if len(suppliedLegacy) > adminPasswordMaxBytes ||
		strings.ContainsAny(suppliedLegacy, "\r\n") {
		return errors.New("legacy administrator password is invalid")
	}

	dataMutex.Lock()
	defer dataMutex.Unlock()

	if settingsCache == nil {
		settingsCache = make(map[string]string)
	}

	// An established backend hash takes precedence over UCI.
	if _, hasHash := settingsCache["admin_password_hash"]; hasHash {
		return migrateAdminCredentialsLocked(defaultPassword)
	}

	if suppliedLegacy == "" || suppliedLegacy == defaultPassword {
		return migrateAdminCredentialsLocked(defaultPassword)
	}

	oldPassword, hadOldPassword := settingsCache["admin_password"]

	if hadOldPassword && oldPassword != "" &&
		oldPassword != defaultPassword &&
		oldPassword != suppliedLegacy {
		return errors.New("UCI administrator password conflicts with backend legacy password")
	}

	settingsCache["admin_password"] = suppliedLegacy

	if err := migrateAdminCredentialsLocked(defaultPassword); err != nil {
		// Restore the original legacy value after migration failure.
		if hadOldPassword {
			settingsCache["admin_password"] = oldPassword
		} else {
			delete(settingsCache, "admin_password")
		}
		return err
	}

	return nil
}
