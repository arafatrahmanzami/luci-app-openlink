package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
)

// parseOpenNDSLiveClientCount counts currently authenticated OpenNDS clients
// from the documented ndsctl JSON snapshot. Preauthenticated clients and the
// separate trusted-device list are deliberately not counted as online users.
func parseOpenNDSLiveClientCount(data []byte) (int, error) {
	const maxNDSClientJSON = 1 << 20
	if len(data) == 0 || len(data) > maxNDSClientJSON {
		return 0, errors.New("invalid OpenNDS client-list response size")
	}

	var response struct {
		Clients map[string]struct {
			MAC   string `json:"mac"`
			State string `json:"state"`
		} `json:"clients"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return 0, fmt.Errorf("decode OpenNDS client list: %w", err)
	}
	if response.Clients == nil {
		return 0, errors.New("OpenNDS client-list response has no clients map")
	}

	seen := make(map[string]struct{}, len(response.Clients))
	for key, client := range response.Clients {
		if client.State != ndsStateAuthenticated {
			continue
		}

		keyMAC, err := net.ParseMAC(strings.TrimSpace(key))
		if err != nil || len(keyMAC) != 6 {
			return 0, errors.New("OpenNDS returned an authenticated client with an invalid MAC key")
		}
		recordMAC, err := net.ParseMAC(strings.TrimSpace(client.MAC))
		if err != nil || len(recordMAC) != 6 {
			return 0, errors.New("OpenNDS returned an authenticated client with an invalid MAC")
		}
		normalizedKey := strings.ToLower(keyMAC.String())
		if normalizedKey != strings.ToLower(recordMAC.String()) {
			return 0, errors.New("OpenNDS client map key does not match its MAC field")
		}
		seen[normalizedKey] = struct{}{}
	}

	return len(seen), nil
}

// getOpenNDSLiveClientCount reads a fresh snapshot only when requested by the
// protected dashboard endpoint. It does not start a poller or background task.
func getOpenNDSLiveClientCount() (int, error) {
	output, err := runNDSCommand("/usr/bin/ndsctl", "json")
	if err != nil {
		return 0, fmt.Errorf("read OpenNDS live clients: %w", err)
	}
	return parseOpenNDSLiveClientCount(output)
}
