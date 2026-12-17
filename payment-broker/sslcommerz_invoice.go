package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

func validSSLCommerzInvoiceID(value string) bool {
	if len(value) == 0 || len(value) > 50 {
		return false
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

type invoiceCreateResponse struct {
	Status          string `json:"status"`
	ErrorReason     string `json:"error_reason"`
	InvoiceRefer    string `json:"invoice_refer"`
	InvoiceID       string `json:"invoice_id"`
	PayURL          string `json:"pay_url"`
	QRImagePayURL   string `json:"qr_image_pay_url"`
	BanglaQRCode    string `json:"bangla_qr_code"`
}

type invoiceStatusResponse struct {
	APIConnect   string `json:"APIConnect"`
	Status       string `json:"status"`
	FailedReason string `json:"failedreason"`
	Refer        string `json:"refer"`
	InvoiceID    string `json:"invoice_id"`
	PaymentStatus string `json:"payment_status"`
}

// createInvoice uses only the documented SSLCOMMERZ Invoice API. The Bangla QR
// payload is persisted with the order so the broker can render it locally.
func (c *SSLCommerz) createInvoice(ctx context.Context, order Order, customer Customer, token string) (ProviderSession, error) {
	if c.invoiceRefer == "" || !isToken(c.invoiceRefer) || len(c.invoiceRefer) > 30 {
		return ProviderSession{}, errors.New("SSLCOMMERZ Invoice API refer is not configured")
	}
	if order.AmountMinor < minAmountMinor || order.AmountMinor > maxAmountMinor ||
		order.Currency != "BDT" || len(order.ID) != 32 || !isToken(order.ID) || strings.ToLower(order.ID) != order.ID ||
		!isToken(order.TransactionID) || len(order.TransactionID) > 30 {
		return ProviderSession{}, errors.New("invalid OpenLink order for SSLCOMMERZ Invoice API")
	}
	if strings.TrimSpace(customer.Name) == "" || len(customer.Name) > 50 ||
		strings.TrimSpace(customer.Email) == "" || len(customer.Email) > 50 ||
		strings.TrimSpace(customer.Phone) == "" || len(customer.Phone) > 20 {
		return ProviderSession{}, errors.New("SSLCOMMERZ Invoice API requires a valid customer name, email and phone")
	}
	publicBase := strings.TrimRight(cPublicURL(ctx), "/")
	if !strings.HasPrefix(publicBase, "https://") {
		return ProviderSession{}, errors.New("payment broker public HTTPS URL is missing")
	}
	ipnURL := publicBase + "/ipn/sslcommerz"
	if len(ipnURL) > 255 {
		return ProviderSession{}, errors.New("payment broker IPN URL exceeds the SSLCOMMERZ 255-character limit")
	}

	form := url.Values{}
	form.Set("store_id", c.storeID)
	form.Set("store_passwd", c.password)
	form.Set("refer", c.invoiceRefer)
	form.Set("total_amount", amountString(order.AmountMinor))
	form.Set("currency", "BDT")
	form.Set("tran_id", order.TransactionID)
	form.Set("acct_no", order.ID)
	form.Set("product_name", "OpenLink Wi-Fi voucher")
	form.Set("product_category", "topup")
	form.Set("product_profile", "non-physical-goods")
	form.Set("shipping_method", "NO")
	form.Set("num_of_item", "1")
	form.Set("ipn_url", ipnURL)
	if c.banglaQREnabled {
		form.Set("is_bangla_qr_enabled", "YES")
	} else {
		form.Set("is_bangla_qr_enabled", "NO")
	}
	if customer.Name != "" { form.Set("cus_name", customer.Name) }
	if customer.Email != "" { form.Set("cus_email", customer.Email) }
	if customer.Phone != "" { form.Set("cus_phone", customer.Phone) }
	if customer.Address != "" { form.Set("cus_add1", customer.Address) }
	if customer.City != "" { form.Set("cus_city", customer.City) }
	if customer.Postcode != "" { form.Set("cus_postcode", customer.Postcode) }
	form.Set("cus_country", "Bangladesh")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/gwprocess/v4/invoice.php", strings.NewReader(form.Encode()))
	if err != nil { return ProviderSession{}, errors.New("could not create SSLCOMMERZ Invoice API request") }
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil { return ProviderSession{}, errors.New("SSLCOMMERZ Invoice API request failed") }
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return ProviderSession{}, fmt.Errorf("SSLCOMMERZ Invoice API returned HTTP %d", resp.StatusCode)
	}
	var result invoiceCreateResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&result); err != nil {
		return ProviderSession{}, errors.New("SSLCOMMERZ Invoice API returned invalid JSON")
	}
	if strings.ToLower(result.Status) != "success" ||
		(result.InvoiceRefer != "" && result.InvoiceRefer != c.invoiceRefer) ||
		!validSSLCommerzInvoiceID(result.InvoiceID) ||
		!validGatewayURL(result.PayURL, c.host) {
		return ProviderSession{}, errors.New("SSLCOMMERZ did not return a valid invoice and payment URL")
	}
	banglaQRData := ""
	if c.banglaQREnabled {
		if result.BanglaQRCode == "" || len(result.BanglaQRCode) > 500 {
			return ProviderSession{}, errors.New("SSLCOMMERZ did not return the requested Bangla QR payload")
		}
		for _, r := range result.BanglaQRCode {
			if r < 0x20 || r == 0x7f {
				return ProviderSession{}, errors.New("SSLCOMMERZ returned a Bangla QR payload with control characters")
			}
		}
		banglaQRData = result.BanglaQRCode
	}
	return ProviderSession{
		GatewayURL: publicBase + "/invoice/" + url.PathEscape(token),
		InvoiceID: result.InvoiceID,
		InvoicePaymentURL: result.PayURL,
		BanglaQRData: banglaQRData,
	}, nil
}

// QueryOrder is called only by a signed router status request or the public
// checkout status endpoint. Invoice success is checked again against the
// standard transaction query/validation API before it can be marked paid.
func (c *SSLCommerz) QueryOrder(ctx context.Context, order Order) (ProviderValidation, bool, error) {
	if order.InvoiceID == "" {
		return c.QueryTransaction(ctx, order.TransactionID)
	}
	if c.invoiceRefer == "" || !validSSLCommerzInvoiceID(order.InvoiceID) ||
		!isToken(order.TransactionID) {
		return ProviderValidation{}, false, errors.New("stored SSLCOMMERZ invoice reference is invalid")
	}
	form := url.Values{}
	form.Set("store_id", c.storeID)
	form.Set("store_passwd", c.password)
	form.Set("refer", c.invoiceRefer)
	form.Set("invoice_id", order.InvoiceID)
	form.Set("action", "invoicePaymentStatus")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/validator/api/v4/", strings.NewReader(form.Encode()))
	if err != nil { return ProviderValidation{}, false, errors.New("could not create SSLCOMMERZ invoice status request") }
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil { return ProviderValidation{}, false, errors.New("SSLCOMMERZ invoice status request failed") }
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return ProviderValidation{}, false, fmt.Errorf("SSLCOMMERZ invoice status returned HTTP %d", resp.StatusCode)
	}
	var result invoiceStatusResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&result); err != nil {
		return ProviderValidation{}, false, errors.New("SSLCOMMERZ invoice status returned invalid JSON")
	}
	if result.APIConnect != "DONE" || strings.ToLower(result.Status) != "success" ||
		(result.InvoiceID != "" && result.InvoiceID != order.InvoiceID) || result.Refer != c.invoiceRefer {
		return ProviderValidation{}, false, errors.New("SSLCOMMERZ invoice status response failed authentication or reference checks")
	}
	switch strings.ToUpper(strings.TrimSpace(result.PaymentStatus)) {
	case "PENDING":
		return ProviderValidation{
			Provider: "sslcommerz", TranID: order.TransactionID,
			AmountMinor: order.AmountMinor, Currency: "BDT", Status: "PENDING",
		}, true, nil
	case "FAILED":
		return ProviderValidation{
			Provider: "sslcommerz", TranID: order.TransactionID,
			AmountMinor: order.AmountMinor, Currency: "BDT", Status: "FAILED",
		}, true, nil
	case "VALID":
		validation, found, err := c.QueryTransaction(ctx, order.TransactionID)
		if err != nil { return ProviderValidation{}, false, err }
		if !found || (validation.Status != "VALID" && validation.Status != "VALIDATED") ||
			validation.TranID != order.TransactionID ||
			validation.AmountMinor != order.AmountMinor ||
			validation.Currency != order.Currency {
			return ProviderValidation{}, false, errors.New("SSLCOMMERZ invoice is paid but transaction validation does not match the OpenLink order")
		}
		return validation, true, nil
	default:
		return ProviderValidation{}, false, errors.New("SSLCOMMERZ returned an unsupported invoice payment status")
	}
}
