package main

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

const identityOpenNDSSection = "opennds.@opennds[0]"

func identityOAuthWalledGardenRequirements(googleEnabled, facebookEnabled bool, brokerURL string) ([]string, []string, error) {
	if !googleEnabled && !facebookEnabled {
		return nil, nil, nil
	}
	u, err := url.Parse(strings.TrimSpace(brokerURL))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, nil, errors.New("identity broker must be configured as an HTTPS origin before OAuth sign-in can be enabled")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || len(host) > 253 || net.ParseIP(host) != nil ||
		!strings.Contains(host, ".") || strings.HasPrefix(host, ".") ||
		strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return nil, nil, errors.New("identity broker URL must use a public DNS hostname for the OpenNDS walled garden")
	}
	for _, ch := range host {
		if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-') {
			return nil, nil, errors.New("identity broker hostname contains unsupported characters")
		}
	}

	domains := make([]string, 0, 10)
	addDomain := func(value string) {
		for _, existing := range domains {
			if existing == value {
				return
			}
		}
		domains = append(domains, value)
	}
	if googleEnabled {
		for _, domain := range []string{
			"accounts.google.com", "www.gstatic.com", "ssl.gstatic.com",
			"fonts.gstatic.com", "fonts.googleapis.com",
		} {
			addDomain(domain)
		}
	}
	if facebookEnabled {
		for _, domain := range []string{
			"www.facebook.com", "facebook.com", "connect.facebook.net",
			"fbcdn.net", "static.xx.fbcdn.net",
		} {
			addDomain(domain)
		}
	}
	addDomain(host)
	sort.Strings(domains)

	ports := []string{"443"}
	if port := u.Port(); port != "" && port != "443" {
		value, parseErr := strconv.Atoi(port)
		if parseErr != nil || value < 1 || value > 65535 {
			return nil, nil, errors.New("identity broker URL has an invalid TCP port")
		}
		ports = append(ports, port)
		sort.Strings(ports)
	}
	return domains, ports, nil
}

func parseOpenNDSIdentityList(output []byte, option string) ([]string, error) {
	prefix := identityOpenNDSSection + "." + option + "="
	values := make([]string, 0)
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		raw := strings.TrimPrefix(line, prefix)
		value, err := decodeUCIShowValue(raw)
		if err != nil {
			return nil, fmt.Errorf("decode OpenNDS %s: %w", option, err)
		}
		values = append(values, strings.Fields(value)...)
	}
	return values, nil
}

func validateIdentityOAuthWalledGarden(googleEnabled, facebookEnabled bool, brokerURL string, dnsmasqVersion, openNDSConfig []byte) error {
	domains, ports, err := identityOAuthWalledGardenRequirements(googleEnabled, facebookEnabled, brokerURL)
	if err != nil || len(domains) == 0 {
		return err
	}
	version := strings.ToLower(string(dnsmasqVersion))
	if strings.Contains(version, "no-nftset") || !strings.Contains(version, "nftset") {
		return errors.New("OAuth sign-in requires dnsmasq-full with nftset support; the current dnsmasq build does not advertise nftset")
	}
	configuredDomains, err := parseOpenNDSIdentityList(openNDSConfig, "walledgarden_fqdn_list")
	if err != nil {
		return err
	}
	configuredPorts, err := parseOpenNDSIdentityList(openNDSConfig, "walledgarden_port_list")
	if err != nil {
		return err
	}
	domainSet := make(map[string]bool, len(configuredDomains))
	for _, value := range configuredDomains {
		domainSet[strings.ToLower(value)] = true
	}
	portSet := make(map[string]bool, len(configuredPorts))
	for _, value := range configuredPorts {
		portSet[value] = true
	}
	var missingDomains, missingPorts []string
	for _, domain := range domains {
		if !domainSet[domain] {
			missingDomains = append(missingDomains, domain)
		}
	}
	for _, port := range ports {
		if !portSet[port] {
			missingPorts = append(missingPorts, port)
		}
	}
	if len(missingDomains) != 0 || len(missingPorts) != 0 {
		return fmt.Errorf("OpenNDS OAuth walled garden is incomplete (missing FQDNs: %s; missing TCP ports: %s); the hotspot operator must review and enable /usr/libexec/openlink-identity-walledgarden",
			strings.Join(missingDomains, ", "), strings.Join(missingPorts, ", "))
	}
	return nil
}

func identityOAuthWalledGardenReady() error {
	googleEnabled := identityFeatureEnabled("identity_google_account_enabled")
	facebookEnabled := identityFeatureEnabled("identity_facebook_account_enabled")
	if !googleEnabled && !facebookEnabled {
		return nil
	}
	broker, err := openLinkIdentityBrokerClient()
	if err != nil {
		return fmt.Errorf("hosted identity broker is unavailable: %w", err)
	}
	dnsmasqVersion, err := exec.Command("dnsmasq", "--version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("could not verify dnsmasq build features: %w", err)
	}
	openNDSConfig, err := exec.Command("uci", "-q", "show", "opennds").Output()
	if err != nil {
		return fmt.Errorf("could not read OpenNDS walled-garden configuration: %w", err)
	}
	return validateIdentityOAuthWalledGarden(googleEnabled, facebookEnabled, broker.baseURL, dnsmasqVersion, openNDSConfig)
}
