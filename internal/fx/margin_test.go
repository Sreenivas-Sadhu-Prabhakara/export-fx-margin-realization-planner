package fx

import (
	"math/big"
	"testing"
)

func rate(s string) *big.Rat {
	r, err := ParseRate(s)
	if err != nil {
		panic(err)
	}
	return r
}

// The worked example on the docs page, checked by hand:
// price USD 10,000.00; home cost INR 8,10,000.00; foreign cost USD 500.00;
// cover USD 6,000.00 sold forward at 86.0000.
func example() PlanInput {
	return PlanInput{
		Home: "INR", Invoice: "USD",
		Price: 1_000_000, HomeCost: 81_000_000, ForeignCost: 50_000,
		Cover: 600_000, Forward: rate("86"),
		From: rate("80"), To: rate("88"), Step: rate("0.5"),
	}
}

func TestWorkedExampleMatchesHandCalculation(t *testing.T) {
	p, err := BuildPlan(example())
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Rows) != 17 {
		t.Fatalf("%d rows, want 17 (80 to 88 by 0.5)", len(p.Rows))
	}
	var at83 Row
	for _, r := range p.Rows {
		if r.Rate == "83.0000" {
			at83 = r
		}
	}
	// No cover: 10,000 × 83 = 8,30,000 revenue; cost 8,10,000 + 500 × 83 = 8,51,500; margin −21,500.
	if at83.Revenue != 83_000_000 || at83.Cost != 85_150_000 || at83.Margin != -2_150_000 {
		t.Errorf("unhedged at 83: %+v", at83)
	}
	// Cover: 6,000 × 86 + 4,000 × 83 = 8,48,000; margin −3,500; the cover added 6,000 × 3 = 18,000.
	if at83.HedgedMargin != -350_000 || at83.CoverResult != 1_800_000 {
		t.Errorf("hedged at 83: %+v", at83)
	}
	if at83.MarginPct != "−2.59" { // −21,500 / 8,30,000 = −2.5904%
		t.Errorf("margin %% = %s", at83.MarginPct)
	}
	if p.Inputs != "Price USD 10,000.00 · costs INR 8,10,000.00 + USD 500.00 · spot 80.0000 to 88.0000 by 0.5000 · USD 6,000.00 sold forward at 86.0000" {
		t.Errorf("inputs line: %s", p.Inputs)
	}
	// Breakeven without cover: 8,10,000 / 9,500 = 85.26315…, rounded UP.
	if p.Unhedged != (Breakeven{Kind: "above", Rate: "85.2632"}) {
		t.Errorf("unhedged breakeven %+v", p.Unhedged)
	}
	// With cover: (8,10,000 − 5,16,000) / 3,500 = 84 exactly.
	if p.Hedged != (Breakeven{Kind: "above", Rate: "84.0000"}) {
		t.Errorf("hedged breakeven %+v", p.Hedged)
	}
}

// Risk: a breakeven rounded the friendly way shows a profit that is not there.
func TestBreakevenIsConservative(t *testing.T) {
	in := example()
	in.Cover, in.Forward = 0, nil
	un, _ := in.Breakevens()
	at := rate(un.Rate)
	if _, _, m := in.MarginAt(at, false); m < 0 {
		t.Errorf("margin at the printed breakeven %s is %d, negative", un.Rate, m)
	}
	below := new(big.Rat).Sub(at, big.NewRat(1, 10_000))
	exact := new(big.Rat).Sub(in.revenueAt(below, false), in.costAt(below))
	if exact.Sign() >= 0 {
		t.Errorf("one step below the breakeven the exact margin is still %s", exact.FloatString(4))
	}
}

// Risk: the forward sign is backwards. Spot above the forward rate means the
// cover cost money versus selling at spot.
func TestCoverResultSign(t *testing.T) {
	p, err := BuildPlan(example())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range p.Rows {
		spot := rate(r.Rate)
		want := RoundHalfAway(mul(ratOf(600_000), new(big.Rat).Sub(rate("86"), spot)))
		if int64(r.CoverResult) != want {
			t.Errorf("at %s cover result %d, want %d", r.Rate, r.CoverResult, want)
		}
		if r.HedgedMargin != r.Margin+r.CoverResult {
			t.Errorf("at %s the row does not add up", r.Rate)
		}
	}
}

// Risk: foreign-currency costs ignored make the breakeven look lower.
func TestForeignCostMovesWithRate(t *testing.T) {
	in := example()
	in.Cover, in.Forward = 0, nil
	in.ForeignCost = in.Price // every dollar earned is spent in dollars
	un, _ := in.Breakevens()
	if un.Kind != "never" {
		t.Errorf("with costs equal to the price and a home cost on top, got %+v", un)
	}
	in.HomeCost = 0
	if un, _ = in.Breakevens(); un.Kind != "always" {
		t.Errorf("zero margin at every rate should read always (not negative), got %+v", un)
	}
}

func TestBreakevenBelowWhenCoverAndCostsExceedPrice(t *testing.T) {
	in := PlanInput{Home: "PHP", Invoice: "USD", Price: 100_000, HomeCost: 0, ForeignCost: 50_000,
		Cover: 100_000, Forward: rate("58"), From: rate("50"), To: rate("60"), Step: rate("1")}
	// margin = 1,000 × 58 − 500 × S ≥ 0 when S ≤ 116.
	_, h := in.Breakevens()
	if h != (Breakeven{Kind: "below", Rate: "116.0000"}) {
		t.Errorf("got %+v", h)
	}
}

func TestPlanRefusesWhatItWouldAnswerWrongly(t *testing.T) {
	bad := []func(*PlanInput){
		func(p *PlanInput) { p.Cover = p.Price + 1 },                // over-cover
		func(p *PlanInput) { p.Forward = nil },                      // cover without a rate
		func(p *PlanInput) { p.Cover = 0 },                          // a rate without cover
		func(p *PlanInput) { p.Invoice = "INR" },                    // no FX at all
		func(p *PlanInput) { p.To = rate("79") },                    // range backwards
		func(p *PlanInput) { p.Step = new(big.Rat) },                // zero step
		func(p *PlanInput) { p.Price = 0 },                          // nothing sold
		func(p *PlanInput) { p.Invoice = "usd" },                    // not a code
		func(p *PlanInput) { p.HomeCost = -1 },                      // negative cost
		func(p *PlanInput) { p.From, p.To, p.Step = nil, nil, nil }, // no range
	}
	for i, change := range bad {
		in := example()
		change(&in)
		if _, err := BuildPlan(in); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}

func TestPlanRowCap(t *testing.T) {
	in := example()
	in.Step = rate("0.0001")
	p, err := BuildPlan(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Rows) != MaxRows || !p.Truncated {
		t.Errorf("%d rows, truncated %v", len(p.Rows), p.Truncated)
	}
}
