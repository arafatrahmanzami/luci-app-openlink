package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProviderPassHistoryAdminPageIsPackagedAndUsesSafeRendering(t *testing.T) {
	pagePath := filepath.Join("..", "files", "admin", "provider-pass-history.html")
	pageBytes, err := os.ReadFile(pagePath)
	if err != nil {
		t.Fatalf("read Provider Pass admin page: %v", err)
	}
	page := string(pageBytes)

	for _, required := range []string{
		"/admin/provider-pass/history?limit=100",
		"/admin/provider-pass/history/verify",
		"/admin/provider-pass/history/export",
		"credentials: \"same-origin\"",
		"textContent",
		"unverified legacy prefix",
	} {
		if !strings.Contains(page, required) {
			t.Errorf("Provider Pass admin page is missing %q", required)
		}
	}
	if strings.Contains(page, "innerHTML") || strings.Contains(page, "document.write(") {
		t.Fatal("Provider Pass admin page uses an unsafe HTML insertion API")
	}

	makefileBytes, err := os.ReadFile(filepath.Join("..", "Makefile"))
	if err != nil {
		t.Fatalf("read backend package Makefile: %v", err)
	}
	if !strings.Contains(string(makefileBytes), "$(INSTALL_DATA) ./files/admin/provider-pass-history.html $(1)/www/voucher/admin/provider-pass-history.html") {
		t.Fatal("backend package Makefile does not explicitly install the Provider Pass history page")
	}
}
