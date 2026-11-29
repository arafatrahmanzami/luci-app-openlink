package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestBuildNDSTrialAuthArgs(t *testing.T) {
	hash := strings.Repeat("a", 64)
	limits := ndsAuthLimits{UploadRate: 128, DownloadRate: 512}

	args, err := buildNDSTrialAuthArgs("0123456789", 5, limits, hash)
	if err != nil {
		t.Fatalf("build trial args: %v", err)
	}

	want := []string{
		"auth", "0123456789", "5", "128", "512",
		"0", "0", "olt1:" + hash,
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %#v, want %#v", args, want)
	}
}

func TestBuildNDSTrialAuthArgsZeroRatesStayUnlimited(t *testing.T) {
	args, err := buildNDSTrialAuthArgs(
		"0123456789", 1, ndsAuthLimits{}, strings.Repeat("b", 64),
	)
	if err != nil {
		t.Fatal(err)
	}
	if args[3] != "0" || args[4] != "0" {
		t.Fatalf("zero rates not preserved: %#v", args)
	}
}

func TestBuildNDSTrialAuthArgsRejectsInvalidInputs(t *testing.T) {
	hash := strings.Repeat("c", 64)
	tests := []struct {
		name   string
		target string
		mins   int64
		limits ndsAuthLimits
		hash   string
	}{
		{"empty target", "", 5, ndsAuthLimits{}, hash},
		{"comma target", "abc,def", 5, ndsAuthLimits{}, hash},
		{"zero duration", "0123456789", 0, ndsAuthLimits{}, hash},
		{"negative duration", "0123456789", -1, ndsAuthLimits{}, hash},
		{"excessive duration", "0123456789", maxNDSTrialDurationMinutes + 1, ndsAuthLimits{}, hash},
		{"negative upload rate", "0123456789", 5, ndsAuthLimits{UploadRate: -1}, hash},
		{"excessive download rate", "0123456789", 5, ndsAuthLimits{DownloadRate: 2147483648}, hash},
		{"invalid hash", "0123456789", 5, ndsAuthLimits{}, strings.Repeat("z", 64)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := buildNDSTrialAuthArgs(tc.target, tc.mins, tc.limits, tc.hash); err == nil {
				t.Fatal("expected invalid arguments to be rejected")
			}
		})
	}
}

func TestTrialCustomDataDoesNotUseVoucherPrefix(t *testing.T) {
	hash := strings.Repeat("d", 64)
	args, err := buildNDSTrialAuthArgs("0123456789", 5, ndsAuthLimits{}, hash)
	if err != nil {
		t.Fatal(err)
	}
	if args[7] != "olt1:"+hash {
		t.Fatalf("unexpected trial custom data: %q", args[7])
	}
}
