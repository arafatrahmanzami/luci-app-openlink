package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var paymentStartLimits = struct {
	sync.Mutex
	entries map[string]paymentStartWindow
}{entries: make(map[string]paymentStartWindow)}

type paymentStartWindow struct {
	StartedAt time.Time
	Count     int
}

func allowPaymentStart(remoteAddr string, now time.Time) bool {
	ip, _, err := net.SplitHostPort(remoteAddr)
	if err != nil || ip == "" {
		return false
	}
	paymentStartLimits.Lock()
	defer paymentStartLimits.Unlock()
	for key, window := range paymentStartLimits.entries {
		if now.Sub(window.StartedAt) > 5*time.Minute {
			delete(paymentStartLimits.entries, key)
		}
	}
	window := paymentStartLimits.entries[ip]
	if window.StartedAt.IsZero() || now.Sub(window.StartedAt) > 5*time.Minute {
		paymentStartLimits.entries[ip] = paymentStartWindow{StartedAt: now, Count: 1}
		return true
	}
	if window.Count >= 4 {
		return false
	}
	window.Count++
	paymentStartLimits.entries[ip] = window
	return true
}

func paymentAmountLabel(amountMinor int64) string {
	return fmt.Sprintf("৳%d.%02d", amountMinor/100, amountMinor%100)
}

var paymentPortalTemplate = template.Must(template.New("payment-portal").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Brand}} Wi-Fi plans</title>
<style>body{font-family:system-ui,sans-serif;background:#f3f5f8;color:#18212b;margin:0;padding:24px}.card{max-width:460px;margin:6vh auto;background:#fff;padding:26px;border:1px solid #dce1e8;border-radius:14px;box-shadow:0 8px 30px #0001}h1{font-size:1.45rem;margin-top:0}label{display:block;font-weight:600;margin:14px 0 6px}select,button{box-sizing:border-box;width:100%;padding:13px;border-radius:8px;font:inherit}select{border:1px solid #c7ced8;background:white}button{margin-top:18px;background:#1458a6;color:white;border:0;font-weight:650}small{color:#667085;line-height:1.5}.message{margin:12px 0;color:#a12d2d}</style></head>
<body><main class="card"><h1>Buy Wi-Fi access</h1><p>Select a plan. The price and voucher terms are fixed by the network operator.</p>
{{if .Plans}}<form method="post" action="/payment/start"><label for="plan_id">Access plan</label><select id="plan_id" name="plan_id" required>
{{range .Plans}}<option value="{{.ID}}">{{.Name}} — {{.Price}}</option>{{end}}</select>
<input type="hidden" name="idempotency_key" value="{{.IdempotencyKey}}">
<button type="submit">Continue to secure payment</button></form>
<p><small>Payment details are entered on the payment provider's secure hosted page. OpenLink does not ask for card security codes, wallet PINs or one-time passwords.</small></p>
{{else}}<p class="message">No online payment plans are currently available. Please contact the network operator.</p>{{end}}</main></body></html>`))

func paymentPortalHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	plans, err := loadPaymentPlans()
	if err != nil {
		http.Error(w, "Online payment is temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	if !paymentFeatureConfigured(plans) {
		http.NotFound(w, r)
		return
	}
	enabled := make([]struct {
		ID    string
		Name  string
		Price string
	}, 0, len(plans))
	for _, plan := range plans {
		if plan.Enabled {
			enabled = append(enabled, struct {
				ID    string
				Name  string
				Price string
			}{plan.ID, plan.Name, paymentAmountLabel(plan.AmountMinor)})
		}
	}
	idempotencyKey, err := newPaymentIdempotencyKey()
	if err != nil {
		http.Error(w, "Could not start a payment session", http.StatusInternalServerError)
		return
	}
	brand, err := getSetting("brand_name")
	if err != nil || strings.TrimSpace(brand) == "" {
		brand = "OpenLink"
	}
	data := struct {
		Brand          string
		Plans          interface{}
		IdempotencyKey string
	}{Brand: brand, Plans: enabled, IdempotencyKey: idempotencyKey}
	if err := paymentPortalTemplate.Execute(w, data); err != nil {
		log.Printf("render payment portal: %v", err)
	}
}

func createPaymentOrderForPlan(plan paymentPlan, idempotencyKey string, now time.Time) (PaymentOrder, error) {
	provider := strings.TrimSpace(plan.Provider)
	if provider == "" {
		provider = "sslcommerz" // Preserve compatibility with plans saved before provider selection existed.
	}
	return createPaymentOrderWithVoucherSpec(provider, plan.ID, plan.AmountMinor, idempotencyKey, plan.VoucherSpec, now)
}

func paymentStartHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid payment request", http.StatusBadRequest)
		return
	}
	for key := range r.PostForm {
		if key != "plan_id" && key != "idempotency_key" {
			http.Error(w, "Unexpected payment request field", http.StatusBadRequest)
			return
		}
	}
	planID := strings.TrimSpace(r.PostForm.Get("plan_id"))
	idempotencyKey := strings.TrimSpace(r.PostForm.Get("idempotency_key"))
	if !validPaymentToken(planID, 1, 64) || !validPaymentToken(idempotencyKey, 16, 128) {
		http.Error(w, "Invalid payment plan selection", http.StatusBadRequest)
		return
	}
	if !allowPaymentStart(r.RemoteAddr, time.Now()) {
		http.Error(w, "Too many payment attempts. Please wait a few minutes and try again.", http.StatusTooManyRequests)
		return
	}
	plans, err := loadPaymentPlans()
	if err != nil {
		http.Error(w, "Online payment is temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	var selected *paymentPlan
	for i := range plans {
		if plans[i].ID == planID && plans[i].Enabled {
			selected = &plans[i]
			break
		}
	}
	if selected == nil {
		http.Error(w, "The selected payment plan is unavailable", http.StatusNotFound)
		return
	}
	client, err := loadPaymentBrokerClient()
	if err != nil {
		log.Printf("payment broker configuration: %v", err)
		http.Error(w, "Online payment is not configured on this network", http.StatusServiceUnavailable)
		return
	}
	order, err := createPaymentOrderForPlan(*selected, idempotencyKey, time.Now())
	if err != nil {
		log.Printf("create local payment order: %v", err)
		http.Error(w, "Could not create a payment order", http.StatusServiceUnavailable)
		return
	}
	if order.CheckoutURL != "" {
		http.Redirect(w, r, order.CheckoutURL, http.StatusSeeOther)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	brokerOrder, err := client.createOrder(ctx, order)
	if err != nil {
		log.Printf("create hosted payment session: order=%s error=%v", order.ID, err)
		http.Error(w, "The secure payment service could not be reached. Your order was not charged; return to the plan page and retry.", http.StatusServiceUnavailable)
		return
	}
	if brokerOrder.Status == "verified" || brokerOrder.Status == "risk_review" || brokerOrder.Status == "failed" || brokerOrder.Status == "cancelled" {
		http.Redirect(w, r, "/payment/return?order_id="+url.QueryEscape(order.ID), http.StatusSeeOther)
		return
	}
	if brokerOrder.Status != "pending" && brokerOrder.Status != "awaiting_payment" {
		http.Error(w, "The payment order needs reconciliation before another checkout attempt", http.StatusConflict)
		return
	}
	updated, err := savePaymentOrderCheckoutURL(order.ID, brokerOrder.CheckoutURL)
	if err != nil {
		log.Printf("persist hosted checkout URL: order=%s error=%v", order.ID, err)
		http.Error(w, "The payment session was created but needs reconciliation. Do not start a second payment.", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, updated.CheckoutURL, http.StatusSeeOther)
}

func syncBrokerPaymentOrder(orderID string) (PaymentOrder, Voucher, string, error) {
	if !validPaymentOrderID(orderID) {
		return PaymentOrder{}, Voucher{}, "", errors.New("invalid payment order ID")
	}
	order, err := loadPaymentOrder(orderID)
	if err != nil {
		return PaymentOrder{}, Voucher{}, "", err
	}
	if order.Status == "failed" {
		return order, Voucher{}, "failed", nil
	}
	if order.Status == "refunded" || order.Status == "reversed" {
		updated, retryErr := retryPaymentOrderProcessing(order.ID, newNftRuntime(), deauthenticateVoucherSession)
		if order.Status == "refunded" {
			refundUpdated, refundErr := updatePaymentOrderRefundStatus(order.ID, "refunded", order.AmountMinor)
			if refundErr != nil && retryErr == nil {
				retryErr = refundErr
			} else if refundErr == nil {
				updated = refundUpdated
			}
		}
		return updated, Voucher{}, order.Status, retryErr
	}
	client, err := loadPaymentBrokerClient()
	if err != nil {
		if order.Status == "verified" {
			return localVerifiedPaymentVoucher(order)
		}
		return order, Voucher{}, "unavailable", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	providerOrder, err := client.getOrder(ctx, order)
	cancel()
	if err != nil {
		if order.Status == "verified" {
			return localVerifiedPaymentVoucher(order)
		}
		return order, Voucher{}, "unavailable", err
	}
	if providerOrder.PaymentChannel != "" {
		order, err = updatePaymentOrderPaymentChannel(order.ID, providerOrder.PaymentChannel)
		if err != nil {
			return order, Voucher{}, "unavailable", err
		}
	}
	if providerOrder.RefundStatus != "" && providerOrder.RefundStatus != "refunded" {
		order, err = updatePaymentOrderRefundStatus(order.ID, providerOrder.RefundStatus, providerOrder.RefundAmountMinor)
		if err != nil {
			return order, Voucher{}, "unavailable", err
		}
	}
	switch providerOrder.Status {
	case "verified", "failed", "cancelled", "refunded", "reversed":
		if providerOrder.Status == "refunded" && (providerOrder.RefundStatus != "refunded" || providerOrder.RefundAmountMinor != order.AmountMinor) {
			return order, Voucher{}, "unavailable", errors.New("provider refund state or amount does not match the payment order")
		}
		if !validPaymentToken(providerOrder.EventID, 16, 128) {
			return order, Voucher{}, "unavailable", errors.New("provider event ID is missing from a final broker status")
		}
		status := providerOrder.Status
		if status == "cancelled" {
			status = "failed"
		}
		notification := PaymentNotification{
			Provider: order.Provider, EventID: providerOrder.EventID, OrderID: order.ID,
			TransactionID: providerOrder.TransactionID, AmountMinor: providerOrder.AmountMinor,
			Currency: providerOrder.Currency, Status: status,
		}
		updated, processErr := processPaymentNotificationWithDeps(notification, time.Now(), newNftRuntime(), deauthenticateVoucherSession)
		if status == "refunded" && updated.Status == "refunded" {
			refundUpdated, refundErr := updatePaymentOrderRefundStatus(order.ID, "refunded", providerOrder.RefundAmountMinor)
			if refundErr != nil && processErr == nil {
				processErr = refundErr
			} else if refundErr == nil {
				updated = refundUpdated
			}
		}
		if processErr != nil {
			return updated, Voucher{}, status, processErr
		}
		if status == "verified" {
			voucher, found, findErr := findVoucherForPaymentOrder(updated)
			if findErr != nil || !found {
				return updated, Voucher{}, status, errors.New("paid voucher was not found after fulfillment")
			}
			return updated, voucher, status, nil
		}
		return updated, Voucher{}, status, nil
	case "risk_review":
		if order.Status == "verified" {
			return localVerifiedPaymentVoucher(order)
		}
		return order, Voucher{}, "risk_review", nil
	case "pending", "initiating", "awaiting_payment", "initiation_unknown":
		if order.Status == "verified" {
			return localVerifiedPaymentVoucher(order)
		}
		return order, Voucher{}, providerOrder.Status, nil
	default:
		return order, Voucher{}, "unavailable", fmt.Errorf("unsupported payment broker status %q", providerOrder.Status)
	}
}

func localVerifiedPaymentVoucher(order PaymentOrder) (PaymentOrder, Voucher, string, error) {
	updated, err := retryPaymentOrderProcessing(order.ID, newNftRuntime(), deauthenticateVoucherSession)
	if err != nil {
		return updated, Voucher{}, "verified", err
	}
	voucher, found, err := findVoucherForPaymentOrder(updated)
	if err != nil || !found {
		return updated, Voucher{}, "verified", errors.New("verified payment voucher is not available")
	}
	return updated, voucher, "verified", nil
}

var paymentReturnTemplate = template.Must(template.New("payment-return").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Payment result</title>{{if .Refresh}}<meta http-equiv="refresh" content="5;url={{.RefreshURL}}">{{end}}
<style>body{font-family:system-ui,sans-serif;background:#f3f5f8;color:#18212b;margin:0;padding:24px}.card{max-width:460px;margin:8vh auto;background:white;padding:26px;border:1px solid #dce1e8;border-radius:14px}h1{font-size:1.4rem}.code{font-size:1.4rem;font-weight:750;letter-spacing:.08em;padding:14px;border:1px dashed #8b96a6;border-radius:8px;overflow-wrap:anywhere}.muted{color:#667085}</style></head>
<body><main class="card"><h1>{{.Title}}</h1><p>{{.Message}}</p>{{if .VoucherCode}}<p>Your Wi-Fi voucher:</p><p class="code">{{.VoucherCode}}</p><p>Return to the Wi-Fi sign-in page and enter this code.</p>{{end}}
{{if .Refresh}}<p class="muted">The provider is still confirming the transaction. This page checks again automatically.</p>{{end}}
{{if .RiskReview}}<p class="muted">This payment requires provider review. No voucher has been issued.</p>{{end}}
<p><a href="/">Return to Wi-Fi login</a></p></main></body></html>`))

func paymentReturnHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	orderID := strings.TrimSpace(r.URL.Query().Get("order_id"))
	order, voucher, brokerStatus, err := syncBrokerPaymentOrder(orderID)
	view := struct {
		Title       string
		Message     string
		VoucherCode string
		Refresh     bool
		RefreshURL  string
		RiskReview  bool
	}{
		Title: "Payment status", Message: "We could not retrieve the payment status. Please contact the network operator.",
	}
	if err == nil {
		switch brokerStatus {
		case "verified":
			view.Title = "Payment confirmed"
			view.Message = "Your payment was verified by the payment provider."
			if order.RefundStatus == "processing" {
				view.Message = "Your payment was verified and a full refund is processing. Your voucher remains active until the provider confirms the refund."
			} else if order.RefundStatus == "cancelled" {
				view.Message = "Your payment was verified, but the refund result requires manual provider review. Your voucher remains active until a refund is confirmed."
			} else if order.RefundStatus == "failed" {
				view.Message = "Your payment was verified, but the refund request failed. Your voucher remains active; contact the network operator for help."
			}
			view.VoucherCode = voucher.Code
		case "risk_review":
			view.Title = "Payment under review"
			view.Message = "The payment provider flagged this transaction for review."
			view.RiskReview = true
		case "refunded":
			view.Title = "Payment refunded"
			view.Message = "The payment provider confirmed the refund. OpenLink is revoking the linked voucher and active access."
		case "reversed":
			view.Title = "Payment reversed"
			view.Message = "The provider reversed this transaction. OpenLink is reconciling the linked voucher access."
		case "failed":
			view.Title = "Payment not completed"
			view.Message = "This payment was not confirmed. Contact the network operator if money was debited."
		default:
			view.Title = "Confirming payment"
			view.Message = "Your payment is awaiting confirmation from the payment provider."
			view.Refresh = true
			view.RefreshURL = "/payment/return?order_id=" + url.QueryEscape(order.ID)
		}
	} else {
		log.Printf("payment status lookup: order=%s error=%v", orderID, err)
		if validPaymentOrderID(orderID) && order.ID != "" {
			view.Refresh = true
			view.RefreshURL = "/payment/return?order_id=" + url.QueryEscape(orderID)
		}
	}
	_ = paymentReturnTemplate.Execute(w, view)
}

func paymentStatusHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"GET required"}`, http.StatusMethodNotAllowed)
		return
	}
	order, voucher, status, err := syncBrokerPaymentOrder(strings.TrimSpace(r.URL.Query().Get("order_id")))
	if err != nil {
		http.Error(w, `{"error":"Payment status is temporarily unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	response := map[string]interface{}{
		"order_id":            order.ID,
		"status":              status,
		"refund_status":       order.RefundStatus,
		"refund_amount_minor": order.RefundAmountMinor,
		"payment_channel":      order.PaymentChannel,
	}
	if voucher.Code != "" {
		response["voucher_code"] = voucher.Code
	}
	_ = json.NewEncoder(w).Encode(response)
}
