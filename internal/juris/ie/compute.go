package ie

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// Notice appears on every output.
const Notice = "Prepared by taxfold. Not tax advice. Check figures before filing."

// Figure is one computed number with its evidence trail (AGENTS.md #2).
type Figure struct {
	ID      string       `json:"id"`
	Label   string       `json:"label"`
	Form    string       `json:"form,omitempty"`
	Amount  money.Amount `json:"amount"`
	Sources []string     `json:"sources"` // record or trade IDs
	Rules   []string     `json:"rules"`   // rule value IDs
	Note    string       `json:"note,omitempty"`
}

// Task is something the person must do.
type Task struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Due    string `json:"due,omitempty"`
	Source string `json:"source,omitempty"`
}

// Flag is an item that needs a human decision. The engine never guesses past one.
type Flag struct {
	ID      string   `json:"id"`
	Message string   `json:"message"`
	Refs    []string `json:"refs,omitempty"`
}

// Disposal is one matched sale for CGT.
type Disposal struct {
	TradeID  string       `json:"trade_id"`
	Date     string       `json:"date"`
	Asset    string       `json:"asset"`
	Qty      int64        `json:"qty"`
	Proceeds money.Amount `json:"proceeds"`
	Cost     money.Amount `json:"cost"`
	Gain     money.Amount `json:"gain"`
	Lots     []string     `json:"lots"` // buy trade IDs matched (4-week window first, then FIFO)
	Period   string       `json:"period"`
	// RestrictedLoss is the part of a loss the 4-week rule (s581(3)) only
	// allows against a gain on the shares bought back; it is not an
	// allowable loss for the year or for carrying forward.
	RestrictedLoss money.Amount `json:"restricted_loss"`
	// RestrictedUsed is an earlier restricted loss released against this
	// disposal's gain, because the shares sold are the ones bought back
	// (s581(3)); it counts as an allowable loss this year, up to the gain.
	RestrictedUsed money.Amount `json:"restricted_used"`
}

// Result is the full computation for one year.
type Result struct {
	Jurisdiction string     `json:"jurisdiction"`
	Year         int        `json:"year"`
	Notice       string     `json:"notice"`
	Figures      []Figure   `json:"figures"`
	Tasks        []Task     `json:"tasks"`
	Flags        []Flag     `json:"flags"`
	Disposals    []Disposal `json:"disposals"`
	// FundDisposals and DeemedDisposals fall under the exit-tax regime, not CGT.
	FundDisposals   []FundDisposal   `json:"fund_disposals"`
	DeemedDisposals []DeemedDisposal `json:"deemed_disposals"`
	Rules           []Value          `json:"rules"`
	// Holdings are shares and crypto still held after every trade imported
	// (not funds), with their remaining cost: what a sale would be matched to.
	Holdings []Holding `json:"holdings"`
	// LossesCarried is the net loss carried into this year from earlier
	// years, set even when the year has no disposals.
	LossesCarried money.Amount `json:"losses_carried"`
	// YearTotals are realised CGT gains and losses for every year with a
	// disposal of shares or crypto, oldest first (for year-on-year views).
	YearTotals []YearCGT `json:"year_totals"`
}

// YearCGT is one year's realised CGT, before losses carried and exemption.
type YearCGT struct {
	Year       int          `json:"year"`
	Disposals  int          `json:"disposals"`
	Gains      money.Amount `json:"gains"`
	Losses     money.Amount `json:"losses"`     // allowable
	Restricted money.Amount `json:"restricted"` // 4-week rule, not allowable
}

// Holding is an asset still held, with its lots oldest first.
type Holding struct {
	Asset string           `json:"asset"`
	Class model.AssetClass `json:"class,omitempty"`
	Qty   int64            `json:"qty"`
	Cost  money.Amount     `json:"cost"`
	Lots  []HoldingLot     `json:"lots"`
}

// HoldingLot is what is left of one acquisition.
type HoldingLot struct {
	TradeID string       `json:"trade_id"`
	Date    string       `json:"date"`
	Qty     int64        `json:"qty"`
	Cost    money.Amount `json:"cost"`
	// Reward marks coins received (staking), which were not bought.
	Reward bool `json:"reward,omitempty"`
}

// Figure finds a figure by ID.
func (r *Result) Figure(id string) (Figure, bool) {
	for _, f := range r.Figures {
		if f.ID == id {
			return f, true
		}
	}
	return Figure{}, false
}

// irishBanks pay deposit interest with DIRT already deducted. Used only when
// the person has not said otherwise for that institution.
var irishBanks = map[string]bool{"AIB": true, "Bank of Ireland": true, "PTSB": true}

// AssumesDIRT reports whether taxfold assumes an institution deducts DIRT when
// the person has not said (true only for Irish banks).
func AssumesDIRT(institution string) bool { return irishBanks[institution] }

func eur(m int64) money.Amount { return money.New(m, "EUR") }

// Compute runs the Irish rules for one year.
// Inputs are values the person entered that no file holds.
type Inputs struct {
	Reorgs []model.Reorg
	// Rates are USC and PRSI rates the person entered for a year taxfold's
	// tables do not have yet. They only fill gaps: a year with built-in
	// rates keeps them.
	Rates *EnteredRates
}

// EnteredRates are a year's USC and PRSI rates as the person entered them,
// already checked, as rule values whose Source is the page they gave.
type EnteredRates struct {
	USCExempt    Value
	USCBands     []USCBand
	PRSIUnearned Value
}

func Compute(year int, recs []model.Record, trades []model.Trade, set model.Settings, inputs ...Inputs) (*Result, error) {
	var in Inputs
	for _, i := range inputs {
		in.Reorgs = append(in.Reorgs, i.Reorgs...)
		if i.Rates != nil {
			in.Rates = i.Rates
		}
	}
	set = set.ForYear(year)
	rules, err := For(year)
	if err != nil {
		return nil, err
	}
	if r := in.Rates; r != nil {
		if len(rules.USCBands) == 0 {
			rules.USCExempt, rules.USCBands = r.USCExempt, r.USCBands
		}
		if rules.PRSIUnearned.ID == "" {
			rules.PRSIUnearned = r.PRSIUnearned
		}
	}
	// Empty slices, never nil, so JSON output always has [] (stable schema for agents).
	res := &Result{Jurisdiction: "IE", Year: year, Notice: Notice, Rules: rules.All(),
		Figures: []Figure{}, Tasks: []Task{}, Flags: []Flag{}, Disposals: []Disposal{},
		FundDisposals: []FundDisposal{}, DeemedDisposals: []DeemedDisposal{}, Holdings: []Holding{}, LossesCarried: eur(0), YearTotals: []YearCGT{}}
	dl := deadlines(year)

	var (
		dirtPaid, untaxed, divIEGross, divIEDWT, divForeign, otherIncome int64
		srcDirtPaid, srcUntaxed, srcDivIE, srcDivForeign, srcOther       []string
		unknownIn                                                        []string
	)
	untaxedByInst := map[string]bool{}
	// Foreign dividends: gross, foreign tax withheld (creditable part), and
	// institutions whose withholding is unknown or has no treaty rate here.
	var divForeignWHT, divForeignExcess int64
	whtUnknown, whtNoRate := map[string]bool{}, map[string]string{}
	whtUncredited := map[string]int64{} // tax a statement shows withheld, by institution, with no treaty rate to credit it at
	treatyUsed := map[string]bool{}

	for _, r := range recs {
		if r.Year() != year {
			continue
		}
		if r.Amount.Currency != "EUR" && r.Kind != model.KindTransfer && r.Kind != model.KindSpending {
			res.Flags = append(res.Flags, Flag{ID: "non-eur." + r.ID,
				Message: fmt.Sprintf("%s %s is not in euro and taxfold has no exchange rate for that day, so it is left out. Fetch the ECB rates (`taxfold fx update`, or Exchange rates on the Settings page).", r.Date, r.Amount), Refs: []string{r.ID}})
			continue
		}
		switch r.Kind {
		case model.KindInterest:
			atSource := set.DIRTAtSource[r.Institution]
			if atSource == "" {
				atSource = model.TriUnknown
			}
			if atSource == model.TriUnknown && irishBanks[r.Institution] {
				atSource = model.Yes
			}
			switch atSource {
			case model.Yes:
				dirtPaid += r.Amount.Minor
				srcDirtPaid = append(srcDirtPaid, r.ID)
			default:
				untaxed += r.Amount.Minor
				srcUntaxed = append(srcUntaxed, r.ID)
				if atSource == model.TriUnknown {
					untaxedByInst[r.Institution] = true
				}
			}
		case model.KindDividendIrish:
			// Statements show the net amount after 25% DWT. Gross = net / (1 - rate).
			gross := r.Amount.Minor + r.Withheld.Minor
			if r.Withheld.Minor == 0 {
				gross = grossUp(r.Amount.Minor, rules.DWTRate.Value)
			}
			divIEGross += gross
			divIEDWT += gross - r.Amount.Minor
			srcDivIE = append(srcDivIE, r.ID)
		case model.KindDividendForeign:
			gross, wht, excess := foreignDividend(r, set, rules, treatyUsed, whtUnknown, whtNoRate, whtUncredited)
			divForeign += gross
			divForeignWHT += wht
			divForeignExcess += excess
			srcDivForeign = append(srcDivForeign, r.ID)
		case model.KindOtherIncome:
			otherIncome += r.Amount.Minor
			srcOther = append(srcOther, r.ID)
		case model.KindUnknown:
			if r.Amount.Minor > 0 {
				unknownIn = append(unknownIn, r.ID)
			}
		}
	}

	add := func(f Figure) { res.Figures = append(res.Figures, f) }

	if len(srcDirtPaid) > 0 {
		add(Figure{ID: "interest.dirt_paid", Label: "Deposit interest with DIRT already deducted (no further tax)", Amount: eur(dirtPaid),
			Sources: srcDirtPaid, Rules: []string{rules.DIRTRate.ID}, Note: "Usually nothing to declare. Kept for your records."})
	}
	if len(srcUntaxed) > 0 {
		add(Figure{ID: "interest.untaxed", Label: "Deposit interest paid without DIRT (declare)", Form: "Form 12", Amount: eur(untaxed),
			Sources: srcUntaxed, Rules: []string{rules.DIRTRate.ID}})
		add(Figure{ID: "interest.untaxed.tax", Label: "Estimated tax on that interest at the DIRT rate", Form: "Form 12",
			Amount: eur(untaxed).MulRate(rules.DIRTRate.Value), Sources: srcUntaxed, Rules: []string{rules.DIRTRate.ID}})
		for _, inst := range sortedKeys(untaxedByInst) {
			res.Flags = append(res.Flags, Flag{ID: "dirt-unknown." + slug(inst),
				Message: fmt.Sprintf("Does %s deduct DIRT from your interest? taxfold has assumed not (so the estimate is on the safe side). Set it in settings.", inst)})
		}
	}
	if len(srcDivIE) > 0 {
		add(Figure{ID: "dividends.irish.gross", Label: "Irish dividends, gross (before 25% DWT)", Form: "Form 12", Amount: eur(divIEGross),
			Sources: srcDivIE, Rules: []string{rules.DWTRate.ID}})
		add(Figure{ID: "dividends.irish.dwt", Label: "Dividend withholding tax already paid (credit)", Form: "Form 12", Amount: eur(divIEDWT),
			Sources: srcDivIE, Rules: []string{rules.DWTRate.ID}})
	}
	treatyIDs := []string{}
	for _, c := range sortedKeys(treatyUsed) {
		treatyIDs = append(treatyIDs, rules.DividendTreatyRate[c].ID)
	}
	if len(srcDivForeign) > 0 {
		add(Figure{ID: "dividends.foreign.gross", Label: "Foreign dividends, gross (before any foreign tax)", Form: "Form 12", Amount: eur(divForeign),
			Sources: srcDivForeign, Rules: treatyIDs,
			Note: "Taxed at your marginal rate on the gross amount. Source: " + srcDividends})
		if divForeignWHT > 0 {
			add(Figure{ID: "dividends.foreign.tax_withheld", Label: "Foreign tax withheld on those dividends, up to the treaty rate (credit)", Form: "Form 12",
				Amount: eur(divForeignWHT), Sources: srcDivForeign, Rules: treatyIDs,
				Note: "The credit cannot exceed the Irish tax on the same dividends. Source: " + srcForeignTax})
		}
		if divForeignExcess > 0 {
			res.Flags = append(res.Flags, Flag{ID: "dividends.foreign.excess-wht",
				Message: fmt.Sprintf("%s of foreign tax was withheld above the treaty rate. Ireland gives no credit for it: reclaim it from the foreign tax authority. Source: %s", eur(divForeignExcess), srcForeignTax),
				Refs:    srcDivForeign})
		}
		insts := make([]string, 0, len(whtUncredited))
		for inst := range whtUncredited {
			insts = append(insts, inst)
		}
		sort.Strings(insts)
		for _, inst := range insts {
			res.Flags = append(res.Flags, Flag{ID: "dividends.wht-uncredited." + slug(inst),
				Message: fmt.Sprintf("%s's statement shows %s of foreign tax taken from your dividends, but taxfold does not know which country took it, so it has given no credit. Choose the country in settings (for example US) and the credit is counted up to the treaty rate.", inst, eur(whtUncredited[inst]))})
		}
		for _, inst := range sortedKeys(whtUnknown) {
			res.Flags = append(res.Flags, Flag{ID: "dividends.wht-unknown." + slug(inst),
				Message: fmt.Sprintf("Were %s's foreign dividends paid after foreign tax (for example 15%% US tax)? taxfold has counted the amount received. "+
					"If tax was withheld, your taxable dividend is higher but you get a credit for that tax. Set it in settings.", inst)})
		}
		for _, inst := range sortedStringKeys(whtNoRate) {
			res.Flags = append(res.Flags, Flag{ID: "dividends.wht-no-rate." + slug(inst),
				Message: fmt.Sprintf("taxfold has no treaty rate for %s, which you set for %s's dividends, so it counted the amount received and no credit. Enter the gross and tax withheld from the payer's tax statement.", whtNoRate[inst], inst)})
		}
		res.Flags = append(res.Flags, Flag{ID: "dividends.check-origin",
			Message: "Dividends were classified as foreign. If any came from an Irish company, reclassify them as dividend_irish so the DWT credit is counted.", Refs: srcDivForeign})
	}
	if len(srcOther) > 0 {
		add(Figure{ID: "income.other", Label: "Other non-PAYE income (needs a decision)", Form: "Form 12", Amount: eur(otherIncome), Sources: srcOther})
		res.Flags = append(res.Flags, Flag{ID: "income.other", Message: "Other income needs a human decision on how it is taxed.", Refs: srcOther})
	}

	if len(unknownIn) > 0 {
		res.Flags = append(res.Flags, Flag{ID: "records.unknown-income",
			Message: fmt.Sprintf("%d incoming payments are unclassified. Review them: some may be taxable income.", len(unknownIn)), Refs: unknownIn})
	}

	// Crypto rewards, if the person decided they are income: their value
	// when received (from the export or a price they entered).
	var rewardIncome int64
	var srcRewards []string
	if set.RewardsIncome == model.Yes {
		for _, t := range trades {
			if t.Side == model.Reward && t.Year() == year && t.Total.Currency == "EUR" && t.Total.Minor > 0 {
				rewardIncome += t.Total.Minor
				srcRewards = append(srcRewards, t.ID)
			}
		}
		if rewardIncome > 0 {
			add(Figure{ID: "income.crypto_rewards", Label: "Crypto rewards counted as income, at their value when received (your decision; taxed at your marginal rate, not estimated)",
				Form: "Form 12", Amount: eur(rewardIncome), Sources: srcRewards})
		}
	}

	// Income tax on dividends, less DWT and the foreign tax credit (capped at
	// the Irish tax on the foreign dividends). Either at the one rate the person
	// chose, or split at the year's cut-off with the dividends on top of pay and
	// any rewards counted as income. USC and PRSI are separate.
	divTotal := divIEGross + divForeign
	if divTotal > 0 {
		cutoff := rules.Bands.Cutoff[set.RateBand]
		flag := func(msg string) {
			res.Flags = append(res.Flags, Flag{ID: "settings.marginal-rate", Message: msg})
		}
		var irish int64
		var at, note string
		var ruleIDs []string
		ok := false
		switch {
		case set.RateBand != "" && cutoff.ID == "":
			flag(fmt.Sprintf("taxfold does not have the %d income tax bands yet, so it cannot work out your rate for that year. Choose 20%% or 40%% to estimate tax on dividends.", year))
		case set.RateBand != "" && set.PAYEIncomeCents == 0:
			flag("Enter your gross pay and pensions for the year, so taxfold can work out your tax rate and estimate tax on dividends.")
		case set.RateBand != "":
			below := set.PAYEIncomeCents + rewardIncome
			irish, ok = rules.Bands.incomeTaxOn(below, divTotal, set.RateBand), true
			lo, hi := splitAt(below, divTotal, cutoff.Value)
			switch {
			case hi == 0:
				at = "at 20%"
			case lo == 0:
				at = "at 40%"
			default:
				at = fmt.Sprintf("at 20%% on %s and 40%% on %s", eur(lo), eur(hi))
			}
			ruleIDs = []string{cutoff.ID, rules.Bands.Standard.ID, rules.Bands.Higher.ID}
			res.Rules = append(res.Rules, cutoff, rules.Bands.Standard, rules.Bands.Higher)
			note = "Worked out from your gross pay, with dividends counted on top. It does not allow for pension contributions, or for tax credits you have left unused. The credit limit for foreign tax is their share of this tax."
		case set.MarginalRateBps == 0:
			flag("Set your income tax rate, or have taxfold work it out from your pay, to estimate tax on dividends.")
		default:
			irish, ok = eur(divTotal).MulRate(set.MarginalRateBps).Minor, true
			at = fmt.Sprintf("at %d%%", set.MarginalRateBps/100)
		}
		if ok {
			limit := eur(divForeign).MulRate(set.MarginalRateBps).Minor
			if set.RateBand != "" {
				limit = irish * divForeign / divTotal
			}
			credit := min(divForeignWHT, limit)
			less := "DWT credit"
			ruleIDs = append([]string{rules.DWTRate.ID}, ruleIDs...)
			if credit > 0 {
				less = "DWT and foreign tax credits"
				ruleIDs = append(ruleIDs, treatyIDs...)
			}
			add(Figure{ID: "dividends.tax", Label: fmt.Sprintf("Estimated income tax on dividends %s less %s (USC and PRSI not included)", at, less),
				Form: "Form 12", Amount: eur(irish - divIEDWT - credit), Sources: append(append([]string{}, srcDivIE...), srcDivForeign...), Rules: ruleIDs, Note: note})
		}
	}

	// USC and PRSI on investment income, as estimates. USC does not apply to
	// deposit interest; PRSI can apply to dividends and interest alike.
	uscBase := divIEGross + divForeign + rewardIncome
	prsiBase := uscBase + grossUp(dirtPaid, rules.DIRTRate.Value) + untaxed
	srcInv := concat(srcDivIE, srcDivForeign, srcRewards)
	if prsiBase > 0 {
		switch {
		case len(rules.USCBands) == 0:
			res.Flags = append(res.Flags, Flag{ID: "usc-prsi.no-rates",
				Message: fmt.Sprintf("taxfold does not have the %d USC and PRSI rates yet, so they are not estimated. Once Revenue publishes them, enter them on the Values page (`taxfold value rates`) with the page they came from.", year)})
		default:
			if uscBase > 0 && set.PAYEIncomeCents == 0 {
				res.Flags = append(res.Flags, Flag{ID: "settings.paye-income",
					Message: "Enter your gross pay and pensions for the year on the Settings page (`taxfold settings --paye-income 55000`) to estimate USC on dividends: the USC band depends on your total income."})
			} else if uscBase > 0 {
				usc := uscOn(set.PAYEIncomeCents+uscBase, rules) - uscOn(set.PAYEIncomeCents, rules)
				ids := []string{rules.USCExempt.ID}
				for _, b := range rules.USCBands {
					if b.Upto.ID != "" {
						ids = append(ids, b.Upto.ID)
					}
					ids = append(ids, b.Rate.ID)
				}
				add(Figure{ID: "usc.investment", Label: fmt.Sprintf("Estimated USC on dividends and other investment income, on top of pay of %s", eur(set.PAYEIncomeCents)),
					Form: "Form 12", Amount: eur(usc), Sources: srcInv, Rules: ids,
					Note: "USC does not apply to deposit interest. Source: " + srcUSCDeposit})
			}
			if set.PAYE && rules.PRSIUnearned.ID == "" {
				res.Flags = append(res.Flags, Flag{ID: "usc-prsi.no-prsi",
					Message: fmt.Sprintf("taxfold has no sourced PRSI rate for %d, so PRSI on dividends and deposit interest is not estimated.", year)})
			} else if set.PAYE {
				add(Figure{ID: "prsi.investment", Label: "Estimated PRSI on dividends and deposit interest (none if you are 66 or over)",
					Form: "Form 12", Amount: eur(prsiBase).MulPPM(rules.PRSIUnearned.Value), Sources: concat(srcInv, srcDirtPaid, srcUntaxed),
					Rules: []string{rules.PRSIUnearned.ID, rules.DIRTRate.ID},
					Note:  "Revenue says PRSI applies to deposit interest in some circumstances; check yours. DIRT-paid interest is counted gross."})
			} else {
				res.Flags = append(res.Flags, Flag{ID: "prsi.not-paye",
					Message: "PRSI for the self-employed (Class S, with a minimum payment) is not estimated."})
			}
		}
	}

	// Which income tax return.
	nonPAYENet := untaxed + divIEGross + divForeign + otherIncome + rewardIncome
	if nonPAYENet > 0 {
		add(Figure{ID: "nonpaye.total", Label: "Total non-PAYE income (for the Form 12 / Form 11 test)", Amount: eur(nonPAYENet),
			Sources: concat(srcUntaxed, srcDivIE, srcDivForeign, srcOther, srcRewards), Rules: []string{rules.NonPAYENetLimit.ID, rules.NonPAYEGrossLimit.ID}})
		if !set.PAYE || nonPAYENet > rules.NonPAYENetLimit.Value || nonPAYENet > rules.NonPAYEGrossLimit.Value {
			d := dl["form11.payfile"]
			res.Tasks = append(res.Tasks, Task{ID: "file.form11", Title: "Register for self-assessment and file Form 11",
				Detail: "Your non-PAYE income is over the Form 12 limit (or you are not PAYE). Pay and file through ROS.", Due: d.Date, Source: d.Source})
		} else {
			res.Tasks = append(res.Tasks, Task{ID: "file.form12", Title: fmt.Sprintf("Declare non-PAYE income on your %d Form 12", year),
				Detail: "File through myAccount after the year ends. Enter the untaxed interest and dividends listed under Figures.", Source: srcWhichReturn})
		}
	}

	var cgtTrades []model.Trade
	for _, t := range trades {
		if !t.IsFund() {
			cgtTrades = append(cgtTrades, t)
		}
	}
	if err := computeCGT(res, year, cgtTrades, rules, dl, set.RewardsIncome, in.Reorgs); err != nil {
		return nil, err
	}
	computeSchemes(res, year, cgtTrades, rules)
	fundIncome := computeFunds(res, year, recs, trades, rules, set, dl)
	if fundIncome > 0 {
		// Fund gains and distributions are non-PAYE income for the Form 11 test.
		if f := findFigure(res, "nonpaye.total"); f != nil {
			f.Amount = eur(f.Amount.Minor + fundIncome)
		}
	}
	if len(res.Tasks) == 0 {
		res.Tasks = append(res.Tasks, Task{ID: "none", Title: "Nothing to file from the records imported",
			Detail: "Based only on the files imported. Check nothing is missing (other banks, brokers, crypto, rental income)."})
	}
	return res, nil
}

func findFigure(r *Result, id string) *Figure {
	for i := range r.Figures {
		if r.Figures[i].ID == id {
			return &r.Figures[i]
		}
	}
	return nil
}

// grossUp returns gross such that gross - gross*rate ≈ net, rounded to the cent.
// foreignDividend works out one foreign dividend's gross amount, the foreign
// tax withheld that is creditable (up to the treaty rate) and any excess.
// The record's own Withheld amount wins; otherwise the person's setting for
// the institution decides. Unknown means the amount received is used.
func foreignDividend(r model.Record, set model.Settings, rules Rules, used, unknown map[string]bool, noRate map[string]string, uncredited map[string]int64) (gross, creditable, excess int64) {
	country := set.WithholdingFor(r.Institution, r.Year())
	treaty, hasTreaty := rules.DividendTreatyRate[country]
	if r.Withheld.Minor > 0 {
		gross = r.Amount.Minor + r.Withheld.Minor
		if !hasTreaty {
			// The credit is limited to the treaty rate, so without knowing
			// whose tax this is there is no credit to give.
			uncredited[r.Institution] += r.Withheld.Minor
			return gross, 0, 0
		}
		used[country] = true
		creditable = r.Withheld.Minor
		if max := eur(gross).MulRate(treaty.Value).Minor; creditable > max {
			creditable, excess = max, creditable-max
		}
		return gross, creditable, excess
	}
	switch {
	case country == "none":
		return r.Amount.Minor, 0, 0
	case hasTreaty:
		used[country] = true
		gross = grossUp(r.Amount.Minor, treaty.Value)
		return gross, gross - r.Amount.Minor, 0
	case country == "":
		unknown[r.Institution] = true
	default:
		noRate[r.Institution] = country
	}
	return r.Amount.Minor, 0, 0
}

func sortedStringKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func grossUp(net, rateBps int64) int64 {
	den := 10000 - rateBps
	g := net * 10000 / den
	if rem := net * 10000 % den; rem*2 >= den {
		g++
	}
	return g
}

// computeCGT matches sells to buys FIFO per asset across all years, carries
// losses forward, and computes the target year's tax and payment periods.
func computeCGT(res *Result, year int, trades []model.Trade, rules Rules, dl map[string]Deadline, decision model.Tri, reorgs []model.Reorg) error {
	sorted := append([]model.Trade(nil), trades...)
	// Reorganisations the person resolved run after that day's trades; the
	// share changes they explain are not flagged again.
	reorgByID := map[string]model.Reorg{}
	resolved := map[string]bool{}
	for _, r := range reorgs {
		reorgByID[r.ID] = r
		sorted = append(sorted, model.Trade{ID: r.ID, Date: r.Date, Asset: r.From, Side: sideReorg, Total: eur(0)})
		resolved[r.Date+"|"+r.From], resolved[r.Date+"|"+r.To] = true, true
	}
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Date < sorted[j].Date })

	type lot struct {
		id, date string
		qty      int64
		cost     int64 // remaining cost, cents
		// restricted is a loss restricted by s581(3) that can be set only
		// against a gain on these shares (they were bought back).
		restricted int64
		// reward marks coins received (staking), which were not bought.
		reward bool
	}
	pendingRestricted := map[string]int64{} // by buy trade ID, until the buy is processed
	yearEnd := fmt.Sprintf("%d-12-31", year)
	snapped := false
	var snapshot func()
	pools := map[string][]lot{}
	classOf := map[string]model.AssetClass{}
	for _, t := range trades {
		if t.Side == model.Buy || t.Side == model.Reward || t.Side == model.Rename {
			classOf[t.Asset] = t.Class
		}
	}
	snapshot = func() {
		res.Holdings = []Holding{}
		assets := make([]string, 0, len(pools))
		for a := range pools {
			assets = append(assets, a)
		}
		sort.Strings(assets)
		for _, a := range assets {
			h := Holding{Asset: a, Class: classOf[a], Cost: eur(0), Lots: []HoldingLot{}}
			for _, l := range pools[a] {
				if l.qty <= 0 {
					continue
				}
				h.Qty += l.qty
				h.Cost.Minor += l.cost
				h.Lots = append(h.Lots, HoldingLot{TradeID: l.id, Date: l.date, Qty: l.qty, Cost: eur(l.cost), Reward: l.reward})
			}
			if h.Qty > 0 {
				res.Holdings = append(res.Holdings, h)
			}
		}
	}
	byYear := map[int][]Disposal{}
	var rewards []model.Trade
	window := int(rules.ShareWindowDays.Value)

	for _, t := range sorted {
		if !snapped && t.Date > yearEnd {
			snapshot() // holdings as at the end of the tax year
			snapped = true
		}
		if t.Total.Currency != "EUR" {
			return fmt.Errorf("trade %s: totals must be in EUR", t.ID)
		}
		switch t.Side {
		case model.Buy:
			pools[t.Asset] = append(pools[t.Asset], lot{t.ID, t.Date, t.Qty, t.Total.Minor, pendingRestricted[t.ID], false})
			continue
		case model.Reward:
			// Received, not bought: the cost is the value the export gave, else
			// zero (which overstates a later gain rather than understating it).
			pools[t.Asset] = append(pools[t.Asset], lot{t.ID, t.Date, t.Qty, t.Total.Minor, 0, true})
			if t.Year() == year {
				rewards = append(rewards, t)
			}
			continue
		case model.Rename:
			// s584: the holding continues under the new name with its cost and
			// dates; only the quantity may change (e.g. a 1:1 token swap keeps it).
			var held int64
			for _, l := range pools[t.From] {
				held += l.qty
			}
			if t.From == "" || t.From == t.Asset || held == 0 {
				res.Flags = append(res.Flags, Flag{ID: "cgt.rename." + t.ID,
					Message: fmt.Sprintf("%s renamed to %s on %s, but taxfold has no %s holding then. Import the earlier buys.", t.From, t.Asset, t.Date, t.From),
					Refs:    []string{t.ID}})
				continue
			}
			moved := pools[t.From]
			if t.Qty > 0 && t.Qty != held {
				moved = rescale(moved, held, t.Qty, func(l *lot) *int64 { return &l.qty })
			}
			merged := append(pools[t.Asset], moved...)
			sort.SliceStable(merged, func(i, j int) bool { return merged[i].date < merged[j].date })
			pools[t.Asset] = merged
			delete(pools, t.From)
			continue
		case model.Close:
			// The whole holding goes for the cash received.
			var held int64
			for _, l := range pools[t.Asset] {
				held += l.qty
			}
			t.Qty = held
			if held == 0 {
				res.Flags = append(res.Flags, Flag{ID: "cgt.close-empty." + t.ID,
					Message: fmt.Sprintf("%s's position was closed on %s for %s, but taxfold has no %s shares then. Import the earlier buys; the payment is counted as a gain with no cost.", t.Asset, t.Date, t.Total, t.Asset),
					Refs:    []string{t.ID}})
			}
		case model.Split:
			// s584: a reorganisation is not a disposal; the new holding stands in
			// the old one's place, so every lot keeps its cost and is rescaled.
			var held int64
			for _, l := range pools[t.Asset] {
				held += l.qty
			}
			after := held + t.Qty
			if held <= 0 || after <= 0 {
				res.Flags = append(res.Flags, Flag{ID: "cgt.split." + t.ID,
					Message: fmt.Sprintf("A split of %s on %s changes a holding taxfold does not have (held %s, change %s). Import the earlier buys.", t.Asset, t.Date, qtyText(held), qtyText(t.Qty)),
					Refs:    []string{t.ID}})
				continue
			}
			pools[t.Asset] = rescale(pools[t.Asset], held, after, func(l *lot) *int64 { return &l.qty })
			continue
		case sideReorg:
			r := reorgByID[t.ID]
			pool := pools[r.From]
			var held int64
			for _, l := range pool {
				held += l.qty
			}
			total := r.Retained.Minor + r.New.Minor + r.Cash.Minor
			if held == 0 || total <= 0 || r.ToQty <= 0 {
				res.Flags = append(res.Flags, Flag{ID: "cgt.reorg." + r.ID,
					Message: fmt.Sprintf("The %s to %s reorganisation you entered for %s was not applied: taxfold has no %s shares then (held %s) or the values are missing.", r.From, r.To, r.Date, r.From, qtyText(held)),
					Refs:    []string{r.ID}})
				continue
			}
			// s584: each lot's cost is split by market value between the old
			// shares kept, the new shares and the cash; the new shares keep
			// the lot's date, and the cash part is a disposal.
			var moved []lot
			var cashCost int64
			var lotIDs []string
			for i := range pool {
				l := &pool[i]
				cC := l.cost * r.Cash.Minor / total
				cR := l.cost * r.Retained.Minor / total
				moved = append(moved, lot{l.id, l.date, l.qty, l.cost - cC - cR, l.restricted, l.reward})
				l.restricted = 0
				cashCost += cC
				l.cost = cR
				lotIDs = append(lotIDs, l.id)
			}
			if r.Retained.Minor == 0 {
				delete(pools, r.From)
			}
			moved = rescale(moved, held, r.ToQty, func(l *lot) *int64 { return &l.qty })
			merged := append(pools[r.To], moved...)
			sort.SliceStable(merged, func(i, j int) bool { return merged[i].date < merged[j].date })
			pools[r.To] = merged
			if r.Cash.Minor > 0 {
				period := "initial"
				if strings.HasSuffix(r.Date[:7], "-12") {
					period = "later"
				}
				var q int64
				if r.Retained.Minor == 0 {
					q = held
				}
				byYear[t.Year()] = append(byYear[t.Year()], Disposal{TradeID: r.ID, Date: r.Date, Asset: r.From, Qty: q, Proceeds: r.Cash,
					Cost: eur(cashCost), Gain: eur(r.Cash.Minor - cashCost), Lots: lotIDs, Period: period, RestrictedLoss: eur(0)})
			}
			continue
		case model.Action:
			if resolved[t.Date+"|"+t.Asset] {
				continue
			}
			if t.Class == model.ClassCrypto {
				msg := fmt.Sprintf("%s %s was received into the account on %s. taxfold has not added it: if it is your own coins coming back (from another wallet, or from staking), "+
					"they are already counted or were bought elsewhere; enter any purchase taxfold has not seen in the trades template.", qtyText(t.Qty), t.Asset, t.Date)
				if t.Qty < 0 {
					// Coins sent out leave the holding, first in, first out, with
					// no gain or loss: what a move to the person's own wallet is.
					remaining := -t.Qty
					pool := pools[t.Asset]
					for i := range pool {
						if remaining == 0 {
							break
						}
						n := min(remaining, pool[i].qty)
						pool[i].cost -= pool[i].cost * n / pool[i].qty
						pool[i].qty -= n
						remaining -= n
					}
					kept := pool[:0]
					for _, l := range pool {
						if l.qty > 0 {
							kept = append(kept, l)
						}
					}
					pools[t.Asset] = kept
					msg = fmt.Sprintf("%s %s was sent out of the account on %s. taxfold took it out of your holding (first in, first out) with no gain or loss, as for a move to your own wallet; "+
						"sales from that wallet are not in these files. If you paid someone with it, it was a disposal: enter it as a sale in the trades template.", qtyText(-t.Qty), t.Asset, t.Date)
				}
				res.Flags = append(res.Flags, Flag{ID: "cgt.action." + t.ID, Message: msg + " Source: " + srcCryptoTDM, Refs: []string{t.ID}})
				continue
			}
			res.Flags = append(res.Flags, Flag{ID: "cgt.action." + t.ID,
				Message: fmt.Sprintf("A merger or share exchange changed your %s holding by %s on %s. taxfold has not applied it: if you received new shares, the cost usually carries over to them (TCA 1997 s584, s586); "+
					"if you also received cash, part of the holding was sold and the cost is split by market value. Settle it with the market values on the day on the Values page (`taxfold value reorg`). Source: %s",
					t.Asset, qtyText(t.Qty), t.Date, srcShareExchange),
				Refs: []string{t.ID}})
			continue
		}
		remaining, cost, releasable := t.Qty, int64(0), int64(0)
		var lots []string
		pool := pools[t.Asset]
		take := func(l *lot) {
			n := min(remaining, l.qty)
			part := l.cost * n / l.qty // proportional cost of the part sold
			cost += part
			l.cost -= part
			rel := l.restricted * n / l.qty // the restricted loss on the part sold
			releasable += rel
			l.restricted -= rel
			l.qty -= n
			remaining -= n
			lots = append(lots, l.id)
		}
		windowStart := addDays(t.Date, -window)
		share := t.Class != model.ClassCrypto
		// s581(1)-(2): shares sold are first identified with shares of the same
		// class acquired in the 4 weeks before the sale, latest first; only the
		// excess is matched first in, first out.
		for i := len(pool) - 1; i >= 0 && remaining > 0; i-- {
			if l := &pool[i]; l.qty > 0 && l.date >= windowStart && l.date <= t.Date {
				if !share {
					if l.reward {
						continue // received, not bought
					}
					res.Flags = append(res.Flags, Flag{ID: "cgt.4week-crypto." + t.ID,
						Message: fmt.Sprintf("%s sold on %s was bought within 4 weeks before. Revenue's 4-week identification rule covers shares and may also cover other assets dealt in without identifying them; taxfold matched first in, first out. Check before filing. Source: %s", t.Asset, t.Date, rules.ShareWindowDays.Source),
						Refs:    []string{t.ID}})
					break
				}
				take(l)
			}
		}
		for i := range pool {
			if remaining == 0 {
				break
			}
			if pool[i].qty > 0 {
				take(&pool[i])
			}
		}
		kept := pool[:0]
		for _, l := range pool {
			if l.qty > 0 {
				kept = append(kept, l)
			}
		}
		pools[t.Asset] = kept
		if remaining > 0 {
			res.Flags = append(res.Flags, Flag{ID: "cgt.unmatched." + t.ID,
				Message: fmt.Sprintf("Sold more %s on %s than taxfold has purchases for. Import the missing buys; this sale's cost is understated.", t.Asset, t.Date), Refs: []string{t.ID}})
		}
		period := "initial"
		if strings.HasSuffix(t.Date[:7], "-12") {
			period = "later"
		}
		d := Disposal{TradeID: t.ID, Date: t.Date, Asset: t.Asset, Qty: t.Qty, Proceeds: t.Total,
			Cost: eur(cost), Gain: eur(t.Total.Minor - cost), Lots: lots, Period: period, RestrictedLoss: eur(0), RestrictedUsed: eur(0)}
		// s581(3): a restricted loss on shares bought back is allowable
		// against a gain when those shares are sold, up to that gain; any
		// excess cannot be used elsewhere.
		if releasable > 0 {
			used := min(releasable, max(0, d.Gain.Minor))
			d.RestrictedUsed = eur(used)
			msg := fmt.Sprintf("%s sold on %s includes shares you bought back within 4 weeks of selling them at a loss. %s of that restricted loss is set against this sale's gain (TCA 1997 s581(3)).",
				t.Asset, t.Date, eur(used))
			if lost := releasable - used; lost > 0 {
				msg += fmt.Sprintf(" The other %s exceeds the gain on those shares and cannot be used.", eur(lost))
			}
			res.Flags = append(res.Flags, Flag{ID: "cgt.4week-release." + t.ID, Message: msg + " Source: " + rules.ShareWindowDays.Source, Refs: []string{t.ID}})
		}
		// s581(3): a loss on shares bought back within 4 weeks after the sale is
		// only allowable against a gain on those shares; if fewer are bought
		// back, a corresponding fraction of the loss is restricted.
		if d.Gain.Minor < 0 && share {
			if back := reacquired(sorted, t, window); back > 0 {
				loss, n := -d.Gain.Minor, min(back, t.Qty)
				restricted := loss * n / t.Qty
				if rem := loss * n % t.Qty; rem*2 >= t.Qty {
					restricted++
				}
				d.RestrictedLoss = eur(restricted)
				attachRestricted(sorted, t, window, n, restricted, pendingRestricted)
				res.Flags = append(res.Flags, Flag{ID: "cgt.4week." + t.ID,
					Message: fmt.Sprintf("%s of the %s loss on %s sold %s is restricted: you bought the same shares back within 4 weeks. It can only be set against a gain when you sell those shares, so taxfold leaves it out of this year's allowable losses and applies it when you sell them. Source: %s",
						d.RestrictedLoss, eur(loss), t.Asset, t.Date, rules.ShareWindowDays.Source),
					Refs: []string{t.ID}})
			}
		}
		byYear[t.Year()] = append(byYear[t.Year()], d)
	}

	if !snapped {
		snapshot()
	}
	rewardFlag(res, year, rewards, decision)

	// Carry net losses forward from earlier years. The exemption is not carried.
	var carried int64
	var years []int
	for y := range byYear {
		if y < year {
			years = append(years, y)
		}
	}
	sort.Ints(years)
	for _, y := range years {
		var net int64
		for _, d := range byYear[y] {
			net += d.Gain.Minor + d.RestrictedLoss.Minor - d.RestrictedUsed.Minor // restricted losses are not carried; released ones count
		}
		net -= carried
		if net < 0 {
			carried = -net
		} else {
			carried = 0
		}
	}

	res.LossesCarried = eur(carried)
	allYears := make([]int, 0, len(byYear))
	for y := range byYear {
		allYears = append(allYears, y)
	}
	sort.Ints(allYears)
	for _, y := range allYears {
		yt := YearCGT{Year: y, Disposals: len(byYear[y]), Gains: eur(0), Losses: eur(0), Restricted: eur(0)}
		for _, d := range byYear[y] {
			if d.Gain.Minor > 0 {
				yt.Gains.Minor += d.Gain.Minor
			} else {
				yt.Losses.Minor += -d.Gain.Minor - d.RestrictedLoss.Minor
				yt.Restricted.Minor += d.RestrictedLoss.Minor
			}
			yt.Losses.Minor += d.RestrictedUsed.Minor
		}
		res.YearTotals = append(res.YearTotals, yt)
	}
	disposals := byYear[year]
	if len(disposals) == 0 {
		return nil
	}
	res.Disposals = disposals

	var gainsInit, lossesInit, gainsLater, lossesLater, restricted, released int64
	var earlierInit int64 // gains from before a mid-year rate change; all fall before December
	var ids, restrictedIDs, releasedIDs []string
	for _, d := range disposals {
		ids = append(ids, d.TradeID)
		g := d.Gain.Minor + d.RestrictedLoss.Minor // only the allowable part of a loss
		if d.RestrictedLoss.Minor > 0 {
			restricted += d.RestrictedLoss.Minor
			restrictedIDs = append(restrictedIDs, d.TradeID)
		}
		if u := d.RestrictedUsed.Minor; u > 0 {
			released += u
			releasedIDs = append(releasedIDs, d.TradeID)
			if d.Period == "initial" {
				lossesInit += u
			} else {
				lossesLater += u
			}
		}
		switch {
		case d.Period == "initial" && g >= 0:
			gainsInit += g
			if d.Date < rules.CGTRateFrom {
				earlierInit += g
			}
		case d.Period == "initial":
			lossesInit -= g
		case g >= 0:
			gainsLater += g
		default:
			lossesLater -= g
		}
	}
	exempt := rules.CGTExemption.Value

	// Tax on net gains above the exemption. The initial-period payment uses
	// gains and losses up to 30 November; the later payment is the balance.
	taxInit := eur(rules.cgtTax(rules.cgtCharge(gainsInit, earlierInit, lossesInit+carried+exempt)))
	netYear := gainsInit + gainsLater - lossesInit - lossesLater - carried
	atEarlier, atCurrent := rules.cgtCharge(gainsInit+gainsLater, earlierInit, lossesInit+lossesLater+carried+exempt)
	taxYear := eur(rules.cgtTax(atEarlier, atCurrent))
	taxLater := eur(max(0, taxYear.Minor-taxInit.Minor))

	cgtRules := []string{rules.CGTRate.ID, rules.CGTExemption.ID}
	taxNote := ""
	if rules.CGTEarlierRate.ID != "" {
		cgtRules = append(cgtRules, rules.CGTEarlierRate.ID)
		taxNote = "33% on sales up to 6 October 2026 and 31% from 7 October. Losses and the exemption come off the 33% gains first. Source: " + srcCGTRateOrder
	}
	res.Figures = append(res.Figures,
		Figure{ID: "cgt.gains", Label: "Chargeable gains", Form: "CG1", Amount: eur(gainsInit + gainsLater), Sources: ids, Rules: cgtRules},
		Figure{ID: "cgt.losses", Label: "Allowable losses this year", Form: "CG1", Amount: eur(lossesInit + lossesLater), Sources: ids, Rules: cgtRules},
		Figure{ID: "cgt.losses.carried", Label: "Losses carried forward from earlier years", Form: "CG1", Amount: eur(carried), Rules: cgtRules},
		Figure{ID: "cgt.net", Label: "Net gains after losses", Form: "CG1", Amount: eur(netYear), Sources: ids, Rules: cgtRules},
		Figure{ID: "cgt.tax", Label: "CGT due for the year", Form: "CG1", Amount: taxYear, Sources: ids, Rules: cgtRules, Note: taxNote},
	)
	// The net gain charged, split by when it arose (CG1 lines 24 and 25):
	// gains to 30 November first, as the payment rule counts them.
	if charged := max(0, netYear-exempt); charged > 0 {
		chargedInit := min(charged, max(0, gainsInit-lossesInit-carried-exempt))
		res.Figures = append(res.Figures,
			Figure{ID: "cgt.charged.initial", Label: "Net gain charged that arose 1 January to 30 November", Form: "CG1", Amount: eur(chargedInit), Sources: ids, Rules: cgtRules},
			Figure{ID: "cgt.charged.later", Label: "Net gain charged that arose in December", Form: "CG1", Amount: eur(charged - chargedInit), Sources: ids, Rules: cgtRules})
		if atEarlier > 0 {
			res.Figures = append(res.Figures, Figure{ID: "cgt.charged.earlier-rate", Label: "Part of the net gain charged at 33% (sales up to 6 October)", Form: "CG1", Amount: eur(atEarlier), Sources: ids, Rules: cgtRules})
		}
	}
	if released > 0 {
		res.Figures = append(res.Figures, Figure{ID: "cgt.losses.released", Label: "Earlier 4-week-restricted losses set against gains on the shares bought back (included in allowable losses)",
			Form: "CG1", Amount: eur(released), Sources: releasedIDs, Rules: []string{rules.ShareWindowDays.ID}})
	}
	if restricted > 0 {
		res.Figures = append(res.Figures, Figure{ID: "cgt.losses.restricted", Label: "Losses restricted by the 4-week rule (only usable against a gain on the shares bought back)",
			Form: "CG1", Amount: eur(restricted), Sources: restrictedIDs, Rules: []string{rules.ShareWindowDays.ID}})
	}

	ret := dl["cgt.return"]
	detail := "Report every disposal, even if no tax is due."
	if taxYear.Minor == 0 {
		detail += " Your net gains are covered by the annual exemption, so the tax is €0."
	}
	res.Tasks = append(res.Tasks, Task{ID: "file.cg1", Title: fmt.Sprintf("File your %d CGT return", year), Detail: detail, Due: ret.Date, Source: ret.Source})
	if taxInit.Minor > 0 {
		d := dl["cgt.pay.initial"]
		res.Tasks = append(res.Tasks, Task{ID: "pay.cgt.initial", Title: fmt.Sprintf("Pay %s CGT (gains 1 Jan to 30 Nov)", taxInit), Due: d.Date, Source: d.Source})
	}
	if taxLater.Minor > 0 {
		d := dl["cgt.pay.later"]
		res.Tasks = append(res.Tasks, Task{ID: "pay.cgt.later", Title: fmt.Sprintf("Pay %s CGT (December gains)", taxLater), Due: d.Date, Source: d.Source})
	}
	return nil
}

// LoanLossNote explains why taxfold never claims losses on direct loans.
const LoanLossNote = "Losses on loans you made directly (for example crowdfunding subordinated loans) are generally not allowable for CGT unless the loan is a 'debt on a security' (TCA 1997 s541). taxfold does not claim them. Source: " + srcDebtsS541

func addDays(date string, n int) string {
	t, err := time.Parse(model.DateLayout, date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, n).Format(model.DateLayout)
}

// rescale changes the total quantity of lots from held to after, keeping each
// lot's cost and share of the holding; rounding goes to the last lot. Exact
// integer arithmetic (quantities are fixed point; products can exceed int64).
func rescale[L any](lots []L, held, after int64, qty func(*L) *int64) []L {
	out := append([]L(nil), lots...)
	var total int64
	for i := range out {
		q := qty(&out[i])
		n := new(big.Int).Mul(big.NewInt(*q), big.NewInt(after))
		n.Quo(n, big.NewInt(held))
		*q = n.Int64()
		total += *q
	}
	if len(out) > 0 {
		*qty(&out[len(out)-1]) += after - total
	}
	return out
}

func qtyText(q int64) string {
	sign := ""
	if q < 0 {
		sign, q = "-", -q
	}
	s := fmt.Sprintf("%s%d.%08d", sign, q/model.QtyScale, q%model.QtyScale)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}

// reacquired is the quantity of the same asset bought in the days after a sale.
func reacquired(sorted []model.Trade, sell model.Trade, days int) int64 {
	end := addDays(sell.Date, days)
	var n int64
	for _, t := range sorted {
		if t.Asset == sell.Asset && t.Side == model.Buy && t.Date > sell.Date && t.Date <= end {
			n += t.Qty
		}
	}
	return n
}

func concat(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func slug(s string) string { return strings.ToLower(strings.ReplaceAll(s, " ", "-")) }

// sideReorg marks a reorganisation the person entered, in the sorted list.
const sideReorg model.Side = "_reorg"

// rewardFlag sums the year's crypto rewards per asset in one flag: Revenue's
// guidance does not say how they are taxed, so taxfold counts no income.
func rewardFlag(res *Result, year int, rewards []model.Trade, decision model.Tri) {
	if len(rewards) == 0 {
		return
	}
	qty := map[string]int64{}
	var value int64
	var assets, refs []string
	unvalued := 0
	for _, t := range rewards {
		if _, ok := qty[t.Asset]; !ok {
			assets = append(assets, t.Asset)
		}
		qty[t.Asset] += t.Qty
		value += t.Total.Minor
		if t.Total.Minor == 0 {
			unvalued++
		}
		refs = append(refs, t.ID)
	}
	decided := decision == model.Yes || decision == model.No
	if decided && unvalued == 0 {
		return
	}
	sort.Strings(assets)
	parts := make([]string, len(assets))
	for i, a := range assets {
		parts[i] = qtyText(qty[a]) + " " + a
	}
	valueNote := fmt.Sprintf("worth %s (from the export or prices you entered)", eur(value))
	if unvalued > 0 {
		valueNote = fmt.Sprintf("%d of them with no value. Add a price for the coin (`taxfold value price`, or the Values page); until then their cost is zero, which overstates a later gain rather than understating it", unvalued)
	}
	decisionNote := "Revenue's crypto manual (Part 02-01-03) does not say how staking or similar rewards are taxed; they may be income when received, at their value then. " +
		"taxfold counts no income for them until you decide (`taxfold settings --rewards-income yes|no`, or the Settings page)."
	switch decision {
	case model.Yes:
		decisionNote = "You chose to count rewards as income: only the valued ones are in the income figure."
	case model.No:
		decisionNote = "You chose not to count rewards as income."
	}
	res.Flags = append(res.Flags, Flag{ID: fmt.Sprintf("crypto.rewards.%d", year),
		Message: fmt.Sprintf("You received %d crypto rewards in %d (%s), %s. %s Source: %s",
			len(rewards), year, strings.Join(parts, ", "), valueNote, decisionNote, srcCryptoTDM),
		Refs: refs})
}

// uscOn is the USC on a year's total income (cents): none at or below the
// exemption limit, otherwise every euro band by band, rounded to the cent.
func uscOn(income int64, r Rules) int64 {
	if income <= r.USCExempt.Value {
		return 0
	}
	var prev, sum int64 // sum in cents x bps
	for _, b := range r.USCBands {
		upto := b.Upto.Value
		if b.Upto.ID == "" || upto > income {
			upto = income
		}
		if upto > prev {
			sum += (upto - prev) * b.Rate.Value
			prev = upto
		}
		if prev >= income {
			break
		}
	}
	return (sum + 5000) / 10000
}

// attachRestricted spreads a loss restricted by s581(3) over the buys that
// bought the shares back (within the window after the sale, earliest first,
// up to n shares), so it is released when those shares are sold.
func attachRestricted(sorted []model.Trade, sell model.Trade, days int, n, restricted int64, pending map[string]int64) {
	end := addDays(sell.Date, days)
	left, given := n, int64(0)
	for _, t := range sorted {
		if left == 0 {
			break
		}
		if t.Asset != sell.Asset || t.Side != model.Buy || t.Date <= sell.Date || t.Date > end {
			continue
		}
		take := min(left, t.Qty)
		left -= take
		share := restricted * take / n
		if left == 0 {
			share = restricted - given // the last buy takes the rounding remainder
		}
		pending[t.ID] += share
		given += share
	}
}
