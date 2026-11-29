package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsWriterUsesPrivatePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")

	data := map[string]string{
		"admin_password_hash": "test-hash",
	}

	if err := writeJSONAtomic(path, data, 0600); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if got := info.Mode().Perm(); got != 0600 {
		t.Fatalf("expected permissions 0600, got %04o", got)
	}
}
