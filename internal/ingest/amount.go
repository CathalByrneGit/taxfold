package ingest

import (
	"fmt"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/money"
)

// ParseAmount reads an amount as banks write it (see parseAmount).
func ParseAmount(s, currency string) (money.Amount, error) { return parseAmount(s, currency) }

// ParseQty reads a non-negative decimal quantity into fixed point (8 decimals).
func ParseQty(s string) (int64, error) { return parseQty(s) }

// parseAmount reads amounts as banks write them: "1,234.56", "1.234,56",
// "€12.00", "-3,50", "(12.00)". A lone comma followed by exactly two digits is
// a decimal comma; followed by three digits it is a thousands separator.
func parseAmount(s, currency string) (money.Amount, error) {
	s = strings.TrimSpace(s)
	neg := false
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg, s = true, s[1:len(s)-1]
	}
	for _, sym := range []string{"€", "EUR", "£", "$", "kr", " ", " "} {
		s = strings.ReplaceAll(s, sym, "")
	}
	dot, comma := strings.LastIndex(s, "."), strings.LastIndex(s, ",")
	switch {
	case dot >= 0 && comma >= 0 && comma > dot: // 1.234,56
		s = strings.ReplaceAll(s, ".", "")
		s = strings.Replace(s, ",", ".", 1)
	case dot >= 0 && comma >= 0: // 1,234.56
		s = strings.ReplaceAll(s, ",", "")
	case comma >= 0 && len(s)-comma-1 <= 2 && strings.Count(s, ",") == 1: // 3,50
		s = strings.Replace(s, ",", ".", 1)
	default: // 1,234 or plain
		s = strings.ReplaceAll(s, ",", "")
	}
	a, err := money.Parse(s, currency)
	if err != nil {
		return money.Amount{}, err
	}
	if neg {
		a.Minor = -a.Minor
	}
	return a, nil
}

// optionalAmount parses s, treating an empty cell as zero.
func optionalAmount(s, currency string) (money.Amount, error) {
	if strings.TrimSpace(s) == "" {
		return money.New(0, currency), nil
	}
	return parseAmount(s, currency)
}

// parseDate tries each layout and returns the canonical YYYY-MM-DD form.
func parseDate(s string, layouts ...string) (string, error) {
	s = strings.TrimSpace(s)
	// ISO dates (as Excel cells are read) cannot be misread, so every format accepts them.
	layouts = append(layouts[:len(layouts):len(layouts)], "2006-01-02")
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.Format("2006-01-02"), nil
		}
		// Allow a trailing time part, e.g. "2026-01-05 10:22:11".
		if len(s) > len(l) {
			if t, err := time.Parse(l, s[:len(l)]); err == nil {
				return t.Format("2006-01-02"), nil
			}
		}
	}
	return "", fmt.Errorf("unrecognised date %q", s)
}

// parseQty reads a decimal quantity into fixed point with 8 decimals.
func parseQty(s string) (int64, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" && frac == "" || len(frac) > 8 {
		return 0, fmt.Errorf("invalid quantity %q", s)
	}
	frac += strings.Repeat("0", 8-len(frac))
	var q int64
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("invalid quantity %q", s)
		}
		q = q*10 + int64(r-'0')
	}
	return q, nil
}
