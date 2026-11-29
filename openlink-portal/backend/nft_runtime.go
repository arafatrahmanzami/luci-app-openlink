package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"strings"
	"time"
)

const (
	nftRuntimeTimeout   = 5 * time.Second
	nftRuntimeMaxOutput = 1024 * 1024
	nftRuntimeMaxStderr = 8192
)

var errNftOutputTooLarge = errors.New("nft command output exceeds size limit")

type nftCommandRunner interface {
	Run(ctx context.Context, args []string, input []byte) ([]byte, error)
}

type nftLimitedBuffer struct {
	bytes.Buffer
	limit    int
	overflow bool
}

func (b *nftLimitedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		b.overflow = true
		return 0, errNftOutputTooLarge
	}
	return b.Buffer.Write(p)
}

type nftExecRunner struct {
	path string
}

func (r nftExecRunner) Run(
	ctx context.Context,
	args []string,
	input []byte,
) ([]byte, error) {
	if r.path == "" || len(args) == 0 {
		return nil, errors.New("invalid nft command")
	}

	cmd := exec.CommandContext(ctx, r.path, args...)
	if len(input) != 0 {
		cmd.Stdin = bytes.NewReader(input)
	}

	var stdout, stderr nftLimitedBuffer
	stdout.limit = nftRuntimeMaxOutput
	stderr.limit = nftRuntimeMaxStderr
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if stdout.overflow || stderr.overflow {
			return nil, errNftOutputTooLarge
		}
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return nil, fmt.Errorf("nft %s: %w: %s",
				strings.Join(args, " "), err, detail)
		}
		return nil, fmt.Errorf("nft %s: %w",
			strings.Join(args, " "), err)
	}
	if stdout.overflow || stderr.overflow {
		return nil, errNftOutputTooLarge
	}

	return append([]byte(nil), stdout.Bytes()...), nil
}

type nftRuntime struct {
	runner  nftCommandRunner
	timeout time.Duration
}

type nftRuntimeSnapshot struct {
	TableExists bool
	Quotas      map[string]nftQuotaSnapshot
}

func newNftRuntime() *nftRuntime {
	return &nftRuntime{
		runner:  nftExecRunner{path: "/usr/sbin/nft"},
		timeout: nftRuntimeTimeout,
	}
}

func newNftRuntimeWithRunner(runner nftCommandRunner) *nftRuntime {
	return &nftRuntime{
		runner:  runner,
		timeout: nftRuntimeTimeout,
	}
}

func (r *nftRuntime) run(
	ctx context.Context,
	args []string,
	input []byte,
) ([]byte, error) {
	if r == nil || r.runner == nil {
		return nil, errors.New("nft runtime has no command runner")
	}

	timeout := r.timeout
	if timeout <= 0 {
		timeout = nftRuntimeTimeout
	}

	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	return r.runner.Run(commandCtx, args, input)
}

// inspect reads the dedicated table and its counters. It never changes
// tables, quota objects, rules, maps, sets, or counters.
func (r *nftRuntime) inspect(ctx context.Context) (nftRuntimeSnapshot, error) {
	result := nftRuntimeSnapshot{
		Quotas: make(map[string]nftQuotaSnapshot),
	}

	tableJSON, err := r.run(ctx, []string{"-j", "list", "tables"}, nil)
	if err != nil {
		return result, fmt.Errorf("list nft tables: %w", err)
	}

	exists, err := parseNftTableExistsJSON(
		tableJSON, openLinkQuotaFamily, openLinkQuotaTable,
	)
	if err != nil {
		return result, fmt.Errorf("inspect nft table list: %w", err)
	}
	result.TableExists = exists

	if !exists {
		return result, nil
	}

	quotaJSON, err := r.run(ctx, []string{
		"-j", "list", "quotas", "table",
		openLinkQuotaFamily, openLinkQuotaTable,
	}, nil)
	if err != nil {
		return result, fmt.Errorf("list OpenLink quota counters: %w", err)
	}

	quotas, err := parseNftQuotaListJSON(quotaJSON)
	if err != nil {
		return result, fmt.Errorf("parse OpenLink quota counters: %w", err)
	}
	result.Quotas = quotas

	return result, nil
}

func parseNftTableExistsJSON(
	data []byte,
	family string,
	table string,
) (bool, error) {
	if len(data) == 0 || len(data) > nftRuntimeMaxOutput {
		return false, errors.New("invalid nft table-list JSON size")
	}

	var document nftQuotaListDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return false, fmt.Errorf("decode nft table list: %w", err)
	}
	if document.Nftables == nil {
		return false, errors.New("nft table list has no nftables array")
	}

	for _, item := range document.Nftables {
		raw, ok := item["table"]
		if !ok {
			continue
		}

		var record struct {
			Family string `json:"family"`
			Name   string `json:"name"`
		}
		if err := json.Unmarshal(raw, &record); err != nil {
			return false, fmt.Errorf("decode nft table record: %w", err)
		}

		if record.Family == family && record.Name == table {
			return true, nil
		}
	}

	return false, nil
}

// parseNftClientQuotaMapJSON reads the IP-to-quota ownership map without
// modifying it. Refusing an unexpected or duplicate entry is safer than
// replacing a mapping that may belong to another active voucher/session.
func parseNftClientQuotaMapJSON(data []byte) (map[string]string, error) {
	if len(data) == 0 || len(data) > nftRuntimeMaxOutput {
		return nil, errors.New("invalid nft client-quota map JSON size")
	}
	var document nftQuotaListDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("decode nft client-quota map: %w", err)
	}
	if document.Nftables == nil {
		return nil, errors.New("nft client-quota map has no nftables array")
	}

	mappings := make(map[string]string)
	found := false
	for _, item := range document.Nftables {
		raw, ok := item["map"]
		if !ok {
			continue
		}
		var record struct {
			Family string            `json:"family"`
			Table  string            `json:"table"`
			Name   string            `json:"name"`
			Elem   []json.RawMessage `json:"elem"`
		}
		if err := json.Unmarshal(raw, &record); err != nil {
			return nil, fmt.Errorf("decode nft client-quota map record: %w", err)
		}
		if record.Family != openLinkQuotaFamily ||
			record.Table != openLinkQuotaTable ||
			record.Name != openLinkQuotaMap {
			continue
		}
		if found {
			return nil, errors.New("nft returned duplicate OpenLink client-quota maps")
		}
		found = true
		for _, rawElement := range record.Elem {
			var tuple []json.RawMessage
			if err := json.Unmarshal(rawElement, &tuple); err != nil || len(tuple) != 2 {
				return nil, errors.New("nft client-quota map contains an invalid key/value element")
			}
			var ip, quotaName string
			if err := json.Unmarshal(tuple[0], &ip); err != nil {
				return nil, errors.New("nft client-quota map contains a non-string IPv4 key")
			}
			if err := json.Unmarshal(tuple[1], &quotaName); err != nil {
				return nil, errors.New("nft client-quota map contains a non-string quota value")
			}
			normalizedIP, err := normalizeNftClientIPv4(ip)
			if err != nil || normalizedIP != ip {
				return nil, fmt.Errorf("nft client-quota map contains invalid IPv4 key %q", ip)
			}
			if err := validateOpenLinkQuotaName(quotaName); err != nil {
				return nil, fmt.Errorf("nft client-quota map contains invalid quota name: %w", err)
			}
			if _, exists := mappings[ip]; exists {
				return nil, fmt.Errorf("nft client-quota map contains duplicate IPv4 key %s", ip)
			}
			mappings[ip] = quotaName
		}
	}
	if !found {
		return nil, errors.New("OpenLink client-quota map was not returned by nft")
	}
	return mappings, nil
}

func (r *nftRuntime) clientQuotaMapping(
	ctx context.Context,
	ip string,
) (string, bool, error) {
	ip, err := normalizeNftClientIPv4(ip)
	if err != nil {
		return "", false, err
	}
	output, err := r.run(ctx, []string{
		"-j", "list", "map", openLinkQuotaFamily,
		openLinkQuotaTable, openLinkQuotaMap,
	}, nil)
	if err != nil {
		return "", false, fmt.Errorf("list OpenLink client-quota mappings: %w", err)
	}
	mappings, err := parseNftClientQuotaMapJSON(output)
	if err != nil {
		return "", false, err
	}
	name, exists := mappings[ip]
	return name, exists, nil
}

func normalizeNftClientIPv4(value string) (string, error) {
	addr, err := netip.ParseAddr(value)
	if err != nil || !addr.Is4() {
		return "", fmt.Errorf("invalid client IPv4 address %q", value)
	}
	return addr.String(), nil
}

func (r *nftRuntime) requireAvailableQuota(
	ctx context.Context,
	voucherID int,
) error {
	name, err := nftQuotaName(voucherID)
	if err != nil {
		return err
	}

	snapshot, err := r.inspect(ctx)
	if err != nil {
		return err
	}
	if !snapshot.TableExists {
		return errors.New("OpenLink nft quota table does not exist")
	}

	quota, ok := snapshot.Quotas[name]
	if !ok {
		return fmt.Errorf("OpenLink quota %s does not exist", name)
	}
	if quota.Exceeded {
		return fmt.Errorf("OpenLink quota %s is exhausted", name)
	}
	return nil
}

// requireQuotaObject permits mapping an exhausted quota during recovery.
// New voucher sessions separately require remaining quota.
func (r *nftRuntime) requireQuotaObject(
	ctx context.Context,
	voucherID int,
) error {
	name, err := nftQuotaName(voucherID)
	if err != nil {
		return err
	}
	snapshot, err := r.inspect(ctx)
	if err != nil {
		return err
	}
	if !snapshot.TableExists {
		return errors.New("OpenLink nft quota table does not exist")
	}
	if _, ok := snapshot.Quotas[name]; !ok {
		return fmt.Errorf("OpenLink quota %s does not exist", name)
	}
	return nil
}

// requireQuotaObjectByName verifies that a named quota exists in the
// dedicated OpenLink table. It is shared by voucher and access-method quotas.
func (r *nftRuntime) requireQuotaObjectByName(ctx context.Context, name string) error {
	if err := validateOpenLinkQuotaName(name); err != nil {
		return err
	}
	snapshot, err := r.inspect(ctx)
	if err != nil {
		return err
	}
	if !snapshot.TableExists {
		return errors.New("OpenLink nft quota table does not exist")
	}
	if _, ok := snapshot.Quotas[name]; !ok {
		return fmt.Errorf("OpenLink quota %s does not exist", name)
	}
	return nil
}

// ensureAccessQuota creates one named identity quota if it is missing, while
// preserving an existing kernel counter. It never resets an existing quota.
func (r *nftRuntime) ensureAccessQuota(
	ctx context.Context,
	bridge string,
	name string,
	limitBytes uint64,
	usedBytes uint64,
) error {
	if err := validateNftBridgeName(bridge); err != nil {
		return err
	}
	if err := validateOpenLinkQuotaName(name); err != nil {
		return err
	}
	if !strings.HasPrefix(name, "olt_") && !strings.HasPrefix(name, "olp_") {
		return errors.New("access quota name must use a trial or provider-pass prefix")
	}
	if limitBytes == 0 || usedBytes > limitBytes {
		return errors.New("invalid access quota byte limits")
	}

	snapshot, err := r.inspect(ctx)
	if err != nil {
		return fmt.Errorf("inspect OpenLink access quota: %w", err)
	}
	if !snapshot.TableExists {
		// Reconcile voucher quotas before bootstrapping the common table.
		// If the table disappeared, this marks active voucher sessions exhausted
		// before restoring their counters and mappings; a Trial/Pass quota must
		// never replace or reset an unrelated voucher quota.
		if err := initializeVoucherQuotaRuntime(); err != nil {
			return fmt.Errorf("recover existing voucher quotas before adding access quota: %w", err)
		}
		snapshot, err = r.inspect(ctx)
		if err != nil {
			return fmt.Errorf("reinspect OpenLink quota table after voucher recovery: %w", err)
		}
		if !snapshot.TableExists {
			vouchers, getErr := getVouchers()
			if getErr != nil {
				return fmt.Errorf("load vouchers for shared quota bootstrap: %w", getErr)
			}
			script, buildErr := buildNftQuotaBootstrapWithAccess(
				vouchers,
				[]nftAccessQuota{{Name: name, LimitBytes: limitBytes, UsedBytes: usedBytes}},
				bridge,
			)
			if buildErr != nil {
				return buildErr
			}
			if script == "" {
				return errors.New("access quota bootstrap is empty")
			}
			if _, err := r.run(ctx, []string{"-f", "-"}, []byte(script)); err != nil {
				return fmt.Errorf("create OpenLink access quota table: %w", err)
			}
			if err := r.requireQuotaObjectByName(ctx, name); err != nil {
				return fmt.Errorf("verify OpenLink access quota after bootstrap: %w", err)
			}
			return nil
		}
	}
	if existing, ok := snapshot.Quotas[name]; ok {
		if existing.LimitBytes != limitBytes {
			return fmt.Errorf("access quota %s limit mismatch; refusing to reset its counter", name)
		}
		return nil
	} else {
		script := fmt.Sprintf(
			"add quota %s %s %s { until %d bytes used %d bytes; }\n",
			openLinkQuotaFamily, openLinkQuotaTable, name, limitBytes, usedBytes,
		)
		if _, err := r.run(ctx, []string{"-f", "-"}, []byte(script)); err != nil {
			return fmt.Errorf("create OpenLink access quota %s: %w", name, err)
		}
	}

	if err := r.requireQuotaObjectByName(ctx, name); err != nil {
		return fmt.Errorf("verify OpenLink access quota %s: %w", name, err)
	}
	return nil
}

// addClientMappingForQuota atomically associates an active IPv4 client with
// any existing OpenLink quota. The same map/set/rules serve vouchers and
// browser-identity Trial/Provider Pass quotas.
func (r *nftRuntime) addClientMappingForQuota(
	ctx context.Context,
	ip string,
	name string,
) error {
	ip, err := normalizeNftClientIPv4(ip)
	if err != nil {
		return err
	}
	if err := r.requireQuotaObjectByName(ctx, name); err != nil {
		return err
	}

	script := fmt.Sprintf(
		"add element %s %s %s { %s : %q }\n"+
			"add element %s %s %s { %s }\n",
		openLinkQuotaFamily, openLinkQuotaTable, openLinkQuotaMap,
		ip, name,
		openLinkQuotaFamily, openLinkQuotaTable, openLinkClientSet,
		ip,
	)
	if _, err := r.run(ctx, []string{"-f", "-"}, []byte(script)); err != nil {
		return fmt.Errorf("add OpenLink client mapping: %w", err)
	}
	return nil
}

// ensureClientMappingForQuota reconciles an IP only when it is unmapped or
// already belongs to this quota. It never overwrites another active quota's
// mapping. The map/set update is issued as one nft transaction.
func (r *nftRuntime) ensureClientMappingForQuota(
	ctx context.Context,
	ip string,
	name string,
) error {
	ip, err := normalizeNftClientIPv4(ip)
	if err != nil {
		return err
	}
	if err := validateOpenLinkQuotaName(name); err != nil {
		return err
	}
	if err := r.requireQuotaObjectByName(ctx, name); err != nil {
		return err
	}

	currentName, exists, err := r.clientQuotaMapping(ctx, ip)
	if err != nil {
		return err
	}
	if exists && currentName != name {
		return fmt.Errorf(
			"client IPv4 address %s is already assigned to quota %s; refusing to replace it with %s",
			ip, currentName, name,
		)
	}

	var script strings.Builder
	if !exists {
		fmt.Fprintf(&script,
			"add element %s %s %s { %s : %q }\n",
			openLinkQuotaFamily, openLinkQuotaTable, openLinkQuotaMap, ip, name,
		)
	}
	// The clients set is deliberately reconciled even when the map entry is
	// already correct; destroy is idempotent for a missing set element.
	fmt.Fprintf(&script,
		"destroy element %s %s %s { %s }\n"+
			"add element %s %s %s { %s }\n",
		openLinkQuotaFamily, openLinkQuotaTable, openLinkClientSet, ip,
		openLinkQuotaFamily, openLinkQuotaTable, openLinkClientSet, ip,
	)
	if _, err := r.run(ctx, []string{"-f", "-"}, []byte(script.String())); err != nil {
		return fmt.Errorf("reconcile OpenLink client mapping: %w", err)
	}
	return nil
}

// removeClientMappingForQuota removes an IP only if the authoritative map
// still assigns it to the quota owned by the ending session. If the IP has
// already been reassigned to another quota, leave that client's map/set intact.
func (r *nftRuntime) removeClientMappingForQuota(
	ctx context.Context,
	ip string,
	name string,
) error {
	ip, err := normalizeNftClientIPv4(ip)
	if err != nil {
		return err
	}
	if err := validateOpenLinkQuotaName(name); err != nil {
		return err
	}
	currentName, exists, err := r.clientQuotaMapping(ctx, ip)
	if err != nil {
		return err
	}
	if exists && currentName != name {
		return fmt.Errorf(
			"client IPv4 address %s is now assigned to quota %s, not %s; refusing to remove another session's mapping",
			ip, currentName, name,
		)
	}
	return r.removeClientMapping(ctx, ip)
}

// addClientMapping is the voucher-ID compatibility wrapper.
func (r *nftRuntime) addClientMapping(
	ctx context.Context,
	ip string,
	voucherID int,
) error {
	name, err := nftQuotaName(voucherID)
	if err != nil {
		return err
	}
	return r.addClientMappingForQuota(ctx, ip, name)
}

// deleteAccessQuota deletes an identity quota only after the caller has
// removed its client mapping and durably saved the observed kernel usage.
func (r *nftRuntime) deleteAccessQuota(ctx context.Context, name string) error {
	if err := validateOpenLinkQuotaName(name); err != nil {
		return err
	}
	if !strings.HasPrefix(name, "olt_") && !strings.HasPrefix(name, "olp_") {
		return errors.New("refusing to delete a non-access OpenLink quota")
	}
	script := fmt.Sprintf("delete quota %s %s %s\n",
		openLinkQuotaFamily, openLinkQuotaTable, name)
	if _, err := r.run(ctx, []string{"-f", "-"}, []byte(script)); err != nil {
		return fmt.Errorf("delete OpenLink access quota %s: %w", name, err)
	}
	return nil
}

// moveClientMapping moves an existing IP binding to a new IP atomically.
// If the new IP is already assigned, nftables rejects the whole transaction.
func (r *nftRuntime) moveClientMapping(
	ctx context.Context,
	oldIP string,
	newIP string,
	voucherID int,
) error {
	oldIP, err := normalizeNftClientIPv4(oldIP)
	if err != nil {
		return fmt.Errorf("old client IP: %w", err)
	}
	newIP, err = normalizeNftClientIPv4(newIP)
	if err != nil {
		return fmt.Errorf("new client IP: %w", err)
	}
	name, err := nftQuotaName(voucherID)
	if err != nil {
		return err
	}
	if err := r.requireQuotaObject(ctx, voucherID); err != nil {
		return err
	}
	if oldIP == newIP {
		return nil
	}

	script := fmt.Sprintf(
		"delete element %s %s %s { %s }\n"+
			"delete element %s %s %s { %s }\n"+
			"add element %s %s %s { %s : %q }\n"+
			"add element %s %s %s { %s }\n",
		openLinkQuotaFamily, openLinkQuotaTable, openLinkQuotaMap, oldIP,
		openLinkQuotaFamily, openLinkQuotaTable, openLinkClientSet, oldIP,
		openLinkQuotaFamily, openLinkQuotaTable, openLinkQuotaMap, newIP, name,
		openLinkQuotaFamily, openLinkQuotaTable, openLinkClientSet, newIP,
	)

	if _, err := r.run(ctx, []string{"-f", "-"}, []byte(script)); err != nil {
		return fmt.Errorf("move OpenLink client mapping: %w", err)
	}
	return nil
}

// moveClientMappingForQuota moves a tracked mapping only when the old IP
// still belongs to this quota and the new IP is either unassigned or already
// assigned to the same quota. Ownership checks happen before one atomic batch;
// nft itself rejects races that occur between inspection and mutation.
func (r *nftRuntime) moveClientMappingForQuota(
	ctx context.Context,
	oldIP string,
	newIP string,
	name string,
) error {
	oldIP, err := normalizeNftClientIPv4(oldIP)
	if err != nil {
		return fmt.Errorf("old client IP: %w", err)
	}
	newIP, err = normalizeNftClientIPv4(newIP)
	if err != nil {
		return fmt.Errorf("new client IP: %w", err)
	}
	if err := validateOpenLinkQuotaName(name); err != nil {
		return err
	}
	if err := r.requireQuotaObjectByName(ctx, name); err != nil {
		return err
	}
	if oldIP == newIP {
		return r.ensureClientMappingForQuota(ctx, newIP, name)
	}

	oldName, oldExists, err := r.clientQuotaMapping(ctx, oldIP)
	if err != nil {
		return err
	}
	if oldExists && oldName != name {
		return fmt.Errorf(
			"old client IPv4 address %s belongs to quota %s, not %s; refusing to move it",
			oldIP, oldName, name,
		)
	}
	newName, newExists, err := r.clientQuotaMapping(ctx, newIP)
	if err != nil {
		return err
	}
	if newExists && newName != name {
		return fmt.Errorf(
			"new client IPv4 address %s already belongs to quota %s, not %s; refusing to replace it",
			newIP, newName, name,
		)
	}

	var script strings.Builder
	if oldExists {
		fmt.Fprintf(&script,
			"destroy element %s %s %s { %s }\n"+
				"destroy element %s %s %s { %s }\n",
			openLinkQuotaFamily, openLinkQuotaTable, openLinkQuotaMap, oldIP,
			openLinkQuotaFamily, openLinkQuotaTable, openLinkClientSet, oldIP,
		)
	}
	if !newExists {
		fmt.Fprintf(&script,
			"add element %s %s %s { %s : %q }\n",
			openLinkQuotaFamily, openLinkQuotaTable, openLinkQuotaMap, newIP, name,
		)
	}
	fmt.Fprintf(&script,
		"destroy element %s %s %s { %s }\n"+
			"add element %s %s %s { %s }\n",
		openLinkQuotaFamily, openLinkQuotaTable, openLinkClientSet, newIP,
		openLinkQuotaFamily, openLinkQuotaTable, openLinkClientSet, newIP,
	)
	if script.Len() == 0 {
		return nil
	}
	if _, err := r.run(ctx, []string{"-f", "-"}, []byte(script.String())); err != nil {
		return fmt.Errorf("move owned OpenLink client mapping: %w", err)
	}
	return nil
}

// removeClientMapping removes an IP from the map and set atomically.
// The caller should invoke this only for a binding it has already tracked.
func (r *nftRuntime) removeClientMapping(
	ctx context.Context,
	ip string,
) error {
	ip, err := normalizeNftClientIPv4(ip)
	if err != nil {
		return err
	}

	// destroy element is intentionally idempotent: the OpenNDS BinAuth
	// deauthentication callback runs asynchronously, so a direct admin
	// cleanup can race that callback. A repeated cleanup must be harmless.
	script := fmt.Sprintf(
		"destroy element %s %s %s { %s }\n"+
			"destroy element %s %s %s { %s }\n",
		openLinkQuotaFamily, openLinkQuotaTable, openLinkQuotaMap, ip,
		openLinkQuotaFamily, openLinkQuotaTable, openLinkClientSet, ip,
	)

	if _, err := r.run(ctx, []string{"-f", "-"}, []byte(script)); err != nil {
		return fmt.Errorf("remove OpenLink client mapping: %w", err)
	}
	return nil
}

// reconcileVoucherQuotas creates the dedicated table if absent and ensures
// every limited voucher has a named quota. Existing quota counters are never
// reset. Active client mappings are deliberately not restored here.
func (r *nftRuntime) reconcileVoucherQuotas(
	ctx context.Context,
	vouchers []Voucher,
	bridge string,
) error {
	if err := validateNftBridgeName(bridge); err != nil {
		return err
	}

	expected := make(map[string]uint64)
	seenIDs := make(map[int]bool)

	for _, voucher := range vouchers {
		if voucher.ID <= 0 {
			return errors.New("voucher ID must be positive")
		}
		if seenIDs[voucher.ID] {
			return fmt.Errorf("duplicate voucher ID %d", voucher.ID)
		}
		seenIDs[voucher.ID] = true

		limit, err := voucherQuotaLimitBytes(voucher)
		if err != nil {
			return fmt.Errorf("voucher %d: %w", voucher.ID, err)
		}
		if limit == 0 {
			continue
		}

		name, err := nftQuotaName(voucher.ID)
		if err != nil {
			return err
		}
		expected[name] = limit
	}

	if len(expected) == 0 {
		return nil
	}

	snapshot, err := r.inspect(ctx)
	if err != nil {
		return err
	}

	if !snapshot.TableExists {
		// A missing table has no live kernel counters to preserve. Restore
		// each voucher's persisted high-water mark, but not stale IP bindings.
		bootstrapVouchers := make([]Voucher, len(vouchers))
		copy(bootstrapVouchers, vouchers)
		for i := range bootstrapVouchers {
			bootstrapVouchers[i].DeviceBindings = nil
		}

		script, err := buildNftQuotaBootstrap(bootstrapVouchers, bridge)
		if err != nil {
			return err
		}
		if script == "" {
			return errors.New("limited vouchers produced an empty nft bootstrap")
		}
		if _, err := r.run(ctx, []string{"-f", "-"}, []byte(script)); err != nil {
			return fmt.Errorf("create OpenLink nft quota table: %w", err)
		}

		snapshot, err = r.inspect(ctx)
		if err != nil {
			return fmt.Errorf("verify new OpenLink nft quota table: %w", err)
		}
		if !snapshot.TableExists {
			return errors.New("OpenLink nft quota table was not created")
		}
	}

	var additions strings.Builder

	for name, limit := range expected {
		current, exists := snapshot.Quotas[name]
		if exists {
			if current.LimitBytes != limit {
				return fmt.Errorf(
					"quota %s limit mismatch: kernel=%d bytes, database=%d bytes; refusing to reset it",
					name, current.LimitBytes, limit,
				)
			}
			continue
		}

		var used uint64
		for _, voucher := range vouchers {
			voucherName, nameErr := nftQuotaName(voucher.ID)
			if nameErr != nil {
				return nameErr
			}
			if voucherName == name {
				used = voucher.DataUsedBytes
				break
			}
		}

		fmt.Fprintf(&additions,
			"add quota %s %s %s { until %d bytes used %d bytes; }\n",
			openLinkQuotaFamily, openLinkQuotaTable, name, limit, used,
		)
	}

	if additions.Len() != 0 {
		if _, err := r.run(
			ctx, []string{"-f", "-"}, []byte(additions.String()),
		); err != nil {
			return fmt.Errorf("add missing OpenLink voucher quotas: %w", err)
		}
	}

	verified, err := r.inspect(ctx)
	if err != nil {
		return fmt.Errorf("verify reconciled OpenLink quotas: %w", err)
	}
	if !verified.TableExists {
		return errors.New("OpenLink nft quota table disappeared during reconciliation")
	}

	for name, limit := range expected {
		current, exists := verified.Quotas[name]
		if !exists {
			return fmt.Errorf("quota %s is still missing after reconciliation", name)
		}
		if current.LimitBytes != limit {
			return fmt.Errorf(
				"quota %s verification mismatch: got %d bytes, want %d bytes",
				name, current.LimitBytes, limit,
			)
		}
	}

	return nil
}
