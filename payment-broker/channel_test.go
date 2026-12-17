package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestStorePersistsVerifiedPaymentChannel(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "payment-broker.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	orderID := strings.Repeat("a", 32)
	order, _, err := store.CreateOrder("test-site", CreateOrderRequest{
		OrderID: orderID,
		Provider: "sslcommerz",
		Plan: "voucher-1h",
		AmountMinor: 1500,
		Currency: "BDT",
		VoucherSpec: VoucherSpec{
			DurationMinutes: 60,
			MaxDevices: 1,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := store.ApplyValidation(ProviderValidation{
		Provider: "sslcommerz",
		ValID: "VAL-CHANNEL-001",
		TranID: order.TransactionID,
		AmountMinor: order.AmountMinor,
		Currency: "BDT",
		Status: "VALID",
		RiskLevel: "0",
		PaymentChannel: "Nagad",
	}); err != nil {
		t.Fatal(err)
	}

	got, err := store.GetOrder("test-site", orderID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "verified" || got.PaymentChannel != "Nagad" {
		t.Fatalf("verified order did not retain its provider channel: %#v", got)
	}
}

func TestStoreRejectsUnsafePaymentChannelMetadata(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "payment-broker.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	orderID := strings.Repeat("b", 32)
	order, _, err := store.CreateOrder("test-site", CreateOrderRequest{
		OrderID: orderID,
		Provider: "sslcommerz",
		Plan: "voucher-1h",
		AmountMinor: 1500,
		Currency: "BDT",
		VoucherSpec: VoucherSpec{DurationMinutes: 60, MaxDevices: 1},
	})
	if err != nil {
		t.Fatal(err)
	}

	err = store.ApplyValidation(ProviderValidation{
		Provider: "sslcommerz",
		ValID: "VAL-CHANNEL-002",
		TranID: order.TransactionID,
		AmountMinor: order.AmountMinor,
		Currency: "BDT",
		Status: "VALID",
		RiskLevel: "0",
		PaymentChannel: "Nagad\nforged-log-entry",
	})
	if err == nil {
		t.Fatal("control characters in provider channel metadata were accepted")
	}
}
