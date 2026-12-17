package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	manualPaymentStoreVersion = 1
	maxManualPaymentRequests  = 2000
	maxManualPaymentStoreSize = 4 * 1024 * 1024
	manualPaymentRequestTTL   = 24 * time.Hour
	manualPaymentRateWindowDuration = 10 * time.Minute
	manualPaymentRateLimit    = 3

	manualPaymentArchiveVersion = 1
	maxManualPaymentArchiveRecords = 10000
	maxManualPaymentArchiveSize = 16 * 1024 * 1024
	maxManualPaymentArchivePage = 100
	manualPaymentArchivePIIRetention = 90 * 24 * time.Hour
)

var (
	manualPaymentRequestsMu sync.Mutex
	manualPaymentFulfillmentMu sync.Mutex
	manualPaymentRateMu sync.Mutex
	manualPaymentRate = make(map[string]manualPaymentRateWindow)
)

type manualPaymentRateWindow struct {
	StartedAt time.Time
	Count int
}

type manualPaymentRequest struct {
	ID string "json:\"id\""
	PlanID string "json:\"plan_id\""
	PlanName string "json:\"plan_name\""
	AmountMinor int64 "json:\"amount_minor\""
	Currency string "json:\"currency\""
	Channel string "json:\"channel\""
	TransactionReference string "json:\"transaction_reference\""
	PayerPhone string "json:\"payer_phone\""
	ClientIP string "json:\"client_ip\""
	ClientMAC string "json:\"client_mac\""
	Status string "json:\"status\""
	ReviewNote string "json:\"review_note,omitempty\""
	ReviewedAt time.Time "json:\"reviewed_at,omitempty\""
	VoucherID int "json:\"voucher_id,omitempty\""
	VoucherSpec PaymentVoucherSpec "json:\"voucher_spec\""
	CancelTokenHash string "json:\"cancel_token_hash\""
	CreatedAt time.Time "json:\"created_at\""
	UpdatedAt time.Time "json:\"updated_at\""
}

type manualPaymentRequestStore struct {
	Version int "json:\"version\""
	Requests []manualPaymentRequest "json:\"requests\""
}

type manualPaymentRequestView struct {
	ID string "json:\"id\""
	PlanID string "json:\"plan_id\""
	PlanName string "json:\"plan_name\""
	AmountMinor int64 "json:\"amount_minor\""
	Currency string "json:\"currency\""
	Channel string "json:\"channel\""
	TransactionReference string "json:\"transaction_reference\""
	PayerPhone string "json:\"payer_phone\""
	ClientIP string "json:\"client_ip,omitempty\""
	ClientMAC string "json:\"client_mac,omitempty\""
	Status string "json:\"status\""
	ReviewNote string "json:\"review_note,omitempty\""
	ReviewedAt time.Time "json:\"reviewed_at,omitempty\""
	VoucherID int "json:\"voucher_id,omitempty\""
	VoucherSpec PaymentVoucherSpec "json:\"voucher_spec\""
	CreatedAt time.Time "json:\"created_at\""
	UpdatedAt time.Time "json:\"updated_at\""
	ArchivedAt time.Time "json:\"archived_at,omitempty\""
	PIIRedactedAt time.Time "json:\"pii_redacted_at,omitempty\""
}
type manualPaymentArchiveEntry struct {
	Request manualPaymentRequest `json:"request"`
	ArchivedAt time.Time `json:"archived_at"`
	PIIRedactedAt time.Time `json:"pii_redacted_at,omitempty"`
	TransactionReferenceHash string `json:"transaction_reference_sha256"`
}

type manualPaymentArchiveStore struct {
	Version int `json:"version"`
	Requests []manualPaymentArchiveEntry `json:"requests"`
}

type manualPaymentArchiveResponse struct {
	Requests []manualPaymentRequestView `json:"requests"`
	Total int `json:"total"`
	Redacted int `json:"redacted"`
}

type manualPaymentArchiveExportEntry struct {
	Request manualPaymentRequestView `json:"request"`
	ArchivedAt time.Time `json:"archived_at"`
	PIIRedactedAt time.Time `json:"pii_redacted_at,omitempty"`
	TransactionReferenceHash string `json:"transaction_reference_sha256"`
}

type manualPaymentArchiveExport struct {
	Version int `json:"version"`
	ExportedAt time.Time `json:"exported_at"`
	Total int `json:"total"`
	Redacted int `json:"redacted"`
	Requests []manualPaymentArchiveExportEntry `json:"requests"`
}

type manualPaymentArchiveResult struct {
	Archived int `json:"archived"`
	Moved int `json:"moved"`
	Remaining int `json:"remaining"`
	Total int `json:"total"`
	Redacted int `json:"redacted"`
}

type manualPaymentCustomerView struct {
	ID string "json:\"id\""
	PlanName string "json:\"plan_name\""
	AmountMinor int64 "json:\"amount_minor\""
	Currency string "json:\"currency\""
	Channel string "json:\"channel\""
	TransactionReference string "json:\"transaction_reference\""
	Status string "json:\"status\""
	ReviewNote string "json:\"review_note,omitempty\""
	CreatedAt time.Time "json:\"created_at\""
	UpdatedAt time.Time "json:\"updated_at\""
	CanCancel bool "json:\"can_cancel\""
	VoucherCode string "json:\"voucher_code,omitempty\""
}

type manualPaymentPortalPlan struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Price    string   `json:"price"`
	Channels []string `json:"channels"`
}

type manualPaymentPortalChannel struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Account string `json:"account"`
}

func manualPaymentRequestsPath() string {
	dir := strings.TrimSpace(dataDir)
	if dir == "" { dir = "/data" }
	return filepath.Join(dir, "manual_payment_requests.json")
}

func manualPaymentHistoryPath() string {
	dir := strings.TrimSpace(dataDir)
	if dir == "" { dir = "/data" }
	return filepath.Join(dir, "manual_payment_history.jsonl")
}

func manualPaymentArchivePath() string {
	dir := strings.TrimSpace(dataDir)
	if dir == "" { dir = "/data" }
	return filepath.Join(dir, "manual_payment_archive.json")
}

func validManualPaymentChannel(channel string) bool {
	switch channel {
	case "bkash", "nagad", "rocket":
		return true
	default:
		return false
	}
}

func validManualPaymentRequestStatus(status string) bool {
	switch status {
	case "pending", "under_review", "approving", "approved", "rejected", "cancelled", "expired":
		return true
	default:
		return false
	}
}

func validateManualPaymentReference(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) < 3 || len(value) > 64 {
		return "", errors.New("transaction reference must be between 3 and 64 characters")
	}
	for _, c := range value {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.') {
			return "", errors.New("transaction reference contains unsupported characters")
		}
	}
	return value, nil
}

func validateManualPaymentPhone(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) < 8 || len(value) > 24 {
		return "", errors.New("payer phone number must contain 8 to 24 characters")
	}
	var normalized strings.Builder
	digitCount := 0
	for i, c := range value {
		switch {
		case c >= '0' && c <= '9':
			normalized.WriteRune(c)
			digitCount++
		case c == '+' && i == 0:
			normalized.WriteRune(c)
		case c == ' ' || c == '-' || c == '(' || c == ')':
		default:
			return "", errors.New("payer phone number contains unsupported characters")
		}
	}
	if digitCount < 8 || digitCount > 15 {
		return "", errors.New("payer phone number must contain between 8 and 15 digits")
	}
	return normalized.String(), nil
}

var manualPaymentSettingsReader = func() (map[string]string, error) {
	output, err := exec.Command("uci", "-q", "show", "openlink").Output()
	if err != nil {
		return nil, fmt.Errorf("read OpenLink manual payment settings: %w", err)
	}
	return parseOpenLinkUCIShow(output)
}

func manualPaymentAccountFromSettings(channel string, values map[string]string) (string, error) {
	if !validManualPaymentChannel(channel) {
		return "", errors.New("unsupported manual payment channel")
	}
	if values["provider_payment_enabled"] != "1" {
		return "", errors.New("manual payment details are disabled by the administrator")
	}
	option := map[string]string{"bkash": "provider_bkash", "nagad": "provider_nagad", "rocket": "provider_rocket"}[channel]
	account := strings.TrimSpace(values[option])
	if len(account) < 5 || len(account) > 64 {
		return "", errors.New("this manual payment channel is not configured")
	}
	for _, r := range account {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("configured manual payment account contains invalid characters")
		}
	}
	return account, nil
}

func manualPaymentInstructionsFromSettings(values map[string]string) string {
	value := strings.TrimSpace(values["provider_payment_instructions"])
	if len(value) > 1024 {
		value = value[:1024]
	}
	return value
}

func manualPaymentPlanChannelsFromSettings(plan paymentPlan, values map[string]string) []string {
	if !plan.ManualEnabled || values["provider_payment_enabled"] != "1" {
		return nil
	}
	channels := make([]string, 0, len(plan.ManualChannels))
	for _, channel := range plan.ManualChannels {
		channel = strings.ToLower(strings.TrimSpace(channel))
		if account, err := manualPaymentAccountFromSettings(channel, values); err == nil && account != "" {
			channels = append(channels, channel)
		}
	}
	sort.Strings(channels)
	return channels
}

func manualPaymentPortalEnabledFromSettings(values map[string]string) bool {
	plans, err := loadPaymentPlans()
	if err != nil {
		return false
	}
	for _, plan := range plans {
		if len(manualPaymentPlanChannelsFromSettings(plan, values)) > 0 {
			return true
		}
	}
	return false
}

func manualPaymentPortalEnabled() bool {
	values, err := manualPaymentSettingsReader()
	return err == nil && manualPaymentPortalEnabledFromSettings(values)
}

func manualPaymentChannelLabel(channel string) string {
	switch channel {
	case "bkash": return "bKash"
	case "nagad": return "Nagad"
	case "rocket": return "Rocket"
	default: return channel
	}
}

func manualPaymentInstructions() string {
	values, err := manualPaymentSettingsReader()
	if err != nil {
		return ""
	}
	return manualPaymentInstructionsFromSettings(values)
}

func manualPaymentPlanChannels(plan paymentPlan) []string {
	values, err := manualPaymentSettingsReader()
	if err != nil {
		return nil
	}
	return manualPaymentPlanChannelsFromSettings(plan, values)
}

func validManualPaymentToken(value string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil && len(raw) == 32
}

func newManualPaymentSecret() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil { return "", fmt.Errorf("generate cancellation code: %w", err) }
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func manualPaymentSecretHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func validateManualPaymentRequest(request manualPaymentRequest) error {
	if !validPaymentOrderID(request.ID) || !validPaymentToken(request.PlanID, 1, 64) ||
		strings.TrimSpace(request.PlanName) == "" || len([]rune(request.PlanName)) > 128 ||
		request.AmountMinor < 1000 || request.AmountMinor > maxPaymentAmountMinor ||
		request.Currency != "BDT" || !validManualPaymentChannel(request.Channel) ||
		!validManualPaymentRequestStatus(request.Status) ||
		len(request.TransactionReference) < 3 || len(request.TransactionReference) > 64 ||
		len(request.PayerPhone) < 8 || len(request.PayerPhone) > 24 ||
		net.ParseIP(request.ClientIP) == nil || request.ClientMAC == "" ||
		!validStoredDeviceHash(request.CancelTokenHash) ||
		request.CreatedAt.IsZero() || request.UpdatedAt.IsZero() ||
		len(request.ReviewNote) > 512 || request.VoucherID < 0 {
		return errors.New("invalid manual payment request record")
	}
	if normalized, err := normalizePaymentVoucherSpec(request.VoucherSpec); err != nil || normalized != request.VoucherSpec {
		return errors.New("invalid manual payment voucher specification")
	}
	if request.Status == "approved" && request.VoucherID <= 0 {
		return errors.New("approved manual payment request has no voucher")
	}
	return nil
}

func manualPaymentArchiveEligible(status string) bool {
	switch status {
	case "approved", "rejected", "cancelled", "expired":
		return true
	default:
		return false
	}
}

func manualPaymentArchiveReferenceHash(channel, reference string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(channel)) + "\x00" + strings.ToLower(strings.TrimSpace(reference))))
	return hex.EncodeToString(sum[:])
}

func emptyManualPaymentArchiveStore() manualPaymentArchiveStore {
	return manualPaymentArchiveStore{Version: manualPaymentArchiveVersion, Requests: []manualPaymentArchiveEntry{}}
}

func validateManualPaymentArchiveEntry(entry manualPaymentArchiveEntry) error {
	request := entry.Request
	if !validPaymentOrderID(request.ID) || !validPaymentToken(request.PlanID, 1, 64) ||
		strings.TrimSpace(request.PlanName) == "" || len([]rune(request.PlanName)) > 128 ||
		request.AmountMinor < 1000 || request.AmountMinor > maxPaymentAmountMinor ||
		request.Currency != "BDT" || !validManualPaymentChannel(request.Channel) ||
		!manualPaymentArchiveEligible(request.Status) || request.CreatedAt.IsZero() ||
		request.UpdatedAt.IsZero() || request.VoucherID < 0 ||
		entry.ArchivedAt.IsZero() || entry.ArchivedAt.Before(request.CreatedAt) ||
		entry.ArchivedAt.Before(request.UpdatedAt) {
		return errors.New("invalid manual payment archive record")
	}
	if request.Status == "approved" && request.VoucherID <= 0 {
		return errors.New("archived approved request has no voucher")
	}
	if normalized, err := normalizePaymentVoucherSpec(request.VoucherSpec); err != nil || normalized != request.VoucherSpec {
		return errors.New("archived manual payment voucher specification is invalid")
	}
	decodedHash, err := hex.DecodeString(entry.TransactionReferenceHash)
	if err != nil || len(decodedHash) != sha256.Size || entry.TransactionReferenceHash != strings.ToLower(entry.TransactionReferenceHash) {
		return errors.New("archived transaction-reference digest is invalid")
	}
	if entry.PIIRedactedAt.IsZero() {
		// Archive imports intentionally do not restore customer cancellation
		// hashes. Validate the persisted request fields while permitting that
		// one active-only credential to be absent.
		validationCopy := request
		if validationCopy.CancelTokenHash == "" {
			validationCopy.CancelTokenHash = strings.Repeat("0", 64)
		}
		if err := validateManualPaymentRequest(validationCopy); err != nil {
			return fmt.Errorf("validate archived request: %w", err)
		}
		if entry.TransactionReferenceHash != manualPaymentArchiveReferenceHash(request.Channel, request.TransactionReference) {
			return errors.New("archived transaction-reference digest does not match its request")
		}
		return nil
	}
	if entry.PIIRedactedAt.Before(entry.ArchivedAt) ||
		request.TransactionReference != "" || request.PayerPhone != "" ||
		request.ClientIP != "" || request.ClientMAC != "" ||
		request.CancelTokenHash != "" || request.ReviewNote != "" {
		return errors.New("redacted archive record still contains retained personal data")
	}
	return nil
}

func loadManualPaymentArchiveLocked() (manualPaymentArchiveStore, error) {
	store := emptyManualPaymentArchiveStore()
	info, err := os.Lstat(manualPaymentArchivePath())
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return manualPaymentArchiveStore{}, fmt.Errorf("inspect manual payment archive: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		return manualPaymentArchiveStore{}, errors.New("manual payment archive must be a regular mode-0600 file")
	}
	data, err := os.ReadFile(manualPaymentArchivePath())
	if err != nil {
		return manualPaymentArchiveStore{}, fmt.Errorf("read manual payment archive: %w", err)
	}
	if len(data) > maxManualPaymentArchiveSize {
		return manualPaymentArchiveStore{}, errors.New("manual payment archive exceeds its size limit")
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&store); err != nil {
		return manualPaymentArchiveStore{}, fmt.Errorf("decode manual payment archive: %w", err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return manualPaymentArchiveStore{}, errors.New("manual payment archive contains trailing data")
	}
	if store.Version != manualPaymentArchiveVersion || store.Requests == nil ||
		len(store.Requests) > maxManualPaymentArchiveRecords {
		return manualPaymentArchiveStore{}, errors.New("manual payment archive has an unsupported schema or exceeds its record limit")
	}
	seenIDs := make(map[string]struct{}, len(store.Requests))
	seenReferences := make(map[string]struct{}, len(store.Requests))
	for i, entry := range store.Requests {
		if err := validateManualPaymentArchiveEntry(entry); err != nil {
			return manualPaymentArchiveStore{}, fmt.Errorf("manual payment archive record %d: %w", i, err)
		}
		if _, exists := seenIDs[entry.Request.ID]; exists {
			return manualPaymentArchiveStore{}, errors.New("manual payment archive contains a duplicate request ID")
		}
		seenIDs[entry.Request.ID] = struct{}{}
		referenceKey := entry.Request.Channel + ":" + entry.TransactionReferenceHash
		if _, exists := seenReferences[referenceKey]; exists {
			return manualPaymentArchiveStore{}, errors.New("manual payment archive contains a duplicate transaction-reference digest")
		}
		seenReferences[referenceKey] = struct{}{}
	}
	return store, nil
}

func saveManualPaymentArchiveLocked(store manualPaymentArchiveStore) error {
	if store.Version != manualPaymentArchiveVersion || len(store.Requests) > maxManualPaymentArchiveRecords {
		return errors.New("invalid manual payment archive")
	}
	for _, entry := range store.Requests {
		if err := validateManualPaymentArchiveEntry(entry); err != nil {
			return err
		}
	}
	data, err := json.Marshal(store)
	if err != nil {
		return fmt.Errorf("encode manual payment archive: %w", err)
	}
	if len(data) > maxManualPaymentArchiveSize {
		return errors.New("manual payment archive reached its 16 MiB safety limit; export and back up the archive before archiving more requests")
	}
	if err := os.MkdirAll(filepath.Dir(manualPaymentArchivePath()), 0755); err != nil {
		return fmt.Errorf("create manual payment archive directory: %w", err)
	}
	if err := writeJSONAtomic(manualPaymentArchivePath(), store, 0600); err != nil {
		return fmt.Errorf("persist manual payment archive: %w", err)
	}
	return nil
}

// archiveManualPaymentRequests moves terminal requests only. The archive is
// written before the active queue is reduced; retries reconcile by request ID,
// so a failed active-store write cannot create duplicate archive entries.
func archiveManualPaymentRequests(now time.Time, confirmed bool) (manualPaymentArchiveResult, error) {
	if !confirmed {
		return manualPaymentArchiveResult{}, errors.New("archiving requires explicit operator confirmation")
	}
	if now.IsZero() {
		return manualPaymentArchiveResult{}, errors.New("archive timestamp is required")
	}
	manualPaymentRequestsMu.Lock()
	active, err := loadManualPaymentRequestsLocked()
	if err != nil {
		manualPaymentRequestsMu.Unlock()
		return manualPaymentArchiveResult{}, err
	}
	archive, err := loadManualPaymentArchiveLocked()
	if err != nil {
		manualPaymentRequestsMu.Unlock()
		return manualPaymentArchiveResult{}, err
	}
	expiredChanged := expireManualPaymentRequestsLocked(&active, now)
	archivedByID := make(map[string]manualPaymentArchiveEntry, len(archive.Requests))
	archivedReferences := make(map[string]string, len(archive.Requests))
	for _, entry := range archive.Requests {
		archivedByID[entry.Request.ID] = entry
		archivedReferences[entry.Request.Channel+":"+entry.TransactionReferenceHash] = entry.Request.ID
	}
	moveIDs := make(map[string]struct{})
	additions := make([]manualPaymentArchiveEntry, 0)
	movedRequests := make([]manualPaymentRequest, 0)
	for _, request := range active.Requests {
		if !manualPaymentArchiveEligible(request.Status) {
			continue
		}
		referenceHash := manualPaymentArchiveReferenceHash(request.Channel, request.TransactionReference)
		if existing, ok := archivedByID[request.ID]; ok {
			if existing.TransactionReferenceHash != referenceHash ||
				existing.Request.AmountMinor != request.AmountMinor ||
				existing.Request.Currency != request.Currency ||
				existing.Request.Status != request.Status ||
				existing.Request.VoucherID != request.VoucherID {
				manualPaymentRequestsMu.Unlock()
				return manualPaymentArchiveResult{}, errors.New("active request conflicts with its existing archived snapshot")
			}
			moveIDs[request.ID] = struct{}{}
			movedRequests = append(movedRequests, request)
			continue
		}
		referenceKey := request.Channel + ":" + referenceHash
		if existingID, ok := archivedReferences[referenceKey]; ok && existingID != request.ID {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentArchiveResult{}, errors.New("transaction reference already exists in the archive")
		}
		entry := manualPaymentArchiveEntry{
			Request: request,
			ArchivedAt: now.UTC(),
			TransactionReferenceHash: referenceHash,
		}
		if err := validateManualPaymentArchiveEntry(entry); err != nil {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentArchiveResult{}, err
		}
		additions = append(additions, entry)
		movedRequests = append(movedRequests, request)
		moveIDs[request.ID] = struct{}{}
		archivedByID[request.ID] = entry
		archivedReferences[referenceKey] = request.ID
	}
	if len(archive.Requests)+len(additions) > maxManualPaymentArchiveRecords {
		manualPaymentRequestsMu.Unlock()
		return manualPaymentArchiveResult{}, errors.New("manual payment archive reached its record limit; export and back up the archive before archiving more requests")
	}
	if len(additions) > 0 {
		archive.Requests = append(archive.Requests, additions...)
		if err := saveManualPaymentArchiveLocked(archive); err != nil {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentArchiveResult{}, err
		}
	}
	if len(moveIDs) > 0 {
		remaining := make([]manualPaymentRequest, 0, len(active.Requests)-len(moveIDs))
		for _, request := range active.Requests {
			if _, moved := moveIDs[request.ID]; !moved {
				remaining = append(remaining, request)
			}
		}
		activeCountBeforeCompact := len(active.Requests)
		active.Requests = remaining
		if err := saveManualPaymentRequestsLocked(active); err != nil {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentArchiveResult{
				Archived: len(additions), Moved: len(moveIDs),
				Remaining: activeCountBeforeCompact, Total: len(archive.Requests),
			}, fmt.Errorf("archive was saved but the active queue could not be compacted; retry archive to reconcile safely: %w", err)
		}
	} else if expiredChanged {
		if err := saveManualPaymentRequestsLocked(active); err != nil {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentArchiveResult{}, err
		}
	}
	result := manualPaymentArchiveResult{
		Archived: len(additions),
		Moved: len(moveIDs),
		Remaining: len(active.Requests),
		Total: len(archive.Requests),
	}
	for _, entry := range archive.Requests {
		if !entry.PIIRedactedAt.IsZero() {
			result.Redacted++
		}
	}
	manualPaymentRequestsMu.Unlock()

	for _, request := range movedRequests {
		recordManualPaymentHistory("archived", request, "admin")
	}
	if len(movedRequests) > 0 {
		_ = recordAdminNotification(adminNotification{
			Type: "manual_payment_archived", Severity: "info",
			Message: "Completed manual payment requests were moved to the protected archive.",
			Source: "manual_payment",
		})
	}
	return result, nil
}

func manualPaymentArchiveBackupKey(client *paymentBrokerClient) ([]byte, error) {
	if client == nil || len(client.key) < 32 || !validPaymentToken(client.siteID, 2, 64) {
		return nil, errors.New("payment broker key is unavailable for archive encryption")
	}
	mac := hmac.New(sha256.New, client.key)
	_, _ = mac.Write([]byte("OpenLink manual-payment archive encryption key v1\x00" + client.siteID))
	return mac.Sum(nil), nil
}

func sealManualPaymentArchiveBackup(client *paymentBrokerClient, archive manualPaymentArchiveExport) (manualPaymentArchiveBackupEnvelope, error) {
	plain, err := json.Marshal(archive)
	if err != nil {
		return manualPaymentArchiveBackupEnvelope{}, errors.New("could not encode manual payment archive for backup")
	}
	defer zeroPaymentBrokerBytes(plain)
	if len(plain) == 0 || len(plain) > maxManualPaymentArchiveSize {
		return manualPaymentArchiveBackupEnvelope{}, errors.New("manual payment archive exceeds the encrypted backup size limit")
	}
	key, err := manualPaymentArchiveBackupKey(client)
	if err != nil { return manualPaymentArchiveBackupEnvelope{}, err }
	defer zeroPaymentBrokerBytes(key)
	block, err := aes.NewCipher(key)
	if err != nil { return manualPaymentArchiveBackupEnvelope{}, errors.New("could not initialize archive encryption") }
	aead, err := cipher.NewGCM(block)
	if err != nil { return manualPaymentArchiveBackupEnvelope{}, errors.New("could not initialize authenticated archive encryption") }
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil { return manualPaymentArchiveBackupEnvelope{}, errors.New("could not generate an archive encryption nonce") }
	ciphertext := aead.Seal(nil, nonce, plain, []byte("OpenLink manual payment archive v1:"+client.siteID))
	hash := sha256.Sum256(ciphertext)
	return manualPaymentArchiveBackupEnvelope{
		Version: 1, Algorithm: "AES-256-GCM", SiteID: client.siteID,
		SnapshotID: hex.EncodeToString(hash[:]), CreatedAt: archive.ExportedAt.UTC(),
		Nonce: base64.RawStdEncoding.EncodeToString(nonce),
		Ciphertext: base64.RawStdEncoding.EncodeToString(ciphertext),
		CiphertextSHA256: hex.EncodeToString(hash[:]),
	}, nil
}

func openManualPaymentArchiveBackup(client *paymentBrokerClient, envelope manualPaymentArchiveBackupEnvelope) (manualPaymentArchiveExport, error) {
	if client == nil || envelope.Version != 1 || envelope.Algorithm != "AES-256-GCM" ||
		envelope.SiteID != client.siteID || envelope.CreatedAt.IsZero() ||
		len(envelope.SnapshotID) != 64 || len(envelope.CiphertextSHA256) != 64 {
		return manualPaymentArchiveExport{}, errors.New("remote archive backup metadata is invalid")
	}
	nonce, err := base64.RawStdEncoding.DecodeString(envelope.Nonce)
	if err != nil || len(nonce) != 12 { return manualPaymentArchiveExport{}, errors.New("remote archive backup nonce is invalid") }
	ciphertext, err := base64.RawStdEncoding.DecodeString(envelope.Ciphertext)
	if err != nil || len(ciphertext) < 16 || len(ciphertext) > maxManualPaymentArchiveSize+64 {
		return manualPaymentArchiveExport{}, errors.New("remote archive backup ciphertext is invalid or too large")
	}
	hash := sha256.Sum256(ciphertext)
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(envelope.SnapshotID)), []byte(hex.EncodeToString(hash[:]))) != 1 {
		return manualPaymentArchiveExport{}, errors.New("remote archive backup snapshot digest is invalid")
	}
	providedHash, err := hex.DecodeString(envelope.CiphertextSHA256)
	if err != nil || len(providedHash) != sha256.Size || subtle.ConstantTimeCompare(providedHash, hash[:]) != 1 {
		return manualPaymentArchiveExport{}, errors.New("remote archive backup ciphertext digest does not match")
	}
	key, err := manualPaymentArchiveBackupKey(client)
	if err != nil { return manualPaymentArchiveExport{}, err }
	defer zeroPaymentBrokerBytes(key)
	block, err := aes.NewCipher(key)
	if err != nil { return manualPaymentArchiveExport{}, errors.New("could not initialize archive decryption") }
	aead, err := cipher.NewGCM(block)
	if err != nil || len(nonce) != aead.NonceSize() { return manualPaymentArchiveExport{}, errors.New("remote archive backup nonce size is invalid") }
	plain, err := aead.Open(nil, nonce, ciphertext, []byte("OpenLink manual payment archive v1:"+client.siteID))
	if err != nil { return manualPaymentArchiveExport{}, errors.New("remote archive backup authentication failed") }
	defer zeroPaymentBrokerBytes(plain)
	if len(plain) == 0 || len(plain) > maxManualPaymentArchiveSize { return manualPaymentArchiveExport{}, errors.New("decrypted archive backup exceeds the size limit") }
	var result manualPaymentArchiveExport
	decoder := json.NewDecoder(strings.NewReader(string(plain)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&result) != nil || decoder.Decode(&struct{}{}) != io.EOF ||
		!result.ExportedAt.Equal(envelope.CreatedAt) || result.Version != manualPaymentArchiveVersion ||
		result.Total != len(result.Requests) {
		return manualPaymentArchiveExport{}, errors.New("decrypted archive backup is malformed")
	}
	return result, nil
}

func replicateManualPaymentArchiveBackup(now time.Time) (manualPaymentArchiveBackupReceipt, error) {
	if _, err := os.Lstat(manualPaymentArchivePath()); err != nil {
		return manualPaymentArchiveBackupReceipt{}, fmt.Errorf("local manual payment archive is unavailable: %w", err)
	}
	client, err := loadPaymentBrokerClient()
	if err != nil { return manualPaymentArchiveBackupReceipt{}, err }
	defer zeroPaymentBrokerBytes(client.key)
	exported, err := exportManualPaymentArchive(now.UTC())
	if err != nil { return manualPaymentArchiveBackupReceipt{}, err }
	envelope, err := sealManualPaymentArchiveBackup(client, exported)
	if err != nil { return manualPaymentArchiveBackupReceipt{}, err }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return client.storeManualPaymentArchiveBackup(ctx, envelope)
}

func fetchAndImportRemoteManualPaymentArchive(now time.Time, commit bool, expectedSnapshotID string) (manualPaymentArchiveImportResult, string, error) {
	client, err := loadPaymentBrokerClient()
	if err != nil { return manualPaymentArchiveImportResult{}, "", err }
	defer zeroPaymentBrokerBytes(client.key)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	envelope, err := client.fetchManualPaymentArchiveBackup(ctx)
	if err != nil { return manualPaymentArchiveImportResult{}, "", err }
	if commit {
		expected := strings.ToLower(strings.TrimSpace(expectedSnapshotID))
		actual := strings.ToLower(envelope.SnapshotID)
		if expected == "" || subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) != 1 {
			return manualPaymentArchiveImportResult{}, envelope.SnapshotID, errors.New("remote archive changed after restore preview; preview it again before importing")
		}
	}
	imported, err := openManualPaymentArchiveBackup(client, envelope)
	if err != nil { return manualPaymentArchiveImportResult{}, "", err }
	result, err := importManualPaymentArchiveImport(now.UTC(), imported, commit)
	if err != nil { return manualPaymentArchiveImportResult{}, envelope.SnapshotID, err }
	return result, envelope.SnapshotID, nil
}

type manualPaymentArchiveImportResult struct {
	Added              int `json:"added"`
	SkippedDuplicates  int `json:"skipped_duplicates"`
	Total              int `json:"total"`
	Redacted           int `json:"redacted"`
}

// importManualPaymentArchiveImport adds completed history records only. It
// never restores pending requests, active orders, cancellation credentials,
// or voucher entitlements. Preview and commit use the same strict validation.
func importManualPaymentArchiveImport(now time.Time, imported manualPaymentArchiveExport, commit bool) (manualPaymentArchiveImportResult, error) {
	if now.IsZero() || imported.Version != manualPaymentArchiveVersion ||
		imported.ExportedAt.IsZero() || imported.Total != len(imported.Requests) ||
		len(imported.Requests) > maxManualPaymentArchiveRecords {
		return manualPaymentArchiveImportResult{}, errors.New("archive import has an unsupported version or invalid record count")
	}
	manualPaymentRequestsMu.Lock()
	archive, err := loadManualPaymentArchiveLocked()
	if err != nil {
		manualPaymentRequestsMu.Unlock()
		return manualPaymentArchiveImportResult{}, err
	}
	active, err := loadManualPaymentRequestsLocked()
	if err != nil {
		manualPaymentRequestsMu.Unlock()
		return manualPaymentArchiveImportResult{}, err
	}
	activeIDs := make(map[string]struct{}, len(active.Requests))
	activeReferences := make(map[string]string, len(active.Requests))
	for _, request := range active.Requests {
		activeIDs[request.ID] = struct{}{}
		if request.TransactionReference != "" {
			activeReferences[request.Channel+":"+manualPaymentArchiveReferenceHash(request.Channel, request.TransactionReference)] = request.ID
		}
	}
	existingByID := make(map[string]manualPaymentArchiveEntry, len(archive.Requests)+len(imported.Requests))
	existingRefs := make(map[string]string, len(archive.Requests)+len(imported.Requests))
	for _, entry := range archive.Requests {
		existingByID[entry.Request.ID] = entry
		existingRefs[entry.Request.Channel+":"+entry.TransactionReferenceHash] = entry.Request.ID
	}
	additions := make([]manualPaymentArchiveEntry, 0, len(imported.Requests))
	result := manualPaymentArchiveImportResult{}
	for index, item := range imported.Requests {
		view := item.Request
		piiRedactedAt := item.PIIRedactedAt
		if !view.PIIRedactedAt.IsZero() {
			if !piiRedactedAt.IsZero() && !piiRedactedAt.Equal(view.PIIRedactedAt) {
				manualPaymentRequestsMu.Unlock()
				return manualPaymentArchiveImportResult{}, fmt.Errorf("archive import record %d has conflicting redaction timestamps", index)
			}
			piiRedactedAt = view.PIIRedactedAt
		}
		request := manualPaymentRequest{
			ID: view.ID, PlanID: view.PlanID, PlanName: view.PlanName,
			AmountMinor: view.AmountMinor, Currency: view.Currency, Channel: view.Channel,
			TransactionReference: view.TransactionReference, PayerPhone: view.PayerPhone,
			ClientIP: view.ClientIP, ClientMAC: view.ClientMAC, Status: view.Status,
			ReviewNote: view.ReviewNote, ReviewedAt: view.ReviewedAt,
			VoucherID: view.VoucherID, VoucherSpec: view.VoucherSpec,
			CreatedAt: view.CreatedAt, UpdatedAt: view.UpdatedAt,
		}
		if !piiRedactedAt.IsZero() {
			if request.TransactionReference != "" && request.TransactionReference != "Redacted after 90-day retention" {
				manualPaymentRequestsMu.Unlock()
				return manualPaymentArchiveImportResult{}, fmt.Errorf("archive import record %d is marked redacted but contains a transaction reference", index)
			}
			request.TransactionReference, request.PayerPhone = "", ""
			request.ClientIP, request.ClientMAC = "", ""
			request.ReviewNote = ""
		}
		entry := manualPaymentArchiveEntry{
			Request: request, ArchivedAt: item.ArchivedAt,
			PIIRedactedAt: piiRedactedAt,
			TransactionReferenceHash: item.TransactionReferenceHash,
		}
		if _, activeID := activeIDs[request.ID]; activeID {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentArchiveImportResult{}, errors.New("archive import request ID conflicts with an active manual payment request")
		}
		if request.TransactionReference != "" {
			refKey := request.Channel+":"+manualPaymentArchiveReferenceHash(request.Channel, request.TransactionReference)
			if activeID, exists := activeReferences[refKey]; exists && activeID != request.ID {
				manualPaymentRequestsMu.Unlock()
				return manualPaymentArchiveImportResult{}, errors.New("archive import transaction reference conflicts with an active manual payment request")
			}
		}
		if err := validateManualPaymentArchiveEntry(entry); err != nil {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentArchiveImportResult{}, fmt.Errorf("archive import record %d: %w", index, err)
		}
		if existing, ok := existingByID[request.ID]; ok {
			if existing.TransactionReferenceHash != entry.TransactionReferenceHash ||
				existing.Request.AmountMinor != request.AmountMinor ||
				existing.Request.Currency != request.Currency ||
				existing.Request.Channel != request.Channel ||
				existing.Request.Status != request.Status ||
				existing.Request.VoucherID != request.VoucherID ||
				existing.Request.PlanID != request.PlanID {
				manualPaymentRequestsMu.Unlock()
				return manualPaymentArchiveImportResult{}, errors.New("archive import request ID conflicts with an existing record")
			}
			result.SkippedDuplicates++
			continue
		}
		referenceKey := request.Channel + ":" + entry.TransactionReferenceHash
		if existingID, ok := existingRefs[referenceKey]; ok && existingID != request.ID {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentArchiveImportResult{}, errors.New("archive import contains a transaction reference already assigned to another request")
		}
		existingByID[request.ID] = entry
		existingRefs[referenceKey] = request.ID
		additions = append(additions, entry)
	}
	if len(archive.Requests)+len(additions) > maxManualPaymentArchiveRecords {
		manualPaymentRequestsMu.Unlock()
		return manualPaymentArchiveImportResult{}, errors.New("manual payment archive reached its record limit; free protected storage or back up and migrate the archive before importing")
	}
	if commit && len(additions) > 0 {
		archive.Requests = append(archive.Requests, additions...)
		if err := saveManualPaymentArchiveLocked(archive); err != nil {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentArchiveImportResult{}, err
		}
	}
	result.Added = len(additions)
	result.Total = len(archive.Requests)
	if !commit {
		result.Total += len(additions)
	}
	for _, entry := range archive.Requests {
		if !entry.PIIRedactedAt.IsZero() {
			result.Redacted++
		}
	}
	if !commit {
		for _, entry := range additions {
			if !entry.PIIRedactedAt.IsZero() {
				result.Redacted++
			}
		}
	}
	manualPaymentRequestsMu.Unlock()
	if commit {
		for _, entry := range additions {
			recordManualPaymentHistory("archive_imported", entry.Request, "admin")
		}
	}
	return result, nil
}

// exportManualPaymentArchive returns the complete archive for an authenticated
// administrator backup. Cancellation-token hashes are never exported.
func exportManualPaymentArchive(now time.Time) (manualPaymentArchiveExport, error) {
	if _, err := listManualPaymentArchive(now); err != nil {
		return manualPaymentArchiveExport{}, err
	}
	manualPaymentRequestsMu.Lock()
	defer manualPaymentRequestsMu.Unlock()
	archive, err := loadManualPaymentArchiveLocked()
	if err != nil {
		return manualPaymentArchiveExport{}, err
	}
	sort.Slice(archive.Requests, func(i, j int) bool {
		return archive.Requests[i].ArchivedAt.After(archive.Requests[j].ArchivedAt)
	})
	result := manualPaymentArchiveExport{
		Version: manualPaymentArchiveVersion,
		ExportedAt: now.UTC(),
		Total: len(archive.Requests),
		Requests: make([]manualPaymentArchiveExportEntry, 0, len(archive.Requests)),
	}
	for _, entry := range archive.Requests {
		view := manualPaymentRequestViewOf(entry.Request)
		view.ArchivedAt = entry.ArchivedAt
		view.PIIRedactedAt = entry.PIIRedactedAt
		if !entry.PIIRedactedAt.IsZero() {
			view.TransactionReference = "Redacted after 90-day retention"
			result.Redacted++
		}
		result.Requests = append(result.Requests, manualPaymentArchiveExportEntry{
			Request: view,
			ArchivedAt: entry.ArchivedAt,
			PIIRedactedAt: entry.PIIRedactedAt,
			TransactionReferenceHash: entry.TransactionReferenceHash,
		})
	}
	return result, nil
}

// listManualPaymentArchive performs bounded, lazy PII compaction when an
// administrator opens the archive. No polling daemon or timer is added.
func redactExpiredManualPaymentArchiveLocked(archive *manualPaymentArchiveStore, now time.Time) ([]manualPaymentRequest, bool) {
	redacted := make([]manualPaymentRequest, 0)
	changed := false
	for i := range archive.Requests {
		entry := &archive.Requests[i]
		if !entry.PIIRedactedAt.IsZero() || now.Sub(entry.ArchivedAt) < manualPaymentArchivePIIRetention {
			continue
		}
		entry.Request.TransactionReference = ""
		entry.Request.PayerPhone = ""
		entry.Request.ClientIP = ""
		entry.Request.ClientMAC = ""
		entry.Request.CancelTokenHash = ""
		entry.Request.ReviewNote = ""
		entry.PIIRedactedAt = now.UTC()
		redacted = append(redacted, entry.Request)
		changed = true
	}
	return redacted, changed
}

// redactExpiredManualPaymentArchive performs retention independently of admin
// page traffic. The caller uses a single daily worker and a startup pass.
func redactExpiredManualPaymentArchive(now time.Time) (int, error) {
	if now.IsZero() {
		return 0, errors.New("archive retention timestamp is required")
	}
	manualPaymentRequestsMu.Lock()
	archive, err := loadManualPaymentArchiveLocked()
	if err != nil {
		manualPaymentRequestsMu.Unlock()
		return 0, err
	}
	redactedEntries, changed := redactExpiredManualPaymentArchiveLocked(&archive, now)
	if changed {
		if err := saveManualPaymentArchiveLocked(archive); err != nil {
			manualPaymentRequestsMu.Unlock()
			return 0, err
		}
	}
	manualPaymentRequestsMu.Unlock()
	for _, request := range redactedEntries {
		recordManualPaymentHistory("pii_redacted", request, "retention")
	}
	return len(redactedEntries), nil
}

// startManualPaymentArchiveRetentionWorker runs once during startup and then
// once per day. It is intentionally one low-frequency goroutine, not a daemon
// process or a rapid polling loop.
func startManualPaymentArchiveRetentionWorker() {
	run := func() {
		count, err := redactExpiredManualPaymentArchive(time.Now().UTC())
		if err != nil {
			log.Printf("OpenLink manual payment archive retention pass failed: %v", err)
			return
		}
		if count > 0 {
			log.Printf("OpenLink manual payment archive retention redacted %d expired record(s)", count)
		}
		if _, archiveErr := os.Lstat(manualPaymentArchivePath()); archiveErr == nil {
			if _, configErr := os.Stat(paymentBrokerConfigPath); configErr == nil {
				go func() {
					receipt, backupErr := replicateManualPaymentArchiveBackup(time.Now().UTC())
					if backupErr != nil {
						log.Printf("OpenLink manual payment archive off-router replication failed: %v", backupErr)
					} else {
						log.Printf("OpenLink manual payment archive replicated: snapshot=%s retained=%d", receipt.SnapshotID, receipt.RetainedSnapshots)
					}
				}()
			}
		}
	}
	run()
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			run()
		}
	}()
}

func listManualPaymentArchive(now time.Time) (manualPaymentArchiveResponse, error) {
	manualPaymentRequestsMu.Lock()
	archive, err := loadManualPaymentArchiveLocked()
	if err != nil {
		manualPaymentRequestsMu.Unlock()
		return manualPaymentArchiveResponse{}, err
	}
	redactedEntries, changed := redactExpiredManualPaymentArchiveLocked(&archive, now)
	if changed {
		if err := saveManualPaymentArchiveLocked(archive); err != nil {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentArchiveResponse{}, err
		}
	}
	sort.Slice(archive.Requests, func(i, j int) bool {
		return archive.Requests[i].ArchivedAt.After(archive.Requests[j].ArchivedAt)
	})
	pageSize := len(archive.Requests)
	if pageSize > maxManualPaymentArchivePage {
		pageSize = maxManualPaymentArchivePage
	}
	response := manualPaymentArchiveResponse{
		Requests: make([]manualPaymentRequestView, 0, pageSize),
		Total: len(archive.Requests),
	}
	for _, entry := range archive.Requests {
		if !entry.PIIRedactedAt.IsZero() {
			response.Redacted++
		}
	}
	for i, entry := range archive.Requests {
		if i >= maxManualPaymentArchivePage {
			break
		}
		view := manualPaymentRequestViewOf(entry.Request)
		view.ArchivedAt = entry.ArchivedAt
		view.PIIRedactedAt = entry.PIIRedactedAt
		if !entry.PIIRedactedAt.IsZero() {
			view.TransactionReference = "Redacted after 90-day retention"
		}
		response.Requests = append(response.Requests, view)
	}
	manualPaymentRequestsMu.Unlock()
	for _, request := range redactedEntries {
		recordManualPaymentHistory("pii_redacted", request, "retention")
	}
	return response, nil
}

func emptyManualPaymentRequestStore() manualPaymentRequestStore {
	return manualPaymentRequestStore{Version: manualPaymentStoreVersion, Requests: []manualPaymentRequest{}}
}

func loadManualPaymentRequestsLocked() (manualPaymentRequestStore, error) {
	store := emptyManualPaymentRequestStore()
	data, err := os.ReadFile(manualPaymentRequestsPath())
	if errors.Is(err, os.ErrNotExist) { return store, nil }
	if err != nil { return manualPaymentRequestStore{}, fmt.Errorf("read manual payment requests: %w", err) }
	if len(data) > maxManualPaymentStoreSize { return manualPaymentRequestStore{}, errors.New("manual payment request database exceeds the size limit") }
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&store); err != nil { return manualPaymentRequestStore{}, fmt.Errorf("decode manual payment requests: %w", err) }
	if decoder.Decode(&struct{}{}) != io.EOF { return manualPaymentRequestStore{}, errors.New("manual payment request database contains trailing data") }
	if store.Version != manualPaymentStoreVersion || store.Requests == nil || len(store.Requests) > maxManualPaymentRequests {
		return manualPaymentRequestStore{}, errors.New("unsupported or oversized manual payment request database")
	}
	seenIDs := make(map[string]struct{}, len(store.Requests))
	seenReferences := make(map[string]struct{}, len(store.Requests))
	for i, request := range store.Requests {
		if err := validateManualPaymentRequest(request); err != nil { return manualPaymentRequestStore{}, fmt.Errorf("manual payment request %d: %w", i, err) }
		if _, exists := seenIDs[request.ID]; exists { return manualPaymentRequestStore{}, errors.New("duplicate manual payment request ID") }
		seenIDs[request.ID] = struct{}{}
		referenceKey := request.Channel + ":" + strings.ToLower(request.TransactionReference)
		if _, exists := seenReferences[referenceKey]; exists { return manualPaymentRequestStore{}, errors.New("duplicate manual payment transaction reference") }
		seenReferences[referenceKey] = struct{}{}
	}
	return store, nil
}

func saveManualPaymentRequestsLocked(store manualPaymentRequestStore) error {
	if store.Version != manualPaymentStoreVersion || len(store.Requests) > maxManualPaymentRequests { return errors.New("invalid manual payment request database") }
	for _, request := range store.Requests {
		if err := validateManualPaymentRequest(request); err != nil { return err }
	}
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil { return fmt.Errorf("encode manual payment request database: %w", err) }
	if len(data) > maxManualPaymentStoreSize { return errors.New("manual payment request database exceeds the size limit") }
	if err := os.MkdirAll(dataDir, 0755); err != nil { return fmt.Errorf("create manual payment request directory: %w", err) }
	if err := writeJSONAtomic(manualPaymentRequestsPath(), store, 0600); err != nil { return fmt.Errorf("persist manual payment requests: %w", err) }
	return nil
}

func expireManualPaymentRequestsLocked(store *manualPaymentRequestStore, now time.Time) bool {
	changed := false
	for i := range store.Requests {
		request := &store.Requests[i]
		if request.Status == "pending" && now.Sub(request.CreatedAt) >= manualPaymentRequestTTL {
			request.Status = "expired"
			request.UpdatedAt = now.UTC()
			changed = true
		}
	}
	return changed
}

func allowManualPaymentRequest(clientIP string, now time.Time) bool {
	ip := net.ParseIP(clientIP).To4()
	if ip == nil { return false }
	key := ip.String()
	manualPaymentRateMu.Lock()
	defer manualPaymentRateMu.Unlock()
	for existing, window := range manualPaymentRate {
		if now.Sub(window.StartedAt) >= manualPaymentRateWindowDuration { delete(manualPaymentRate, existing) }
	}
	window := manualPaymentRate[key]
	if window.StartedAt.IsZero() || now.Sub(window.StartedAt) >= manualPaymentRateWindowDuration {
		manualPaymentRate[key] = manualPaymentRateWindow{StartedAt: now, Count: 1}
		return true
	}
	if window.Count >= manualPaymentRateLimit { return false }
	window.Count++
	manualPaymentRate[key] = window
	return true
}

func recordManualPaymentHistory(action string, request manualPaymentRequest, actor string) {
	entry := struct {
		At time.Time "json:\"at\""
		Action string "json:\"action\""
		RequestID string "json:\"request_id\""
		Status string "json:\"status\""
		Channel string "json:\"channel\""
		Amount int64 "json:\"amount_minor\""
		Actor string "json:\"actor\""
	}{At:time.Now().UTC(),Action:action,RequestID:request.ID,Status:request.Status,Channel:request.Channel,Amount:request.AmountMinor,Actor:actor}
	data, err := json.Marshal(entry)
	if err != nil { log.Printf("OpenLink manual payment audit serialization failed"); return }
	file, err := os.OpenFile(manualPaymentHistoryPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil { log.Printf("OpenLink manual payment audit append failed: %v", err); return }
	if err := file.Chmod(0600); err != nil { _ = file.Close(); log.Printf("OpenLink manual payment audit permission check failed"); return }
	if _, err := file.Write(append(data, '\n')); err != nil { log.Printf("OpenLink manual payment audit write failed: %v", err) }
	if err := file.Sync(); err != nil { log.Printf("OpenLink manual payment audit sync failed: %v", err) }
	_ = file.Close()
}

func recordManualPaymentAdminNotification(eventType, message string) {
	if err := recordAdminNotification(adminNotification{
		Type: eventType, Severity: "info", Message: message, Source: "manual_payment",
	}); err != nil {
		log.Printf("OpenLink manual payment notification could not be stored: %v", err)
	}
}

func createManualPaymentRequest(planID, channel, reference, phone string, client ndsClientInfo, now time.Time) (manualPaymentRequest, string, error) {
	planID = strings.TrimSpace(planID)
	channel = strings.ToLower(strings.TrimSpace(channel))
	reference, err := validateManualPaymentReference(reference)
	if err != nil { return manualPaymentRequest{}, "", err }
	phone, err = validateManualPaymentPhone(phone)
	if err != nil { return manualPaymentRequest{}, "", err }
	mac, err := canonicalOpenLinkClientMAC(client.MAC)
	if err != nil { return manualPaymentRequest{}, "", err }
	ip := net.ParseIP(strings.TrimSpace(client.IP)).To4()
	if ip == nil || now.IsZero() { return manualPaymentRequest{}, "", errors.New("trusted OpenNDS client address or request time is invalid") }
	values, err := manualPaymentSettingsReader()
	if err != nil {
		return manualPaymentRequest{}, "", err
	}
	if _, err := manualPaymentAccountFromSettings(channel, values); err != nil {
		return manualPaymentRequest{}, "", err
	}
	plans, err := loadPaymentPlans()
	if err != nil { return manualPaymentRequest{}, "", err }
	var selected *paymentPlan
	for i := range plans {
		if !plans[i].ManualEnabled || plans[i].ID != planID { continue }
		for _, available := range manualPaymentPlanChannelsFromSettings(plans[i], values) {
			if available == channel { selected = &plans[i]; break }
		}
	}
	if selected == nil { return manualPaymentRequest{}, "", errors.New("the selected plan and manual payment channel are not available") }
	secret, err := newManualPaymentSecret()
	if err != nil { return manualPaymentRequest{}, "", err }
	var rawID [16]byte
	if _, err := rand.Read(rawID[:]); err != nil { return manualPaymentRequest{}, "", fmt.Errorf("generate manual payment request ID: %w", err) }
	spec, err := normalizePaymentVoucherSpec(selected.VoucherSpec)
	if err != nil { return manualPaymentRequest{}, "", err }
	request := manualPaymentRequest{
		ID:hex.EncodeToString(rawID[:]),PlanID:selected.ID,PlanName:selected.Name,
		AmountMinor:selected.AmountMinor,Currency:"BDT",Channel:channel,
		TransactionReference:reference,PayerPhone:phone,ClientIP:ip.String(),ClientMAC:mac,
		Status:"pending",VoucherSpec:spec,CancelTokenHash:manualPaymentSecretHash(secret),
		CreatedAt:now.UTC(),UpdatedAt:now.UTC(),
	}
	manualPaymentRequestsMu.Lock()
	store, err := loadManualPaymentRequestsLocked()
	if err != nil { manualPaymentRequestsMu.Unlock(); return manualPaymentRequest{},"",err }
	expireManualPaymentRequestsLocked(&store,now)
	for _, existing := range store.Requests {
		if existing.Channel == channel && strings.EqualFold(existing.TransactionReference,reference) {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentRequest{},"",errors.New("this transaction reference has already been submitted for this payment channel")
		}
	}
	archive, archiveErr := loadManualPaymentArchiveLocked()
	if archiveErr != nil {
		manualPaymentRequestsMu.Unlock()
		return manualPaymentRequest{}, "", fmt.Errorf("check archived payment references: %w", archiveErr)
	}
	referenceHash := manualPaymentArchiveReferenceHash(channel, reference)
	for _, archived := range archive.Requests {
		if archived.Request.Channel == channel && archived.TransactionReferenceHash == referenceHash {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentRequest{}, "", errors.New("this transaction reference was already submitted for this payment channel, including archived requests")
		}
	}
	if len(store.Requests) >= maxManualPaymentRequests {
		manualPaymentRequestsMu.Unlock()
		return manualPaymentRequest{},"",errors.New("manual payment request storage is full; ask the operator to archive completed requests")
	}
	store.Requests=append(store.Requests,request)
	if err:=saveManualPaymentRequestsLocked(store); err!=nil { manualPaymentRequestsMu.Unlock(); return manualPaymentRequest{},"",err }
	manualPaymentRequestsMu.Unlock()
	recordManualPaymentHistory("submitted",request,"customer")
	recordManualPaymentAdminNotification("manual_payment_request", "A customer submitted a manual payment request for operator review.")
	return request,secret,nil
}

func manualPaymentRequestViewOf(request manualPaymentRequest) manualPaymentRequestView {
	return manualPaymentRequestView{
		ID:request.ID,PlanID:request.PlanID,PlanName:request.PlanName,
		AmountMinor:request.AmountMinor,Currency:request.Currency,Channel:request.Channel,
		TransactionReference:request.TransactionReference,PayerPhone:request.PayerPhone,
		ClientIP:request.ClientIP,ClientMAC:request.ClientMAC,Status:request.Status,
		ReviewNote:request.ReviewNote,ReviewedAt:request.ReviewedAt,VoucherID:request.VoucherID,
		VoucherSpec:request.VoucherSpec,CreatedAt:request.CreatedAt,UpdatedAt:request.UpdatedAt,
	}
}

func voucherForManualPaymentRequest(id string) (Voucher,bool,error) {
	vouchers,err:=getVouchers()
	if err!=nil{return Voucher{},false,err}
	for _,voucher:=range vouchers {if voucher.ManualPaymentRequestID==id{return voucher,true,nil}}
	return Voucher{},false,nil
}

func getVoucherByID(id int) (Voucher,error) {
	dataMutex.RLock()
	defer dataMutex.RUnlock()
	for _,voucher:=range vouchersCache {if voucher.ID==id{return voucher,nil}}
	return Voucher{},errors.New("voucher not found")
}

func manualPaymentCustomerViewOf(request manualPaymentRequest) manualPaymentCustomerView {
	view:=manualPaymentCustomerView{
		ID:request.ID,PlanName:request.PlanName,AmountMinor:request.AmountMinor,Currency:request.Currency,
		Channel:request.Channel,TransactionReference:request.TransactionReference,Status:request.Status,
		ReviewNote:request.ReviewNote,CreatedAt:request.CreatedAt,UpdatedAt:request.UpdatedAt,
		CanCancel:request.Status=="pending",
	}
	if request.Status=="approved"&&request.VoucherID>0 {
		if voucher,err:=getVoucherByID(request.VoucherID);err==nil{view.VoucherCode=voucher.Code}
	}
	return view
}

func manualPaymentCustomerRequest(requestID, cancelToken string, now time.Time) (manualPaymentRequest, error) {
	if !validPaymentOrderID(requestID) || !validManualPaymentToken(cancelToken) {
		return manualPaymentRequest{}, errors.New("invalid manual payment request credentials")
	}
	manualPaymentRequestsMu.Lock()
	store, err := loadManualPaymentRequestsLocked()
	if err != nil {
		manualPaymentRequestsMu.Unlock()
		return manualPaymentRequest{}, err
	}
	if expireManualPaymentRequestsLocked(&store, now) {
		if err := saveManualPaymentRequestsLocked(store); err != nil {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentRequest{}, err
		}
	}
	requestHash := manualPaymentSecretHash(cancelToken)
	for _, request := range store.Requests {
		if request.ID != requestID {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(requestHash), []byte(request.CancelTokenHash)) != 1 {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentRequest{}, errors.New("manual payment request credentials are invalid")
		}
		manualPaymentRequestsMu.Unlock()
		return request, nil
	}
	archive, err := loadManualPaymentArchiveLocked()
	if err != nil {
		manualPaymentRequestsMu.Unlock()
		return manualPaymentRequest{}, err
	}
	redacted, changed := redactExpiredManualPaymentArchiveLocked(&archive, now)
	if changed {
		if err := saveManualPaymentArchiveLocked(archive); err != nil {
			manualPaymentRequestsMu.Unlock()
			return manualPaymentRequest{}, err
		}
	}
	var archivedRequest manualPaymentRequest
	found := false
	for _, entry := range archive.Requests {
		if entry.Request.ID != requestID {
			continue
		}
		if !entry.PIIRedactedAt.IsZero() || entry.Request.CancelTokenHash == "" {
			manualPaymentRequestsMu.Unlock()
			for _, old := range redacted {
				recordManualPaymentHistory("pii_redacted", old, "retention")
			}
			return manualPaymentRequest{}, errors.New("manual payment request status is no longer available after the privacy-retention period")
		}
		if subtle.ConstantTimeCompare([]byte(requestHash), []byte(entry.Request.CancelTokenHash)) != 1 {
			manualPaymentRequestsMu.Unlock()
			for _, old := range redacted {
				recordManualPaymentHistory("pii_redacted", old, "retention")
			}
			return manualPaymentRequest{}, errors.New("manual payment request credentials are invalid")
		}
		archivedRequest = entry.Request
		found = true
		break
	}
	manualPaymentRequestsMu.Unlock()
	for _, old := range redacted {
		recordManualPaymentHistory("pii_redacted", old, "retention")
	}
	if !found {
		return manualPaymentRequest{}, errors.New("manual payment request not found")
	}
	return archivedRequest, nil
}

func cancelManualPaymentRequest(requestID,cancelToken string,now time.Time)(manualPaymentRequest,error){
	if !validPaymentOrderID(requestID)||!validManualPaymentToken(cancelToken){return manualPaymentRequest{},errors.New("invalid manual payment request credentials")}
	manualPaymentRequestsMu.Lock()
	store,err:=loadManualPaymentRequestsLocked()
	if err!=nil{manualPaymentRequestsMu.Unlock();return manualPaymentRequest{},err}
	expireManualPaymentRequestsLocked(&store,now)
	for i:=range store.Requests {
		request:=&store.Requests[i]
		if request.ID!=requestID{continue}
		hash:=manualPaymentSecretHash(cancelToken)
		if subtle.ConstantTimeCompare([]byte(hash),[]byte(request.CancelTokenHash))!=1{manualPaymentRequestsMu.Unlock();return manualPaymentRequest{},errors.New("manual payment request credentials are invalid")}
		if request.Status!="pending"{manualPaymentRequestsMu.Unlock();return manualPaymentRequest{},fmt.Errorf("manual payment request can no longer be cancelled from status %s",request.Status)}
		request.Status="cancelled";request.UpdatedAt=now.UTC()
		if err:=saveManualPaymentRequestsLocked(store);err!=nil{manualPaymentRequestsMu.Unlock();return manualPaymentRequest{},err}
		updated:=*request
		manualPaymentRequestsMu.Unlock()
		recordManualPaymentHistory("cancelled",updated,"customer")
		return updated,nil
	}
	manualPaymentRequestsMu.Unlock()
	return manualPaymentRequest{},errors.New("manual payment request not found")
}

func listManualPaymentRequests(now time.Time)([]manualPaymentRequestView,error){
	manualPaymentRequestsMu.Lock()
	defer manualPaymentRequestsMu.Unlock()
	store,err:=loadManualPaymentRequestsLocked()
	if err!=nil{return nil,err}
	if expireManualPaymentRequestsLocked(&store,now){if err:=saveManualPaymentRequestsLocked(store);err!=nil{return nil,err}}
	sort.Slice(store.Requests,func(i,j int)bool{return store.Requests[i].CreatedAt.After(store.Requests[j].CreatedAt)})
	result:=make([]manualPaymentRequestView,0,len(store.Requests))
	for _,request:=range store.Requests{result=append(result,manualPaymentRequestViewOf(request))}
	return result,nil
}

func reviewManualPaymentRequest(requestID,action,note string,confirmed bool,runtime *nftRuntime)(manualPaymentRequestView,error){
	if !validPaymentOrderID(requestID){return manualPaymentRequestView{},errors.New("invalid manual payment request ID")}
	note=strings.TrimSpace(note)
	if len(note)>512{return manualPaymentRequestView{},errors.New("review note must not exceed 512 bytes")}
	switch action {
	case "review":
	case "reject": if len(note)<8{return manualPaymentRequestView{},errors.New("a review note of at least 8 characters is required to reject a request")}
	case "approve": if !confirmed||len(note)<12{return manualPaymentRequestView{},errors.New("approval requires explicit payment verification confirmation and a review note of at least 12 characters")}
	default:return manualPaymentRequestView{},errors.New("unsupported manual payment review action")
	}
	if action=="approve"{manualPaymentFulfillmentMu.Lock();defer manualPaymentFulfillmentMu.Unlock()}
	manualPaymentRequestsMu.Lock()
	store,err:=loadManualPaymentRequestsLocked()
	if err!=nil{manualPaymentRequestsMu.Unlock();return manualPaymentRequestView{},err}
	if expireManualPaymentRequestsLocked(&store,time.Now()){if err:=saveManualPaymentRequestsLocked(store);err!=nil{manualPaymentRequestsMu.Unlock();return manualPaymentRequestView{},err}}
	index:=-1
	for i:=range store.Requests{if store.Requests[i].ID==requestID{index=i;break}}
	if index<0{manualPaymentRequestsMu.Unlock();return manualPaymentRequestView{},errors.New("manual payment request not found")}
	request:=store.Requests[index]
	if action=="approve" {
		if request.Status=="approved"{manualPaymentRequestsMu.Unlock();return manualPaymentRequestViewOf(request),nil}
		if request.Status!="pending"&&request.Status!="under_review"&&request.Status!="approving"{manualPaymentRequestsMu.Unlock();return manualPaymentRequestView{},fmt.Errorf("manual payment request is not eligible for approval from status %s",request.Status)}
		request.Status="approving";request.ReviewNote=note;request.ReviewedAt=time.Now().UTC();request.UpdatedAt=request.ReviewedAt
		store.Requests[index]=request
		if err:=saveManualPaymentRequestsLocked(store);err!=nil{manualPaymentRequestsMu.Unlock();return manualPaymentRequestView{},err}
		manualPaymentRequestsMu.Unlock()
		voucher,found,findErr:=voucherForManualPaymentRequest(request.ID)
		if findErr!=nil{return manualPaymentRequestView{},findErr}
		if !found {
			spec,specErr:=normalizePaymentVoucherSpec(request.VoucherSpec)
			if specErr!=nil{return manualPaymentRequestView{},specErr}
			price:=float64(request.AmountMinor)/100
			voucher,err=addVoucherWithQuota(Voucher{
				Name:spec.Name,Duration:spec.DurationMinutes,Price:price,DataLimit:spec.DataLimitMB,
				UploadLimit:spec.UploadLimitKbit,DownloadLimit:spec.DownloadLimitKbit,IdleTimeout:spec.IdleTimeoutMinutes,
				IsReusable:spec.Reusable,MaxDevices:spec.MaxDevices,ManualPaymentRequestID:request.ID,
			},runtime,"")
			if err!=nil{return manualPaymentRequestView{},fmt.Errorf("voucher issuance failed and approval is retryable: %w",err)}
		}
		manualPaymentRequestsMu.Lock()
		latest,loadErr:=loadManualPaymentRequestsLocked()
		if loadErr!=nil{manualPaymentRequestsMu.Unlock();return manualPaymentRequestView{},loadErr}
		for j:=range latest.Requests {
			if latest.Requests[j].ID!=request.ID{continue}
			latest.Requests[j].Status="approved";latest.Requests[j].VoucherID=voucher.ID
			latest.Requests[j].ReviewNote=note;latest.Requests[j].ReviewedAt=time.Now().UTC();latest.Requests[j].UpdatedAt=latest.Requests[j].ReviewedAt
			if saveErr:=saveManualPaymentRequestsLocked(latest);saveErr!=nil{manualPaymentRequestsMu.Unlock();return manualPaymentRequestView{},fmt.Errorf("voucher was issued but request status persistence failed; retry approval to reconcile: %w",saveErr)}
			updated:=latest.Requests[j];manualPaymentRequestsMu.Unlock()
			recordManualPaymentHistory("approved",updated,"admin")
			recordManualPaymentAdminNotification("manual_payment_approved", "A manual payment request was approved after operator review and a voucher was issued.")
			return manualPaymentRequestViewOf(updated),nil
		}
		manualPaymentRequestsMu.Unlock()
		return manualPaymentRequestView{},errors.New("manual payment request disappeared during approval")
	}
	if request.Status!="pending"&&request.Status!="under_review"{manualPaymentRequestsMu.Unlock();return manualPaymentRequestView{},fmt.Errorf("manual payment request cannot be changed from status %s",request.Status)}
	if action=="review"{request.Status="under_review"}else{request.Status="rejected"}
	request.ReviewNote=note;request.ReviewedAt=time.Now().UTC();request.UpdatedAt=request.ReviewedAt
	store.Requests[index]=request
	if err:=saveManualPaymentRequestsLocked(store);err!=nil{manualPaymentRequestsMu.Unlock();return manualPaymentRequestView{},err}
	manualPaymentRequestsMu.Unlock()
	recordManualPaymentHistory(action,request,"admin")
	recordManualPaymentAdminNotification("manual_payment_"+action, "A manual payment request was updated by an authorized operator.")
	return manualPaymentRequestViewOf(request),nil
}

func manualPaymentPortalHandler(w http.ResponseWriter,r *http.Request){
	if r.Method!=http.MethodGet{w.Header().Set("Allow",http.MethodGet);http.Error(w,"Method not allowed",http.StatusMethodNotAllowed);return}
	w.Header().Set("Content-Type","text/html; charset=utf-8");w.Header().Set("Cache-Control","no-store")
	fasID:=strings.TrimSpace(r.URL.Query().Get("fas_session"))
	if fasID==""{http.Error(w,"Reconnect to the captive portal and try again",http.StatusUnauthorized);return}
	_,client,err:=resolveOpenLinkFASSession(fasID,r.RemoteAddr)
	if err!=nil{http.Error(w,"Your captive portal session expired. Reconnect and try again.",http.StatusUnauthorized);return}
	values,settingsErr:=manualPaymentSettingsReader()
	if settingsErr!=nil{http.Error(w,"Manual payment is temporarily unavailable",http.StatusServiceUnavailable);return}
	plans,err:=loadPaymentPlans()
	if err!=nil{http.Error(w,"Manual payment is temporarily unavailable",http.StatusServiceUnavailable);return}
	portalPlans:=make([]manualPaymentPortalPlan,0,len(plans))
	channelSet:=make(map[string]struct{})
	for _,plan:=range plans{
		channels:=manualPaymentPlanChannelsFromSettings(plan,values)
		if len(channels)==0{continue}
		portalPlans=append(portalPlans,manualPaymentPortalPlan{ID:plan.ID,Name:plan.Name,Price:paymentAmountLabel(plan.AmountMinor),Channels:channels})
		for _,channel:=range channels{channelSet[channel]=struct{}{}}
	}
	if len(portalPlans)==0{http.NotFound(w,r);return}
	channels:=make([]manualPaymentPortalChannel,0,len(channelSet))
	for channel:=range channelSet{
		account,accountErr:=manualPaymentAccountFromSettings(channel,values);if accountErr!=nil{continue}
		channels=append(channels,manualPaymentPortalChannel{ID:channel,Label:manualPaymentChannelLabel(channel),Account:account})
	}
	sort.Slice(channels,func(i,j int)bool{return channels[i].ID<channels[j].ID})
	brand,err:=getSetting("brand_name");if err!=nil||strings.TrimSpace(brand)==""{brand="OpenLink"}
	fmt.Fprint(w,"<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>",html.EscapeString(brand)," manual payment</title><style>body{font-family:system-ui,sans-serif;background:#f3f5f8;color:#18212b;margin:0;padding:16px}.card{max-width:560px;margin:4vh auto;background:white;padding:22px;border:1px solid #d9e0e8;border-radius:14px}label{display:block;font-weight:650;margin:14px 0 6px}input,select,button{box-sizing:border-box;width:100%;padding:12px;border:1px solid #c8d1dc;border-radius:8px;font:inherit}button{margin-top:16px;background:#1458a6;color:white;border:0;font-weight:700}.account{border:1px solid #dce2ea;border-radius:9px;padding:12px;margin:10px 0}.notice{padding:12px;background:#fff8e7;border-left:4px solid #b7791f;margin:14px 0}</style></head><body><main class=\"card\"><h1>Manual payment request</h1><p>Select the access plan, transfer the exact amount to the displayed merchant account, then submit the transaction reference and payer phone number.</p><div class=\"notice\"><strong>Important:</strong> This creates a request for operator review. A transaction reference or screenshot is not proof of settlement. Never enter a wallet PIN or one-time code.</div>")
	for _,channel:=range channels{fmt.Fprint(w,"<div class=\"account\"><strong>",html.EscapeString(channel.Label),"</strong><div>",html.EscapeString(channel.Account),"</div></div>")}
	instructions:=manualPaymentInstructionsFromSettings(values);if instructions!=""{fmt.Fprint(w,"<div class=\"account\"><strong>Merchant instructions</strong><p>",html.EscapeString(instructions),"</p></div>")}
	fmt.Fprint(w,"<form method=\"post\" action=\"/payment/manual/request\"><input type=\"hidden\" name=\"fas_session\" value=\"",html.EscapeString(fasID),"\"><label for=\"plan\">Access plan</label><select id=\"plan\" name=\"plan_id\" required>")
	for _,plan:=range portalPlans{fmt.Fprint(w,"<option value=\"",html.EscapeString(plan.ID),"\" data-channels=\"",html.EscapeString(strings.Join(plan.Channels,",")),"\">",html.EscapeString(plan.Name)," — ",html.EscapeString(plan.Price),"</option>")}
	fmt.Fprint(w,"</select><label for=\"channel\">Payment channel</label><select id=\"channel\" name=\"channel\" required></select><label for=\"reference\">Transaction reference / TrxID</label><input id=\"reference\" name=\"transaction_reference\" maxlength=\"64\" required autocomplete=\"off\"><label for=\"phone\">Payer phone number</label><input id=\"phone\" name=\"payer_phone\" maxlength=\"24\" required inputmode=\"tel\"><button type=\"submit\">Submit payment request</button></form><p>Pending requests expire after 24 hours. You can cancel a request only while its status is pending.</p></main><script>(()=>{const p=document.getElementById('plan'),c=document.getElementById('channel');function u(){const a=(p.options[p.selectedIndex].dataset.channels||'').split(',').filter(Boolean);c.replaceChildren();a.forEach(x=>{const o=document.createElement('option');o.value=x;o.textContent={bkash:'bKash',nagad:'Nagad',rocket:'Rocket'}[x]||x;c.appendChild(o)});}p.addEventListener('change',u);u();})();</script></body></html>")
	_ = client
}

func manualPaymentTrackingPageHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>Track manual payment request</title><style>\nbody{font-family:system-ui,sans-serif;background:#f3f5f8;color:#18212b;margin:0;padding:16px}.card{max-width:540px;margin:5vh auto;background:white;padding:22px;border:1px solid #d9e0e8;border-radius:14px}label{display:block;font-weight:650;margin:14px 0 6px}input,button{box-sizing:border-box;width:100%;padding:12px;border:1px solid #c8d1dc;border-radius:8px;font:inherit}button{margin-top:14px;background:#1458a6;color:white;border:0;font-weight:700}button.secondary{background:#5d6878}.notice{background:#fff8e7;border-left:4px solid #b7791f;padding:12px;margin:14px 0}.status{margin-top:14px;font-weight:650;overflow-wrap:anywhere}\n</style></head><body><main class=\"card\"><h1>Track payment request</h1><p>Enter the request ID and cancellation code shown when you submitted the manual payment request. The code authorizes status access and cancellation while the request is still pending.</p><div class=\"notice\">OpenLink does not automatically verify manual transaction references. A voucher is issued only after an authorized operator independently checks the merchant-side payment.</div><form id=\"track-form\"><label for=\"request-id\">Request ID</label><input id=\"request-id\" required maxlength=\"32\" autocomplete=\"off\"><label for=\"cancel-token\">Cancellation code</label><input id=\"cancel-token\" required autocomplete=\"off\" spellcheck=\"false\"><button type=\"submit\">Check request status</button></form><p id=\"track-status\" class=\"status\" role=\"status\" aria-live=\"polite\">Status has not been checked yet.</p><p id=\"track-note\"></p><p id=\"voucher-code\"></p><button id=\"cancel-request\" class=\"secondary\" type=\"button\" hidden>Cancel pending request</button></main><script>\n(() => {\n const form=document.getElementById('track-form');\n const statusNode=document.getElementById('track-status');\n const note=document.getElementById('track-note');\n const voucher=document.getElementById('voucher-code');\n const cancel=document.getElementById('cancel-request');\n let credentials=null, timer=null;\n async function call(path){\n   const response=await fetch(path,{method:'POST',credentials:'same-origin',cache:'no-store',headers:{'Content-Type':'application/json'},body:JSON.stringify(credentials)});\n   const text=await response.text();let data={};try{data=JSON.parse(text);}catch(_){}\n   if(!response.ok)throw new Error(data.error||'Request failed ('+response.status+')');\n   return data;\n }\n async function refresh(){\n   try{\n     const data=await call('/payment/manual/status');\n     statusNode.textContent='Status: '+data.status;\n     note.textContent=data.review_note||'';\n     voucher.textContent=data.voucher_code?'Voucher code: '+data.voucher_code:'';\n     cancel.hidden=!data.can_cancel;\n     if(['approved','rejected','cancelled','expired'].includes(data.status)){\n       if(timer){clearInterval(timer);timer=null;}\n       return false;\n     }\n     return true;\n   }catch(error){\n     statusNode.textContent=error.message;\n     cancel.hidden=true;\n     return true;\n   }\n }\n form.addEventListener('submit',event=>{\n   event.preventDefault();\n   credentials={request_id:form.elements['request-id'].value.trim(),cancel_token:form.elements['cancel-token'].value.trim()};\n   if(timer){clearInterval(timer);timer=null;}\n   refresh().then(active=>{\n     if(active)timer=setInterval(async()=>{if(!await refresh()){clearInterval(timer);timer=null;}},15000);\n   });\n });\n cancel.addEventListener('click',async()=>{\n   if(!credentials||!window.confirm('Cancel this manual payment request? A cancelled request cannot be approved.'))return;\n   cancel.disabled=true;\n   try{await call('/payment/manual/cancel');await refresh();}\n   catch(error){statusNode.textContent=error.message;cancel.disabled=false;}\n });\n})();\n</script></body></html>")
}
func manualPaymentRequestHandler(w http.ResponseWriter,r *http.Request){
	if r.Method!=http.MethodPost{w.Header().Set("Allow",http.MethodPost);http.Error(w,"Method not allowed",http.StatusMethodNotAllowed);return}
	r.Body=http.MaxBytesReader(w,r.Body,4096)
	if err:=r.ParseForm();err!=nil{http.Error(w,"Invalid manual payment request",http.StatusBadRequest);return}
	fasID:=strings.TrimSpace(r.PostFormValue("fas_session"))
	if fasID==""{http.Error(w,"Reconnect to the captive portal and try again",http.StatusUnauthorized);return}
	_,client,err:=resolveOpenLinkFASSession(fasID,r.RemoteAddr)
	if err!=nil{http.Error(w,"Your captive portal session expired. Reconnect and try again.",http.StatusUnauthorized);return}
	if !allowManualPaymentRequest(client.IP,time.Now()){http.Error(w,"Too many payment requests from this network address. Try again later.",http.StatusTooManyRequests);return}
	request,token,err:=createManualPaymentRequest(r.PostFormValue("plan_id"),r.PostFormValue("channel"),r.PostFormValue("transaction_reference"),r.PostFormValue("payer_phone"),client,time.Now())
	if err!=nil{status:=http.StatusBadRequest;if strings.Contains(err.Error(),"already been submitted"){status=http.StatusConflict}else if strings.Contains(err.Error(),"storage is full"){status=http.StatusServiceUnavailable};http.Error(w,html.EscapeString(err.Error()),status);return}
	idJSON,_:=json.Marshal(request.ID);tokenJSON,_:=json.Marshal(token)
	w.Header().Set("Content-Type","text/html; charset=utf-8");w.Header().Set("Cache-Control","no-store");w.WriteHeader(http.StatusCreated)
	fmt.Fprint(w,"<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>Payment request</title><style>body{font-family:system-ui,sans-serif;background:#f3f5f8;color:#18212b;margin:0;padding:16px}.card{max-width:560px;margin:4vh auto;background:white;padding:22px;border:1px solid #d9e0e8;border-radius:14px}.row{border:1px solid #dce2ea;border-radius:8px;padding:12px;margin:10px 0;overflow-wrap:anywhere}.notice{background:#fff8e7;border-left:4px solid #b7791f;padding:12px}button{width:100%;padding:12px;border:0;border-radius:8px;background:#5d6878;color:white;font:inherit;font-weight:700;margin-top:10px}</style></head><body><main class=\"card\"><h1>Payment request submitted</h1><p>",html.EscapeString(request.PlanName)," — ",html.EscapeString(paymentAmountLabel(request.AmountMinor))," via ",html.EscapeString(manualPaymentChannelLabel(request.Channel)),"</p><div class=\"notice\">Your request is pending operator review. The transaction reference is not proof of settlement. An operator must check the merchant account before approval.</div><div class=\"row\"><strong>Request ID</strong><div>",html.EscapeString(request.ID),"</div></div><div class=\"row\"><strong>Transaction reference</strong><div>",html.EscapeString(request.TransactionReference),"</div></div><div class=\"row\"><strong>Cancellation code</strong><div>",html.EscapeString(token),"</div></div><p id=\"status\">Checking status…</p><p id=\"note\"></p><p id=\"voucher\"></p><p><a href=\"/payment/manual/track\">Track this request later with its request ID and cancellation code</a></p><button id=\"cancel\" type=\"button\">Cancel pending request</button><p>Keep the request ID and cancellation code. The code is shown only on this confirmation page; copy it privately so you can check or cancel the request later.</p></main><script>const requestID=",string(idJSON),",cancelToken=",string(tokenJSON),";const statusNode=document.getElementById('status'),note=document.getElementById('note'),voucher=document.getElementById('voucher'),cancel=document.getElementById('cancel');async function call(path){const r=await fetch(path,{method:'POST',credentials:'same-origin',cache:'no-store',headers:{'Content-Type':'application/json'},body:JSON.stringify({request_id:requestID,cancel_token:cancelToken})});const t=await r.text();let d={};try{d=JSON.parse(t)}catch(e){}if(!r.ok)throw new Error(d.error||'Request failed');return d;}async function refresh(){try{const d=await call('/payment/manual/status');statusNode.textContent='Status: '+d.status;note.textContent=d.review_note||'';voucher.textContent=d.voucher_code?'Voucher code: '+d.voucher_code:'';cancel.disabled=!d.can_cancel;cancel.textContent=d.can_cancel?'Cancel pending request':'Cancellation unavailable';return !['approved','rejected','cancelled','expired'].includes(d.status);}catch(e){statusNode.textContent=e.message;return true;}}cancel.addEventListener('click',async()=>{if(!confirm('Cancel this payment request?'))return;cancel.disabled=true;try{await call('/payment/manual/cancel');await refresh();}catch(e){statusNode.textContent=e.message;cancel.disabled=false;}});refresh().then(active=>{if(active){const timer=setInterval(async()=>{if(!await refresh())clearInterval(timer);},15000);}});</script></body></html>")
}

func decodeManualPaymentCustomerCredentials(w http.ResponseWriter,r *http.Request)(string,string,bool){
	r.Body=http.MaxBytesReader(w,r.Body,2048)
	var payload struct { RequestID string "json:\"request_id\"" ; CancelToken string "json:\"cancel_token\"" }
	decoder:=json.NewDecoder(r.Body);decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&payload);err!=nil||decoder.Decode(&struct{}{})!=io.EOF{http.Error(w,"{\"error\":\"Invalid request body\"}",http.StatusBadRequest);return "","",false}
	return strings.TrimSpace(payload.RequestID),strings.TrimSpace(payload.CancelToken),true
}

func manualPaymentCustomerStatusHandler(w http.ResponseWriter,r *http.Request){
	w.Header().Set("Content-Type","application/json; charset=utf-8");w.Header().Set("Cache-Control","no-store")
	if r.Method!=http.MethodPost{w.Header().Set("Allow",http.MethodPost);http.Error(w,"{\"error\":\"POST required\"}",http.StatusMethodNotAllowed);return}
	id,token,ok:=decodeManualPaymentCustomerCredentials(w,r);if !ok{return}
	request,err:=manualPaymentCustomerRequest(id,token,time.Now())
	if err!=nil{http.Error(w,"{\"error\":\"Manual payment request was not found or credentials are invalid\"}",http.StatusNotFound);return}
	_ = json.NewEncoder(w).Encode(manualPaymentCustomerViewOf(request))
}

func manualPaymentCustomerCancelHandler(w http.ResponseWriter,r *http.Request){
	w.Header().Set("Content-Type","application/json; charset=utf-8");w.Header().Set("Cache-Control","no-store")
	if r.Method!=http.MethodPost{w.Header().Set("Allow",http.MethodPost);http.Error(w,"{\"error\":\"POST required\"}",http.StatusMethodNotAllowed);return}
	id,token,ok:=decodeManualPaymentCustomerCredentials(w,r);if !ok{return}
	request,err:=cancelManualPaymentRequest(id,token,time.Now())
	if err!=nil{http.Error(w,"{\"error\":\"Manual payment request cannot be cancelled\"}",http.StatusConflict);return}
	_ = json.NewEncoder(w).Encode(manualPaymentCustomerViewOf(request))
}


func adminManualPaymentArchiveBackupHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		client, err := loadPaymentBrokerClient()
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"configured": false, "remote_available": false})
			return
		}
		defer zeroPaymentBrokerBytes(client.key)
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		envelope, err := client.fetchManualPaymentArchiveBackup(ctx)
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"configured": true, "remote_available": false})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"configured": true, "remote_available": true,
			"snapshot_id": envelope.SnapshotID, "created_at": envelope.CreatedAt,
			"algorithm": envelope.Algorithm,
		})
	case http.MethodPost:
		if !secureSameOriginAdminRequest(r) {
			http.Error(w, `{"error":"Archive backup controls require same-origin HTTPS"}`, http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2048)
		var payload struct {
			Action string `json:"action"`
			OperatorConfirmed bool `json:"operator_confirmed"`
			SnapshotID string `json:"snapshot_id,omitempty"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&payload) != nil || decoder.Decode(&struct{}{}) != io.EOF {
			http.Error(w, `{"error":"Invalid archive backup request"}`, http.StatusBadRequest)
			return
		}
		switch strings.TrimSpace(payload.Action) {
		case "replicate":
			receipt, err := replicateManualPaymentArchiveBackup(time.Now().UTC())
			if err != nil {
				http.Error(w, `{"error":"Encrypted archive backup could not be replicated"}`, http.StatusBadGateway)
				return
			}
			_ = json.NewEncoder(w).Encode(receipt)
		case "preview_restore", "import_remote":
			commit := strings.TrimSpace(payload.Action) == "import_remote"
			if commit && !payload.OperatorConfirmed {
				http.Error(w, `{"error":"Remote archive restore requires explicit administrator confirmation"}`, http.StatusForbidden)
				return
			}
			result, snapshotID, err := fetchAndImportRemoteManualPaymentArchive(time.Now().UTC(), commit, payload.SnapshotID)
			if err != nil {
				http.Error(w, `{"error":"Remote archive restore failed validation or could not be imported"}`, http.StatusConflict)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"snapshot_id": snapshotID, "committed": commit, "result": result})
		default:
			http.Error(w, `{"error":"Unsupported archive backup action"}`, http.StatusBadRequest)
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

func adminManualPaymentRequestsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		if r.URL.Query().Get("view") == "archive" {
			if r.URL.Query().Get("format") == "export" {
				archive, err := exportManualPaymentArchive(time.Now())
				if err != nil {
					http.Error(w, "{\"error\":\"Manual payment archive export is unavailable\"}", http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "openlink-manual-payment-archive.json"))
				_ = json.NewEncoder(w).Encode(archive)
				return
			}
			archive, err := listManualPaymentArchive(time.Now())
			if err != nil {
				http.Error(w, "{\"error\":\"Manual payment archive is unavailable\"}", http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(archive)
			return
		}
		requests, err := listManualPaymentRequests(time.Now())
		if err != nil {
			http.Error(w, "{\"error\":\"Manual payment requests are unavailable\"}", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(requests)
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, maxManualPaymentArchiveSize + 1024*1024)
		var payload struct {
			Action            string `json:"action"`
			RequestID         string `json:"request_id"`
			ReviewNote        string `json:"review_note"`
			OperatorConfirmed bool   `json:"operator_confirmed"`
			Archive           *manualPaymentArchiveExport `json:"archive,omitempty"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
			http.Error(w, "{\"error\":\"Invalid manual payment review request\"}", http.StatusBadRequest)
			return
		}
		if strings.TrimSpace(payload.Action) == "preview_archive_import" || strings.TrimSpace(payload.Action) == "import_archive" {
			if payload.Archive == nil {
				http.Error(w, `{"error":"Archive import data is required"}`, http.StatusBadRequest)
				return
			}
			commit := strings.TrimSpace(payload.Action) == "import_archive"
			if commit && !payload.OperatorConfirmed {
				http.Error(w, `{"error":"Archive import requires explicit administrator confirmation"}`, http.StatusForbidden)
				return
			}
			result, err := importManualPaymentArchiveImport(time.Now().UTC(), *payload.Archive, commit)
			if err != nil {
				log.Printf("OpenLink manual payment archive import failed: action=%s error=%v", payload.Action, err)
				http.Error(w, `{"error":"Archive import failed validation or could not be saved; no partial import was applied"}`, http.StatusConflict)
				return
			}
			_ = json.NewEncoder(w).Encode(result)
			return
		}
		if strings.TrimSpace(payload.Action) == "archive_completed" {
			result, err := archiveManualPaymentRequests(time.Now(), payload.OperatorConfirmed)
			if err != nil {
				log.Printf("OpenLink manual payment archive failed: error=%v", err)
				http.Error(w, "{\"error\":\"Completed requests could not be archived; retry is safe if the archive save completed\"}", http.StatusConflict)
				return
			}
			_ = json.NewEncoder(w).Encode(result)
			return
		}
		updated, err := reviewManualPaymentRequest(
			strings.TrimSpace(payload.RequestID),
			strings.TrimSpace(payload.Action),
			payload.ReviewNote,
			payload.OperatorConfirmed,
			newNftRuntime(),
		)
		if err != nil {
			log.Printf("OpenLink manual payment review failed: request_id=%s error=%v", payload.RequestID, err)
			http.Error(w, "{\"error\":\"Manual payment request could not be updated; verify the request and retry if approval is pending reconciliation\"}", http.StatusConflict)
			return
		}
		_ = json.NewEncoder(w).Encode(updated)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "{\"error\":\"Method not allowed\"}", http.StatusMethodNotAllowed)
	}
}
