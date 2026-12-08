// Package cwt holds the rules of the tracker: sales that should have produced
// creditable withholding tax, the BIR Form 2307 certificates that prove it, the
// quarters and filing deadlines they belong to, and the reconciliation between
// the two. It is pure logic over plain values: no files, no clock, no network.
package cwt

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Centavos is an amount of Philippine pesos in whole centavos. Every amount in
// the tool is one of these; no peso figure is ever held in a binary float.
type Centavos int64

// maxWholeDigits keeps base × rate inside an int64 with room to spare.
const maxWholeDigits = 12

// ParsePesos reads an amount as a person types it — "1,234.56", "₱1,234.5",
// "PHP 1234" — into centavos. Negative amounts and fractions of a centavo are
// refused rather than rounded.
func ParsePesos(raw string) (Centavos, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₱")
	if len(s) >= 3 && strings.EqualFold(s[:3], "PHP") {
		s = s[3:]
	}
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return 0, errors.New("an amount is needed")
	}
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" && frac == "" {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	if len(frac) > 2 {
		return 0, fmt.Errorf("%q has more than two decimal places; amounts are pesos and centavos", raw)
	}
	if len(whole) > maxWholeDigits {
		return 0, fmt.Errorf("%q is larger than this tool handles", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	var n int64
	for _, c := range whole + frac {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("%q is not an amount", raw)
		}
		n = n*10 + int64(c-'0')
	}
	return Centavos(n), nil
}

// String renders the amount with thousands separators: 123456 → "1,234.56".
func (c Centavos) String() string {
	plain := c.Plain()
	sign := ""
	if strings.HasPrefix(plain, "-") {
		sign, plain = "-", plain[1:]
	}
	whole, frac, _ := strings.Cut(plain, ".")
	var b strings.Builder
	for i, ch := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	return sign + b.String() + "." + frac
}

// Plain renders the amount without separators, for CSV: 123456 → "1234.56".
func (c Centavos) Plain() string {
	n := int64(c)
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	return fmt.Sprintf("%s%d.%02d", sign, n/100, n%100)
}

// Bps is a withholding rate in basis points: 2% is 200.
type Bps int

// ParseRate reads a percentage as typed — "2", "2%", "1.5" — into basis points.
func ParseRate(raw string) (Bps, error) {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if s == "" {
		return 0, errors.New("a rate is needed")
	}
	whole, frac, _ := strings.Cut(s, ".")
	if len(frac) > 2 || len(whole) > 3 || (whole == "" && frac == "") {
		return 0, fmt.Errorf("%q is not a rate this tool can hold; use a percentage such as 2 or 1.5", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	if whole == "" {
		whole = "0"
	}
	n, err := strconv.Atoi(whole + frac)
	if err != nil || n < 0 || strings.ContainsAny(whole+frac, "+-") {
		return 0, fmt.Errorf("%q is not a rate; use a percentage such as 2 or 1.5", raw)
	}
	if n > 10000 {
		return 0, fmt.Errorf("%q is more than 100 per cent", raw)
	}
	return Bps(n), nil
}

// String renders the rate as a percentage: 200 → "2%", 150 → "1.5%".
func (b Bps) String() string {
	out := fmt.Sprintf("%d.%02d", int(b)/100, int(b)%100)
	out = strings.TrimRight(strings.TrimRight(out, "0"), ".")
	return out + "%"
}

// TaxOn is the tax withheld on an income payment at a rate, rounded half up to
// the centavo in integer arithmetic.
func TaxOn(base Centavos, rate Bps) Centavos {
	return Centavos((int64(base)*int64(rate) + 5000) / 10000)
}
