package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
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
	if err := decoder.Decode(&request); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "invalid refund request", http.StatusBadRequest)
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
	gateway := s.providerFor(prepared.Provider)
	if gateway == nil {
		_ = s.store.MarkRefundUnknown(site, id)
		http.Error(w, "the original payment provider is no longer configured; manual merchant review is required", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	result, err := gateway.StartRefund(ctx, prepared, prepared.RefundTransID, prepared.RefundAmountMinor, prepared.RefundRemarks)
	cancel()
	if err != nil {
		if markErr := s.store.MarkRefundUnknown(site, id); markErr != nil {
			log.Printf("%s refund initiation outcome unknown and state persist failed: order=%s: %v", prepared.Provider, id, markErr)
		}
		log.Printf("%s refund initiation outcome unknown: order=%s: %v", prepared.Provider, id, err)
		http.Error(w, "Refund initiation could not be confirmed. Do not create another refund request until the provider result has been reconciled.", http.StatusServiceUnavailable)
		return
	}
	if err := s.store.RecordRefundStart(site, id, result.Status, result.RefundRefID); err != nil {
		log.Printf("%s refund response could not be persisted: order=%s: %v", prepared.Provider, id, err)
		http.Error(w, "The provider response was received but refund state persistence needs reconciliation.", http.StatusServiceUnavailable)
		return
	}
	updated, err := s.store.GetOrder(site, id)
	if err != nil {
		http.Error(w, "Refund state was saved but could not be read back.", http.StatusServiceUnavailable)
		return
	}
	if result.Status == "failed" {
		writeRefundOrderResponse(w, http.StatusOK, updated)
		return
	}
	writeRefundOrderResponse(w, http.StatusAccepted, updated)
}

func writeRefundOrderResponse(w http.ResponseWriter, status int, order Order) {
	writeJSON(w, status, SiteOrderResponse{
		OrderID: order.ID, Provider: order.Provider, Plan: order.Plan, AmountMinor: order.AmountMinor,
		Currency: order.Currency, Status: order.Status, TransactionID: order.TransactionID,
		EventID: order.EventID, RefundStatus: order.RefundStatus, RefundAmountMinor: order.RefundAmountMinor,
		ValidationID: order.ValidationID, RiskLevel: order.RiskLevel,
		CreatedAt: order.CreatedAt, UpdatedAt: order.UpdatedAt,
	})
}

