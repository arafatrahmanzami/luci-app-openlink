package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type identityTestRoundTripper func(*http.Request) (*http.Response, error)

func (f identityTestRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func identityTestResponse(req *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

func newIdentityTestService(t *testing.T) *IdentityService {
	t.Helper()
	key := []byte(strings.Repeat("k", 32))
	service, err := NewIdentityService(
		"https://pay.example.test",
		map[string][]byte{"site-a": key},
		map[string]string{"site-a": "https://portal.example.test/payment/return"},
		IdentityProviderConfig{
			GoogleClientID: "google-client-id",
			GoogleClientSecret: "google-client-secret",
			FacebookAppID: "facebook-app-id",
			FacebookAppSecret: "facebook-app-secret",
			TwilioAPIKey: "SK-test-key",
			TwilioAPISecret: "twilio-test-secret",
			TwilioVerifyServiceSID: "VA-test-service",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func TestNormalizeIdentityPhoneE164(t *testing.T) {
	valid := []string{"+8801712345678", "+12025550123", "+447700900123"}
	for _, value := range valid {
		got, err := normalizeIdentityPhone(value)
		if err != nil || got != value {
			t.Errorf("normalizeIdentityPhone(%q) = %q, %v", value, got, err)
		}
	}
	invalid := []string{"01712345678", "+880 1712345678", "+880-1712345678", "+0123456789", "+12", ""}
	for _, value := range invalid {
		if _, err := normalizeIdentityPhone(value); err == nil {
			t.Errorf("normalizeIdentityPhone(%q) unexpectedly succeeded", value)
		}
	}
}

func TestNewIdentityServiceRequiresHTTPSAndValidSiteKey(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	returnURLs := map[string]string{"site-a": "https://portal.example.test/portal"}
	if _, err := NewIdentityService("http://pay.example.test", map[string][]byte{"site-a": key}, returnURLs, IdentityProviderConfig{}); err == nil {
		t.Fatal("HTTP public broker URL was accepted")
	}
	if _, err := NewIdentityService("https://pay.example.test", map[string][]byte{"site-a": []byte("short")}, returnURLs, IdentityProviderConfig{}); err == nil {
		t.Fatal("short per-site HMAC key was accepted")
	}
	if _, err := NewIdentityService("https://pay.example.test", map[string][]byte{"site-a": key}, map[string]string{"site-a": "https://portal.example.test/portal?next=evil"}, IdentityProviderConfig{}); err == nil {
		t.Fatal("return URL with a query string was accepted")
	}
}

func TestIdentityAuthorizationURLsUseLeastPrivilegeScopes(t *testing.T) {
	service := newIdentityTestService(t)
	flow := &identityFlow{State: "state-value", Nonce: "nonce-value"}
	flow.Factor = "google"
	googleURL, err := service.authorizationURL(flow)
	if err != nil {
		t.Fatal(err)
	}
	google, err := url.Parse(googleURL)
	if err != nil {
		t.Fatal(err)
	}
	if google.Host != "accounts.google.com" || google.Query().Get("scope") != "openid" ||
		google.Query().Get("state") != flow.State || google.Query().Get("nonce") != flow.Nonce {
		t.Fatalf("Google authorization URL did not use the expected minimal scope/state/nonce: %s", googleURL)
	}

	flow.Factor = "facebook"
	facebookURL, err := service.authorizationURL(flow)
	if err != nil {
		t.Fatal(err)
	}
	facebook, err := url.Parse(facebookURL)
	if err != nil {
		t.Fatal(err)
	}
	if facebook.Host != "www.facebook.com" || facebook.Query().Get("scope") != "public_profile" ||
		facebook.Query().Get("state") != flow.State {
		t.Fatalf("Facebook authorization URL did not use public_profile and state: %s", facebookURL)
	}
}

func TestIdentitySubjectHashIsScopedBySiteAndFactor(t *testing.T) {
	service := newIdentityTestService(t)
	a, err := service.subjectHash("site-a", "google", "account-subject")
	if err != nil {
		t.Fatal(err)
	}
	again, err := service.subjectHash("site-a", "google", "account-subject")
	if err != nil {
		t.Fatal(err)
	}
	otherFactor, err := service.subjectHash("site-a", "facebook", "account-subject")
	if err != nil {
		t.Fatal(err)
	}
	if a != again {
		t.Fatal("same site/factor/subject did not produce a stable digest")
	}
	if a == otherFactor {
		t.Fatal("Google and Facebook identities shared a digest")
	}
}

func TestOAuthStateIsSingleUse(t *testing.T) {
	service := newIdentityTestService(t)
	service.flows["flow-id"] = &identityFlow{
		ID: "flow-id", State: "state-once", Nonce: "nonce-once",
		SiteID: "site-a", Factor: "google", Status: "pending",
		ExpiresAt: time.Now().Add(5 * time.Minute),
	}
	service.stateIndex["state-once"] = "flow-id"
	completed, err := service.completeOAuth("state-once", "google-subject")
	if err != nil {
		t.Fatal(err)
	}
	if completed.Status != "verified" || len(completed.SubjectHash) != 64 {
		t.Fatalf("unexpected completed OAuth flow: %#v", completed)
	}
	if _, err := hex.DecodeString(completed.SubjectHash); err != nil {
		t.Fatalf("OAuth subject digest is not hexadecimal: %v", err)
	}
	if _, err := service.completeOAuth("state-once", "google-subject"); err == nil {
		t.Fatal("OAuth state was accepted a second time")
	}
}

func makeGoogleTestIDToken(t *testing.T, key *rsa.PrivateKey, claims map[string]interface{}) string {
	t.Helper()
	headerJSON, err := json.Marshal(map[string]string{"alg": "RS256", "kid": "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	payloadJSON, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	header := base64.RawURLEncoding.EncodeToString(headerJSON)
	payload := base64.RawURLEncoding.EncodeToString(payloadJSON)
	input := header + "." + payload
	digest := sha256.Sum256([]byte(input))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func TestGoogleIDTokenSignatureAndClaims(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	service := newIdentityTestService(t)
	service.jwks = map[string]*rsa.PublicKey{"test-key": &privateKey.PublicKey}
	service.jwksExpiry = time.Now().Add(time.Hour)
	now := time.Now()
	claims := map[string]interface{}{
		"iss": "https://accounts.google.com",
		"sub": "verified-google-sub",
		"aud": "google-client-id",
		"exp": now.Add(5 * time.Minute).Unix(),
		"iat": now.Unix(),
		"nonce": "expected-nonce",
	}
	token := makeGoogleTestIDToken(t, privateKey, claims)
	subject, err := service.verifyGoogleIDToken(context.Background(), token, "expected-nonce")
	if err != nil || subject != "verified-google-sub" {
		t.Fatalf("valid Google ID token failed: subject=%q err=%v", subject, err)
	}

	wrongNonce := make(map[string]interface{}, len(claims))
	for k, v := range claims { wrongNonce[k] = v }
	wrongNonce["nonce"] = "different-nonce"
	if _, err := service.verifyGoogleIDToken(context.Background(), makeGoogleTestIDToken(t, privateKey, wrongNonce), "expected-nonce"); err == nil {
		t.Fatal("Google ID token with the wrong nonce was accepted")
	}

	wrongAudience := make(map[string]interface{}, len(claims))
	for k, v := range claims { wrongAudience[k] = v }
	wrongAudience["aud"] = "another-client"
	if _, err := service.verifyGoogleIDToken(context.Background(), makeGoogleTestIDToken(t, privateKey, wrongAudience), "expected-nonce"); err == nil {
		t.Fatal("Google ID token with the wrong audience was accepted")
	}

	expired := make(map[string]interface{}, len(claims))
	for k, v := range claims { expired[k] = v }
	expired["exp"] = now.Add(-time.Minute).Unix()
	if _, err := service.verifyGoogleIDToken(context.Background(), makeGoogleTestIDToken(t, privateKey, expired), "expected-nonce"); err == nil {
		t.Fatal("expired Google ID token was accepted")
	}
}

func TestFacebookAccessTokenMustMatchAppAndUser(t *testing.T) {
	service := newIdentityTestService(t)
	service.client = &http.Client{Transport: identityTestRoundTripper(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/v27.0/debug_token":
			q := req.URL.Query()
			if q.Get("input_token") != "user-access-token" || q.Get("access_token") != "facebook-app-id|facebook-app-secret" {
				return identityTestResponse(req, http.StatusBadRequest, `{}`), nil
			}
			body := fmt.Sprintf(`{"data":{"app_id":"facebook-app-id","user_id":"fb-user-123","type":"USER","is_valid":true,"expires_at":%d}}`, time.Now().Add(time.Hour).Unix())
			return identityTestResponse(req, http.StatusOK, body), nil
		case "/v27.0/me":
			q := req.URL.Query()
			if q.Get("fields") != "id" || q.Get("access_token") != "user-access-token" || q.Get("appsecret_proof") == "" {
				return identityTestResponse(req, http.StatusBadRequest, `{}`), nil
			}
			return identityTestResponse(req, http.StatusOK, `{"id":"fb-user-123"}`), nil
		default:
			return identityTestResponse(req, http.StatusNotFound, `{}`), nil
		}
	})}
	subject, err := service.verifyFacebookAccessToken(context.Background(), "user-access-token")
	if err != nil || subject != "fb-user-123" {
		t.Fatalf("valid Facebook account token failed: subject=%q err=%v", subject, err)
	}
}

func TestSMSOTPStopsAfterFiveRejectedCodes(t *testing.T) {
	service := newIdentityTestService(t)
	requests := 0
	service.client = &http.Client{Transport: identityTestRoundTripper(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.URL.Host != "verify.twilio.com" || req.URL.Path != "/v2/Services/VA-test-service/VerificationCheck" {
			return nil, fmt.Errorf("unexpected Twilio request: %s", req.URL.String())
		}
		if req.Header.Get("Authorization") == "" {
			return nil, fmt.Errorf("Twilio request is missing HTTP Basic authentication")
		}
		return identityTestResponse(req, http.StatusOK, `{"status":"pending"}`), nil
	})}
	service.flows["sms-flow"] = &identityFlow{
		ID: "sms-flow", SiteID: "site-a", Factor: "sms",
		Phone: "+8801712345678", Status: "pending",
		ExpiresAt: time.Now().Add(5 * time.Minute),
	}

	for i := 0; i < identityMaxCodeAttempts; i++ {
		if _, err := service.checkSMS(context.Background(), "site-a", "sms-flow", "123456"); err == nil {
			t.Fatalf("rejected OTP attempt %d unexpectedly succeeded", i+1)
		}
	}
	flow, err := service.getFlow("sms-flow")
	if err != nil {
		t.Fatal(err)
	}
	if flow.Status != "failed" || flow.Phone != "" {
		t.Fatalf("exhausted OTP flow was not failed and scrubbed: status=%q phone=%q", flow.Status, flow.Phone)
	}
	if requests != identityMaxCodeAttempts {
		t.Fatalf("Twilio was called %d times, want exactly %d", requests, identityMaxCodeAttempts)
	}
	if _, err := service.checkSMS(context.Background(), "site-a", "sms-flow", "123456"); err == nil {
		t.Fatal("OTP check succeeded after the flow was exhausted")
	}
	if requests != identityMaxCodeAttempts {
		t.Fatalf("Twilio was called after the OTP flow was failed: requests=%d", requests)
	}
}

func TestSMSOTPApprovalReturnsOnlyKeyedDigest(t *testing.T) {
	service := newIdentityTestService(t)
	service.client = &http.Client{Transport: identityTestRoundTripper(func(req *http.Request) (*http.Response, error) {
		return identityTestResponse(req, http.StatusOK, `{"status":"approved"}`), nil
	})}
	service.flows["sms-flow"] = &identityFlow{
		ID: "sms-flow", SiteID: "site-a", Factor: "sms",
		Phone: "+8801712345678", Status: "pending",
		ExpiresAt: time.Now().Add(5 * time.Minute),
	}
	result, err := service.checkSMS(context.Background(), "site-a", "sms-flow", "123456")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "verified" || len(result.SubjectHash) != 64 {
		t.Fatalf("SMS verification returned a malformed subject digest: %#v", result)
	}
	if _, err := hex.DecodeString(result.SubjectHash); err != nil {
		t.Fatalf("SMS verification returned a non-hex subject digest: %v", err)
	}
	if strings.Contains(fmt.Sprintf("%#v", result), "+8801712345678") {
		t.Fatal("SMS phone number was returned to the router")
	}
	flow, err := service.getFlow("sms-flow")
	if err != nil {
		t.Fatal(err)
	}
	if flow.Phone != "" {
		t.Fatal("verified flow retained its transient phone number")
	}
}
