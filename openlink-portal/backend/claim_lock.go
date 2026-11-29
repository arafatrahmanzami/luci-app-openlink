package main

import "sync"

// deviceClaimLockEntry serializes operations for one hashed browser identity.
type deviceClaimLockEntry struct {
	mu   sync.Mutex
	refs int
}

// deviceClaimLockSet keeps independent browser identities from blocking one
// another. Entries are removed when no caller is holding or waiting for them.
type deviceClaimLockSet struct {
	mu      sync.Mutex
	entries map[string]*deviceClaimLockEntry
}

func (s *deviceClaimLockSet) lock(deviceHash string) func() {
	s.mu.Lock()
	if s.entries == nil {
		s.entries = make(map[string]*deviceClaimLockEntry)
	}

	entry := s.entries[deviceHash]
	if entry == nil {
		entry = &deviceClaimLockEntry{}
		s.entries[deviceHash] = entry
	}
	entry.refs++
	s.mu.Unlock()

	entry.mu.Lock()

	return func() {
		entry.mu.Unlock()

		s.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(s.entries, deviceHash)
		}
		s.mu.Unlock()
	}
}

// Shared by Free Trial and Provider Pass so requests for the same browser
// identity cannot race across the two claim endpoints.
var claimDeviceLocks deviceClaimLockSet
