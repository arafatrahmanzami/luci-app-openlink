package main

import (
	"strings"
	"testing"
)

func TestTelegramRouterServicePayloadAllowlist(t *testing.T) {
	valid := []string{
		`{"service":"opennds","action":"restart"}`,
		`{"service":"dnsmasq","action":"restart"}`,
		`{"service":"odhcpd","action":"restart"}`,
		`{"service":"uhttpd","action":"restart"}`,
		`{"service":"rpcd","action":"restart"}`,
	}
	for _, body := range valid {
		if err := validateTelegramRouterServicePayload(body); err != nil {
			t.Errorf("valid restart rejected: %s: %v", body, err)
		}
	}
	invalid := []string{
		`{"service":"network","action":"restart"}`,
		`{"service":"firewall","action":"restart"}`,
		`{"service":"dnsmasq","action":"stop"}`,
		`{"service":"dnsmasq","action":"start"}`,
		`{"service":"dnsmasq","action":"reload"}`,
		`{"service":"../../bin/sh","action":"restart"}`,
		`{"service":"dnsmasq","action":"restart","command":"id"}`,
		`{"service":"dnsmasq","action":"restart"} {}`,
		`{}`,
	}
	for _, body := range invalid {
		if err := validateTelegramRouterServicePayload(body); err == nil {
			t.Errorf("unsafe service action accepted: %s", body)
		}
	}
}

func TestTelegramRouterAdminRoutesAreExplicit(t *testing.T) {
	for _, name := range []string{"router-network", "router-wireless", "router-dhcp-leases", "router-firewall", "router-services"} {
		route, ok := telegramRemoteAdminReadRoutes[name]
		if !ok || route.Handler == nil || !strings.HasPrefix(route.Path, "/admin/router/") {
			t.Errorf("missing or invalid router read route %s", name)
		}
	}
	if route, ok := telegramRemoteAdminWriteRoutes["router-service"]; !ok || route.Handler == nil || route.Path != "/admin/router/service" {
		t.Fatal("router service restart route is missing")
	}
}
