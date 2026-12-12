package main

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
)

type brokerIdentityFlow struct {
	FlowID           string    `json:"flow_id"`
	Factor           string    `json:"factor"`
	Status           string    `json:"status"`
	AuthorizationURL string    `json:"authorization_url,omitempty"`
	SubjectHash      string    `json:"subject_hash,omitempty"`
	ExpiresAt        time.Time `json:"expires_at"`
}

type brokerIdentityCreateRequest struct {
	Factor   string `json:"factor"`
	Phone    string `json:"phone,omitempty"`
	ClientIP string `json:"client_ip"`
}

type brokerIdentityCheckRequest struct {
	Code string `json:"code"`
}

func validBrokerIdentityFlowID(value string) bool {
	if len(value) != 32 {
		return false
	}
	for _, ch := range value {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func validBrokerIdentitySubjectHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, ch := range value {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}
	return true
}

func (c *paymentBrokerClient) createIdentityFlow(ctx context.Context, factor, phone, clientIP string) (brokerIdentityFlow, error) {
	var response brokerIdentityFlow
	if c == nil || !validPaymentToken(c.siteID, 2, 64) {
		return response, errors.New("hosted identity broker is not configured")
	}
	switch factor {
	case "sms", "google", "facebook":
	default:
		return response, errors.New("unsupported identity verification factor")
	}
	body, err := json.Marshal(brokerIdentityCreateRequest{Factor: factor, Phone: phone, ClientIP: clientIP})
	if err != nil {
		return response, errors.New("could not encode identity verification request")
	}
	defer zeroPaymentBrokerBytes(body)
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/identity/flows"
	if err := c.signedRequest(ctx, http.MethodPost, path, body, &response); err != nil {
		return brokerIdentityFlow{}, err
	}
	if !validBrokerIdentityFlowID(response.FlowID) || response.Factor != factor ||
		response.Status != "pending" || response.ExpiresAt.IsZero() {
		return brokerIdentityFlow{}, errors.New("hosted broker returned an invalid identity flow")
	}
	if factor == "sms" && response.AuthorizationURL != "" {
		return brokerIdentityFlow{}, errors.New("hosted broker returned an unexpected SMS authorization URL")
	}
	if factor != "sms" && !validIdentityAuthorizationURL(factor, response.AuthorizationURL) {
		return brokerIdentityFlow{}, errors.New("hosted broker returned an invalid identity authorization URL")
	}
	return response, nil
}

func validIdentityAuthorizationURL(factor, value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" {
		return false
	}
	switch factor {
	case "google":
		return u.Host == "accounts.google.com" && u.Path == "/o/oauth2/v2/auth"
	case "facebook":
		return u.Host == "www.facebook.com" && strings.HasPrefix(u.Path, "/v27.0/dialog/oauth")
	default:
		return false
	}
}

func (c *paymentBrokerClient) checkIdentitySMS(ctx context.Context, flowID, code string) (brokerIdentityFlow, error) {
	var response brokerIdentityFlow
	if c == nil || !validBrokerIdentityFlowID(flowID) {
		return response, errors.New("SMS identity flow is invalid")
	}
	body, err := json.Marshal(brokerIdentityCheckRequest{Code: code})
	if err != nil {
		return response, errors.New("could not encode SMS verification request")
	}
	defer zeroPaymentBrokerBytes(body)
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/identity/flows/" + url.PathEscape(flowID) + "/check"
	if err := c.signedRequest(ctx, http.MethodPost, path, body, &response); err != nil {
		return brokerIdentityFlow{}, err
	}
	if response.FlowID != flowID || response.Factor != "sms" || response.Status != "verified" ||
		!validBrokerIdentitySubjectHash(response.SubjectHash) {
		return brokerIdentityFlow{}, errors.New("hosted broker did not return a verified SMS identity")
	}
	return response, nil
}

func (c *paymentBrokerClient) identityFlow(ctx context.Context, flowID string) (brokerIdentityFlow, error) {
	var response brokerIdentityFlow
	if c == nil || !validBrokerIdentityFlowID(flowID) {
		return response, errors.New("identity flow is invalid")
	}
	path := "/v1/sites/" + url.PathEscape(c.siteID) + "/identity/flows/" + url.PathEscape(flowID)
	if err := c.signedRequest(ctx, http.MethodGet, path, nil, &response); err != nil {
		return brokerIdentityFlow{}, err
	}
	if response.FlowID != flowID || (response.Factor != "google" && response.Factor != "facebook" && response.Factor != "sms") ||
		(response.Status != "pending" && response.Status != "verified" && response.Status != "failed") {
		return brokerIdentityFlow{}, errors.New("hosted broker returned an invalid identity status")
	}
	if response.Status == "verified" && !validBrokerIdentitySubjectHash(response.SubjectHash) {
		return brokerIdentityFlow{}, errors.New("hosted broker returned an invalid verified identity digest")
	}
	if response.Status != "verified" && response.SubjectHash != "" {
		return brokerIdentityFlow{}, errors.New("hosted broker returned an unexpected identity digest")
	}
	return response, nil
}
