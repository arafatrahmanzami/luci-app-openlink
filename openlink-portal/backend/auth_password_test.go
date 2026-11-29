package main

import (
	"strings"
	"testing"
)

func TestPasswordHashRoundTrip(t *testing.T) {
	password := "OpenLink-Test-Password-2026"

	hash, err := hashAdminPassword(password)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(hash, "$2a$10$") {
		t.Fatal("unexpected hash format")
	}

	if !verifyAdminPassword(hash, password) {
		t.Fatal("correct password rejected")
	}

	if verifyAdminPassword(hash, "incorrect-password") {
		t.Fatal("incorrect password accepted")
	}

	limitPassword := strings.Repeat("x", adminPasswordMaxBytes)
	limitHash, err := hashAdminPassword(limitPassword)
	if err != nil || !verifyAdminPassword(limitHash, limitPassword) {
		t.Fatal("72-byte password boundary failed")
	}
}

func TestPasswordHashUsesRandomSalt(t *testing.T) {
	first, err := hashAdminPassword("same-password")
	if err != nil {
		t.Fatal(err)
	}

	second, err := hashAdminPassword("same-password")
	if err != nil {
		t.Fatal(err)
	}

	if first == second {
		t.Fatal("identical hashes produced for identical passwords")
	}
}

func TestPasswordHashRejectsInvalidInput(t *testing.T) {
	if _, err := hashAdminPassword(""); err == nil {
		t.Fatal("empty password accepted")
	}

	if _, err := hashAdminPassword(strings.Repeat("x", 73)); err == nil {
		t.Fatal("oversized password accepted")
	}

	for _, malformed := range []string{
		"",
		"not-a-password-hash",
		"argon2id$v=19$m=1,t=1,p=1$bad$bad",
	} {
		if verifyAdminPassword(malformed, "test-password") {
			t.Fatal("malformed hash accepted")
		}
	}
}
