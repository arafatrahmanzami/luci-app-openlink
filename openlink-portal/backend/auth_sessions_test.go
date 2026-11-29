package main

import (
	"testing"
	"time"
)

func TestAdminSessionCreateValidateAndRevoke(t *testing.T) {
	now := time.Now()
	store := newAdminSessionStore(10 * time.Minute)
	store.now = func() time.Time { return now }

	first, expiry, err := store.Create()
	if err != nil {
		t.Fatal(err)
	}
	if first == "" || expiry != now.Add(10*time.Minute) {
		t.Fatal("invalid session token or expiry")
	}
	if !store.Validate(first) {
		t.Fatal("new session was rejected")
	}

	second, _, err := store.Create()
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("session tokens were not unique")
	}

	store.Revoke(first)
	if store.Validate(first) {
		t.Fatal("revoked session was accepted")
	}
	if !store.Validate(second) {
		t.Fatal("revoking one session affected another")
	}
}

func TestAdminSessionExpiry(t *testing.T) {
	now := time.Now()
	store := newAdminSessionStore(10 * time.Minute)
	store.now = func() time.Time { return now }

	token, _, err := store.Create()
	if err != nil {
		t.Fatal(err)
	}

	now = now.Add(10 * time.Minute)
	if store.Validate(token) {
		t.Fatal("expired session was accepted")
	}
}

func TestAdminSessionRejectsMalformedTokens(t *testing.T) {
	store := newAdminSessionStore(10 * time.Minute)

	for _, token := range []string{"", "admin-is-logged-in", "not-a-valid-token"} {
		if store.Validate(token) {
			t.Fatalf("malformed token accepted: %q", token)
		}
	}
}

func TestAdminSessionPurgesExpiredEntries(t *testing.T) {
	now := time.Now()
	store := newAdminSessionStore(time.Minute)
	store.now = func() time.Time { return now }

	if _, _, err := store.Create(); err != nil {
		t.Fatal(err)
	}

	now = now.Add(2 * time.Minute)
	if _, _, err := store.Create(); err != nil {
		t.Fatal(err)
	}

	store.mu.Lock()
	count := len(store.sessions)
	store.mu.Unlock()

	if count != 1 {
		t.Fatalf("expected one active session after cleanup, got %d", count)
	}
}

func TestAdminSessionRevokeAll(t *testing.T) {
	store := newAdminSessionStore(10 * time.Minute)

	first, _, err := store.Create()
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := store.Create()
	if err != nil {
		t.Fatal(err)
	}

	store.RevokeAll()

	if store.Validate(first) || store.Validate(second) {
		t.Fatal("session remained valid after RevokeAll")
	}

	store.mu.Lock()
	count := len(store.sessions)
	store.mu.Unlock()

	if count != 0 {
		t.Fatalf("expected zero sessions, got %d", count)
	}
}

func TestAdminSessionRevokeAllExcept(t *testing.T) {
	store := newAdminSessionStore(10 * time.Minute)

	current, _, err := store.Create()
	if err != nil {
		t.Fatal(err)
	}

	other, _, err := store.Create()
	if err != nil {
		t.Fatal(err)
	}

	store.RevokeAllExcept(current)

	if !store.Validate(current) {
		t.Fatal("current session was revoked")
	}
	if store.Validate(other) {
		t.Fatal("other session remained valid")
	}

	store.RevokeAllExcept("invalid-token")
	if store.Validate(current) {
		t.Fatal("invalid keep-token did not revoke all sessions")
	}
}
