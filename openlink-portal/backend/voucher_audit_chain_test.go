package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestVoucherAuditHashChainAndTamperDetection(t *testing.T) {
	oldPath := voucherAuditPath
	t.Cleanup(func() { voucherAuditPath = oldPath })
	voucherAuditPath = t.TempDir() + "/history.jsonl"
	dataMutex.Lock()
	if err := appendVoucherAuditLocked("created", Voucher{ID: 1, Code: "NOT-LOGGED", Duration: 30}, nil); err != nil {
		dataMutex.Unlock()
		t.Fatalf("append first event: %v", err)
	}
	previous := Voucher{ID: 1, Name: "before", Duration: 30}
	if err := appendVoucherAuditLocked("updated", Voucher{ID: 1, Name: "after", Duration: 60}, &previous); err != nil {
		dataMutex.Unlock()
		t.Fatalf("append second event: %v", err)
	}
	dataMutex.Unlock()

	if err := verifyVoucherAuditLedger(); err != nil {
		t.Fatalf("valid chain did not verify: %v", err)
	}
	raw, err := os.ReadFile(voucherAuditPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d audit lines, want 2", len(lines))
	}
	var event voucherAuditEvent
	if err := json.Unmarshal([]byte(lines[1]), &event); err != nil {
		t.Fatal(err)
	}
	if event.SchemaVersion != voucherAuditSchemaVersion || len(event.EventID) != 32 ||
		len(event.PreviousHash) != 64 || len(event.Hash) != 64 {
		t.Fatalf("new event is missing integrity metadata: %#v", event)
	}
	if event.PreviousHash != auditLineHash([]byte(lines[0])) {
		t.Fatal("second event does not link to the first raw ledger record")
	}

	tampered := strings.Replace(string(raw), "before", "altered", 1)
	if tampered == string(raw) {
		t.Fatal("test fixture did not contain expected value")
	}
	if err := os.WriteFile(voucherAuditPath, []byte(tampered), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyVoucherAuditLedger(); err == nil {
		t.Fatal("tampered hash chain unexpectedly verified")
	}
}

func TestVoucherAuditLegacyPrefixCanBeExtended(t *testing.T) {
	oldPath := voucherAuditPath
	t.Cleanup(func() { voucherAuditPath = oldPath })
	voucherAuditPath = t.TempDir() + "/history.jsonl"
	legacy := `{"timestamp":"2026-01-01T00:00:00Z","action":"created","voucher_id":7,"after":{"duration_minutes":30}}`
	if err := os.WriteFile(voucherAuditPath, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	dataMutex.Lock()
	err := appendVoucherAuditLocked("updated", Voucher{ID: 7, Duration: 60}, &Voucher{ID: 7, Duration: 30})
	dataMutex.Unlock()
	if err != nil {
		t.Fatalf("append after legacy prefix: %v", err)
	}
	if err := verifyVoucherAuditLedger(); err != nil {
		t.Fatalf("legacy prefix plus new chain did not verify: %v", err)
	}
	raw, err := os.ReadFile(voucherAuditPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(raw), legacy+"\n") {
		t.Fatal("append did not insert a delimiter after the legacy JSON record")
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	var event voucherAuditEvent
	if err := json.Unmarshal([]byte(lines[1]), &event); err != nil {
		t.Fatal(err)
	}
	if event.PreviousHash != auditLineHash([]byte(lines[0])) {
		t.Fatal("new chain did not anchor to the exact legacy line")
	}
}

type failingVoucherAuditWriter struct {
	data      []byte
	failAfter int
}

func (w *failingVoucherAuditWriter) Write(p []byte) (int, error) {
	remaining := w.failAfter - len(w.data)
	if remaining <= 0 {
		return 0, errors.New("simulated storage write failure")
	}
	if len(p) > remaining {
		w.data = append(w.data, p[:remaining]...)
		return remaining, errors.New("simulated storage write failure")
	}
	w.data = append(w.data, p...)
	return len(p), nil
}

type shortVoucherAuditWriter struct {
	buffer   *bytes.Buffer
	maxWrite int
}

func (w *shortVoucherAuditWriter) Write(p []byte) (int, error) {
	if len(p) > w.maxWrite {
		p = p[:w.maxWrite]
	}
	return w.buffer.Write(p)
}

func TestVoucherAuditPartialWriteRollsBack(t *testing.T) {
	original := []byte("existing-ledger-record\n")
	writer := &failingVoucherAuditWriter{
		data:      append([]byte(nil), original...),
		failAfter: len(original) + 5,
	}
	err := writeVoucherAuditRecord(writer, []byte("new-record\n"), func() error {
		writer.data = append([]byte(nil), original...)
		return nil
	})
	if err == nil {
		t.Fatal("partial write unexpectedly succeeded")
	}
	if string(writer.data) != string(original) {
		t.Fatalf("rollback left partial bytes in the ledger: %q", writer.data)
	}
}

func TestVoucherAuditWriteRetriesShortWrites(t *testing.T) {
	var output bytes.Buffer
	writer := &shortVoucherAuditWriter{buffer: &output, maxWrite: 2}
	want := []byte("complete-record\n")
	if err := writeVoucherAuditRecord(writer, want, func() error {
		return errors.New("unexpected rollback")
	}); err != nil {
		t.Fatalf("write short chunks: %v", err)
	}
	if !bytes.Equal(output.Bytes(), want) {
		t.Fatalf("got %q, want %q", output.Bytes(), want)
	}
}

func TestVoucherAuditExportRequiresValidLedger(t *testing.T) {
	voucherAuditPath = t.TempDir() + "/history.jsonl"
	dataMutex.Lock()
	err := appendVoucherAuditLocked("created", Voucher{ID: 9, Duration: 15}, nil)
	dataMutex.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/admin/audit/export", nil)
	rec := httptest.NewRecorder()
	adminVoucherAuditExportHandler(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/x-ndjson" {
		t.Fatalf("export response: status=%d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"schema_version":2`) {
		t.Fatal("export omitted versioned event data")
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "openlink-voucher-history.jsonl") {
		t.Fatal("export did not set a download filename")
	}

	if err := os.WriteFile(voucherAuditPath, []byte("{broken}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	badReq := httptest.NewRequest(http.MethodGet, "/admin/audit/export", nil)
	badRec := httptest.NewRecorder()
	adminVoucherAuditExportHandler(badRec, badReq)
	if badRec.Code != http.StatusConflict {
		t.Fatalf("corrupt export status = %d, want 409", badRec.Code)
	}
}

func TestVoucherAuditVerifyHandlerIsReadOnly(t *testing.T) {
	voucherAuditPath = t.TempDir() + "/history.jsonl"
	dataMutex.Lock()
	err := appendVoucherAuditLocked("created", Voucher{ID: 10, Duration: 10}, nil)
	dataMutex.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/admin/audit/verify", nil)
	rec := httptest.NewRecorder()
	adminVoucherAuditVerifyHandler(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "verified") {
		t.Fatalf("verify response: %d %s", rec.Code, rec.Body.String())
	}
	post := httptest.NewRequest(http.MethodPost, "/admin/audit/verify", nil)
	postRec := httptest.NewRecorder()
	adminVoucherAuditVerifyHandler(postRec, post)
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST verify status = %d, want 405", postRec.Code)
	}
	_ = time.UTC
}
