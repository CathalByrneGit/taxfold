package app

import (
	"fmt"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
)

// SetYearIncome records pay and tax rate for a year that differs from the
// usual ones. Either may be empty, meaning the usual; both empty removes the
// year. rate is "20", "40" or a rate band such as "single".
func (a *App) SetYearIncome(year int, pay, rate string) error {
	if _, err := ie.For(year); err != nil {
		return err
	}
	var y model.YearIncome
	if t := strings.TrimSpace(pay); t != "" {
		cents, err := parseEuroCents(t)
		if err != nil {
			return err
		}
		if cents <= 0 {
			return fmt.Errorf("pay for %d: give an amount above zero, or leave it empty", year)
		}
		y.PAYECents = cents
	}
	switch r := strings.TrimSpace(rate); {
	case r == "" || r == "20" || r == "40" || model.ValidBand(r):
		y.Rate = r
	default:
		return fmt.Errorf("rate %q: use 20, 40, single, single_parent or married_one", r)
	}
	set := a.S.Settings()
	next := map[int]model.YearIncome{}
	for k, v := range set.IncomeYears {
		next[k] = v
	}
	if y == (model.YearIncome{}) {
		delete(next, year)
	} else {
		next[year] = y
	}
	set.IncomeYears = next
	return a.S.UpdateSettings(set)
}
