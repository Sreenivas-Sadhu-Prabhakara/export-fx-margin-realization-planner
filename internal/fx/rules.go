package fx

// rules.go is the ONE place this tool keeps a period, a threshold or a
// deadline taken from a regulation. Each figure carries its source and
// whether that source is the regulator's own text. Change a figure here and
// nowhere else; the interface and the docs read it from the API.
//
// Checked: 22 December 2026 (law_check of the Open MSME catalog), and the RBI
// notification text read again on 29 December 2026.

// RulesCheckedOn is printed beside every deadline.
const RulesCheckedOn = "2026-12-29"

const (
	SourceRBI2026 = "https://www.rbi.org.in/Scripts/NotificationUser.aspx?Id=13277"
	sourceXflow   = "https://www.xflowpay.com/blog/realisation-and-repatriation-of-export-proceeds"
	sourceCorplaw = "https://www.corplawupdates.in/updates/fema-export-realisation-period-9-months-first-amendment-2026"
	SourceBSP2016 = "https://www.importlicensing.wto.org/sites/default/files/members/117/Bangko%20Sentral%20ng%20Pilipinas%20%28BSP%29%20Manual%20of%20Regulation%20on%20FE%20transactions_13.09.2016.pdf"
)

// Period is how long an Indian exporter has to realise and repatriate the
// full export value, for exports whose export date (shipment for goods,
// invoice for services) falls between From and To inclusive.
type Period struct {
	From      Date   `json:"from"`
	To        Date   `json:"to"` // zero: still in force
	Months    int    `json:"months"`
	INRMonths int    `json:"inrMonths"` // invoiced and/or settled in rupees; 0 means the source gives no separate figure
	Primary   bool   `json:"primary"`   // true only when read in the regulator's own text
	Rule      string `json:"rule"`
	Source    string `json:"source"`
}

// IndiaPeriods is the dated table. Exports dated before the first row are not
// in this tool's data: the user enters the due date their bank gives them.
//
// Never 15 or 18 months for an export dated on or after 1 October 2026: the
// January 2026 text said so, but the First Amendment of 22 September 2026
// restored nine months before it came into force.
var IndiaPeriods = []Period{
	{
		From: MustParseDate("2025-01-01"), To: MustParseDate("2025-11-13"), Months: 9,
		Rule: "FEMA 23(R)/2015-RB as it then stood (secondary source)", Source: sourceXflow,
	},
	{
		From: MustParseDate("2025-11-14"), To: MustParseDate("2026-06-04"), Months: 15,
		Rule: "Trade relief extension to 15 months (secondary source)", Source: sourceCorplaw,
	},
	{
		From: MustParseDate("2026-06-05"), To: MustParseDate("2026-09-30"), Months: 9,
		Rule: "FEMA 23(R)/2015-RB after the relief ended (secondary source)", Source: sourceXflow,
	},
	{
		From: MustParseDate("2026-10-01"), Months: 9, INRMonths: 12, Primary: true,
		Rule:   "Foreign Exchange Management (Export and Import of Goods and Services) Regulations, 2026, FEMA 23(R)/2026-RB, as amended by FEMA 23(R)/(1)/2026-RB",
		Source: SourceRBI2026,
	},
}

// India, from 1 October 2026, all from FEMA 23(R)/2026-RB as amended by the
// Second Amendment, FEMA 23(R)/(2)/2026-RB of 2 November 2026.
const (
	// NewRegsFrom is when the 2026 regulations came into force.
	newRegsFrom = "2026-10-01"
	// EDFDays: an Export Declaration Form for services is due within 30 days
	// from the end of the month in which the invoice was raised; the bank can
	// extend it.
	EDFDays = 30
	// EDFSmallValuePaise: for a person other than a resident individual, the
	// EDF is treated as filed, once receipt information is given to the bank,
	// when the inward remittance for the service is not more than ₹10 lakh
	// (or its equivalent in foreign currency).
	EDFSmallValuePaise Money = 10_00_000_00
	// CautionMonths: export value unrealised for more than one year beyond
	// the due date (or extended date) means further exports only against full
	// advance or an irrevocable letter of credit.
	CautionMonths = 12
)

// NewRegsFrom is the date the 2026 Indian regulations apply from.
func NewRegsFrom() Date { return MustParseDate(newRegsFrom) }

// IndiaPeriodFor finds the row for an export date, or false when the date is
// not in this tool's data.
func IndiaPeriodFor(exportDate Date) (Period, bool) {
	for _, p := range IndiaPeriods {
		if exportDate.Before(p.From) {
			continue
		}
		if !p.To.Zero() && exportDate.After(p.To) {
			continue
		}
		return p, true
	}
	return Period{}, false
}

// Philippines. The BSP Manual of Regulations on Foreign Exchange Transactions,
// in the 2016 consolidation that could be read for this tool, lets a resident
// use foreign exchange from exports freely (s. 20: sold for pesos, retained,
// or deposited in foreign currency accounts here or abroad) and sets no period
// within which export proceeds must be brought in. Its s. 17 covers every
// export shipment by an Export Declaration, a copy of which the bank asks for
// when payment is coursed through it. The current consolidated manual on
// bsp.gov.ph could not be downloaded when this was written, so both are
// marked "check current rules" in the interface.
const (
	PHRule = "BSP Manual of Regulations on Foreign Exchange Transactions, ss. 17 and 20 (2016 consolidation; check current rules)"
)
