package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestFindNDSUCISection(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "named section",
			data: "opennds.setup=opennds\nopennds.setup.enabled='1'\n",
			want: "setup",
		},
		{
			name: "anonymous section",
			data: "opennds.@opennds[0]=opennds\n",
			want: "@opennds[0]",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := findNDSUCISection([]byte(tt.data))
			if err != nil {
				t.Fatalf("findNDSUCISection: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got section %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFindNDSUCISectionRejectsMissingSection(t *testing.T) {
	if _, err := findNDSUCISection([]byte("opennds.setup.enabled='1'\n")); err == nil {
		t.Fatal("expected missing section error")
	}
}

func TestSelectNDSAuthLimitsPreservesDefaults(t *testing.T) {
	defaults := ndsAuthLimits{
		UploadRate:    11,
		DownloadRate:  22,
		UploadQuota:   333,
		DownloadQuota: 444,
	}

	got := selectNDSAuthLimits(0, 0, defaults)
	if got != defaults {
		t.Fatalf("OpenNDS defaults changed: got %#v, want %#v", got, defaults)
	}

	got = selectNDSAuthLimits(100, 0, defaults)
	want := ndsAuthLimits{
		UploadRate:    100,
		DownloadRate:  0,
		UploadQuota:   333,
		DownloadQuota: 444,
	}
	if got != want {
		t.Fatalf("OpenLink override mismatch: got %#v, want %#v", got, want)
	}
}

func TestBuildNDSAuthArgsIncludesVoucherIdentityAndAllLimits(t *testing.T) {
	hash := strings.Repeat("a", 64)
	voucher := Voucher{ID: 27, Duration: 90}
	limits := ndsAuthLimits{
		UploadRate:    128,
		DownloadRate:  256,
		UploadQuota:   1024,
		DownloadQuota: 2048,
	}

	got, err := buildNDSAuthArgs("0123456789abcdef", voucher, limits, hash)
	if err != nil {
		t.Fatalf("buildNDSAuthArgs: %v", err)
	}

	want := []string{
		"auth",
		"0123456789abcdef",
		"90",
		"128",
		"256",
		"1024",
		"2048",
		"ol1:27:" + hash,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("arguments mismatch:\ngot:  %#v\nwant: %#v", got, want)
	}
}

func TestBuildNDSAuthArgsRejectsInvalidValues(t *testing.T) {
	hash := strings.Repeat("b", 64)
	validVoucher := Voucher{ID: 1, Duration: 60}
	validLimits := ndsAuthLimits{}

	tests := []struct {
		name    string
		target  string
		voucher Voucher
		limits  ndsAuthLimits
		hash    string
	}{
		{"comma in target", "token,extra", validVoucher, validLimits, hash},
		{"zero voucher ID", "valid-token", Voucher{Duration: 60}, validLimits, hash},
		{"zero duration", "valid-token", Voucher{ID: 1}, validLimits, hash},
		{"invalid hash length", "valid-token", validVoucher, validLimits, "abcd"},
		{"negative upload rate", "valid-token", validVoucher, ndsAuthLimits{UploadRate: -1}, hash},
		{"rate exceeds C int", "valid-token", validVoucher, ndsAuthLimits{DownloadRate: 2147483648}, hash},
		{"negative quota", "valid-token", validVoucher, ndsAuthLimits{UploadQuota: -1}, hash},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := buildNDSAuthArgs(tt.target, tt.voucher, tt.limits, tt.hash); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestSelectVoucherNDSAuthLimitsAppliesIndependentVoucherOverrides(t *testing.T) {
	inherited := ndsAuthLimits{
		UploadRate:    111,
		DownloadRate:  222,
		UploadQuota:   333,
		DownloadQuota: 444,
	}
	tests := []struct {
		name         string
		voucher      Voucher
		wantUpload   int64
		wantDownload int64
	}{
		{"inherit both", Voucher{}, 111, 222},
		{"override upload only", Voucher{UploadLimit: 50}, 50, 222},
		{"override download only", Voucher{DownloadLimit: 80}, 111, 80},
		{"override both", Voucher{UploadLimit: 50, DownloadLimit: 80}, 50, 80},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := selectVoucherNDSAuthLimits(tt.voucher, inherited)
			if got.UploadRate != tt.wantUpload || got.DownloadRate != tt.wantDownload {
				t.Fatalf("got upload/download %d/%d, want %d/%d",
					got.UploadRate, got.DownloadRate, tt.wantUpload, tt.wantDownload)
			}
			if got.UploadQuota != inherited.UploadQuota || got.DownloadQuota != inherited.DownloadQuota {
				t.Fatalf("voucher rate override changed inherited quotas: %#v", got)
			}
		})
	}
}

func TestBuildNDSAuthArgsRejectsInvalidVoucherSpeedLimits(t *testing.T) {
	hash := strings.Repeat("c", 64)
	for _, voucher := range []Voucher{
		{ID: 1, Duration: 60, UploadLimit: -1},
		{ID: 1, Duration: 60, DownloadLimit: -1},
	} {
		if _, err := buildNDSAuthArgs("valid-token", voucher, ndsAuthLimits{}, hash); err == nil {
			t.Fatalf("expected invalid voucher speed limit to be rejected: %#v", voucher)
		}
	}
}
