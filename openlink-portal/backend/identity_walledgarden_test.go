package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestIdentityOAuthWalledGardenRequirements(t *testing.T) {
	domains, ports, err := identityOAuthWalledGardenRequirements(true, false, "https://pay.example.test")
	if err != nil {
		t.Fatal(err)
	}
	wantDomains := []string{
		"accounts.google.com", "fonts.googleapis.com", "fonts.gstatic.com",
		"pay.example.test", "ssl.gstatic.com", "www.gstatic.com",
	}
	if !reflect.DeepEqual(domains, wantDomains) {
		t.Fatalf("Google OAuth domains = %#v, want %#v", domains, wantDomains)
	}
	if !reflect.DeepEqual(ports, []string{"443"}) {
		t.Fatalf("Google OAuth ports = %#v, want [443]", ports)
	}

	domains, ports, err = identityOAuthWalledGardenRequirements(false, true, "https://pay.example.test:9443")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(domains, []string{
		"connect.facebook.net", "facebook.com", "fbcdn.net",
		"pay.example.test", "static.xx.fbcdn.net", "www.facebook.com",
	}) {
		t.Fatalf("Facebook OAuth domains = %#v", domains)
	}
	if !reflect.DeepEqual(ports, []string{"443", "9443"}) {
		t.Fatalf("Facebook OAuth ports = %#v, want [443 9443]", ports)
	}
}

func TestIdentityOAuthWalledGardenRejectsUnsafeBrokerOrigins(t *testing.T) {
	for _, value := range []string{
		"http://pay.example.test",
		"https://127.0.0.1",
		"https://localhost",
		"https://pay.example.test/path",
		"https://user:pass@pay.example.test",
		"https://pay.example.test:99999",
		"https://bad..example.test",
	} {
		if _, _, err := identityOAuthWalledGardenRequirements(true, false, value); err == nil {
			t.Errorf("unsafe identity broker URL accepted: %q", value)
		}
	}
	if domains, ports, err := identityOAuthWalledGardenRequirements(false, false, ""); err != nil ||
		len(domains) != 0 || len(ports) != 0 {
		t.Fatalf("disabled OAuth providers should not require a walled garden: domains=%v ports=%v err=%v", domains, ports, err)
	}
}

func makeOpenNDSIdentityWalledGardenConfig(domains, ports []string) []byte {
	var lines []string
	for _, domain := range domains {
		lines = append(lines, "opennds.@opennds[0].walledgarden_fqdn_list='"+domain+"'")
	}
	for _, port := range ports {
		lines = append(lines, "opennds.@opennds[0].walledgarden_port_list='"+port+"'")
	}
	return []byte(strings.Join(lines, "\n"))
}

func TestValidateIdentityOAuthWalledGardenRequiresNftsetAndEveryDomainAndPort(t *testing.T) {
	domains, ports, err := identityOAuthWalledGardenRequirements(true, true, "https://pay.example.test:9443")
	if err != nil {
		t.Fatal(err)
	}
	config := makeOpenNDSIdentityWalledGardenConfig(domains, ports)
	if err := validateIdentityOAuthWalledGarden(true, true, "https://pay.example.test:9443",
		[]byte("Compile time options: IPv6 GNU-getopt no-nftset"), config); err == nil ||
		!strings.Contains(err.Error(), "dnsmasq-full with nftset") {
		t.Fatalf("dnsmasq build without nftset should fail clearly: %v", err)
	}
	if err := validateIdentityOAuthWalledGarden(true, true, "https://pay.example.test:9443",
		[]byte("Compile time options: IPv6 GNU-getopt nftset"), config); err != nil {
		t.Fatalf("complete supported walled garden was rejected: %v", err)
	}
	if err := validateIdentityOAuthWalledGarden(true, true, "https://pay.example.test:9443",
		[]byte("Compile time options: nftset"), makeOpenNDSIdentityWalledGardenConfig(domains[:len(domains)-1], ports)); err == nil ||
		!strings.Contains(err.Error(), "missing FQDNs") {
		t.Fatalf("missing FQDN was not detected: %v", err)
	}
	if err := validateIdentityOAuthWalledGarden(true, true, "https://pay.example.test:9443",
		[]byte("Compile time options: nftset"), makeOpenNDSIdentityWalledGardenConfig(domains, []string{"443"})); err == nil ||
		!strings.Contains(err.Error(), "missing TCP ports: 9443") {
		t.Fatalf("missing broker TCP port was not detected: %v", err)
	}
}
