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

	"github.com/sreenivas-sadhu-prabhakara/export-fx-margin-realization-planner/internal/fx"
)

func newTestServer(t *testing.T) (*Server, *Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	return NewServer(store, ui), store, path
}

func do(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(method, target, reader))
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

func TestPlanThroughTheAPI(t *testing.T) {
	srv, _, _ := newTestServer(t)
	rec := do(t, srv, http.MethodPost, "/api/plan", planRequest{
		Invoice: "usd", Price: "10,000", HomeCost: "8,10,000", ForeignCost: "500",
		Cover: "6,000", Forward: "86", From: "80", To: "88", Step: "0.5",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body)
	}
	p := decode[fx.Plan](t, rec)
	if p.Home != "INR" || p.Unhedged.Rate != "85.2632" || p.Hedged.Rate != "84.0000" || len(p.Rows) != 17 {
		t.Errorf("plan %+v", p)
	}
	if p.Rows[6].Rate != "83.0000" || p.Rows[6].Text.Margin != "−21,500.00" {
		t.Errorf("row 83: %+v", p.Rows[6])
	}
	// A decimal comma is refused and the message names the box.
	rec = do(t, srv, http.MethodPost, "/api/plan", planRequest{Invoice: "USD", Price: "10,5", From: "80", To: "88", Step: "1"})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Price") {
		t.Errorf("decimal comma: %d %s", rec.Code, rec.Body)
	}
}

func TestShipmentLifecycleAndRestart(t *testing.T) {
	srv, _, path := newTestServer(t)
	rec := do(t, srv, http.MethodPut, "/api/shipment", shipmentRequest{
		Ref: "SB 4471", Buyer: "Buyer A", Kind: "goods", Currency: "USD", Value: "25,000.00", ExportDate: "2026-10-01",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("put = %d %s", rec.Code, rec.Body)
	}
	saved := decode[fx.Shipment](t, rec)
	if saved.Market != fx.India || saved.Value != 2_500_000 {
		t.Errorf("saved %+v", saved)
	}
	rec = do(t, srv, http.MethodPost, "/api/receipt", receiptRequest{ID: saved.ID, On: "2026-12-01", Amount: "10,000"})
	if rec.Code != http.StatusOK {
		t.Fatalf("receipt = %d %s", rec.Code, rec.Body)
	}
	// Editing the shipment keeps its receipts.
	rec = do(t, srv, http.MethodPut, "/api/shipment", shipmentRequest{
		ID: saved.ID, Ref: "SB 4471", Kind: "goods", Currency: "USD", Value: "25,000", ExportDate: "2026-10-01", Paperwork: true, Notes: "chase buyer",
	})
	if rec.Code != http.StatusOK || len(decode[fx.Shipment](t, rec).Receipts) != 1 {
		t.Fatalf("edit lost the receipt: %s", rec.Body)
	}
	// Switching the market does not reinterpret the shipment already recorded.
	if rec = do(t, srv, http.MethodPut, "/api/settings", fx.Settings{Market: fx.Philippines}); rec.Code != http.StatusOK {
		t.Fatalf("settings = %d %s", rec.Code, rec.Body)
	}

	// Restart: a new store on the same file.
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	srv2 := NewServer(store, fstest.MapFS{})
	st := decode[stateResponse](t, do(t, srv2, http.MethodGet, "/api/state?asOf=2026-12-29", nil))
	if len(st.Rows) != 1 {
		t.Fatalf("after restart: %d rows", len(st.Rows))
	}
	a := st.Rows[0]
	if a.Market != fx.India || a.Due.String() != "2027-07-01" || a.Text.Outstanding != "USD 15,000.00" || a.Status != "open" {
		t.Errorf("after restart: %+v", a)
	}
	if a.Notes != "chase buyer" || len(a.Advice) != 0 {
		t.Errorf("the user's note did not survive beside the advice: %q %v", a.Notes, a.Advice)
	}
	if st.Home != "PHP" || st.Outstanding["USD"] != "USD 15,000.00" {
		t.Errorf("state %+v", st)
	}
	// As of a day before the receipt, nothing was received.
	early := decode[stateResponse](t, do(t, srv2, http.MethodGet, "/api/state?asOf=2026-11-30", nil))
	if early.Rows[0].Received != 0 {
		t.Errorf("as of 30 Nov: received %d", early.Rows[0].Received)
	}
	if rec = do(t, srv2, http.MethodDelete, "/api/receipt?id="+saved.ID+"&index=0", nil); rec.Code != http.StatusOK {
		t.Errorf("delete receipt = %d", rec.Code)
	}
	if rec = do(t, srv2, http.MethodDelete, "/api/shipment?id="+saved.ID, nil); rec.Code != http.StatusOK {
		t.Errorf("delete shipment = %d", rec.Code)
	}
}

func TestBadInputIsRefused(t *testing.T) {
	srv, _, _ := newTestServer(t)
	cases := []struct {
		method, target string
		body           any
	}{
		{http.MethodPut, "/api/shipment", shipmentRequest{Ref: "A", Kind: "goods", Currency: "USD", Value: "1,00,00", ExportDate: "2026-10-01"}},
		{http.MethodPut, "/api/shipment", shipmentRequest{Ref: "A", Kind: "goods", Currency: "USD", Value: "100", ExportDate: "2026-02-30"}},
		{http.MethodPut, "/api/shipment", map[string]string{"ref": "A", "surprise": "x"}},
		{http.MethodPut, "/api/settings", fx.Settings{Market: "SG"}},
		{http.MethodPost, "/api/receipt", receiptRequest{ID: "nope", On: "2026-12-01", Amount: "5"}},
		{http.MethodGet, "/api/state?asOf=yesterday", nil},
	}
	for _, c := range cases {
		if rec := do(t, srv, c.method, c.target, c.body); rec.Code < 400 {
			t.Errorf("%s %s %+v = %d", c.method, c.target, c.body, rec.Code)
		}
	}
}

func TestEmptyListIsNotAllClear(t *testing.T) {
	srv, _, _ := newTestServer(t)
	st := decode[stateResponse](t, do(t, srv, http.MethodGet, "/api/state", nil))
	if len(st.Rows) != 0 || len(st.Counts) != 0 {
		t.Errorf("a new file has rows: %+v", st)
	}
}

func TestEmptyDataFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("an empty data file opened as a new list")
	}
	if err := os.WriteFile(path, []byte(`{"shipments":[{"ref":"A"`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a cut-off data file opened")
	}
}

func TestFailedWriteChangesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := OpenStore(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	name := func() (n string) { s.Read(func(r *fx.Register) { n = r.Settings.Business }); return }
	rename := func(to string, fail error) error {
		return s.Write(func(r *fx.Register) error { r.Settings.Business = to; return fail })
	}
	if err := rename("Good", nil); err != nil {
		t.Fatal(err)
	}
	if err := rename("Rejected", errors.New("no")); err == nil || name() != "Good" {
		t.Fatalf("a rejected edit left %q in memory", name())
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil { // the folder is now a file, so every save fails
		t.Fatal(err)
	}
	if err := rename("Unsaved", nil); err == nil || name() != "Good" {
		t.Fatalf("a failed save left %q in memory", name())
	}
}

// Guards for three interface defects found in review, each first seen in a real
// browser at 390px: a page left open overnight kept judging as of the day it was
// opened (a receipt dated today then read as not received); an error scrolled
// under the sticky topbar, hiding the field it names; and the margin columns
// carried no currency.
func TestInterfaceReviewFixes(t *testing.T) {
	read := func(name string) string {
		raw, err := webFiles.ReadFile("web/assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	js, css := read("app.js"), read("app.css")
	for _, want := range []string{
		`var asOf = asOfPicked ? val("asof") : "";`,
		`if (!asOfPicked) byId("asof").value = s.today;`,
		`"Margin, no cover (" + p.home + ")"`,
		`"Margin with cover (" + p.home + ")"`,
		`"Cover vs spot (" + p.home + ")"`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js lost %s", want)
		}
	}
	if !strings.Contains(css, "scroll-margin-top") {
		t.Error("app.css: .flash no longer clears the sticky topbar")
	}
}
