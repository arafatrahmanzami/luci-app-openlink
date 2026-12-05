package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

func (s *Server) refundOrder(w http.ResponseWriter, r *http.Request) {
	site, id := r.PathValue("site"), r.PathValue("id")
	body, ok := s.readBody(w, r)
	if !ok { return }
	if !s.authenticateSite(r, site, body) {
		http.Error(w, "unauthorized site request", http.StatusUnauthorized)
		return
	}
	var request struct { Remarks string `json:"remarks"` }
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || decoder.Decode(&struct{}{}) != nil {
		http.Error(w, "invalid refund request", http.StatusBadRequest)
		return
	}
	order, err := s.store.GetOrder(site, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	prepared, shouldStart, err := s.store.PrepareFullRefund(site, id, request.Remarks)
	if err != nil {
		status := http.StatusConflict
		if errors.Is(err, context.DeadlineExceeded) { status = http.StatusServiceUnavailable }
		http.Error(w, err.Error(), status)
		return
	}
	if prepared.Status == "refunded" || prepared.RefundStatus == "refunded" {
		writeRefundOrderResponse(w, http.StatusOK, prepared)
		return
	}
	if !shouldStart {
		writeRefundOrderResponse(w, http.StatusAccepted, prepared)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	result, err := s.config.Provider.StartRefund(ctx, prepared, prepared.RefundTransID, prepared.RefundAmountMinor, prepared.RefundRemarks)
	cancel()
	if err != nil {
		if markErr := s.store.MarkRefundUnknown(site, id); markErr != nil {
			log.Printf("SSLCOMMERZ refund initiation outcome unknown and state persist failed: order=%s: %v", id, markErr)
		}
		log.Printf("SSLCOMMERZ refund initiation outcome unknown: order=%s: %v", id, err)
		http.Error(w, "Refund initiation could not be confirmed. The same refund reference will be reused during reconciliation; do not create a second refund request.", http.StatusServiceUnavailable)
		return
	}
	if err := s.store.RecordRefundStart(site, id, result.Status, result.RefundRefID); err != nil {
		log.Printf("SSLCOMMERZ refund response could not be persisted: order=%s: %v", id, err)
		http.Error(w, "The provider response was received but refund state persistence needs reconciliation.", http.StatusServiceUnavailable)
		return
	}
	updated, err := s.store.GetOrder(site, id)
	if err != nil {
		http.Error(w, "Refund state was saved but could not be read back.", http.StatusServiceUnavailable)
		return
	}
	if result.Status == "failed" {
		writeRefundOrderResponse(w, http.StatusConflict, updated)
		return
	}
	writeRefundOrderResponse(w, http.StatusAccepted, updated)
}

func writeRefundOrderResponse(w http.ResponseWriter, status int, order Order) {
	writeJSON(w, status, SiteOrderResponse{
		OrderID: order.ID, Plan: order.Plan, AmountMinor: order.AmountMinor,
		Currency: order.Currency, Status: order.Status, TransactionID: order.TransactionID,
		EventID: order.EventID, RefundStatus: order.RefundStatus, RefundAmountMinor: order.RefundAmountMinor,
		ValidationID: order.ValidationID, RiskLevel: order.RiskLevel,
		CreatedAt: order.CreatedAt, UpdatedAt: order.UpdatedAt,
	})
}

func fullRefundRequestBody(remarks string) ([]byte, error) {
	remarks = strings.TrimSpace(remarks)
	if remarks == "" || len(remarks) > 255 {
		return nil, fmt.Errorf("refund remarks must contain 1 to 255 characters")
	}
	return json.Marshal(struct { Remarks string `json:"remarks"` }{Remarks: remarks})
}
