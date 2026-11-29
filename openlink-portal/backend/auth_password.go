package main

import (
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

const (
	adminBcryptCost       = 10
	adminPasswordMaxBytes = 72
)

func hashAdminPassword(password string) (string, error) {
	if password == "" || len(password) > adminPasswordMaxBytes {
		return "", fmt.Errorf("administrator password must be between 1 and 72 bytes")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), adminBcryptCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

func validAdminPasswordHash(encoded string) bool {
	cost, err := bcrypt.Cost([]byte(encoded))
	return err == nil && cost == adminBcryptCost
}

func verifyAdminPassword(encoded, password string) bool {
	if password == "" || len(password) > adminPasswordMaxBytes {
		return false
	}
	if !validAdminPasswordHash(encoded) {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(encoded), []byte(password)) == nil
}
