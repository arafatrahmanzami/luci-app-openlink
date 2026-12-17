package main

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type PortPos struct {
	appKey    string
	secretKey string
	mode      string
	baseURL   string
	client    *http.Client
}

type portPosAddress struct {
	Street  string `json:"street"`
	City    string `json:"city"`
	State   string `json:"state"`
	Zipcode string `json:"zipcode"`
	Country string `json:"country"`
}

type portPosCustomer struct {
	Name    string         `json:"name"`
	Email   string         `json:"email"`
	Phone   string         `json:"phone"`
	Address portPosAddress `json:"address"`
}

type portPosCreateRequest struct {
	Order struct {
		Amount      string `json:"amount"`
		Currency    string `json:"currency"`
		Type        string `json:"type"`
		RedirectURL string `json:"redirect_url"`
		IPNURL      string `json:"ipn_url"`
		Reference   string `json:"reference"`
		Validity    int    `json:"validity"`
	} `json:"order"`
	Product struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"product"`
	Billing struct {
		Customer portPosCustomer `json:"customer"`
	} `json:"billing"`
}

type portPosGateway struct {
	Category    string `json:"category"`
	Network     string `json:"network"`
	Status      string `json:"status"`
	ApproveCode string `json:"approve_code"`
}

type portPosTransaction struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
	Status   string `json:"status"`
	Type     string `json:"type"`
}

type portPosInvoiceData struct {
	InvoiceID string `json:"invoice_id"`
	Reference string `json:"reference"`
	Order     struct {
		Amount   string `json:"amount"`
		Currency string `json:"currency"`
		Status   string `json:"status"`
		Type     string `json:"type"`
	} `json:"order"`
	Billing struct {
		Gateway portPosGateway `json:"gateway"`
	} `json:"billing"`
	Action struct {
		Type   string `json:"type"`
		URL    string `json:"url"`
		Method string `json:"method"`
	} `json:"action"`
	Transactions []portPosTransaction `json:"transactions"`
}

type portPosResponse struct {
	Result string            `json:"result"`
	Data   portPosInvoiceData `json:"data"`
}

func NewPortPos(mode, appKey, secretKey string) (*PortPos, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	baseURL := ""
	switch mode {
	case "sandbox":
		baseURL = "https://api-sandbox.portpos.com"
	case "live":
		baseURL = "https://api.portpos.com"
	default:
		return nil, errors.New("PortPos mode must be sandbox or live")
	}
	appKey = strings.TrimSpace(appKey)
	secretKey = strings.TrimSpace(secretKey)
	if !validateProviderSecret(appKey, 256) || !validateProviderSecret(secretKey, 256) {
		return nil, errors.New("PortPos app key and secret are required")
	}
	return &PortPos{
		appKey: appKey, secretKey: secretKey, mode: mode, baseURL: baseURL,
		client: &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (c *PortPos) authorization(now time.Time) string {
	timestamp := strconv.FormatInt(now.Unix(), 10)
	digest := md5.Sum([]byte(c.secretKey + timestamp))
	token := c.appKey + ":" + hex.EncodeToString(digest[:])
	return "Bearer " + base64.StdEncoding.EncodeToString([]byte(token))
}

func (c *PortPos) request(ctx context.Context, method, path string, payload any, output any, expectedStatus int) error {
	if c == nil || c.client == nil {
		return errors.New("PortPos adapter is not initialized")
	}
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return errors.New("could not encode PortPos request")
		}
		defer zeroBytes(encoded)
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return errors.New("could not create PortPos API request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", c.authorization(time.Now()))
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return errors.New("PortPos API request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != expectedStatus {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("PortPos API returned HTTP %d", resp.StatusCode)
	}
	if output != nil {
		decoder := json.NewDecoder(io.LimitReader(resp.Body, 128*1024))
		if err := decoder.Decode(output); err != nil {
			return errors.New("PortPos API returned invalid JSON")
		}
	}
	return nil
}

// TestCredentials verifies that the authenticated invoice resource is reachable.
// PortPos documents 404 for a missing invoice; the probe never creates or charges.
func (c *PortPos) TestCredentials(ctx context.Context) error {
	if c == nil || c.client == nil {
		return errors.New("PortPos adapter is not initialized")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/payment/v2/invoice/0000000000000000", nil)
	if err != nil {
		return errors.New("could not create PortPos credential probe")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", c.authorization(time.Now()))
	resp, err := c.client.Do(req)
	if err != nil {
		return errors.New("PortPos credential probe failed")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusNotFound {
		return errors.New("PortPos did not return the expected not-found response for the authenticated invoice probe")
	}
	return nil
}

func validPortPosCustomer(customer Customer) error {
	name := strings.TrimSpace(customer.Name)
	email := strings.TrimSpace(customer.Email)
	phone := strings.TrimSpace(customer.Phone)
	street := strings.TrimSpace(customer.Address)
	city := strings.TrimSpace(customer.City)
	zip := strings.TrimSpace(customer.Postcode)
	addr, err := mail.ParseAddress(email)
	if name == "" || len(name) < 2 || len(name) > 50 || err != nil || addr.Address != email ||
		len(email) < 3 || len(email) > 50 || len(phone) < 9 || len(phone) > 15 ||
		len(street) < 2 || len(street) > 200 || len(city) < 2 || len(city) > 50 ||
		len(zip) < 3 || len(zip) > 8 {
		return errors.New("PortPos requires valid name, email, phone, street, city and 3–8 character postcode fields")
	}
	digits := 0
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			digits++
			continue
		}
		if r != '+' && r != ' ' && r != '-' && r != '(' && r != ')' {
			return errors.New("PortPos phone number contains unsupported characters")
		}
	}
	if digits < 9 || digits > 15 {
		return errors.New("PortPos phone number must contain 9–15 digits")
	}
	return nil
}

func validPortPosCheckoutURL(raw, mode string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Host == "" || parsed.Fragment != "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	allowed := false
	if mode == "sandbox" {
		allowed = host == "payment-sandbox.portpos.com" || host == "ppv2.portpos.com"
	} else if mode == "live" {
		allowed = host == "payment.portpos.com"
	}
	return allowed && (strings.HasPrefix(parsed.EscapedPath(), "/payment/") || strings.HasPrefix(parsed.EscapedPath(), "/v2/invoice/"))
}

func (c *PortPos) CreateSession(ctx context.Context, order Order, customer Customer, token string) (ProviderSession, error) {
	if c == nil || order.Provider != "portpos" || order.AmountMinor < minAmountMinor ||
		order.AmountMinor > maxAmountMinor || order.Currency != "BDT" ||
		!isToken(order.TransactionID) || len(order.TransactionID) > 30 {
		return ProviderSession{}, errors.New("invalid order for PortPos")
	}
	if err := validPortPosCustomer(customer); err != nil {
		return ProviderSession{}, err
	}
	if len(token) < 16 || len(token) > 128 || !isToken(token) {
		return ProviderSession{}, errors.New("invalid OpenLink checkout token")
	}
	publicBase := strings.TrimRight(cPublicURL(ctx), "/")
	if !strings.HasPrefix(publicBase, "https://") {
		return ProviderSession{}, errors.New("PortPos return URL requires the public HTTPS broker URL")
	}
	returnURL := publicBase + "/return/" + url.PathEscape(token)
	request := portPosCreateRequest{}
	request.Order.Amount = amountString(order.AmountMinor)
	request.Order.Currency = "BDT"
	request.Order.Type = "purchase"
	request.Order.RedirectURL = returnURL
	request.Order.IPNURL = publicBase + "/ipn/portpos"
	request.Order.Reference = order.TransactionID
	request.Order.Validity = 900
	request.Product.Name = "OpenLink Wi-Fi voucher"
	request.Product.Description = fmt.Sprintf("OpenLink access plan %s", order.Plan)
	request.Billing.Customer = portPosCustomer{
		Name: strings.TrimSpace(customer.Name),
		Email: strings.TrimSpace(customer.Email),
		Phone: strings.TrimSpace(customer.Phone),
		Address: portPosAddress{
			Street: strings.TrimSpace(customer.Address),
			City: strings.TrimSpace(customer.City),
			State: strings.TrimSpace(customer.City),
			Zipcode: strings.TrimSpace(customer.Postcode),
			Country: "BD",
		},
	}
	var result portPosResponse
	if err := c.request(ctx, http.MethodPost, "/payment/v2/invoice", request, &result, http.StatusCreated); err != nil {
		return ProviderSession{}, err
	}
	amount, amountErr := parseBDTMinor(result.Data.Order.Amount)
	if result.Result != "success" || result.Data.InvoiceID == "" || len(result.Data.InvoiceID) > 64 ||
		!isToken(result.Data.InvoiceID) || result.Data.Reference != order.TransactionID ||
		amountErr != nil || amount != order.AmountMinor || result.Data.Order.Currency != "BDT" ||
		!strings.EqualFold(result.Data.Order.Status, "PENDING") ||
		!strings.EqualFold(result.Data.Action.Type, "redirect") ||
		!strings.EqualFold(result.Data.Action.Method, "GET") ||
		!validPortPosCheckoutURL(result.Data.Action.URL, c.mode) {
		return ProviderSession{}, errors.New("PortPos returned an invalid invoice or hosted checkout URL")
	}
	return ProviderSession{SessionKey: result.Data.InvoiceID, GatewayURL: result.Data.Action.URL}, nil
}

func (c *PortPos) queryInvoice(ctx context.Context, invoiceID string) (portPosInvoiceData, error) {
	if invoiceID == "" || len(invoiceID) > 64 || !isToken(invoiceID) {
		return portPosInvoiceData{}, errors.New("invalid PortPos invoice ID")
	}
	var result portPosResponse
	if err := c.request(ctx, http.MethodGet, "/payment/v2/invoice/"+url.PathEscape(invoiceID), nil, &result, http.StatusOK); err != nil {
		return portPosInvoiceData{}, err
	}
	if result.Result != "success" || result.Data.InvoiceID != invoiceID {
		return portPosInvoiceData{}, errors.New("PortPos invoice response is inconsistent")
	}
	return result.Data, nil
}

func (c *PortPos) validationFromInvoice(data portPosInvoiceData, order Order) (ProviderValidation, bool, error) {
	amount, err := parseBDTMinor(data.Order.Amount)
	if err != nil || data.Reference != order.TransactionID ||
		data.Order.Currency != "BDT" || amount != order.AmountMinor {
		return ProviderValidation{}, false, errors.New("PortPos invoice does not match the stored OpenLink reference, amount or currency")
	}
	status := strings.ToUpper(strings.TrimSpace(data.Order.Status))
	switch status {
	case "PENDING":
		return ProviderValidation{
			Provider: "portpos", ValID: data.InvoiceID, TranID: data.Reference,
			AmountMinor: amount, Currency: "BDT", Status: "PENDING",
		}, true, nil
	case "ACCEPTED":
		if !strings.EqualFold(strings.TrimSpace(data.Billing.Gateway.Status), "APPROVED") {
			return ProviderValidation{}, false, errors.New("PortPos invoice is accepted but its gateway approval is not confirmed")
		}
		approveCode := strings.TrimSpace(data.Billing.Gateway.ApproveCode)
		if approveCode == "" || len(approveCode) > 80 || !isToken(approveCode) {
			return ProviderValidation{}, false, errors.New("PortPos accepted invoice omitted a valid approval code")
		}
		channel := strings.TrimSpace(data.Billing.Gateway.Category)
		if network := strings.TrimSpace(data.Billing.Gateway.Network); network != "" {
			if channel != "" {
				channel += ":"
			}
			channel += network
		}
		return ProviderValidation{
			Provider: "portpos", ValID: data.InvoiceID, TranID: data.Reference,
			BankTransactionID: approveCode, PaymentChannel: channel,
			AmountMinor: amount, Currency: "BDT", Status: "VALIDATED",
		}, true, nil
	case "DECLINED", "FAILED", "CANCELLED", "EXPIRED":
		return ProviderValidation{
			Provider: "portpos", ValID: data.InvoiceID, TranID: data.Reference,
			AmountMinor: amount, Currency: "BDT", Status: "FAILED",
		}, true, nil
	default:
		return ProviderValidation{}, false, fmt.Errorf("PortPos returned unsupported invoice status %q", safeLogToken(status))
	}
}

func (c *PortPos) QueryOrder(ctx context.Context, order Order) (ProviderValidation, bool, error) {
	if order.Provider != "portpos" || order.SessionKey == "" {
		return ProviderValidation{}, false, errors.New("PortPos order is missing its provider invoice ID")
	}
	data, err := c.queryInvoice(ctx, order.SessionKey)
	if err != nil {
		return ProviderValidation{}, false, err
	}
	return c.validationFromInvoice(data, order)
}

func (c *PortPos) VerifyReturn(ctx context.Context, order Order) (ProviderValidation, bool, error) {
	return c.QueryOrder(ctx, order)
}

func (c *PortPos) ValidateTransaction(ctx context.Context, invoiceID string) (ProviderValidation, error) {
	data, err := c.queryInvoice(ctx, invoiceID)
	if err != nil {
		return ProviderValidation{}, err
	}
	order := Order{Provider: "portpos", TransactionID: data.Reference}
	amount, amountErr := parseBDTMinor(data.Order.Amount)
	if amountErr != nil || data.Order.Currency != "BDT" || amount < minAmountMinor {
		return ProviderValidation{}, errors.New("PortPos invoice has an invalid amount or currency")
	}
	order.AmountMinor = amount
	result, found, err := c.validationFromInvoice(data, order)
	if err != nil || !found || result.Status != "VALIDATED" {
		return ProviderValidation{}, errors.New("PortPos invoice is not a server-verified successful payment")
	}
	return result, nil
}

func (c *PortPos) QueryTransaction(ctx context.Context, invoiceID string) (ProviderValidation, bool, error) {
	validation, err := c.ValidateTransaction(ctx, invoiceID)
	if err != nil {
		return ProviderValidation{}, false, err
	}
	return validation, true, nil
}

// Refund initiation is intentionally left to the PortPos merchant portal until
// the provider's published invoice-read response defines a stable final-refund
// transaction representation. The API's 202 response alone is not proof that
// funds have been returned.
func (c *PortPos) StartRefund(context.Context, Order, string, int64, string) (RefundStartResult, error) {
	return RefundStartResult{}, errors.New("PortPos refunds must be processed and verified in the merchant portal")
}

func (c *PortPos) QueryRefund(context.Context, string) (RefundStatusResult, error) {
	return RefundStatusResult{}, errors.New("PortPos does not expose a documented final refund status in the invoice-read response")
}
