package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAdminUpdateHandlerRejectsMissingEditableFields(t *testing.T) {
	isolateVoucherDatabase(t)

	original := Voucher{
		ID:         17,
		Code:       "KEEP-ME",
		Name:       "Existing plan",
		Duration:   180,
		Price:      2.50,
		DataLimit:  700,
		IsReusable: true,
		IsUsed:     true,
		CreatedAt:  time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		StartTime:  time.Date(2026, 1, 3, 4, 5, 6, 0, time.UTC),
		UserIP:     "192.0.2.17",
		UserMAC:    "02:00:00:00:00:17",
	}

	dataMutex.Lock()
	vouchersCache = []Voucher{original}
	err := saveVouchersLocked()
	dataMutex.Unlock()
	if err != nil {
		t.Fatalf("save initial voucher: %v", err)
	}

	validJSON := `{
		"id":17,
		"code":"NEW-CODE",
		"name":"New plan",
		"duration":240,
		"price":3.50,
		"data_limit":900,
		"is_reusable":false
	}`

	for _, missing := range []string{
		"duration", "price", "data_limit", "is_reusable",
	} {
		t.Run("missing_"+missing, func(t *testing.T) {
			var payload map[string]interface{}
			if err := json.Unmarshal([]byte(validJSON), &payload); err != nil {
				t.Fatal(err)
			}
			delete(payload, missing)

			body, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}

			req := httptest.NewRequest(http.MethodPost, "/admin/update", strings.NewReader(string(body)))
			rec := httptest.NewRecorder()
			adminUpdateHandler(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected HTTP 400 for missing %s, got %d: %s",
					missing, rec.Code, rec.Body.String())
			}

			dataMutex.RLock()
			got := append([]Voucher(nil), vouchersCache...)
			dataMutex.RUnlock()

			if len(got) != 1 || !reflect.DeepEqual(got[0], original) {
				t.Fatalf("voucher changed after rejected request: %#v", got)
			}
		})
	}
}
