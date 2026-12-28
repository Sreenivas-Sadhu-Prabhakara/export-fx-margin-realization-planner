// Package fx is the pure logic of the planner: exact decimal parsing, the
// margin-across-rates table with its breakeven and forward cover, and the
// realisation deadline of each shipment. Nothing here touches a file, a clock
// or the network.
package fx

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

// Money is an amount in minor units: paise, centavos or cents. Every amount
// in this tool has two decimal places; currencies with three (KWD, BHD, OMR)
// are not supported and are refused at the form.
type Money int64

// Rates are home currency per ONE unit of the invoice currency, to at most
// four decimal places, held as an exact fraction. A binary float never
// touches a rate or an amount.
const RateDecimals = 4

// The limits keep every product of an amount and a rate inside int64 minor
// units: 10^13 minor units (100 billion) times a rate of 10^5 is 10^18.
const (
	maxMinor = 10_000_000_000_000
	maxRate  = 100_000
)

var (
	plainInt = regexp.MustCompile(`^[0-9]+$`)
	// 1,000 · 100,000 · 1,000,000
	intlGroups = regexp.MustCompile(`^[0-9]{1,3}(,[0-9]{3})+$`)
	// 1,00,000 · 10,00,000 · 1,00,00,000
	indianGroups = regexp.MustCompile(`^[0-9]{1,2}(,[0-9]{2})*,[0-9]{3}$`)
)

// ParseDecimal reads a non-negative decimal typed by a person. A comma is
// accepted only as a well-formed thousands separator, in the international
// (100,000) or Indian (1,00,000) grouping. Anything else — a decimal comma
// such as 1,5, a misplaced group such as 1,00,00 — is refused with the text as
// typed, never silently stripped into a different number.
func ParseDecimal(raw string, maxDecimals int) (*big.Rat, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, fmt.Errorf("a number is needed here")
	}
	if strings.HasPrefix(s, "-") {
		return nil, fmt.Errorf("%q is negative: enter a positive amount", raw)
	}
	intPart, frac, hasDot := strings.Cut(s, ".")
	if hasDot && strings.Contains(frac, ".") {
		return nil, fmt.Errorf("%q has more than one decimal point", raw)
	}
	if hasDot && (frac == "" || !plainInt.MatchString(frac)) {
		return nil, fmt.Errorf("%q is not a number: after the decimal point only digits are allowed", raw)
	}
	if intPart == "" {
		intPart = "0"
	}
	if strings.Contains(intPart, ",") {
		if !intlGroups.MatchString(intPart) && !indianGroups.MatchString(intPart) {
			return nil, fmt.Errorf("%q is not a number this tool will guess at: a comma is read only as a thousands separator (1,00,000 or 100,000), never as a decimal point", raw)
		}
		intPart = strings.ReplaceAll(intPart, ",", "")
	} else if !plainInt.MatchString(intPart) {
		return nil, fmt.Errorf("%q is not a number", raw)
	}
	if len(frac) > maxDecimals {
		return nil, fmt.Errorf("%q has %d decimal places; at most %d are allowed here", raw, len(frac), maxDecimals)
	}
	r, ok := new(big.Rat).SetString(intPart + "." + frac + "0")
	if !ok {
		return nil, fmt.Errorf("%q is not a number", raw)
	}
	return r, nil
}

// ParseMoney reads an amount with at most two decimals into minor units.
func ParseMoney(raw string) (Money, error) {
	r, err := ParseDecimal(raw, 2)
	if err != nil {
		return 0, err
	}
	minor := new(big.Rat).Mul(r, big.NewRat(100, 1))
	if !minor.IsInt() || !minor.Num().IsInt64() || minor.Num().Int64() > maxMinor {
		return 0, fmt.Errorf("%q is too large", raw)
	}
	return Money(minor.Num().Int64()), nil
}

// ParseRate reads an exchange rate: home currency per one unit of the invoice
// currency, at most four decimals, and above zero.
func ParseRate(raw string) (*big.Rat, error) {
	r, err := ParseDecimal(raw, RateDecimals)
	if err != nil {
		return nil, err
	}
	if r.Sign() == 0 {
		return nil, fmt.Errorf("a rate of zero is not a rate")
	}
	if r.Cmp(big.NewRat(maxRate, 1)) > 0 {
		return nil, fmt.Errorf("%q is too large for a rate", raw)
	}
	return r, nil
}

// RoundHalfAway rounds a fraction to the nearest integer, halves away from
// zero (0.5 paisa becomes 1 paisa, -0.5 becomes -1). This is the one rounding
// mode for amounts in this tool.
func RoundHalfAway(r *big.Rat) int64 {
	num := new(big.Int).Abs(r.Num())
	den := r.Denom()
	q, m := new(big.Int).QuoRem(num, den, new(big.Int))
	if new(big.Int).Mul(m, big.NewInt(2)).Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if r.Sign() < 0 {
		q.Neg(q)
	}
	return q.Int64()
}

// RateUp and RateDown round a rate to four decimals towards +∞ or −∞. A
// breakeven is rounded in the direction that keeps the margin at or above
// zero at the rate printed, never the friendly direction.
func RateUp(r *big.Rat) *big.Rat   { return roundScaled(r, true) }
func RateDown(r *big.Rat) *big.Rat { return roundScaled(r, false) }

func roundScaled(r *big.Rat, up bool) *big.Rat {
	scale := big.NewInt(10_000)
	scaled := new(big.Rat).Mul(r, new(big.Rat).SetInt(scale))
	q, m := new(big.Int).DivMod(scaled.Num(), scaled.Denom(), new(big.Int)) // floor division
	if up && m.Sign() != 0 {
		q.Add(q, big.NewInt(1))
	}
	return new(big.Rat).SetFrac(q, scale)
}

// FormatRate prints a rate with exactly four decimals.
func FormatRate(r *big.Rat) string { return r.FloatString(RateDecimals) }

// FormatMoney prints minor units with the currency code and grouping: Indian
// lakh-crore grouping for INR, international grouping for every other
// currency.
func FormatMoney(m Money, currency string) string {
	if m < 0 {
		return "−" + currency + " " + FormatAmount(-m, currency)
	}
	return currency + " " + FormatAmount(m, currency)
}

// FormatAmount is FormatMoney without the code, for table cells whose
// heading names the currency. A negative amount starts with a minus sign.
func FormatAmount(m Money, currency string) string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign, v = "−", -v
	}
	return fmt.Sprintf("%s%s.%02d", sign, group(fmt.Sprintf("%d", v/100), currency == "INR"), v%100)
}

func group(digits string, indian bool) string {
	if len(digits) <= 3 {
		return digits
	}
	head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
	size := 3
	if indian {
		size = 2
	}
	var parts []string
	for len(head) > size {
		parts = append([]string{head[len(head)-size:]}, parts...)
		head = head[:len(head)-size]
	}
	parts = append([]string{head}, parts...)
	return strings.Join(parts, ",") + "," + tail
}
