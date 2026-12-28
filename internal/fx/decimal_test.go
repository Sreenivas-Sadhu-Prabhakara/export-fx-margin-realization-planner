package fx

import (
	"math/big"
	"testing"
)

func TestParseMoneyAcceptsOnlyWellFormedGrouping(t *testing.T) {
	good := map[string]Money{
		"100000":       10000000,
		"1,00,000":     10000000, // Indian
		"100,000":      10000000, // international
		"10,00,000.50": 100000050,
		"1,000,000.5":  100000050,
		"1,000":        100000,
		"0.01":         1,
		".5":           50,
		" 12.30 ":      1230,
	}
	for in, want := range good {
		got, err := ParseMoney(in)
		if err != nil || got != want {
			t.Errorf("ParseMoney(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	// Trap 25: a comma that is not a thousands separator must never be stripped.
	for _, in := range []string{"1,5", "1,00,00", "80,50", "1,00,000,000", ",100", "1,0000", "12,3.4", "1.2.3", "-5", "abc", "", "1.234", "1e5", "5."} {
		if got, err := ParseMoney(in); err == nil {
			t.Errorf("ParseMoney(%q) = %d, want an error", in, got)
		}
	}
}

func TestParseRate(t *testing.T) {
	r, err := ParseRate("84.1525")
	if err != nil || r.Cmp(big.NewRat(841525, 10000)) != 0 {
		t.Fatalf("ParseRate(84.1525) = %v, %v", r, err)
	}
	for _, in := range []string{"0", "84.15251", "84,15", "-1", "200000"} {
		if _, err := ParseRate(in); err == nil {
			t.Errorf("ParseRate(%q) accepted", in)
		}
	}
}

func TestRoundHalfAwayFromZero(t *testing.T) {
	cases := []struct {
		num, den int64
		want     int64
	}{{1, 2, 1}, {-1, 2, -1}, {149, 100, 1}, {150, 100, 2}, {-150, 100, -2}, {-149, 100, -1}, {0, 1, 0}, {7, 1, 7}}
	for _, c := range cases {
		if got := RoundHalfAway(big.NewRat(c.num, c.den)); got != c.want {
			t.Errorf("round(%d/%d) = %d, want %d", c.num, c.den, got, c.want)
		}
	}
}

func TestRateRoundingDirections(t *testing.T) {
	x := big.NewRat(810000, 9500) // 85.263157...
	if got := FormatRate(RateUp(x)); got != "85.2632" {
		t.Errorf("up = %s", got)
	}
	if got := FormatRate(RateDown(x)); got != "85.2631" {
		t.Errorf("down = %s", got)
	}
	exact := big.NewRat(84, 1)
	if FormatRate(RateUp(exact)) != "84.0000" || FormatRate(RateDown(exact)) != "84.0000" {
		t.Error("an exact rate moved when rounded")
	}
}

func TestFormatMoneyGrouping(t *testing.T) {
	cases := map[string]string{
		FormatMoney(123456789, "INR"): "INR 12,34,567.89",
		FormatMoney(123456789, "PHP"): "PHP 1,234,567.89",
		FormatMoney(-350000, "INR"):   "−INR 3,500.00",
		FormatMoney(5, "USD"):         "USD 0.05",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
