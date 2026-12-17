// Package app is the one place the CLI and the web app call into. Handlers and
// commands stay thin; behaviour lives here and below (AGENTS.md #9, #10).
package app

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/checks"
	"github.com/CathalByrneGit/taxfold/internal/classify"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/store"
	"github.com/CathalByrneGit/taxfold/internal/store/sqlite"
)

// App wraps a store.
type App struct {
	S store.Store
	// Dir is the profile directory (blobs are kept under it).
	Dir string
	// Version is the taxfold version, recorded in what the app writes out.
	Version string
	// Now is the clock, for "today" in deadlines and checks. Tests set it.
	Now func() time.Time
	// HTTP and FXSource are for fetching exchange rates; tests set them.
	HTTP     *http.Client
	FXSource string
	// PriceSource overrides where live crypto prices come from; tests set it.
	// SharePriceSource overrides where share prices are fetched from (tests).
	SharePriceSource string
	PriceSource      string
}

func (a *App) now() time.Time {
	if a.Now == nil {
		return time.Now()
	}
	return a.Now()
}

// Open opens the profile at dir with the SQLite backend.
func Open(dir string) (*App, error) {
	s, err := sqlite.Open(dir)
	if err != nil {
		return nil, err
	}
	return &App{S: s, Dir: dir}, nil
}

// Close closes the store.
func (a *App) Close() error { return a.S.Close() }

// Import stores a file and re-runs classification rules on untouched records.
func (a *App) Import(name string, raw []byte, profile string) (*store.ImportOutcome, error) {
	out, err := a.S.Import(name, raw, profile, a.customProfiles()...)
	if err != nil {
		return nil, err
	}
	if !out.Duplicate {
		if _, err := a.S.ApplyRules(classify.Suggest); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// AllYears, given as the year to RecordsIn, TradesIn or RecordsView, means
// every year.
const AllYears = 0

// RecordsIn returns a tax year's records (or AllYears), all kinds if kind is empty.
// The result is never nil (AGENTS.md #9).
func (a *App) RecordsIn(year int, kind model.Kind) []model.Record {
	out := []model.Record{}
	for _, r := range a.records() {
		if (year == AllYears || r.Year() == year) && (kind == "" || r.Kind == kind) {
			out = append(out, r)
		}
	}
	return out
}

// TradesIn returns a tax year's trades (or AllYears). The result is never nil.
func (a *App) TradesIn(year int) []model.Trade {
	out := []model.Trade{}
	for _, t := range a.trades() {
		if year == AllYears || t.Year() == year {
			out = append(out, t)
		}
	}
	return out
}

// QueueKind validates kind and queues a change to a record's classification.
// Nothing changes until the person applies the queue (AGENTS.md #6).
func (a *App) QueueKind(id, kind string) error {
	k, err := model.ParseKind(kind)
	if err != nil {
		return err
	}
	return a.S.QueueEdit(id, k)
}

// Unqueue drops the queued change for one record; nothing else changes.
func (a *App) Unqueue(id string) error { return a.S.UnqueueEdit(id) }

// Report computes a tax year.
func (a *App) Report(year int) (*ie.Result, error) { return a.report(year) }

// report computes a year; extra are trades already in euro that are not
// stored (a sale the person is only considering).
func (a *App) report(year int, extra ...model.Trade) (*ie.Result, error) {
	res, _, _, err := a.compute(year, extra...)
	return res, err
}

// compute is report, also returning the euro records and trades it used.
func (a *App) compute(year int, extra ...model.Trade) (res *ie.Result, recs []model.Record, trades []model.Trade, err error) {
	trades, flags, rule, err := a.toEUR(a.trades())
	if err != nil {
		return nil, nil, nil, err
	}
	trades, priceRule, err := a.applyPrices(trades)
	if err != nil {
		return nil, nil, nil, err
	}
	trades = append(trades, extra...)
	recs, payRule, err := a.recordsToEUR(a.records())
	if err != nil {
		return nil, nil, nil, err
	}
	reorgs := a.activeReorgs()
	res, err = ie.Compute(year, recs, trades, a.S.Settings(), ie.Inputs{Reorgs: reorgs, Rates: a.enteredRates(year)})
	if err != nil {
		return nil, nil, nil, err
	}
	res.Flags = append(res.Flags, flags...)
	var est []string
	for _, r := range recs {
		if r.Profile == "entered" && r.Year() == year {
			est = append(est, r.ID)
		}
	}
	if len(est) > 0 {
		res.Flags = append(res.Flags, ie.Flag{ID: "savings.estimated",
			Message: fmt.Sprintf("%d interest payment(s) in %d are worked out from savings accounts you entered (amount, rate and dates), not from a statement. Check them against the bank's annual interest certificate before filing.", len(est), year),
			Refs:    est})
	}
	for _, r := range []*ie.Value{rule, payRule, priceRule, a.editRule()} {
		if r != nil {
			res.Rules = append(res.Rules, *r)
		}
	}
	if len(reorgs) > 0 {
		ids := make([]string, len(reorgs))
		for i, r := range reorgs {
			ids[i] = r.ID
		}
		res.Rules = append(res.Rules, ie.Value{ID: "input.reorgs", Value: int64(len(reorgs)), Unit: "entries",
			Label:  "Mergers and spin-offs resolved with the market values you entered (" + strings.Join(ids, ", ") + "; cost split by value, TCA 1997 s584)",
			Source: "your entries: `taxfold value list`"})
	}
	return res, recs, trades, nil
}

// Years returns tax years that have data and are supported, newest first.
func (a *App) Years() []int {
	seen := map[int]bool{}
	for _, r := range a.records() {
		seen[r.Year()] = true
	}
	for _, t := range a.trades() {
		seen[t.Year()] = true
	}
	var out []int
	ys := ie.Years()
	for i := len(ys) - 1; i >= 0; i-- {
		if seen[ys[i]] {
			out = append(out, ys[i])
		}
	}
	if len(out) == 0 {
		// Nothing imported: the current tax year, or the newest with rules.
		y := a.now().Year()
		if _, err := ie.For(y); err != nil {
			y = ys[len(ys)-1]
		}
		out = append(out, y)
	}
	return out
}

// Explanation is the full evidence chain behind a figure.
type Explanation struct {
	Figure  ie.Figure      `json:"figure"`
	Records []model.Record `json:"records"`
	Trades  []model.Trade  `json:"trades"`
	Rules   []ie.Value     `json:"rules"`
	Files   []store.File   `json:"files"`
}

// Explain resolves a figure's sources and rules.
func (a *App) Explain(year int, id string) (*Explanation, error) {
	res, err := a.Report(year)
	if err != nil {
		return nil, err
	}
	f, ok := res.Figure(id)
	if !ok {
		var ids []string
		for _, f := range res.Figures {
			ids = append(ids, f.ID)
		}
		return nil, fmt.Errorf("no figure %q in %d (have: %s)", id, year, strings.Join(ids, ", "))
	}
	// Lists are [], never null (AGENTS.md #9).
	ex := &Explanation{Figure: f, Records: []model.Record{}, Trades: []model.Trade{}, Rules: []ie.Value{}, Files: []store.File{}}
	if ex.Figure.Sources == nil {
		ex.Figure.Sources = []string{}
	}
	if ex.Figure.Rules == nil {
		ex.Figure.Rules = []string{}
	}
	want := map[string]bool{}
	for _, s := range f.Sources {
		want[s] = true
	}
	hashes := map[string]bool{}
	for _, r := range a.records() {
		if want[r.ID] {
			ex.Records = append(ex.Records, r)
			hashes[r.FileHash] = true
		}
	}
	for _, t := range a.trades() {
		if want[t.ID] {
			ex.Trades = append(ex.Trades, t)
			hashes[t.FileHash] = true
		}
	}
	for _, file := range a.S.Files() {
		if hashes[file.Hash] {
			ex.Files = append(ex.Files, file)
		}
	}
	rules := map[string]bool{}
	for _, r := range f.Rules {
		rules[r] = true
	}
	for _, v := range res.Rules {
		if rules[v.ID] {
			ex.Rules = append(ex.Rules, v)
		}
	}
	return ex, nil
}

// ParseTri reads yes/no/unknown.
func ParseTri(s string) (model.Tri, error) {
	switch t := model.Tri(strings.ToLower(s)); t {
	case model.Yes, model.No, model.TriUnknown:
		return t, nil
	}
	return "", fmt.Errorf("want yes, no or unknown, got %q", s)
}

// Institutions lists institutions seen in imported records.
func (a *App) Institutions() []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range a.records() {
		if !seen[r.Institution] {
			seen[r.Institution] = true
			out = append(out, r.Institution)
		}
	}
	return out
}

// PercentToBps converts a percentage such as 35 or 37.5 to basis points.
// It accepts 0 (meaning "use the law") up to 100, with at most two decimals.
func PercentToBps(p float64) (int64, error) {
	if p < 0 || p > 100 {
		return 0, fmt.Errorf("rate %.2f%% is out of range (0 to 100)", p)
	}
	bps := int64(p*100 + 0.5)
	if diff := p*100 - float64(bps); diff > 0.001 || diff < -0.001 {
		return 0, fmt.Errorf("rate %v%%: use at most two decimals", p)
	}
	return bps, nil
}

// BpsToPercent formats basis points as a percentage.
func BpsToPercent(bps int64) string {
	if bps%100 == 0 {
		return fmt.Sprintf("%d%%", bps/100)
	}
	return fmt.Sprintf("%d.%02d%%", bps/100, bps%100)
}

// Checks looks for signs that a year's records are incomplete, as of today.
func (a *App) Checks(year int) checks.Result {
	return checks.Run(year, a.now().Format(model.DateLayout), a.S.Records())
}

// SetDividendWithholding records who withheld tax on an institution's foreign
// dividends: a country with a treaty rate (e.g. "US"), "none", or "unknown".
func (a *App) SetDividendWithholding(institution, value string) error {
	v, err := ParseWithholding(value)
	if err != nil {
		return fmt.Errorf("withholding for %s: %w", institution, err)
	}
	set := a.S.Settings()
	if set.DividendWithholding == nil {
		set.DividendWithholding = map[string]string{}
	}
	if v == "" {
		delete(set.DividendWithholding, institution)
	} else {
		set.DividendWithholding[institution] = v
	}
	return a.S.UpdateSettings(set)
}

// ParseWithholding validates a withholding setting: a treaty country code,
// "none", or "unknown"/"" (returned as "").
func ParseWithholding(value string) (string, error) {
	v := strings.TrimSpace(value)
	switch strings.ToLower(v) {
	case "unknown", "":
		return "", nil
	case "none":
		return "none", nil
	}
	v = strings.ToUpper(v)
	for _, c := range ie.TreatyCountries() {
		if c == v {
			return v, nil
		}
	}
	return "", fmt.Errorf("want none, unknown or one of %v, got %q", ie.TreatyCountries(), value)
}

// DividendInstitutions lists institutions that paid foreign dividends.
func (a *App) DividendInstitutions() []string {
	seen := map[string]bool{}
	out := []string{}
	for _, r := range a.S.Records() {
		if r.Kind == model.KindDividendForeign && !seen[r.Institution] {
			seen[r.Institution] = true
			out = append(out, r.Institution)
		}
	}
	return out
}

// FilingSheet maps the year's figures onto the lines of the forms to file.
func (a *App) FilingSheet(year int) (*ie.Sheet, error) {
	res, recs, trades, err := a.compute(year)
	if err != nil {
		return nil, err
	}
	return ie.FilingSheet(res, recs, trades, a.S.Settings())
}

// DataYears lists every year with records or trades, newest first, including
// years taxfold has no tax rules for. The result is never nil.
func (a *App) DataYears() []int {
	seen := map[int]bool{}
	for _, r := range a.records() {
		seen[r.Year()] = true
	}
	for _, t := range a.trades() {
		seen[t.Year()] = true
	}
	out := []int{}
	for y := range seen {
		out = append(out, y)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(out)))
	return out
}
