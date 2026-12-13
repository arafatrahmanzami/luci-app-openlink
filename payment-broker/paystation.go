package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// PayStation is an independent hosted aggregator. OpenLink redirects the
// customer to the provider and trusts only its server-to-server status API.
type PayStation struct {
	merchantID string
	password string
	baseURL string
	host string
	client *http.Client
}

type payStationInitiateResponse struct {
	StatusCode string `json:"status_code"`
	Status string `json:"status"`
	PaymentAmount string `json:"payment_amount"`
	InvoiceNumber string `json:"invoice_number"`
	PaymentURL string `json:"payment_url"`
}
type payStationStatusResponse struct {
	StatusCode string `json:"status_code"`
	Status string `json:"status"`
	Data *payStationStatusData `json:"data,omitempty"`
}
type payStationStatusData struct {
	InvoiceNumber string `json:"invoice_number"`
	TransactionID string `json:"trx_id"`
	TransactionStatus string `json:"trx_status"`
	PaymentAmount json.RawMessage `json:"payment_amount"`
	Currency string `json:"currency,omitempty"`
	PaymentMethod string `json:"payment_method"`
	Reference string `json:"reference"`
}

func NewPayStation(mode, merchantID, password string) (*PayStation, error) {
	var baseURL, host string
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "sandbox": baseURL, host = "https://sandbox.paystation.com.bd", "sandbox.paystation.com.bd"
	case "live": baseURL, host = "https://api.paystation.com.bd", "api.paystation.com.bd"
	default: return nil, errors.New("PayStation mode must be sandbox or live")
	}
	merchantID, password = strings.TrimSpace(merchantID), strings.TrimSpace(password)
	if !validateProviderSecret(merchantID, 96) || !validateProviderSecret(password, 256) {
		return nil, errors.New("PayStation merchant credentials are incomplete")
	}
	client := &http.Client{Timeout: 15*time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	return &PayStation{merchantID:merchantID,password:password,baseURL:baseURL,host:host,client:client},nil
}

// The public v1 endpoint can return 2001 for an unknown invoice as well as an
// invalid merchant token. This is only a connectivity/response-shape probe, not
// proof that the merchant password is correct. The password is checked by
// /initiate-payment; sandbox acceptance still requires a server-verified order.
func (c *PayStation) TestCredentials(ctx context.Context) error {
	probe, err := newTransactionID()
	if err != nil { return errors.New("could not generate PayStation connectivity probe") }
	form := url.Values{"invoice_number":{probe}}
	req, err := http.NewRequestWithContext(ctx,http.MethodPost,c.baseURL+"/transaction-status",strings.NewReader(form.Encode()))
	if err != nil { return errors.New("could not create PayStation connectivity probe") }
	req.Header.Set("Accept","application/json")
	req.Header.Set("Content-Type","application/x-www-form-urlencoded")
	req.Header.Set("merchantId",c.merchantID)
	resp,err:=c.client.Do(req)
	if err!=nil{return errors.New("PayStation status API is unreachable")}
	defer resp.Body.Close()
	if resp.StatusCode!=http.StatusOK{_,_=io.Copy(io.Discard,io.LimitReader(resp.Body,4096));return fmt.Errorf("PayStation status API returned HTTP %d",resp.StatusCode)}
	var result payStationStatusResponse
	if err:=json.NewDecoder(io.LimitReader(resp.Body,64*1024)).Decode(&result);err!=nil{return errors.New("PayStation returned invalid status-probe JSON")}
	if result.StatusCode=="200" && strings.EqualFold(result.Status,"success") && result.Data==nil{return nil}
	if result.StatusCode=="2001" && strings.EqualFold(result.Status,"failed"){return nil}
	return fmt.Errorf("PayStation status probe returned code %q",safeLogToken(result.StatusCode))
}

func (c *PayStation) CreateSession(ctx context.Context, order Order, customer Customer, token string) (ProviderSession,error) {
	if order.Provider!="paystation"||order.Currency!="BDT"||order.AmountMinor<minAmountMinor||order.AmountMinor>maxAmountMinor||order.AmountMinor%100!=0||!isToken(order.TransactionID)||!isToken(token){
		return ProviderSession{},errors.New("invalid PayStation order")
	}
	if err:=validatePayStationCustomer(customer);err!=nil{return ProviderSession{},err}
	callbackBase:=strings.TrimRight(cPublicURL(ctx),"/")
	if !strings.HasPrefix(callbackBase,"https://"){return ProviderSession{},errors.New("PayStation callback requires the public HTTPS broker URL")}
	form:=url.Values{
		"merchantId":{c.merchantID},"password":{c.password},"invoice_number":{order.TransactionID},
		"currency":{"BDT"},"payment_amount":{strconv.FormatInt(order.AmountMinor/100,10)},
		"pay_with_charge":{"0"},"reference":{order.TransactionID},
		"cust_name":{strings.TrimSpace(customer.Name)},"cust_phone":{strings.TrimSpace(customer.Phone)},
		"cust_email":{strings.TrimSpace(customer.Email)},
		"callback_url":{callbackBase+"/return/"+url.PathEscape(token)},
		"checkout_items":{"OpenLink Wi-Fi access voucher"},
	}
	if address:=strings.TrimSpace(customer.Address);address!=""{form.Set("cust_address",address)}
	req,err:=http.NewRequestWithContext(ctx,http.MethodPost,c.baseURL+"/initiate-payment",strings.NewReader(form.Encode()))
	if err!=nil{return ProviderSession{},errors.New("could not create PayStation checkout request")}
	req.Header.Set("Accept","application/json")
	req.Header.Set("Content-Type","application/x-www-form-urlencoded")
	resp,err:=c.client.Do(req)
	if err!=nil{return ProviderSession{},errors.New("PayStation payment initiation request failed")}
	defer resp.Body.Close()
	if resp.StatusCode!=http.StatusOK{_,_=io.Copy(io.Discard,io.LimitReader(resp.Body,4096));return ProviderSession{},fmt.Errorf("PayStation payment initiation returned HTTP %d",resp.StatusCode)}
	var result payStationInitiateResponse
	if err:=json.NewDecoder(io.LimitReader(resp.Body,64*1024)).Decode(&result);err!=nil{return ProviderSession{},errors.New("PayStation returned invalid checkout response")}
	if result.StatusCode!="200"||!strings.EqualFold(result.Status,"success"){return ProviderSession{},errors.New("PayStation rejected payment initiation")}
	if result.InvoiceNumber==""||len(result.InvoiceNumber)>80||!isToken(result.InvoiceNumber)||!validGatewayURL(result.PaymentURL,c.host){
		return ProviderSession{},errors.New("PayStation returned invalid invoice number or hosted checkout URL")
	}
	amount,err:=parseBDTMinor(result.PaymentAmount)
	if err!=nil||amount!=order.AmountMinor{return ProviderSession{},errors.New("PayStation checkout amount does not match the saved BDT order")}
	return ProviderSession{SessionKey:result.InvoiceNumber,GatewayURL:result.PaymentURL},nil
}

func parsePayStationAmount(raw json.RawMessage)(int64,error){
	if len(raw)==0{return 0,errors.New("PayStation transaction omitted payment amount")}
	var asString string
	if json.Unmarshal(raw,&asString)==nil{return parseBDTMinor(asString)}
	var value json.Number
	dec:=json.NewDecoder(strings.NewReader(string(raw)));dec.UseNumber()
	if err:=dec.Decode(&value);err!=nil{return 0,errors.New("PayStation returned invalid payment amount")}
	return parseBDTMinor(value.String())
}

func normalizePayStationChannel(value string)(string,error){
	switch strings.ToLower(strings.TrimSpace(value)){
	case "bkash":return "bKash",nil
	case "nagad":return "Nagad",nil
	case "rocket":return "Rocket",nil
	case "upay":return "Upay",nil
	case "mastercard":return "Mastercard",nil
	case "visa":return "Visa",nil
	default:return "",fmt.Errorf("PayStation returned unsupported payment method %q",safeLogToken(value))
	}
}

func (c *PayStation) queryStatus(ctx context.Context,invoice string)(payStationStatusResponse,bool,error){
	if invoice==""||len(invoice)>80||!isToken(invoice){return payStationStatusResponse{},false,errors.New("invalid PayStation invoice number")}
	form:=url.Values{"invoice_number":{invoice}}
	req,err:=http.NewRequestWithContext(ctx,http.MethodPost,c.baseURL+"/transaction-status",strings.NewReader(form.Encode()))
	if err!=nil{return payStationStatusResponse{},false,errors.New("could not create PayStation status request")}
	req.Header.Set("Accept","application/json")
	req.Header.Set("Content-Type","application/x-www-form-urlencoded")
	req.Header.Set("merchantId",c.merchantID)
	resp,err:=c.client.Do(req)
	if err!=nil{return payStationStatusResponse{},false,errors.New("PayStation transaction-status request failed")}
	defer resp.Body.Close()
	if resp.StatusCode!=http.StatusOK{_,_=io.Copy(io.Discard,io.LimitReader(resp.Body,4096));return payStationStatusResponse{},false,fmt.Errorf("PayStation transaction-status returned HTTP %d",resp.StatusCode)}
	var result payStationStatusResponse
	if err:=json.NewDecoder(io.LimitReader(resp.Body,64*1024)).Decode(&result);err!=nil{return payStationStatusResponse{},false,errors.New("PayStation returned invalid transaction-status JSON")}
	if result.StatusCode=="2001"&&strings.EqualFold(result.Status,"failed"){return result,false,nil}
	if result.StatusCode!="200"||!strings.EqualFold(result.Status,"success"){return payStationStatusResponse{},false,fmt.Errorf("PayStation transaction-status returned code %q",safeLogToken(result.StatusCode))}
	if result.Data==nil{return result,false,nil}
	if result.Data.InvoiceNumber!=invoice{return payStationStatusResponse{},false,errors.New("PayStation status invoice does not match requested invoice")}
	return result,true,nil
}

func (c *PayStation) QueryTransaction(ctx context.Context,invoice string)(ProviderValidation,bool,error){
	result,found,err:=c.queryStatus(ctx,invoice)
	if err!=nil||!found{return ProviderValidation{},found,err}
	data:=result.Data
	if data.Reference==""||len(data.Reference)>30||!isToken(data.Reference){return ProviderValidation{},false,errors.New("PayStation status omitted its merchant order reference")}
	if data.Currency!=""&&!strings.EqualFold(data.Currency,"BDT"){return ProviderValidation{},false,errors.New("PayStation transaction currency is not BDT")}
	amount,err:=parsePayStationAmount(data.PaymentAmount);if err!=nil{return ProviderValidation{},false,err}
	v:=ProviderValidation{Provider:"paystation",ValID:invoice,TranID:data.Reference,AmountMinor:amount,Currency:"BDT",RiskLevel:"0"}
	switch strings.ToLower(strings.TrimSpace(data.TransactionStatus)){
	case "processing":v.Status="PENDING"
	case "failed":v.Status="FAILED"
	case "success":
		if data.TransactionID==""||len(data.TransactionID)>80||!isToken(data.TransactionID){return ProviderValidation{},false,errors.New("PayStation success status omitted a valid transaction ID")}
		channel,err:=normalizePayStationChannel(data.PaymentMethod);if err!=nil{return ProviderValidation{},false,err}
		v.Status="VALIDATED";v.BankTransactionID=data.TransactionID;v.PaymentChannel=channel
	case "refund":
		return ProviderValidation{},false,errors.New("PayStation reports a refund; automatic refund initiation is not supported")
	default:return ProviderValidation{},false,fmt.Errorf("PayStation returned unsupported transaction status %q",safeLogToken(data.TransactionStatus))
	}
	return v,true,nil
}

func (c *PayStation) QueryOrder(ctx context.Context,order Order)(ProviderValidation,bool,error){
	if order.Provider!="paystation"||order.SessionKey==""{return ProviderValidation{},false,errors.New("PayStation order is missing its provider invoice number")}
	v,found,err:=c.QueryTransaction(ctx,order.SessionKey)
	if err!=nil||!found{return v,found,err}
	if v.TranID!=order.TransactionID||v.AmountMinor!=order.AmountMinor||v.Currency!=order.Currency{
		return ProviderValidation{},false,errors.New("PayStation status does not match the stored OpenLink order")
	}
	return v,true,nil
}

func(c *PayStation)VerifyReturn(ctx context.Context,order Order)(ProviderValidation,bool,error){return c.QueryOrder(ctx,order)}
func(c *PayStation)ValidateTransaction(ctx context.Context,invoice string)(ProviderValidation,error){
	v,found,err:=c.QueryTransaction(ctx,invoice)
	if err!=nil{return ProviderValidation{},err}
	if !found||v.Status=="PENDING"{return ProviderValidation{},errors.New("PayStation transaction is not in a final provider-verified state")}
	return v,nil
}
func(c *PayStation)StartRefund(ctx context.Context,order Order,refundTransID string,amountMinor int64,remarks string)(RefundStartResult,error){
	return RefundStartResult{},errors.New("PayStation public API documentation does not define a refund-initiation endpoint; reconcile refunds manually through the merchant portal")
}
func(c *PayStation)QueryRefund(ctx context.Context,refundRefID string)(RefundStatusResult,error){
	return RefundStatusResult{},errors.New("PayStation public API documentation does not define an independent refund-status endpoint; reconcile refunds manually")
}
