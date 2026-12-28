package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/pdc-cheque-register-deposit-scheduler/internal/pdc"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	srv := NewServer(store, ui)
	srv.now = func() time.Time { return time.Date(2026, 12, 20, 11, 0, 0, 0, time.Local) }
	return srv, path
}

func do(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(method, target, reader))
	return rec
}

func cheque(amount, no string) map[string]any {
	return map[string]any{"kind": "cheque", "details": map[string]any{"direction": "received", "jurisdiction": "IN", "party": "A Traders",
		"bank": "Sample Bank", "chequeNo": no, "amount": amount, "chequeDate": "2027-01-10", "account": "CA"}}
}

func TestEntriesHaveNoEditOrDeleteRoute(t *testing.T) {
	srv, _ := newTestServer(t)
	if rec := do(t, srv, http.MethodPost, "/api/events", cheque("50,000", "1")); rec.Code != http.StatusOK {
		t.Fatalf("append: %d %s", rec.Code, rec.Body)
	}
	for _, m := range []string{http.MethodPut, http.MethodDelete, http.MethodPatch} {
		if rec := do(t, srv, m, "/api/events", cheque("1", "1")); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s /api/events = %d", m, rec.Code)
		}
	}
}

func TestAmountsAreParsedStrictlyOnTheServer(t *testing.T) {
	srv, _ := newTestServer(t)
	for _, bad := range []string{"1,00,00", "80,50", "1,5", "45000.505"} {
		rec := do(t, srv, http.MethodPost, "/api/events", cheque(bad, bad))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), bad) {
			t.Errorf("%q: %d %s", bad, rec.Code, rec.Body)
		}
	}
	rec := do(t, srv, http.MethodPost, "/api/events", cheque("1,00,000", "9"))
	var ev pdc.Event
	_ = json.Unmarshal(rec.Body.Bytes(), &ev)
	if ev.Details == nil || ev.Details.Amount != 10000000 {
		t.Fatalf("1,00,000 stored as %+v", ev.Details)
	}
}

func TestDuplicateNeedsAcknowledging(t *testing.T) {
	srv, _ := newTestServer(t)
	do(t, srv, http.MethodPost, "/api/events", cheque("100", "000123"))
	rec := do(t, srv, http.MethodPost, "/api/events", cheque("100", "000 123"))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "E1") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	again := cheque("100", "000 123")
	again["allowDuplicate"] = true
	if rec = do(t, srv, http.MethodPost, "/api/events", again); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestStateCarriesCalendarCoverAndBounces(t *testing.T) {
	srv, path := newTestServer(t)
	do(t, srv, http.MethodPost, "/api/events", map[string]any{"kind": "balance", "account": "CA", "jurisdiction": "IN", "amount": "-1,000", "date": "2026-12-20"})
	is := cheque("5,000", "7")
	is["details"].(map[string]any)["direction"] = "issued"
	do(t, srv, http.MethodPost, "/api/events", is)
	do(t, srv, http.MethodPost, "/api/events", cheque("2,000", "8"))
	if rec := do(t, srv, http.MethodPost, "/api/events", map[string]any{"kind": "bounced", "cheque": "E3", "date": "2026-12-19", "presented": "2026-12-18"}); rec.Code != http.StatusOK {
		t.Fatalf("bounce: %s", rec.Body)
	}
	rec := do(t, srv, http.MethodGet, "/api/state", nil)
	var st stateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.AsOf.String() != "2026-12-20" || len(st.Calendar) != 2 || len(st.Cover) != 1 || st.Cover[0].Verdict != pdc.CoverShort || len(st.Bounces) != 1 {
		t.Fatalf("state: asOf %s cal %d cover %+v bounces %d", st.AsOf, len(st.Calendar), st.Cover, len(st.Bounces))
	}
	if st.Alerts.ShortAccounts != 1 {
		t.Fatalf("alerts %+v", st.Alerts)
	}
	rec = do(t, srv, http.MethodGet, "/api/timeline?cheque=E3", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Send the written demand notice by") {
		t.Fatalf("timeline %d %s", rec.Code, rec.Body)
	}
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), `"kind": "bounced"`) {
		t.Fatal("the bounce was not saved to disk")
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v", info.Mode().Perm())
	}
}

func TestCSVFileNameCarriesNoIdentifiers(t *testing.T) {
	srv, _ := newTestServer(t)
	do(t, srv, http.MethodPost, "/api/events", cheque("100", "000123"))
	rec := do(t, srv, http.MethodGet, "/api/register.csv", nil)
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="pdc-register.csv"` || !strings.Contains(rec.Body.String(), "000123") {
		t.Fatalf("%s\n%s", cd, rec.Body)
	}
}

func TestSettingsRefuseImpossibleFiguresAndUnknownKeys(t *testing.T) {
	srv, _ := newTestServer(t)
	p := pdc.DefaultParams()
	p.INNoticeDays = 0
	if rec := do(t, srv, http.MethodPut, "/api/settings", map[string]any{"settings": pdc.DefaultSettings(), "params": p}); rec.Code != http.StatusBadRequest {
		t.Fatalf("zero days accepted: %d", rec.Code)
	}
	p = pdc.DefaultParams()
	p.Confirmed = map[string]bool{"inNoticeDayz": true}
	if rec := do(t, srv, http.MethodPut, "/api/settings", map[string]any{"settings": pdc.DefaultSettings(), "params": p}); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown key accepted: %d", rec.Code)
	}
}

func TestDamagedDataFilesAreRefused(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"empty":      "",
		"cut off":    `{"version":1,"events":[{"seq":1,"id":"E1","kind":"cheque"`,
		"renumbered": `{"version":1,"events":[{"seq":2,"id":"E2","kind":"balance","account":"CA","jurisdiction":"IN","date":"2026-12-01","presented":""}]}`,
		"orphan":     `{"version":1,"events":[{"seq":1,"id":"E1","kind":"cleared","cheque":"E9","date":"2026-12-01","presented":""}]}`,
	}
	for name, body := range cases {
		path := filepath.Join(dir, strings.ReplaceAll(name, " ", "-")+".json")
		_ = os.WriteFile(path, []byte(body), 0o600)
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s data file opened", name)
		}
	}
}

func TestFailedSaveChangesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := OpenStore(filepath.Join(dir, "register.json"))
	if err != nil {
		t.Fatal(err)
	}
	add := func() error {
		return s.Write(func(r *pdc.Register) error {
			_, err := r.Append(pdc.Event{Kind: pdc.KindBalance, Account: "CA", Jurisdiction: pdc.India, Amount: 1}, time.Now(), false)
			return err
		})
	}
	if err := add(); err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(dir)
	_ = os.WriteFile(dir, nil, 0o600) // the folder is now a file, so every save fails
	if err := add(); err == nil {
		t.Fatal("save into a file-not-folder succeeded")
	}
	n := 0
	s.Read(func(r *pdc.Register) { n = len(r.Events) })
	if n != 1 {
		t.Fatalf("a failed save left %d entries in memory", n)
	}
	if err := s.Write(func(*pdc.Register) error { return errors.New("no") }); err == nil {
		t.Fatal("rejected write reported success")
	}
}

func TestForeignOriginCannotAppend(t *testing.T) {
	srv, _ := newTestServer(t)
	do(t, srv, http.MethodPost, "/api/events", cheque("50,000", "1"))
	body := `{"kind":"void","target":"E1","reason":"forged"}`
	req := httptest.NewRequest(http.MethodPost, "/api/events", strings.NewReader(body))
	req.Header.Set("Origin", "http://evil.example")
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("a cross-site void answered %d %s", rec.Code, rec.Body)
	}
	srv.store.Read(func(r *pdc.Register) {
		if len(r.Events) != 1 {
			t.Errorf("a cross-site request added an entry: %d entries", len(r.Events))
		}
	})
	// The page itself (same origin) still writes.
	req = httptest.NewRequest(http.MethodPost, "/api/events", strings.NewReader(body))
	req.Header.Set("Origin", "http://"+req.Host)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("a same-origin void answered %d %s", rec.Code, rec.Body)
	}
}
