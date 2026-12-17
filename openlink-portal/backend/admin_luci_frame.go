package main

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// adminFrameAncestors lets only the configured LuCI HTTPS origin embed the
// authenticated manager. API requests remain same-origin with the backend.
func adminFrameAncestors(next http.Handler, allowedOrigin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		policy := "frame-ancestors 'self'"
		if allowedOrigin != "" {
			policy += " " + allowedOrigin
		}
		w.Header().Set("Content-Security-Policy", policy)
		next.ServeHTTP(w, r)
	})
}

// normalizeAdminLuCIOrigin requires LuCI to use the same LAN IPv4 address as
// the OpenLink HTTPS listener; only the HTTPS scheme and an optional port vary.
func normalizeAdminLuCIOrigin(value, managementIP string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "https://" + managementIP, nil
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil ||
		u.Path != "" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || u.Hostname() != managementIP {
		return "", errors.New("LuCI HTTPS origin must use the OpenLink management LAN IP and contain no path, query, or credentials")
	}
	if strings.HasSuffix(u.Host, ":") {
		return "", errors.New("LuCI HTTPS origin has an invalid empty port")
	}
	port := u.Port()
	if port != "" {
		number, parseErr := strconv.Atoi(port)
		if parseErr != nil || number < 1 || number > 65535 {
			return "", errors.New("LuCI HTTPS origin port must be between 1 and 65535")
		}
		if number == 443 {
			port = ""
		} else {
			port = strconv.Itoa(number)
		}
	}
	ip := net.ParseIP(u.Hostname()).To4()
	if ip == nil || ip.String() != managementIP {
		return "", errors.New("LuCI HTTPS origin must use a canonical IPv4 LAN address")
	}
	if port == "" {
		return "https://" + managementIP, nil
	}
	return "https://" + managementIP + ":" + port, nil
}
