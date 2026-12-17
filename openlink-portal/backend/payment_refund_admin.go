package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

func adminPaymentRefundHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, `{"error":"POST required"}`, http.StatusMethodNotAllowed)
		return
	}
	if r.TLS == nil {
		http.Error(w, `{"error":"Refund operations require administrator HTTPS"}`, http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	var payload struct {
		OrderID string `json:"order_id"`
		Remarks string `json:"remarks"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil || !validPaymentOrderID(payload.OrderID) || strings.TrimSpace(payload.Remarks) == "" || len(payload.Remarks) > 255 || decoder.Decode(&struct{}{}) != io.EOF {
		http.Error(w, `{"error":"A valid order ID and refund reason are required"}`, http.StatusBadRequest)
		return
	}
	order, err := loadPaymentOrder(payload.OrderID)
	if err != nil {
		http.Error(w, `{"error":"Payment order not found"}`, http.StatusNotFound)
		return
	}
	if order.Provider != "sslcommerz" && order.Provider != "bkash" {
		http.Error(w, `{"error":"This refund provider is not supported"}`, http.StatusConflict)
		return
	}
	if order.Status == "refunded" {
		updated, retryErr := retryPaymentOrderProcessing(order.ID, newNftRuntime(), deauthenticateVoucherSession)
		if retryErr != nil {
			log.Printf("retry refunded payment voucher revocation: order=%s: %v", order.ID, retryErr)
			http.Error(w, `{"error":"Refund is confirmed; voucher revocation is pending retry"}`, http.StatusServiceUnavailable)
			return
		}
		if _, refundErr := updatePaymentOrderRefundStatus(updated.ID, "refunded", updated.AmountMinor); refundErr != nil {
			log.Printf("persist completed refund state after voucher retry: order=%s: %v", updated.ID, refundErr)
			http.Error(w, `{"error":"Voucher revocation completed but refund ledger needs reconciliation"}`, http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "refunded", "order_id": updated.ID, "payment_status": updated.Status})
		return
	}
	if order.Status != "verified" {
		http.Error(w, `{"error":"Only a verified payment order can be refunded"}`, http.StatusConflict)
		return
	}
	if order.Provider == "bkash" && order.RefundStatus == "unknown" {
		http.Error(w, `{"error":"The bKash refund outcome is unknown. Check the merchant refund record before any further action."}`, http.StatusConflict)
		return
	}
	client, err := loadPaymentBrokerClient()
	if err != nil {
		log.Printf("refund broker configuration: %v", err)
		http.Error(w, `{"error":"Hosted payment broker is not configured"}`, http.StatusServiceUnavailable)
		return
	}
	if _, err := updatePaymentOrderRefundStatus(order.ID, "initiating", order.AmountMinor); err != nil {
		log.Printf("persist refund intent before broker request: order=%s: %v", order.ID, err)
		http.Error(w, `{"error":"Could not safely persist the refund intent"}`, http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	brokerOrder, err := client.refundOrder(ctx, order, payload.Remarks)
	cancel()
	if err != nil {
		if _, stateErr := updatePaymentOrderRefundStatus(order.ID, "unknown", order.AmountMinor); stateErr != nil {
			log.Printf("persist unknown refund outcome: order=%s: %v", order.ID, stateErr)
		}
		log.Printf("initiate full refund: order=%s: %v", order.ID, err)
		http.Error(w, `{"error":"The broker could not confirm the refund request. Check provider status before attempting anything else."}`, http.StatusServiceUnavailable)
		return
	}
	if brokerOrder.Status == "refunded" {
		if !validPaymentToken(brokerOrder.EventID, 16, 128) {
			http.Error(w, `{"error":"Refund response is missing its provider event reference"}`, http.StatusServiceUnavailable)
			return
		}
		notification := PaymentNotification{
			Provider: order.Provider, EventID: brokerOrder.EventID, OrderID: order.ID,
			TransactionID: brokerOrder.TransactionID, AmountMinor: brokerOrder.AmountMinor,
			Currency: brokerOrder.Currency, Status: "refunded",
		}
		updated, processErr := processPaymentNotificationWithDeps(notification, time.Now(), newNftRuntime(), deauthenticateVoucherSession)
		if processErr != nil {
			log.Printf("process provider-confirmed refund: order=%s: %v", order.ID, processErr)
			http.Error(w, `{"error":"Refund is confirmed; voucher revocation is pending retry"}`, http.StatusServiceUnavailable)
			return
		}
		if _, refundErr := updatePaymentOrderRefundStatus(updated.ID, "refunded", brokerOrder.RefundAmountMinor); refundErr != nil {
			log.Printf("persist provider-confirmed refund state: order=%s: %v", updated.ID, refundErr)
			http.Error(w, `{"error":"Refund is confirmed but the local refund ledger needs reconciliation"}`, http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "refunded", "order_id": updated.ID, "payment_status": updated.Status})
		return
	}
	if brokerOrder.RefundStatus == "failed" || brokerOrder.RefundStatus == "cancelled" {
		if _, refundErr := updatePaymentOrderRefundStatus(order.ID, brokerOrder.RefundStatus, brokerOrder.RefundAmountMinor); refundErr != nil {
			http.Error(w, `{"error":"Could not persist provider refund result"}`, http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": brokerOrder.RefundStatus, "order_id": order.ID, "payment_status": brokerOrder.Status})
		return
	}
	if brokerOrder.RefundStatus != "processing" {
		http.Error(w, `{"error":"The provider refund request is not in a recognized state"}`, http.StatusServiceUnavailable)
		return
	}
	if _, refundErr := updatePaymentOrderRefundStatus(order.ID, "processing", brokerOrder.RefundAmountMinor); refundErr != nil {
		http.Error(w, `{"error":"Could not persist pending refund status"}`, http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "processing", "order_id": order.ID, "refund_amount_minor": brokerOrder.RefundAmountMinor, "payment_status": brokerOrder.Status})
}

func adminPaymentOrderStatusHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"GET required"}`, http.StatusMethodNotAllowed)
		return
	}
	orderID := strings.TrimSpace(r.URL.Query().Get("order_id"))
	if !validPaymentOrderID(orderID) {
		http.Error(w, `{"error":"A valid payment order ID is required"}`, http.StatusBadRequest)
		return
	}
	order, err := loadPaymentOrder(orderID)
	if err != nil {
		http.Error(w, `{"error":"Payment order not found"}`, http.StatusNotFound)
		return
	}
	_, _, status, syncErr := syncBrokerPaymentOrder(order.ID)
	updated, loadErr := loadPaymentOrder(order.ID)
	if loadErr != nil {
		http.Error(w, `{"error":"Payment order could not be reloaded"}`, http.StatusServiceUnavailable)
		return
	}
	response := map[string]interface{}{
		"order_id": updated.ID, "status": updated.Status, "provider_status": status,
		"refund_status": updated.RefundStatus, "refund_amount_minor": updated.RefundAmountMinor,
		"voucher_id": updated.VoucherID,
	}
	if syncErr != nil {
		log.Printf("administrator payment status reconciliation: order=%s: %v", order.ID, syncErr)
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(response)
		return
	}
	_ = json.NewEncoder(w).Encode(response)
}
