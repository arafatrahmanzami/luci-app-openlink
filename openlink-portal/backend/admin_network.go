package main

import (
	"fmt"
	"net"
	"net/http"
	"os/exec"
)

// readAdminGuestNetwork reads the network values from the same UCI package
// that LuCI's checked-Apply transaction updates. These values are not stored
// in the backend's independent /data/settings.json cache.
func readAdminGuestNetwork() (string, string, error) {
	output, err := exec.Command("uci", "-q", "show", "openlink").Output()
	if err != nil {
		return "", "", err
	}
	values, err := parseOpenLinkUCIShow(output)
	if err != nil {
		return "", "", err
	}
	portalIP := values["portal_ip"]
	netmask := values["netmask"]
	if portalIP == "" || netmask == "" {
		return "", "", fmt.Errorf("guest network settings are missing")
	}
	return portalIP, netmask, nil
}

// adminRequestAllowed checks the directly connected peer address against the
// configured guest voucher subnet. Forwarded headers are intentionally ignored:
// this listener is not behind a trusted reverse proxy.
func adminRequestAllowed(remoteAddr, portalIPText, netmaskText string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil {
		remoteAddr = host
	}

	clientIP := net.ParseIP(remoteAddr).To4()
	if clientIP == nil {
		// Fail closed for malformed, IPv6, or otherwise unparseable peers.
		return false
	}
	portalIP := net.ParseIP(portalIPText).To4()
	maskIP := net.ParseIP(netmaskText).To4()
	if portalIP == nil || maskIP == nil {
		return false
	}

	mask := net.IPMask(maskIP)
	ones, bits := mask.Size()
	if bits != 32 || ones < 1 {
		return false
	}

	guestNetwork := portalIP.Mask(mask)
	return !clientIP.Mask(mask).Equal(guestNetwork)
}

// adminNetworkOnlyWithReader makes the network source testable while keeping
// the production path request-scoped. No polling daemon or stale cache is used.
func adminNetworkOnlyWithReader(next http.Handler, readNetwork func() (string, string, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		portalIP, netmask, err := readNetwork()
		if err != nil || !adminRequestAllowed(r.RemoteAddr, portalIP, netmask) {
			http.Error(w, "Administrator access is not available from the guest network", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// adminNetworkOnly prevents clients on the guest voucher subnet from accessing
// the administrator page, login, logout, or APIs through the shared FAS port.
func adminNetworkOnly(next http.Handler) http.Handler {
	return adminNetworkOnlyWithReader(next, readAdminGuestNetwork)
}
