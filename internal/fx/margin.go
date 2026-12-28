package fx

import (
	"fmt"
	"math/big"
	"regexp"
)

// MaxRows caps the rate table so a step of 0.0001 across a wide range cannot
// produce a page nobody can read.
const MaxRows = 400

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

// PlanInput is one export price to be tested against a range of exchange
// rates. Price, ForeignCost and Cover are in the invoice currency's minor
// units; HomeCost is in the home currency's. Every rate is home currency per
// one unit of the invoice currency.
type PlanInput struct {
	Home, Invoice string
	Price         Money // what the buyer pays, in the invoice currency
	HomeCost      Money // everything you pay in your own currency to make and ship it
	ForeignCost   Money // inputs you pay for in the invoice currency (imported material, freight billed in USD)
	Cover         Money // amount sold forward to the bank; zero for no cover
	Forward       *big.Rat
	From, To      *big.Rat
	Step          *big.Rat
}

// Row is the outcome at one spot rate on the day the buyer pays.
type Row struct {
	Rate         string  `json:"rate"`
	Revenue      Money   `json:"revenue"`      // price converted at this spot rate
	Cost         Money   `json:"cost"`         // home cost plus foreign cost bought at this spot rate
	Margin       Money   `json:"margin"`       // with no cover
	MarginPct    string  `json:"marginPct"`    // margin over revenue, two decimals; "" when revenue is zero
	HedgedMargin Money   `json:"hedgedMargin"` // with the forward cover
	CoverResult  Money   `json:"coverResult"`  // hedged minus unhedged: + the cover helped, − it cost you versus spot
	Text         RowText `json:"text"`
}

// RowText is the row's amounts formatted in the home currency, so the page
// never formats money itself.
type RowText struct {
	Revenue, Cost, Margin, HedgedMargin, CoverResult string
}

// Breakeven says at which rates the margin is not negative.
//
//	above  — profitable at Rate and above (the usual case for an exporter)
//	below  — profitable only at Rate and below (cover plus foreign costs exceed the price)
//	always — profitable at every positive rate
//	never  — no rate makes it profitable
type Breakeven struct {
	Kind string `json:"kind"`
	Rate string `json:"rate,omitempty"`
}

// Plan is the whole answer.
type Plan struct {
	Home      string    `json:"home"`
	Invoice   string    `json:"invoice"`
	Rows      []Row     `json:"rows"`
	Unhedged  Breakeven `json:"unhedged"`
	Hedged    Breakeven `json:"hedged"`
	HasCover  bool      `json:"hasCover"`
	Forward   string    `json:"forward,omitempty"`
	Truncated bool      `json:"truncated"`
	// Inputs restates what the table was worked for, so a printout carries it.
	Inputs string `json:"inputs"`
}

// Validate refuses an input the table would answer wrongly rather than
// approximately.
func (in PlanInput) Validate() error {
	if !currencyCode.MatchString(in.Home) || !currencyCode.MatchString(in.Invoice) {
		return fmt.Errorf("currencies are three capital letters, such as USD")
	}
	if in.Home == in.Invoice {
		return fmt.Errorf("the invoice is in your own currency (%s), so there is no exchange rate to model", in.Home)
	}
	if in.Price <= 0 {
		return fmt.Errorf("enter the price the buyer pays, above zero")
	}
	if in.HomeCost < 0 || in.ForeignCost < 0 || in.Cover < 0 {
		return fmt.Errorf("costs and cover cannot be negative")
	}
	if in.Cover > in.Price {
		// Selling forward more than the buyer will pay is a position, not cover:
		// the excess has to be bought back at the bank's cancellation terms,
		// which this tool cannot price.
		return fmt.Errorf("the forward cover (%s) is more than the invoice (%s); this tool does not model over-cover", FormatMoney(in.Cover, in.Invoice), FormatMoney(in.Price, in.Invoice))
	}
	if in.Cover > 0 && in.Forward == nil {
		return fmt.Errorf("enter the forward rate the bank quoted for the cover")
	}
	if in.Cover == 0 && in.Forward != nil {
		return fmt.Errorf("a forward rate was entered but no amount is covered: enter the amount, or clear the rate")
	}
	if in.From == nil || in.To == nil || in.Step == nil {
		return fmt.Errorf("enter the range of rates: from, to and step")
	}
	if in.Step.Sign() <= 0 {
		return fmt.Errorf("the step must be above zero")
	}
	if in.To.Cmp(in.From) < 0 {
		return fmt.Errorf("the range ends (%s) below where it starts (%s)", FormatRate(in.To), FormatRate(in.From))
	}
	return nil
}

func ratOf(m Money) *big.Rat { return new(big.Rat).SetInt64(int64(m)) }

func mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }

// revenueAt is the unrounded home-currency amount the price fetches at spot,
// with the covered part at the forward rate when hedged.
func (in PlanInput) revenueAt(spot *big.Rat, hedged bool) *big.Rat {
	if !hedged || in.Cover == 0 {
		return mul(ratOf(in.Price), spot)
	}
	covered := mul(ratOf(in.Cover), in.Forward)
	open := mul(ratOf(in.Price-in.Cover), spot)
	return covered.Add(covered, open)
}

func (in PlanInput) costAt(spot *big.Rat) *big.Rat {
	c := mul(ratOf(in.ForeignCost), spot)
	return c.Add(c, ratOf(in.HomeCost))
}

// MarginAt is the margin in home minor units at one spot rate. Revenue and
// cost are each rounded to the minor unit, half away from zero, and the margin
// is their difference, so every row of the table adds up exactly.
func (in PlanInput) MarginAt(spot *big.Rat, hedged bool) (revenue, cost, margin Money) {
	revenue = Money(RoundHalfAway(in.revenueAt(spot, hedged)))
	cost = Money(RoundHalfAway(in.costAt(spot)))
	return revenue, cost, revenue - cost
}

// breakeven solves margin(S) = a + b·S = 0 exactly.
func breakeven(a, b *big.Rat) Breakeven {
	switch b.Sign() {
	case 0:
		if a.Sign() >= 0 {
			return Breakeven{Kind: "always"}
		}
		return Breakeven{Kind: "never"}
	case 1:
		x := new(big.Rat).Quo(new(big.Rat).Neg(a), b)
		if x.Sign() <= 0 {
			return Breakeven{Kind: "always"}
		}
		return Breakeven{Kind: "above", Rate: FormatRate(RateUp(x))}
	default:
		x := new(big.Rat).Quo(new(big.Rat).Neg(a), b)
		if x.Sign() <= 0 {
			return Breakeven{Kind: "never"}
		}
		down := RateDown(x)
		if down.Sign() == 0 {
			return Breakeven{Kind: "never"}
		}
		return Breakeven{Kind: "below", Rate: FormatRate(down)}
	}
}

// Breakevens returns the rate at which the margin stops being negative, with
// no cover and with the cover. The rate is rounded to four decimals in the
// direction that keeps the margin at or above zero at the printed rate.
func (in PlanInput) Breakevens() (unhedged, hedged Breakeven) {
	negH := new(big.Rat).Neg(ratOf(in.HomeCost))
	unhedged = breakeven(negH, ratOf(in.Price-in.ForeignCost))
	if in.Cover == 0 {
		return unhedged, unhedged
	}
	a := mul(ratOf(in.Cover), in.Forward)
	a.Add(a, negH)
	hedged = breakeven(a, ratOf(in.Price-in.Cover-in.ForeignCost))
	return unhedged, hedged
}

// BuildPlan works the table across the range.
func BuildPlan(in PlanInput) (Plan, error) {
	if err := in.Validate(); err != nil {
		return Plan{}, err
	}
	out := Plan{Home: in.Home, Invoice: in.Invoice, Rows: []Row{}, HasCover: in.Cover > 0}
	if in.Forward != nil {
		out.Forward = FormatRate(in.Forward)
	}
	out.Unhedged, out.Hedged = in.Breakevens()
	out.Inputs = fmt.Sprintf("Price %s · costs %s + %s · spot %s to %s by %s", FormatMoney(in.Price, in.Invoice),
		FormatMoney(in.HomeCost, in.Home), FormatMoney(in.ForeignCost, in.Invoice), FormatRate(in.From), FormatRate(in.To), FormatRate(in.Step))
	if in.Cover > 0 {
		out.Inputs += fmt.Sprintf(" · %s sold forward at %s", FormatMoney(in.Cover, in.Invoice), FormatRate(in.Forward))
	}
	for spot := new(big.Rat).Set(in.From); spot.Cmp(in.To) <= 0; spot = new(big.Rat).Add(spot, in.Step) {
		if len(out.Rows) == MaxRows {
			out.Truncated = true
			break
		}
		rev, cost, margin := in.MarginAt(spot, false)
		_, _, hedged := in.MarginAt(spot, true)
		out.Rows = append(out.Rows, Row{
			Rate: FormatRate(spot), Revenue: rev, Cost: cost, Margin: margin,
			MarginPct: percent(margin, rev), HedgedMargin: hedged, CoverResult: hedged - margin,
			Text: RowText{FormatAmount(rev, in.Home), FormatAmount(cost, in.Home), FormatAmount(margin, in.Home),
				FormatAmount(hedged, in.Home), FormatAmount(hedged-margin, in.Home)},
		})
	}
	return out, nil
}

// percent is part over whole as a percentage with two decimals, rounded half
// away from zero.
func percent(part, whole Money) string {
	if whole <= 0 {
		return ""
	}
	hundredths := RoundHalfAway(mul(big.NewRat(int64(part), int64(whole)), big.NewRat(10_000, 1)))
	sign := ""
	if hundredths < 0 {
		sign, hundredths = "−", -hundredths
	}
	return sign + new(big.Rat).SetFrac64(hundredths, 100).FloatString(2)
}
