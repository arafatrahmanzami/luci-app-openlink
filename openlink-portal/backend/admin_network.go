package main

import (
	"net"
	"net/http"
)

// adminRequestAllowed checks the directly connected peer address against the
// configured guest voucher subnet. Forwarded headers are intentionally ignored:
// this listener is not behind a trusted reverse proxy.
func adminRequestAllowed(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil {
		remoteAddr = host
	}

	clientIP := net.ParseIP(remoteAddr).To4()
	if clientIP == nil {
		// Fail closed for malformed, IPv6, or otherwise unparseable peers.
		return false
	}

	portalIPText, err := getSetting("portal_ip")
	if err != nil {
		return false
	}
	netmaskText, err := getSetting("netmask")
	if err != nil {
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

// adminNetworkOnly prevents clients on the guest voucher subnet from accessing
// the administrator page, login, logout, or APIs through the shared FAS port.
func adminNetworkOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !adminRequestAllowed(r.RemoteAddr) {
			http.Error(w, "Administrator access is not available from the guest network", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
