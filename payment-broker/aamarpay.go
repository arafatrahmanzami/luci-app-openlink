package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
)

type AamarPay struct {
	storeID     string
	signatureKey string
	mode        string
	baseURL     string
	client      *http.Client
}

type aamarPayCreateResponse struct {
	Result     string `json:"result"`
	PaymentURL string `json:"payment_url"`
}

type aamarPayTransaction struct {
	PGTxnID       string          `json:"pg_txnid"`
	MerchantTxnID string          `json:"mer_txnid"`
	StoreID       string          `json:"store_id"`
	MerchantID    string          `json:"merchant_id"`
	Amount        json.RawMessage `json:"amount"`
	AmountBDT     json.RawMessage `json:"amount_bdt"`
	PayStatus     string          `json:"pay_status"`
	StatusCode    string          `json:"status_code"`
	BankTxnID     string          `json:"bank_trxid"`
	PaymentType   string          `json:"payment_type"`
	Currency      string          `json:"currency"`
	RiskLevel     json.RawMessage `json:"risk_level"`
	ErrorCode     string          `json:"error_code"`
	ErrorTitle    string          `json:"error_title"`
}

func NewAamarPay(mode, storeID, signatureKey string) (*AamarPay, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	baseURL := ""
	switch mode {
	case "sandbox":
		baseURL = "https://sandbox.aamarpay.com"
	case "live":
		baseURL = "https://secure.aamarpay.com"
	default:
		return nil, errors.New("aamarPay mode must be sandbox or live")
	}
	storeID = strings.TrimSpace(storeID)
	signatureKey = strings.TrimSpace(signatureKey)
	if !validateProviderSecret(storeID, 128) || !validateProviderSecret(signatureKey, 256) {
		return nil, errors.New("aamarPay store ID and signature key are required")
	}
	return &AamarPay{
		storeID: storeID, signatureKey: signatureKey, mode: mode, baseURL: baseURL,
		client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}, nil
}

func validAamarPayCustomer(customer Customer) error {
	name := strings.TrimSpace(customer.Name)
	email := strings.TrimSpace(customer.Email)
	phone := strings.TrimSpace(customer.Phone)
	addr, err := mail.ParseAddress(email)
	if name == "" || len(name) > 100 || err != nil || addr.Address != email ||
		len(email) > 100 || len(phone) < 7 || len(phone) > 20 {
		return errors.New("aamarPay requires a valid customer name, email and phone number")
	}
	digits := 0
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			digits++
			continue
		}
		if r != '+' && r != ' ' && r != '-' && r != '(' && r != ')' {
			return errors.New("aamarPay phone number contains unsupported characters")
		}
	}
	if digits < 7 {
		return errors.New("aamarPay phone number must contain at least 7 digits")
	}
	return nil
}

func validAamarPayCheckoutURL(raw, mode string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Host == "" || parsed.Fragment != "" {
		return false
	}
	expected := "sandbox.aamarpay.com"
	if mode == "live" {
		expected = "secure.aamarpay.com"
	}
	return strings.EqualFold(parsed.Hostname(), expected) &&
		(strings.HasPrefix(parsed.EscapedPath(), "/paynow.php") || strings.HasPrefix(parsed.EscapedPath(), "/payment/"))
}

// TestCredentials performs a non-settling transaction-lookup probe. aamarPay's
// public docs do not define a separate credential-only endpoint, so this checks
// API reachability/JSON behavior; merchant credentials are actually proven by
// a successful sandbox order queried server-to-server before live activation.
func (c *AamarPay) TestCredentials(ctx context.Context) error {
	if c == nil || c.client == nil {
		return errors.New("aamarPay adapter is not initialized")
	}
	query := url.Values{}
	query.Set("request_id", "OPENLINKCREDENTIALPROBE000000")
	query.Set("store_id", c.storeID)
	query.Set("signature_key", c.signatureKey)
	query.Set("type", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/trxcheck/request.php?"+query.Encode(), nil)
	if err != nil {
		return errors.New("could not create aamarPay credential probe")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return errors.New("aamarPay transaction API is unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("aamarPay transaction API returned HTTP %d", resp.StatusCode)
	}
	var result map[string]json.RawMessage
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&result); err != nil || result == nil {
		return errors.New("aamarPay transaction API returned invalid JSON")
	}
	if raw := result["mer_txnid"]; len(raw) != 0 {
		var returned string
		_ = json.Unmarshal(raw, &returned)
		if returned == "OPENLINKCREDENTIALPROBE000000" {
			return errors.New("aamarPay credential probe unexpectedly matched a merchant transaction")
		}
	}
	return nil
}

func (c *AamarPay) CreateSession(ctx context.Context, order Order, customer Customer, token string) (ProviderSession, error) {
	if c == nil || order.Provider != "aamarpay" || order.AmountMinor < minAmountMinor ||
		order.AmountMinor > maxAmountMinor || order.Currency != "BDT" ||
		!isToken(order.TransactionID) || len(order.TransactionID) > 32 {
		return ProviderSession{}, errors.New("invalid order for aamarPay")
	}
	if err := validAamarPayCustomer(customer); err != nil {
		return ProviderSession{}, err
	}
	if len(token) < 16 || len(token) > 128 || !isToken(token) {
		return ProviderSession{}, errors.New("invalid OpenLink checkout token")
	}
	publicBase := strings.TrimRight(cPublicURL(ctx), "/")
	if !strings.HasPrefix(publicBase, "https://") {
		return ProviderSession{}, errors.New("aamarPay return URL requires the public HTTPS broker URL")
	}
	returnURL := publicBase + "/return/" + url.PathEscape(token)
	requestBody := map[string]string{
		"store_id": c.storeID,
		"signature_key": c.signatureKey,
		"tran_id": order.TransactionID,
		"amount": amountString(order.AmountMinor),
		"currency": "BDT",
		"desc": "OpenLink Wi-Fi access plan " + order.Plan,
		"cus_name": strings.TrimSpace(customer.Name),
		"cus_email": strings.TrimSpace(customer.Email),
		"cus_phone": strings.TrimSpace(customer.Phone),
		"success_url": returnURL,
		"fail_url": returnURL,
		"cancel_url": returnURL,
		"type": "json",
	}
	if strings.TrimSpace(customer.Address) != "" {
		requestBody["cus_add1"] = strings.TrimSpace(customer.Address)
	}
	if strings.TrimSpace(customer.City) != "" {
		requestBody["cus_city"] = strings.TrimSpace(customer.City)
	}
	requestJSON, err := json.Marshal(requestBody)
	if err != nil {
		return ProviderSession{}, errors.New("could not encode aamarPay checkout request")
	}
	defer zeroBytes(requestJSON)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/jsonpost.php", bytes.NewReader(requestJSON))
	if err != nil {
		return ProviderSession{}, errors.New("could not create aamarPay checkout request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return ProviderSession{}, errors.New("aamarPay checkout initiation request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return ProviderSession{}, fmt.Errorf("aamarPay checkout API returned HTTP %d", resp.StatusCode)
	}
	var result aamarPayCreateResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&result); err != nil {
		return ProviderSession{}, errors.New("aamarPay checkout API returned invalid JSON")
	}
	if !strings.EqualFold(strings.TrimSpace(result.Result), "true") ||
		!validAamarPayCheckoutURL(result.PaymentURL, c.mode) {
		return ProviderSession{}, errors.New("aamarPay returned an invalid hosted checkout URL")
	}
	return ProviderSession{SessionKey: order.TransactionID, GatewayURL: result.PaymentURL}, nil
}

func aamarPayAmount(raw json.RawMessage) (int64, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, errors.New("aamarPay response omitted the paid amount")
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		value = string(raw)
	}
	return parseBDTMinor(value)
}

func (c *AamarPay) queryTransaction(ctx context.Context, transactionID string) (aamarPayTransaction, error) {
	if c == nil || c.client == nil || transactionID == "" || len(transactionID) > 32 || !isToken(transactionID) {
		return aamarPayTransaction{}, errors.New("invalid aamarPay merchant transaction ID")
	}
	query := url.Values{}
	query.Set("request_id", transactionID)
	query.Set("store_id", c.storeID)
	query.Set("signature_key", c.signatureKey)
	query.Set("type", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/trxcheck/request.php?"+query.Encode(), nil)
	if err != nil {
		return aamarPayTransaction{}, errors.New("could not create aamarPay transaction query")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return aamarPayTransaction{}, errors.New("aamarPay transaction query failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return aamarPayTransaction{}, fmt.Errorf("aamarPay transaction query returned HTTP %d", resp.StatusCode)
	}
	var result aamarPayTransaction
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&result); err != nil {
		return aamarPayTransaction{}, errors.New("aamarPay transaction query returned invalid JSON")
	}
	return result, nil
}

func (c *AamarPay) validationFromTransaction(result aamarPayTransaction, order Order) (ProviderValidation, bool, error) {
	if result.MerchantTxnID != order.TransactionID || (result.StoreID != "" && result.StoreID != c.storeID) ||
		(result.MerchantID != "" && result.MerchantID != c.storeID) {
		return ProviderValidation{}, false, errors.New("aamarPay transaction does not match the stored merchant reference")
	}
	if !strings.EqualFold(strings.TrimSpace(result.Currency), "BDT") {
		return ProviderValidation{}, false, errors.New("aamarPay transaction currency is not BDT")
	}
	amountRaw := result.AmountBDT
	if len(amountRaw) == 0 || string(amountRaw) == "null" {
		amountRaw = result.Amount
	}
	amount, err := aamarPayAmount(amountRaw)
	if err != nil || amount != order.AmountMinor || order.Currency != "BDT" {
		return ProviderValidation{}, false, errors.New("aamarPay transaction amount does not match the stored OpenLink order")
	}
	switch strings.TrimSpace(result.StatusCode) {
	case "0":
		if strings.EqualFold(strings.TrimSpace(result.PayStatus), "Successful") {
			return ProviderValidation{}, false, errors.New("aamarPay status code and payment status disagree")
		}
		return ProviderValidation{
			Provider: "aamarpay", TranID: order.TransactionID,
			AmountMinor: amount, Currency: "BDT", Status: "PENDING",
		}, true, nil
	case "3", "7":
		if strings.EqualFold(strings.TrimSpace(result.PayStatus), "Successful") {
			return ProviderValidation{}, false, errors.New("aamarPay status code and payment status disagree")
		}
		return ProviderValidation{
			Provider: "aamarpay", TranID: order.TransactionID,
			AmountMinor: amount, Currency: "BDT", Status: "FAILED",
		}, true, nil
	case "2":
		if !strings.EqualFold(strings.TrimSpace(result.PayStatus), "Successful") {
			return ProviderValidation{}, false, errors.New("aamarPay reports successful status code with an inconsistent payment status")
		}
	default:
		return ProviderValidation{}, false, fmt.Errorf("aamarPay returned unsupported transaction status code %q", safeLogToken(result.StatusCode))
	}
	bankTxn := strings.TrimSpace(result.BankTxnID)
	if bankTxn == "" {
		bankTxn = strings.TrimSpace(result.PGTxnID)
	}
	if bankTxn == "" || len(bankTxn) > 80 || !isToken(bankTxn) {
		return ProviderValidation{}, false, errors.New("aamarPay successful transaction omitted a valid bank/provider transaction ID")
	}
	channel := strings.TrimSpace(result.PaymentType)
	var risk string
	if len(result.RiskLevel) != 0 && string(result.RiskLevel) != "null" {
		_ = json.Unmarshal(result.RiskLevel, &risk)
		if risk == "" {
			risk = string(result.RiskLevel)
		}
	}
	return ProviderValidation{
		Provider: "aamarpay", ValID: result.PGTxnID, TranID: result.MerchantTxnID,
		BankTransactionID: bankTxn, PaymentChannel: channel, RiskLevel: risk,
		AmountMinor: amount, Currency: "BDT", Status: "VALIDATED",
	}, true, nil
}

func (c *AamarPay) QueryOrder(ctx context.Context, order Order) (ProviderValidation, bool, error) {
	if order.Provider != "aamarpay" {
		return ProviderValidation{}, false, errors.New("order does not belong to aamarPay")
	}
	result, err := c.queryTransaction(ctx, order.TransactionID)
	if err != nil {
		return ProviderValidation{}, false, err
	}
	return c.validationFromTransaction(result, order)
}

func (c *AamarPay) VerifyReturn(ctx context.Context, order Order) (ProviderValidation, bool, error) {
	return c.QueryOrder(ctx, order)
}

func (c *AamarPay) ValidateTransaction(ctx context.Context, transactionID string) (ProviderValidation, error) {
	result, err := c.queryTransaction(ctx, transactionID)
	if err != nil {
		return ProviderValidation{}, err
	}
	amountRaw := result.AmountBDT
	if len(amountRaw) == 0 || string(amountRaw) == "null" {
		amountRaw = result.Amount
	}
	amount, err := aamarPayAmount(amountRaw)
	if err != nil || result.MerchantTxnID != transactionID || result.Currency != "BDT" ||
		result.StatusCode != "2" || !strings.EqualFold(strings.TrimSpace(result.PayStatus), "Successful") {
		return ProviderValidation{}, errors.New("aamarPay transaction is not provider-verified as successful")
	}
	bankTxn := result.BankTxnID
	if bankTxn == "" {
		bankTxn = result.PGTxnID
	}
	if bankTxn == "" || len(bankTxn) > 80 || !isToken(bankTxn) {
		return ProviderValidation{}, errors.New("aamarPay successful transaction omitted a valid provider transaction ID")
	}
	return ProviderValidation{
		Provider: "aamarpay", ValID: result.PGTxnID, TranID: result.MerchantTxnID,
		BankTransactionID: bankTxn, PaymentChannel: strings.TrimSpace(result.PaymentType),
		AmountMinor: amount, Currency: "BDT", Status: "VALIDATED",
	}, nil
}

func (c *AamarPay) QueryTransaction(ctx context.Context, transactionID string) (ProviderValidation, bool, error) {
	result, err := c.queryTransaction(ctx, transactionID)
	if err != nil {
		return ProviderValidation{}, false, err
	}
	order := Order{Provider: "aamarpay", TransactionID: transactionID, AmountMinor: 0, Currency: "BDT"}
	amountRaw := result.AmountBDT
	if len(amountRaw) == 0 || string(amountRaw) == "null" {
		amountRaw = result.Amount
	}
	amount, amountErr := aamarPayAmount(amountRaw)
	if amountErr != nil || result.MerchantTxnID != transactionID || result.Currency != "BDT" {
		return ProviderValidation{}, false, errors.New("aamarPay query response is inconsistent")
	}
	order.AmountMinor = amount
	validation, found, err := c.validationFromTransaction(result, order)
	if err != nil {
		return ProviderValidation{}, false, err
	}
	return validation, found, nil
}

func (c *AamarPay) StartRefund(context.Context, Order, string, int64, string) (RefundStartResult, error) {
	return RefundStartResult{}, errors.New("aamarPay refunds must be processed and verified through the merchant support or merchant portal")
}

func (c *AamarPay) QueryRefund(context.Context, string) (RefundStatusResult, error) {
	return RefundStatusResult{}, errors.New("aamarPay public transaction API does not document refund-status lookup")
}
