package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func seedVoucherAddSafetyRecords(t *testing.T, records []Voucher) []byte {
	t.Helper()

	dataMutex.Lock()
	vouchersCache = append([]Voucher(nil), records...)
	err := saveVouchersLocked()
	dataMutex.Unlock()
	if err != nil {
		t.Fatalf("save initial voucher records: %v", err)
	}

	data, err := os.ReadFile(voucherDBPath)
	if err != nil {
		t.Fatalf("read initial voucher database: %v", err)
	}
	return data
}

func assertVoucherAddSafetyStateUnchanged(t *testing.T, want []Voucher, before []byte) {
	t.Helper()

	dataMutex.RLock()
	gotCache := append([]Voucher(nil), vouchersCache...)
	dataMutex.RUnlock()

	if !reflect.DeepEqual(gotCache, want) {
		t.Fatalf("voucher cache changed:\n got: %#v\nwant: %#v", gotCache, want)
	}

	after, err := os.ReadFile(voucherDBPath)
	if err != nil {
		t.Fatalf("read voucher database after rejected creation: %v", err)
	}
	if !reflect.DeepEqual(after, before) {
		t.Fatal("voucher database changed after rejected creation")
	}
}

func TestAddVoucherWithQuotaRejectsDuplicateCodeBeforeQuotaChanges(t *testing.T) {
	isolateVoucherDatabase(t)

	original := []Voucher{
		{ID: 7, Code: "ALREADY-USED", Name: "Existing", Duration: 60},
	}
	before := seedVoucherAddSafetyRecords(t, original)

	fake := &nftFakeRunner{}
	_, err := addVoucherWithQuota(
		Voucher{
			Code:      "ALREADY-USED",
			Name:      "Duplicate",
			Duration:  60,
			Price:     1,
			DataLimit: 1,
		},
		newNftRuntimeWithRunner(fake),
		"br-voucher",
	)
	if !errors.Is(err, errVoucherCodeExists) {
		t.Fatalf("got error %v, want duplicate-code error", err)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("NFT runtime called for duplicate voucher: %d calls", len(fake.calls))
	}

	assertVoucherAddSafetyStateUnchanged(t, original, before)
}

func TestGenerateUniqueVoucherCodeRetriesCollision(t *testing.T) {
	isolateVoucherDatabase(t)

	dataMutex.Lock()
	vouchersCache = []Voucher{{ID: 1, Code: "TAKEN"}}

	codes := []string{"TAKEN", "FRESH"}
	calls := 0
	got, err := generateUniqueVoucherCodeLocked(func() (string, error) {
		if calls >= len(codes) {
			return "", errors.New("generator called too many times")
		}
		code := codes[calls]
		calls++
		return code, nil
	})
	dataMutex.Unlock()

	if err != nil {
		t.Fatalf("generate unique code: %v", err)
	}
	if got != "FRESH" {
		t.Fatalf("generated code = %q, want FRESH", got)
	}
	if calls != 2 {
		t.Fatalf("generator called %d times, want 2", calls)
	}
}

func TestGenerateUniqueVoucherCodeStopsAfterRepeatedCollisions(t *testing.T) {
	isolateVoucherDatabase(t)

	dataMutex.Lock()
	vouchersCache = []Voucher{{ID: 1, Code: "TAKEN"}}
	_, err := generateUniqueVoucherCodeLocked(func() (string, error) {
		return "TAKEN", nil
	})
	dataMutex.Unlock()

	if !errors.Is(err, errVoucherCodeGeneration) {
		t.Fatalf("got error %v, want unique-code generation error", err)
	}
}

func TestAddVoucherWithQuotaRejectsInvalidValuesWithoutChangingRecords(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*Voucher)
		wantErr string
	}{
		{
			name: "zero duration",
			mutate: func(v *Voucher) {
				v.Duration = 0
			},
			wantErr: "duration must be greater than zero",
		},
		{
			name: "negative duration",
			mutate: func(v *Voucher) {
				v.Duration = -1
			},
			wantErr: "duration must be greater than zero",
		},
		{
			name: "negative price",
			mutate: func(v *Voucher) {
				v.Price = -1
			},
			wantErr: "price must be a finite non-negative number",
		},
		{
			name: "NaN price",
			mutate: func(v *Voucher) {
				v.Price = math.NaN()
			},
			wantErr: "price must be a finite non-negative number",
		},
		{
			name: "positive infinite price",
			mutate: func(v *Voucher) {
				v.Price = math.Inf(1)
			},
			wantErr: "price must be a finite non-negative number",
		},
		{
			name: "negative infinite price",
			mutate: func(v *Voucher) {
				v.Price = math.Inf(-1)
			},
			wantErr: "price must be a finite non-negative number",
		},
		{
			name: "negative data limit",
			mutate: func(v *Voucher) {
				v.DataLimit = -1
			},
			wantErr: "data limit cannot be negative",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolateVoucherDatabase(t)

			original := []Voucher{
				{ID: 12, Code: "KEEP-ME", Name: "Existing", Duration: 120},
			}
			before := seedVoucherAddSafetyRecords(t, original)

			candidate := Voucher{
				Code:     "NEW-CODE",
				Name:     "New voucher",
				Duration: 60,
				Price:    1,
			}
			tc.mutate(&candidate)

			_, err := addVoucherWithQuota(candidate, &nftRuntime{}, "")
			if err == nil || err.Error() != tc.wantErr {
				t.Fatalf("got error %v, want %q", err, tc.wantErr)
			}

			assertVoucherAddSafetyStateUnchanged(t, original, before)
		})
	}
}

func TestAddVoucherWithQuotaSerializesDuplicateCodes(t *testing.T) {
	isolateVoucherDatabase(t)
	seedVoucherAddSafetyRecords(t, nil)

	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup

	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := addVoucherWithQuota(
				Voucher{Code: "SAME-CODE", Duration: 60},
				&nftRuntime{},
				"",
			)
			results <- err
		}()
	}

	close(start)
	wg.Wait()
	close(results)

	successes := 0
	duplicates := 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, errVoucherCodeExists):
			duplicates++
		default:
			t.Fatalf("unexpected concurrent creation error: %v", err)
		}
	}

	if successes != 1 || duplicates != 1 {
		t.Fatalf(
			"got %d successes and %d duplicate rejections; want one of each",
			successes, duplicates,
		)
	}

	dataMutex.RLock()
	cache := append([]Voucher(nil), vouchersCache...)
	dataMutex.RUnlock()

	if len(cache) != 1 || cache[0].Code != "SAME-CODE" {
		t.Fatalf("unexpected voucher cache: %#v", cache)
	}

	data, err := os.ReadFile(voucherDBPath)
	if err != nil {
		t.Fatalf("read persisted vouchers: %v", err)
	}
	var persisted []Voucher
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatalf("decode persisted vouchers: %v", err)
	}
	if len(persisted) != 1 || persisted[0].Code != "SAME-CODE" {
		t.Fatalf("unexpected persisted vouchers: %#v", persisted)
	}
}

func TestAdminAddHandlerReturnsConflictForDuplicateCode(t *testing.T) {
	isolateVoucherDatabase(t)

	original := []Voucher{
		{ID: 3, Code: "EXISTS", Name: "Existing", Duration: 60},
	}
	before := seedVoucherAddSafetyRecords(t, original)

	req := httptest.NewRequest(
		http.MethodPost,
		"/admin/add",
		strings.NewReader(`{"code":"EXISTS","duration":60}`),
	)
	rec := httptest.NewRecorder()

	adminAddHandler(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf(
			"HTTP status = %d, want %d; response: %s",
			rec.Code, http.StatusConflict, rec.Body.String(),
		)
	}
	assertVoucherAddSafetyStateUnchanged(t, original, before)
}

func TestAdminAddHandlerRejectsInvalidDuration(t *testing.T) {
	isolateVoucherDatabase(t)

	original := []Voucher{
		{ID: 5, Code: "KEEP", Name: "Existing", Duration: 60},
	}
	before := seedVoucherAddSafetyRecords(t, original)

	req := httptest.NewRequest(
		http.MethodPost,
		"/admin/add",
		strings.NewReader(`{"code":"INVALID","duration":0}`),
	)
	rec := httptest.NewRecorder()

	adminAddHandler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf(
			"HTTP status = %d, want %d; response: %s",
			rec.Code, http.StatusBadRequest, rec.Body.String(),
		)
	}
	assertVoucherAddSafetyStateUnchanged(t, original, before)
}

func TestAdminAddHandlerGeneratesCodeAndDefaultName(t *testing.T) {
	isolateVoucherDatabase(t)

	req := httptest.NewRequest(
		http.MethodPost,
		"/admin/add",
		strings.NewReader(`{"duration":60}`),
	)
	rec := httptest.NewRecorder()

	adminAddHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf(
			"HTTP status = %d, want %d; response: %s",
			rec.Code, http.StatusOK, rec.Body.String(),
		)
	}

	var created Voucher
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created voucher: %v", err)
	}
	if len(created.Code) != 8 {
		t.Fatalf("generated code length = %d, want 8", len(created.Code))
	}
	if _, err := hex.DecodeString(created.Code); err != nil {
		t.Fatalf("generated code is not hexadecimal: %q", created.Code)
	}
	if created.Name != created.Code {
		t.Fatalf("default name = %q, want generated code %q", created.Name, created.Code)
	}
}

func TestAddVoucherWithQuotaTrimsCustomCodeBeforeSaving(t *testing.T) {
	isolateVoucherDatabase(t)
	seedVoucherAddSafetyRecords(t, nil)

	created, err := addVoucherWithQuota(
		Voucher{Code: "  TRIMMED-CODE  ", Duration: 60},
		&nftRuntime{},
		"",
	)
	if err != nil {
		t.Fatalf("create voucher with padded code: %v", err)
	}
	if created.Code != "TRIMMED-CODE" {
		t.Fatalf("stored code = %q, want TRIMMED-CODE", created.Code)
	}
	if created.Name != "TRIMMED-CODE" {
		t.Fatalf("default name = %q, want TRIMMED-CODE", created.Name)
	}

	found, err := getVoucherByCode("TRIMMED-CODE")
	if err != nil {
		t.Fatalf("lookup normalized voucher code: %v", err)
	}
	if found.Code != "TRIMMED-CODE" {
		t.Fatalf("lookup returned code %q", found.Code)
	}
}

func TestAddVoucherWithQuotaRejectsPaddedDuplicateCode(t *testing.T) {
	isolateVoucherDatabase(t)

	original := []Voucher{
		{ID: 19, Code: "EXISTING-CODE", Name: "Existing", Duration: 60},
	}
	before := seedVoucherAddSafetyRecords(t, original)

	fake := &nftFakeRunner{}
	_, err := addVoucherWithQuota(
		Voucher{
			Code:      "  EXISTING-CODE  ",
			Name:      "Duplicate",
			Duration:  60,
			DataLimit: 1,
		},
		newNftRuntimeWithRunner(fake),
		"br-voucher",
	)
	if !errors.Is(err, errVoucherCodeExists) {
		t.Fatalf("got error %v, want duplicate-code error", err)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("NFT runtime called for padded duplicate: %d calls", len(fake.calls))
	}

	assertVoucherAddSafetyStateUnchanged(t, original, before)
}

func TestUpdateVoucherWithQuotaTrimsCustomCode(t *testing.T) {
	isolateVoucherDatabase(t)

	original := []Voucher{
		{ID: 41, Code: "EXISTING", Name: "Existing", Duration: 60},
		{ID: 42, Code: "OLD-CODE", Name: "Old name", Duration: 60},
	}
	seedVoucherAddSafetyRecords(t, original)

	updated, err := updateVoucherWithQuota(
		42, "  NEW-CODE \t", "Updated name",
		90, 1, 0, true, nil, "",
	)
	if err != nil {
		t.Fatalf("update voucher with padded code: %v", err)
	}
	if updated.Code != "NEW-CODE" {
		t.Fatalf("updated code = %q, want NEW-CODE", updated.Code)
	}

	found, err := getVoucherByCode("NEW-CODE")
	if err != nil {
		t.Fatalf("lookup normalized updated code: %v", err)
	}
	if found.ID != 42 {
		t.Fatalf("lookup returned voucher ID %d, want 42", found.ID)
	}
}

func TestUpdateVoucherWithQuotaRejectsPaddedDuplicateCode(t *testing.T) {
	isolateVoucherDatabase(t)

	original := []Voucher{
		{ID: 51, Code: "EXISTING-CODE", Name: "Existing", Duration: 60},
		{ID: 52, Code: "OLD-CODE", Name: "Old", Duration: 60},
	}
	before := seedVoucherAddSafetyRecords(t, original)

	_, err := updateVoucherWithQuota(
		52, "  EXISTING-CODE  ", "Changed",
		90, 1, 0, true, nil, "",
	)
	if err == nil || err.Error() != "voucher code already exists" {
		t.Fatalf("got error %v, want duplicate-code error", err)
	}

	assertVoucherAddSafetyStateUnchanged(t, original, before)
}
