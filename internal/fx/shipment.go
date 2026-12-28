package fx

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// Market is where the exporter is resident.
type Market string

const (
	India       Market = "IN"
	Philippines Market = "PH"
)

// Kind decides which date the realisation period counts from.
type Kind string

const (
	Goods     Kind = "goods"     // from the date of shipment
	Warehouse Kind = "warehouse" // goods sent to a warehouse abroad: from the date of sale from the warehouse
	Services  Kind = "services"  // from the date of the invoice
	Project   Kind = "project"   // as per the payment terms of the contract
)

// DueSoonDays is this tool's own convention for "due soon", not a rule.
const DueSoonDays = 30

// Receipt is one amount the bank credited against the shipment, in the
// invoice currency.
type Receipt struct {
	On         Date   `json:"on"`
	Amount     Money  `json:"amount"`
	Note       string `json:"note"`
	RecordedOn Date   `json:"recordedOn"`
}

// Shipment is one export the planner watches.
type Shipment struct {
	ID         string    `json:"id"`
	Ref        string    `json:"ref"` // shipping bill or invoice number, the user's own reference
	Buyer      string    `json:"buyer"`
	Market     Market    `json:"market"`
	Kind       Kind      `json:"kind"`
	Currency   string    `json:"currency"`
	Value      Money     `json:"value"` // full export value, invoice currency minor units
	SettledINR bool      `json:"settledINR"`
	ExportDate Date      `json:"exportDate"` // shipment date (goods, warehouse, project) or invoice date (services)
	SaleDate   Date      `json:"saleDate"`   // warehouse only
	OwnDue     Date      `json:"ownDue"`     // only where the table gives no date: contract terms, bank's date, or a PH collection date
	ExtendedTo Date      `json:"extendedTo"` // a later due date the bank allowed
	Paperwork  bool      `json:"paperwork"`  // user-marked: EDF / Export Declaration done
	Notes      string    `json:"notes"`
	RecordedOn Date      `json:"recordedOn"`
	Receipts   []Receipt `json:"receipts"`
}

// RefKey is the reference with case, spaces and punctuation removed, so
// "INV-001" and "inv 001" are recognised as one shipment.
func RefKey(ref string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(ref) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// baseDue is the due date before any bank extension, and how it was found.
// ok is false when the table does not give one.
type baseDue struct {
	Due     Date
	Period  *Period
	Rule    string
	Source  string
	Primary bool
	Reason  string // why there is no date, when there is none
	Waiting bool   // the period has not started (warehouse goods not yet sold)
}

func (s Shipment) inrSettled() bool { return s.SettledINR || s.Currency == "INR" }

func (s Shipment) tableDue() baseDue {
	if s.Market == Philippines {
		return baseDue{Rule: PHRule, Source: SourceBSP2016,
			Reason: "BSP sets no period for bringing in export proceeds in the source checked; enter the collection date from your contract or bank"}
	}
	if s.Kind == Project {
		return baseDue{Rule: "FEMA 23(R)/2026-RB: project exports follow the payment terms of the contract", Source: SourceRBI2026, Primary: true,
			Reason: "a project export follows the payment terms of its contract; enter the contract's due date"}
	}
	p, found := IndiaPeriodFor(s.ExportDate)
	if !found {
		return baseDue{Reason: "an export dated before " + IndiaPeriods[0].From.String() + " is not in this tool's data; enter the due date your bank gives you"}
	}
	months := p.Months
	if s.inrSettled() && p.INRMonths > 0 {
		months = p.INRMonths
	}
	out := baseDue{Period: &p, Rule: p.Rule, Source: p.Source, Primary: p.Primary}
	from := s.ExportDate
	if s.Kind == Warehouse {
		if !p.Primary {
			return baseDue{Reason: "goods sent to a warehouse abroad before 1 October 2026 are not in this tool's data; enter the due date your bank gives you"}
		}
		if s.SaleDate.Zero() {
			out.Waiting = true
			out.Reason = "the period starts on the date of sale from the warehouse abroad; record it when the goods are sold"
			return out
		}
		from = s.SaleDate
	}
	out.Due = AddMonths(from, months)
	return out
}

// Validate refuses a shipment that would give a wrong deadline. today is read
// at the moment of entry.
func (s *Shipment) Validate(today Date) error {
	s.Ref = strings.TrimSpace(s.Ref)
	s.Buyer = strings.TrimSpace(s.Buyer)
	s.Notes = strings.TrimSpace(s.Notes)
	s.Currency = strings.ToUpper(strings.TrimSpace(s.Currency))
	if s.Ref == "" || RefKey(s.Ref) == "" {
		return fmt.Errorf("give the shipment a reference: the shipping bill or invoice number")
	}
	if len(s.Ref) > 80 || len(s.Buyer) > 120 || len(s.Notes) > 500 {
		return fmt.Errorf("the reference, buyer or notes are too long")
	}
	switch s.Market {
	case India:
	case Philippines:
		if s.Kind != Goods && s.Kind != Services {
			return fmt.Errorf("for a Philippine exporter choose goods or services")
		}
		if s.SettledINR {
			return fmt.Errorf("settlement in rupees is an Indian rule; untick it for a Philippine exporter")
		}
	default:
		return fmt.Errorf("market %q is not IN or PH", s.Market)
	}
	switch s.Kind {
	case Goods, Warehouse, Services, Project:
	default:
		return fmt.Errorf("kind %q is not goods, warehouse, services or project", s.Kind)
	}
	if !currencyCode.MatchString(s.Currency) {
		return fmt.Errorf("the currency is three capital letters, such as USD")
	}
	if s.Value <= 0 {
		return fmt.Errorf("enter the full export value, above zero")
	}
	if s.ExportDate.Zero() {
		if s.Kind == Services {
			return fmt.Errorf("enter the invoice date")
		}
		return fmt.Errorf("enter the shipment date")
	}
	if s.Kind != Warehouse && !s.SaleDate.Zero() {
		return fmt.Errorf("a sale date belongs only to goods sent to a warehouse abroad")
	}
	if !s.SaleDate.Zero() {
		if s.SaleDate.Before(s.ExportDate) {
			return fmt.Errorf("the goods cannot be sold from the warehouse (%s) before they were shipped (%s)", s.SaleDate, s.ExportDate)
		}
		if s.SaleDate.After(today) {
			return fmt.Errorf("the sale date %s is after today; record it once the sale happens", s.SaleDate)
		}
	}
	base := s.tableDue()
	if !base.Due.Zero() && !s.OwnDue.Zero() {
		return fmt.Errorf("the rules give this shipment a due date of %s; a later date allowed by your bank goes under extension", base.Due)
	}
	if base.Waiting && !s.OwnDue.Zero() {
		return fmt.Errorf("the period has not started; record the sale date instead of a due date")
	}
	if !s.OwnDue.Zero() && s.OwnDue.Before(s.ExportDate) {
		return fmt.Errorf("the due date %s is before the export date %s", s.OwnDue, s.ExportDate)
	}
	if !s.ExtendedTo.Zero() {
		due := base.Due
		if due.Zero() {
			due = s.OwnDue
		}
		if due.Zero() {
			return fmt.Errorf("there is no due date to extend yet")
		}
		if !s.ExtendedTo.After(due) {
			return fmt.Errorf("an extension must be later than the due date %s", due)
		}
	}
	return nil
}

// Assessment is the state of one shipment on one day.
type Assessment struct {
	Shipment
	Due         Date     `json:"due"`
	BaseDue     Date     `json:"baseDue"`
	Extended    bool     `json:"extended"`
	Rule        string   `json:"rule"`
	Source      string   `json:"source"`
	Primary     bool     `json:"primary"`
	Status      string   `json:"status"` // realised · realised-late · open · due-soon · overdue · caution · no-deadline · not-started
	Headline    string   `json:"headline"`
	DaysLeft    int      `json:"daysLeft"`
	Received    Money    `json:"received"`
	Outstanding Money    `json:"outstanding"`
	RealisedOn  Date     `json:"realisedOn"`
	EDFDue      Date     `json:"edfDue"`
	Advice      []string `json:"advice"` // what the rules say about this shipment; the user's own notes are Shipment.Notes
	Text        struct {
		Value, Received, Outstanding string
		Receipts                     []string
	} `json:"text"`
}

// Assess works out a shipment's position as of a day. Receipts dated after
// asOf are not counted, and receipts are summed in date order whatever order
// they were typed in, so a late-recorded receipt gives the same answer as one
// recorded on time.
func Assess(s Shipment, asOf Date, residentIndividual bool) Assessment {
	a := Assessment{Shipment: s, Advice: []string{}}
	if a.Receipts == nil {
		a.Receipts = []Receipt{}
	}

	dated := append([]Receipt(nil), s.Receipts...)
	sort.SliceStable(dated, func(i, j int) bool { return dated[i].On.Before(dated[j].On) })
	for _, r := range dated {
		if r.On.After(asOf) {
			continue
		}
		a.Received += r.Amount
		if a.RealisedOn.Zero() && a.Received >= s.Value {
			a.RealisedOn = r.On
		}
	}
	a.Outstanding = s.Value - a.Received
	a.Text.Value, a.Text.Received, a.Text.Outstanding = FormatMoney(s.Value, s.Currency), FormatMoney(a.Received, s.Currency), FormatMoney(a.Outstanding, s.Currency)
	a.Text.Receipts = []string{}
	for _, r := range a.Receipts {
		a.Text.Receipts = append(a.Text.Receipts, FormatMoney(r.Amount, s.Currency))
	}
	if a.Outstanding < 0 {
		a.Advice = append(a.Advice, "More has been recorded as received than the export value: check the receipts and the value.")
	}

	base := s.tableDue()
	a.Rule, a.Source, a.Primary = base.Rule, base.Source, base.Primary
	a.BaseDue = base.Due
	if a.BaseDue.Zero() {
		a.BaseDue = s.OwnDue
	}
	a.Due = a.BaseDue
	if !s.ExtendedTo.Zero() {
		a.Due, a.Extended = s.ExtendedTo, true
	}
	if base.Period != nil && !base.Primary {
		a.Advice = append(a.Advice, "This period for an export before 1 October 2026 comes from a secondary source, not the RBI text: confirm the due date with your bank.")
		if s.inrSettled() {
			a.Advice = append(a.Advice, "The source for this period gives no separate figure for rupee invoicing or settlement.")
		}
	}

	money := func(m Money) string { return FormatMoney(m, s.Currency) }
	switch {
	case a.Outstanding <= 0:
		a.Status, a.Headline = "realised", "Realised in full on "+a.RealisedOn.String()
		if !a.Due.Zero() && a.RealisedOn.After(a.Due) {
			a.Status = "realised-late"
			a.Headline = fmt.Sprintf("Realised in full on %s, %d days after the due date %s", a.RealisedOn, DaysBetween(a.Due, a.RealisedOn), a.Due)
		}
	case base.Waiting:
		a.Status, a.Headline = "not-started", "Period not started: "+base.Reason
	case a.Due.Zero():
		a.Status, a.Headline = "no-deadline", "No due date: "+base.Reason
	default:
		a.DaysLeft = DaysBetween(asOf, a.Due)
		switch {
		case a.DaysLeft < 0 && s.Market == India && asOf.After(AddMonths(a.Due, CautionMonths)):
			a.Status = "caution"
			a.Headline = fmt.Sprintf("%s outstanding, more than one year past the due date %s", money(a.Outstanding), a.Due)
			a.Advice = append(a.Advice, "FEMA 23(R)/2026-RB: export value unrealised for more than one year from the due date means further exports only against full advance or an irrevocable letter of credit. Speak to your bank.")
		case a.DaysLeft < 0:
			a.Status = "overdue"
			a.Headline = fmt.Sprintf("%s outstanding, %d days past the due date %s", money(a.Outstanding), -a.DaysLeft, a.Due)
		case a.DaysLeft <= DueSoonDays:
			a.Status = "due-soon"
			a.Headline = fmt.Sprintf("%s outstanding, due by %s (%d days)", money(a.Outstanding), a.Due, a.DaysLeft)
		default:
			a.Status = "open"
			a.Headline = fmt.Sprintf("%s outstanding, due by %s (%d days)", money(a.Outstanding), a.Due, a.DaysLeft)
		}
		if a.Received > 0 {
			a.Headline += fmt.Sprintf("; %s received so far", money(a.Received))
		}
	}

	switch {
	case s.Market == Philippines:
		a.Advice = append(a.Advice, "BSP FX Manual s. 17 (2016 consolidation): every export shipment is covered by an Export Declaration, and the bank asks for a copy when payment goes through it. Check current rules.")
	case s.Kind == Services && !s.ExportDate.Before(NewRegsFrom()):
		due := AddDays(EndOfMonth(s.ExportDate), EDFDays)
		if !edfDeemed(s, residentIndividual) {
			a.EDFDue = due // printed only where a declaration may really be needed
		}
		a.Advice = append(a.Advice, edfNote(s, due, residentIndividual))
	}
	return a
}

// edfNote never asks a small service exporter for an invoice-by-invoice
// declaration: the Second Amendment treats it as filed in the common cases.
func edfNote(s Shipment, due Date, residentIndividual bool) string {
	deemed := "The export declaration (EDF) is treated as filed once you give your bank the receipt information for this payment (FEMA 23(R)/(2)/2026-RB)."
	if residentIndividual {
		return deemed + " That applies to you as a resident individual."
	}
	if edfDeemed(s, false) {
		return deemed + " That applies here because the remittance is ₹10 lakh or less."
	}
	return fmt.Sprintf("If the remittance for this service is ₹10 lakh or less (or its equivalent), the EDF is treated as filed once you give your bank the receipt information. Otherwise it is due by %s, 30 days after the end of the invoice month; one EDF may cover all of a month's service exports, services other than software may file on or before the day payment is received, and your bank can extend the time (FEMA 23(R)/2026-RB as amended).", due)
}

// edfDeemed is true where the declaration is certainly treated as filed. For a
// foreign-currency invoice the rupee value of the remittance is not known
// here, so both branches are shown instead.
func edfDeemed(s Shipment, residentIndividual bool) bool {
	return residentIndividual || (s.Currency == "INR" && s.Value <= EDFSmallValuePaise)
}
