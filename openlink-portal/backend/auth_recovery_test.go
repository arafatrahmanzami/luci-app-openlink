package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdminPasswordEncryption(t *testing.T) {
	oldPath := credentialKeyPath
	credentialKeyPath = filepath.Join(t.TempDir(), "openlink", "credential.key")
	t.Cleanup(func() { credentialKeyPath = oldPath })

	password := "test-password-123"

	encrypted, err := encryptAdminPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encrypted, credentialCipherPrefix) {
		t.Fatal("unexpected ciphertext format")
	}

	recovered, err := decryptAdminPassword(encrypted)
	if err != nil {
		t.Fatal(err)
	}
	if recovered != password {
		t.Fatal("decrypted password does not match")
	}

	encryptedAgain, err := encryptAdminPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if encryptedAgain == encrypted {
		t.Fatal("encryption reused the same nonce")
	}

	recovered, err = decryptAdminPassword(encrypted)
	if err != nil || recovered != password {
		t.Fatal("key did not persist across encryptions")
	}

	keyInfo, err := os.Stat(credentialKeyPath)
	if err != nil {
		t.Fatal(err)
	}
	if keyInfo.Mode().Perm() != 0600 {
		t.Fatalf("key permissions are %o, want 600", keyInfo.Mode().Perm())
	}

	dirInfo, err := os.Stat(filepath.Dir(credentialKeyPath))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0700 {
		t.Fatalf("key directory permissions are %o, want 700", dirInfo.Mode().Perm())
	}

	tampered := encrypted
	tamperIndex := len(credentialCipherPrefix)
	replacement := byte('A')
	if tampered[tamperIndex] == replacement {
		replacement = 'B'
	}
	tampered = tampered[:tamperIndex] + string(replacement) + tampered[tamperIndex+1:]
	if _, err := decryptAdminPassword(tampered); err == nil {
		t.Fatal("tampered ciphertext was accepted")
	}
}

func TestAdminPasswordEncryptionRejectsInvalidInput(t *testing.T) {
	if _, err := encryptAdminPassword(""); err == nil {
		t.Fatal("empty password was accepted")
	}
	if _, err := encryptAdminPassword(strings.Repeat("x", 1025)); err == nil {
		t.Fatal("oversized password was accepted")
	}
	if _, err := decryptAdminPassword("invalid"); err == nil {
		t.Fatal("invalid ciphertext was accepted")
	}
}

func TestDecryptDoesNotRecreateMissingKey(t *testing.T) {
	oldPath := credentialKeyPath
	credentialKeyPath = filepath.Join(t.TempDir(), "credential.key")
	t.Cleanup(func() { credentialKeyPath = oldPath })

	encrypted, err := encryptAdminPassword("OpenLink-Recovery-Test")
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(credentialKeyPath); err != nil {
		t.Fatal(err)
	}

	if _, err := decryptAdminPassword(encrypted); err == nil {
		t.Fatal("decryption succeeded without the original key")
	}

	if _, err := os.Stat(credentialKeyPath); !os.IsNotExist(err) {
		t.Fatal("decryption unexpectedly recreated the missing key")
	}
}
