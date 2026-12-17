package main

import (
	"context"
	"html/template"
	"log"
	"net/http"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

type invoiceCheckoutView struct {
	Token string
	OrderID string
	Amount string
	InvoiceID string
	PaymentURL string
	Status string
	Message string
	HasBanglaQR bool
}

var invoiceCheckoutTemplate = template.Must(template.New("sslcommerz-invoice").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>SSLCOMMERZ invoice payment — OpenLink</title>
<style>
body{font-family:system-ui,sans-serif;background:#f4f6f8;color:#17212b;margin:0;padding:22px}
main{max-width:520px;margin:5vh auto;background:white;border-radius:14px;padding:26px;box-shadow:0 8px 30px #0001}
h1{font-size:1.35rem;margin-top:0}.amount{font-size:1.9rem;font-weight:750;margin:12px 0}
.qr{display:block;width:min(82vw,340px);height:auto;margin:18px auto;border:1px solid #e3e7ed;padding:8px}
button,a{font:inherit}a{overflow-wrap:anywhere;color:#1458a6}
button{width:100%;padding:12px;border:0;border-radius:8px;background:#1458a6;color:white;font-weight:650;cursor:pointer}
.muted{color:#596574;line-height:1.55}.panel{padding:12px;background:#f4f6f8;border-radius:8px;margin:12px 0}
</style></head><body><main>
<h1>Pay with SSLCOMMERZ Invoice</h1>
{{if .HasBanglaQR}}<p class="muted">Scan the Bangla QR in your supported banking or payment app, or use the SSLCOMMERZ payment link below.</p>{{else}}<p class="muted">Use the secure SSLCOMMERZ payment link below to complete this invoice.</p>{{end}}
<p class="amount">৳{{.Amount}}</p>
<p><strong>Invoice:</strong> <span>{{.InvoiceID}}</span></p>
{{if .HasBanglaQR}}<img class="qr" src="/invoice/{{.Token}}/qr.png" alt="SSLCOMMERZ Bangla QR code">{{end}}
<p><a href="{{.PaymentURL}}" rel="noopener noreferrer">Open secure SSLCOMMERZ payment link</a></p>
<div class="panel"><strong>Payment status:</strong> {{.Status}}{{if .Message}}<p class="muted">{{.Message}}</p>{{end}}</div>
{{if .HasBanglaQR}}<p class="muted">The QR is rendered locally by OpenLink from the exact Bangla QR payload returned by SSLCOMMERZ.</p>{{end}}
<form method="post" action="/invoice/{{.Token}}/check"><button type="submit">Check payment status</button></form>
<p class="muted">OpenLink verifies invoice status directly with SSLCOMMERZ. A QR scan, payment-link visit, screenshot or customer claim does not confirm payment. Do not share wallet PINs or OTPs.</p>
</main></body></html>`))

func (s *Server) renderInvoicePage(w http.ResponseWriter, order Order, token, message string) {
	if order.Provider != "sslcommerz" || order.InvoiceID == "" ||
		order.InvoicePaymentURL == "" || !validProviderGatewayURL(order.InvoicePaymentURL, "sslcommerz") {
		http.Error(w, "SSLCOMMERZ invoice details are unavailable", http.StatusServiceUnavailable)
		return
	}
	status := order.Status
	switch status {
	case "verified": status = "Payment verified"
	case "risk_review": status = "Payment received — administrator review required"
	case "failed": status = "Payment failed"
	case "cancelled": status = "Payment cancelled"
	case "awaiting_payment": status = "Awaiting payment"
	default: status = strings.ReplaceAll(status, "_", " ")
	}
	view := invoiceCheckoutView{
		Token: token, OrderID: order.ID, Amount: amountString(order.AmountMinor),
		InvoiceID: order.InvoiceID, PaymentURL: order.InvoicePaymentURL,
		Status: status, Message: message, HasBanglaQR: order.BanglaQRData != "",
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := invoiceCheckoutTemplate.Execute(w, view); err != nil {
		log.Printf("render SSLCOMMERZ invoice page: order=%s", order.ID)
	}
}

func (s *Server) invoicePage(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	order, err := s.store.GetByToken(token)
	if err != nil { http.NotFound(w, r); return }
	s.renderInvoicePage(w, order, token, "")
}

func (s *Server) invoiceQR(w http.ResponseWriter, r *http.Request) {
	order, err := s.store.GetByToken(r.PathValue("token"))
	if err != nil || order.Provider != "sslcommerz" || order.InvoiceID == "" || order.BanglaQRData == "" {
		http.NotFound(w, r)
		return
	}
	png, err := qrcode.Encode(order.BanglaQRData, qrcode.Medium, 384)
	if err != nil {
		http.Error(w, "Bangla QR could not be rendered", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(png)
}

func (s *Server) reconcileInvoiceOrder(ctx context.Context, order Order) Order {
	if order.Provider != "sslcommerz" || order.InvoiceID == "" ||
		(order.Status != "awaiting_payment" && order.Status != "initiating" && order.Status != "initiation_unknown") {
		return order
	}
	if !s.shouldReconcileOrder(order.ID, time.Now()) { return order }
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	gateway := s.providerForOrder(order)
	querier, ok := gateway.(OrderTransactionQuerier)
	if !ok { return order }
	validation, found, err := querier.QueryOrder(ctx, order)
	if err != nil || !found || validation.Status == "PENDING" { return order }
	if err := s.store.ApplyValidation(validation); err != nil {
		log.Printf("SSLCOMMERZ invoice reconciliation rejected: order=%s", order.ID)
		return order
	}
	updated, err := s.store.GetOrder(order.SiteID, order.ID)
	if err != nil { return order }
	return updated
}

func (s *Server) invoiceCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkoutRequestSameOrigin(r) {
		http.Error(w, "same-origin checkout submission required", http.StatusForbidden)
		return
	}
	token := r.PathValue("token")
	order, err := s.store.GetByToken(token)
	if err != nil || order.InvoiceID == "" {
		http.NotFound(w, r)
		return
	}
	updated := s.reconcileInvoiceOrder(r.Context(), order)
	message := "Payment has not yet been confirmed. You can check again later; do not pay a second time while the provider reports pending."
	if updated.Status == "verified" {
		message = "Payment has been verified by SSLCOMMERZ. Return to the Wi-Fi sign-in page to receive your voucher."
	} else if updated.Status == "risk_review" {
		message = "SSLCOMMERZ confirmed the payment, but it requires administrator review before a voucher is issued."
	} else if updated.Status == "failed" || updated.Status == "cancelled" {
		message = "SSLCOMMERZ did not confirm a completed payment. Check the payment provider before trying again."
	}
	s.renderInvoicePage(w, updated, token, message)
}
