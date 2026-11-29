package main

import (
	"net"
	"strings"
	"sync"
	"time"
)

const (
	adminLoginWindow      = 15 * time.Minute
	adminLoginMaxFailures = 5
	adminLoginMaxTracked  = 1024
)

type loginFailure struct {
	windowStart time.Time
	count       int
	blockedTill time.Time
}

type adminLoginGuard struct {
	mu       sync.Mutex
	failures map[string]loginFailure
	hashSlot chan struct{}
	now      func() time.Time
}

func newAdminLoginGuard() *adminLoginGuard {
	return &adminLoginGuard{
		failures: make(map[string]loginFailure),
		hashSlot: make(chan struct{}, 1),
		now:      time.Now,
	}
}

var adminLogins = newAdminLoginGuard()

// clientAddress uses the TCP peer address only. It deliberately ignores
// forwarding headers supplied by clients.
func clientAddress(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil {
		if ip := net.ParseIP(host); ip != nil {
			return ip.String()
		}
	}

	if ip := net.ParseIP(strings.TrimSpace(remoteAddr)); ip != nil {
		return ip.String()
	}
	return "unknown"
}

func (g *adminLoginGuard) Allowed(address string) (bool, time.Duration) {
	now := g.now()

	g.mu.Lock()
	defer g.mu.Unlock()

	g.purgeExpiredLocked(now)
	entry, exists := g.failures[address]
	if !exists {
		if len(g.failures) >= adminLoginMaxTracked {
			return false, adminLoginWindow
		}
		return true, 0
	}

	if !entry.blockedTill.IsZero() && now.Before(entry.blockedTill) {
		return false, entry.blockedTill.Sub(now)
	}

	if now.Sub(entry.windowStart) >= adminLoginWindow ||
		(!entry.blockedTill.IsZero() && !now.Before(entry.blockedTill)) {
		delete(g.failures, address)
		return true, 0
	}

	return true, 0
}

func (g *adminLoginGuard) RecordFailure(address string) {
	now := g.now()

	g.mu.Lock()
	defer g.mu.Unlock()

	g.purgeExpiredLocked(now)

	entry, exists := g.failures[address]
	if !exists {
		if len(g.failures) >= adminLoginMaxTracked {
			return
		}
		entry = loginFailure{windowStart: now}
	} else if now.Sub(entry.windowStart) >= adminLoginWindow {
		entry = loginFailure{windowStart: now}
	}

	entry.count++
	if entry.count >= adminLoginMaxFailures {
		entry.blockedTill = now.Add(adminLoginWindow)
	}
	g.failures[address] = entry
}

func (g *adminLoginGuard) RecordSuccess(address string) {
	g.mu.Lock()
	delete(g.failures, address)
	g.mu.Unlock()
}

func (g *adminLoginGuard) TryAcquireHash() bool {
	select {
	case g.hashSlot <- struct{}{}:
		return true
	default:
		return false
	}
}

func (g *adminLoginGuard) ReleaseHash() {
	<-g.hashSlot
}
func (g *adminLoginGuard) purgeExpiredLocked(now time.Time) {
	for address, entry := range g.failures {
		expires := entry.windowStart.Add(adminLoginWindow)
		if entry.blockedTill.After(expires) {
			expires = entry.blockedTill
		}
		if !now.Before(expires) {
			delete(g.failures, address)
		}
	}
}
