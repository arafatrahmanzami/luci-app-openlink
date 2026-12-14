package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPaymentPlanCataloguePersistsPrivateAndCanonicalPlans(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "payment_plans.json")
	t.Setenv("OPENLINK_PAYMENT_PLANS_PATH", path)
	plans := []paymentPlan{{
		ID: "wifi-1h", Name: "1 hour", AmountMinor: 5000, Enabled: true,
		VoucherSpec: PaymentVoucherSpec{DurationMinutes: 60, MaxDevices: 1, IdleTimeoutMinutes: 35},
	}}
	if err := savePaymentPlans(plans); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadPaymentPlans()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 1 || loaded[0].ID != "wifi-1h" || loaded[0].Provider != "sslcommerz" || loaded[0].AmountMinor != 5000 || loaded[0].VoucherSpec.MaxDevices != 1 || loaded[0].VoucherSpec.IdleTimeoutMinutes != 35 {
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
		"idle timeout overflow": {{ID: "idle", Name: "Idle", AmountMinor: 1000, VoucherSpec: PaymentVoucherSpec{DurationMinutes: 30, IdleTimeoutMinutes: maxNDSIdleTimeoutMinutes + 1}}},
		"invalid ID":            {{ID: "bad id", Name: "Bad", AmountMinor: 1000, VoucherSpec: PaymentVoucherSpec{DurationMinutes: 1}}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := validatePaymentPlans(plans); err == nil {
				t.Fatal("invalid payment plan catalogue was accepted")
			}
		})
	}
}

func TestPaymentPlansSupportPayStationAggregatorAndWholeBDTOnly(t *testing.T) {
	valid := paymentPlan{
		ID: "paystation-1h", Provider: "paystation", Name: "PayStation 1 hour",
		AmountMinor: 5000, Enabled: true,
		VoucherSpec: PaymentVoucherSpec{DurationMinutes: 60, MaxDevices: 1},
	}
	plans, err := validatePaymentPlans([]paymentPlan{valid})
	if err != nil || len(plans) != 1 || plans[0].Provider != "paystation" {
		t.Fatalf("PayStation plan rejected: %#v err=%v", plans, err)
	}
	valid.AmountMinor = 5050
	if _, err := validatePaymentPlans([]paymentPlan{valid}); err == nil {
		t.Fatal("PayStation accepted fractional-BDT amount")
	}
}

func TestPaymentPlansSupportShurjoPayHostedProvider(t *testing.T) {
	plan := paymentPlan{
		ID: "shurjo-1h", Provider: "shurjopay", Name: "shurjoPay 1 hour",
		AmountMinor: 5050, Enabled: true,
		VoucherSpec: PaymentVoucherSpec{DurationMinutes: 60, MaxDevices: 1},
	}
	plans, err := validatePaymentPlans([]paymentPlan{plan})
	if err != nil || len(plans) != 1 || plans[0].Provider != "shurjopay" {
		t.Fatalf("shurjoPay plan rejected: %#v err=%v", plans, err)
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
	oldReader := paymentBrokerProvidersReader
	paymentBrokerProvidersReader = func(context.Context) ([]string, error) {
		return []string{"sslcommerz"}, nil
	}
	t.Cleanup(func() { paymentBrokerProvidersReader = oldReader })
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

func TestAdminPaymentProvidersHandlerReturnsOnlyCapabilityState(t *testing.T) {
	oldReader := paymentBrokerProvidersReader
	t.Cleanup(func() { paymentBrokerProvidersReader = oldReader })

	paymentBrokerProvidersReader = func(context.Context) ([]string, error) {
		return []string{"bkash", "sslcommerz"}, nil
	}
	okRec := httptest.NewRecorder()
	adminPaymentProvidersHandler(okRec, httptest.NewRequest(http.MethodGet, "/admin/payments/providers", nil))
	if okRec.Code != http.StatusOK {
		t.Fatalf("available broker status=%d body=%s", okRec.Code, okRec.Body.String())
	}
	var status paymentProviderStatusView
	if err := json.Unmarshal(okRec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !status.Reachable || len(status.Providers) != 2 || status.Providers[0] != "bkash" {
		t.Fatalf("unexpected provider status: %#v", status)
	}
	if strings.Contains(okRec.Body.String(), "secret") || strings.Contains(okRec.Body.String(), "token") {
		t.Fatalf("provider status leaked sensitive fields: %s", okRec.Body.String())
	}

	paymentBrokerProvidersReader = func(context.Context) ([]string, error) {
		return nil, errors.New("private transport detail")
	}
	downRec := httptest.NewRecorder()
	adminPaymentProvidersHandler(downRec, httptest.NewRequest(http.MethodGet, "/admin/payments/providers", nil))
	if downRec.Code != http.StatusOK || !strings.Contains(downRec.Body.String(), `"reachable":false`) ||
		strings.Contains(downRec.Body.String(), "private transport detail") {
		t.Fatalf("unavailable broker response did not fail closed: %d %s", downRec.Code, downRec.Body.String())
	}
}

func TestPlanActivationRequiresConfiguredProviderButDisableRemainsAvailable(t *testing.T) {
	t.Setenv("OPENLINK_PAYMENT_PLANS_PATH", filepath.Join(t.TempDir(), "payment_plans.json"))
	oldReader := paymentBrokerProvidersReader
	t.Cleanup(func() { paymentBrokerProvidersReader = oldReader })
	paymentBrokerProvidersReader = func(context.Context) ([]string, error) {
		return []string{"sslcommerz"}, nil
	}

	bkashBody := `[{"id":"bkash-1h","provider":"bkash","name":"bKash 1 hour","amount_minor":5000,"enabled":true,"voucher_spec":{"duration_minutes":60,"max_devices":1}}]`
	bkashRec := httptest.NewRecorder()
	adminPaymentPlansHandler(bkashRec, httptest.NewRequest(http.MethodPost, "/admin/payments/plans", strings.NewReader(bkashBody)))
	if bkashRec.Code != http.StatusConflict {
		t.Fatalf("unconfigured provider activation status=%d want 409 body=%s", bkashRec.Code, bkashRec.Body.String())
	}

	disabledBody := `[{"id":"ssl-1h","provider":"sslcommerz","name":"Standard 1 hour","amount_minor":5000,"enabled":false,"voucher_spec":{"duration_minutes":60,"max_devices":1}}]`
	disabledRec := httptest.NewRecorder()
	adminPaymentPlansHandler(disabledRec, httptest.NewRequest(http.MethodPost, "/admin/payments/plans", strings.NewReader(disabledBody)))
	if disabledRec.Code != http.StatusNoContent {
		t.Fatalf("saving disabled plan status=%d body=%s", disabledRec.Code, disabledRec.Body.String())
	}

	paymentBrokerProvidersReader = func(context.Context) ([]string, error) { return nil, errors.New("broker down") }
	enableBody := strings.Replace(disabledBody, `"enabled":false`, `"enabled":true`, 1)
	enableRec := httptest.NewRecorder()
	adminPaymentPlansHandler(enableRec, httptest.NewRequest(http.MethodPost, "/admin/payments/plans", strings.NewReader(enableBody)))
	if enableRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("activation with unavailable broker status=%d want 503 body=%s", enableRec.Code, enableRec.Body.String())
	}
	disableRec := httptest.NewRecorder()
	adminPaymentPlansHandler(disableRec, httptest.NewRequest(http.MethodPost, "/admin/payments/plans", strings.NewReader(disabledBody)))
	if disableRec.Code != http.StatusNoContent {
		t.Fatalf("disabling plan with unavailable broker status=%d body=%s", disableRec.Code, disableRec.Body.String())
	}
}

func TestExistingEnabledPlanCanStillBeEditedWhenBrokerIsTemporarilyDown(t *testing.T) {
	t.Setenv("OPENLINK_PAYMENT_PLANS_PATH", filepath.Join(t.TempDir(), "payment_plans.json"))
	oldReader := paymentBrokerProvidersReader
	t.Cleanup(func() { paymentBrokerProvidersReader = oldReader })
	initial := []paymentPlan{{
		ID: "ssl-1h", Provider: "sslcommerz", Name: "One hour", AmountMinor: 5000,
		Enabled: true, VoucherSpec: PaymentVoucherSpec{DurationMinutes: 60, MaxDevices: 1},
	}}
	if err := savePaymentPlans(initial); err != nil {
		t.Fatal(err)
	}
	paymentBrokerProvidersReader = func(context.Context) ([]string, error) { return nil, errors.New("broker down") }
	body := `[{"id":"ssl-1h","provider":"sslcommerz","name":"Renamed one hour","amount_minor":6000,"enabled":true,"voucher_spec":{"duration_minutes":60,"max_devices":1}}]`
	rec := httptest.NewRecorder()
	adminPaymentPlansHandler(rec, httptest.NewRequest(http.MethodPost, "/admin/payments/plans", strings.NewReader(body)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("editing already-enabled plan status=%d body=%s", rec.Code, rec.Body.String())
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


func TestPaymentPlansSupportPortPosAndAamarPayHostedProviders(t *testing.T) {
	plans, err := validatePaymentPlans([]paymentPlan{
		{
			ID: "portpos-1h", Provider: "portpos", Name: "PortPos 1 hour",
			AmountMinor: 5050, Enabled: false,
			VoucherSpec: PaymentVoucherSpec{DurationMinutes: 60, MaxDevices: 1},
		},
		{
			ID: "aamarpay-1h", Provider: "aamarpay", Name: "aamarPay 1 hour",
			AmountMinor: 5099, Enabled: false,
			VoucherSpec: PaymentVoucherSpec{DurationMinutes: 60, MaxDevices: 1},
		},
	})
	if err != nil || len(plans) != 2 || plans[0].Provider != "portpos" || plans[1].Provider != "aamarpay" {
		t.Fatalf("PortPos/aamarPay plans rejected: %#v err=%v", plans, err)
	}
}
