package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRunNDSCommandWithTimeoutReturnsOutput(t *testing.T) {
	output, err := runNDSCommandWithTimeout(
		time.Second,
		"/bin/sh", "-c", "printf Yes",
	)
	if err != nil {
		t.Fatalf("command failed: %v", err)
	}
	if string(output) != "Yes" {
		t.Fatalf("output = %q, want Yes", output)
	}
}

func TestRunNDSCommandWithTimeoutStopsHungCommand(t *testing.T) {
	output, err := runNDSCommandWithTimeout(
		30*time.Millisecond,
		"/bin/sh", "-c", "sleep 2",
	)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context deadline exceeded (output %q)", err, output)
	}
}

func TestRunNDSCommandWithTimeoutRejectsInvalidInput(t *testing.T) {
	if _, err := runNDSCommandWithTimeout(0, "/bin/true"); err == nil {
		t.Fatal("zero timeout was accepted")
	}
	if _, err := runNDSCommandWithTimeout(time.Second, ""); err == nil {
		t.Fatal("empty command was accepted")
	}
}
