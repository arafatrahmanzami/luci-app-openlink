package main

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAdminStatsHandlerUsesOpenNDSLiveClientCount(t *testing.T) {
	original := append([]Voucher(nil), vouchersCache...)
	t.Cleanup(func() {
		dataMutex.Lock()
		vouchersCache = original
		dataMutex.Unlock()
	})

	dataMutex.Lock()
	vouchersCache = []Voucher{{
		ID:        1,
		IsUsed:    true,
		Duration:  60,
		StartTime: time.Now(),
	}}
	dataMutex.Unlock()

	req := httptest.NewRequest("GET", "/admin/stats", nil)
	rec := httptest.NewRecorder()
	adminStatsHandlerWithLiveUsers(rec, req, func() (int, error) {
		return 7, nil
	})

	if rec.Code != 200 {
		t.Fatalf("admin stats status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var response map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode admin stats response: %v", err)
	}
	if got := response["live_users"]; got != float64(7) {
		t.Fatalf("live_users = %#v, want 7 from OpenNDS", got)
	}
	if response["live_users_available"] != true {
		t.Fatalf("live_users_available = %#v, want true", response["live_users_available"])
	}
	if got := response["active_vouchers"]; got != float64(1) {
		t.Fatalf("active_vouchers = %#v, want 1", got)
	}
}

func TestAdminStatsHandlerMarksLiveCountUnavailableInsteadOfGuessing(t *testing.T) {
	original := append([]Voucher(nil), vouchersCache...)
	t.Cleanup(func() {
		dataMutex.Lock()
		vouchersCache = original
		dataMutex.Unlock()
	})

	dataMutex.Lock()
	vouchersCache = []Voucher{{
		ID:        1,
		IsUsed:    true,
		Duration:  60,
		StartTime: time.Now(),
	}}
	dataMutex.Unlock()

	req := httptest.NewRequest("GET", "/admin/stats", nil)
	rec := httptest.NewRecorder()
	adminStatsHandlerWithLiveUsers(rec, req, func() (int, error) {
		return 0, errors.New("openNDS unavailable")
	})

	if rec.Code != 200 {
		t.Fatalf("admin stats status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var response map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode admin stats response: %v", err)
	}
	if response["live_users"] != nil {
		t.Fatalf("live_users = %#v, want null when OpenNDS cannot be queried", response["live_users"])
	}
	if response["live_users_available"] != false {
		t.Fatalf("live_users_available = %#v, want false", response["live_users_available"])
	}
	if got := response["active_vouchers"]; got != float64(1) {
		t.Fatalf("active_vouchers = %#v, want 1; must remain separate from live users", got)
	}
}
