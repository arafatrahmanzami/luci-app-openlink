package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

const ndsctlCommandTimeout = 3 * time.Second

// runNDSCommandWithTimeout bounds each ndsctl subprocess. Captive-portal
// handlers must not wait indefinitely if OpenNDS is stuck or its control
// socket stops responding. The output remains small (ndsctl auth/deauth).
func runNDSCommandWithTimeout(timeout time.Duration, name string, args ...string) ([]byte, error) {
	if timeout <= 0 {
		return nil, errors.New("ndsctl command timeout must be positive")
	}
	if name == "" {
		return nil, errors.New("ndsctl command name is empty")
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return output, fmt.Errorf("command %s timed out: %w", name, ctxErr)
	}
	if err != nil {
		return output, fmt.Errorf("command %s failed: %w", name, err)
	}
	return output, nil
}

func runNDSCommand(name string, args ...string) ([]byte, error) {
	return runNDSCommandWithTimeout(ndsctlCommandTimeout, name, args...)
}
