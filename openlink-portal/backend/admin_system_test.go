package main

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseOpenWrtRelease(t *testing.T) {
	values := parseOpenWrtRelease([]byte(`
DISTRIB_ID='X-WRT'
DISTRIB_RELEASE='26.10'
DISTRIB_REVISION='r12345'
DISTRIB_DESCRIPTION="X-WRT 26.10 snapshot"
# ignored comment
INVALID
`))
	if values["DISTRIB_ID"] != "X-WRT" || values["DISTRIB_RELEASE"] != "26.10" ||
		values["DISTRIB_REVISION"] != "r12345" || values["DISTRIB_DESCRIPTION"] != "X-WRT 26.10 snapshot" {
		t.Fatalf("release values = %#v", values)
	}
}

func TestParseProcUptimeSeconds(t *testing.T) {
	got, err := parseProcUptimeSeconds([]byte("123.78 456.00"))
	if err != nil || got != 123 {
		t.Fatalf("parseProcUptimeSeconds() = %d, %v", got, err)
	}
	for _, invalid := range []string{"", "not-a-number 1", "-1 0"} {
		if _, err := parseProcUptimeSeconds([]byte(invalid)); err == nil {
			t.Errorf("invalid uptime %q was accepted", invalid)
		}
	}
}

func TestValidateLinuxInterfaceName(t *testing.T) {
	for _, valid := range []string{"br-voucher", "eth0.2", "wlan0", "phy0-ap0"} {
		if got, err := validateLinuxInterfaceName(valid); err != nil || got != valid {
			t.Errorf("valid interface %q: got %q err=%v", valid, got, err)
		}
	}
	for _, invalid := range []string{"", "../etc/passwd", "br-voucher/../../tmp", "name with spaces", "1234567890123456", ".."} {
		if _, err := validateLinuxInterfaceName(invalid); err == nil {
			t.Errorf("invalid interface %q was accepted", invalid)
		}
	}
}

func TestManagementClientIP(t *testing.T) {
	if got := managementClientIP("192.168.15.10:45432"); got != "192.168.15.10" {
		t.Fatalf("IPv4 peer = %q", got)
	}
	if got := managementClientIP("[2001:db8::5]:443"); got != "2001:db8::5" {
		t.Fatalf("IPv6 peer = %q", got)
	}
	if got := managementClientIP("not-an-address"); got != "" {
		t.Fatalf("invalid peer = %q, want empty", got)
	}
}

func TestBuildAdminSystemSnapshotUsesLocalSources(t *testing.T) {
	now := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	files := map[string][]byte{
		"/etc/openwrt_release":       []byte("DISTRIB_DESCRIPTION='X-WRT 26.10 snapshot'\nDISTRIB_RELEASE='26.10'\n"),
		"/tmp/sysinfo/model":         []byte("Xiaomi Mi Router 3\n"),
		"/tmp/sysinfo/board_name":    []byte("xiaomi,miwifi-r3\n"),
		"/proc/sys/kernel/hostname":  []byte("OpenWrt\n"),
		"/proc/sys/kernel/osrelease": []byte("6.18.55\n"),
		"/proc/uptime":               []byte("9876.5 1234.0\n"),
	}
	deps := adminSystemDependencies{
		ReadFile: func(path string) ([]byte, error) {
			value, ok := files[path]
			if !ok {
				return nil, errors.New("not found")
			}
			return value, nil
		},
		ReadUCI: func(option string) (string, error) {
			switch option {
			case "network.lan.ipaddr":
				return "192.168.15.1", nil
			case "opennds.@opennds[0].gatewayinterface":
				return "br-voucher", nil
			default:
				return "", errors.New("unknown option")
			}
		},
		ReadStats: func(ifName string) (uint64, uint64, error) {
			if ifName != "br-voucher" {
				t.Fatalf("counter interface = %q", ifName)
			}
			return 123456, 654321, nil
		},
		Now: func() time.Time { return now },
	}
	got := buildAdminSystemSnapshot("192.168.15.20:4455", deps)
	if got.Source != "router-local-proc-sysfs-uci" || !got.CapturedAt.Equal(now) {
		t.Fatalf("snapshot metadata = %#v", got)
	}
	if got.Router.Hostname != "OpenWrt" || got.Router.Model != "Xiaomi Mi Router 3" ||
		got.Router.BoardName != "xiaomi,miwifi-r3" || got.Router.Firmware != "X-WRT 26.10 snapshot" ||
		got.Router.FirmwareVersion != "26.10" || got.Router.KernelVersion != "6.18.55" ||
		got.Router.UptimeSeconds != 9876 {
		t.Fatalf("router profile = %#v", got.Router)
	}
	if got.Management.ClientIP != "192.168.15.20" || got.Management.LANIP != "192.168.15.1" {
		t.Fatalf("management profile = %#v", got.Management)
	}
	if !got.Traffic.Available || got.Traffic.Interface != "br-voucher" ||
		got.Traffic.RXBytes != 123456 || got.Traffic.TXBytes != 654321 ||
		got.Traffic.Source != "linux_sysfs_netdev" ||
		!strings.Contains(got.Traffic.Scope, "not per-device usage") {
		t.Fatalf("traffic snapshot = %#v", got.Traffic)
	}
}

func TestBuildAdminSystemSnapshotDoesNotInventUnavailableTraffic(t *testing.T) {
	now := time.Now().UTC()
	deps := adminSystemDependencies{
		ReadFile: func(string) ([]byte, error) { return nil, errors.New("not found") },
		ReadUCI: func(option string) (string, error) {
			if option == "network.lan.ipaddr" {
				return "192.168.15.1", nil
			}
			return "", errors.New("gateway interface not configured")
		},
		ReadStats: func(string) (uint64, uint64, error) {
			t.Fatal("traffic counters must not be read without a verified interface")
			return 0, 0, nil
		},
		Now: func() time.Time { return now },
	}
	got := buildAdminSystemSnapshot("192.168.15.20:4455", deps)
	if got.Traffic.Available || got.Traffic.Interface != "" || got.Traffic.RXBytes != 0 ||
		got.Traffic.TXBytes != 0 || got.Traffic.Reason == "" {
		t.Fatalf("unavailable traffic must remain explicitly unavailable: %#v", got.Traffic)
	}
}

func TestAdminSystemHandlerRequiresGET(t *testing.T) {
	request := httptest.NewRequest("POST", "/admin/system", strings.NewReader("{}"))
	response := httptest.NewRecorder()
	adminSystemHandler(response, request)
	if response.Code != 405 || response.Header().Get("Allow") != "GET" {
		t.Fatalf("POST response = %d, Allow=%q", response.Code, response.Header().Get("Allow"))
	}
}
