package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/digimb-digital-measurement-book/internal/mb"
)

func newTestServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "book.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html>")}}
	return NewServer(store, ui), store
}

func do(t *testing.T, s *Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func mustDo(t *testing.T, s *Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := do(t, s, method, target, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s %s = %d: %s", method, target, rec.Code, rec.Body.String())
	}
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

// seedWork puts a small job and two items into the book.
func seedWork(t *testing.T, s *Server) {
	t.Helper()
	mustDo(t, s, "PUT", "/api/work", `{"name":"Approach road, Ward 7","agreementNo":"EE/W7/2026-27/14","department":"PWD (R&B) Division II","mbNo":"MB-118","recordedBy":"JE (Works)"}`)
	mustDo(t, s, "POST", "/api/item", `{"code":"1.1","description":"Earthwork in excavation","unit":"cum"}`)
	mustDo(t, s, "POST", "/api/item", `{"code":"3.1","description":"Cement plaster 12 mm","unit":"sqm"}`)
}

// The absence of an edit path and a delete path is the product, so it is
// tested as one.
func TestThereIsNoEditPathAndNoDeletePath(t *testing.T) {
	s, _ := newTestServer(t)
	seedWork(t, s)
	mustDo(t, s, "POST", "/api/entry", `{"kind":"measurement","itemCode":"1.1","nos":"1","l":"10.000","b":"1.200","d":"1.500","measuredOn":"2026-03-04","location":"Ch. 0 to 10"}`)

	for _, attempt := range []struct{ method, target, body string }{
		{"PUT", "/api/entry", `{"seq":1,"nos":"2"}`},
		{"PATCH", "/api/entry", `{"seq":1,"nos":"2"}`},
		{"DELETE", "/api/entry", ""},
		{"DELETE", "/api/entry?seq=1", ""},
		{"POST", "/api/entry/1", `{"nos":"2"}`},
		{"DELETE", "/api/book", ""},
		{"DELETE", "/api/seal?page=1", ""},
	} {
		t.Run(attempt.method+" "+attempt.target, func(t *testing.T) {
			rec := do(t, s, attempt.method, attempt.target, attempt.body)
			if rec.Code == http.StatusOK {
				t.Fatalf("%s %s was accepted: %s", attempt.method, attempt.target, rec.Body.String())
			}
		})
	}

	// And the record is still exactly as it was written.
	book := decode[bookResponse](t, mustDo(t, s, "GET", "/api/book", ""))
	if len(book.Records) != 1 || book.Records[0].QuantityText != "18.000000" {
		t.Fatalf("the book now reads %+v", book.Records)
	}
}

func TestRecordingAndAbstractingThroughTheAPI(t *testing.T) {
	s, _ := newTestServer(t)
	seedWork(t, s)

	mustDo(t, s, "POST", "/api/entry", `{"kind":"measurement","itemCode":"1.1","nos":"1","l":"10.000","b":"1.200","d":"1.500","measuredOn":"2026-03-04","location":"Ch. 0 to 10, LHS"}`)
	mustDo(t, s, "POST", "/api/entry", `{"kind":"deduction","itemCode":"1.1","nos":"1","l":"2.000","b":"1.200","d":"0.500","measuredOn":"2026-03-04","location":"Rock pocket","remark":"existing rock"}`)
	mustDo(t, s, "POST", "/api/seal", `{"page":1}`)

	abstract := decode[mb.Abstract](t, mustDo(t, s, "GET", "/api/abstract", ""))
	var row mb.Row
	for _, candidate := range abstract.Rows {
		if candidate.Item.Code == "1.1" {
			row = candidate
		}
		if candidate.Item.Code == "3.1" && candidate.Recorded {
			t.Fatal("an item with nothing measured against it reads as measured")
		}
	}
	if row.Quantity != "16.800000" || row.Billing != "16.80" {
		t.Fatalf("quantity = %q (%q), want 16.800000 (16.80)", row.Quantity, row.Billing)
	}
	if len(row.Trace) != 2 {
		t.Fatalf("the abstract row carries %d trace lines, want 2", len(row.Trace))
	}

	// The seal closed page 1, so the next entry opens page 2.
	entry := decode[entryResponse](t, mustDo(t, s, "POST", "/api/entry", `{"kind":"measurement","itemCode":"3.1","nos":"1","l":"4.000","b":"2.700","measuredOn":"2026-03-05","location":"Room 4"}`))
	if entry.Record.Page != 2 || entry.Record.Entry != 1 {
		t.Fatalf("the next entry landed on page %d entry %d, want page 2 entry 1", entry.Record.Page, entry.Record.Entry)
	}

	// And nothing more can go on page 1.
	if rec := do(t, s, "POST", "/api/entry", `{"kind":"measurement","page":1,"itemCode":"3.1","nos":"1","l":"1.000","b":"1.000","measuredOn":"2026-03-05"}`); rec.Code == http.StatusOK {
		t.Fatal("a sealed page accepted another entry through the API")
	}
}

func TestVerifyEndpointReportsATamperedFile(t *testing.T) {
	s, store := newTestServer(t)
	seedWork(t, s)
	mustDo(t, s, "POST", "/api/entry", `{"kind":"measurement","itemCode":"1.1","nos":"1","l":"10.000","b":"1.200","d":"1.500","measuredOn":"2026-03-04"}`)

	result := decode[mb.Verification](t, mustDo(t, s, "GET", "/api/verify", ""))
	if !result.OK || result.Records != 1 {
		t.Fatalf("a fresh book does not verify: %+v", result)
	}
	if result.Unprotected == "" {
		t.Fatal("the verification does not state what the chain cannot see")
	}

	// Edit the file on disk, the way somebody with the file would, and reopen.
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	edited := strings.Replace(string(raw), `"dmm": 1500`, `"dmm": 2500`, 1)
	if edited == string(raw) {
		t.Fatalf("the data file does not hold the depth as expected:\n%s", raw)
	}
	if err := os.WriteFile(store.Path(), []byte(edited), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	reopened, err := OpenStore(store.Path())
	if err != nil {
		t.Fatalf("OpenStore after the edit: %v", err)
	}
	server := NewServer(reopened, fstest.MapFS{})

	result = decode[mb.Verification](t, mustDo(t, server, "GET", "/api/verify", ""))
	if result.OK {
		t.Fatal("the verify endpoint passed an edited file")
	}
	if result.Problems[0].Seq != 1 || result.Problems[0].What != "content" {
		t.Fatalf("the verify endpoint reports %+v, want a content fault at record 1", result.Problems[0])
	}

	// The state the interface loads says so too, at the top of the page.
	state := decode[stateResponse](t, mustDo(t, server, "GET", "/api/state", ""))
	if state.Verified || len(state.Problems) == 0 {
		t.Fatal("the interface would open an edited book without saying so")
	}
}

func TestStateCarriesTheSentencesThatMustBeOnScreen(t *testing.T) {
	s, _ := newTestServer(t)
	state := decode[stateResponse](t, mustDo(t, s, "GET", "/api/state", ""))
	for name, value := range map[string]string{
		"the layout notice":         state.LayoutNotice,
		"the unprotected notice":    state.Unprotected,
		"the abstract note":         state.AbstractNote,
		"the no-measurement phrase": state.NoMeasurement,
	} {
		if strings.TrimSpace(value) == "" {
			t.Fatalf("%s is missing from the state the interface loads", name)
		}
	}
	if !strings.Contains(state.LayoutNotice, "not a prescribed departmental form") {
		t.Fatalf("the layout notice does not disclaim the form: %q", state.LayoutNotice)
	}
	if state.DimensionDecimals != 3 || state.QuantityDecimals != 6 || state.BillingDecimals != 2 {
		t.Fatalf("the recording precision is not stated: %+v", state)
	}
	if state.CurrentPage != 1 || state.Records != 0 {
		t.Fatalf("an empty book opens as %+v", state)
	}
}

func TestTraceOfAnUnknownItemIsAMissNotAnEmptyRow(t *testing.T) {
	s, _ := newTestServer(t)
	seedWork(t, s)
	rec := do(t, s, "GET", "/api/trace?item=9.9", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /api/trace?item=9.9 = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "not in this book") {
		t.Fatalf("the miss does not say so: %s", rec.Body.String())
	}
}

func TestExportsComeBackAsCSVWithTheNotice(t *testing.T) {
	s, _ := newTestServer(t)
	seedWork(t, s)
	mustDo(t, s, "POST", "/api/entry", `{"kind":"measurement","itemCode":"1.1","nos":"4","l":"1.500","b":"1.500","d":"0.300","measuredOn":"2026-03-04"}`)

	for _, path := range []string{"/api/measurement-book.csv", "/api/abstract.csv", "/api/ra-quantities.csv", "/api/trace.csv"} {
		t.Run(path, func(t *testing.T) {
			rec := mustDo(t, s, "GET", path, "")
			if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
				t.Fatalf("Content-Type = %q", got)
			}
			if !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
				t.Fatalf("Content-Disposition = %q", rec.Header().Get("Content-Disposition"))
			}
			if !strings.Contains(rec.Body.String(), "not a prescribed departmental form") {
				t.Fatal("the export does not carry the layout notice")
			}
		})
	}
}

func TestBadInputIsRefusedWithAReason(t *testing.T) {
	s, _ := newTestServer(t)
	seedWork(t, s)
	cases := []struct {
		name  string
		body  string
		errIs string
	}{
		{"four decimal places", `{"kind":"measurement","itemCode":"1.1","nos":"1","l":"10.0001","b":"1.200","d":"1.500","measuredOn":"2026-03-04"}`, "decimal places"},
		{"a zero depth", `{"kind":"measurement","itemCode":"1.1","nos":"1","l":"10.000","b":"1.200","d":"0","measuredOn":"2026-03-04"}`, "is zero"},
		{"depth on an area item", `{"kind":"measurement","itemCode":"3.1","nos":"1","l":"10.000","b":"1.200","d":"0.100","measuredOn":"2026-03-04"}`, "leave it blank"},
		{"no measurement date", `{"kind":"measurement","itemCode":"1.1","nos":"1","l":"10.000","b":"1.200","d":"1.500"}`, "the date the work was measured"},
		{"an unknown item", `{"kind":"measurement","itemCode":"9.9","nos":"1","l":"10.000","b":"1.200","d":"1.500","measuredOn":"2026-03-04"}`, "not in this book"},
		{"a field the API does not have", `{"kind":"measurement","itemCode":"1.1","quantity":"18"}`, "could not read the request"},
		{"sealing a page with nothing on it", `{"page":9}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := "/api/entry"
			if strings.HasPrefix(tc.name, "sealing") {
				target = "/api/seal"
			}
			rec := do(t, s, "POST", target, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("POST %s = %d, want 400: %s", target, rec.Code, rec.Body.String())
			}
			if tc.errIs != "" && !strings.Contains(rec.Body.String(), tc.errIs) {
				t.Fatalf("the refusal reads %s, want it to mention %q", rec.Body.String(), tc.errIs)
			}
		})
	}
}

// A unit cannot be changed once anything has been measured against the item,
// and the API refuses the attempt rather than quietly ignoring the field.
func TestAmendingAnItemCannotChangeItsUnit(t *testing.T) {
	s, _ := newTestServer(t)
	seedWork(t, s)
	mustDo(t, s, "POST", "/api/entry", `{"kind":"measurement","itemCode":"1.1","nos":"1","l":"10.000","b":"1.200","d":"1.500","measuredOn":"2026-03-04"}`)

	if rec := do(t, s, "PUT", "/api/item", `{"code":"1.1","description":"Earthwork, all soils","unit":"sqm"}`); rec.Code == http.StatusOK {
		t.Fatal("the unit was changed")
	}
	mustDo(t, s, "PUT", "/api/item", `{"code":"1.1","description":"Earthwork, all soils"}`)
	if rec := do(t, s, "DELETE", "/api/item?code=1.1", ""); rec.Code == http.StatusOK {
		t.Fatal("an item with measurements against it was removed")
	}
	mustDo(t, s, "DELETE", "/api/item?code=3.1", "")
}
