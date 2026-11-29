package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"sort"
	"strconv"
	"strings"
)

const (
	openLinkQuotaFamily = "inet"
	openLinkQuotaTable  = "openlink_quota"
	openLinkQuotaMap    = "client_quota"
	openLinkClientSet   = "clients"
	megabyteBytes       = uint64(1000000)
)

type nftQuotaSnapshot struct {
	Name       string
	LimitBytes uint64
	UsedBytes  uint64
	MatchOver  bool
	Exceeded   bool
}

func nftQuotaName(voucherID int) (string, error) {
	if voucherID <= 0 {
		return "", errors.New("voucher ID must be positive")
	}
	return "olq_" + strconv.Itoa(voucherID), nil
}

// OpenLink displays voucher limits in decimal MB.
func voucherQuotaLimitBytes(voucher Voucher) (uint64, error) {
	if voucher.DataLimit < 0 {
		return 0, errors.New("voucher data limit cannot be negative")
	}
	limit := uint64(voucher.DataLimit)
	if limit > math.MaxUint64/megabyteBytes {
		return 0, errors.New("voucher data limit overflows bytes")
	}
	return limit * megabyteBytes, nil
}

func validateNftBridgeName(bridge string) error {
	if len(bridge) < 1 || len(bridge) > 15 {
		return errors.New("invalid voucher interface name length")
	}
	for _, c := range bridge {
		if !((c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '_' || c == '-' || c == '.') {
			return errors.New("invalid voucher interface name")
		}
	}
	return nil
}

// buildNftQuotaBootstrap produces a dedicated nftables table.
// Upload is counted entering the voucher interface; download is counted
// leaving it. Both directions reference the same named quota for each IP.
// Traffic routed back out through the voucher interface is excluded.
func buildNftQuotaBootstrap(vouchers []Voucher, bridge string) (string, error) {
	if err := validateNftBridgeName(bridge); err != nil {
		return "", err
	}

	seen := make(map[int]bool)
	clientQuota := make(map[string]string)
	hasLimitedVoucher := false

	for _, voucher := range vouchers {
		if voucher.ID <= 0 {
			return "", errors.New("voucher ID must be positive")
		}
		if seen[voucher.ID] {
			return "", fmt.Errorf("duplicate voucher ID %d", voucher.ID)
		}
		seen[voucher.ID] = true

		limit, err := voucherQuotaLimitBytes(voucher)
		if err != nil {
			return "", fmt.Errorf("voucher %d: %w", voucher.ID, err)
		}
		if limit == 0 {
			continue
		}

		hasLimitedVoucher = true
		name, err := nftQuotaName(voucher.ID)
		if err != nil {
			return "", err
		}

		for _, binding := range voucher.DeviceBindings {
			if binding.IP == "" || binding.SessionToken == "" {
				continue
			}
			addr, err := netip.ParseAddr(binding.IP)
			if err != nil || !addr.Is4() {
				return "", fmt.Errorf(
					"voucher %d has invalid active IPv4 address %q",
					voucher.ID, binding.IP,
				)
			}

			ip := addr.String()
			if previous, exists := clientQuota[ip]; exists && previous != name {
				return "", fmt.Errorf(
					"active client IP %s is assigned to multiple vouchers", ip,
				)
			}
			clientQuota[ip] = name
		}
	}

	if !hasLimitedVoucher {
		return "", nil
	}

	var commands strings.Builder

	fmt.Fprintf(&commands, "add table %s %s\n",
		openLinkQuotaFamily, openLinkQuotaTable)
	fmt.Fprintf(&commands,
		"add map %s %s %s { type ipv4_addr : quota; }\n",
		openLinkQuotaFamily, openLinkQuotaTable, openLinkQuotaMap)
	fmt.Fprintf(&commands,
		"add set %s %s %s { type ipv4_addr; }\n",
		openLinkQuotaFamily, openLinkQuotaTable, openLinkClientSet)
	fmt.Fprintf(&commands,
		"add chain %s %s forward { type filter hook forward priority 1; policy accept; }\n",
		openLinkQuotaFamily, openLinkQuotaTable)

	for _, voucher := range vouchers {
		limit, _ := voucherQuotaLimitBytes(voucher)
		if limit == 0 {
			continue
		}
		name, _ := nftQuotaName(voucher.ID)
		fmt.Fprintf(&commands,
			"add quota %s %s %s { until %d bytes used %d bytes; }\n",
			openLinkQuotaFamily, openLinkQuotaTable, name,
			limit, voucher.DataUsedBytes,
		)
	}

	ips := make([]string, 0, len(clientQuota))
	for ip := range clientQuota {
		ips = append(ips, ip)
	}
	sort.Strings(ips)

	for _, ip := range ips {
		fmt.Fprintf(&commands,
			"add element %s %s %s { %s : %q }\n",
			openLinkQuotaFamily, openLinkQuotaTable, openLinkQuotaMap,
			ip, clientQuota[ip],
		)
		fmt.Fprintf(&commands,
			"add element %s %s %s { %s }\n",
			openLinkQuotaFamily, openLinkQuotaTable, openLinkClientSet, ip,
		)
	}

	fmt.Fprintf(&commands,
		"add rule %s %s forward iifname %q oifname != %q quota name ip saddr map @%s accept\n",
		openLinkQuotaFamily, openLinkQuotaTable, bridge, bridge, openLinkQuotaMap)
	fmt.Fprintf(&commands,
		"add rule %s %s forward oifname %q iifname != %q quota name ip daddr map @%s accept\n",
		openLinkQuotaFamily, openLinkQuotaTable, bridge, bridge, openLinkQuotaMap)
	fmt.Fprintf(&commands,
		"add rule %s %s forward iifname %q oifname != %q ip saddr @%s drop\n",
		openLinkQuotaFamily, openLinkQuotaTable, bridge, bridge, openLinkClientSet)
	fmt.Fprintf(&commands,
		"add rule %s %s forward oifname %q iifname != %q ip daddr @%s drop\n",
		openLinkQuotaFamily, openLinkQuotaTable, bridge, bridge, openLinkClientSet)

	return commands.String(), nil
}

type nftQuotaListDocument struct {
	Nftables []map[string]json.RawMessage `json:"nftables"`
}

type nftQuotaJSONRecord struct {
	Family string  `json:"family"`
	Table  string  `json:"table"`
	Name   string  `json:"name"`
	Bytes  *uint64 `json:"bytes"`
	Used   *uint64 `json:"used"`
	Inv    bool    `json:"inv"`
}

// parseNftQuotaListJSON parses named quota records from:
// nft -j list quotas table inet openlink_quota
func parseNftQuotaListJSON(data []byte) (map[string]nftQuotaSnapshot, error) {
	if len(data) == 0 || len(data) > 1024*1024 {
		return nil, errors.New("invalid nft quota JSON size")
	}

	var document nftQuotaListDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("decode nft quota JSON: %w", err)
	}
	if document.Nftables == nil {
		return nil, errors.New("nft quota JSON has no nftables array")
	}

	result := make(map[string]nftQuotaSnapshot)

	for _, item := range document.Nftables {
		raw, ok := item["quota"]
		if !ok {
			continue
		}

		var record nftQuotaJSONRecord
		if err := json.Unmarshal(raw, &record); err != nil {
			return nil, fmt.Errorf("decode nft quota record: %w", err)
		}

		if record.Family != "" && record.Family != openLinkQuotaFamily {
			continue
		}
		if record.Table != "" && record.Table != openLinkQuotaTable {
			continue
		}
		if !strings.HasPrefix(record.Name, "olq_") {
			continue
		}
		if _, err := strconv.Atoi(strings.TrimPrefix(record.Name, "olq_")); err != nil {
			return nil, fmt.Errorf("invalid OpenLink quota name %q", record.Name)
		}
		if record.Bytes == nil {
			return nil, fmt.Errorf("quota %s has no byte threshold", record.Name)
		}
		if _, exists := result[record.Name]; exists {
			return nil, fmt.Errorf("duplicate nft quota record %q", record.Name)
		}

		var used uint64
		if record.Used != nil {
			used = *record.Used
		}

		result[record.Name] = nftQuotaSnapshot{
			Name:       record.Name,
			LimitBytes: *record.Bytes,
			UsedBytes:  used,
			MatchOver:  record.Inv,
			Exceeded:   used >= *record.Bytes,
		}
	}

	return result, nil
}
