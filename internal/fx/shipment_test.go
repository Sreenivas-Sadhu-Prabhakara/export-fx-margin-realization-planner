package fx

import (
	"strings"
	"testing"
)

var today = MustParseDate("2026-12-29")

func ship(kind Kind, exported string) Shipment {
	return Shipment{Ref: "SB-1", Market: India, Kind: kind, Currency: "USD", Value: 1_000_000, ExportDate: MustParseDate(exported)}
}

func dueOf(t *testing.T, s Shipment) Assessment {
	t.Helper()
	if err := s.Validate(today); err != nil {
		t.Fatalf("%+v: %v", s, err)
	}
	return Assess(s, today, false)
}

// Risk: a period from the wrong bucket. Every boundary of the dated table.
func TestIndiaPeriodBoundaries(t *testing.T) {
	cases := []struct {
		exported, due string
		primary       bool
	}{
		{"2025-11-13", "2026-08-13", false},
		{"2025-11-14", "2027-02-14", false}, // 15 months
		{"2026-06-04", "2027-09-04", false},
		{"2026-06-05", "2027-03-05", false}, // back to 9
		{"2026-09-30", "2027-06-30", false},
		{"2026-10-01", "2027-07-01", true}, // the 2026 regulations
		{"2026-12-01", "2027-09-01", true},
	}
	for _, c := range cases {
		a := dueOf(t, ship(Goods, c.exported))
		if a.Due.String() != c.due || a.Primary != c.primary {
			t.Errorf("exported %s: due %s primary %v; want %s %v", c.exported, a.Due, a.Primary, c.due, c.primary)
		}
	}
}

// Risk: printing the 15 or 18 months of the January 2026 text for an export
// from 1 October 2026.
func TestNeverFifteenOrEighteenMonthsFromOctober2026(t *testing.T) {
	for d := MustParseDate("2026-10-01"); d.Before(MustParseDate("2027-12-31")); d = AddDays(d, 1) {
		for _, inr := range []bool{false, true} {
			s := ship(Goods, d.String())
			s.SettledINR = inr
			due := s.tableDue().Due
			months := (due.Year-d.Year)*12 + int(due.Month) - int(d.Month)
			want := 9
			if inr {
				want = 12
			}
			if months != want {
				t.Fatalf("export %s inr=%v gives %d months", d, inr, months)
			}
		}
	}
}

func TestRupeeInvoicedOrSettledGetsTwelveMonths(t *testing.T) {
	s := ship(Services, "2026-10-15")
	s.SettledINR = true
	if a := dueOf(t, s); a.Due.String() != "2027-10-15" {
		t.Errorf("settled in INR: %s", a.Due)
	}
	s.SettledINR, s.Currency = false, "INR"
	if a := dueOf(t, s); a.Due.String() != "2027-10-15" {
		t.Errorf("invoiced in INR: %s", a.Due)
	}
}

func TestMonthEndClamp(t *testing.T) {
	if a := dueOf(t, ship(Goods, "2027-05-31")); a.Due.String() != "2028-02-29" {
		t.Errorf("31 May 2027 + 9 months = %s, want 29 Feb 2028 (leap year)", a.Due)
	}
}

// Risk: an export with no rule reading as fine.
func TestNoDeadlineIsNeverGreen(t *testing.T) {
	old := dueOf(t, ship(Goods, "2024-06-01"))
	if old.Status != "no-deadline" || !strings.Contains(old.Headline, "not in this tool's data") {
		t.Errorf("pre-table export: %s %q", old.Status, old.Headline)
	}
	proj := dueOf(t, ship(Project, "2026-11-01"))
	if proj.Status != "no-deadline" {
		t.Errorf("project without contract date: %s", proj.Status)
	}
	ph := ship(Goods, "2026-11-01")
	ph.Market = Philippines
	a := dueOf(t, ph)
	if a.Status != "no-deadline" || !strings.Contains(a.Headline, "BSP") {
		t.Errorf("PH without own date: %s %q", a.Status, a.Headline)
	}
	ph.OwnDue = MustParseDate("2027-02-01")
	if a = dueOf(t, ph); a.Status != "open" || a.Due != ph.OwnDue || a.Primary {
		t.Errorf("PH with own date: %+v", a)
	}
}

func TestWarehouseCountsFromSale(t *testing.T) {
	s := ship(Warehouse, "2026-10-10")
	if a := dueOf(t, s); a.Status != "not-started" {
		t.Errorf("unsold: %s", a.Status)
	}
	s.SaleDate = MustParseDate("2026-12-20")
	if a := dueOf(t, s); a.Due.String() != "2027-09-20" {
		t.Errorf("sold 20 Dec: due %s", a.Due)
	}
	old := ship(Warehouse, "2026-09-01")
	if a := dueOf(t, old); a.Status != "no-deadline" {
		t.Errorf("pre-October warehouse goods: %s", a.Status)
	}
}

// Risk: a part payment shown as realised; a late-recorded receipt changing
// the answer; a future-dated receipt counted.
func TestReceiptsReplayByDate(t *testing.T) {
	r := New()
	s, err := r.Put(ship(Goods, "2026-10-01"), today)
	if err != nil {
		t.Fatal(err)
	}
	add := func(on string, amt Money) {
		t.Helper()
		if _, err := r.AddReceipt(s.ID, Receipt{On: MustParseDate(on), Amount: amt}, today); err != nil {
			t.Fatal(err)
		}
	}
	add("2026-12-10", 999_999) // a cent short
	got, _ := r.Find(s.ID)
	a := Assess(got, today, false)
	if a.Status == "realised" || a.Outstanding != 1 {
		t.Fatalf("one cent short reads %s, outstanding %d", a.Status, a.Outstanding)
	}
	add("2026-11-05", 1) // recorded late, dated earlier
	got, _ = r.Find(s.ID)
	a = Assess(got, today, false)
	if a.Status != "realised" || a.RealisedOn.String() != "2026-12-10" {
		t.Errorf("out of order: %s on %s", a.Status, a.RealisedOn)
	}
	inOrder := got
	inOrder.Receipts = []Receipt{got.Receipts[1], got.Receipts[0]}
	if b := Assess(inOrder, today, false); b.RealisedOn != a.RealisedOn || b.Outstanding != a.Outstanding {
		t.Error("receipt entry order changed the answer")
	}
	// As of a day before the second receipt, it was still open.
	if early := Assess(got, MustParseDate("2026-12-01"), false); early.Received != 1 || early.Status != "open" {
		t.Errorf("as of 1 Dec: received %d status %s", early.Received, early.Status)
	}
	if _, err := r.AddReceipt(s.ID, Receipt{On: AddDays(today, 1), Amount: 5}, today); err == nil {
		t.Error("a receipt dated tomorrow was accepted")
	}
}

func TestOverdueRealisedLateAndCaution(t *testing.T) {
	s := ship(Goods, "2025-11-13") // due 2026-08-13
	a := dueOf(t, s)
	if a.Status != "overdue" || a.DaysLeft != -138 {
		t.Errorf("overdue: %s %d", a.Status, a.DaysLeft)
	}
	if late := Assess(s, MustParseDate("2027-08-14"), false); late.Status != "caution" {
		t.Errorf("more than a year past due: %s", late.Status)
	}
	if edge := Assess(s, MustParseDate("2027-08-13"), false); edge.Status != "overdue" {
		t.Errorf("exactly a year past due: %s", edge.Status)
	}
	s.Receipts = []Receipt{{On: MustParseDate("2026-09-01"), Amount: s.Value}}
	if a = Assess(s, today, false); a.Status != "realised-late" || !strings.Contains(a.Headline, "19 days after") {
		t.Errorf("realised late: %s %q", a.Status, a.Headline)
	}
	due := ship(Goods, "2026-03-01") // 15 months: due 2027-06-01
	if d := Assess(due, MustParseDate("2027-06-01"), false); d.Status != "due-soon" || d.DaysLeft != 0 {
		t.Errorf("due day itself: %s %d", d.Status, d.DaysLeft)
	}
}

func TestExtension(t *testing.T) {
	s := ship(Goods, "2025-11-13")
	s.ExtendedTo = MustParseDate("2026-08-01")
	if err := s.Validate(today); err == nil {
		t.Error("an 'extension' before the due date was accepted")
	}
	s.ExtendedTo = MustParseDate("2027-02-13")
	a := dueOf(t, s)
	if a.Status != "open" || !a.Extended || a.BaseDue.String() != "2026-08-13" {
		t.Errorf("extended: %+v", a)
	}
	s.ExtendedTo, s.OwnDue = Date{}, MustParseDate("2027-01-01")
	if err := s.Validate(today); err == nil {
		t.Error("an own due date over a rule date was accepted")
	}
}

// Risk: demanding an invoice-by-invoice EDF from a small service exporter.
func TestServicesEDFNote(t *testing.T) {
	s := ship(Services, "2026-10-15")
	a := dueOf(t, s)
	if a.EDFDue.String() != "2026-11-30" {
		t.Errorf("EDF due %s, want 30 days after 31 Oct", a.EDFDue)
	}
	note := strings.Join(a.Advice, " ")
	for _, want := range []string{"₹10 lakh or less", "treated as filed", "one EDF may cover"} {
		if !strings.Contains(note, want) {
			t.Errorf("note lacks %q: %s", want, note)
		}
	}
	if b := Assess(s, today, true); !b.EDFDue.Zero() || !strings.Contains(strings.Join(b.Advice, " "), "resident individual") || strings.Contains(strings.Join(b.Advice, " "), "due by") {
		t.Errorf("resident individual: %v", b.Advice)
	}
	small := s
	small.Currency, small.Value = "INR", EDFSmallValuePaise
	if c := Assess(small, today, false); strings.Contains(strings.Join(c.Advice, " "), "Otherwise") || !c.EDFDue.Zero() {
		t.Errorf("₹10 lakh exactly should be treated as filed: %v", c.Advice)
	}
	if old := Assess(ship(Services, "2026-09-15"), today, false); !old.EDFDue.Zero() {
		t.Error("an EDF date was printed for an invoice before the 2026 regulations")
	}
}

func TestDuplicateReferencesAreCaught(t *testing.T) {
	r := New()
	a := ship(Goods, "2026-10-01")
	a.Ref = "INV-001"
	if _, err := r.Put(a, today); err != nil {
		t.Fatal(err)
	}
	b := a
	b.Ref = "inv 001"
	if _, err := r.Put(b, today); err == nil {
		t.Error("'inv 001' was taken as a new shipment beside 'INV-001'")
	}
}

func TestValidateRefusals(t *testing.T) {
	bad := []func(*Shipment){
		func(s *Shipment) { s.Ref = "  " },
		func(s *Shipment) { s.Value = 0 },
		func(s *Shipment) { s.ExportDate = Date{} },
		func(s *Shipment) { s.Currency = "US" },
		func(s *Shipment) { s.Kind = "barter" },
		func(s *Shipment) { s.Market = "SG" },
		func(s *Shipment) { s.SaleDate = MustParseDate("2026-12-01") }, // goods, not warehouse
		func(s *Shipment) { s.Market = Philippines; s.SettledINR = true },
		func(s *Shipment) { s.Market = Philippines; s.Kind = Project },
	}
	for i, change := range bad {
		s := ship(Goods, "2026-10-01")
		change(&s)
		if err := s.Validate(today); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
	w := ship(Warehouse, "2026-10-10")
	w.SaleDate = MustParseDate("2026-10-01")
	if err := w.Validate(today); err == nil {
		t.Error("sold before shipped was accepted")
	}
}

func TestSecondarySourceIsFlagged(t *testing.T) {
	a := dueOf(t, ship(Goods, "2026-01-10"))
	if a.Primary || !strings.Contains(strings.Join(a.Advice, " "), "secondary source") {
		t.Errorf("secondary bucket not flagged: %v", a.Advice)
	}
}
