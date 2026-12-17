package main

import (
	"strings"
	"testing"
)

func TestParseOpenNDSLiveClientCount(t *testing.T) {
	tests := []struct {
		name string
		data string
		want int
	}{
		{
			name: "counts authenticated clients and ignores preauthenticated and trusted",
			data: `{
				"client_list_length":"3",
				"clients":{
					"02:00:00:00:00:01":{"mac":"02:00:00:00:00:01","state":"Authenticated"},
					"02:00:00:00:00:02":{"mac":"02:00:00:00:00:02","state":"Preauthenticated"},
					"02:00:00:00:00:03":{"mac":"02:00:00:00:00:03","state":"Authenticated"}
				},
				"trusted_list_length":"1",
				"trusted":["02:00:00:00:00:04"]
			}`,
			want: 2,
		},
		{
			name: "empty client list",
			data: `{"client_list_length":"0","clients":{},"trusted_list_length":"0","trusted":[]}`,
			want: 0,
		},
		{
			name: "no trusted field",
			data: `{"client_list_length":"1","clients":{"02:00:00:00:00:01":{"mac":"02:00:00:00:00:01","state":"Authenticated"}}}`,
			want: 1,
		},
		{
			name: "ignores unknown states",
			data: `{"clients":{"02:00:00:00:00:01":{"mac":"02:00:00:00:00:01","state":"Unknown"}}}`,
			want: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseOpenNDSLiveClientCount([]byte(tt.data))
			if err != nil {
				t.Fatalf("parseOpenNDSLiveClientCount() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("parseOpenNDSLiveClientCount() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestParseOpenNDSLiveClientCountRejectsInvalidResponses(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{name: "empty response", data: ""},
		{name: "invalid JSON", data: "not-json"},
		{name: "missing clients map", data: `{"client_list_length":"0"}`},
		{
			name: "invalid authenticated MAC",
			data: `{"clients":{"not-a-mac":{"mac":"not-a-mac","state":"Authenticated"}}}`,
		},
		{
			name: "mismatched MAC key",
			data: `{"clients":{"02:00:00:00:00:01":{"mac":"02:00:00:00:00:02","state":"Authenticated"}}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseOpenNDSLiveClientCount([]byte(tt.data)); err == nil {
				t.Fatal("expected invalid OpenNDS client-list response to fail")
			}
		})
	}
}

func TestParseOpenNDSLiveClientCountRejectsOversizedResponse(t *testing.T) {
	data := strings.Repeat(" ", (1<<20)+1)
	if _, err := parseOpenNDSLiveClientCount([]byte(data)); err == nil {
		t.Fatal("expected oversized OpenNDS client-list response to fail")
	}
}
