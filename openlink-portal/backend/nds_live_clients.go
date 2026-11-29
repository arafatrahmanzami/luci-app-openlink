package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
)

const maxNDSDashboardJSONBytes = 1 << 20

type ndsDashboardClient struct {
	MAC   string `json:"mac"`
	State string `json:"state"`
}

type ndsDashboardClientList struct {
	Clients map[string]json.RawMessage `json:"clients"`
}

// parseNDSDashboardAuthenticatedCount reports only clients OpenNDS currently
// marks Authenticated. Preauthenticated clients have not completed portal
// authorization and must not be included in the live-online count.
func parseOpenNDSLiveClientCount(data []byte) (int, error) {
	if len(data) == 0 || len(data) > maxNDSDashboardJSONBytes {
		return 0, errors.New("OpenNDS client-list JSON has an invalid size")
	}

	var listing ndsDashboardClientList
	if err := json.Unmarshal(data, &listing); err != nil {
		return 0, fmt.Errorf("decode OpenNDS client-list JSON: %w", err)
	}
	if listing.Clients == nil {
		return 0, errors.New("OpenNDS client-list JSON has no clients object")
	}

	count := 0
	for macText, raw := range listing.Clients {
		mac, err := net.ParseMAC(macText)
		if err != nil || len(mac) != 6 {
			return 0, errors.New("OpenNDS client-list JSON contains an invalid MAC key")
		}

		var client ndsDashboardClient
		if err := json.Unmarshal(raw, &client); err != nil {
			return 0, fmt.Errorf("decode OpenNDS client entry: %w", err)
		}
		clientMAC, err := net.ParseMAC(strings.TrimSpace(client.MAC))
		if err != nil || len(clientMAC) != 6 ||
			strings.ToLower(clientMAC.String()) != strings.ToLower(mac.String()) {
			return 0, errors.New("OpenNDS client-list MAC key does not match client record")
		}

		switch client.State {
		case ndsStateAuthenticated:
			count++
		case ndsStatePreauthenticated:
			// Captive clients have not yet received Internet authorization.
		default:
			// Other states (for example a blocked client during teardown) are
			// not counted as live authenticated Internet sessions.
		}
	}
	return count, nil
}

func parseNDSDashboardAuthenticatedCount(data []byte) (int, error) {
	return parseOpenNDSLiveClientCount(data)
}

// readNDSDashboardAuthenticatedCount performs a single bounded local query.
// It does not create a polling goroutine or retain client identifiers.
func readNDSDashboardAuthenticatedCount() (int, error) {
	output, err := runNDSCommand("/usr/bin/ndsctl", "json")
	if err != nil {
		return 0, fmt.Errorf("query OpenNDS live clients: %w", err)
	}
	return parseNDSDashboardAuthenticatedCount(output)
}

func getOpenNDSLiveClientCount() (int, error) {
	return readNDSDashboardAuthenticatedCount()
}
