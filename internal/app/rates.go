package app

import (
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"strconv"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
)

// ValueRates is a year's USC and PRSI rates the person entered, for a year
// taxfold's tables do not have yet (rates are published each autumn in the
// Budget). Revenue publishes no machine-readable rates, so they are entered
// by hand with the page they came from, never fetched (AGENTS.md #3, #8).
const ValueRates = "rates"

// RatesForm is a year's rates as typed.
type RatesForm struct {
	Year      int    `json:"year"`
	USCExempt string `json:"usc_exempt"` // euro, e.g. "13000"
	USCBands  string `json:"usc_bands"`  // "12012:0.5, 28700:2, 70044:3, :8" (limit in euro : rate in percent; the last has no limit)
	PRSI      string `json:"prsi"`       // percent on unearned income for the year, e.g. "4.35"
	Source    string `json:"source"`     // the Revenue or gov.ie page the rates came from
	Note      string `json:"note"`
}

// Rates is a stored RatesForm (checked).
type Rates struct {
	ID string `json:"id,omitempty"`
	RatesForm
}

// AddRates checks and stores a year's USC and PRSI rates. A year taxfold
// already has rates for is refused: entered rates only fill gaps.
func (a *App) AddRates(f RatesForm) (Value, error) {
	f.Source, f.Note = strings.TrimSpace(f.Source), strings.TrimSpace(f.Note)
	if _, err := ratesFor(Rates{RatesForm: f}); err != nil {
		return Value{}, err
	}
	rules, err := ie.For(f.Year)
	if err != nil {
		return Value{}, err
	}
	if len(rules.USCBands) > 0 && rules.PRSIUnearned.ID != "" {
		return Value{}, fmt.Errorf("taxfold already has sourced USC and PRSI rates for %d; entered rates only fill a year it does not have", f.Year)
	}
	for _, r := range a.activeRates() {
		if r.Year == f.Year {
			return Value{}, fmt.Errorf("you entered rates for %d already (%s); remove them first", f.Year, r.ID)
		}
	}
	return a.addValue(ValueRates, Rates{RatesForm: f})
}

func (a *App) activeRates() []Rates {
	var out []Rates
	for _, in := range a.S.Inputs() {
		if in.Kind != ValueRates || in.RemovedAt != "" {
			continue
		}
		var r Rates
		if json.Unmarshal(in.Body, &r) == nil {
			r.ID = in.ID
			out = append(out, r)
		}
	}
	return out
}

func ratesSummary(r Rates) string {
	return fmt.Sprintf("%d USC: none at or below €%s, bands %s; PRSI on unearned income %s%% (source %s)", r.Year, r.USCExempt, r.USCBands, r.PRSI, r.Source)
}

// enteredRates returns the person's rates for a year, as rule values.
func (a *App) enteredRates(year int) *ie.EnteredRates {
	for _, r := range a.activeRates() {
		if r.Year == year {
			if e, err := ratesFor(r); err == nil {
				return e
			}
		}
	}
	return nil
}

// ratesFor checks a rates entry and turns it into rule values.
func ratesFor(r Rates) (*ie.EnteredRates, error) {
	if r.Year < 2020 || r.Year > 2100 {
		return nil, fmt.Errorf("year %d is not plausible", r.Year)
	}
	u, err := url.Parse(r.Source)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("give the https page the rates came from (Revenue or gov.ie), so the report can cite it")
	}
	id := func(s string) string { return fmt.Sprintf("input.%s.%s", r.ID, s) }
	label := func(s string) string { return s + " (entered by you)" }
	exempt, err := ingest.ParseAmount(r.USCExempt, "EUR")
	if err != nil || exempt.Minor <= 0 {
		return nil, fmt.Errorf("USC exemption limit %q: give euro, e.g. 13000", r.USCExempt)
	}
	e := &ie.EnteredRates{USCExempt: ie.Value{ID: id("usc.exempt"), Label: label("USC: no USC if total income is at or below"), Value: exempt.Minor, Unit: "EUR cents", Source: r.Source}}
	var prev int64
	parts := strings.Split(r.USCBands, ",")
	for i, p := range parts {
		lim, rate, ok := strings.Cut(strings.TrimSpace(p), ":")
		if !ok {
			return nil, fmt.Errorf("USC band %q: write limit:rate, e.g. 12012:0.5 (the last band has no limit, e.g. :8)", p)
		}
		bps, err := percentToBps(rate)
		if err != nil {
			return nil, fmt.Errorf("USC band %q: %w", p, err)
		}
		band := ie.USCBand{Rate: ie.Value{ID: id(fmt.Sprintf("usc.rate%d", i+1)), Label: label(fmt.Sprintf("USC rate on band %d", i+1)), Value: bps, Unit: "bps", Source: r.Source}}
		last := i == len(parts)-1
		switch {
		case last && strings.TrimSpace(lim) != "":
			return nil, fmt.Errorf("the last USC band has no limit: write it as :rate")
		case !last:
			l, err := ingest.ParseAmount(lim, "EUR")
			if err != nil || l.Minor <= prev {
				return nil, fmt.Errorf("USC band limits must rise: %q", lim)
			}
			prev = l.Minor
			band.Upto = ie.Value{ID: id(fmt.Sprintf("usc.band%d", i+1)), Label: label(fmt.Sprintf("USC band %d: income up to", i+1)), Value: l.Minor, Unit: "EUR cents", Source: r.Source}
		}
		e.USCBands = append(e.USCBands, band)
	}
	if len(e.USCBands) < 2 {
		return nil, fmt.Errorf("give the USC bands, e.g. 12012:0.5, 28700:2, 70044:3, :8")
	}
	ppm, err := percentToPPM(r.PRSI)
	if err != nil {
		return nil, fmt.Errorf("PRSI %q: %w", r.PRSI, err)
	}
	e.PRSIUnearned = ie.Value{ID: id("prsi.unearned"), Label: label(fmt.Sprintf("PRSI on unearned income for %d", r.Year)), Value: ppm, Unit: "ppm", Source: r.Source}
	return e, nil
}

func percentToBps(s string) (int64, error) {
	v, err := scaledPercent(s, 100)
	if err != nil || v > 10000 {
		return 0, fmt.Errorf("rate %q: give a percentage such as 0.5 or 8 (at most two decimals)", s)
	}
	return v, nil
}

func percentToPPM(s string) (int64, error) {
	v, err := scaledPercent(s, 10000)
	if err != nil || v <= 0 || v > 200000 {
		return 0, fmt.Errorf("give a percentage such as 4.35 (at most four decimals)")
	}
	return v, nil
}

// scaledPercent reads a percentage exactly and scales it (100 for basis
// points, 10000 for parts per million), refusing more precision than fits.
func scaledPercent(s string, scale int64) (int64, error) {
	s = strings.TrimSuffix(strings.TrimSpace(s), "%")
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() < 0 || strings.ContainsAny(s, "eE/") {
		return 0, fmt.Errorf("not a number")
	}
	r.Mul(r, big.NewRat(scale, 1))
	if !r.IsInt() {
		return 0, fmt.Errorf("too many decimals")
	}
	return strconv.ParseInt(r.Num().String(), 10, 64)
}
