// Package money provides exact, integer-based monetary amounts.
// Floats are never used for money anywhere in taxfold.
package money

import (
	"errors"
	"fmt"
	"strings"
)

// Amount is a value in minor units (cents) of a single ISO 4217 currency.
type Amount struct {
	Minor    int64
	Currency string
}

// ErrCurrencyMismatch is returned when combining amounts in different currencies.
var ErrCurrencyMismatch = errors.New("money: currency mismatch")

// New returns an Amount of minor units in currency.
func New(minor int64, currency string) Amount {
	return Amount{Minor: minor, Currency: strings.ToUpper(currency)}
}

// Parse reads a decimal string such as "1270.00", "-3.5" or "1,234.56".
// It accepts at most two decimal places and rejects anything ambiguous.
func Parse(s, currency string) (Amount, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return Amount{}, errors.New("money: empty amount")
	}
	neg := false
	switch s[0] {
	case '-':
		neg, s = true, s[1:]
	case '+':
		s = s[1:]
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" || len(frac) > 2 || (hasDot && frac == "") {
		return Amount{}, fmt.Errorf("money: invalid amount %q", s)
	}
	frac += strings.Repeat("0", 2-len(frac))
	var minor int64
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return Amount{}, fmt.Errorf("money: invalid amount %q", s)
		}
		if minor > (1<<63-1-9)/10 {
			return Amount{}, fmt.Errorf("money: amount %q overflows", s)
		}
		minor = minor*10 + int64(r-'0')
	}
	if neg {
		minor = -minor
	}
	return New(minor, currency), nil
}

// Add returns a+b. Both must share a currency.
func (a Amount) Add(b Amount) (Amount, error) {
	if a.Currency != b.Currency {
		return Amount{}, ErrCurrencyMismatch
	}
	return New(a.Minor+b.Minor, a.Currency), nil
}

// Sub returns a-b. Both must share a currency.
func (a Amount) Sub(b Amount) (Amount, error) {
	if a.Currency != b.Currency {
		return Amount{}, ErrCurrencyMismatch
	}
	return New(a.Minor-b.Minor, a.Currency), nil
}

// MulRate multiplies by a rate given in basis points (3300 = 33%),
// rounding half away from zero to the nearest minor unit.
func (a Amount) MulRate(bps int64) Amount {
	p := a.Minor * bps
	q, r := p/10000, p%10000
	if r >= 5000 {
		q++
	} else if r <= -5000 {
		q--
	}
	return New(q, a.Currency)
}

// String formats the amount as "EUR 1270.00".
// Decimal formats the amount without its currency, e.g. "-12.50".
func (a Amount) Decimal() string {
	sign, m := "", a.Minor
	if m < 0 {
		sign, m = "-", -m
	}
	return fmt.Sprintf("%s%d.%02d", sign, m/100, m%100)
}

func (a Amount) String() string {
	sign, m := "", a.Minor
	if m < 0 {
		sign, m = "-", -m
	}
	return fmt.Sprintf("%s %s%d.%02d", a.Currency, sign, m/100, m%100)
}
