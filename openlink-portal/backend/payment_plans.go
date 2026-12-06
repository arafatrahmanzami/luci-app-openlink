package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
)

const maxPaymentPlans = 64

var paymentPlansMu sync.RWMutex

type paymentPlan struct {
	ID          string             `json:"id"`
	Provider    string             `json:"provider"`
	Name        string             `json:"name"`
	AmountMinor int64              `json:"amount_minor"`
	Enabled     bool               `json:"enabled"`
	VoucherSpec PaymentVoucherSpec `json:"voucher_spec"`
}

func paymentPlansFilePath() string {
	if configured := strings.TrimSpace(os.Getenv("OPENLINK_PAYMENT_PLANS_PATH")); configured != "" {
		return configured
	}
	if _, err := os.Stat("/data"); err == nil {
		return "/data/payment_plans.json"
	}
	return "data/payment_plans.json"
}

func validatePaymentPlans(plans []paymentPlan) ([]paymentPlan, error) {
	if len(plans) > maxPaymentPlans {
		return nil, errors.New("payment plan limit exceeded")
	}
	seen := make(map[string]struct{}, len(plans))
	result := make([]paymentPlan, 0, len(plans))
	for i, plan := range plans {
		plan.ID = strings.TrimSpace(plan.ID)
		plan.Provider = strings.TrimSpace(plan.Provider)
		if plan.Provider == "" {
			plan.Provider = "sslcommerz" // migrate plans created before per-plan provider selection.
		}
		if plan.Provider != "sslcommerz" && plan.Provider != "bkash" {
			return nil, fmt.Errorf("payment plan %q uses an unsupported provider", plan.ID)
		}
		plan.Name = strings.TrimSpace(plan.Name)
		if !validPaymentToken(plan.ID, 1, 64) || plan.Name == "" || len([]rune(plan.Name)) > 64 ||
			plan.AmountMinor < 1000 || plan.AmountMinor > maxPaymentAmountMinor {
			return nil, fmt.Errorf("payment plan %d has an invalid ID, name or BDT amount", i+1)
		}
		if _, exists := seen[plan.ID]; exists {
			return nil, fmt.Errorf("duplicate payment plan ID %q", plan.ID)
		}
		seen[plan.ID] = struct{}{}
		normalized, err := normalizePaymentVoucherSpec(plan.VoucherSpec)
		if err != nil {
			return nil, fmt.Errorf("payment plan %q has invalid voucher terms: %w", plan.ID, err)
		}
		plan.VoucherSpec = normalized
		result = append(result, plan)
	}
	return result, nil
}

func loadPaymentPlans() ([]paymentPlan, error) {
	paymentPlansMu.RLock()
	defer paymentPlansMu.RUnlock()
	path := paymentPlansFilePath()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []paymentPlan{}, nil
		}
		return nil, fmt.Errorf("read payment plans: %w", err)
	}
	if len(data) > 16*1024 {
		return nil, errors.New("payment plan file exceeds the size limit")
	}
	var plans []paymentPlan
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&plans); err != nil {
		return nil, fmt.Errorf("decode payment plans: %w", err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return nil, errors.New("payment plan file contains trailing data")
	}
	if plans == nil {
		return nil, errors.New("payment plan file must contain a JSON array")
	}
	return validatePaymentPlans(plans)
}

func savePaymentPlans(plans []paymentPlan) error {
	normalized, err := validatePaymentPlans(plans)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > 16*1024 {
		return errors.New("payment plan configuration exceeds the size limit")
	}
	paymentPlansMu.Lock()
	defer paymentPlansMu.Unlock()
	if err := writeJSONAtomic(paymentPlansFilePath(), normalized, 0600); err != nil {
		return fmt.Errorf("persist payment plans: %w", err)
	}
	return nil
}

func hasEnabledPaymentPlan(plans []paymentPlan) bool {
	for _, plan := range plans {
		if plan.Enabled {
			return true
		}
	}
	return false
}

// paymentFeatureConfigured is local-only: it validates saved broker settings
// and requires at least one enabled plan. It performs no network request.
func paymentFeatureConfigured(plans []paymentPlan) bool {
	if !hasEnabledPaymentPlan(plans) {
		return false
	}
	_, err := loadPaymentBrokerClient()
	return err == nil
}

func paymentFeatureReady() bool {
	plans, err := loadPaymentPlans()
	return err == nil && paymentFeatureConfigured(plans)
}

func adminPaymentPlansHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		plans, err := loadPaymentPlans()
		if err != nil {
			http.Error(w, `{"error":"Could not read payment plan configuration"}`, http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(plans)
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
		var plans []paymentPlan
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&plans); err != nil || plans == nil || decoder.Decode(&struct{}{}) != io.EOF {
			http.Error(w, `{"error":"Invalid payment plan JSON"}`, http.StatusBadRequest)
			return
		}
		if err := savePaymentPlans(plans); err != nil {
			http.Error(w, `{"error":"Payment plan validation or persistence failed"}`, http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
	}
}
