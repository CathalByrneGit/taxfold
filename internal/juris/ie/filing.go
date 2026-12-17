package ie

import (
	"fmt"
	"sort"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// The forms the filing sheet follows. Line numbers change from year to
// year, so each set names the year of the form it was read from; a later
// tax year uses the newest set and says so.
const (
	srcForm12_2025 = "https://www.revenue.ie/en/self-assessment-and-self-employment/documents/form12.pdf"
	srcForm11_2025 = "https://www.revenue.ie/en/self-assessment-and-self-employment/documents/form11.pdf"
	srcCG1_2025    = "https://www.revenue.ie/en/gains-gifts-and-inheritance/documents/formcg1.pdf"
	srcCG1Help     = "https://www.revenue.ie/en/gains-gifts-and-inheritance/documents/form-cg1-helpsheet.pdf"
	srcDeclareDep  = "https://www.revenue.ie/en/additional-incomes/dirt/how-do-you-declare-deposit-interest.aspx"
)

// formYears are the years whose paper forms the line numbers come from.
var formYears = []int{2025}

// Sheet is where each figure goes on the forms the person files, in the
// order the form asks for them.
type Sheet struct {
	Year     int      `json:"year"`
	FormYear int      `json:"form_year"` // the year of the forms the line numbers come from
	Forms    []string `json:"forms"`
	// FormSources links each form to the Revenue PDF the lines were read from.
	FormSources map[string]string `json:"form_sources"`
	Lines       []SheetLine       `json:"lines"`
	Notes       []string          `json:"notes"`
	Notice      string            `json:"notice"`
}

// SheetLine is one entry on a form.
type SheetLine struct {
	Form string `json:"form"` // "Form 12", "Form 11" or "CG1"
	Line string `json:"line"` // as the form numbers it, e.g. "Panel 23" or "403(c)"
	Text string `json:"text"` // the form's wording, shortened
	// Amount in euro; the forms take whole euro (taxfold shows cents).
	Amount *money.Amount `json:"amount,omitempty"`
	Count  int           `json:"count,omitempty"` // for "number of disposals"
	// Status: "enter" (taxfold knows the line), "check" (the line depends on
	// something taxfold does not know: Options and Note say what).
	Status  string   `json:"status"`
	Options []string `json:"options"`
	Note    string   `json:"note,omitempty"`
	Figures []string `json:"figures"` // figure IDs behind the amount (taxfold explain)
	Refs    []string `json:"refs"`    // record or trade IDs
	Source  string   `json:"source"`
}

// FilingSheet maps a computed year onto the forms. recs and trades are the
// euro records and trades the result was computed from (for per-institution
// and per-class splits). It never adds a figure the computation did not
// make, except splits and sums of those figures and the CGT lines the forms
// derive from them, each worked out as the form describes.
func FilingSheet(res *Result, recs []model.Record, trades []model.Trade, set model.Settings) (*Sheet, error) {
	rules, err := For(res.Year)
	if err != nil {
		return nil, err
	}
	sh := &Sheet{Year: res.Year, Lines: []SheetLine{}, Notes: []string{}, Notice: Notice}
	for _, y := range formYears {
		if y <= res.Year || sh.FormYear == 0 {
			sh.FormYear = y
		}
	}
	if sh.FormYear != res.Year {
		sh.Notes = append(sh.Notes, fmt.Sprintf("Line numbers are from Revenue's %d forms; Revenue renumbers lines some years, so check each against the %d form.", sh.FormYear, res.Year))
	}
	form11 := hasTask(res, "file.form11")
	income := "Form 12"
	src := srcForm12_2025
	if form11 {
		income, src = "Form 11", srcForm11_2025
	}
	sh.Forms = []string{income}
	sh.FormSources = map[string]string{income: src}
	fig := func(id string) (Figure, bool) { return res.Figure(id) }
	line := func(l SheetLine) {
		if l.Options == nil {
			l.Options = []string{}
		}
		if l.Figures == nil {
			l.Figures = []string{}
		}
		if l.Refs == nil {
			l.Refs = []string{}
		}
		if l.Form == "" {
			l.Form = income
		}
		if l.Source == "" {
			l.Source = src
		}
		sh.Lines = append(sh.Lines, l)
	}
	pick := func(f12, f11 string) string {
		if form11 {
			return f11
		}
		return f12
	}
	amt := func(m int64) *money.Amount { a := eur(m); return &a }
	byID := map[string]model.Record{}
	for _, r := range recs {
		byID[r.ID] = r
	}

	// Irish deposit interest with DIRT deducted: on the return only if you file one anyway.
	if f, ok := fig("interest.dirt_paid"); ok {
		line(SheetLine{Line: pick("Panel 23", "403(a)"), Text: "Gross deposit interest on which DIRT was deducted",
			Amount: amt(grossUp(f.Amount.Minor, rules.DIRTRate.Value)), Status: "enter", Figures: []string{f.ID}, Refs: f.Sources,
			Note:   "Gross, before DIRT: worked out from the amounts credited at the DIRT rate. Check it against the bank's interest statement. Needed only because you are filing a return anyway.",
			Source: srcDeclareDep})
	}
	// Interest without DIRT: the line depends on where the bank is.
	if f, ok := fig("interest.untaxed"); ok {
		for _, g := range groupByInstitution(f.Sources, byID, func(r model.Record) int64 { return r.Amount.Minor }) {
			line(SheetLine{Line: pick("Panel 23, 39 or 40(a)", "403(c), 307(a) or 304(a)"), Text: "Deposit interest received without DIRT: " + g.inst,
				Amount: amt(g.total), Status: "check", Figures: []string{f.ID}, Refs: g.ids,
				Options: []string{pick("Panel 23: an Irish bank that did not deduct DIRT", "403(c): an Irish bank that did not deduct DIRT"),
					pick("Panel 40(a): a bank in another EU or EEA country", "304(a): a bank in another EU or EEA country"),
					pick("Panel 39: a bank outside the EU, including the UK", "307(a): a bank outside the EU, including the UK")},
				Note: "taxfold does not know which country the bank is in: check the statement or the bank's terms."})
		}
	}
	// Irish dividends: gross, with the DWT credited from it.
	if f, ok := fig("dividends.irish.gross"); ok {
		note := "Gross, before dividend withholding tax."
		if d, ok := fig("dividends.irish.dwt"); ok {
			note += fmt.Sprintf(" The %s of DWT is credited against your tax; keep the dividend statements.", d.Amount)
		}
		line(SheetLine{Line: pick("Panel 25(a)(i)", "404(a)(i)"), Text: "Gross dividends from Irish resident companies (DWT deducted), not REITs",
			Amount: &f.Amount, Status: "enter", Figures: []string{f.ID}, Refs: f.Sources, Note: note + " A REIT dividend goes on (a)(ii) instead."})
	}
	// Foreign dividends: the line depends on the company's country.
	if f, ok := fig("dividends.foreign.gross"); ok {
		used, unknown, noRate := map[string]bool{}, map[string]bool{}, map[string]string{}
		type split struct{ gross, wht int64 }
		per := map[string]*split{}
		ids := map[string][]string{}
		for _, id := range f.Sources {
			r, ok := byID[id]
			if !ok {
				continue
			}
			g, w, _ := foreignDividend(r, set, rules, used, unknown, noRate, map[string]int64{})
			if per[r.Institution] == nil {
				per[r.Institution] = &split{}
			}
			per[r.Institution].gross += g
			per[r.Institution].wht += w
			ids[r.Institution] = append(ids[r.Institution], id)
		}
		insts := make([]string, 0, len(per))
		for i := range per {
			insts = append(insts, i)
		}
		sort.Strings(insts)
		figs := []string{f.ID}
		if _, ok := fig("dividends.foreign.tax_withheld"); ok {
			figs = append(figs, "dividends.foreign.tax_withheld")
		}
		for _, inst := range insts {
			s := per[inst]
			taxNote := ""
			if s.wht > 0 {
				taxNote = fmt.Sprintf(" Foreign tax to enter (creditable, up to the treaty rate): %s.", eur(s.wht))
			}
			if set.WithholdingFor(inst, res.Year) == "US" {
				line(SheetLine{Line: pick("Panel 31", "311"), Text: "Gross US dividends, and the foreign tax deducted: " + inst,
					Amount: amt(s.gross), Status: "enter", Figures: figs, Refs: ids[inst],
					Note: "You set this broker's dividends as US, withheld at the treaty rate." + taxNote})
				continue
			}
			line(SheetLine{Line: pick("Panel 30 to 33", "301, 311 to 313 or 318(b) / 319(b)"), Text: "Foreign dividends: " + inst,
				Amount: amt(s.gross), Status: "check", Figures: figs, Refs: ids[inst],
				Options: []string{pick("Panel 31: US companies (gross, with the foreign tax)", "311: US companies (gross)"),
					pick("Panel 30: UK companies (the net amount received)", "301: UK companies (the net amount received)"),
					pick("Panel 32: Canadian companies", "312 or 313: Canadian companies"),
					pick("Panel 33: other countries (gross, with the foreign tax)", "318(b) or 319(b): other countries (319 if foreign tax was deducted)")},
				Note: "The line depends on the country of each company that paid; the broker's annual statement lists them." + taxNote})
		}
	}
	// Income taxfold leaves to the person.
	for _, id := range []string{"income.crypto_rewards", "income.other"} {
		if f, ok := fig(id); ok {
			line(SheetLine{Line: "—", Text: f.Label, Amount: &f.Amount, Status: "check", Figures: []string{f.ID}, Refs: f.Sources,
				Note: "taxfold does not choose a line for this income: how it is taxed is your decision. Ask Revenue (myEnquiries) or an adviser."})
		}
	}
	// Funds and ETFs: Form 11 only.
	fundLines(sh, res, form11, rules, line, amt)

	// Capital gains: Form 12 panel 82, or Form 11 section L, or CG1 when no income tax return is filed.
	if _, ok := fig("cgt.gains"); ok {
		cgtLines(res, trades, rules, income, src, form11, line, amt)
		if !form11 {
			sh.Forms = append(sh.Forms, "CG1")
			sh.FormSources["CG1"] = srcCG1_2025
			sh.Notes = append(sh.Notes, "The CG1 lines are for a year when you file no income tax return (Form 12 or 11): its panel 82 or section L takes the same figures. CG1 helpsheet: "+srcCG1Help)
			cgtLines(res, trades, rules, "CG1", srcCG1_2025, false, line, amt)
		}
	}
	sh.Notes = append(sh.Notes,
		"The forms take whole euro: round each amount as the form's notes say.",
		"Income tax, USC, PRSI, DWT and CGT due are not entered: Revenue works them out from these lines. Compare its figures with taxfold's report.")
	return sh, nil
}

type instGroup struct {
	inst  string
	total int64
	ids   []string
}

func groupByInstitution(ids []string, byID map[string]model.Record, amount func(model.Record) int64) []instGroup {
	m := map[string]*instGroup{}
	for _, id := range ids {
		r, ok := byID[id]
		if !ok {
			continue
		}
		g := m[r.Institution]
		if g == nil {
			g = &instGroup{inst: r.Institution}
			m[r.Institution] = g
		}
		g.total += amount(r)
		g.ids = append(g.ids, id)
	}
	out := make([]instGroup, 0, len(m))
	for _, g := range m {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].inst < out[j].inst })
	return out
}

func fundLines(sh *Sheet, res *Result, form11 bool, rules Rules, line func(SheetLine), amt func(int64) *money.Amount) {
	var ieGain, otherGain int64
	var ieIDs, otherIDs []string
	for _, d := range res.FundDisposals {
		if d.Gain.Minor <= 0 {
			continue // no relief for losses
		}
		if strings.HasPrefix(d.ISIN, "IE") {
			ieGain += d.Gain.Minor
			ieIDs = append(ieIDs, d.TradeID)
		} else {
			otherGain += d.Gain.Minor
			otherIDs = append(otherIDs, d.TradeID)
		}
	}
	dist, hasDist := res.Figure("funds.distributions")
	if ieGain == 0 && otherGain == 0 && !hasDist {
		return
	}
	if !form11 {
		sh.Notes = append(sh.Notes, "Form 12 has no line for gains or distributions on funds and ETFs. They are declared on Form 11 (lines 323 and 410 on the 2025 form); taxfold's checklist lists the fund task with its deadline.")
		return
	}
	if otherGain > 0 {
		line(SheetLine{Line: "323(c)", Text: "Offshore funds: gain taxable at the exit-tax rate (non-Irish EU, EEA or OECD regulated funds)",
			Amount: amt(otherGain), Status: "enter", Figures: []string{"funds.gains"}, Refs: otherIDs,
			Note: "Gains only: losses on funds give no relief. The 2025 form prints that year's rate; use the line whatever the rate."})
	}
	if ieGain > 0 {
		line(SheetLine{Line: "410 or 323", Text: "Gains on Irish-domiciled funds and ETFs (IE ISIN)", Amount: amt(ieGain), Status: "check",
			Figures: []string{"funds.gains"}, Refs: ieIDs,
			Options: []string{"410: Investment Undertakings (the 2025 form words it for deemed disposals)", "323: Offshore funds"},
			Note:    "The 2025 Form 11 has no line that plainly fits selling Irish ETF units bought through a broker. taxfold does not decide: ask Revenue or an adviser."})
	}
	if hasDist {
		line(SheetLine{Line: "323(a)", Text: "Offshore funds: payments (distributions) taxable at the exit-tax rate", Amount: &dist.Amount, Status: "check",
			Figures: []string{dist.ID}, Refs: dist.Sources,
			Note: "Right for non-Irish regulated funds. For an Irish-domiciled fund, check whether the fund already deducted the tax."})
	}
}

// cgtLines are the capital gains lines, worked out as the forms describe:
// losses (this year's, then earlier years') first, then the exemption; the
// net gain charged split by when it arose.
func cgtLines(res *Result, trades []model.Trade, rules Rules, form, src string, form11 bool, line func(SheetLine), amt func(int64) *money.Amount) {
	f := func(id string) int64 {
		if x, ok := res.Figure(id); ok {
			return x.Amount.Minor
		}
		return 0
	}
	gains, losses, carried := f("cgt.gains"), f("cgt.losses"), res.LossesCarried.Minor
	exempt := rules.CGTExemption.Value
	afterCurrent := max(0, gains-losses)
	priorUsed := min(carried, afterCurrent)
	exemptUsed := min(exempt, afterCurrent-priorUsed)
	netCharge := afterCurrent - priorUsed - exemptUsed
	currentCarry := max(0, losses-gains)
	priorCarry := carried - priorUsed

	chargeInit, chargeLater := f("cgt.charged.initial"), f("cgt.charged.later")

	num := func(form11Line, otherLine string) string {
		if form == "CG1" {
			return otherLine
		}
		if form11 {
			return form11Line
		}
		return "Panel 82"
	}
	ids := make([]string, 0, len(res.Disposals))
	class := map[string]model.AssetClass{}
	for _, t := range trades {
		class[t.ID] = t.Class
	}
	var nShares, nOther int
	var consShares, consOther int64
	var refShares, refOther []string
	for _, d := range res.Disposals {
		ids = append(ids, d.TradeID)
		if class[d.TradeID] == model.ClassCrypto {
			nOther++
			consOther += d.Proceeds.Minor
			refOther = append(refOther, d.TradeID)
		} else {
			nShares++
			consShares += d.Proceeds.Minor
			refShares = append(refShares, d.TradeID)
		}
	}
	add := func(l SheetLine) {
		l.Form, l.Source = form, src
		line(l)
	}
	if form != "Form 12" { // Form 12's panel 82 has no table of assets
		if nShares > 0 {
			add(SheetLine{Line: num("801(a)", "1(a)"), Text: "Shares / securities - quoted: number of disposals and aggregate consideration", Amount: amt(consShares), Count: nShares, Status: "check", Refs: refShares,
				Note: "taxfold assumes the shares are quoted on a stock exchange; unquoted shares go on (b)."})
		}
		if nOther > 0 {
			add(SheetLine{Line: num("801(k)", "1(k)"), Text: "Other assets (crypto): number of disposals and aggregate consideration", Amount: amt(consOther), Count: nOther, Status: "enter", Refs: refOther})
		}
	}
	cg := []string{"cgt.gains", "cgt.losses", "cgt.losses.carried"}
	add(SheetLine{Line: num("810", "10"), Text: "Chargeable gains in the year", Amount: amt(gains), Status: "enter", Figures: []string{"cgt.gains"}, Refs: ids})
	add(SheetLine{Line: num("811", "11"), Text: "Losses in the year", Amount: amt(losses), Status: "enter", Figures: []string{"cgt.losses"}, Refs: ids,
		Note: "Allowable losses only: a loss restricted by the 4-week rule is left out."})
	if form != "Form 12" {
		add(SheetLine{Line: num("814", "14"), Text: "Chargeable gains net of this year's losses", Amount: amt(afterCurrent), Status: "enter", Figures: cg[:2]})
	}
	add(SheetLine{Line: num("817", "17"), Text: "Unused losses from earlier years used this year", Amount: amt(priorUsed), Status: "enter", Figures: cg[2:]})
	add(SheetLine{Line: num("818", "18"), Text: "Personal exemption (up to €1,270, after losses; not transferable)", Amount: amt(exemptUsed), Status: "enter", Figures: cg})
	add(SheetLine{Line: num("819", "19"), Text: "Net chargeable gain", Amount: amt(netCharge), Status: "enter", Figures: append(cg, "cgt.net")})
	add(SheetLine{Line: num("821", "21"), Text: "This year's losses carried forward", Amount: amt(currentCarry), Status: "enter", Figures: cg[:2]})
	add(SheetLine{Line: num("822", "22"), Text: "Earlier years' losses still unused, carried forward", Amount: amt(priorCarry), Status: "enter", Figures: cg[2:]})
	if netCharge > 0 {
		const to30Nov = "Net gain arising 1 January to 30 November charged at %d%%"
		if high := f("cgt.charged.earlier-rate"); high == 0 || high >= chargeInit {
			rate := rules.CGTRate
			if high > 0 {
				rate = rules.CGTEarlierRate
			}
			add(SheetLine{Line: num("824(a)", "24(a)"), Text: fmt.Sprintf(to30Nov, rate.Value/100), Amount: amt(chargeInit), Status: "enter", Figures: []string{"cgt.charged.initial"}})
		} else {
			note := "The rate changed on 7 October 2026 and the line numbers are from the 2025 form: check where the 2026 form wants each rate."
			add(SheetLine{Line: num("824", "24"), Text: fmt.Sprintf(to30Nov+" (sold up to 6 October)", rules.CGTEarlierRate.Value/100), Amount: amt(high), Status: "check", Note: note, Figures: []string{"cgt.charged.earlier-rate"}})
			add(SheetLine{Line: num("824", "24"), Text: fmt.Sprintf(to30Nov+" (sold from 7 October)", rules.CGTRate.Value/100), Amount: amt(chargeInit - high), Status: "check", Note: note, Figures: []string{"cgt.charged.initial"}})
		}
		add(SheetLine{Line: num("825(a)", "25(a)"), Text: fmt.Sprintf("Net gain arising in December charged at %d%%", rules.CGTRate.Value/100), Amount: amt(chargeLater), Status: "enter", Figures: []string{"cgt.charged.later"}})
	}
}
