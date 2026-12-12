package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// BKash implements the v1.2.0-beta Tokenized Checkout without-agreement flow
// (mode 0011). It is distinct from the separate Tokenized Checkout v2 product,
// which requires an Agreement ID. Credentials and access tokens stay on the broker.
type BKash struct {
	baseURL   string
	username  string
	password  string
	appKey    string
	appSecret string
	client    *http.Client

	tokenMu      sync.Mutex
	idToken      string
	refreshToken string
	tokenExpiry  time.Time
}

type bkashTokenResponse struct {
	IDToken       string `json:"id_token"`
	RefreshToken  string `json:"refresh_token"`
	ExpiresIn     int64  `json:"expires_in"`
	StatusCode    string `json:"statusCode"`
	StatusMessage string `json:"statusMessage"`
	ErrorCode     string `json:"errorCode"`
	ErrorMessage  string `json:"errorMessage"`
}

type bkashAPIResponse struct {
	StatusCode            string `json:"statusCode"`
	StatusMessage         string `json:"statusMessage"`
	ErrorCode              string `json:"errorCode"`
	ErrorMessage           string `json:"errorMessage"`
	PaymentID              string `json:"paymentID"`
	BKashURL               string `json:"bkashURL"`
	MerchantInvoiceNumber  string `json:"merchantInvoiceNumber"`
	Amount                 string `json:"amount"`
	Currency               string `json:"currency"`
	TransactionStatus      string `json:"transactionStatus"`
	TrxID                  string `json:"trxID"`
	RefundTrxID            string `json:"refundTrxID"`
	OriginalTrxID          string `json:"originalTrxID"`
}

func NewBKashFromEnv() (*BKash, error) {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("BKASH_MODE")))
	if mode == "" || mode == "disabled" {
		return nil, nil
	}
	return NewBKash(
		mode,
		strings.TrimSpace(os.Getenv("BKASH_USERNAME")),
		strings.TrimSpace(os.Getenv("BKASH_PASSWORD")),
		strings.TrimSpace(os.Getenv("BKASH_APP_KEY")),
		strings.TrimSpace(os.Getenv("BKASH_APP_SECRET")),
	)
}

// NewBKash constructs an adapter from decrypted broker-side credentials.
func NewBKash(mode, username, password, appKey, appSecret string) (*BKash, error) {
	var baseURL string
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "sandbox":
		baseURL = "https://tokenized.sandbox.bka.sh/v1.2.0-beta/tokenized/checkout"
	case "live":
		baseURL = "https://tokenized.pay.bka.sh/v1.2.0-beta/tokenized/checkout"
	default:
		return nil, errors.New("bKash mode must be sandbox or live")
	}
	if strings.TrimSpace(username) == "" || strings.TrimSpace(password) == "" ||
		strings.TrimSpace(appKey) == "" || strings.TrimSpace(appSecret) == "" {
		return nil, errors.New("bKash merchant API credentials are incomplete")
	}
	client := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &BKash{
		baseURL: baseURL, username: username, password: password,
		appKey: appKey, appSecret: appSecret, client: client,
	}, nil
}

// TestCredentials requests an API access token but does not create a payment.
func (c *BKash) TestCredentials(ctx context.Context) error {
	token, err := c.accessToken(ctx)
	if err != nil || token == "" {
		return errors.New("bKash credential check failed")
	}
	return nil
}

func (c *BKash) requestToken(ctx context.Context, path string, body map[string]string) (bkashTokenResponse, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return bkashTokenResponse{}, errors.New("could not encode bKash token request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/"+path, bytes.NewReader(encoded))
	if err != nil {
		return bkashTokenResponse{}, errors.New("could not create bKash token request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("username", c.username)
	req.Header.Set("password", c.password)
	resp, err := c.client.Do(req)
	if err != nil {
		return bkashTokenResponse{}, errors.New("bKash token request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return bkashTokenResponse{}, fmt.Errorf("bKash token API returned HTTP %d", resp.StatusCode)
	}
	var result bkashTokenResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&result); err != nil {
		return bkashTokenResponse{}, errors.New("bKash token API returned an invalid response")
	}
	if result.IDToken == "" || result.ExpiresIn <= 0 || result.ErrorCode != "" {
		return bkashTokenResponse{}, errors.New("bKash token response did not contain a valid access token")
	}
	return result, nil
}

func (c *BKash) accessToken(ctx context.Context) (string, error) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if c.idToken != "" && time.Now().Add(45*time.Second).Before(c.tokenExpiry) {
		return c.idToken, nil
	}
	if c.refreshToken != "" {
		result, err := c.requestToken(ctx, "token/refresh", map[string]string{
			"app_key": c.appKey, "app_secret": c.appSecret, "refresh_token": c.refreshToken,
		})
		if err == nil {
			c.idToken = result.IDToken
			c.refreshToken = result.RefreshToken
			c.tokenExpiry = time.Now().Add(time.Duration(result.ExpiresIn) * time.Second)
			return c.idToken, nil
		}
	}
	result, err := c.requestToken(ctx, "token/grant", map[string]string{
		"app_key": c.appKey, "app_secret": c.appSecret,
	})
	if err != nil {
		return "", err
	}
	c.idToken = result.IDToken
	c.refreshToken = result.RefreshToken
	c.tokenExpiry = time.Now().Add(time.Duration(result.ExpiresIn) * time.Second)
	return c.idToken, nil
}

func (c *BKash) requestJSON(ctx context.Context, method, endpoint string, body any) (bkashAPIResponse, error) {
	var encoded []byte
	var err error
	if body != nil {
		encoded, err = json.Marshal(body)
		if err != nil {
			return bkashAPIResponse{}, errors.New("could not encode bKash request")
		}
	}
	token, err := c.accessToken(ctx)
	if err != nil {
		return bkashAPIResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return bkashAPIResponse{}, errors.New("could not create bKash API request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("authorization", token)
	req.Header.Set("x-app-key", c.appKey)
	resp, err := c.client.Do(req)
	if err != nil {
		return bkashAPIResponse{}, errors.New("bKash API request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return bkashAPIResponse{}, fmt.Errorf("bKash API returned HTTP %d", resp.StatusCode)
	}
	var result bkashAPIResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&result); err != nil {
		return bkashAPIResponse{}, errors.New("bKash API returned an invalid response")
	}
	if result.ErrorCode != "" || (result.StatusCode != "" && result.StatusCode != "0000") {
		return bkashAPIResponse{}, fmt.Errorf("bKash API rejected the request (code %s)", safeLogToken(result.ErrorCode+result.StatusCode))
	}
	return result, nil
}

func validBKashCheckoutURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "bka.sh" || strings.HasSuffix(host, ".bka.sh")
}

func (c *BKash) CreateSession(ctx context.Context, order Order, customer Customer, token string) (ProviderSession, error) {
	_ = customer
	_ = token
	if order.Provider != "bkash" || order.AmountMinor < minAmountMinor || order.AmountMinor > maxAmountMinor ||
		order.Currency != "BDT" || order.TransactionID == "" {
		return ProviderSession{}, errors.New("invalid order for bKash")
	}
	callbackBase := strings.TrimRight(cPublicURL(ctx), "/")
	if !strings.HasPrefix(callbackBase, "https://") {
		return ProviderSession{}, errors.New("bKash callback requires the public HTTPS broker URL")
	}
	result, err := c.requestJSON(ctx, http.MethodPost, c.baseURL+"/create", map[string]string{
		"mode": "0011", // bKash checkout URL without creating a customer agreement.
		"payerReference": order.TransactionID,
		"callbackURL": callbackBase+"/return/"+url.PathEscape(token),
		"agreementID": "",
		"amount": amountString(order.AmountMinor),
		"currency": "BDT",
		"intent": "sale",
		"merchantInvoiceNumber": order.TransactionID,
	})
	if err != nil {
		return ProviderSession{}, err
	}
	if result.StatusMessage != "" && !strings.EqualFold(result.StatusMessage, "Successful") {
		return ProviderSession{}, errors.New("bKash did not accept the checkout request")
	}
	if result.PaymentID == "" || len(result.PaymentID) > 80 || !isToken(result.PaymentID) || !validBKashCheckoutURL(result.BKashURL) {
		return ProviderSession{}, errors.New("bKash returned an invalid payment ID or hosted checkout URL")
	}
	if result.MerchantInvoiceNumber != "" && result.MerchantInvoiceNumber != order.TransactionID {
		return ProviderSession{}, errors.New("bKash returned a different merchant invoice number")
	}
	return ProviderSession{SessionKey: result.PaymentID, GatewayURL: result.BKashURL}, nil
}

func mapBKashValidation(result bkashAPIResponse, paymentID, expectedInvoice string) (ProviderValidation, error) {
	if result.PaymentID != paymentID || paymentID == "" {
		return ProviderValidation{}, errors.New("bKash payment ID does not match the order")
	}
	if result.MerchantInvoiceNumber != expectedInvoice || expectedInvoice == "" {
		return ProviderValidation{}, errors.New("bKash merchant invoice does not match the order")
	}
	if result.Currency != "BDT" {
		return ProviderValidation{}, errors.New("bKash payment currency is not BDT")
	}
	amount, err := parseBDTMinor(result.Amount)
	if err != nil {
		return ProviderValidation{}, err
	}
	status := strings.ToLower(strings.TrimSpace(result.TransactionStatus))
	switch status {
	case "completed":
		if result.TrxID == "" || !isToken(result.TrxID) {
			return ProviderValidation{}, errors.New("bKash completed payment omitted its transaction ID")
		}
		return ProviderValidation{
			Provider: "bkash", ValID: paymentID, TranID: expectedInvoice, BankTransactionID: result.TrxID,
			AmountMinor: amount, Currency: "BDT", Status: "VALID", RiskLevel: "0",
		}, nil
	case "initiated", "pending":
		return ProviderValidation{
			Provider: "bkash", ValID: paymentID, TranID: expectedInvoice,
			AmountMinor: amount, Currency: "BDT", Status: "PENDING", RiskLevel: "0",
		}, nil
	case "failed", "declined", "expired", "cancelled", "canceled":
		return ProviderValidation{
			Provider: "bkash", ValID: paymentID, TranID: expectedInvoice,
			AmountMinor: amount, Currency: "BDT", Status: "FAILED", RiskLevel: "0",
		}, nil
	default:
		return ProviderValidation{}, fmt.Errorf("bKash returned an unsupported transaction status %q", safeLogToken(result.TransactionStatus))
	}
}

func (c *BKash) executePayment(ctx context.Context, paymentID string) error {
	if paymentID == "" || len(paymentID) > 80 || !isToken(paymentID) {
		return errors.New("invalid bKash payment ID")
	}
	result, err := c.requestJSON(ctx, http.MethodPost, c.baseURL+"/execute", map[string]string{"paymentID": paymentID})
	if err != nil {
		return err
	}
	if result.StatusMessage != "" && !strings.EqualFold(result.StatusMessage, "Successful") {
		return errors.New("bKash did not confirm payment execution")
	}
	return nil
}

func (c *BKash) queryPayment(ctx context.Context, paymentID, expectedInvoice string) (ProviderValidation, bool, error) {
	if paymentID == "" || len(paymentID) > 80 || !isToken(paymentID) {
		return ProviderValidation{}, false, errors.New("invalid bKash payment ID")
	}
	result, err := c.requestJSON(ctx, http.MethodPost, c.baseURL+"/payment/status", map[string]string{"paymentID": paymentID})
	if err != nil {
		return ProviderValidation{}, false, err
	}
	if result.TransactionStatus == "" {
		return ProviderValidation{}, false, errors.New("bKash payment query omitted transaction status")
	}
	validation, err := mapBKashValidation(result, paymentID, expectedInvoice)
	if err != nil {
		return ProviderValidation{}, false, err
	}
	return validation, true, nil
}

func (c *BKash) ValidateTransaction(ctx context.Context, paymentID string) (ProviderValidation, error) {
	_ = ctx
	_ = paymentID
	return ProviderValidation{}, errors.New("bKash validation requires the stored merchant order reference")
}

func (c *BKash) QueryTransaction(ctx context.Context, paymentID string) (ProviderValidation, bool, error) {
	_ = ctx
	_ = paymentID
	return ProviderValidation{}, false, errors.New("bKash query requires the stored order and payment ID")
}

func (c *BKash) QueryOrder(ctx context.Context, order Order) (ProviderValidation, bool, error) {
	if order.Provider != "bkash" || order.SessionKey == "" {
		return ProviderValidation{}, false, errors.New("bKash order is missing its payment ID")
	}
	return c.queryPayment(ctx, order.SessionKey, order.TransactionID)
}

func (c *BKash) VerifyReturn(ctx context.Context, order Order) (ProviderValidation, bool, error) {
	if order.Provider != "bkash" || order.SessionKey == "" {
		return ProviderValidation{}, false, errors.New("bKash order is missing its payment ID")
	}
	// A timeout is reconciled by querying the same provider payment ID.
	_ = c.executePayment(ctx, order.SessionKey)
	return c.queryPayment(ctx, order.SessionKey, order.TransactionID)
}

func (c *BKash) StartRefund(ctx context.Context, order Order, refundTransID string, amountMinor int64, remarks string) (RefundStartResult, error) {
	_ = refundTransID // bKash's refund API identifies a refund by its provider-issued refundTrxID.
	if order.Provider != "bkash" || order.Status != "verified" || order.SessionKey == "" ||
		order.BankTransactionID == "" || amountMinor != order.AmountMinor || strings.TrimSpace(remarks) == "" {
		return RefundStartResult{}, errors.New("invalid or non-full bKash refund request")
	}
	result, err := c.requestJSON(ctx, http.MethodPost, c.baseURL+"/payment/refund", map[string]string{
		"amount": amountString(amountMinor), "paymentID": order.SessionKey,
		"trxID": order.BankTransactionID, "sku": order.ID, "reason": remarks,
	})
	if err != nil {
		return RefundStartResult{}, err
	}
	if result.OriginalTrxID != order.BankTransactionID || result.Currency != "BDT" ||
		result.RefundTrxID == "" || !isToken(result.RefundTrxID) {
		return RefundStartResult{}, errors.New("bKash refund response does not match the original transaction")
	}
	refundAmount, err := parseBDTMinor(result.Amount)
	if err != nil || refundAmount != order.AmountMinor {
		return RefundStartResult{}, errors.New("bKash refund response amount does not match the full order amount")
	}
	status := ""
	switch strings.ToLower(strings.TrimSpace(result.TransactionStatus)) {
	case "completed":
		status = "success"
	case "initiated", "pending", "processing":
		status = "processing"
	case "failed", "cancelled", "canceled":
		status = "failed"
	default:
		return RefundStartResult{}, fmt.Errorf("bKash returned an unsupported refund status %q", safeLogToken(result.TransactionStatus))
	}
	return RefundStartResult{Status: status, RefundRefID: result.RefundTrxID, BankTransactionID: order.BankTransactionID}, nil
}

func (c *BKash) QueryRefund(ctx context.Context, refundRefID string) (RefundStatusResult, error) {
	_ = ctx
	_ = refundRefID
	return RefundStatusResult{}, errors.New("bKash refund status requires the original payment and transaction IDs")
}

func (c *BKash) QueryRefundForOrder(ctx context.Context, order Order) (RefundStatusResult, error) {
	if order.Provider != "bkash" || order.SessionKey == "" || order.BankTransactionID == "" || order.RefundRefID == "" {
		return RefundStatusResult{}, errors.New("bKash order is missing its refund references")
	}
	result, err := c.requestJSON(ctx, http.MethodPost, c.baseURL+"/payment/refund", map[string]string{
		"paymentID": order.SessionKey, "trxID": order.BankTransactionID,
	})
	if err != nil {
		return RefundStatusResult{}, err
	}
	if result.OriginalTrxID != order.BankTransactionID ||
		result.RefundTrxID != order.RefundRefID || result.Currency != "BDT" {
		return RefundStatusResult{}, errors.New("bKash refund query does not match the stored refund transaction")
	}
	refundAmount, err := parseBDTMinor(result.Amount)
	if err != nil || refundAmount != order.AmountMinor {
		return RefundStatusResult{}, errors.New("bKash refund query amount does not match the full order amount")
	}
	status := ""
	switch strings.ToLower(strings.TrimSpace(result.TransactionStatus)) {
	case "completed":
		status = "refunded"
	case "initiated", "pending", "processing":
		status = "processing"
	case "failed", "cancelled", "canceled":
		status = "cancelled"
	default:
		return RefundStatusResult{}, fmt.Errorf("bKash returned an unsupported refund query status %q", safeLogToken(result.TransactionStatus))
	}
	return RefundStatusResult{
		Status: status, RefundRefID: order.RefundRefID,
		TransactionID: order.TransactionID, BankTransactionID: order.BankTransactionID,
	}, nil
}
