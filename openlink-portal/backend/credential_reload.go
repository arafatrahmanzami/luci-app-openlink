package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

var serverPIDPath = "/var/run/voucher.pid"

// reloadCredentialSettingsFromDisk refreshes only credential fields.
// Existing portal sessions and unrelated settings are preserved.
func reloadCredentialSettingsFromDisk() error {
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		return err
	}

	var diskSettings map[string]string
	if err := json.Unmarshal(data, &diskSettings); err != nil {
		return err
	}

	hash := diskSettings["admin_password_hash"]
	encrypted := diskSettings["admin_password_encrypted"]

	if !validAdminPasswordHash(hash) {
		return errors.New("disk administrator password hash is invalid")
	}

	password, err := decryptAdminPassword(encrypted)
	if err != nil {
		return fmt.Errorf("decrypt disk administrator password: %w", err)
	}
	if !verifyAdminPassword(hash, password) {
		return errors.New("disk administrator credentials do not match")
	}

	dataMutex.Lock()
	defer dataMutex.Unlock()

	if settingsCache == nil {
		settingsCache = make(map[string]string)
	}

	settingsCache["admin_password_hash"] = hash
	settingsCache["admin_password_encrypted"] = encrypted

	if required, ok := diskSettings["admin_password_change_required"]; ok {
		settingsCache["admin_password_change_required"] = required
	} else {
		delete(settingsCache, "admin_password_change_required")
	}

	return nil
}

// reloadPortalThemeFromDisk refreshes only the active portal theme. It holds
// dataMutex while reading and updating the cache so in-process setting writes
// cannot be overwritten by a stale read. Voucher/session/policy caches remain
// untouched.
func reloadPortalThemeFromDisk() error {
	dataMutex.Lock()
	defer dataMutex.Unlock()

	data, err := os.ReadFile(settingsPath)
	if err != nil {
		return err
	}
	var diskSettings map[string]string
	if err := json.Unmarshal(data, &diskSettings); err != nil {
		return fmt.Errorf("parse settings while reloading portal theme: %w", err)
	}
	theme, ok := diskSettings["active_theme"]
	if !ok || !isSupportedPortalTheme(theme) {
		return errors.New("disk portal theme is missing or unsupported")
	}
	if settingsCache == nil {
		settingsCache = make(map[string]string)
	}
	settingsCache["active_theme"] = theme
	return nil
}

func watchRuntimeReloadSignals() {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP)

	go func() {
		for range signals {
			if err := reloadCredentialSettingsFromDisk(); err != nil {
				log.Printf("administrator credential reload failed: %v", err)
			} else {
				log.Printf("administrator credentials reloaded")
			}
			if err := reloadPortalThemeFromDisk(); err != nil {
				log.Printf("portal theme reload failed: %v", err)
			} else {
				log.Printf("portal theme reloaded")
			}
		}
	}()
}

func writeServerPID() error {
	if err := os.MkdirAll(filepath.Dir(serverPIDPath), 0755); err != nil {
		return err
	}

	pid := []byte(strconv.Itoa(os.Getpid()) + "\n")
	if err := os.WriteFile(serverPIDPath, pid, 0600); err != nil {
		return err
	}
	return os.Chmod(serverPIDPath, 0600)
}

func removeServerPID() {
	removeServerPIDFor(os.Getpid())
}

func removeServerPIDFor(pid int) {
	data, err := os.ReadFile(serverPIDPath)
	if err != nil {
		return
	}
	if strings.TrimSpace(string(data)) == strconv.Itoa(pid) {
		_ = os.Remove(serverPIDPath)
	}
}

// notifyServerRuntimeReload sends SIGHUP only to the recorded voucher_server
// process. No running server is treated as a successful no-op.
func notifyServerRuntimeReload() error {
	data, err := os.ReadFile(serverPIDPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}

	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 1 {
		return errors.New("invalid voucher server PID file")
	}

	executable, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		if os.IsNotExist(err) {
			removeServerPIDFor(pid)
			return nil
		}
		return err
	}

	executable = strings.TrimSuffix(executable, " (deleted)")
	if filepath.Base(executable) != filepath.Base(os.Args[0]) {
		return errors.New("PID file does not identify the OpenLink executable")
	}

	if err := syscall.Kill(pid, syscall.SIGHUP); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			removeServerPIDFor(pid)
			return nil
		}
		return err
	}
	return nil
}
