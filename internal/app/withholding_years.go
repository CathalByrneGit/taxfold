package app

import (
	"errors"
	"fmt"
)

// SetDividendWithholdingFrom records that an institution's foreign dividends
// had a different answer to "was tax taken abroad?" from 1 January of a year
// onwards. An empty value removes the change for that year.
func (a *App) SetDividendWithholdingFrom(institution string, year int, value string) error {
	if institution == "" {
		return errors.New("name the institution")
	}
	if year < 1990 || year > 2100 {
		return fmt.Errorf("year %d: give a year such as 2025", year)
	}
	set := a.S.Settings()
	years := map[int]string{}
	for y, v := range set.DividendWithholdingFrom[institution] {
		years[y] = v
	}
	if value == "" {
		delete(years, year)
	} else {
		v, err := ParseWithholding(value)
		if err != nil {
			return err
		}
		if v == "" {
			v = "unknown"
		}
		years[year] = v
	}
	all := map[string]map[int]string{}
	for inst, ys := range set.DividendWithholdingFrom {
		all[inst] = ys
	}
	if len(years) == 0 {
		delete(all, institution)
	} else {
		all[institution] = years
	}
	set.DividendWithholdingFrom = all
	return a.S.UpdateSettings(set)
}
