package main

import (
	"errors"
	"testing"
)

func fasResolveTestClient() ndsClientInfo {
	return ndsClientInfo{
		Token: "valid-token-123",
		IP:    "192.0.2.10",
		MAC:   "02:00:00:00:00:10",
		State: ndsStatePreauthenticated,
	}
}

func fasResolveTestSession(t *testing.T) (*fasPortalSessionStore, string, ndsClientInfo) {
	t.Helper()

	store := newFASPortalSessionStore()
	client := fasResolveTestClient()
	id, err := store.Create(
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		client,
		"https://example.test/return",
	)
	if err != nil {
		t.Fatalf("create FAS session: %v", err)
	}
	return store, id, client
}

func TestResolveOpenLinkFASSessionRevalidatesClient(t *testing.T) {
	store, id, expected := fasResolveTestSession(t)
	called := false

	session, client, err := resolveOpenLinkFASSessionWith(
		id,
		"192.0.2.10:12345",
		store,
		func(rhid string) (ndsClientInfo, error) {
			called = true
			if len(rhid) != 64 {
				t.Fatalf("resolver received malformed RHID")
			}
			return expected, nil
		},
	)
	if err != nil {
		t.Fatalf("resolve FAS session: %v", err)
	}
	if !called {
		t.Fatal("OpenNDS RHID resolver was not called")
	}
	if session.RHID == "" || client.Token != expected.Token {
		t.Fatal("resolved FAS session did not preserve authoritative identity")
	}
}

func TestResolveOpenLinkFASSessionRejectsDifferentSourceIP(t *testing.T) {
	store, id, expected := fasResolveTestSession(t)

	_, _, err := resolveOpenLinkFASSessionWith(
		id,
		"192.0.2.11:12345",
		store,
		func(string) (ndsClientInfo, error) {
			return expected, nil
		},
	)
	if err == nil {
		t.Fatal("FAS session was accepted from a different source IP")
	}
}

func TestResolveOpenLinkFASSessionRejectsChangedClientToken(t *testing.T) {
	store, id, changed := fasResolveTestSession(t)
	changed.Token = "different-token-456"

	_, _, err := resolveOpenLinkFASSessionWith(
		id,
		"192.0.2.10:12345",
		store,
		func(string) (ndsClientInfo, error) {
			return changed, nil
		},
	)
	if err == nil {
		t.Fatal("FAS session accepted a changed OpenNDS client token")
	}
}

func TestResolveOpenLinkFASSessionRejectsChangedClientState(t *testing.T) {
	store, id, changed := fasResolveTestSession(t)
	changed.State = ndsStateAuthenticated

	_, _, err := resolveOpenLinkFASSessionWith(
		id,
		"192.0.2.10:12345",
		store,
		func(string) (ndsClientInfo, error) {
			return changed, nil
		},
	)
	if err == nil {
		t.Fatal("FAS session accepted a client outside preauthenticated state")
	}
}

func TestResolveOpenLinkFASSessionPropagatesResolverFailure(t *testing.T) {
	store, id, _ := fasResolveTestSession(t)

	_, _, err := resolveOpenLinkFASSessionWith(
		id,
		"192.0.2.10:12345",
		store,
		func(string) (ndsClientInfo, error) {
			return ndsClientInfo{}, errors.New("simulated ndsctl failure")
		},
	)
	if err == nil {
		t.Fatal("FAS session accepted when OpenNDS resolution failed")
	}
}
