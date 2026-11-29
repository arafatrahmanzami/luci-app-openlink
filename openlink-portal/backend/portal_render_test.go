package main

import (
	"errors"
	"strings"
	"testing"
)

func TestFreeTrialEnabledFromReaderFailsClosed(t *testing.T) {
	tests := []struct {
		name   string
		value  int64
		err    error
		want   bool
		reader bool
	}{
		{name: "enabled", value: 1, want: true, reader: true},
		{name: "disabled", value: 0, want: false, reader: true},
		{name: "invalid value", value: 2, want: false, reader: true},
		{name: "read failure", err: errors.New("simulated UCI failure"), want: false, reader: true},
		{name: "missing reader", want: false, reader: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reader func(string, int) (int64, error)
			if tt.reader {
				reader = func(option string, bitSize int) (int64, error) {
					if option != "free_trial_enabled" || bitSize != 32 {
						t.Fatalf("unexpected setting read: option=%q bits=%d", option, bitSize)
					}
					return tt.value, tt.err
				}
			}

			if got := freeTrialEnabledFromReader(reader); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRenderPortalThemeFreeTrialVisibility(t *testing.T) {
	template := []byte(`<html><body>{{BRAND}}<div id="freeTrialSection" style="{{FREE_TRIAL_DISPLAY}}margin-top:16px;"></div></body></html>`)

	tests := []struct {
		name       string
		enabled    bool
		visibility string
	}{
		{name: "enabled", enabled: true, visibility: `id="freeTrialSection" style="margin-top:16px;`},
		{name: "disabled", enabled: false, visibility: `id="freeTrialSection" style="display:none;margin-top:16px;`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := renderPortalTheme(template, `Test <Portal>`, tt.enabled)
			if !strings.Contains(got, tt.visibility) {
				t.Fatalf("rendered page missing expected visibility %q: %s", tt.visibility, got)
			}
			if !strings.Contains(got, "Test &lt;Portal&gt;") {
				t.Fatal("brand was not HTML-escaped")
			}
			if strings.Contains(got, "{{FREE_TRIAL_DISPLAY}}") {
				t.Fatal("free-trial visibility marker remains in rendered page")
			}
		})
	}
}
