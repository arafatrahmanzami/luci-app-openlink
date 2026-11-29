package main

import (
	"fmt"
	"testing"
	"time"
)

func TestAdminLoginGuardBlocksAfterFiveFailures(t *testing.T) {
	now := time.Now()
	g := newAdminLoginGuard()
	g.now = func() time.Time { return now }

	for i := 0; i < adminLoginMaxFailures-1; i++ {
		g.RecordFailure("192.0.2.10")
		allowed, _ := g.Allowed("192.0.2.10")
		if !allowed {
			t.Fatal("client blocked too early")
		}
	}

	g.RecordFailure("192.0.2.10")

	allowed, remaining := g.Allowed("192.0.2.10")
	if allowed || remaining <= 0 {
		t.Fatal("client was not blocked after five failures")
	}
}

func TestAdminLoginGuardExpiresBlock(t *testing.T) {
	now := time.Now()
	g := newAdminLoginGuard()
	g.now = func() time.Time { return now }

	for i := 0; i < adminLoginMaxFailures; i++ {
		g.RecordFailure("192.0.2.10")
	}

	now = now.Add(adminLoginWindow)
	allowed, _ := g.Allowed("192.0.2.10")
	if !allowed {
		t.Fatal("client remained blocked after cooldown")
	}
}

func TestAdminLoginGuardSuccessClearsFailures(t *testing.T) {
	g := newAdminLoginGuard()

	for i := 0; i < adminLoginMaxFailures; i++ {
		g.RecordFailure("192.0.2.10")
	}

	g.RecordSuccess("192.0.2.10")
	allowed, _ := g.Allowed("192.0.2.10")
	if !allowed {
		t.Fatal("successful login did not clear failures")
	}
}

func TestAdminLoginGuardAllowsOnlyOneHash(t *testing.T) {
	g := newAdminLoginGuard()

	if !g.TryAcquireHash() {
		t.Fatal("first hash slot acquisition failed")
	}
	if g.TryAcquireHash() {
		t.Fatal("second concurrent hash was allowed")
	}

	g.ReleaseHash()

	if !g.TryAcquireHash() {
		t.Fatal("hash slot was not released")
	}
	g.ReleaseHash()
}

func TestClientAddressUsesPeerAddress(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"192.0.2.10:7891", "192.0.2.10"},
		{"[2001:db8::1]:7891", "2001:db8::1"},
		{"192.0.2.10", "192.0.2.10"},
		{"invalid", "unknown"},
	}

	for _, tt := range tests {
		if got := clientAddress(tt.input); got != tt.want {
			t.Errorf("clientAddress(%q) = %q, want %q",
				tt.input, got, tt.want)
		}
	}
}

func TestAdminLoginGuardCapacityPreservesExistingBlocks(t *testing.T) {
	now := time.Now()
	g := newAdminLoginGuard()
	g.now = func() time.Time { return now }

	for i := 0; i < adminLoginMaxFailures; i++ {
		g.RecordFailure("blocked-client")
	}

	for i := 0; i < adminLoginMaxTracked-1; i++ {
		g.RecordFailure(fmt.Sprintf("client-%d", i))
	}

	g.RecordFailure("overflow-client")

	g.mu.Lock()
	count := len(g.failures)
	g.mu.Unlock()

	if count != adminLoginMaxTracked {
		t.Fatalf("expected %d records, got %d", adminLoginMaxTracked, count)
	}

	if allowed, _ := g.Allowed("blocked-client"); allowed {
		t.Fatal("existing blocked client was evicted")
	}

	if allowed, _ := g.Allowed("overflow-client"); allowed {
		t.Fatal("new client was admitted while guard was full")
	}
}
