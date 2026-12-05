package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	if len(loaded) != 1 || loaded[0].ID != "wifi-1h" || loaded[0].AmountMinor != 5000 || loaded[0].VoucherSpec.MaxDevices != 1 {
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
