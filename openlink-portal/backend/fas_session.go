package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	maxFASQueryBytes       = 16384
	fasPortalSessionTTL    = 15 * time.Minute
	maxFASPortalSessions   = 1024
	fasPortalSessionIDSize = 32
)

type openNDSFASParams struct {
	HID            string
	ClientIP       string
	ClientMAC      string
	OriginURL      string
	GatewayAddress string
	AuthDir        string
}

// decodeOpenNDSFAS decodes the standard level-1 OpenNDS FAS payload.
// The payload contains a hashed client identifier, never the raw token.
func decodeOpenNDSFAS(encoded string) (openNDSFASParams, error) {
	var result openNDSFASParams

	encoded = strings.TrimSpace(encoded)
	if encoded == "" || len(encoded) > maxFASQueryBytes {
		return result, errors.New("missing or oversized OpenNDS FAS payload")
	}

	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(encoded)
	}
	if err != nil || len(decoded) == 0 || len(decoded) > maxFASQueryBytes {
		return result, errors.New("invalid OpenNDS FAS base64 payload")
	}

	values := make(map[string]string)
	for _, field := range strings.Split(string(decoded), ", ") {
		name, value, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		value = strings.TrimSpace(value)
		if name == "" || value == "" {
			continue
		}
		switch name {
		case "hid", "clientip", "clientmac", "originurl", "gatewayaddress", "authdir":
			if _, exists := values[name]; exists {
				return result, fmt.Errorf("duplicate OpenNDS FAS parameter %q", name)
			}
			values[name] = value
		}
	}

	result.HID = values["hid"]
	if len(result.HID) != 64 {
		return openNDSFASParams{}, errors.New("OpenNDS FAS HID must be a SHA-256 value")
	}
	if _, err := hex.DecodeString(result.HID); err != nil {
		return openNDSFASParams{}, errors.New("OpenNDS FAS HID is not hexadecimal")
	}

	ip := net.ParseIP(values["clientip"])
	if ip == nil || ip.To4() == nil {
		return openNDSFASParams{}, errors.New("OpenNDS FAS client IP is not valid IPv4")
	}
	result.ClientIP = ip.To4().String()

	mac, err := net.ParseMAC(values["clientmac"])
	if err != nil || len(mac) != 6 {
		return openNDSFASParams{}, errors.New("OpenNDS FAS client MAC is invalid")
	}
	result.ClientMAC = strings.ToLower(mac.String())

	// OpenNDS URL-encodes originurl before placing it in the
	// Base64 FAS payload. PathUnescape decodes percent escapes while
	// preserving literal '+' characters (unlike QueryUnescape).
	result.OriginURL, err = url.PathUnescape(values["originurl"])
	if err != nil {
		return openNDSFASParams{}, errors.New("OpenNDS FAS origin URL is invalid")
	}

	result.GatewayAddress = values["gatewayaddress"]
	result.AuthDir = values["authdir"]

	if result.OriginURL != "" {
		u, err := url.Parse(result.OriginURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return openNDSFASParams{}, errors.New("OpenNDS FAS origin URL is invalid")
		}
	}

	return result, nil
}

// extractOpenNDSFASParameter reads the raw query string without applying
// HTML form decoding to the Base64 value. A literal '+' is valid Base64 and
// must not be changed to a space.
func extractOpenNDSFASParameter(rawQuery string) (string, error) {
	var result string
	found := false

	for _, field := range strings.Split(rawQuery, "&") {
		keyRaw, valueRaw, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}

		key, err := url.QueryUnescape(keyRaw)
		if err != nil {
			return "", errors.New("invalid OpenNDS FAS query parameter")
		}
		if key != "fas" {
			continue
		}
		if found {
			return "", errors.New("duplicate OpenNDS FAS query parameter")
		}
		found = true

		if len(valueRaw) == 0 || len(valueRaw) > maxFASQueryBytes {
			return "", errors.New("missing or oversized OpenNDS FAS query parameter")
		}

		value, err := url.PathUnescape(valueRaw)
		if err != nil || value == "" {
			return "", errors.New("invalid OpenNDS FAS query encoding")
		}
		result = value
	}

	if !found {
		return "", errors.New("OpenNDS FAS query parameter is missing")
	}
	return result, nil
}

// readNDSFASKey reads the key that OpenNDS generated and persisted itself.
// OpenLink must never generate, replace, expose, or log this key.
func readNDSFASKey() (string, error) {
	output, err := exec.Command("uci", "-q", "show", "opennds").Output()
	if err != nil {
		return "", fmt.Errorf("read OpenNDS UCI configuration: %w", err)
	}

	section, err := findNDSUCISection(output)
	if err != nil {
		return "", err
	}

	output, err = exec.Command(
		"uci", "-q", "get", "opennds."+section+".faskey",
	).Output()
	if err != nil {
		return "", fmt.Errorf("read OpenNDS FAS key: %w", err)
	}

	key := strings.TrimSpace(string(output))
	if key == "" || len(key) > 256 ||
		strings.ContainsAny(key, " \t\r\n\x00") {
		return "", errors.New("OpenNDS FAS key is missing or invalid")
	}
	return key, nil
}

// deriveOpenNDSRHID implements OpenNDS level-1 FAS authentication:
// SHA256(hid + faskey). The key is read locally and never returned.
func deriveOpenNDSRHID(hid, key string) (string, error) {
	if len(hid) != 64 {
		return "", errors.New("invalid OpenNDS HID length")
	}
	if _, err := hex.DecodeString(hid); err != nil {
		return "", errors.New("invalid OpenNDS HID encoding")
	}
	if key == "" || len(key) > 256 ||
		strings.ContainsAny(key, " \t\r\n\x00") {
		return "", errors.New("invalid OpenNDS FAS key")
	}

	sum := sha256.Sum256([]byte(hid + key))
	return hex.EncodeToString(sum[:]), nil
}

type fasPortalSession struct {
	RHID      string
	Client    ndsClientInfo
	OriginURL string
	ExpiresAt time.Time
}

type fasPortalSessionStore struct {
	mu       sync.Mutex
	sessions map[string]fasPortalSession
	now      func() time.Time
}

func newFASPortalSessionStore() *fasPortalSessionStore {
	return &fasPortalSessionStore{
		sessions: make(map[string]fasPortalSession),
		now:      time.Now,
	}
}

var openlinkFASessions = newFASPortalSessionStore()

func (s *fasPortalSessionStore) pruneLocked(now time.Time) {
	for id, session := range s.sessions {
		if !now.Before(session.ExpiresAt) {
			delete(s.sessions, id)
		}
	}
}

func (s *fasPortalSessionStore) Create(
	rhid string,
	client ndsClientInfo,
	originURL string,
) (string, error) {
	rhid, err := validateNDSClientRHID(rhid)
	if err != nil {
		return "", err
	}
	if _, err := validateNDSClientToken(client.Token); err != nil {
		return "", fmt.Errorf("invalid OpenNDS session record: %w", err)
	}
	if client.State != ndsStatePreauthenticated {
		return "", errors.New("FAS session client is not preauthenticated")
	}

	ip := net.ParseIP(strings.TrimSpace(client.IP))
	if ip == nil || ip.To4() == nil {
		return "", errors.New("FAS session client has invalid IPv4 address")
	}
	mac, err := net.ParseMAC(strings.TrimSpace(client.MAC))
	if err != nil || len(mac) != 6 {
		return "", errors.New("FAS session client has invalid MAC address")
	}

	if originURL != "" {
		u, err := url.Parse(originURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "", errors.New("invalid FAS session redirect URL")
		}
	}

	rawID := make([]byte, fasPortalSessionIDSize)
	if _, err := rand.Read(rawID); err != nil {
		return "", fmt.Errorf("generate FAS session handle: %w", err)
	}
	id := hex.EncodeToString(rawID)

	client.IP = ip.To4().String()
	client.MAC = strings.ToLower(mac.String())

	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()

	s.pruneLocked(now)
	if len(s.sessions) >= maxFASPortalSessions {
		// Remove the session closest to expiry rather than growing without bound.
		var oldestID string
		var earliest time.Time
		for candidate, session := range s.sessions {
			if oldestID == "" || session.ExpiresAt.Before(earliest) {
				oldestID = candidate
				earliest = session.ExpiresAt
			}
		}
		if oldestID != "" {
			delete(s.sessions, oldestID)
		}
	}

	s.sessions[id] = fasPortalSession{
		RHID:      rhid,
		Client:    client,
		OriginURL: originURL,
		ExpiresAt: now.Add(fasPortalSessionTTL),
	}
	return id, nil
}

func requestRemoteIPv4(remoteAddr string) (string, error) {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return "", errors.New("invalid client connection address")
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil {
		return "", errors.New("client connection must use IPv4")
	}
	return ip.To4().String(), nil
}

// Get returns a session only to the same IPv4 client that opened the FAS page.
func (s *fasPortalSessionStore) Get(id, remoteAddr string) (fasPortalSession, error) {
	var empty fasPortalSession

	if len(id) != fasPortalSessionIDSize*2 {
		return empty, errors.New("invalid FAS session handle")
	}
	if _, err := hex.DecodeString(id); err != nil {
		return empty, errors.New("invalid FAS session handle")
	}

	remoteIP, err := requestRemoteIPv4(remoteAddr)
	if err != nil {
		return empty, err
	}

	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()

	s.pruneLocked(now)
	session, ok := s.sessions[strings.ToLower(id)]
	if !ok {
		return empty, errors.New("FAS session is missing or expired")
	}
	if session.Client.IP != remoteIP {
		return empty, errors.New("FAS session belongs to another client")
	}
	return session, nil
}

func (s *fasPortalSessionStore) Delete(id string) {
	s.mu.Lock()
	delete(s.sessions, strings.ToLower(id))
	s.mu.Unlock()
}

// resolveOpenLinkFASSessionWith retrieves an IP-bound opaque session and
// re-resolves its RHID through OpenNDS. The stored client identity must still
// match the authoritative preauthenticated client record.
func resolveOpenLinkFASSessionWith(
	id string,
	remoteAddr string,
	store *fasPortalSessionStore,
	resolveRHID func(string) (ndsClientInfo, error),
) (fasPortalSession, ndsClientInfo, error) {
	var empty fasPortalSession

	if store == nil || resolveRHID == nil {
		return empty, ndsClientInfo{}, errors.New("FAS session resolver is unavailable")
	}

	session, err := store.Get(id, remoteAddr)
	if err != nil {
		return empty, ndsClientInfo{}, err
	}

	rhid, err := validateNDSClientRHID(session.RHID)
	if err != nil {
		return empty, ndsClientInfo{}, errors.New("stored FAS session has an invalid RHID")
	}

	client, err := resolveRHID(rhid)
	if err != nil {
		return empty, ndsClientInfo{}, fmt.Errorf("revalidate OpenNDS FAS client: %w", err)
	}

	token, err := validateNDSClientToken(client.Token)
	if err != nil {
		return empty, ndsClientInfo{}, errors.New("OpenNDS returned an invalid FAS client token")
	}
	if client.State != ndsStatePreauthenticated {
		return empty, ndsClientInfo{}, errors.New("OpenNDS FAS client is no longer preauthenticated")
	}

	ip := net.ParseIP(strings.TrimSpace(client.IP))
	if ip == nil || ip.To4() == nil {
		return empty, ndsClientInfo{}, errors.New("OpenNDS returned an invalid FAS client IPv4 address")
	}
	clientIP := ip.To4().String()

	mac, err := net.ParseMAC(strings.TrimSpace(client.MAC))
	if err != nil || len(mac) != 6 {
		return empty, ndsClientInfo{}, errors.New("OpenNDS returned an invalid FAS client MAC address")
	}
	clientMAC := strings.ToLower(mac.String())

	if token != session.Client.Token ||
		clientIP != session.Client.IP ||
		clientMAC != strings.ToLower(session.Client.MAC) {
		return empty, ndsClientInfo{}, errors.New("OpenNDS FAS client identity changed")
	}

	client.Token = token
	client.IP = clientIP
	client.MAC = clientMAC
	session.Client = client
	return session, client, nil
}

// resolveOpenLinkFASSession is the production resolver used by both
// voucher and free-trial authorization endpoints.
func resolveOpenLinkFASSession(
	id string,
	remoteAddr string,
) (fasPortalSession, ndsClientInfo, error) {
	return resolveOpenLinkFASSessionWith(
		id,
		remoteAddr,
		openlinkFASessions,
		resolveNDSClientByRHID,
	)
}
