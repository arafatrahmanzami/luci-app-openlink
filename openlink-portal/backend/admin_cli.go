package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

func readAdminCredential() (string, error) {
	encrypted, err := getSetting("admin_password_encrypted")
	if err != nil || encrypted == "" {
		return "", errors.New("encrypted administrator credential is unavailable")
	}
	return decryptAdminPassword(encrypted)
}

func initializeCredentialStore() error {
	return initializeCredentialStoreWithLegacy("")
}

func initializeCredentialStoreWithLegacy(suppliedLegacy string) error {
	if err := setupDatabase(); err != nil {
		return err
	}
	return migrateAdminCredentialsWithLegacy("openlinkadmin", suppliedLegacy)
}

func readLegacyAdminCredential() (string, error) {
	input, err := io.ReadAll(io.LimitReader(os.Stdin, adminPasswordMaxBytes+3))
	if err != nil {
		return "", err
	}
	if len(input) > adminPasswordMaxBytes+2 {
		return "", errors.New("legacy administrator password exceeds 72 bytes")
	}

	password := strings.TrimSuffix(string(input), "\n")
	password = strings.TrimSuffix(password, "\r")

	if len(password) > adminPasswordMaxBytes {
		return "", errors.New("legacy administrator password exceeds 72 bytes")
	}
	if strings.ContainsAny(password, "\r\n") {
		return "", errors.New("legacy administrator password contains line breaks")
	}
	return password, nil
}

func runAdminCLI(args []string) error {
	if len(args) == 0 {
		return errors.New("missing command")
	}

	switch args[0] {
	case "credential-migrate":
		if len(args) != 1 {
			return errors.New("invalid credential-migrate arguments")
		}
		legacyPassword, err := readLegacyAdminCredential()
		if err != nil {
			return err
		}
		return initializeCredentialStoreWithLegacy(legacyPassword)

	case "credential-get":
		if len(args) != 1 {
			return errors.New("invalid credential-get arguments")
		}
		if err := initializeCredentialStore(); err != nil {
			return err
		}
		password, err := readAdminCredential()
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(os.Stdout, password)
		return err

	case "credential-login-payload":
		if len(args) != 1 {
			return errors.New("invalid credential-login-payload arguments")
		}
		if err := initializeCredentialStore(); err != nil {
			return err
		}
		password, err := readAdminCredential()
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]string{
			"password": password,
		})

	case "credential-set":
		if len(args) != 1 {
			return errors.New("invalid credential-set arguments")
		}
		input, err := io.ReadAll(io.LimitReader(os.Stdin, adminPasswordMaxBytes+2))
		if err != nil {
			return err
		}
		if len(input) > adminPasswordMaxBytes+1 {
			return errors.New("password exceeds 72 bytes")
		}
		password := strings.TrimSuffix(string(input), "\n")
		password = strings.TrimSuffix(password, "\r")
		if len(password) < 12 || len(password) > adminPasswordMaxBytes {
			return errors.New("password must be between 12 and 72 bytes")
		}
		if strings.ContainsAny(password, "\r\n") {
			return errors.New("password cannot contain line breaks")
		}
		if err := setupDatabase(); err != nil {
			return err
		}
		hash, err := hashAdminPassword(password)
		if err != nil {
			return err
		}
		if err := replaceAdminPasswordHash(hash, password); err != nil {
			return err
		}
		return notifyServerRuntimeReload()

	case "settings-set":
		if len(args) != 3 || len(args[2]) > 128 {
			return errors.New("usage: settings-set <active_theme|brand_name|currency_symbol> <value>")
		}
		switch args[1] {
		case "active_theme", "brand_name", "currency_symbol":
		default:
			return errors.New("setting is not permitted")
		}
		if args[1] == "active_theme" && !isSupportedPortalTheme(args[2]) {
			return fmt.Errorf("unsupported portal theme: %q", args[2])
		}
		if err := setupDatabase(); err != nil {
			return err
		}
		if err := setSetting(args[1], args[2]); err != nil {
			return err
		}
		if args[1] == "active_theme" {
			return notifyServerRuntimeReload()
		}
		return nil

	default:
		return fmt.Errorf("unknown command: %s", args[0])
	}
}
