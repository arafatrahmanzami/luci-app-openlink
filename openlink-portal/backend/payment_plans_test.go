package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"
	"testing"
)

func TestPaymentPlanCataloguePersistsPrivateAndCanonicalPlans(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "payment_plans.json")
	t.Setenv("OPENLINK_PAYMENT_PLANS_PATH", path)
	plans := []paymentPlan{{
		ID: "wifi-1h", Name: "1 hour", AmountMinor: 5000, Enabled: true,
		VoucherSpec: PaymentVoucherSpec{DurationMinutes: 60, MaxDevices: 1},
	}}
	if err := savePaymentPlans(plans); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadPaymentPlans()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 1 || loaded[0].ID != "wifi-1h" || loaded[0].Provider != "sslcommerz" || loaded[0].AmountMinor != 5000 || loaded[0].VoucherSpec.MaxDevices != 1 {
		t.Fatalf("unexpected stored plan: %#v", loaded)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("payment plan file mode=%o want 600", info.Mode().Perm())
	}
}

func TestPaymentPlanCatalogueRejectsInvalidAndDuplicatePlans(t *testing.T) {
	valid := paymentPlan{ID: "wifi-1h", Name: "1 hour", AmountMinor: 5000, Enabled: true, VoucherSpec: PaymentVoucherSpec{DurationMinutes: 60, MaxDevices: 1}}
	for name, plans := range map[string][]paymentPlan{
		"duplicate IDs":         {valid, valid},
		"below gateway minimum": {{ID: "tiny", Name: "Tiny", AmountMinor: 999, VoucherSpec: PaymentVoucherSpec{DurationMinutes: 1}}},
		"invalid duration":      {{ID: "zero", Name: "Zero", AmountMinor: 1000, VoucherSpec: PaymentVoucherSpec{DurationMinutes: 0}}},
		"invalid ID":            {{ID: "bad id", Name: "Bad", AmountMinor: 1000, VoucherSpec: PaymentVoucherSpec{DurationMinutes: 1}}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := validatePaymentPlans(plans); err == nil {
				t.Fatal("invalid payment plan catalogue was accepted")
			}
		})
	}
}

func TestPaymentPlansSupportDirectBKashAndRejectUnimplementedProviders(t *testing.T) {
	valid := paymentPlan{
		ID: "bkash-1h", Provider: "bkash", Name: "bKash 1 hour", AmountMinor: 5000, Enabled: true,
		VoucherSpec: PaymentVoucherSpec{DurationMinutes: 60, MaxDevices: 1},
	}
	plans, err := validatePaymentPlans([]paymentPlan{valid})
	if err != nil || len(plans) != 1 || plans[0].Provider != "bkash" {
		t.Fatalf("direct bKash plan was not preserved: %#v err=%v", plans, err)
	}
	valid.Provider = "nagad"
	if _, err := validatePaymentPlans([]paymentPlan{valid}); err == nil {
		t.Fatal("Nagad was accepted as selectable before an adapter is implemented")
	}
	valid.Provider = "rocket"
	if _, err := validatePaymentPlans([]paymentPlan{valid}); err == nil {
		t.Fatal("Rocket was accepted as selectable before an adapter is implemented")
	}
}

func TestPaymentFeatureIsOptionalAndFailsClosedByDefault(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("OPENLINK_PAYMENT_PLANS_PATH", filepath.Join(tmp, "payment_plans.json"))
	previousConfigPath := paymentBrokerConfigPath
	paymentBrokerConfigPath = filepath.Join(tmp, "payment-broker.json")
	t.Cleanup(func() { paymentBrokerConfigPath = previousConfigPath })

	if paymentFeatureReady() {
		t.Fatal("payments must be disabled when no plans or broker are configured")
	}
	plan := paymentPlan{
		ID: "wifi-1h", Name: "1 hour", AmountMinor: 5000, Enabled: true,
		VoucherSpec: PaymentVoucherSpec{DurationMinutes: 60, MaxDevices: 1},
	}
	if err := savePaymentPlans([]paymentPlan{plan}); err != nil {
		t.Fatal(err)
	}
	if paymentFeatureReady() {
		t.Fatal("payments must remain disabled without a valid broker connection")
	}

	brokerConfig := []byte(`{"url":"https://pay.example.test","site_id":"test-site","site_key_hex":"` + strings.Repeat("ab", 32) + `"}`)
	if err := os.WriteFile(paymentBrokerConfigPath, brokerConfig, 0600); err != nil {
		t.Fatal(err)
	}
	if !paymentFeatureReady() {
		t.Fatal("payments should be available with a valid broker and enabled plan")
	}

	plan.Enabled = false
	if err := savePaymentPlans([]paymentPlan{plan}); err != nil {
		t.Fatal(err)
	}
	if paymentFeatureReady() {
		t.Fatal("payments must be hidden when all plans are disabled")
	}
}

func TestPaymentPortalReturnsNotFoundWhenPaymentsAreNotConfigured(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("OPENLINK_PAYMENT_PLANS_PATH", filepath.Join(tmp, "payment_plans.json"))
	previousConfigPath := paymentBrokerConfigPath
	paymentBrokerConfigPath = filepath.Join(tmp, "missing-broker.json")
	t.Cleanup(func() { paymentBrokerConfigPath = previousConfigPath })

	req := httptest.NewRequest(http.MethodGet, "/payment", nil)
	rec := httptest.NewRecorder()
	paymentPortalHandler(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("payment page status=%d want=%d body=%s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

func TestAdminPaymentPlanHandlerGetAndPost(t *testing.T) {
	t.Setenv("OPENLINK_PAYMENT_PLANS_PATH", filepath.Join(t.TempDir(), "payment_plans.json"))
	body := `[{"id":"wifi-1h","name":"1 hour","amount_minor":5000,"enabled":true,"voucher_spec":{"duration_minutes":60,"data_limit_mb":0,"upload_limit_kbit":0,"download_limit_kbit":0,"reusable":false,"max_devices":1}}]`
	post := httptest.NewRequest(http.MethodPost, "/admin/payments/plans", strings.NewReader(body))
	postRec := httptest.NewRecorder()
	adminPaymentPlansHandler(postRec, post)
	if postRec.Code != http.StatusNoContent {
		t.Fatalf("POST status=%d body=%s", postRec.Code, postRec.Body.String())
	}
	get := httptest.NewRequest(http.MethodGet, "/admin/payments/plans", nil)
	getRec := httptest.NewRecorder()
	adminPaymentPlansHandler(getRec, get)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET status=%d body=%s", getRec.Code, getRec.Body.String())
	}
	var saved []paymentPlan
	if err := json.Unmarshal(getRec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0].ID != "wifi-1h" {
		t.Fatalf("unexpected GET catalogue: %#v", saved)
	}
}

func TestCreatePaymentOrderForPlanPreservesSelectedProvider(t *testing.T) {
	setupPaymentOrderTest(t)
	now := time.Now().UTC()
	plan := paymentPlan{
		ID: "bkash-1h", Provider: "bkash", Name: "bKash 1 hour",
		AmountMinor: 5000, Enabled: true,
		VoucherSpec: PaymentVoucherSpec{DurationMinutes: 60, MaxDevices: 1},
	}
	order, err := createPaymentOrderForPlan(plan, "bkash-plan-order-key-01", now)
	if err != nil {
		t.Fatal(err)
	}
	if order.Provider != "bkash" {
		t.Fatalf("selected bKash plan created provider %q, want bkash", order.Provider)
	}

	// Existing plans without a provider field remain SSLCOMMERZ plans.
	legacy := plan
	legacy.ID = "legacy-1h"
	legacy.Provider = ""
	legacyOrder, err := createPaymentOrderForPlan(legacy, "legacy-plan-order-key-01", now)
	if err != nil {
		t.Fatal(err)
	}
	if legacyOrder.Provider != "sslcommerz" {
		t.Fatalf("legacy plan created provider %q, want sslcommerz", legacyOrder.Provider)
	}
}

