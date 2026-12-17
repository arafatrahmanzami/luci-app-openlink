package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ShurjoPay is a hosted aggregator adapter. Merchant credentials remain in
// ProviderConfigStore on the broker; the router receives only order state.
type ShurjoPay struct {
	username string
	password string
	prefix   string
	baseURL  string
	client   *http.Client
}

type shurjoTokenResponse struct {
	Token     string          `json:"token"`
	StoreID   json.RawMessage `json:"store_id"`
	TokenType string          `json:"token_type"`
	SPCode    json.RawMessage `json:"sp_code"`
	Message   string          `json:"message"`
	ExpiresIn json.RawMessage `json:"expires_in"`
}

type shurjoInitiateResponse struct {
	CheckoutURL      string          `json:"checkout_url"`
	Amount           json.RawMessage `json:"amount"`
	Currency         string          `json:"currency"`
	SPOrderID        string          `json:"sp_order_id"`
	CustomerOrderID  string          `json:"customer_order_id"`
	TransactionState string          `json:"transactionStatus"`
}

type shurjoVerificationResponse struct {
	OrderID           string          `json:"order_id"`
	Currency          string          `json:"currency"`
	Amount            json.RawMessage `json:"amount"`
	PayableAmount       json.RawMessage `json:"payable_amount"`
	ReceivedAmount      json.RawMessage `json:"received_amount"`
	ReceivedAmountLegacy json.RawMessage `json:"recived_amount"`
	BankTransactionID   string          `json:"bank_trx_id"`
	InvoiceNumber     string          `json:"invoice_no"`
	CustomerOrderID   string          `json:"customer_order_id"`
	SPCode            json.RawMessage `json:"sp_code"`
	SPMessage         string          `json:"sp_message"`
	BankStatus        string          `json:"bank_status"`
	TransactionStatus string          `json:"transaction_status"`
	Method            string          `json:"method"`
}

func NewShurjoPay(mode, username, password, prefix string) (*ShurjoPay, error) {
	var baseURL string
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "sandbox":
		baseURL = "https://sandbox.shurjopayment.com/api"
	case "live":
		baseURL = "https://engine.shurjopayment.com/api"
	default:
		return nil, errors.New("shurjoPay mode must be sandbox or live")
	}
	username = strings.TrimSpace(username)
	prefix = strings.TrimSpace(prefix)
	if !validateProviderSecret(username, 128) ||
		!validateProviderSecret(password, 256) ||
		!validShurjoPayPrefix(prefix) {
		return nil, errors.New("shurjoPay username, password and merchant prefix are required")
	}
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &ShurjoPay{
		username: username,
		password: password,
		prefix: prefix,
		baseURL: baseURL,
		client: client,
	}, nil
}

func shurjoResponseCode(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return strings.TrimSpace(value)
	}
	var number json.Number
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&number) == nil {
		return number.String()
	}
	return ""
}

func shurjoJSONAmount(raw json.RawMessage) (int64, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, errors.New("shurjoPay response omitted the amount")
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		var number json.Number
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&number); err != nil {
			return 0, errors.New("shurjoPay response amount is invalid")
		}
		value = number.String()
	}
	return parseBDTMinor(value)
}

func parseShurjoStoreID(raw json.RawMessage) (int64, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, errors.New("shurjoPay token response omitted the store ID")
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		var number json.Number
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&number); err != nil {
			return 0, errors.New("shurjoPay store ID is invalid")
		}
		value = number.String()
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id < 1 {
		return 0, errors.New("shurjoPay store ID is invalid")
	}
	return id, nil
}

func (c *ShurjoPay) getToken(ctx context.Context) (string, int64, string, error) {
	if c == nil || c.client == nil {
		return "", 0, "", errors.New("shurjoPay adapter is not initialized")
	}
	body, err := json.Marshal(map[string]string{
		"username": c.username,
		"password": c.password,
	})
	if err != nil {
		return "", 0, "", errors.New("could not encode shurjoPay token request")
	}
	defer zeroBytes(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/get_token", bytes.NewReader(body))
	if err != nil {
		return "", 0, "", errors.New("could not create shurjoPay token request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return "", 0, "", errors.New("shurjoPay token request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", 0, "", fmt.Errorf("shurjoPay token API returned HTTP %d", resp.StatusCode)
	}
	var result shurjoTokenResponse
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 32*1024))
	if err := decoder.Decode(&result); err != nil {
		return "", 0, "", errors.New("shurjoPay token API returned invalid data")
	}
	code := shurjoResponseCode(result.SPCode)
	// The public integration guide states 1000 is success, while its sample
	// token response uses 200. Accept only those documented success values and
	// still require a token, a supported bearer type and a positive store ID.
	if code != "1000" && code != "200" {
		return "", 0, "", errors.New("shurjoPay did not authenticate the merchant credentials")
	}
	if !validateProviderSecret(result.Token, 4096) || !strings.EqualFold(strings.TrimSpace(result.TokenType), "bearer") {
		return "", 0, "", errors.New("shurjoPay token response is incomplete")
	}
	storeID, err := parseShurjoStoreID(result.StoreID)
	if err != nil {
		return "", 0, "", err
	}
	return result.Token, storeID, "Bearer", nil
}

// TestCredentials obtains an API token but creates no checkout and charges no
// customer. The token is intentionally not cached or persisted.
func (c *ShurjoPay) TestCredentials(ctx context.Context) error {
	token, storeID, _, err := c.getToken(ctx)
	if err != nil || token == "" || storeID < 1 {
		return errors.New("shurjoPay merchant credential check failed")
	}
	return nil
}

func validateShurjoPayCustomer(c Customer) error {
	c.Name = strings.TrimSpace(c.Name)
	c.Email = strings.TrimSpace(c.Email)
	c.Phone = strings.TrimSpace(c.Phone)
	c.Address = strings.TrimSpace(c.Address)
	c.City = strings.TrimSpace(c.City)
	c.Postcode = strings.TrimSpace(c.Postcode)
	if c.Name == "" || len(c.Name) > 70 || c.Phone == "" || len(c.Phone) > 20 ||
		c.Address == "" || len(c.Address) > 250 || c.City == "" || len(c.City) > 50 ||
		len(c.Postcode) > 20 {
		return errors.New("shurjoPay requires customer name, phone, address and city")
	}
	addr, err := mail.ParseAddress(c.Email)
	if err != nil || addr.Address != c.Email || len(c.Email) > 100 {
		return errors.New("shurjoPay requires a valid customer email address")
	}
	digits := 0
	for _, ch := range c.Phone {
		if ch >= '0' && ch <= '9' {
			digits++
			continue
		}
		if ch != '+' && ch != ' ' && ch != '-' && ch != '(' && ch != ')' {
			return errors.New("invalid shurjoPay customer phone number")
		}
	}
	if digits < 7 {
		return errors.New("invalid shurjoPay customer phone number")
	}
	return nil
}

func (c *ShurjoPay) CreateSession(ctx context.Context, order Order, customer Customer, token string) (ProviderSession, error) {
	if order.Provider != "shurjopay" || order.AmountMinor < minAmountMinor ||
		order.AmountMinor > maxAmountMinor || order.Currency != "BDT" ||
		order.TransactionID == "" || !isToken(order.TransactionID) {
		return ProviderSession{}, errors.New("invalid order for shurjoPay")
	}
	if err := validateShurjoPayCustomer(customer); err != nil {
		return ProviderSession{}, err
	}
	if len(token) < 16 || len(token) > 128 || !isToken(token) {
		return ProviderSession{}, errors.New("invalid OpenLink checkout token")
	}
	publicBase := strings.TrimRight(cPublicURL(ctx), "/")
	if !strings.HasPrefix(publicBase, "https://") {
		return ProviderSession{}, errors.New("shurjoPay return URL requires the public HTTPS broker URL")
	}
	returnURL := publicBase + "/return/" + url.PathEscape(token)
	providerToken, storeID, tokenType, err := c.getToken(ctx)
	if err != nil {
		return ProviderSession{}, err
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	fields := map[string]string{
		"prefix": c.prefix,
		"token": providerToken,
		"return_url": returnURL,
		"cancel_url": returnURL,
		"store_id": strconv.FormatInt(storeID, 10),
		"amount": amountString(order.AmountMinor),
		"order_id": order.TransactionID,
		"currency": "BDT",
		"customer_name": strings.TrimSpace(customer.Name),
		"customer_address": strings.TrimSpace(customer.Address),
		"customer_email": strings.TrimSpace(customer.Email),
		"customer_phone": strings.TrimSpace(customer.Phone),
		"customer_city": strings.TrimSpace(customer.City),
		"discount_amount": "0",
		"disc_percent": "0",
		"value1": "OpenLink Wi-Fi voucher",
	}
	if strings.TrimSpace(customer.Postcode) != "" {
		fields["customer_post_code"] = strings.TrimSpace(customer.Postcode)
	}
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			return ProviderSession{}, errors.New("could not encode shurjoPay checkout request")
		}
	}
	if err := writer.Close(); err != nil {
		return ProviderSession{}, errors.New("could not finish shurjoPay checkout request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/secret-pay", &body)
	if err != nil {
		return ProviderSession{}, errors.New("could not create shurjoPay checkout request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", tokenType+" "+providerToken)
	resp, err := c.client.Do(req)
	if err != nil {
		return ProviderSession{}, errors.New("shurjoPay checkout initiation request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return ProviderSession{}, fmt.Errorf("shurjoPay checkout API returned HTTP %d", resp.StatusCode)
	}
	var result shurjoInitiateResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&result); err != nil {
		return ProviderSession{}, errors.New("shurjoPay checkout API returned invalid data")
	}
	amount, err := shurjoJSONAmount(result.Amount)
	if err != nil || amount != order.AmountMinor || result.Currency != "BDT" ||
		result.CustomerOrderID != order.TransactionID ||
		result.SPOrderID == "" || len(result.SPOrderID) > 80 || !isToken(result.SPOrderID) ||
		!validProviderGatewayURL(result.CheckoutURL, "shurjopay") ||
		!strings.EqualFold(strings.TrimSpace(result.TransactionState), "initiated") {
		return ProviderSession{}, errors.New("shurjoPay returned an invalid order or hosted checkout URL")
	}
	return ProviderSession{SessionKey: result.SPOrderID, GatewayURL: result.CheckoutURL}, nil
}

func (c *ShurjoPay) verification(ctx context.Context, providerOrderID string) (ProviderValidation, error) {
	if providerOrderID == "" || len(providerOrderID) > 80 || !isToken(providerOrderID) {
		return ProviderValidation{}, errors.New("invalid shurjoPay provider order ID")
	}
	providerToken, _, tokenType, err := c.getToken(ctx)
	if err != nil {
		return ProviderValidation{}, err
	}
	body, err := json.Marshal(map[string]string{"order_id": providerOrderID})
	if err != nil {
		return ProviderValidation{}, errors.New("could not encode shurjoPay verification request")
	}
	defer zeroBytes(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/verification", bytes.NewReader(body))
	if err != nil {
		return ProviderValidation{}, errors.New("could not create shurjoPay verification request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", tokenType+" "+providerToken)
	resp, err := c.client.Do(req)
	if err != nil {
		return ProviderValidation{}, errors.New("shurjoPay verification request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return ProviderValidation{}, fmt.Errorf("shurjoPay verification API returned HTTP %d", resp.StatusCode)
	}
	var results []shurjoVerificationResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&results); err != nil || len(results) != 1 {
		return ProviderValidation{}, errors.New("shurjoPay verification API returned an invalid result set")
	}
	result := results[0]
	amount, err := shurjoJSONAmount(result.Amount)
	if err != nil || result.OrderID != providerOrderID || result.Currency != "BDT" ||
		result.CustomerOrderID == "" || !isToken(result.CustomerOrderID) {
		return ProviderValidation{}, errors.New("shurjoPay verification details are incomplete or inconsistent")
	}
	status := ""
	switch shurjoResponseCode(result.SPCode) {
	case "1000":
		if !strings.EqualFold(strings.TrimSpace(result.TransactionStatus), "success") {
			return ProviderValidation{}, errors.New("shurjoPay success code does not have a successful transaction state")
		}
		// OpenLink requests zero discount. Require the provider's payable and
		// actually received amounts to equal the order amount before fulfilment.
		payable, payableErr := shurjoJSONAmount(result.PayableAmount)
		receivedRaw := result.ReceivedAmount
		if len(receivedRaw) == 0 {
			receivedRaw = result.ReceivedAmountLegacy // tolerate the documented sample's misspelled JSON key.
		}
		received, receivedErr := shurjoJSONAmount(receivedRaw)
		if payableErr != nil || receivedErr != nil || payable != amount || received != amount {
			return ProviderValidation{}, errors.New("shurjoPay payable or received amount does not match the full order amount")
		}
		if result.BankTransactionID == "" || result.BankTransactionID == "0" ||
			len(result.BankTransactionID) > 80 || !isToken(result.BankTransactionID) {
			return ProviderValidation{}, errors.New("shurjoPay successful verification omitted a valid bank transaction ID")
		}
		status = "VALIDATED"
	case "1001":
		status = "FAILED"
	case "1002":
		status = "CANCELLED"
	default:
		return ProviderValidation{}, fmt.Errorf("shurjoPay returned unsupported verification code %q", safeLogToken(shurjoResponseCode(result.SPCode)))
	}
	return ProviderValidation{
		Provider: "shurjopay",
		ValID: providerOrderID,
		TranID: result.CustomerOrderID,
		BankTransactionID: result.BankTransactionID,
		PaymentChannel: strings.TrimSpace(result.Method),
		AmountMinor: amount,
		Currency: "BDT",
		Status: status,
	}, nil
}

func (c *ShurjoPay) ValidateTransaction(ctx context.Context, providerOrderID string) (ProviderValidation, error) {
	return c.verification(ctx, providerOrderID)
}

func (c *ShurjoPay) QueryTransaction(ctx context.Context, providerOrderID string) (ProviderValidation, bool, error) {
	validation, err := c.verification(ctx, providerOrderID)
	if err != nil {
		return ProviderValidation{}, false, err
	}
	return validation, true, nil
}

func (c *ShurjoPay) QueryOrder(ctx context.Context, order Order) (ProviderValidation, bool, error) {
	if order.Provider != "shurjopay" || order.SessionKey == "" {
		return ProviderValidation{}, false, errors.New("shurjoPay order is missing its provider order ID")
	}
	validation, found, err := c.QueryTransaction(ctx, order.SessionKey)
	if err != nil || !found {
		return validation, found, err
	}
	if validation.TranID != order.TransactionID ||
		validation.AmountMinor != order.AmountMinor || validation.Currency != order.Currency {
		return ProviderValidation{}, false, errors.New("shurjoPay verification does not match the stored OpenLink order")
	}
	return validation, true, nil
}

func (c *ShurjoPay) VerifyReturn(ctx context.Context, order Order) (ProviderValidation, bool, error) {
	return c.QueryOrder(ctx, order)
}

func (c *ShurjoPay) StartRefund(context.Context, Order, string, int64, string) (RefundStartResult, error) {
	return RefundStartResult{}, errors.New("shurjoPay refund initiation is not documented in the public API; use the merchant portal and manually verify the result")
}

func (c *ShurjoPay) QueryRefund(context.Context, string) (RefundStatusResult, error) {
	return RefundStatusResult{}, errors.New("shurjoPay refund status is not documented in the public API; manual merchant verification is required")
}
