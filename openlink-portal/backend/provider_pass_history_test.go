package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProviderPassClaimAndRenewalAreRecordedWithoutDeviceIdentity(t *testing.T) {
	dir := t.TempDir()
	oldClaimsPath := providerPassClaimsPath
	oldHistoryPath := providerPassHistoryPath
	dataMutex.Lock()
	oldClaims := providerPassClaimsCache
	providerPassClaimsCache = nil
	dataMutex.Unlock()
	providerPassClaimsPath = filepath.Join(dir, "claims.json")
	providerPassHistoryPath = filepath.Join(dir, "history.jsonl")
	t.Cleanup(func() {
		dataMutex.Lock()
		providerPassClaimsCache = oldClaims
		dataMutex.Unlock()
		providerPassClaimsPath = oldClaimsPath
		providerPassHistoryPath = oldHistoryPath
	})

	deviceHash := strings.Repeat("a", 64)
	start := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	authorize := func() (AccessQuotaClaim, error) {
		return AccessQuotaClaim{}, nil
	}
	if err := claimProviderPassWithAccessQuota(deviceHash, "interval:1:minutes", start, authorize); err != nil {
		t.Fatalf("initial claim: %v", err)
	}
	if err := claimProviderPassWithAccessQuota(deviceHash, "interval:1:minutes", start.Add(2*time.Minute), authorize); err != nil {
		t.Fatalf("renewal: %v", err)
	}

	events, err := readProviderPassHistory(20)
	if err != nil {
		t.Fatalf("read Provider Pass history: %v", err)
	}
	if len(events) != 2 || events[0].Action != "renewed" || events[1].Action != "claimed" {
		t.Fatalf("unexpected claim history: %#v", events)
	}
	if events[0].ClaimNumber != 2 || events[1].ClaimNumber != 1 {
		t.Fatalf("claim sequence numbers are incorrect: %#v", events)
	}
	raw, err := os.ReadFile(providerPassHistoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), deviceHash) || strings.Contains(string(raw), "session_token") {
		t.Fatal("Provider Pass history exposed a browser hash or session binding")
	}
	info, err := os.Stat(providerPassHistoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("history permissions = %04o, want 0600", info.Mode().Perm())
	}
}

func TestProviderPassHistoryAppendRecoversMissingFinalNewline(t *testing.T) {
	oldPath := providerPassHistoryPath
	providerPassHistoryPath = filepath.Join(t.TempDir(), "history.jsonl")
	t.Cleanup(func() { providerPassHistoryPath = oldPath })

	dataMutex.Lock()
	firstErr := appendProviderPassHistoryLocked("claimed", "once", ProviderPassClaim{
		ClaimedAt:  time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC),
		ClaimCount: 1,
	})
	dataMutex.Unlock()
	if firstErr != nil {
		t.Fatalf("write first history event: %v", firstErr)
	}
	info, err := os.Stat(providerPassHistoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(providerPassHistoryPath, info.Size()-1); err != nil {
		t.Fatalf("remove final line delimiter: %v", err)
	}

	dataMutex.Lock()
	secondErr := appendProviderPassHistoryLocked("renewed", "once", ProviderPassClaim{
		ClaimedAt:  time.Date(2026, 12, 4, 12, 2, 0, 0, time.UTC),
		ClaimCount: 2,
	})
	dataMutex.Unlock()
	if secondErr != nil {
		t.Fatalf("append after unterminated history record: %v", secondErr)
	}
	events, err := readProviderPassHistory(10)
	if err != nil {
		t.Fatalf("read recovered Provider Pass history: %v", err)
	}
	if len(events) != 2 || events[0].Action != "renewed" || events[1].Action != "claimed" {
		t.Fatalf("unterminated history record merged with next event: %#v", events)
	}
}

func TestProviderPassHistoryReadsBoundedTail(t *testing.T) {
	oldPath := providerPassHistoryPath
	providerPassHistoryPath = filepath.Join(t.TempDir(), "history.jsonl")
	t.Cleanup(func() { providerPassHistoryPath = oldPath })
	file, err := os.Create(providerPassHistoryPath)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 900; i++ {
		event := map[string]interface{}{
			"schema_version": 1, "event_id": fmt.Sprintf("%032x", i),
			"timestamp": time.Date(2026, 12, 4, 12, 0, i%60, 0, time.UTC),
			"action":    "renewed", "claim_number": i, "renewal_policy": "once",
			"duration_minutes": 5, "data_limit_mb": 0, "padding": strings.Repeat("x", 360),
		}
		line, marshalErr := json.Marshal(event)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		if _, err := file.Write(append(line, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(providerPassHistoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() <= 256*1024 {
		t.Fatalf("history is only %d bytes; expected >256 KiB", info.Size())
	}
	events, err := readProviderPassHistory(3)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[0].ClaimNumber != 900 || events[1].ClaimNumber != 899 || events[2].ClaimNumber != 898 {
		t.Fatalf("bounded history returned wrong newest records: %#v", events)
	}
}

func TestProviderPassHistoryExportValidatesAndStreamsJSONL(t *testing.T) {
	oldPath := providerPassHistoryPath
	providerPassHistoryPath = filepath.Join(t.TempDir(), "history.jsonl")
	t.Cleanup(func() { providerPassHistoryPath = oldPath })
	dataMutex.Lock()
	err := appendProviderPassHistoryLocked("claimed", "once", ProviderPassClaim{
		ClaimedAt: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC), ClaimCount: 1,
	})
	dataMutex.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/admin/provider-pass/history/export", nil)
	rec := httptest.NewRecorder()
	adminProviderPassHistoryExportHandler(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/x-ndjson" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "openlink-provider-pass-history.jsonl") ||
		!strings.Contains(rec.Body.String(), "\"claim_number\":1") {
		t.Fatalf("history export failed: status=%d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	if err := os.WriteFile(providerPassHistoryPath, []byte("{broken}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	badReq := httptest.NewRequest(http.MethodGet, "/admin/provider-pass/history/export", nil)
	badRec := httptest.NewRecorder()
	adminProviderPassHistoryExportHandler(badRec, badReq)
	if badRec.Code != http.StatusConflict {
		t.Fatalf("corrupt history export status = %d, want 409", badRec.Code)
	}
}

func TestProviderPassHistoryExportRejectsOversizedFile(t *testing.T) {
	oldPath := providerPassHistoryPath
	providerPassHistoryPath = filepath.Join(t.TempDir(), "history.jsonl")
	t.Cleanup(func() { providerPassHistoryPath = oldPath })
	if err := os.WriteFile(providerPassHistoryPath, make([]byte, 16*1024*1024+1), 0600); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/admin/provider-pass/history/export", nil)
	rec := httptest.NewRecorder()
	adminProviderPassHistoryExportHandler(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized export status = %d, want 413", rec.Code)
	}
}

func TestProviderPassHistoryHandlerIsReadOnlyAndBounded(t *testing.T) {
	oldHistoryPath := providerPassHistoryPath
	providerPassHistoryPath = filepath.Join(t.TempDir(), "history.jsonl")
	t.Cleanup(func() { providerPassHistoryPath = oldHistoryPath })
	dataMutex.Lock()
	err := appendProviderPassHistoryLocked("claimed", "once", ProviderPassClaim{
		ClaimedAt:  time.Now().UTC(),
		ClaimCount: 1,
	})
	dataMutex.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/admin/provider-pass/history?limit=1", nil)
	rec := httptest.NewRecorder()
	adminProviderPassHistoryHandler(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "claimed") {
		t.Fatalf("history response: %d %s", rec.Code, rec.Body.String())
	}
	bad := httptest.NewRequest(http.MethodGet, "/admin/provider-pass/history?limit=201", nil)
	badRec := httptest.NewRecorder()
	adminProviderPassHistoryHandler(badRec, bad)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid limit status = %d, want 400", badRec.Code)
	}
}


func TestProviderPassHistoryHashChainDetectsTampering(t *testing.T) {
	oldPath := providerPassHistoryPath
	providerPassHistoryPath = filepath.Join(t.TempDir(), "history.jsonl")
	t.Cleanup(func() { providerPassHistoryPath = oldPath })

	for i, action := range []string{"claimed", "renewed"} {
		dataMutex.Lock()
		err := appendProviderPassHistoryLocked(action, "once", ProviderPassClaim{
			ClaimedAt: time.Date(2026, 12, 4, 12, i, 0, 0, time.UTC), ClaimCount: i + 1,
		})
		dataMutex.Unlock()
		if err != nil {
			t.Fatalf("append %s: %v", action, err)
		}
	}
	if err := verifyProviderPassHistoryLedger(); err != nil {
		t.Fatalf("valid Provider Pass hash chain failed verification: %v", err)
	}

	raw, err := os.ReadFile(providerPassHistoryPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d history lines, want 2", len(lines))
	}
	var second map[string]interface{}
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatal(err)
	}
	second["data_limit_mb"] = float64(99)
	tampered, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(providerPassHistoryPath, append(append([]byte(lines[0]+"\n"), tampered...), '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyProviderPassHistoryLedger(); err == nil {
		t.Fatal("tampered Provider Pass history unexpectedly verified")
	}
}

func TestProviderPassHistoryLegacyPrefixCanBeExtended(t *testing.T) {
	oldPath := providerPassHistoryPath
	providerPassHistoryPath = filepath.Join(t.TempDir(), "history.jsonl")
	t.Cleanup(func() { providerPassHistoryPath = oldPath })

	legacy := "{\"schema_version\":1,\"event_id\":\"11111111111111111111111111111111\",\"timestamp\":\"2026-01-01T00:00:00Z\",\"action\":\"claimed\",\"claim_number\":1,\"renewal_policy\":\"once\",\"duration_minutes\":5,\"data_limit_mb\":0}"
	if err := os.WriteFile(providerPassHistoryPath, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	dataMutex.Lock()
	err := appendProviderPassHistoryLocked("renewed", "once", ProviderPassClaim{
		ClaimedAt: time.Date(2026, 1, 1, 0, 2, 0, 0, time.UTC), ClaimCount: 2,
	})
	dataMutex.Unlock()
	if err != nil {
		t.Fatalf("append after legacy prefix: %v", err)
	}
	if err := verifyProviderPassHistoryLedger(); err != nil {
		t.Fatalf("legacy prefix plus v2 chain failed verification: %v", err)
	}
	raw, err := os.ReadFile(providerPassHistoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(raw), legacy+"\n") {
		t.Fatal("append did not delimit the unterminated legacy JSON record")
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	var event providerPassHistoryEvent
	if err := json.Unmarshal([]byte(lines[1]), &event); err != nil {
		t.Fatal(err)
	}
	if event.SchemaVersion != providerPassHistorySchemaVersion ||
		event.PreviousHash != providerPassHistoryLineHash([]byte(lines[0])) {
		t.Fatal("new Provider Pass event did not anchor to the exact legacy record")
	}
}

func TestProviderPassHistoryVerifyHandlerIsReadOnly(t *testing.T) {
	oldPath := providerPassHistoryPath
	providerPassHistoryPath = filepath.Join(t.TempDir(), "history.jsonl")
	t.Cleanup(func() { providerPassHistoryPath = oldPath })
	dataMutex.Lock()
	err := appendProviderPassHistoryLocked("claimed", "once", ProviderPassClaim{
		ClaimedAt: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC), ClaimCount: 1,
	})
	dataMutex.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/admin/provider-pass/history/verify", nil)
	rec := httptest.NewRecorder()
	adminProviderPassHistoryVerifyHandler(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "verified") {
		t.Fatalf("verify response: %d %s", rec.Code, rec.Body.String())
	}

	if err := os.WriteFile(providerPassHistoryPath, []byte("{broken}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	badReq := httptest.NewRequest(http.MethodGet, "/admin/provider-pass/history/verify", nil)
	badRec := httptest.NewRecorder()
	adminProviderPassHistoryVerifyHandler(badRec, badReq)
	if badRec.Code != http.StatusConflict {
		t.Fatalf("corrupt verify status = %d, want 409", badRec.Code)
	}
}
