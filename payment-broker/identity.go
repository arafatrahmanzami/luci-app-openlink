package main

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	identityFlowTTL       = 10 * time.Minute
	identityFlowMax       = 512
	identitySMSWindow      = 15 * time.Minute
	identitySMSMaxPerPhone = 3
	identityMaxCodeAttempts = 5
	identityHTTPBodyLimit = 64 * 1024
)

type IdentityProviderConfig struct {
	GoogleClientID             string
	GoogleClientSecret         string
	FacebookAppID              string
	FacebookAppSecret          string
		TwilioAPIKey               string
	TwilioAPISecret            string
	TwilioVerifyServiceSID     string
}

type identityFlow struct {
	ID          string
	State       string
	Nonce       string
	SiteID      string
	Factor      string
	Phone       string
	PhoneHash   string
	ClientIP    string
	ReturnURL   string
	Status      string
	SubjectHash string
	Attempts    int
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

type IdentityService struct {
	publicURL string
	siteKeys  map[string][]byte
	returnURLs map[string]string
	config    IdentityProviderConfig
	client    *http.Client
	now       func() time.Time

	mu         sync.Mutex
	flows      map[string]*identityFlow
	stateIndex map[string]string
	rate       map[string][]time.Time
	jwksMu     sync.Mutex
	jwks       map[string]*rsa.PublicKey
	jwksExpiry time.Time
}

type identityCreateRequest struct {
	Factor   string `json:"factor"`
	Phone    string `json:"phone,omitempty"`
	ClientIP string `json:"client_ip"`
}

type identityCheckRequest struct {
	Code string `json:"code"`
}

type identityFlowResponse struct {
	FlowID           string `json:"flow_id"`
	Factor           string `json:"factor"`
	Status            string `json:"status"`
	AuthorizationURL string `json:"authorization_url,omitempty"`
	SubjectHash       string `json:"subject_hash,omitempty"`
	ExpiresAt         time.Time `json:"expires_at"`
}

func NewIdentityService(publicURL string, siteKeys map[string][]byte, returnURLs map[string]string, cfg IdentityProviderConfig) (*IdentityService, error) {
	base, err := url.Parse(publicURL)
	if err != nil || base.Scheme != "https" || base.Host == "" || base.User != nil {
		return nil, errors.New("identity broker requires a valid HTTPS public URL")
	}
	keys := make(map[string][]byte, len(siteKeys))
	for site, key := range siteKeys {
		if !isToken(site) || len(key) < 32 {
			return nil, errors.New("identity broker site keys are invalid")
		}
		keys[site] = append([]byte(nil), key...)
	}
	urls := make(map[string]string, len(returnURLs))
	for site, value := range returnURLs {
		u, parseErr := url.Parse(value)
		if !isToken(site) || parseErr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return nil, errors.New("identity broker return URLs are invalid")
		}
		urls[site] = u.String()
	}
	return &IdentityService{
		publicURL: strings.TrimRight(base.String(), "/"),
		siteKeys: keys, returnURLs: urls, config: cfg,
		client: &http.Client{Timeout: 12 * time.Second},
		now: time.Now,
		flows: make(map[string]*identityFlow), stateIndex: make(map[string]string),
		rate: make(map[string][]time.Time),
	}, nil
}

func (s *IdentityService) configured(factor string) bool {
	switch factor {
	case "sms":
		return s.config.TwilioAPIKey != "" &&
			s.config.TwilioAPISecret != "" &&
			s.config.TwilioVerifyServiceSID != ""
	case "google":
		return s.config.GoogleClientID != "" && s.config.GoogleClientSecret != ""
	case "facebook":
		return s.config.FacebookAppID != "" && s.config.FacebookAppSecret != ""
	default:
		return false
	}
}

func (s *IdentityService) newToken(bytes int) (string, error) {
	raw := make([]byte, bytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func normalizeIdentityPhone(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) < 9 || len(value) > 16 || value[0] != '+' {
		return "", errors.New("phone number must use international E.164 format")
	}
	for _, ch := range value[1:] {
		if ch < '0' || ch > '9' {
			return "", errors.New("phone number must use international E.164 format")
		}
	}
	if value[1] == '0' {
		return "", errors.New("phone number country code is invalid")
	}
	return value, nil
}

func (s *IdentityService) pruneLocked(now time.Time) {
	for id, flow := range s.flows {
		if !now.Before(flow.ExpiresAt) {
			delete(s.stateIndex, flow.State)
			flow.Phone = ""
			delete(s.flows, id)
		}
	}
	for key, events := range s.rate {
		kept := events[:0]
		for _, event := range events {
			if now.Sub(event) < time.Hour {
				kept = append(kept, event)
			}
		}
		if len(kept) == 0 {
			delete(s.rate, key)
		} else {
			s.rate[key] = kept
		}
	}
}

func (s *IdentityService) allowRateLocked(key string, max int, window time.Duration, now time.Time) bool {
	events := s.rate[key]
	kept := events[:0]
	for _, event := range events {
		if now.Sub(event) < window {
			kept = append(kept, event)
		}
	}
	if len(kept) >= max {
		s.rate[key] = kept
		return false
	}
	s.rate[key] = append(kept, now)
	return true
}

func (s *IdentityService) subjectHash(site, factor, subject string) (string, error) {
	key := s.siteKeys[site]
	if len(key) < 32 || subject == "" {
		return "", errors.New("identity subject cannot be fingerprinted")
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("openlink-verified-identity-v1\n" + factor + "\n" + subject))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func (s *IdentityService) returnURL(site, flowID string) (string, error) {
	base, err := url.Parse(s.returnURLs[site])
	if err != nil || base.Hostname() == "" {
		return "", errors.New("site identity return URL is not configured")
	}
	base.Path = "/identity/return"
	base.RawPath = ""
	q := base.Query()
	q.Set("flow", flowID)
	base.RawQuery = q.Encode()
	return base.String(), nil
}

func (s *IdentityService) create(ctx context.Context, site string, request identityCreateRequest) (identityFlowResponse, error) {
	var response identityFlowResponse
	if !s.configured(request.Factor) {
		return response, errors.New("requested identity provider is not configured on the hosted broker")
	}
	ip := net.ParseIP(strings.TrimSpace(request.ClientIP))
	if ip == nil || ip.To4() == nil {
		return response, errors.New("identity request client IP is invalid")
	}
	request.ClientIP = ip.To4().String()
	phone, phoneHash := "", ""
	if request.Factor == "sms" {
		var err error
		phone, err = normalizeIdentityPhone(request.Phone)
		if err != nil {
			return response, err
		}
		sum := sha256.Sum256([]byte(phone))
		phoneHash = hex.EncodeToString(sum[:])
	} else if request.Phone != "" {
		return response, errors.New("phone number is only accepted for SMS verification")
	}
	id, err := s.newToken(24)
	if err != nil {
		return response, errors.New("could not create identity flow")
	}
	state, err := s.newToken(32)
	if err != nil {
		return response, errors.New("could not create identity flow")
	}
	nonce, err := s.newToken(32)
	if err != nil {
		return response, errors.New("could not create identity flow")
	}
	returnURL, err := s.returnURL(site, id)
	if err != nil {
		return response, err
	}
	now := s.now()
	flow := &identityFlow{
		ID: id, State: state, Nonce: nonce, SiteID: site, Factor: request.Factor,
		Phone: phone, PhoneHash: phoneHash, ClientIP: request.ClientIP,
		ReturnURL: returnURL, Status: "pending", CreatedAt: now, ExpiresAt: now.Add(identityFlowTTL),
	}

	s.mu.Lock()
	s.pruneLocked(now)
	if len(s.flows) >= identityFlowMax {
		s.mu.Unlock()
		return response, errors.New("identity verification capacity is temporarily full")
	}
	rateKey := site + ":" + request.ClientIP + ":" + request.Factor
	rateMax := 12
	rateWindow := time.Hour
	if request.Factor == "sms" {
		rateKey = site + ":phone:" + phoneHash
		rateMax = identitySMSMaxPerPhone
		rateWindow = identitySMSWindow
	}
	if !s.allowRateLocked(rateKey, rateMax, rateWindow, now) {
		s.mu.Unlock()
		return response, errors.New("identity verification rate limit reached; try again later")
	}
	if request.Factor == "sms" && !s.allowRateLocked(site+":ip:"+request.ClientIP+":sms", 8, time.Hour, now) {
		s.mu.Unlock()
		return response, errors.New("SMS verification rate limit reached for this guest network address; try again later")
	}
	s.flows[id] = flow
	s.stateIndex[state] = id
	s.mu.Unlock()

	if request.Factor == "sms" {
		if err := s.startTwilioSMS(ctx, flow); err != nil {
			s.failFlow(id)
			return response, errors.New("SMS verification could not be started; check the broker SMS provider configuration")
		}
		response = identityFlowResponse{FlowID: id, Factor: request.Factor, Status: "pending", ExpiresAt: flow.ExpiresAt}
		return response, nil
	}

	authURL, err := s.authorizationURL(flow)
	if err != nil {
		s.failFlow(id)
		return response, err
	}
	response = identityFlowResponse{FlowID: id, Factor: request.Factor, Status: "pending", AuthorizationURL: authURL, ExpiresAt: flow.ExpiresAt}
	return response, nil
}

func (s *IdentityService) failFlow(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if flow := s.flows[id]; flow != nil {
		flow.Status = "failed"
		flow.Phone = ""
	}
}

func (s *IdentityService) getFlow(id string) (*identityFlow, error) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	flow := s.flows[id]
	if flow == nil {
		return nil, errors.New("identity flow is missing or expired")
	}
	copy := *flow
	return &copy, nil
}

func (s *IdentityService) result(flow *identityFlow) identityFlowResponse {
	return identityFlowResponse{
		FlowID: flow.ID, Factor: flow.Factor, Status: flow.Status,
		SubjectHash: flow.SubjectHash, ExpiresAt: flow.ExpiresAt,
	}
}

func (s *IdentityService) checkSMS(ctx context.Context, site, id, code string) (identityFlowResponse, error) {
	var empty identityFlowResponse
	if len(code) < 4 || len(code) > 12 {
		return empty, errors.New("verification code is invalid")
	}
	for _, ch := range code {
		if ch < '0' || ch > '9' {
			return empty, errors.New("verification code is invalid")
		}
	}
	s.mu.Lock()
	flow := s.flows[id]
	now := s.now()
	if flow == nil || flow.SiteID != site || flow.Factor != "sms" || flow.Status != "pending" || !now.Before(flow.ExpiresAt) {
		s.mu.Unlock()
		return empty, errors.New("SMS verification flow is missing or expired")
	}
	flow.Attempts++
	if flow.Attempts > identityMaxCodeAttempts {
		flow.Status = "failed"
		flow.Phone = ""
		s.mu.Unlock()
		return empty, errors.New("SMS verification attempt limit reached")
	}
	copy := *flow
	s.mu.Unlock()

	status, err := s.checkTwilioSMS(ctx, copy.Phone, code)
	if err != nil || status != "approved" {
		if err == nil {
			err = errors.New("SMS verification code was not approved")
		}
		if copy.Attempts >= identityMaxCodeAttempts {
			s.mu.Lock()
			if current := s.flows[id]; current != nil && current.Status == "pending" {
				current.Status = "failed"
				current.Phone = ""
			}
			s.mu.Unlock()
		}
		return empty, err
	}
	hash, err := s.subjectHash(site, "sms", copy.Phone)
	if err != nil {
		return empty, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	flow = s.flows[id]
	if flow == nil || flow.Status != "pending" || !s.now().Before(flow.ExpiresAt) {
		return empty, errors.New("SMS verification flow expired before completion")
	}
	flow.Status, flow.SubjectHash, flow.Phone = "verified", hash, ""
	return s.result(flow), nil
}

func (s *IdentityService) completeOAuth(state string, subject string) (*identityFlow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.stateIndex[state]
	flow := s.flows[id]
	if id == "" || flow == nil || flow.Status != "pending" || !s.now().Before(flow.ExpiresAt) {
		return nil, errors.New("identity authorization state is missing, expired or already used")
	}
	hash, err := s.subjectHash(flow.SiteID, flow.Factor, subject)
	if err != nil {
		return nil, err
	}
	flow.Status, flow.SubjectHash = "verified", hash
	delete(s.stateIndex, state)
	copy := *flow
	return &copy, nil
}

func (s *IdentityService) redirectToSite(w http.ResponseWriter, flow *identityFlow) {
	target, err := url.Parse(flow.ReturnURL)
	if err != nil {
		http.Error(w, "identity return URL is invalid", http.StatusInternalServerError)
		return
	}
	q := target.Query()
	q.Set("status", flow.Status)
	q.Set("factor", flow.Factor)
	target.RawQuery = q.Encode()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", target.String())
	w.WriteHeader(http.StatusSeeOther)
}

func (s *IdentityService) authorizationURL(flow *identityFlow) (string, error) {
	callback := s.publicURL + "/identity/" + flow.Factor + "/callback"
	var endpoint string
	values := url.Values{
		"client_id": {""}, "redirect_uri": {callback},
		"response_type": {"code"}, "state": {flow.State},
	}
	switch flow.Factor {
	case "google":
		values.Set("client_id", s.config.GoogleClientID)
		values.Set("scope", "openid")
		values.Set("nonce", flow.Nonce)
		values.Set("prompt", "select_account")
		endpoint = "https://accounts.google.com/o/oauth2/v2/auth"
	case "facebook":
		values.Set("client_id", s.config.FacebookAppID)
		values.Set("scope", "public_profile")
		endpoint = "https://www.facebook.com/v27.0/dialog/oauth"
	default:
		return "", errors.New("unsupported identity authorization provider")
	}
	return endpoint + "?" + values.Encode(), nil
}

func (s *IdentityService) googleCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Query().Get("error") != "" {
		s.failOAuth(r.URL.Query().Get("state"))
		http.Error(w, "Google sign-in was not completed", http.StatusBadRequest)
		return
	}
	state, code := r.URL.Query().Get("state"), r.URL.Query().Get("code")
	flow, err := s.lookupState(state, "google")
	if err != nil || code == "" || len(code) > 4096 {
		http.Error(w, "Google sign-in response is invalid or expired", http.StatusBadRequest)
		return
	}
	subject, err := s.exchangeGoogleCode(r.Context(), code, flow)
	if err != nil {
		s.failOAuth(state)
		http.Error(w, "Google account verification failed", http.StatusBadRequest)
		return
	}
	completed, err := s.completeOAuth(state, subject)
	if err != nil {
		http.Error(w, "Google account verification could not be completed", http.StatusBadRequest)
		return
	}
	s.redirectToSite(w, completed)
}

func (s *IdentityService) facebookCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Query().Get("error") != "" {
		s.failOAuth(r.URL.Query().Get("state"))
		http.Error(w, "Facebook sign-in was not completed", http.StatusBadRequest)
		return
	}
	state, code := r.URL.Query().Get("state"), r.URL.Query().Get("code")
	flow, err := s.lookupState(state, "facebook")
	if err != nil || code == "" || len(code) > 4096 {
		http.Error(w, "Facebook sign-in response is invalid or expired", http.StatusBadRequest)
		return
	}
	subject, err := s.exchangeFacebookCode(r.Context(), code, flow)
	if err != nil {
		s.failOAuth(state)
		http.Error(w, "Facebook account verification failed", http.StatusBadRequest)
		return
	}
	completed, err := s.completeOAuth(state, subject)
	if err != nil {
		http.Error(w, "Facebook account verification could not be completed", http.StatusBadRequest)
		return
	}
	s.redirectToSite(w, completed)
}

func (s *IdentityService) lookupState(state, factor string) (*identityFlow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	id := s.stateIndex[state]
	flow := s.flows[id]
	if id == "" || flow == nil || flow.Factor != factor || flow.Status != "pending" {
		return nil, errors.New("identity state is invalid")
	}
	copy := *flow
	return &copy, nil
}

func (s *IdentityService) failOAuth(state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id := s.stateIndex[state]; id != "" {
		if flow := s.flows[id]; flow != nil && flow.Status == "pending" {
			flow.Status = "failed"
			delete(s.stateIndex, state)
		}
	}
}

func (s *IdentityService) startTwilioSMS(ctx context.Context, flow *identityFlow) error {
	values := url.Values{"To": {flow.Phone}, "Channel": {"sms"}}
	path := "https://verify.twilio.com/v2/Services/" + url.PathEscape(s.config.TwilioVerifyServiceSID) + "/Verifications"
	return s.twilioPost(ctx, path, values, nil)
}

func (s *IdentityService) checkTwilioSMS(ctx context.Context, phone, code string) (string, error) {
	values := url.Values{"To": {phone}, "Code": {code}}
	path := "https://verify.twilio.com/v2/Services/" + url.PathEscape(s.config.TwilioVerifyServiceSID) + "/VerificationCheck"
	var response struct {
		Status string `json:"status"`
	}
	if err := s.twilioPost(ctx, path, values, &response); err != nil {
		return "", err
	}
	return response.Status, nil
}

func (s *IdentityService) twilioPost(ctx context.Context, endpoint string, values url.Values, output any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(values.Encode()))
	if err != nil {
		return err
	}
	req.SetBasicAuth(s.config.TwilioAPIKey, s.config.TwilioAPISecret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, identityHTTPBodyLimit+1))
	if err != nil || len(body) > identityHTTPBodyLimit {
		return errors.New("SMS provider response is invalid")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errors.New("SMS provider request was rejected")
	}
	if output != nil {
		if err := json.Unmarshal(body, output); err != nil {
			return errors.New("SMS provider response could not be decoded")
		}
	}
	return nil
}

func (s *IdentityService) exchangeGoogleCode(ctx context.Context, code string, flow *identityFlow) (string, error) {
	values := url.Values{
		"code": {code}, "client_id": {s.config.GoogleClientID},
		"client_secret": {s.config.GoogleClientSecret},
		"redirect_uri": {s.publicURL + "/identity/google/callback"},
		"grant_type": {"authorization_code"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(values.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, identityHTTPBodyLimit+1))
	if err != nil || len(body) > identityHTTPBodyLimit || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", errors.New("Google token exchange failed")
	}
	var tokenResponse struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &tokenResponse); err != nil || tokenResponse.IDToken == "" {
		return "", errors.New("Google token response is invalid")
	}
	return s.verifyGoogleIDToken(ctx, tokenResponse.IDToken, flow.Nonce)
}

func (s *IdentityService) verifyGoogleIDToken(ctx context.Context, token, expectedNonce string) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("Google ID token is malformed")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", errors.New("Google ID token header is malformed")
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if json.Unmarshal(headerBytes, &header) != nil || header.Alg != "RS256" || header.Kid == "" {
		return "", errors.New("Google ID token algorithm or key ID is invalid")
	}
	keys, err := s.googleKeys(ctx)
	if err != nil {
		return "", err
	}
	key := keys[header.Kid]
	if key == nil {
		// A signing-key rotation may occur before the cached key set expires.
		s.jwksMu.Lock()
		s.jwksExpiry = time.Time{}
		s.jwksMu.Unlock()
		keys, err = s.googleKeys(ctx)
		if err != nil {
			return "", err
		}
		key = keys[header.Kid]
		if key == nil {
			return "", errors.New("Google ID token signing key is unknown")
		}
	}
	signingInput := parts[0] + "." + parts[1]
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return "", errors.New("Google ID token signature is malformed")
	}
	digest := sha256.Sum256([]byte(signingInput))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature); err != nil {
		return "", errors.New("Google ID token signature is invalid")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", errors.New("Google ID token claims are malformed")
	}
	var claims struct {
		Iss   string          `json:"iss"`
		Sub   string          `json:"sub"`
		Aud   json.RawMessage `json:"aud"`
		Azp   string          `json:"azp"`
		Exp   int64           `json:"exp"`
		Iat   int64           `json:"iat"`
		Nonce string          `json:"nonce"`
	}
	if json.Unmarshal(payload, &claims) != nil || claims.Sub == "" || len(claims.Sub) > 255 ||
		(claims.Iss != "https://accounts.google.com" && claims.Iss != "accounts.google.com") ||
		claims.Nonce != expectedNonce || claims.Exp <= s.now().Unix() ||
		claims.Iat <= s.now().Add(-time.Hour).Unix() || claims.Iat > s.now().Add(2*time.Minute).Unix() {
		return "", errors.New("Google ID token claims failed validation")
	}
	var audience string
	if json.Unmarshal(claims.Aud, &audience) == nil {
		if audience != s.config.GoogleClientID ||
			(claims.Azp != "" && claims.Azp != s.config.GoogleClientID) {
			return "", errors.New("Google ID token audience mismatch")
		}
	} else {
		var audiences []string
		if json.Unmarshal(claims.Aud, &audiences) != nil || len(audiences) == 0 {
			return "", errors.New("Google ID token audience is invalid")
		}
		found := false
		for _, aud := range audiences {
			found = found || aud == s.config.GoogleClientID
		}
		if !found || (claims.Azp != "" && claims.Azp != s.config.GoogleClientID) ||
			(len(audiences) > 1 && claims.Azp != s.config.GoogleClientID) {
			return "", errors.New("Google ID token audience mismatch")
		}
	}
	return claims.Sub, nil
}

func (s *IdentityService) googleKeys(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	s.jwksMu.Lock()
	if len(s.jwks) > 0 && s.now().Before(s.jwksExpiry) {
		cached := s.jwks
		s.jwksMu.Unlock()
		return cached, nil
	}
	s.jwksMu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.googleapis.com/oauth2/v3/certs", nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, identityHTTPBodyLimit+1))
	if err != nil || len(body) > identityHTTPBodyLimit || resp.StatusCode != http.StatusOK {
		return nil, errors.New("Google signing keys are unavailable")
	}
	var document struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			Alg string `json:"alg"`
			Use string `json:"use"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if json.Unmarshal(body, &document) != nil || len(document.Keys) == 0 {
		return nil, errors.New("Google signing key set is invalid")
	}
	keys := make(map[string]*rsa.PublicKey, len(document.Keys))
	for _, item := range document.Keys {
		if item.Kid == "" || item.Kty != "RSA" || (item.Alg != "" && item.Alg != "RS256") || (item.Use != "" && item.Use != "sig") {
			continue
		}
		nBytes, nErr := base64.RawURLEncoding.DecodeString(item.N)
		eBytes, eErr := base64.RawURLEncoding.DecodeString(item.E)
		if nErr != nil || eErr != nil || len(nBytes) == 0 || len(eBytes) == 0 || len(eBytes) > 4 {
			continue
		}
		exponent := 0
		for _, b := range eBytes {
			exponent = exponent<<8 | int(b)
		}
		if exponent < 3 || exponent%2 == 0 {
			continue
		}
		keys[item.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: exponent}
	}
	if len(keys) == 0 {
		return nil, errors.New("Google signing key set contains no usable RSA keys")
	}
	s.jwksMu.Lock()
	s.jwks = keys
	s.jwksExpiry = s.now().Add(15 * time.Minute)
	s.jwksMu.Unlock()
	return keys, nil
}

func (s *IdentityService) exchangeFacebookCode(ctx context.Context, code string, flow *identityFlow) (string, error) {
	callback := s.publicURL + "/identity/facebook/callback"
	values := url.Values{
		"client_id": {s.config.FacebookAppID}, "client_secret": {s.config.FacebookAppSecret},
		"redirect_uri": {callback}, "code": {code},
	}
	endpoint := "https://graph.facebook.com/v27.0/oauth/access_token?" + values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, identityHTTPBodyLimit+1))
	if err != nil || len(body) > identityHTTPBodyLimit || resp.StatusCode != http.StatusOK {
		return "", errors.New("Facebook token exchange failed")
	}
	var tokenResponse struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if json.Unmarshal(body, &tokenResponse) != nil || tokenResponse.AccessToken == "" ||
		tokenResponse.ExpiresIn <= 0 || tokenResponse.ExpiresIn > 90*24*60*60 {
		return "", errors.New("Facebook token response is invalid")
	}
	return s.verifyFacebookAccessToken(ctx, tokenResponse.AccessToken)
}


func (s *IdentityService) verifyFacebookAccessToken(ctx context.Context, token string) (string, error) {
	appAccessToken := s.config.FacebookAppID + "|" + s.config.FacebookAppSecret
	debugURL := "https://graph.facebook.com/v27.0/debug_token?" + url.Values{
		"input_token": {token}, "access_token": {appAccessToken},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, debugURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, identityHTTPBodyLimit+1))
	resp.Body.Close()
	if err != nil || len(body) > identityHTTPBodyLimit || resp.StatusCode != http.StatusOK {
		return "", errors.New("Facebook access token could not be validated")
	}
	var debug struct {
		Data struct {
			AppID     string `json:"app_id"`
			UserID    string `json:"user_id"`
			Type      string `json:"type"`
			IsValid   bool   `json:"is_valid"`
			ExpiresAt int64  `json:"expires_at"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &debug) != nil || !debug.Data.IsValid ||
		debug.Data.AppID != s.config.FacebookAppID || debug.Data.UserID == "" ||
		debug.Data.Type != "USER" || debug.Data.ExpiresAt <= s.now().Unix() {
		return "", errors.New("Facebook access token metadata failed validation")
	}
	proof := hmac.New(sha256.New, []byte(s.config.FacebookAppSecret))
	_, _ = proof.Write([]byte(token))
	proofHex := hex.EncodeToString(proof.Sum(nil))
	meURL := "https://graph.facebook.com/v27.0/me?" + url.Values{
		"fields": {"id"}, "access_token": {token}, "appsecret_proof": {proofHex},
	}.Encode()
	meReq, err := http.NewRequestWithContext(ctx, http.MethodGet, meURL, nil)
	if err != nil {
		return "", err
	}
	meResp, err := s.client.Do(meReq)
	if err != nil {
		return "", err
	}
	defer meResp.Body.Close()
	meBody, err := io.ReadAll(io.LimitReader(meResp.Body, identityHTTPBodyLimit+1))
	if err != nil || len(meBody) > identityHTTPBodyLimit || meResp.StatusCode != http.StatusOK {
		return "", errors.New("Facebook account subject could not be verified")
	}
	var me struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(meBody, &me) != nil || me.ID == "" || me.ID != debug.Data.UserID {
		return "", errors.New("Facebook account subject did not match the validated token")
	}
	return me.ID, nil
}

func (s *Server) identityCreate(w http.ResponseWriter, r *http.Request) {
	site := r.PathValue("site")
	body, ok := s.readBody(w, r)
	if !ok {
		return
	}
	if !s.authenticateSite(r, site, body) {
		http.Error(w, "unauthorized site request", http.StatusUnauthorized)
		return
	}
	var request identityCreateRequest
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "invalid identity request", http.StatusBadRequest)
		return
	}
	response, err := s.identity.create(r.Context(), site, request)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusCreated, response)
}

func (s *Server) identityStatus(w http.ResponseWriter, r *http.Request) {
	site, id := r.PathValue("site"), r.PathValue("id")
	if !s.authenticateSite(r, site, nil) {
		http.Error(w, "unauthorized site request", http.StatusUnauthorized)
		return
	}
	flow, err := s.identity.getFlow(id)
	if err != nil || flow.SiteID != site {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, s.identity.result(flow))
}

func (s *Server) identitySMSCheck(w http.ResponseWriter, r *http.Request) {
	site, id := r.PathValue("site"), r.PathValue("id")
	body, ok := s.readBody(w, r)
	if !ok {
		return
	}
	if !s.authenticateSite(r, site, body) {
		http.Error(w, "unauthorized site request", http.StatusUnauthorized)
		return
	}
	var request identityCheckRequest
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "invalid SMS verification request", http.StatusBadRequest)
		return
	}
	response, err := s.identity.checkSMS(r.Context(), site, id, request.Code)
	if err != nil {
		http.Error(w, "SMS verification could not be completed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) identityReturnPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	_, _ = io.WriteString(w, "<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>Identity verification</title><body style=\"font-family:system-ui;max-width:34rem;margin:10vh auto;padding:1rem\"><h1>Identity verification complete</h1><p>Return to the OpenLink sign-in page. It will check the verification result with the secure broker.</p><script>try{if(window.opener){window.opener.postMessage({type:'openlink-identity-return'},window.location.origin);window.close();}}catch(e){}</script></body></html>")
}

func (s *Server) identityGoogleCallback(w http.ResponseWriter, r *http.Request) {
	s.identity.googleCallback(w, r)
}

func (s *Server) identityFacebookCallback(w http.ResponseWriter, r *http.Request) {
	s.identity.facebookCallback(w, r)
}

func (s *IdentityService) callbackError(w http.ResponseWriter, r *http.Request, provider string, flow *identityFlow, err error) {
	s.failOAuth(flow.State)
	http.Error(w, provider+" identity verification failed", http.StatusBadRequest)
}
