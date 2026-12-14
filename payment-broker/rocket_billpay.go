package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxRocketBillPayResponse = 16 * 1024

type rocketBillPayRequestFields struct {
	BillerID     string `json:"biller_id"`
	BillNumber   string `json:"bill_number"`
	Amount       string `json:"amount"`
	TrxID        string `json:"trx_id"`
	APIUserID    string `json:"api_user_id"`
	APIPassword  string `json:"api_password"`
	AuthUsername string `json:"auth_username,omitempty"`
	AuthPassword string `json:"auth_password,omitempty"`
}

type rocketBillPayResponseFields struct {
	Status       string `json:"status"`
	Amount       string `json:"amount"`
	BillerID     string `json:"biller_id,omitempty"`
	BillNumber   string `json:"bill_number,omitempty"`
	TrxID        string `json:"trx_id,omitempty"`
	ValidationID string `json:"validation_id,omitempty"`
}

type rocketBillPayAuthHeaders struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// Rocket Bill Pay's wire protocol is merchant-specific. This profile maps
// semantic OpenLink fields to the exact names/paths in the bank-issued guide.
// It intentionally contains no default endpoint, field names or success codes.
type rocketBillPayContract struct {
	EndpointURL          string                       `json:"endpoint_url"`
	RequestMethod        string                       `json:"request_method"`
	RequestFormat        string                       `json:"request_format"`
	ResponseFormat       string                       `json:"response_format"`
	BillNumberPrefix     string                       `json:"bill_number_prefix,omitempty"`
	BillNumberLength     int                          `json:"bill_number_length"`
	BillNumberAlphabet   string                       `json:"bill_number_alphabet"`
	AmountFormat         string                       `json:"amount_format"`
	ResponseAmountFormat string                       `json:"response_amount_format"`
	AuthMode             string                       `json:"auth_mode"`
	AuthHeaders          rocketBillPayAuthHeaders     `json:"auth_headers,omitempty"`
	RequestFields        rocketBillPayRequestFields   `json:"request_fields"`
	ResponseFields       rocketBillPayResponseFields  `json:"response_fields"`
	SuccessValues        []string                     `json:"success_values"`
	PendingValues        []string                     `json:"pending_values"`
	NotFoundValues       []string                     `json:"not_found_values"`
	FailureValues        []string                     `json:"failure_values"`
}

type RocketBillPay struct {
	mode          string
	billerID      string
	apiUserID     string
	apiPassword   string
	authUsername  string
	authPassword  string
	contract      rocketBillPayContract
	client        *http.Client
}

type rocketBillPayResponse struct {
	status string
	amount int64
	billerID string
	billNumber string
	trxID string
	validationID string
}

func validRocketBillPayToken(value string, minLength, maxLength int) bool {
	return len(value) >= minLength && len(value) <= maxLength && isToken(value)
}

func validRocketBillPayOrderID(value string) bool {
	if len(value) != 32 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validRocketBillPayTrxID(value string) bool {
	if len(value) < 6 || len(value) > 64 || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func validRocketContractField(value string, max int) bool {
	if value == "" || len(value) > max {
		return false
	}
	for _, r := range value {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

func validDBBLAPIURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil ||
		u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" ||
		(u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "dutchbanglabank.com" ||
		strings.HasSuffix(host, ".dutchbanglabank.com") ||
		host == "dbbl.com" || strings.HasSuffix(host, ".dbbl.com")
}

func validRocketHeaderName(value string) bool {
	if value == "" || len(value) > 128 { return false }
	for _, r := range value {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || strings.ContainsRune("!#$%&'*+-.^_`|~", r)) {
			return false
		}
	}
	switch strings.ToLower(value) {
	case "host", "content-length", "content-type", "connection", "transfer-encoding", "cookie", "set-cookie", "accept", "authorization":
		return false
	}
	return true
}

func uniqueRocketValues(values []string) bool {
	if len(values) == 0 || len(values) > 20 {
		return false
	}
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" || len(value) > 64 {
			return false
		}
		if _, exists := seen[value]; exists {
			return false
		}
		seen[value] = struct{}{}
	}
	return true
}

func parseRocketBillPayContract(raw string) (rocketBillPayContract, error) {
	var contract rocketBillPayContract
	if strings.TrimSpace(raw) == "" || len(raw) > 4096 {
		return contract, errors.New("a DBBL-issued Bill Pay API mapping profile is required")
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&contract); err != nil {
		return contract, errors.New("Rocket Bill Pay contract profile is not valid JSON")
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return contract, errors.New("Rocket Bill Pay contract profile contains trailing data")
	}
	if !validDBBLAPIURL(contract.EndpointURL) {
		return contract, errors.New("Rocket Bill Pay endpoint must be an HTTPS URL on a DBBL-owned domain")
	}
	if contract.RequestMethod != http.MethodGet && contract.RequestMethod != http.MethodPost {
		return contract, errors.New("Rocket Bill Pay request method must be GET or POST")
	}
	if contract.RequestFormat != "json" && contract.RequestFormat != "form" {
		return contract, errors.New("Rocket Bill Pay request format must be json or form")
	}
	if contract.RequestMethod == http.MethodGet && contract.RequestFormat != "form" {
		return contract, errors.New("Rocket Bill Pay GET requests must use the explicitly mapped form/query encoding")
	}
	if contract.ResponseFormat != "json" {
		return contract, errors.New("Rocket Bill Pay currently requires the DBBL contract to specify JSON responses")
	}
	if contract.BillNumberLength < 8 || contract.BillNumberLength > 30 ||
		len(contract.BillNumberPrefix) > contract.BillNumberLength-6 ||
		(contract.BillNumberPrefix != "" && !validRocketBillPayToken(contract.BillNumberPrefix, 1, 24)) {
		return contract, errors.New("Rocket Bill Pay bill number length or prefix is invalid")
	}
	var billAlphabet string
	switch contract.BillNumberAlphabet {
	case "digits":
		billAlphabet = "0123456789"
	case "uppercase":
		billAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	case "alphanumeric":
		billAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	default:
		return contract, errors.New("Rocket Bill Pay bill number alphabet must be digits, uppercase or alphanumeric")
	}
	for _, r := range contract.BillNumberPrefix {
		if !strings.ContainsRune(billAlphabet, r) {
			return contract, errors.New("Rocket Bill Pay bill number prefix contains characters outside the configured alphabet")
		}
	}
	switch contract.AmountFormat {
	case "decimal_string", "decimal_number", "paisa_integer", "taka_integer":
	default:
		return contract, errors.New("Rocket Bill Pay amount format must be explicit")
	}
	switch contract.ResponseAmountFormat {
	case "decimal_taka", "paisa_integer", "taka_integer":
	default:
		return contract, errors.New("Rocket Bill Pay response amount format must be explicit")
	}
	if contract.AuthMode != "http_basic" && contract.AuthMode != "body_fields" && contract.AuthMode != "http_headers" {
		return contract, errors.New("Rocket Bill Pay authentication mode must be http_basic, body_fields or http_headers")
	}
	fields := contract.RequestFields
	requestNames := []string{fields.BillerID, fields.BillNumber, fields.Amount, fields.TrxID, fields.APIUserID, fields.APIPassword}
	if contract.AuthMode == "body_fields" {
		requestNames = append(requestNames, fields.AuthUsername, fields.AuthPassword)
	}
	seenRequestNames := make(map[string]struct{}, len(requestNames))
	for _, field := range requestNames {
		if !validRocketContractField(field, 64) || strings.Contains(field, ".") {
			return contract, errors.New("Rocket Bill Pay request field mapping is incomplete or invalid")
		}
		if _, exists := seenRequestNames[field]; exists {
			return contract, errors.New("Rocket Bill Pay request field mappings must be unique")
		}
		seenRequestNames[field] = struct{}{}
	}
	switch contract.AuthMode {
	case "http_basic":
		// AuthUsername/AuthPassword credentials are carried only in the HTTP
		// Authorization header; no extra body field names are needed.
	case "http_headers":
		if !validRocketHeaderName(contract.AuthHeaders.Username) || !validRocketHeaderName(contract.AuthHeaders.Password) ||
			strings.EqualFold(contract.AuthHeaders.Username, contract.AuthHeaders.Password) {
			return contract, errors.New("custom HTTP authentication requires two distinct valid header names")
		}
	}
	responses := contract.ResponseFields
	for _, field := range []string{responses.Status, responses.Amount, responses.BillerID, responses.BillNumber, responses.TrxID} {
		if !validRocketContractField(field, 128) {
			return contract, errors.New("Rocket Bill Pay success response must map status, amount, biller ID, bill number and TrxID")
		}
	}
	if responses.ValidationID != "" && !validRocketContractField(responses.ValidationID, 128) {
		return contract, errors.New("Rocket Bill Pay validation ID response path is invalid")
	}
	if !uniqueRocketValues(contract.SuccessValues) || !uniqueRocketValues(contract.NotFoundValues) {
		return contract, errors.New("Rocket Bill Pay success and not-found response values must be explicitly configured")
	}
	for _, values := range [][]string{contract.PendingValues, contract.FailureValues} {
		if len(values) > 20 {
			return contract, errors.New("Rocket Bill Pay response value list is too large")
		}
		for _, value := range values {
			if strings.TrimSpace(value) == "" || len(value) > 64 {
				return contract, errors.New("Rocket Bill Pay response value is invalid")
			}
		}
	}
	all := make(map[string]string)
	for group, values := range map[string][]string{
		"success": contract.SuccessValues, "pending": contract.PendingValues,
		"not_found": contract.NotFoundValues, "failure": contract.FailureValues,
	} {
		for _, value := range values {
			key := strings.ToLower(strings.TrimSpace(value))
			if previous, exists := all[key]; exists {
				return contract, fmt.Errorf("Rocket Bill Pay status %q is assigned to both %s and %s", key, previous, group)
			}
			all[key] = group
		}
	}
	return contract, nil
}

func NewRocketBillPay(mode string, set ProviderCredentialSet) (*RocketBillPay, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "sandbox" && mode != "live" {
		return nil, errors.New("Rocket Bill Pay mode must be sandbox or live")
	}
	contract, err := parseRocketBillPayContract(set.RocketContractJSON)
	if err != nil {
		return nil, err
	}
	if !validateProviderSecret(set.RocketBillerID, 96) ||
		!validateProviderSecret(set.RocketAPIUserID, 128) ||
		!validateProviderSecret(set.RocketAPIPassword, 256) ||
		!validateProviderSecret(set.RocketAuthUsername, 128) ||
		!validateProviderSecret(set.RocketAuthPassword, 256) {
		return nil, errors.New("Rocket Bill Pay requires the DBBL-issued biller ID, API credentials and authentication credentials")
	}
	return &RocketBillPay{
		mode: mode, billerID: strings.TrimSpace(set.RocketBillerID),
		apiUserID: strings.TrimSpace(set.RocketAPIUserID), apiPassword: set.RocketAPIPassword,
		authUsername: strings.TrimSpace(set.RocketAuthUsername), authPassword: set.RocketAuthPassword,
		contract: contract,
		client: &http.Client{
			Timeout: 12 * time.Second,
			Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}},
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (c *RocketBillPay) BillerID() string {
	if c == nil { return "" }
	return c.billerID
}

func (c *RocketBillPay) GenerateBillNumber() (string, error) {
	if c == nil {
		return "", errors.New("Rocket Bill Pay is not configured")
	}
	var alphabet string
	switch c.contract.BillNumberAlphabet {
	case "digits":
		alphabet = "0123456789"
	case "uppercase":
		alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	case "alphanumeric":
		alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	default:
		return "", errors.New("Rocket Bill Pay bill number alphabet is invalid")
	}
	suffixLength := c.contract.BillNumberLength - len(c.contract.BillNumberPrefix)
	var suffix strings.Builder
	suffix.Grow(suffixLength)
	limit := big.NewInt(int64(len(alphabet)))
	for i := 0; i < suffixLength; i++ {
		index, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", errors.New("could not generate a unique Rocket bill number")
		}
		suffix.WriteByte(alphabet[index.Int64()])
	}
	billNumber := c.contract.BillNumberPrefix + suffix.String()
	if !validRocketBillPayToken(billNumber, 8, 30) {
		return "", errors.New("generated Rocket bill number is invalid")
	}
	return billNumber, nil
}

func (c *RocketBillPay) CreateSession(context.Context, Order, Customer, string) (ProviderSession, error) {
	return ProviderSession{}, errors.New("Rocket Bill Pay uses a bill reference and customer TrxID; it does not create a hosted wallet session")
}

func (c *RocketBillPay) ValidateTransaction(context.Context, string) (ProviderValidation, error) {
	return ProviderValidation{}, errors.New("Rocket Bill Pay validation requires the stored bill order and customer TrxID")
}

func (c *RocketBillPay) QueryTransaction(context.Context, string) (ProviderValidation, bool, error) {
	return ProviderValidation{}, false, errors.New("Rocket Bill Pay reconciliation requires an order-bound customer TrxID")
}

func rocketJSONValue(root any, path string) (any, bool) {
	var current any = root
	for _, part := range strings.Split(path, ".") {
		object, ok := current.(map[string]any)
		if !ok { return nil, false }
		current, ok = object[part]
		if !ok { return nil, false }
	}
	return current, true
}

func rocketValueString(root any, path string) (string, bool) {
	if path == "" { return "", false }
	value, ok := rocketJSONValue(root, path)
	if !ok || value == nil { return "", false }
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v), true
	case json.Number:
		return v.String(), true
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true
	default:
		return "", false
	}
}

func parseRocketAmountMinor(value any, format string) (int64, error) {
	var raw string
	switch v := value.(type) {
	case string:
		raw = strings.TrimSpace(v)
	case json.Number:
		raw = v.String()
	case float64:
		raw = strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return 0, errors.New("DBBL response amount is not a number")
	}
	if raw == "" || strings.ContainsAny(raw, ", +-") {
		return 0, errors.New("DBBL response amount has an invalid format")
	}
	if format == "paisa_integer" {
		if strings.Contains(raw, ".") { return 0, errors.New("DBBL paisa amount must be an integer") }
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 0 || value > maxAmountMinor { return 0, errors.New("DBBL response amount is out of range") }
		return value, nil
	}
	if format == "taka_integer" {
		if strings.Contains(raw, ".") { return 0, errors.New("DBBL whole-BDT amount must be an integer") }
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 0 || value > maxAmountMinor/100 { return 0, errors.New("DBBL response amount is out of range") }
		return value * 100, nil
	}
	if format != "decimal_taka" { return 0, errors.New("unsupported DBBL response amount format") }
	parts := strings.Split(raw, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, errors.New("DBBL response amount has an invalid format")
	}
	for _, r := range parts[0] {
		if r < '0' || r > '9' { return 0, errors.New("DBBL response amount has an invalid format") }
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || whole > maxAmountMinor/100 {
		return 0, errors.New("DBBL response amount is out of range")
	}
	fraction := "00"
	if len(parts) == 2 {
		if len(parts[1]) == 0 || len(parts[1]) > 2 {
			return 0, errors.New("DBBL response amount must have at most two decimal places")
		}
		for _, r := range parts[1] {
			if r < '0' || r > '9' { return 0, errors.New("DBBL response amount has an invalid format") }
		}
		fraction = parts[1]
		if len(fraction) == 1 { fraction += "0" }
	}
	frac, _ := strconv.ParseInt(fraction, 10, 64)
	return whole*100 + frac, nil
}

func rocketAmountRequestValue(amountMinor int64, format string) (any, error) {
	switch format {
	case "decimal_string":
		return amountString(amountMinor), nil
	case "decimal_number":
		return json.Number(amountString(amountMinor)), nil
	case "paisa_integer":
		return json.Number(strconv.FormatInt(amountMinor, 10)), nil
	case "taka_integer":
		if amountMinor%100 != 0 {
			return nil, errors.New("DBBL contract requires whole-BDT bill amounts; this order contains paisa")
		}
		return json.Number(strconv.FormatInt(amountMinor/100, 10)), nil
	default:
		return nil, errors.New("unsupported Rocket Bill Pay amount format")
	}
}

func (c *RocketBillPay) requestValues(order Order, trxID string) (map[string]any, error) {
	f := c.contract.RequestFields
	amount, err := rocketAmountRequestValue(order.AmountMinor, c.contract.AmountFormat)
	if err != nil { return nil, err }
	values := map[string]any{
		f.BillerID: c.billerID,
		f.BillNumber: order.BillNumber,
		f.Amount: amount,
		f.TrxID: trxID,
		f.APIUserID: c.apiUserID,
		f.APIPassword: c.apiPassword,
	}
	if c.contract.AuthMode == "body_fields" {
		values[f.AuthUsername] = c.authUsername
		values[f.AuthPassword] = c.authPassword
	}
	return values, nil
}

func (c *RocketBillPay) call(ctx context.Context, order Order, trxID string) (rocketBillPayResponse, error) {
	var result rocketBillPayResponse
	if c == nil || c.client == nil || !validRocketBillPayTrxID(trxID) ||
		order.Provider != "rocketbillpay" || order.Currency != "BDT" ||
		order.AmountMinor < minAmountMinor || order.AmountMinor > maxAmountMinor ||
		!validRocketBillPayOrderID(order.ID) || !validRocketBillPayToken(order.TransactionID, 1, 30) ||
		!validRocketBillPayToken(order.BillNumber, 8, 30) || len(order.BillNumber) != c.contract.BillNumberLength ||
		!strings.HasPrefix(order.BillNumber, c.contract.BillNumberPrefix) {
		return result, errors.New("invalid Rocket Bill Pay verification request")
	}
	values, err := c.requestValues(order, trxID)
	if err != nil { return result, err }
	var body io.Reader
	requestURL := c.contract.EndpointURL
	if c.contract.RequestMethod == http.MethodGet {
		form := url.Values{}
		for key, value := range values { form.Set(key, fmt.Sprint(value)) }
		parsed, parseErr := url.Parse(requestURL)
		if parseErr != nil { return result, errors.New("invalid Rocket Bill Pay endpoint URL") }
		parsed.RawQuery = form.Encode()
		requestURL = parsed.String()
	} else if c.contract.RequestFormat == "json" {
		encoded, err := json.Marshal(values)
		if err != nil { return result, errors.New("could not encode Rocket Bill Pay request") }
		body = bytes.NewReader(encoded)
	} else {
		form := url.Values{}
		for key, value := range values { form.Set(key, fmt.Sprint(value)) }
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, c.contract.RequestMethod, requestURL, body)
	if err != nil { return result, errors.New("could not create Rocket Bill Pay request") }
	if c.contract.RequestMethod == http.MethodPost {
		if c.contract.RequestFormat == "json" {
			req.Header.Set("Content-Type", "application/json")
		} else {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	switch c.contract.AuthMode {
	case "http_basic":
		req.SetBasicAuth(c.authUsername, c.authPassword)
	case "http_headers":
		req.Header.Set(c.contract.AuthHeaders.Username, c.authUsername)
		req.Header.Set(c.contract.AuthHeaders.Password, c.authPassword)
	}
	resp, err := c.client.Do(req)
	if err != nil { return result, errors.New("Rocket Bill Pay status request failed") }
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		return result, fmt.Errorf("Rocket Bill Pay returned HTTP %d", resp.StatusCode)
	}
	limited := io.LimitReader(resp.Body, maxRocketBillPayResponse+1)
	data, err := io.ReadAll(limited)
	if err != nil || len(data) == 0 || len(data) > maxRocketBillPayResponse {
		return result, errors.New("Rocket Bill Pay response is empty, invalid or too large")
	}
	defer zeroBytes(data)
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var payload any
	if err := decoder.Decode(&payload); err != nil {
		return result, errors.New("Rocket Bill Pay response is not valid JSON")
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return result, errors.New("Rocket Bill Pay response contains trailing data")
	}
	status, ok := rocketValueString(payload, c.contract.ResponseFields.Status)
	if !ok || status == "" {
		return result, errors.New("Rocket Bill Pay response omitted its configured status field")
	}
	result.status = strings.ToLower(strings.TrimSpace(status))
	_, amountPresent := rocketJSONValue(payload, c.contract.ResponseFields.Amount)
	if amountPresent {
		amountValue, _ := rocketJSONValue(payload, c.contract.ResponseFields.Amount)
		result.amount, err = parseRocketAmountMinor(amountValue, c.contract.ResponseAmountFormat)
		if err != nil || result.amount < 0 || result.amount > maxAmountMinor {
			return result, errors.New("Rocket Bill Pay returned an invalid BDT amount")
		}
	} else if rocketContains(c.contract.SuccessValues, result.status) {
		return result, errors.New("Rocket Bill Pay success response omitted the configured BDT amount")
	}
	// Not-found, pending and failure responses commonly omit transaction
	// metadata. Those states must remain non-fulfilling and can be parsed
	// without fabricating an amount or validation reference.
	if rocketContains(c.contract.SuccessValues, result.status) {
		if c.contract.ResponseFields.BillerID != "" {
			result.billerID, ok = rocketValueString(payload, c.contract.ResponseFields.BillerID)
			if !ok || result.billerID == "" { return result, errors.New("Rocket Bill Pay success response omitted the configured biller ID") }
		}
		if c.contract.ResponseFields.BillNumber != "" {
			result.billNumber, ok = rocketValueString(payload, c.contract.ResponseFields.BillNumber)
			if !ok || result.billNumber == "" { return result, errors.New("Rocket Bill Pay success response omitted the configured bill number") }
		}
		if c.contract.ResponseFields.TrxID != "" {
			result.trxID, ok = rocketValueString(payload, c.contract.ResponseFields.TrxID)
			if !ok || result.trxID == "" { return result, errors.New("Rocket Bill Pay success response omitted the configured transaction ID") }
		}
	}
	if c.contract.ResponseFields.ValidationID != "" {
		result.validationID, _ = rocketValueString(payload, c.contract.ResponseFields.ValidationID)
	}
	return result, nil
}

func rocketContains(values []string, value string) bool {
	for _, candidate := range values {
		if strings.EqualFold(strings.TrimSpace(candidate), value) { return true }
	}
	return false
}

// TestCredentials sends a read-only query for a cryptographically random
// non-existent bill/transaction reference. A configured not-found response
// demonstrates endpoint/authentication reachability; it is not sandbox
// payment acceptance and cannot enable live payments by itself.
func (c *RocketBillPay) TestCredentials(ctx context.Context) error {
	bill, err := newTransactionID()
	if err != nil { return errors.New("could not generate Rocket Bill Pay probe reference") }
	trx, err := newTransactionID()
	if err != nil { return errors.New("could not generate Rocket Bill Pay probe transaction") }
	billNumber, err := c.GenerateBillNumber()
	if err != nil {
		return errors.New("could not generate Rocket Bill Pay probe bill number")
	}
	order := Order{
		ID: "00000000000000000000000000000000", Provider: "rocketbillpay",
		TransactionID: bill, BillNumber: billNumber, AmountMinor: minAmountMinor, Currency: "BDT",
	}
	result, err := c.call(ctx, order, trx)
	if err != nil { return errors.New("Rocket Bill Pay read-only credential/connectivity probe failed") }
	if !rocketContains(c.contract.NotFoundValues, result.status) {
		return errors.New("Rocket Bill Pay probe did not return the configured not-found status; credentials and contract mapping were not accepted")
	}
	return nil
}

func rocketValidationID(orderID, trxID string) string {
	sum := sha256.Sum256([]byte("OpenLink Rocket Bill Pay v1:" + orderID + ":" + trxID))
	return hex.EncodeToString(sum[:])
}

func (c *RocketBillPay) VerifyBillPayment(ctx context.Context, order Order, trxID string) (ProviderValidation, bool, error) {
	var validation ProviderValidation
	if !validRocketBillPayTrxID(trxID) {
		return validation, false, errors.New("enter a valid Rocket transaction ID")
	}
	result, err := c.call(ctx, order, trxID)
	if err != nil { return validation, false, err }
	if rocketContains(c.contract.NotFoundValues, result.status) {
		return validation, false, nil
	}
	if rocketContains(c.contract.PendingValues, result.status) {
		return ProviderValidation{Provider: "rocketbillpay", TranID: order.TransactionID, Status: "PENDING"}, false, nil
	}
	if rocketContains(c.contract.FailureValues, result.status) {
		return ProviderValidation{Provider: "rocketbillpay", TranID: order.TransactionID, Status: "FAILED"}, false, nil
	}
	if !rocketContains(c.contract.SuccessValues, result.status) {
		return validation, false, errors.New("Rocket Bill Pay returned an unrecognised status; payment remains unconfirmed")
	}
	if result.amount != order.AmountMinor {
		return validation, false, errors.New("Rocket Bill Pay received amount does not exactly match the order amount")
	}
	if result.billerID != "" && result.billerID != c.billerID {
		return validation, false, errors.New("Rocket Bill Pay response biller ID does not match this merchant")
	}
	if result.billNumber != order.BillNumber {
		return validation, false, errors.New("Rocket Bill Pay response bill number does not match this order")
	}
	if result.trxID != "" && result.trxID != trxID {
		return validation, false, errors.New("Rocket Bill Pay response transaction ID does not match the submitted TrxID")
	}
	validationID := result.validationID
	if !validRocketBillPayToken(validationID, 1, 128) { validationID = rocketValidationID(order.ID, trxID) }
	return ProviderValidation{
		Provider: "rocketbillpay", ValID: validationID,
		TranID: order.TransactionID, BankTransactionID: trxID,
		AmountMinor: order.AmountMinor, Currency: "BDT",
		Status: "VALIDATED", RiskLevel: "0", PaymentChannel: "Rocket Bill Pay",
	}, true, nil
}

func (c *RocketBillPay) QueryOrder(ctx context.Context, order Order) (ProviderValidation, bool, error) {
	if order.Provider != "rocketbillpay" || !validRocketBillPayTrxID(order.PendingTransactionID) {
		return ProviderValidation{}, false, nil
	}
	return c.VerifyBillPayment(ctx, order, order.PendingTransactionID)
}

func (c *RocketBillPay) StartRefund(context.Context, Order, string, int64, string) (RefundStartResult, error) {
	return RefundStartResult{}, errors.New("Rocket Bill Pay refund automation is unavailable until DBBL supplies a refund/reversal API contract")
}

func (c *RocketBillPay) QueryRefund(context.Context, string) (RefundStatusResult, error) {
	return RefundStatusResult{}, errors.New("Rocket Bill Pay refund status must be reconciled with DBBL under the merchant agreement")
}
