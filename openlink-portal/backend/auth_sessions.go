package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"sync"
	"time"
)

const adminSessionTTL = 10 * time.Minute

type adminSessionStore struct {
	mu       sync.Mutex
	sessions map[[32]byte]time.Time
	now      func() time.Time
	ttl      time.Duration
}

func newAdminSessionStore(ttl time.Duration) *adminSessionStore {
	return &adminSessionStore{
		sessions: make(map[[32]byte]time.Time),
		now:      time.Now,
		ttl:      ttl,
	}
}

var adminSessions = newAdminSessionStore(adminSessionTTL)

func sessionTokenKey(token string) ([32]byte, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != 32 {
		return [32]byte{}, false
	}
	return sha256.Sum256(raw), true
}

func (s *adminSessionStore) purgeExpiredLocked(now time.Time) {
	for key, expiry := range s.sessions {
		if !now.Before(expiry) {
			delete(s.sessions, key)
		}
	}
}

func (s *adminSessionStore) Create() (string, time.Time, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}

	token := base64.RawURLEncoding.EncodeToString(raw)
	key := sha256.Sum256(raw)
	now := s.now()
	expiry := now.Add(s.ttl)

	s.mu.Lock()
	s.purgeExpiredLocked(now)
	s.sessions[key] = expiry
	s.mu.Unlock()

	return token, expiry, nil
}

func (s *adminSessionStore) Validate(token string) bool {
	key, ok := sessionTokenKey(token)
	if !ok {
		return false
	}

	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()

	expiry, exists := s.sessions[key]
	if !exists || !now.Before(expiry) {
		delete(s.sessions, key)
		return false
	}
	return true
}

func (s *adminSessionStore) Revoke(token string) {
	key, ok := sessionTokenKey(token)
	if !ok {
		return
	}

	s.mu.Lock()
	delete(s.sessions, key)
	s.mu.Unlock()
}

func (s *adminSessionStore) RevokeAll() {
	s.mu.Lock()
	clear(s.sessions)
	s.mu.Unlock()
}

func (s *adminSessionStore) RevokeAllExcept(token string) {
	keep, valid := sessionTokenKey(token)

	s.mu.Lock()
	defer s.mu.Unlock()

	if !valid {
		clear(s.sessions)
		return
	}

	for key := range s.sessions {
		if key != keep {
			delete(s.sessions, key)
		}
	}
}
