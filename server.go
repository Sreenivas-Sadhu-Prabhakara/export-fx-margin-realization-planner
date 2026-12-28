package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/export-fx-margin-realization-planner/internal/fx"
)

const maxBodyBytes = 1 << 20

// Server wires the local interface and the JSON API over one Store. Every
// rule and every sum is worked out in internal/fx; the page only draws.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("POST /api/plan", s.handlePlan)
	s.mux.HandleFunc("PUT /api/shipment", s.handlePutShipment)
	s.mux.HandleFunc("DELETE /api/shipment", s.handleDeleteShipment)
	s.mux.HandleFunc("POST /api/receipt", s.handleAddReceipt)
	s.mux.HandleFunc("DELETE /api/receipt", s.handleDeleteReceipt)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

// homeCurrency follows the exporter's market.
func homeCurrency(m fx.Market) string {
	if m == fx.Philippines {
		return "PHP"
	}
	return "INR"
}

// ---------- state ----------

type stateResponse struct {
	Today          fx.Date           `json:"today"`
	AsOf           fx.Date           `json:"asOf"`
	DataFile       string            `json:"dataFile"`
	Settings       fx.Settings       `json:"settings"`
	Home           string            `json:"home"`
	Rows           []fx.Assessment   `json:"rows"`
	Counts         map[string]int    `json:"counts"`
	Outstanding    map[string]string `json:"outstanding"` // per currency, formatted
	Periods        []fx.Period       `json:"periods"`
	RulesCheckedOn string            `json:"rulesCheckedOn"`
	DueSoonDays    int               `json:"dueSoonDays"`
	PHRule         string            `json:"phRule"`
	PHSource       string            `json:"phSource"`
}

// rank puts the shipments that need action first.
var rank = map[string]int{"caution": 0, "overdue": 1, "due-soon": 2, "no-deadline": 3, "not-started": 4, "open": 5, "realised-late": 6, "realised": 7}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	today := fx.Today()
	asOf := today
	if raw := strings.TrimSpace(r.URL.Query().Get("asOf")); raw != "" {
		parsed, err := fx.ParseDate(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		asOf = parsed
	}
	out := stateResponse{
		Today: today, AsOf: asOf, DataFile: s.store.Path(), Rows: []fx.Assessment{},
		Counts: map[string]int{}, Outstanding: map[string]string{}, Periods: fx.IndiaPeriods,
		RulesCheckedOn: fx.RulesCheckedOn, DueSoonDays: fx.DueSoonDays, PHRule: fx.PHRule, PHSource: fx.SourceBSP2016,
	}
	totals := map[string]fx.Money{}
	s.store.Read(func(reg *fx.Register) {
		out.Settings = reg.Settings
		for _, sh := range reg.Shipments {
			a := fx.Assess(sh, asOf, reg.Settings.ResidentIndividual)
			out.Rows = append(out.Rows, a)
			out.Counts[a.Status]++
			if a.Outstanding > 0 {
				totals[sh.Currency] += a.Outstanding
			}
		}
	})
	out.Home = homeCurrency(out.Settings.Market)
	for cur, m := range totals {
		out.Outstanding[cur] = fx.FormatMoney(m, cur)
	}
	sort.SliceStable(out.Rows, func(i, j int) bool {
		a, b := out.Rows[i], out.Rows[j]
		if rank[a.Status] != rank[b.Status] {
			return rank[a.Status] < rank[b.Status]
		}
		return a.Due.Before(b.Due)
	})
	writeJSON(w, http.StatusOK, out)
}

// ---------- the margin planner ----------

type planRequest struct {
	Invoice     string `json:"invoice"`
	Price       string `json:"price"`
	HomeCost    string `json:"homeCost"`
	ForeignCost string `json:"foreignCost"`
	Cover       string `json:"cover"`
	Forward     string `json:"forward"`
	From        string `json:"from"`
	To          string `json:"to"`
	Step        string `json:"step"`
}

// field names the form field in an error, so the message says which box.
func field(name string, err error) error { return fmt.Errorf("%s: %w", name, err) }

func optionalMoney(name, raw string) (fx.Money, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	m, err := fx.ParseMoney(raw)
	if err != nil {
		return 0, field(name, err)
	}
	return m, nil
}

func (s *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	var in planRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var market fx.Market
	s.store.Read(func(reg *fx.Register) { market = reg.Settings.Market })
	p := fx.PlanInput{Home: homeCurrency(market), Invoice: strings.ToUpper(strings.TrimSpace(in.Invoice))}
	var err error
	if p.Price, err = fx.ParseMoney(in.Price); err != nil {
		writeError(w, http.StatusBadRequest, field("Price", err))
		return
	}
	for _, m := range []struct {
		name, raw string
		into      *fx.Money
	}{{"Cost in your currency", in.HomeCost, &p.HomeCost}, {"Cost in the invoice currency", in.ForeignCost, &p.ForeignCost}, {"Amount covered", in.Cover, &p.Cover}} {
		if *m.into, err = optionalMoney(m.name, m.raw); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	for _, rt := range []struct {
		name, raw string
		into      **big.Rat
		optional  bool
	}{{"Forward rate", in.Forward, &p.Forward, true}, {"From", in.From, &p.From, false}, {"To", in.To, &p.To, false}, {"Step", in.Step, &p.Step, false}} {
		if rt.optional && strings.TrimSpace(rt.raw) == "" {
			continue
		}
		if *rt.into, err = fx.ParseRate(rt.raw); err != nil {
			writeError(w, http.StatusBadRequest, field(rt.name, err))
			return
		}
	}
	plan, err := fx.BuildPlan(p)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// ---------- shipments ----------

type shipmentRequest struct {
	ID         string `json:"id"`
	Ref        string `json:"ref"`
	Buyer      string `json:"buyer"`
	Kind       string `json:"kind"`
	Currency   string `json:"currency"`
	Value      string `json:"value"`
	SettledINR bool   `json:"settledINR"`
	ExportDate string `json:"exportDate"`
	SaleDate   string `json:"saleDate"`
	OwnDue     string `json:"ownDue"`
	ExtendedTo string `json:"extendedTo"`
	Paperwork  bool   `json:"paperwork"`
	Notes      string `json:"notes"`
}

func (s *Server) handlePutShipment(w http.ResponseWriter, r *http.Request) {
	var in shipmentRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	sh := fx.Shipment{ID: in.ID, Ref: in.Ref, Buyer: in.Buyer, Kind: fx.Kind(in.Kind), Currency: in.Currency,
		SettledINR: in.SettledINR, Paperwork: in.Paperwork, Notes: in.Notes}
	var err error
	if sh.Value, err = fx.ParseMoney(in.Value); err != nil {
		writeError(w, http.StatusBadRequest, field("Export value", err))
		return
	}
	for _, d := range []struct {
		name, raw string
		into      *fx.Date
	}{{"Export date", in.ExportDate, &sh.ExportDate}, {"Sale date", in.SaleDate, &sh.SaleDate}, {"Due date", in.OwnDue, &sh.OwnDue}, {"Extended to", in.ExtendedTo, &sh.ExtendedTo}} {
		if *d.into, err = fx.ParseDate(d.raw); err != nil {
			writeError(w, http.StatusBadRequest, field(d.name, err))
			return
		}
	}
	var saved fx.Shipment
	err = s.store.Write(func(reg *fx.Register) error {
		// A new shipment takes the exporter's market; an existing one keeps the
		// market it was recorded under, so changing the setting later does not
		// reinterpret it.
		sh.Market = reg.Settings.Market
		if old, ok := reg.Find(sh.ID); ok {
			sh.Market = old.Market
		}
		var err error
		saved, err = reg.Put(sh, fx.Today())
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteShipment(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if err := s.store.Write(func(reg *fx.Register) error {
		if !reg.Remove(id) {
			return fmt.Errorf("no shipment with id %q", id)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

type receiptRequest struct {
	ID     string `json:"id"`
	On     string `json:"on"`
	Amount string `json:"amount"`
	Note   string `json:"note"`
}

func (s *Server) handleAddReceipt(w http.ResponseWriter, r *http.Request) {
	var in receiptRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	on, err := fx.ParseDate(in.On)
	if err != nil {
		writeError(w, http.StatusBadRequest, field("Received on", err))
		return
	}
	amount, err := fx.ParseMoney(in.Amount)
	if err != nil {
		writeError(w, http.StatusBadRequest, field("Amount received", err))
		return
	}
	var saved fx.Shipment
	if err := s.store.Write(func(reg *fx.Register) error {
		var err error
		saved, err = reg.AddReceipt(in.ID, fx.Receipt{On: on, Amount: amount, Note: strings.TrimSpace(in.Note)}, fx.Today())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteReceipt(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	index, err := strconv.Atoi(q.Get("index"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a receipt number", q.Get("index")))
		return
	}
	var saved fx.Shipment
	if err := s.store.Write(func(reg *fx.Register) error {
		var err error
		saved, err = reg.RemoveReceipt(q.Get("id"), index)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in fx.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	in.Business = strings.TrimSpace(in.Business)
	if in.Market != fx.India && in.Market != fx.Philippines {
		writeError(w, http.StatusBadRequest, fmt.Errorf("market %q is not IN or PH", in.Market))
		return
	}
	if len(in.Business) > 120 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the business name is too long"))
		return
	}
	if in.Market == fx.Philippines {
		in.ResidentIndividual = false
	}
	if err := s.store.Write(func(reg *fx.Register) error { reg.Settings = in; return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
