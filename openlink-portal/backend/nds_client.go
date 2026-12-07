package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
)

const (
	ndsStatePreauthenticated = "Preauthenticated"
	ndsStateAuthenticated    = "Authenticated"
	ndsStateAuthBlocked      = "AuthBlocked"
	ndsStateTrusted          = "Trusted"
)

var errNDSClientAbsent = errors.New("OpenNDS confirms the session token is not present")

type ndsClientInfo struct {
	MAC   string `json:"mac"`
	IP    string `json:"ip"`
	Token string `json:"token"`
	State string `json:"state"`
}

func validateNDSClientToken(token string) (string, error) {
	token = strings.TrimSpace(token)
	if len(token) <= 6 || len(token) > 256 ||
		strings.ContainsAny(token, ",\r\n\t ") ||
		token == "undefined" || token == "null" {
		return "", errors.New("invalid openNDS token")
	}
	return token, nil
}

// parseNDSClientJSON remains strict for voucher redemption:
// only a preauthenticated client may enter the voucher authorization flow.
func parseNDSClientJSON(data []byte, expectedToken string) (ndsClientInfo, error) {
	return parseNDSClientJSONState(data, expectedToken, ndsStatePreauthenticated)
}

// parseNDSClientJSONAnyState validates the authoritative token and network
// identity while allowing either recognized OpenNDS client state. It is used
// only to reconcile an ambiguous ndsctl auth result.
func parseNDSClientJSONAnyState(data []byte, expectedToken string) (ndsClientInfo, error) {
	token, err := validateNDSClientToken(expectedToken)
	if err != nil {
		return ndsClientInfo{}, err
	}
	if len(data) == 0 || len(data) > 8192 {
		return ndsClientInfo{}, errors.New("invalid openNDS client response size")
	}

	var client ndsClientInfo
	if err := json.Unmarshal(data, &client); err != nil {
		return ndsClientInfo{}, fmt.Errorf("decode openNDS client response: %w", err)
	}
	if client.Token != token {
		return ndsClientInfo{}, errors.New("openNDS client token does not match")
	}
	if client.State != ndsStatePreauthenticated && client.State != ndsStateAuthenticated {
		return ndsClientInfo{}, fmt.Errorf("openNDS returned an unknown client state %q", client.State)
	}

	ip := net.ParseIP(strings.TrimSpace(client.IP))
	if ip == nil || ip.To4() == nil {
		return ndsClientInfo{}, errors.New("openNDS client has an invalid IPv4 address")
	}
	mac, err := net.ParseMAC(strings.TrimSpace(client.MAC))
	if err != nil || len(mac) != 6 {
		return ndsClientInfo{}, errors.New("openNDS client has an invalid MAC address")
	}
	client.IP = ip.To4().String()
	client.MAC = strings.ToLower(mac.String())
	return client, nil
}

// parseNDSClientJSONState validates authoritative identity and one exact
// expected OpenNDS state. Only the two known states are accepted.
func parseNDSClientJSONState(data []byte, expectedToken, expectedState string) (ndsClientInfo, error) {
	if expectedState != ndsStatePreauthenticated && expectedState != ndsStateAuthenticated {
		return ndsClientInfo{}, errors.New("invalid expected openNDS client state")
	}
	client, err := parseNDSClientJSONAnyState(data, expectedToken)
	if err != nil {
		return ndsClientInfo{}, err
	}
	if client.State != expectedState {
		return ndsClientInfo{}, fmt.Errorf(
			"openNDS client state is %q, want %q",
			client.State, expectedState,
		)
	}
	return client, nil
}

// parseNDSClientListPresence validates the complete OpenNDS client list and
// distinguishes an authoritative missing token from a failed/ambiguous lookup.
// OpenNDS 11.2 returns {} for an exact token lookup when the client is absent.
func parseNDSClientListPresence(data []byte, expectedToken string) (ndsClientInfo, bool, error) {
	token, err := validateNDSClientToken(expectedToken)
	if err != nil {
		return ndsClientInfo{}, false, err
	}
	if len(data) == 0 || len(data) > 1024*1024 {
		return ndsClientInfo{}, false, errors.New("invalid OpenNDS client-list response size")
	}

	var response struct {
		ClientListLength string                     `json:"client_list_length"`
		Clients          map[string]json.RawMessage `json:"clients"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return ndsClientInfo{}, false, fmt.Errorf("decode OpenNDS client list: %w", err)
	}
	if response.Clients == nil {
		return ndsClientInfo{}, false, errors.New("OpenNDS client list has no clients object")
	}
	count, err := strconv.Atoi(response.ClientListLength)
	if err != nil || count < 0 || count != len(response.Clients) {
		return ndsClientInfo{}, false, errors.New("OpenNDS client-list length does not match its client records")
	}

	var matched ndsClientInfo
	matches := 0
	for macKey, raw := range response.Clients {
		var record ndsClientInfo
		if err := json.Unmarshal(raw, &record); err != nil {
			return ndsClientInfo{}, false, fmt.Errorf("decode OpenNDS client record: %w", err)
		}
		ip := net.ParseIP(strings.TrimSpace(record.IP))
		if ip == nil || ip.To4() == nil {
			return ndsClientInfo{}, false, errors.New("OpenNDS client list contains an invalid IPv4 address")
		}
		mac, err := net.ParseMAC(strings.TrimSpace(record.MAC))
		if err != nil || len(mac) != 6 || !strings.EqualFold(mac.String(), strings.TrimSpace(macKey)) {
			return ndsClientInfo{}, false, errors.New("OpenNDS client list contains an invalid or mismatched MAC address")
		}
		if record.State != ndsStatePreauthenticated && record.State != ndsStateAuthenticated &&
			record.State != ndsStateAuthBlocked && record.State != ndsStateTrusted {
			return ndsClientInfo{}, false, fmt.Errorf("OpenNDS client list contains an unknown state %q", record.State)
		}
		if record.Token != "" && record.Token != "none" {
			if _, err := validateNDSClientToken(record.Token); err != nil {
				return ndsClientInfo{}, false, errors.New("OpenNDS client list contains an invalid session token")
			}
		}
		if record.Token == token {
			matches++
			matched = ndsClientInfo{
				MAC:   strings.ToLower(mac.String()),
				IP:    ip.To4().String(),
				Token: token,
				State: record.State,
			}
		}
	}
	if matches > 1 {
		return ndsClientInfo{}, false, errors.New("OpenNDS client list contains the session token more than once")
	}
	return matched, matches == 1, nil
}

// resolveNDSClientPresence returns present=false only after a successful,
// structurally valid full-client-list response proves the exact token absent.
// OpenNDS 11.2's token-scoped `ndsctl json TOKEN` emits `{}` for a missing client;
// that response alone is not enough to release a durable voucher reservation.
func resolveNDSClientPresence(token string) (ndsClientInfo, bool, error) {
	token, err := validateNDSClientToken(token)
	if err != nil {
		return ndsClientInfo{}, false, fmt.Errorf("missing or invalid openNDS token: %w", err)
	}
	output, err := runNDSCommand("/usr/bin/ndsctl", "json", token)
	if err != nil {
		return ndsClientInfo{}, false, fmt.Errorf("ndsctl json failed: %w", err)
	}
	if strings.TrimSpace(string(output)) != "{}" {
		client, parseErr := parseNDSClientJSONAnyState(output, token)
		if parseErr != nil {
			return ndsClientInfo{}, false, parseErr
		}
		return client, true, nil
	}

	all, err := runNDSCommand("/usr/bin/ndsctl", "json")
	if err != nil {
		return ndsClientInfo{}, false, fmt.Errorf("ndsctl full client-list lookup failed: %w", err)
	}
	return parseNDSClientListPresence(all, token)
}

func resolveNDSClientAnyState(token string) (ndsClientInfo, error) {
	client, present, err := resolveNDSClientPresence(token)
	if err != nil {
		return ndsClientInfo{}, err
	}
	if !present {
		return ndsClientInfo{}, errNDSClientAbsent
	}
	return client, nil
}

func resolveNDSClientState(token, expectedState string) (ndsClientInfo, error) {
	if expectedState != ndsStatePreauthenticated && expectedState != ndsStateAuthenticated {
		return ndsClientInfo{}, errors.New("invalid expected openNDS client state")
	}
	client, err := resolveNDSClientAnyState(token)
	if err != nil {
		return ndsClientInfo{}, err
	}
	if client.State != expectedState {
		return ndsClientInfo{}, fmt.Errorf(
			"openNDS client state is %q, want %q",
			client.State, expectedState,
		)
	}
	return client, nil
}

// resolveNDSClient is used by the portal redemption flow.
func resolveNDSClient(token string) (ndsClientInfo, error) {
	return resolveNDSClientState(token, ndsStatePreauthenticated)
}

// resolveNDSAuthenticatedClient is only for recovery of an existing session.
// It never accepts a preauthenticated or otherwise unverified client.
func resolveNDSAuthenticatedClient(token string) (ndsClientInfo, error) {
	return resolveNDSClientState(token, ndsStateAuthenticated)
}

// validateNDSClientRHID validates the 64-character SHA-256 return hash
// generated by OpenNDS from hid plus its private FAS key.
func validateNDSClientRHID(rhid string) (string, error) {
	rhid = strings.TrimSpace(rhid)
	if len(rhid) != 64 {
		return "", errors.New("invalid OpenNDS RHID length")
	}
	if _, err := hex.DecodeString(rhid); err != nil {
		return "", errors.New("invalid OpenNDS RHID encoding")
	}
	return strings.ToLower(rhid), nil
}

// parseNDSClientRHIDJSON validates the authoritative client record returned
// by `ndsctl json RHID`. OpenNDS performs the RHID lookup internally; its
// JSON response contains the actual session token, which must remain server-side.
func parseNDSClientRHIDJSON(data []byte, expectedState string) (ndsClientInfo, error) {
	if expectedState != ndsStatePreauthenticated &&
		expectedState != ndsStateAuthenticated {
		return ndsClientInfo{}, errors.New("invalid expected openNDS client state")
	}
	if len(data) == 0 || len(data) > 8192 {
		return ndsClientInfo{}, errors.New("invalid openNDS client response size")
	}

	var client ndsClientInfo
	if err := json.Unmarshal(data, &client); err != nil {
		return ndsClientInfo{}, fmt.Errorf("decode openNDS client response: %w", err)
	}

	token, err := validateNDSClientToken(client.Token)
	if err != nil {
		return ndsClientInfo{}, fmt.Errorf("openNDS returned an invalid session token: %w", err)
	}
	if client.State != expectedState {
		return ndsClientInfo{}, fmt.Errorf(
			"openNDS client state is %q, want %q",
			client.State, expectedState,
		)
	}

	ip := net.ParseIP(strings.TrimSpace(client.IP))
	if ip == nil || ip.To4() == nil {
		return ndsClientInfo{}, errors.New("openNDS client has an invalid IPv4 address")
	}
	mac, err := net.ParseMAC(strings.TrimSpace(client.MAC))
	if err != nil || len(mac) != 6 {
		return ndsClientInfo{}, errors.New("openNDS client has an invalid MAC address")
	}

	client.Token = token
	client.IP = ip.To4().String()
	client.MAC = strings.ToLower(mac.String())
	return client, nil
}

// resolveNDSClientByRHID asks OpenNDS to resolve the secure ThemeSpec return
// hash. The raw client token is obtained from the local ndsctl response only.
func resolveNDSClientByRHID(rhid string) (ndsClientInfo, error) {
	rhid, err := validateNDSClientRHID(rhid)
	if err != nil {
		return ndsClientInfo{}, err
	}

	output, err := runNDSCommand("/usr/bin/ndsctl", "json", rhid)
	if err != nil {
		return ndsClientInfo{}, fmt.Errorf("ndsctl JSON RHID lookup failed: %w", err)
	}

	client, err := parseNDSClientRHIDJSON(output, ndsStatePreauthenticated)
	if err != nil {
		return ndsClientInfo{}, fmt.Errorf("resolve preauthenticated OpenNDS client by RHID: %w", err)
	}
	return client, nil
}

// resolveNDSPortalClient supports the legacy token flow and the secure
// router-local ThemeSpec RHID flow. RHID requests are accepted only over
// loopback; the browser must never be able to submit a privileged RHID.
func resolveNDSPortalClient(
	r *http.Request,
	token string,
	rhid string,
	resolveToken func(string) (ndsClientInfo, error),
	resolveRHID func(string) (ndsClientInfo, error),
) (ndsClientInfo, string, error) {
	token = strings.TrimSpace(token)
	rhid = strings.TrimSpace(rhid)

	if token != "" && rhid != "" {
		return ndsClientInfo{}, "", errors.New("supply either token or RHID, not both")
	}

	if rhid != "" {
		if r == nil || !isLoopbackRequest(r) {
			return ndsClientInfo{}, "", errors.New("RHID authentication is loopback-only")
		}
		normalized, err := validateNDSClientRHID(rhid)
		if err != nil {
			return ndsClientInfo{}, "", err
		}
		if resolveRHID == nil {
			return ndsClientInfo{}, "", errors.New("RHID client resolver is unavailable")
		}
		client, err := resolveRHID(normalized)
		if err != nil {
			return ndsClientInfo{}, "", err
		}
		return client, normalized, nil
	}

	if resolveToken == nil {
		return ndsClientInfo{}, "", errors.New("token client resolver is unavailable")
	}
	client, err := resolveToken(token)
	if err != nil {
		return ndsClientInfo{}, "", err
	}
	if client.Token == "" {
		return ndsClientInfo{}, "", errors.New("resolved OpenNDS client has no session token")
	}
	return client, client.Token, nil
}
