package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenPrivateLogHardensExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "voucher.log")
	if err := os.WriteFile(path, []byte("previous log entry\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}

	file, err := openPrivateLog(path)
	if err != nil {
		t.Fatalf("openPrivateLog() error = %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Fatalf("log mode = %04o, want 0600", got)
	}
}
