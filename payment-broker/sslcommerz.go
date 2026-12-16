package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type SSLCommerz struct {
	storeID  string
	password string
	baseURL  string
	host     string
	client   *http.Client
	multiCardName string
	checkoutMode string
	invoiceRefer string
	banglaQREnabled bool
}

type ProviderSession struct {
	SessionKey string
	GatewayURL string
	InvoiceID string
	InvoicePaymentURL string
	BanglaQRData string
}

type ProviderValidation struct {
	Provider          string
	ValID             string
	TranID            string
	BankTransactionID string
	PaymentChannel    string
	AmountMinor       int64
	Currency          string
	Status            string
	RiskLevel         string
}

type sessionResponse struct {
	Status         string `json:"status"`
	FailedReason   string `json:"failedreason"`
	SessionKey     string `json:"sessionkey"`
	GatewayPageURL string `json:"GatewayPageURL"`
}

type validationResponse struct {
	Status       string `json:"status"`
	ValID        string `json:"val_id"`
	TranID       string `json:"tran_id"`
	Amount       string `json:"amount"`
	CurrencyType string `json:"currency_type"`
	Currency     string `json:"currency"`
	RiskLevel    string `json:"risk_level"`
	CardType     string `json:"card_type"`
	BankTranID   string `json:"bank_tran_id"`
	StoreID      string `json:"store_id"`
	APIConnect   string `json:"APIConnect"`
}

func NewSSLCommerzFromEnv() (*SSLCommerz, error) {
	return NewSSLCommerz(
		strings.ToLower(strings.TrimSpace(os.Getenv("SSLCOMMERZ_MODE"))),
		strings.TrimSpace(os.Getenv("SSLCOMMERZ_STORE_ID")),
		strings.TrimSpace(os.Getenv("SSLCOMMERZ_STORE_PASSWORD")),
	)
}

// NewSSLCommerz constructs an adapter from decrypted broker-side credentials.
func NewSSLCommerz(mode, storeID, password string) (*SSLCommerz, error) {
	var baseURL, host string
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "sandbox":
		baseURL, host = "https://sandbox.sslcommerz.com", "sandbox.sslcommerz.com"
	case "live":
		baseURL, host = "https://securepay.sslcommerz.com", "securepay.sslcommerz.com"
	default:
		return nil, errors.New("SSLCOMMERZ mode must be sandbox or live")
	}
	storeID = strings.TrimSpace(storeID)
	password = strings.TrimSpace(password)
	if storeID == "" || password == "" || len(storeID) > 30 || len(password) > 30 {
		return nil, errors.New("SSLCOMMERZ store ID and password are required")
	}
	client := &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &SSLCommerz{storeID: storeID, password: password, baseURL: baseURL, host: host, client: client}, nil
}

// TestCredentials uses the documented transaction-ID query endpoint with a
// freshly generated, non-existent ID. It creates no charge or payment session;
// APIConnect is checked to distinguish bad credentials from a successful
// merchant-authenticated query.
func (c *SSLCommerz) TestCredentials(ctx context.Context) error {
	probeID, err := newTransactionID()
	if err != nil {
		return errors.New("could not generate credential-check reference")
	}
	query := url.Values{}
	query.Set("tran_id", probeID)
	query.Set("store_id", c.storeID)
	query.Set("store_passwd", c.password)
	query.Set("v", "1")
	query.Set("format", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/validator/api/merchantTransIDvalidationAPI.php?"+query.Encode(), nil)
	if err != nil {
		return errors.New("could not create SSLCOMMERZ credential check")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return errors.New("SSLCOMMERZ credential check request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("SSLCOMMERZ credential check returned HTTP %d", resp.StatusCode)
	}
	var result transactionQueryResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&result); err != nil {
		return errors.New("SSLCOMMERZ credential check returned invalid data")
	}
	if result.APIConnect != "DONE" {
		return errors.New("SSLCOMMERZ did not authenticate the supplied merchant credentials")
	}
	if result.NoOfTransFound != 0 || len(result.Element) != 0 {
		return errors.New("SSLCOMMERZ credential check returned an unexpected transaction")
	}
	return nil
}

func tlsConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12}
}

func validGatewayURL(raw, expectedHost string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" {
		return false
	}
	if u.Port() != "" && u.Port() != "443" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if expectedHost != "" {
		return host == expectedHost
	}
	return host == "sandbox.sslcommerz.com" || host == "securepay.sslcommerz.com"
}

func (c *SSLCommerz) CreateSession(ctx context.Context, order Order, customer Customer, token string) (ProviderSession, error) {
	if order.AmountMinor < minAmountMinor || order.AmountMinor > maxAmountMinor ||
		order.Currency != "BDT" || order.TransactionID == "" {
		return ProviderSession{}, errors.New("invalid order for SSLCOMMERZ")
	}
	if c.checkoutMode == "invoice" {
		return c.createInvoice(ctx, order, customer, token)
	}
	public := strings.TrimRight(cPublicURL(ctx), "/")
	_ = public
	// The URLs are generated by the broker server and passed in context values
	// to keep merchant-controlled redirect destinations out of customer input.
	return c.createSession(ctx, order, customer, token, "")
}

type providerURLsKey struct{}

type providerURLs struct {
	PublicBase string
}

func withProviderURLs(ctx context.Context, base string) context.Context {
	return context.WithValue(ctx, providerURLsKey{}, providerURLs{PublicBase: base})
}

func cPublicURL(ctx context.Context) string {
	urls, _ := ctx.Value(providerURLsKey{}).(providerURLs)
	return urls.PublicBase
}

func (c *SSLCommerz) createSession(ctx context.Context, order Order, customer Customer, token, _ string) (ProviderSession, error) {
	publicBase := strings.TrimRight(cPublicURL(ctx), "/")
	if !strings.HasPrefix(publicBase, "https://") {
		return ProviderSession{}, errors.New("payment broker public HTTPS URL is missing")
	}
	returnURL := publicBase + "/return/" + url.PathEscape(token)
	form := url.Values{}
	form.Set("store_id", c.storeID)
	form.Set("store_passwd", c.password)
	form.Set("total_amount", amountString(order.AmountMinor))
	form.Set("currency", "BDT")
	form.Set("tran_id", order.TransactionID)
	form.Set("success_url", returnURL)
	form.Set("fail_url", returnURL)
	form.Set("cancel_url", returnURL)
	form.Set("ipn_url", publicBase+"/ipn/sslcommerz")
	form.Set("cus_name", customer.Name)
	form.Set("cus_email", customer.Email)
	form.Set("cus_add1", customer.Address)
	form.Set("cus_city", customer.City)
	form.Set("cus_postcode", customer.Postcode)
	form.Set("cus_country", "Bangladesh")
	form.Set("cus_phone", customer.Phone)
	form.Set("shipping_method", "NO")
	form.Set("num_of_item", "1")
	form.Set("product_name", "OpenLink Wi-Fi voucher")
	form.Set("product_category", "topup")
	form.Set("product_profile", "non-physical-goods")
	if c.multiCardName != "" {
		form.Set("multi_card_name", c.multiCardName)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/gwprocess/v4/api.php", strings.NewReader(form.Encode()))
	if err != nil {
		return ProviderSession{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return ProviderSession{}, fmt.Errorf("create SSLCOMMERZ session: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return ProviderSession{}, fmt.Errorf("SSLCOMMERZ session API returned HTTP %d", resp.StatusCode)
	}
	var result sessionResponse
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 64*1024))
	if err := decoder.Decode(&result); err != nil {
		return ProviderSession{}, fmt.Errorf("decode SSLCOMMERZ session response: %w", err)
	}
	if result.Status != "SUCCESS" || result.SessionKey == "" ||
		len(result.SessionKey) > 128 || !validGatewayURL(result.GatewayPageURL, c.host) {
		return ProviderSession{}, fmt.Errorf("SSLCOMMERZ did not return a valid hosted checkout session: %s", safeLogToken(result.FailedReason))
	}
	return ProviderSession{SessionKey: result.SessionKey, GatewayURL: result.GatewayPageURL}, nil
}

func (c *SSLCommerz) ValidateTransaction(ctx context.Context, valID string) (ProviderValidation, error) {
	if valID == "" || len(valID) > 80 {
		return ProviderValidation{}, errors.New("invalid SSLCOMMERZ validation ID")
	}
	query := url.Values{}
	query.Set("val_id", valID)
	query.Set("store_id", c.storeID)
	query.Set("store_passwd", c.password)
	query.Set("v", "1")
	query.Set("format", "json")
	endpoint := c.baseURL + "/validator/api/validationserverAPI.php?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ProviderValidation{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return ProviderValidation{}, errors.New("SSLCOMMERZ validation API request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return ProviderValidation{}, fmt.Errorf("SSLCOMMERZ validation API returned HTTP %d", resp.StatusCode)
	}
	var result validationResponse
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 64*1024))
	if err := decoder.Decode(&result); err != nil {
		return ProviderValidation{}, fmt.Errorf("decode SSLCOMMERZ validation response: %w", err)
	}
	if result.APIConnect != "DONE" {
		return ProviderValidation{}, errors.New("SSLCOMMERZ validation API did not authenticate the merchant")
	}
	if result.ValID != valID || result.TranID == "" || len(result.TranID) > 30 {
		return ProviderValidation{}, errors.New("SSLCOMMERZ validation response reference mismatch")
	}
	if result.StoreID != "" && result.StoreID != c.storeID {
		return ProviderValidation{}, errors.New("SSLCOMMERZ validation response belongs to a different store")
	}
	currency := result.CurrencyType
	if currency == "" {
		currency = result.Currency
	}
	if currency != "BDT" || (result.Currency != "" && result.Currency != "BDT") {
		return ProviderValidation{}, errors.New("SSLCOMMERZ validation response currency is not BDT")
	}
	if result.RiskLevel != "0" && result.RiskLevel != "1" {
		return ProviderValidation{}, errors.New("SSLCOMMERZ validation response has no recognized risk level")
	}
	amount, err := parseBDTMinor(result.Amount)
	if err != nil {
		return ProviderValidation{}, err
	}
	switch result.Status {
	case "VALID", "VALIDATED", "FAILED", "CANCELLED":
	default:
		return ProviderValidation{}, fmt.Errorf("SSLCOMMERZ validation returned non-final status %q", result.Status)
	}
	return ProviderValidation{
		Provider: "sslcommerz", ValID: result.ValID, TranID: result.TranID, BankTransactionID: result.BankTranID,
		PaymentChannel: strings.TrimSpace(result.CardType),
		AmountMinor: amount, Currency: currency, Status: result.Status, RiskLevel: result.RiskLevel,
	}, nil
}

func parseBDTMinor(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "-") || strings.HasPrefix(value, "+") {
		return 0, errors.New("invalid BDT amount returned by provider")
	}
	parts := strings.Split(value, ".")
	if len(parts) > 2 || parts[0] == "" || (len(parts) == 2 && parts[1] == "") {
		return 0, errors.New("invalid BDT amount returned by provider")
	}
	for _, c := range parts[0] {
		if c < '0' || c > '9' {
			return 0, errors.New("invalid BDT amount returned by provider")
		}
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
	}
	if len(fraction) > 2 {
		return 0, errors.New("provider BDT amount has more than two decimal places")
	}
	for _, c := range fraction {
		if c < '0' || c > '9' {
			return 0, errors.New("invalid BDT amount returned by provider")
		}
	}
	if len(fraction) == 0 {
		fraction = "00"
	} else if len(fraction) == 1 {
		fraction += "0"
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || whole > maxAmountMinor/100 {
		return 0, errors.New("provider BDT amount is out of range")
	}
	cents, _ := strconv.ParseInt(fraction, 10, 64)
	minor := whole*100 + cents
	if minor < minAmountMinor || minor > maxAmountMinor || mathIsOverflow(whole, cents) {
		return 0, errors.New("provider BDT amount is out of range")
	}
	return minor, nil
}

func mathIsOverflow(whole, cents int64) bool {
	return whole > (maxAmountMinor-cents)/100
}

type transactionQueryElement struct {
	Status       string `json:"status"`
	TranID       string `json:"tran_id"`
	ValID        string `json:"val_id"`
	Amount       string `json:"amount"`
	Currency     string `json:"currency"`
	CurrencyType string `json:"currency_type"`
	BankTranID   string `json:"bank_tran_id"`
	RiskLevel    string `json:"risk_level"`
}

type transactionQueryResponse struct {
	APIConnect     string                    `json:"APIConnect"`
	NoOfTransFound int                       `json:"no_of_trans_found"`
	Element        []transactionQueryElement `json:"element"`
}

// QueryTransaction recovers provider status by merchant transaction ID.
// Any success result is independently verified through validationserverAPI.
func (c *SSLCommerz) QueryTransaction(ctx context.Context, tranID string) (ProviderValidation, bool, error) {
	if tranID == "" || len(tranID) > 30 || !isToken(tranID) {
		return ProviderValidation{}, false, errors.New("invalid SSLCOMMERZ transaction ID")
	}
	query := url.Values{}
	query.Set("tran_id", tranID)
	query.Set("store_id", c.storeID)
	query.Set("store_passwd", c.password)
	query.Set("v", "1")
	query.Set("format", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/validator/api/merchantTransIDvalidationAPI.php?"+query.Encode(), nil)
	if err != nil {
		return ProviderValidation{}, false, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return ProviderValidation{}, false, errors.New("SSLCOMMERZ transaction query request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return ProviderValidation{}, false, fmt.Errorf("SSLCOMMERZ transaction query returned HTTP %d", resp.StatusCode)
	}
	var result transactionQueryResponse
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 64*1024))
	if err := decoder.Decode(&result); err != nil {
		return ProviderValidation{}, false, fmt.Errorf("decode SSLCOMMERZ transaction query: %w", err)
	}
	if result.APIConnect != "DONE" {
		return ProviderValidation{}, false, errors.New("SSLCOMMERZ transaction query did not authenticate the merchant")
	}
	if result.NoOfTransFound == 0 {
		return ProviderValidation{}, false, nil
	}
	if result.NoOfTransFound != 1 || len(result.Element) != 1 {
		return ProviderValidation{}, false, errors.New("SSLCOMMERZ returned an ambiguous transaction query result")
	}
	item := result.Element[0]
	if item.TranID != tranID {
		return ProviderValidation{}, false, errors.New("SSLCOMMERZ transaction query ID mismatch")
	}
	currency := item.CurrencyType
	if currency == "" {
		currency = item.Currency
	}
	if currency != "BDT" || (item.Currency != "" && item.Currency != "BDT") {
		return ProviderValidation{}, false, errors.New("SSLCOMMERZ transaction query currency is not BDT")
	}
	amount, err := parseBDTMinor(item.Amount)
	if err != nil {
		return ProviderValidation{}, false, err
	}
	base := ProviderValidation{
		Provider: "sslcommerz", ValID: item.ValID, TranID: item.TranID, BankTransactionID: item.BankTranID,
		AmountMinor: amount, Currency: currency, Status: item.Status, RiskLevel: item.RiskLevel,
	}
	switch item.Status {
	case "PENDING":
		return base, true, nil
	case "FAILED":
		return base, true, nil
	case "VALID", "VALIDATED":
		if item.ValID == "" {
			return ProviderValidation{}, false, errors.New("SSLCOMMERZ successful query omitted validation ID")
		}
		validated, err := c.ValidateTransaction(ctx, item.ValID)
		if err != nil {
			return ProviderValidation{}, false, err
		}
		if validated.TranID != tranID || validated.AmountMinor != amount || validated.Currency != currency {
			return ProviderValidation{}, false, errors.New("SSLCOMMERZ validation does not match transaction query")
		}
		if item.BankTranID != "" && validated.BankTransactionID != "" && item.BankTranID != validated.BankTransactionID {
			return ProviderValidation{}, false, errors.New("SSLCOMMERZ bank transaction ID mismatch")
		}
		if validated.BankTransactionID == "" {
			validated.BankTransactionID = item.BankTranID
		}
		return validated, true, nil
	default:
		return ProviderValidation{}, false, fmt.Errorf("SSLCOMMERZ transaction query returned unsupported status %q", item.Status)
	}
}

type RefundStartResult struct {
	Status string
	RefundRefID string
	BankTransactionID string
}

type RefundStatusResult struct {
	Status string
	RefundRefID string
	TransactionID string
	BankTransactionID string
}

type refundStartResponse struct {
	APIConnect string `json:"APIConnect"`
	BankTranID string `json:"bank_tran_id"`
	TranID string `json:"trans_id"`
	RefundRefID string `json:"refund_ref_id"`
	Status string `json:"status"`
	ErrorReason string `json:"errorReason"`
}

type refundStatusResponse struct {
	APIConnect string `json:"APIConnect"`
	BankTranID string `json:"bank_tran_id"`
	TranID string `json:"tran_id"`
	RefundRefID string `json:"refund_ref_id"`
	Status string `json:"status"`
	ErrorReason string `json:"errorReason"`
}

func (c *SSLCommerz) StartRefund(ctx context.Context, order Order, refundTransID string, amountMinor int64, remarks string) (RefundStartResult, error) {
	if order.Status != "verified" || order.BankTransactionID == "" ||
		!isToken(refundTransID) || len(refundTransID) > 30 ||
		amountMinor != order.AmountMinor || strings.TrimSpace(remarks) == "" || len(remarks) > 255 {
		return RefundStartResult{}, errors.New("invalid or non-full refund request")
	}
	query := url.Values{}
	query.Set("bank_tran_id", order.BankTransactionID)
	query.Set("refund_trans_id", refundTransID)
	query.Set("refund_amount", amountString(amountMinor))
	query.Set("refund_remarks", strings.TrimSpace(remarks))
	query.Set("refe_id", order.ID)
	query.Set("store_id", c.storeID)
	query.Set("store_passwd", c.password)
	query.Set("v", "1")
	query.Set("format", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/validator/api/merchantTransIDvalidationAPI.php?"+query.Encode(), nil)
	if err != nil {
		return RefundStartResult{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return RefundStartResult{}, errors.New("SSLCOMMERZ refund initiation request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return RefundStartResult{}, fmt.Errorf("SSLCOMMERZ refund initiation returned HTTP %d", resp.StatusCode)
	}
	var result refundStartResponse
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 32*1024))
	if err := decoder.Decode(&result); err != nil {
		return RefundStartResult{}, fmt.Errorf("decode SSLCOMMERZ refund response: %w", err)
	}
	if result.APIConnect != "DONE" {
		return RefundStartResult{}, errors.New("SSLCOMMERZ refund API did not authenticate the merchant")
	}
	if result.BankTranID == "" || result.BankTranID != order.BankTransactionID {
		return RefundStartResult{}, errors.New("SSLCOMMERZ refund bank transaction ID is missing or mismatched")
	}
	if result.TranID == "" || result.TranID != order.TransactionID {
		return RefundStartResult{}, errors.New("SSLCOMMERZ refund merchant transaction ID is missing or mismatched")
	}
	switch result.Status {
	case "success", "processing":
		if result.RefundRefID == "" || len(result.RefundRefID) > 50 || !isToken(result.RefundRefID) {
			return RefundStartResult{}, errors.New("SSLCOMMERZ refund initiation omitted a valid refund reference")
		}
		return RefundStartResult{Status: result.Status, RefundRefID: result.RefundRefID, BankTransactionID: order.BankTransactionID}, nil
	case "failed":
		return RefundStartResult{Status: "failed", BankTransactionID: order.BankTransactionID}, nil
	default:
		return RefundStartResult{}, fmt.Errorf("SSLCOMMERZ returned unsupported refund initiation status %q", result.Status)
	}
}

func (c *SSLCommerz) QueryRefund(ctx context.Context, refundRefID string) (RefundStatusResult, error) {
	if refundRefID == "" || len(refundRefID) > 50 || !isToken(refundRefID) {
		return RefundStatusResult{}, errors.New("invalid SSLCOMMERZ refund reference ID")
	}
	query := url.Values{}
	query.Set("refund_ref_id", refundRefID)
	query.Set("store_id", c.storeID)
	query.Set("store_passwd", c.password)
	query.Set("v", "1")
	query.Set("format", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/validator/api/merchantTransIDvalidationAPI.php?"+query.Encode(), nil)
	if err != nil { return RefundStatusResult{}, err }
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil { return RefundStatusResult{}, errors.New("SSLCOMMERZ refund status request failed") }
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return RefundStatusResult{}, fmt.Errorf("SSLCOMMERZ refund status returned HTTP %d", resp.StatusCode)
	}
	var result refundStatusResponse
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 32*1024))
	if err := decoder.Decode(&result); err != nil { return RefundStatusResult{}, fmt.Errorf("decode SSLCOMMERZ refund status: %w", err) }
	if result.APIConnect != "DONE" { return RefundStatusResult{}, errors.New("SSLCOMMERZ refund query did not authenticate the merchant") }
	if result.RefundRefID != refundRefID || result.TranID == "" || result.BankTranID == "" {
		return RefundStatusResult{}, errors.New("SSLCOMMERZ refund query reference data is incomplete or mismatched")
	}
	if result.Status != "refunded" && result.Status != "processing" && result.Status != "cancelled" {
		return RefundStatusResult{}, fmt.Errorf("SSLCOMMERZ returned unsupported refund status %q", result.Status)
	}
	return RefundStatusResult{Status: result.Status, RefundRefID: result.RefundRefID, TransactionID: result.TranID, BankTransactionID: result.BankTranID}, nil
}
