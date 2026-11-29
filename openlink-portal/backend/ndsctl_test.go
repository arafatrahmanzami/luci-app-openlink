package main

import "testing"

func TestNdsctlAuthSucceeded(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   bool
	}{
		{name: "affirmative response", output: "Yes\n", want: true},
		{name: "OpenNDS ndsctl formatted success", output: "Client [192.0.2.25],43200,2048,5120,0,0,ol1:2:abcdef authenticated.\n", want: true},
		{name: "OpenNDS ndsctl formatted failure", output: "Failed to authenticate client [192.0.2.25],43200,2048,5120,0,0,ol1:2:abcdef.", want: false},
		{name: "missing success punctuation", output: "Client [192.0.2.25] authenticated", want: false},
		{name: "multiline mixed response", output: "Client [192.0.2.25] authenticated.\nFailed to authenticate client.", want: false},
		{name: "empty client response", output: "Client  authenticated.", want: false},
		{name: "negative response", output: "No\n", want: false},
		{name: "empty response", output: "", want: false},
		{name: "unrelated output", output: "authenticated", want: false},
		{name: "error output", output: "Error: client not found", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ndsctlAuthSucceeded([]byte(tt.output)); got != tt.want {
				t.Fatalf("ndsctlAuthSucceeded(%q) = %v, want %v", tt.output, got, tt.want)
			}
		})
	}
}
