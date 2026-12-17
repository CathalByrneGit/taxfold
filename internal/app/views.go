package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

// This file holds what the web app's pages show and save (served by the
// JSON API), so handlers stay thin (AGENTS.md #10).

// SettingsView is everything the Settings page shows.
type SettingsView struct {
	Settings        model.Settings   `json:"settings"`
	Institutions    []InstitutionTri `json:"institutions"`     // DIRT at source, per institution
	DividendInsts   []DividendInst   `json:"dividend_insts"`   // foreign tax on dividends, per institution
	ExitRate        string           `json:"exit_rate"`        // the override in percent, "" for the law
	LawRates        []ie.Value       `json:"law_rates"`        // exit tax by year
	TreatyCountries []string         `json:"treaty_countries"` // choices for dividend withholding
	PAYEIncome      string           `json:"paye_income"`      // euro, "" if not given
	Model           ModelStatus      `json:"model"`
	FX              FXStatus         `json:"fx"`
}

// InstitutionTri is one institution's DIRT answer.
type InstitutionTri struct {
	Name       string    `json:"name"`
	Value      model.Tri `json:"value"`
	AssumeDIRT bool      `json:"assume_dirt"` // an Irish bank: assumed deducted when unknown
}

// DividendInst is one institution's dividend withholding answer ("" unknown).
type DividendInst struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// From holds later answers by first tax year.
	From map[int]string `json:"from,omitempty"`
}

// SettingsView gathers the Settings page.
func (a *App) SettingsView() SettingsView {
	set := a.S.Settings()
	v := SettingsView{Settings: set, Institutions: []InstitutionTri{}, DividendInsts: []DividendInst{}, LawRates: []ie.Value{},
		TreatyCountries: ie.TreatyCountries(), Model: a.ModelStatus(), FX: a.FXStatus()}
	for _, n := range a.Institutions() {
		t := set.DIRTAtSource[n]
		if t == "" {
			t = model.TriUnknown
		}
		v.Institutions = append(v.Institutions, InstitutionTri{n, t, ie.AssumesDIRT(n)})
	}
	for _, n := range a.DividendInstitutions() {
		v.DividendInsts = append(v.DividendInsts, DividendInst{n, set.DividendWithholding[n], set.DividendWithholdingFrom[n]})
	}
	if set.ExitTaxRateBps > 0 {
		v.ExitRate = strings.TrimSuffix(BpsToPercent(set.ExitTaxRateBps), "%")
	}
	for _, y := range ie.Years() {
		if r, err := ie.For(y); err == nil {
			v.LawRates = append(v.LawRates, r.ExitTaxRate)
		}
	}
	if set.PAYEIncomeCents > 0 {
		v.PAYEIncome = fmt.Sprintf("%d.%02d", set.PAYEIncomeCents/100, set.PAYEIncomeCents%100)
	}
	return v
}

// SettingsForm is the Settings page's main form, as text fields.
type SettingsForm struct {
	PAYE          bool              `json:"paye"`
	Marginal      string            `json:"marginal"` // "20", "40", a rate band such as "single", or "" (not set)
	PAYEIncome    string            `json:"paye_income"`
	RewardsIncome string            `json:"rewards_income"` // "yes", "no" or ""
	ExitRate      string            `json:"exit_rate"`      // percent, "" for the law
	DIRT          map[string]string `json:"dirt"`           // institution -> yes|no|unknown
	Withholding   map[string]string `json:"withholding"`    // institution -> country|none|unknown
}

// SaveSettings checks every field and saves them together, or none.
func (a *App) SaveSettings(f SettingsForm) error {
	set := a.S.Settings()
	set.PAYE = f.PAYE
	set.RateBand = ""
	switch strings.TrimSpace(f.Marginal) {
	case model.BandSingle, model.BandSingleParent, model.BandMarriedOne:
		set.RateBand, set.MarginalRateBps = strings.TrimSpace(f.Marginal), 0
	case "20":
		set.MarginalRateBps = 2000
	case "40":
		set.MarginalRateBps = 4000
	case "", "0":
		set.MarginalRateBps = 0
	default:
		return fmt.Errorf("marginal rate must be 20 or 40, got %q", f.Marginal)
	}
	set.PAYEIncomeCents = 0
	if t := strings.TrimSpace(f.PAYEIncome); t != "" {
		cents, err := parseEuroCents(t)
		if err != nil {
			return err
		}
		set.PAYEIncomeCents = cents
	}
	switch v := model.Tri(strings.ToLower(strings.TrimSpace(f.RewardsIncome))); v {
	case model.Yes, model.No:
		set.RewardsIncome = v
	case "", model.TriUnknown:
		set.RewardsIncome = ""
	default:
		return fmt.Errorf("rewards income must be yes, no or unknown, got %q", f.RewardsIncome)
	}
	set.ExitTaxRateBps = 0
	if t := strings.TrimSpace(f.ExitRate); t != "" {
		p, err := strconv.ParseFloat(t, 64)
		if err == nil {
			set.ExitTaxRateBps, err = PercentToBps(p)
		}
		if err != nil {
			return fmt.Errorf("exit tax rate: %w", err)
		}
	}
	if set.DIRTAtSource == nil {
		set.DIRTAtSource = map[string]model.Tri{}
	}
	for inst, v := range f.DIRT {
		t, err := ParseTri(v)
		if err != nil {
			return fmt.Errorf("DIRT at %s: %w", inst, err)
		}
		set.DIRTAtSource[inst] = t
	}
	for inst, v := range f.Withholding {
		w, err := ParseWithholding(v)
		if err != nil {
			return fmt.Errorf("withholding for %s: %w", inst, err)
		}
		if set.DividendWithholding == nil {
			set.DividendWithholding = map[string]string{}
		}
		if w == "" {
			delete(set.DividendWithholding, inst)
		} else {
			set.DividendWithholding[inst] = w
		}
	}
	return a.S.UpdateSettings(set)
}

func parseEuroCents(text string) (int64, error) {
	amt, err := ingest.ParseAmount(text, "EUR")
	if err != nil || amt.Minor < 0 {
		return 0, fmt.Errorf("gross pay %q: give euro for the year, e.g. 55000", text)
	}
	return amt.Minor, nil
}

// ReviewRow is a queued change with the record it changes.
type ReviewRow struct {
	Edit   store.Edit   `json:"edit"`
	Record model.Record `json:"record"`
}

// ReviewView is the Review page: queued changes, and how many records in
// the year are still unclassified and not queued.
type ReviewView struct {
	Rows    []ReviewRow `json:"rows"`
	Unknown int         `json:"unknown"`
	// Mergers is how many mergers that gave new shares have no reorganisation
	// entered yet. Their cash is not counted in Unknown: it is settled there.
	Mergers int         `json:"mergers"`
	Model   ModelStatus `json:"model"`
}

// ReviewView gathers the Review page for a year.
func (a *App) ReviewView(year int) ReviewView {
	v := ReviewView{Rows: []ReviewRow{}, Model: a.ModelStatus()}
	queued := map[string]bool{}
	for _, e := range a.S.Queue() {
		rec, _ := a.S.Record(e.RecordID)
		v.Rows = append(v.Rows, ReviewRow{e, rec})
		queued[e.RecordID] = true
	}
	for _, rec := range a.RecordsIn(year, model.KindUnknown) {
		if !queued[rec.ID] && !strings.Contains(rec.Description, ingest.CashForShares) {
			v.Unknown++
		}
	}
	v.Mergers = len(a.unresolvedMergers())
	return v
}

// RecordsView is the Records page: a year's records (optionally one kind),
// the changes queued for them, its trades and the kinds to choose from.
type RecordsView struct {
	Records []model.Record        `json:"records"`
	Queued  map[string]model.Kind `json:"queued"` // record ID -> queued kind
	Trades  []model.Trade         `json:"trades"`
	Kinds   []model.Kind          `json:"kinds"`
	Names   map[string]string     `json:"names"` // ISIN -> product name, where known
	Edits   map[string]TradeEdit  `json:"edits"` // trade ID -> the person's correction
}

// RecordsView gathers the Records page.
func (a *App) RecordsView(year int, kind model.Kind) RecordsView {
	v := RecordsView{Records: a.RecordsIn(year, kind), Queued: map[string]model.Kind{}, Trades: a.TradesIn(year), Kinds: model.Kinds, Names: a.AssetNames(), Edits: a.tradeEdits()}
	// Trades left out of the calculations are still listed, so they can be put back.
	for _, t := range a.S.Trades() {
		if e, ok := v.Edits[t.ID]; ok && e.Side == sideExcluded && (year == AllYears || t.Year() == year) {
			v.Trades = append(v.Trades, t)
		}
	}
	for _, e := range a.S.Queue() {
		v.Queued[e.RecordID] = e.To
	}
	return v
}

// ProfileInfo describes a file format for display (ingest.Profile holds
// functions, so it is not shown directly).
type ProfileInfo struct {
	Name        string   `json:"name"`
	Institution string   `json:"institution"`
	Verified    bool     `json:"verified"`
	Custom      bool     `json:"custom"`
	Headers     []string `json:"headers"`
	Notes       string   `json:"notes"`
}

// ProfileInfos lists the formats taxfold can read, built-in and the person's own.
func (a *App) ProfileInfos() []ProfileInfo {
	out := []ProfileInfo{}
	for _, p := range a.Profiles() {
		h := p.Headers
		if h == nil {
			h = []string{}
		}
		out = append(out, ProfileInfo{p.Name, p.Institution, p.Verified, p.Custom, h, p.Notes})
	}
	return out
}

// ImportResult is one file's import, as a page shows it.
type ImportResult struct {
	File      string   `json:"file"`
	OK        bool     `json:"ok"`
	Duplicate bool     `json:"duplicate"`
	Profile   string   `json:"profile,omitempty"`
	Records   int      `json:"records"`
	Trades    int      `json:"trades"`
	Verified  bool     `json:"verified"`
	Warnings  []string `json:"warnings"`
	Message   string   `json:"message"`
}

// ImportOne imports a file and describes the outcome in plain words.
func (a *App) ImportOne(name string, raw []byte, profile string) ImportResult {
	r := ImportResult{File: name, Warnings: []string{}}
	o, err := a.Import(name, raw, profile)
	switch {
	case err != nil:
		r.Message = err.Error()
	case o.Duplicate:
		r.OK, r.Duplicate, r.Message = true, true, "already imported"
	default:
		r.OK, r.Profile, r.Records, r.Trades, r.Verified = true, o.Result.Profile, len(o.Result.Records), len(o.Result.Trades), o.Result.Verified
		if o.Result.Warnings != nil {
			r.Warnings = o.Result.Warnings
		}
		r.Message = fmt.Sprintf("%s, %d records, %d trades", o.Result.Profile, r.Records, r.Trades)
		if o.AlreadyImported > 0 {
			r.Message += fmt.Sprintf(" (%d rows already imported from an earlier export)", o.AlreadyImported)
		}
		if !o.Result.Verified {
			r.Message += " (unverified format: check the rows)"
		}
		if len(o.Result.Positions) > 0 {
			r.Message = fmt.Sprintf("%s, a snapshot of %d positions", o.Result.Profile, len(o.Result.Positions))
			r.Warnings = append(r.Warnings, a.ComparePositions(o.Result.Positions)...)
		}
	}
	return r
}

// ComparePositions checks a broker's snapshot of positions against the
// holdings taxfold has from the trades imported (by ISIN, or asset name).
func (a *App) ComparePositions(ps []ingest.Position) []string {
	res, err := a.Report(a.Years()[0])
	if err != nil {
		return []string{"positions not compared: " + err.Error()}
	}
	held := map[string]int64{}
	for _, h := range res.Holdings {
		held[h.Asset] += h.Qty
	}
	for _, t := range a.trades() { // funds are matched separately; count them from their trades
		if t.IsFund() {
			switch t.Side {
			case model.Buy:
				held[t.Asset] += t.Qty
			case model.Sell:
				held[t.Asset] -= t.Qty
			}
		}
	}
	var missing, differ []string
	matched := 0
	for _, p := range ps {
		q, ok := held[p.Asset]
		switch {
		case !ok || q == 0:
			missing = append(missing, fmt.Sprintf("%s (%s)", strings.TrimRight(p.Name, ". "), p.Asset))
		case q != p.Qty:
			differ = append(differ, fmt.Sprintf("%s: taxfold has %s, the snapshot %s", p.Asset, qtyText(q), qtyText(p.Qty)))
		default:
			matched++
		}
	}
	var out []string
	if len(missing) > 0 {
		out = append(out, fmt.Sprintf("%d position(s) have no purchases in taxfold, so their cost is unknown: %s. Import the broker's transactions for them", len(missing), strings.Join(missing, "; ")))
	}
	if len(differ) > 0 {
		out = append(out, "quantities differ (a trade or corporate action may be missing): "+strings.Join(differ, "; "))
	}
	if matched > 0 {
		out = append(out, fmt.Sprintf("%d position(s) match the holdings taxfold has", matched))
	}
	return out
}
