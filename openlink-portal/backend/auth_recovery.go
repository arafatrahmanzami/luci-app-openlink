package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var credentialKeyPath = "/etc/openlink/credential.key"

const credentialCipherPrefix = "aes-256-gcm$v=1$"

func loadOrCreateCredentialKey() ([]byte, error) {
	dir := filepath.Dir(credentialKeyPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, err
	}

	key, err := os.ReadFile(credentialKeyPath)
	if err == nil {
		if len(key) != 32 {
			return nil, errors.New("invalid credential key length")
		}
		if err := os.Chmod(credentialKeyPath, 0600); err != nil {
			return nil, err
		}
		return key, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}

	key = make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}

	f, err := os.CreateTemp(dir, ".credential-key-*.tmp")
	if err != nil {
		return nil, err
	}
	tmp := f.Name()
	defer os.Remove(tmp)

	if err := f.Chmod(0600); err != nil {
		f.Close()
		return nil, err
	}
	if _, err := f.Write(key); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}

	if err := os.Link(tmp, credentialKeyPath); err != nil {
		if errors.Is(err, os.ErrExist) {
			return loadOrCreateCredentialKey()
		}
		return nil, err
	}

	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return key, nil
}

func loadCredentialKey() ([]byte, error) {
	key, err := os.ReadFile(credentialKeyPath)
	if err != nil {
		return nil, fmt.Errorf("read credential key: %w", err)
	}
	if len(key) != 32 {
		return nil, errors.New("invalid credential key length")
	}
	return key, nil
}

func encryptAdminPassword(password string) (string, error) {
	if password == "" || len(password) > adminPasswordMaxBytes {
		return "", errors.New("invalid administrator password length")
	}

	key, err := loadOrCreateCredentialKey()
	if err != nil {
		return "", fmt.Errorf("load credential key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	sealed := aead.Seal(nil, nonce, []byte(password), []byte("openlink-admin-password:v1"))
	payload := append(nonce, sealed...)
	return credentialCipherPrefix + base64.RawStdEncoding.EncodeToString(payload), nil
}

func decryptAdminPassword(encoded string) (string, error) {
	if !strings.HasPrefix(encoded, credentialCipherPrefix) {
		return "", errors.New("unsupported encrypted credential format")
	}

	payload, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(encoded, credentialCipherPrefix))
	if err != nil {
		return "", errors.New("invalid encrypted credential encoding")
	}

	key, err := loadCredentialKey()
	if err != nil {
		return "", fmt.Errorf("load credential key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(payload) < aead.NonceSize()+aead.Overhead() {
		return "", errors.New("encrypted credential is truncated")
	}

	nonce := payload[:aead.NonceSize()]
	sealed := payload[aead.NonceSize():]
	plain, err := aead.Open(nil, nonce, sealed, []byte("openlink-admin-password:v1"))
	if err != nil {
		return "", errors.New("encrypted credential authentication failed")
	}
	return string(plain), nil
}
