package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type adminHTTPSConfig struct {
	Enabled    bool
	Address    string
	LuCIOrigin string
	TLS        *tls.Config
}

// shouldBlockHTTPAdmin keeps plaintext management closed whenever HTTPS was
// requested or its configuration/listener could not be validated. Portal/FAS
// traffic remains available independently.
func shouldBlockHTTPAdmin(config adminHTTPSConfig, configErr, listenerErr error) bool {
	return configErr != nil || config.Enabled || listenerErr != nil
}

func readAdminHTTPSConfig() (adminHTTPSConfig, error) {
	output, err := exec.Command("uci", "-q", "show", "openlink").Output()
	if err != nil {
		return adminHTTPSConfig{}, fmt.Errorf("read OpenLink HTTPS management settings: %w", err)
	}
	values, err := parseOpenLinkUCIShow(output)
	if err != nil {
		return adminHTTPSConfig{}, err
	}
	if enabled := strings.TrimSpace(values["admin_https_enabled"]); enabled == "" || enabled == "0" {
		return adminHTTPSConfigFromValues(values, nil, time.Now())
	} else if enabled != "1" {
		return adminHTTPSConfig{}, errors.New("admin_https_enabled must be 0 or 1")
	}

	// Bind only to the configured LAN management address, never to an
	// arbitrary local address that could belong to the guest voucher bridge.
	lanOutput, err := exec.Command("uci", "-q", "get", "network.lan.ipaddr").Output()
	if err != nil {
		return adminHTTPSConfig{}, fmt.Errorf("read trusted LAN management address: %w", err)
	}
	lanIP := net.ParseIP(strings.TrimSpace(string(lanOutput))).To4()
	if lanIP == nil {
		return adminHTTPSConfig{}, errors.New("network.lan.ipaddr must contain a valid IPv4 management address")
	}
	addresses, err := localInterfaceIPs()
	if err != nil {
		return adminHTTPSConfig{}, fmt.Errorf("inspect local interface addresses: %w", err)
	}
	var trustedLANIPs []net.IP
	for _, address := range addresses {
		if address.To4() != nil && address.To4().Equal(lanIP) {
			trustedLANIPs = append(trustedLANIPs, lanIP)
			break
		}
	}
	return adminHTTPSConfigFromValues(values, trustedLANIPs, time.Now())
}

func localInterfaceIPs() ([]net.IP, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var result []net.IP
	for _, iface := range interfaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch value := addr.(type) {
			case *net.IPNet:
				ip = value.IP
			case *net.IPAddr:
				ip = value.IP
			}
			if v4 := ip.To4(); v4 != nil {
				result = append(result, append(net.IP(nil), v4...))
			}
		}
	}
	return result, nil
}

func adminHTTPSConfigFromValues(values map[string]string, localIPs []net.IP, now time.Time) (adminHTTPSConfig, error) {
	enabled := strings.TrimSpace(values["admin_https_enabled"])
	if enabled == "" || enabled == "0" {
		return adminHTTPSConfig{Enabled: false}, nil
	}
	if enabled != "1" {
		return adminHTTPSConfig{}, errors.New("admin_https_enabled must be 0 or 1")
	}
	address := strings.TrimSpace(values["admin_https_bind"])
	certPath := strings.TrimSpace(values["admin_https_cert"])
	keyPath := strings.TrimSpace(values["admin_https_key"])
	if address == "" || certPath == "" || keyPath == "" {
		return adminHTTPSConfig{}, errors.New("HTTPS management requires an explicit bind address, certificate, and private key")
	}
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return adminHTTPSConfig{}, errors.New("HTTPS management bind address must be an IPv4 address and explicit port")
	}
	ip := net.ParseIP(host).To4()
	port, portErr := strconv.Atoi(portText)
	if ip == nil || portErr != nil || port < 1 || port > 65535 || ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() {
		return adminHTTPSConfig{}, errors.New("HTTPS management bind address must use a valid non-loopback local IPv4 address and port")
	}
	assigned := false
	for _, candidate := range localIPs {
		if candidate.To4() != nil && candidate.To4().Equal(ip) {
			assigned = true
			break
		}
	}
	if !assigned {
		return adminHTTPSConfig{}, errors.New("HTTPS management bind address is not assigned to the trusted LAN management interface")
	}
	if !filepath.IsAbs(certPath) || !filepath.IsAbs(keyPath) {
		return adminHTTPSConfig{}, errors.New("HTTPS certificate and key paths must be absolute")
	}
	certInfo, err := os.Lstat(certPath)
	if err != nil || !certInfo.Mode().IsRegular() || certInfo.Size() < 1 || certInfo.Size() > 1024*1024 {
		return adminHTTPSConfig{}, errors.New("HTTPS certificate file is missing, non-regular, or too large")
	}
	keyInfo, err := os.Lstat(keyPath)
	if err != nil || !keyInfo.Mode().IsRegular() || keyInfo.Size() < 1 || keyInfo.Size() > 1024*1024 {
		return adminHTTPSConfig{}, errors.New("HTTPS private-key file is missing, non-regular, or too large")
	}
	if keyInfo.Mode().Perm()&0077 != 0 {
		return adminHTTPSConfig{}, errors.New("HTTPS private-key permissions must not grant group or other access")
	}
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return adminHTTPSConfig{}, fmt.Errorf("load HTTPS certificate and private key: %w", err)
	}
	if len(pair.Certificate) == 0 {
		return adminHTTPSConfig{}, errors.New("HTTPS certificate chain is empty")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return adminHTTPSConfig{}, fmt.Errorf("parse HTTPS leaf certificate: %w", err)
	}
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return adminHTTPSConfig{}, errors.New("HTTPS certificate is not currently valid")
	}
	if err := leaf.VerifyHostname(host); err != nil {
		return adminHTTPSConfig{}, fmt.Errorf("HTTPS certificate must contain the management bind IP as an IP SAN: %w", err)
	}
	luciOrigin, err := normalizeAdminLuCIOrigin(values["admin_https_luci_origin"], host)
	if err != nil {
		return adminHTTPSConfig{}, err
	}
	pair.Leaf = leaf
	return adminHTTPSConfig{
		Enabled:    true,
		Address:    address,
		LuCIOrigin: luciOrigin,
		TLS: &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{pair},
		},
	}, nil
}

func startAdminHTTPS(config adminHTTPSConfig, handler http.Handler) error {
	if !config.Enabled || config.TLS == nil || handler == nil {
		return errors.New("HTTPS management listener requires an enabled, validated configuration and handler")
	}
	listener, err := net.Listen("tcp", config.Address)
	if err != nil {
		return fmt.Errorf("bind HTTPS management listener: %w", err)
	}
	server := &http.Server{
		Handler:           handler,
		TLSConfig:         config.TLS,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	go func() {
		err := server.Serve(tls.NewListener(listener, config.TLS))
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTPS management listener stopped: %v", err)
		}
	}()
	return nil
}
