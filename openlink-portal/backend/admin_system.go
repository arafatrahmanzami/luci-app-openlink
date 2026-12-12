package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const adminSystemReadTimeout = 2 * time.Second

var linuxInterfaceNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,15}$`)

type adminRouterProfile struct {
	Hostname        string `json:"hostname,omitempty"`
	Model           string `json:"model,omitempty"`
	BoardName       string `json:"board_name,omitempty"`
	Firmware        string `json:"firmware,omitempty"`
	FirmwareVersion string `json:"firmware_version,omitempty"`
	KernelVersion   string `json:"kernel_version,omitempty"`
	UptimeSeconds   uint64 `json:"uptime_seconds,omitempty"`
}

type adminManagementPeer struct {
	ClientIP string `json:"client_ip,omitempty"`
	LANIP    string `json:"lan_ip,omitempty"`
}

type adminInterfaceTraffic struct {
	Available  bool      `json:"available"`
	Interface  string    `json:"interface,omitempty"`
	Source     string    `json:"source"`
	RXBytes    uint64    `json:"rx_bytes,omitempty"`
	TXBytes    uint64    `json:"tx_bytes,omitempty"`
	CapturedAt time.Time `json:"captured_at"`
	Scope      string    `json:"scope"`
	Reason     string    `json:"reason,omitempty"`
}

type adminSystemSnapshot struct {
	Source     string                `json:"source"`
	CapturedAt time.Time             `json:"captured_at"`
	Router     adminRouterProfile    `json:"router"`
	Management adminManagementPeer   `json:"management"`
	Traffic    adminInterfaceTraffic `json:"traffic"`
}

type adminSystemDependencies struct {
	ReadFile  func(string) ([]byte, error)
	ReadUCI   func(string) (string, error)
	ReadStats func(string) (uint64, uint64, error)
	Now       func() time.Time
}

func readAdminSystemFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func readAdminSystemUCI(option string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), adminSystemReadTimeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, "uci", "-q", "get", option).Output()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", fmt.Errorf("read UCI option %s timed out: %w", option, ctxErr)
	}
	if err != nil {
		return "", fmt.Errorf("read UCI option %s: %w", option, err)
	}
	value := strings.TrimSpace(string(output))
	if value == "" {
		return "", fmt.Errorf("UCI option %s is empty", option)
	}
	return value, nil
}

func validateLinuxInterfaceName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !linuxInterfaceNamePattern.MatchString(name) || name == "." || name == ".." {
		return "", errors.New("invalid Linux interface name")
	}
	return name, nil
}

func readAdminInterfaceStats(ifName string) (uint64, uint64, error) {
	name, err := validateLinuxInterfaceName(ifName)
	if err != nil {
		return 0, 0, err
	}
	if _, err := net.InterfaceByName(name); err != nil {
		return 0, 0, fmt.Errorf("interface %s is not present: %w", name, err)
	}
	readCounter := func(counter string) (uint64, error) {
		path := filepath.Join("/sys/class/net", name, "statistics", counter)
		data, err := os.ReadFile(path)
		if err != nil {
			return 0, err
		}
		value, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("parse %s counter: %w", counter, err)
		}
		return value, nil
	}
	rx, err := readCounter("rx_bytes")
	if err != nil {
		return 0, 0, fmt.Errorf("read interface %s RX bytes: %w", name, err)
	}
	tx, err := readCounter("tx_bytes")
	if err != nil {
		return 0, 0, fmt.Errorf("read interface %s TX bytes: %w", name, err)
	}
	return rx, tx, nil
}

func readAdminSystemText(readFile func(string) ([]byte, error), path string) string {
	data, err := readFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func parseOpenWrtRelease(data []byte) map[string]string {
	values := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || len(key) > 64 {
			continue
		}
		if len(value) >= 2 {
			if value[0] == '\'' && value[len(value)-1] == '\'' {
				value = value[1 : len(value)-1]
			} else if value[0] == '"' && value[len(value)-1] == '"' {
				value = value[1 : len(value)-1]
			}
		}
		if len(value) <= 256 {
			values[key] = value
		}
	}
	return values
}

func parseProcUptimeSeconds(data []byte) (uint64, error) {
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, errors.New("uptime file is empty")
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || seconds < 0 {
		return 0, errors.New("uptime file contains an invalid value")
	}
	return uint64(seconds), nil
}

func managementClientIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err == nil {
		remoteAddr = host
	}
	ip := net.ParseIP(strings.TrimSpace(remoteAddr))
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.String()
}

func buildAdminSystemSnapshot(
	remoteAddr string,
	deps adminSystemDependencies,
) adminSystemSnapshot {
	if deps.ReadFile == nil {
		deps.ReadFile = readAdminSystemFile
	}
	if deps.ReadUCI == nil {
		deps.ReadUCI = readAdminSystemUCI
	}
	if deps.ReadStats == nil {
		deps.ReadStats = readAdminInterfaceStats
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}

	now := deps.Now().UTC()
	releaseData, _ := deps.ReadFile("/etc/openwrt_release")
	release := parseOpenWrtRelease(releaseData)
	model := readAdminSystemText(deps.ReadFile, "/tmp/sysinfo/model")
	board := readAdminSystemText(deps.ReadFile, "/tmp/sysinfo/board_name")
	if model == "" {
		model = board
	}
	uptime, _ := parseProcUptimeSeconds(mustReadFile(deps.ReadFile, "/proc/uptime"))

	profile := adminRouterProfile{
		Hostname:        readAdminSystemText(deps.ReadFile, "/proc/sys/kernel/hostname"),
		Model:           model,
		BoardName:       board,
		Firmware:        release["DISTRIB_DESCRIPTION"],
		FirmwareVersion: release["DISTRIB_RELEASE"],
		KernelVersion:   readAdminSystemText(deps.ReadFile, "/proc/sys/kernel/osrelease"),
		UptimeSeconds:   uptime,
	}
	management := adminManagementPeer{
		ClientIP: managementClientIP(remoteAddr),
	}
	if lanIP, err := deps.ReadUCI("network.lan.ipaddr"); err == nil {
		if parsed := net.ParseIP(strings.TrimSpace(lanIP)).To4(); parsed != nil {
			management.LANIP = parsed.String()
		}
	}

	traffic := adminInterfaceTraffic{
		Available:  false,
		Source:     "linux_sysfs_netdev",
		CapturedAt: now,
		Scope:      "Kernel interface byte counters; not per-device usage and may reset when the interface is recreated or its counters reset.",
		Reason:     "OpenNDS gateway interface could not be read.",
	}
	if ifName, err := deps.ReadUCI("opennds.@opennds[0].gatewayinterface"); err == nil {
		ifName, validateErr := validateLinuxInterfaceName(ifName)
		if validateErr != nil {
			traffic.Reason = "OpenNDS gateway interface name is invalid."
		} else {
			traffic.Interface = ifName
			rx, tx, statsErr := deps.ReadStats(ifName)
			if statsErr != nil {
				traffic.Reason = "Kernel counters for the OpenNDS gateway interface are unavailable."
			} else {
				traffic.Available = true
				traffic.RXBytes = rx
				traffic.TXBytes = tx
				traffic.Reason = ""
			}
		}
	}

	return adminSystemSnapshot{
		Source:     "router-local-proc-sysfs-uci",
		CapturedAt: now,
		Router:     profile,
		Management: management,
		Traffic:    traffic,
	}
}

func mustReadFile(readFile func(string) ([]byte, error), path string) []byte {
	data, _ := readFile(path)
	return data
}

func adminSystemHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, `{"error":"GET required"}`, http.StatusMethodNotAllowed)
		return
	}
	snapshot := buildAdminSystemSnapshot(r.RemoteAddr, adminSystemDependencies{})
	_ = json.NewEncoder(w).Encode(snapshot)
}
