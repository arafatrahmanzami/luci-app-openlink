package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

const telegramRouterReadTimeout = 3 * time.Second

var telegramRouterRestartServices = map[string]string{
	"opennds": "/etc/init.d/opennds",
	"dnsmasq": "/etc/init.d/dnsmasq",
	"odhcpd":  "/etc/init.d/odhcpd",
	"uhttpd":  "/etc/init.d/uhttpd",
	"rpcd":    "/etc/init.d/rpcd",
}

type telegramNetworkInterface struct {
	Interface string `json:"interface"`
	Up        bool   `json:"up"`
	Device    string `json:"device,omitempty"`
	Proto     string `json:"proto,omitempty"`
	IPv4      []struct {
		Address string `json:"address"`
		Mask    int    `json:"mask"`
	} `json:"ipv4-address,omitempty"`
	Routes []struct {
		Target  string `json:"target"`
		Mask    int    `json:"mask"`
		Nexthop string `json:"nexthop,omitempty"`
	} `json:"route,omitempty"`
	DNSServers []string `json:"dns-server,omitempty"`
}

func telegramRouterReadCommand(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), telegramRouterReadTimeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, name, args...).Output()
	if ctx.Err() != nil {
		return nil, errors.New("router status query timed out")
	}
	if err != nil {
		return nil, fmt.Errorf("router status query failed: %s", name)
	}
	if len(output) > 64*1024 {
		return nil, errors.New("router status response is too large")
	}
	return output, nil
}

func telegramAdminNetworkReadHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"GET required"}`, http.StatusMethodNotAllowed)
		return
	}
	output, err := telegramRouterReadCommand("ubus", "call", "network.interface", "dump")
	if err != nil {
		http.Error(w, `{"error":"Network interface status is unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	var envelope struct {
		Interfaces []telegramNetworkInterface `json:"interface"`
	}
	if err := json.Unmarshal(output, &envelope); err != nil {
		http.Error(w, `{"error":"Network interface status returned invalid data"}`, http.StatusBadGateway)
		return
	}
	for _, item := range envelope.Interfaces {
		if item.Interface == "" || len(item.Interface) > 32 || strings.ContainsAny(item.Interface+item.Device+item.Proto, "\r\n\x00") {
			http.Error(w, `{"error":"Network status contains invalid interface identifiers"}`, http.StatusBadGateway)
			return
		}
		for _, address := range item.IPv4 {
			if net.ParseIP(address.Address).To4() == nil || address.Mask < 0 || address.Mask > 32 {
				http.Error(w, `{"error":"Network status contains invalid IPv4 data"}`, http.StatusBadGateway)
				return
			}
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"source": "ubus network.interface dump", "interfaces": envelope.Interfaces})
}

func telegramAdminWirelessReadHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"GET required"}`, http.StatusMethodNotAllowed)
		return
	}
	output, err := telegramRouterReadCommand("ubus", "call", "network.wireless", "status")
	if err != nil {
		http.Error(w, `{"error":"Wireless status is unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	type iface struct {
		Section string `json:"section,omitempty"`
		Ifname  string `json:"ifname,omitempty"`
		Config  struct {
			SSID       string   `json:"ssid,omitempty"`
			Mode       string   `json:"mode,omitempty"`
			Network    []string `json:"network,omitempty"`
			Encryption string   `json:"encryption,omitempty"`
			Disabled   bool     `json:"disabled,omitempty"`
		} `json:"config"`
	}
	type device struct {
		Up         bool    `json:"up"`
		Disabled   bool    `json:"disabled"`
		Pending    bool    `json:"pending"`
		Interfaces []iface `json:"interfaces,omitempty"`
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(output, &raw); err != nil || raw == nil || len(raw) > 16 {
		http.Error(w, `{"error":"Wireless status returned invalid data"}`, http.StatusBadGateway)
		return
	}
	result := make(map[string]device, len(raw))
	for radio, data := range raw {
		if radio == "" || len(radio) > 32 || strings.ContainsAny(radio, "\r\n\x00") {
			http.Error(w, `{"error":"Wireless status contains invalid radio identifier"}`, http.StatusBadGateway)
			return
		}
		var item device
		if err := json.Unmarshal(data, &item); err != nil || len(item.Interfaces) > 32 {
			http.Error(w, `{"error":"Wireless status contains invalid radio data"}`, http.StatusBadGateway)
			return
		}
		for _, current := range item.Interfaces {
			if len(current.Config.SSID) > 64 || strings.ContainsAny(current.Config.SSID+current.Config.Mode+current.Config.Encryption, "\r\n\x00") {
				http.Error(w, `{"error":"Wireless status contains invalid interface data"}`, http.StatusBadGateway)
				return
			}
		}
		result[radio] = item
	}
	// The response type deliberately has no Wi-Fi key/password field.
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"source": "ubus network.wireless status", "radios": result})
}

func telegramAdminDHCPLeasesReadHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"GET required"}`, http.StatusMethodNotAllowed)
		return
	}
	info, err := os.Stat("/tmp/dhcp.leases")
	if err != nil || !info.Mode().IsRegular() || info.Size() > 256*1024 {
		http.Error(w, `{"error":"DHCP lease file is unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	data, err := os.ReadFile("/tmp/dhcp.leases")
	if err != nil {
		http.Error(w, `{"error":"Could not read DHCP leases"}`, http.StatusServiceUnavailable)
		return
	}
	type lease struct {
		Expiry   int64  `json:"expiry"`
		MAC      string `json:"mac"`
		IP       string `json:"ip"`
		Hostname string `json:"hostname,omitempty"`
	}
	rows := make([]lease, 0, 64)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || len(rows) >= 512 {
			continue
		}
		mac, macErr := net.ParseMAC(fields[1])
		ip := net.ParseIP(fields[2]).To4()
		expiry, expiryErr := strconv.ParseInt(fields[0], 10, 64)
		if macErr != nil || len(mac) != 6 || ip == nil || expiryErr != nil || expiry < 0 {
			continue
		}
		hostname := fields[3]
		if hostname == "*" || len(hostname) > 128 || strings.ContainsAny(hostname, "\r\n\x00") {
			hostname = ""
		}
		rows = append(rows, lease{Expiry: expiry, MAC: strings.ToLower(mac.String()), IP: ip.String(), Hostname: hostname})
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"source": "/tmp/dhcp.leases", "leases": rows})
}

func telegramAdminFirewallReadHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"GET required"}`, http.StatusMethodNotAllowed)
		return
	}
	output, err := telegramRouterReadCommand("uci", "-q", "show", "firewall")
	if err != nil {
		http.Error(w, `{"error":"Firewall configuration is unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	entries := make([]string, 0, 80)
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "password") || strings.Contains(lower, "secret") || strings.Contains(lower, ".key=") || strings.Contains(lower, "token") {
			if index := strings.IndexByte(line, '='); index >= 0 {
				line = line[:index+1] + "'[hidden]'"
			}
		}
		if len(line) > 512 {
			line = line[:512]
		}
		entries = append(entries, line)
		if len(entries) >= 160 {
			break
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"source": "uci show firewall", "entries": entries})
}

func telegramAdminRouterServicesReadHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"GET required"}`, http.StatusMethodNotAllowed)
		return
	}
	type serviceStatus struct {
		Service   string `json:"service"`
		Available bool   `json:"available"`
		Running   bool   `json:"running"`
	}
	names := make([]string, 0, len(telegramRouterRestartServices))
	for name := range telegramRouterRestartServices {
		names = append(names, name)
	}
	sort.Strings(names)
	rows := make([]serviceStatus, 0, len(names))
	for _, name := range names {
		_, statErr := os.Stat(telegramRouterRestartServices[name])
		item := serviceStatus{Service: name, Available: statErr == nil}
		if item.Available {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			item.Running = exec.CommandContext(ctx, "pidof", name).Run() == nil
			cancel()
		}
		rows = append(rows, item)
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"services": rows, "restart_only": true})
}

func validateTelegramRouterServicePayload(body string) error {
	if len(body) == 0 || len(body) > 512 {
		return errors.New("service action payload must contain 1 to 512 bytes")
	}
	var request struct {
		Service string `json:"service"`
		Action  string `json:"action"`
	}
	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return errors.New("service action must be one JSON object")
	}
	var trailing interface{}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("service action must contain exactly one JSON object")
	}
	if _, ok := telegramRouterRestartServices[request.Service]; !ok {
		return errors.New("service is not in the Telegram restart allowlist")
	}
	if request.Action != "restart" {
		return errors.New("only an explicit service restart is supported")
	}
	return nil
}

func telegramAdminRouterServiceActionHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, `{"error":"POST required"}`, http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 512)
	body, err := io.ReadAll(r.Body)
	if err != nil || validateTelegramRouterServicePayload(string(body)) != nil {
		http.Error(w, `{"error":"Invalid or unsupported service action"}`, http.StatusBadRequest)
		return
	}
	var request struct {
		Service string `json:"service"`
		Action  string `json:"action"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		http.Error(w, `{"error":"Invalid service action"}`, http.StatusBadRequest)
		return
	}
	path := telegramRouterRestartServices[request.Service]
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		http.Error(w, `{"error":"The requested router service is unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	_, runErr := exec.CommandContext(ctx, path, "restart").CombinedOutput()
	if ctx.Err() != nil {
		http.Error(w, `{"error":"Service restart timed out; inspect service state before retrying"}`, http.StatusGatewayTimeout)
		return
	}
	if runErr != nil {
		http.Error(w, `{"error":"Service restart failed; inspect the local router log"}`, http.StatusServiceUnavailable)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "restarted", "service": request.Service})
}
