package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const maxPaymentPlans = 64

var paymentPlansMu sync.RWMutex

// This on-demand reader is used only by authenticated administrator routes.
// Customer portal requests do not poll the hosted broker.
var paymentBrokerProvidersReader = func(ctx context.Context) ([]string, error) {
	client, err := loadPaymentBrokerClient()
	if err != nil {
		return nil, err
	}
	return client.configuredProviders(ctx)
}

type paymentPlan struct {
	ID             string             `json:"id"`
	Provider       string             `json:"provider"`
	Name           string             `json:"name"`
	AmountMinor    int64              `json:"amount_minor"`
	Enabled        bool               `json:"enabled"`
	ManualEnabled  bool               `json:"manual_enabled,omitempty"`
	ManualChannels []string           `json:"manual_channels,omitempty"`
	VoucherSpec    PaymentVoucherSpec `json:"voucher_spec"`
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
		if plan.Provider != "sslcommerz" && plan.Provider != "bkash" && plan.Provider != "paystation" && plan.Provider != "shurjopay" && plan.Provider != "portpos" && plan.Provider != "aamarpay" && plan.Provider != "rocketbillpay" {
			return nil, fmt.Errorf("payment plan %q uses an unsupported provider", plan.ID)
		}
		plan.Name = strings.TrimSpace(plan.Name)
		if !validPaymentToken(plan.ID, 1, 64) || plan.Name == "" || len([]rune(plan.Name)) > 64 ||
			plan.AmountMinor < 1000 || plan.AmountMinor > maxPaymentAmountMinor {
			return nil, fmt.Errorf("payment plan %d has an invalid ID, name or BDT amount", i+1)
		}
		if plan.Provider == "paystation" && plan.AmountMinor%100 != 0 {
			return nil, fmt.Errorf("PayStation payment plan %q must use a whole-BDT amount because its initiate-payment API accepts integer BDT", plan.ID)
		}
		if _, exists := seen[plan.ID]; exists {
			return nil, fmt.Errorf("duplicate payment plan ID %q", plan.ID)
		}
		seen[plan.ID] = struct{}{}

		allowedChannels := map[string]bool{"bkash": true, "nagad": true, "rocket": true}
		channelSeen := make(map[string]struct{}, len(plan.ManualChannels))
		if len(plan.ManualChannels) > 3 {
			return nil, fmt.Errorf("payment plan %q has too many manual channels", plan.ID)
		}
		for j, channel := range plan.ManualChannels {
			channel = strings.TrimSpace(strings.ToLower(channel))
			if !allowedChannels[channel] {
				return nil, fmt.Errorf("payment plan %q has an unsupported manual channel", plan.ID)
			}
			if _, exists := channelSeen[channel]; exists {
				return nil, fmt.Errorf("payment plan %q has a duplicate manual channel", plan.ID)
			}
			channelSeen[channel] = struct{}{}
			plan.ManualChannels[j] = channel
		}
		if plan.ManualEnabled && len(plan.ManualChannels) == 0 {
			return nil, fmt.Errorf("payment plan %q enables manual payments without a channel", plan.ID)
		}
		if !plan.ManualEnabled {
			plan.ManualChannels = append([]string(nil), plan.ManualChannels...)
		}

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

type paymentProviderStatusView struct {
	Reachable bool     `json:"reachable"`
	Providers []string `json:"providers"`
}

func adminPaymentProvidersHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	providers, err := paymentBrokerProvidersReader(ctx)
	if err != nil {
		// Never expose broker transport details or credentials to the browser.
		_ = json.NewEncoder(w).Encode(paymentProviderStatusView{Reachable: false, Providers: []string{}})
		return
	}
	_ = json.NewEncoder(w).Encode(paymentProviderStatusView{Reachable: true, Providers: providers})
}

func providersNeedingActivation(current, next []paymentPlan) []string {
	previous := make(map[string]paymentPlan, len(current))
	for _, plan := range current {
		previous[plan.ID] = plan
	}
	required := make(map[string]struct{})
	for _, plan := range next {
		if !plan.Enabled {
			continue
		}
		old, exists := previous[plan.ID]
		if !exists || !old.Enabled || old.Provider != plan.Provider {
			required[plan.Provider] = struct{}{}
		}
	}
	providers := make([]string, 0, len(required))
	for provider := range required {
		providers = append(providers, provider)
	}
	return providers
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
		normalized, err := validatePaymentPlans(plans)
		if err != nil {
			http.Error(w, `{"error":"Payment plan validation failed"}`, http.StatusBadRequest)
			return
		}
		current, err := loadPaymentPlans()
		if err != nil {
			http.Error(w, `{"error":"Could not read existing payment plans"}`, http.StatusInternalServerError)
			return
		}
		required := providersNeedingActivation(current, normalized)
		if len(required) > 0 {
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			available, brokerErr := paymentBrokerProvidersReader(ctx)
			cancel()
			if brokerErr != nil {
				http.Error(w, `{"error":"The payment broker is unavailable; newly enabling payment plans is blocked"}`, http.StatusServiceUnavailable)
				return
			}
			configured := make(map[string]struct{}, len(available))
			for _, provider := range available {
				configured[provider] = struct{}{}
			}
			for _, provider := range required {
				if _, ok := configured[provider]; !ok {
					http.Error(w, `{"error":"The selected payment provider is not configured on the broker"}`, http.StatusConflict)
					return
				}
			}
		}
		if err := savePaymentPlans(normalized); err != nil {
			http.Error(w, `{"error":"Payment plan persistence failed"}`, http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
	}
}
