// Package ie computes what an Irish-resident PAYE individual needs to declare
// and pay for a tax year.
//
// Every rate, threshold and deadline lives in the tables in this file with a
// source URL (AGENTS.md #3, #4). Calculation code reads them; it never
// contains magic numbers.
package ie

import (
	"fmt"
	"sort"
)

// Value is one sourced rule value. Rates are in basis points (3300 = 33%);
// amounts are in euro cents.
type Value struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Value  int64  `json:"value"`
	Unit   string `json:"unit"` // "bps" or "EUR cents"
	Source string `json:"source"`
}

// Rules is the rule set for one tax year.
type Rules struct {
	Year int
	// CGTRate is the main rate. In a year the rate changed it is the later
	// one, and CGTEarlierRate applies to disposals before CGTRateFrom.
	CGTRate           Value
	CGTEarlierRate    Value
	CGTRateFrom       string
	CGTExemption      Value
	DIRTRate          Value
	DWTRate           Value
	ExitTaxRate       Value
	NonPAYENetLimit   Value // above this, file Form 11
	NonPAYEGrossLimit Value // above this, file Form 11
	// DividendTreatyRate is the withholding rate a treaty allows the source
	// country on portfolio dividends paid to Irish residents, by country code.
	// Foreign tax up to this rate is creditable against Irish tax on the same
	// dividend; any excess must be reclaimed from the foreign tax authority.
	DividendTreatyRate map[string]Value
	// ShareWindowDays is the "4 weeks" of TCA 1997 s581: shares sold are
	// matched with shares bought in that many days before, and a loss is
	// restricted if they are bought back within that many days after.
	ShareWindowDays Value
	// SchemeCost is the share of market value that is the CGT cost of
	// shares from an employer scheme: the price paid plus the amount taxed
	// as income (TCA 1997 s552), or the market value for shares already in
	// issue; for RSUs and ESPP shares both come to the market value on the day.
	SchemeCost Value
	// USC: total income at or below USCExempt pays none; above it, every
	// euro is charged band by band. The last band has no limit (Upto zero).
	// Empty for a year whose rates taxfold does not have yet.
	USCExempt Value
	USCBands  []USCBand
	// PRSIUnearned is the PRSI rate on unearned income (dividends, interest)
	// for the year, in parts per million (a mid-year change gives a blended
	// annual rate). Zero when taxfold does not have it yet.
	PRSIUnearned Value
	// Reliefs are the PAYE credits and reliefs taxfold works out from
	// amounts the person enters. Empty (ID "") for a year it lacks.
	Reliefs ReliefRules
	// Bands are the income tax cut-off points. Empty for a year taxfold lacks.
	Bands RateBands
}

// USCBand charges Rate on income up to Upto (EUR cents); a zero Upto means
// no limit.
type USCBand struct {
	Upto Value
	Rate Value
}

// Source URLs. One place, so a moved page is a one-line fix.
const (
	srcCGTCalc       = "https://www.revenue.ie/en/gains-gifts-and-inheritance/transfering-an-asset/how-to-calculate-CGT.aspx"
	srcCGTExempt     = "https://www.revenue.ie/en/gains-gifts-and-inheritance/transfering-an-asset/what-is-exempt-from-cgt.aspx"
	srcCGTPayFile    = "https://www.revenue.ie/en/gains-gifts-and-inheritance/transfering-an-asset/when-and-how-do-you-pay-and-file-cgt.aspx"
	srcEUInterest    = "https://www.ccpc.ie/consumers/money/saving/saving-in-other-eu-countries/"
	srcDividends     = "https://revenue.ie/en/additional-incomes/dividend-income/index.aspx"
	srcWhichReturn   = "https://revenue.ie/en/additional-incomes/do-you-need-to-submit-a-tax-return/index.aspx"
	srcPayAndFile    = "https://www.revenue.ie/en/tax-professionals/tdm/income-tax-capital-gains-tax-corporation-tax/part-41/41-00-28-20250722152008.pdf"
	srcDebtsS541     = "https://www.irishstatutebook.ie/1997/en/act/pub/0039/sec0541.html"
	srcShareExchange = "https://www.revenue.ie/en/tax-professionals/tdm/income-tax-capital-gains-tax-corporation-tax/part-19/19-04-10.pdf"
	srcS584          = "https://www.irishstatutebook.ie/1997/en/act/pub/0039/sec0584.html"
	srcHealth        = "https://www.revenue.ie/en/personal-tax-credits-reliefs-and-exemptions/health-and-age/health-expenses/index.aspx"
	srcRentCredit    = "https://www.revenue.ie/en/personal-tax-credits-reliefs-and-exemptions/land-and-property/rent-credit/how-much-claim.aspx"
	srcRemoteWork    = "https://www.revenue.ie/en/jobs-and-pensions/eworking/calculate-allowable-remote-working-costs.aspx"
	srcTuition       = "https://www.revenue.ie/en/personal-tax-credits-reliefs-and-exemptions/education/tuition-fees-paid-for-third-level-education/how-do-you-calculate-the-relief.aspx"
	srcPensionLimits = "https://www.revenue.ie/en/jobs-and-pensions/pension/relief/tax-relief-limits.aspx"
	srcFlatRate      = "https://www.revenue.ie/en/personal-tax-credits-reliefs-and-exemptions/documents/flat-rate-expenses.pdf"
	srcRSU           = "https://www.revenue.ie/en/additional-incomes/employment-related-shares/taxation-of-employment-related-shares/restricted-stock-units.aspx"
	srcRSUManual     = "https://www.revenue.ie/en/tax-professionals/tdm/share-schemes/chapter-02.pdf"
	srcESPP          = "https://www.revenue.ie/en/additional-incomes/employment-related-shares/taxation-of-employment-related-shares/employee-share-purchase-plans.aspx"
	srcSchemeCost    = "https://www.revenue.ie/en/tax-professionals/tdm/share-schemes/Chapter-08.pdf"
	srcFourYear      = "https://www.revenue.ie/en/personal-tax-credits-reliefs-and-exemptions/four-year-rule/index.aspx"
	srcCGTLoss       = "https://www.revenue.ie/en/gains-gifts-and-inheritance/transfering-an-asset/if-you-make-a-loss.aspx"
	srcS581          = "https://www.revenue.ie/en/tax-professionals/tdm-wm/income-tax-capital-gains-tax-corporation-tax/part-19/19-04-03.pdf"
	srcUSC           = "https://www.revenue.ie/en/jobs-and-pensions/usc/standard-rates-thresholds.aspx"
	srcUSCDeposit    = "https://www.revenue.ie/en/additional-incomes/dirt/index.aspx"
	srcPRSI2026      = "https://assets.gov.ie/static/documents/9c18b85f/20260520_Rates_of_Payment_Booklet_-_SW19_-_2026_May.pdf"
	srcCryptoTDM     = "https://www.revenue.ie/en/tax-professionals/tdm/income-tax-capital-gains-tax-corporation-tax/part-02/02-01-03.pdf"
	srcUSTreaty      = "https://www.revenue.ie/en/tax-professionals/documents/double-taxation-treaties/u/usa-1997.pdf"
	srcForeignTax    = "https://www.revenue.ie/en/tax-professionals/tdm/income-tax-capital-gains-tax-corporation-tax/part-34/34-00-01.pdf"
	srcExitTax2026   = "https://www.mccannfitzgerald.com/knowledge/asset-management-and-investment-funds/budget-2027-a-welcome-step-on-deemed-disposal-but-the-job-isnt-finished2"
	srcExitTax2027   = "https://www.crowe.com/ie/insights/budget-2027-highlights"
)

func base(year int) Rules {
	return Rules{
		Year:              year,
		CGTRate:           Value{"ie.cgt.rate", "Capital gains tax rate", 3300, "bps", srcCGTCalc},
		CGTExemption:      Value{"ie.cgt.exemption", "Annual CGT personal exemption", 127000, "EUR cents", srcCGTExempt},
		DIRTRate:          Value{"ie.dirt.rate", "DIRT rate (also applies to untaxed EU deposit interest)", 3300, "bps", srcEUInterest},
		DWTRate:           Value{"ie.dwt.rate", "Dividend withholding tax on Irish dividends", 2500, "bps", srcDividends},
		NonPAYENetLimit:   Value{"ie.nonpaye.net", "Net non-PAYE income limit for Form 12", 500000, "EUR cents", srcWhichReturn},
		NonPAYEGrossLimit: Value{"ie.nonpaye.gross", "Gross non-PAYE income limit for Form 12", 3000000, "EUR cents", srcWhichReturn},
		SchemeCost:        Value{"ie.cgt.scheme.cost", "Shares from an employer (RSUs, ESPP): CGT cost is the price paid plus the amount taxed as income, i.e. the market value on the vesting or purchase day (TCA 1997 s552)", 10000, "bps", srcSchemeCost},
		ShareWindowDays:   Value{"ie.cgt.s581.window", "Shares bought and sold within 4 weeks: identification and loss restriction (TCA 1997 s581)", 28, "days", srcS581},
		DividendTreatyRate: map[string]Value{
			// Ireland-US convention 1997, Article 10(2)(b): 15% on portfolio dividends.
			"US": {"ie.treaty.us.dividends", "US tax on dividends to Irish residents allowed by the treaty (portfolio holdings), creditable in Ireland", 1500, "bps", srcUSTreaty},
		},
	}
}

// table holds supported years. A rule change is a new entry, never an edit.
var table = map[int]Rules{
	2026: func() Rules {
		r := base(2026)
		r.CGTEarlierRate, r.CGTRate, r.CGTRateFrom = r.CGTRate, cgtRate31(), cgtRateChange
		r.ExitTaxRate = Value{"ie.exit.rate.2026", "Exit tax on funds and ETFs (from 1 Jan 2026)", 3800, "bps", srcExitTax2026}
		// Budget 2026: the 2% band rises to €28,700 from 1 January 2026.
		r.USCExempt = Value{"ie.usc.exempt.2026", "USC: no USC if total income is at or below", 1300000, "EUR cents", srcUSC}
		r.USCBands = []USCBand{
			{Value{"ie.usc.band1.2026", "USC 0.5% band: income up to", 1201200, "EUR cents", srcUSC}, Value{"ie.usc.rate1.2026", "USC rate on the first band", 50, "bps", srcUSC}},
			{Value{"ie.usc.band2.2026", "USC 2% band: income up to", 2870000, "EUR cents", srcUSC}, Value{"ie.usc.rate2.2026", "USC rate on the second band", 200, "bps", srcUSC}},
			{Value{"ie.usc.band3.2026", "USC 3% band: income up to", 7004400, "EUR cents", srcUSC}, Value{"ie.usc.rate3.2026", "USC rate on the third band", 300, "bps", srcUSC}},
			{Value{}, Value{"ie.usc.rate4.2026", "USC rate on income above the third band", 800, "bps", srcUSC}},
		}
		// 4.2% to 30 September and 4.35% from 1 October 2026: 4.2375% on 2026 income.
		r.Reliefs = reliefs2026()
		r.Bands = rateBands2026()
		r.PRSIUnearned = Value{"ie.prsi.unearned.2026", "PRSI on unearned income (dividends, interest) for 2026, blended for the 1 October rise", 42375, "ppm", srcPRSI2026}
		return r
	}(),
	2027: func() Rules {
		r := base(2027)
		r.CGTRate = cgtRate31()
		r.ExitTaxRate = Value{"ie.exit.rate.2027", "Exit tax on funds and ETFs (from 1 Jan 2027)", 3500, "bps", srcExitTax2027}
		return r
	}(),
}

// For returns the rules for a year.
func For(year int) (Rules, error) {
	r, ok := table[year]
	if !ok {
		return Rules{}, fmt.Errorf("ie: no rules for tax year %d (supported: %v)", year, Years())
	}
	return r, nil
}

// Years lists supported tax years.
func Years() []int {
	var ys []int
	for y := range table {
		ys = append(ys, y)
	}
	sort.Ints(ys)
	return ys
}

// All lists the year's values for display and `taxfold explain`.
func (r Rules) All() []Value {
	vs := []Value{r.CGTRate, r.CGTExemption, r.DIRTRate, r.DWTRate, r.ExitTaxRate, r.NonPAYENetLimit, r.NonPAYEGrossLimit, r.ShareWindowDays}
	if r.CGTEarlierRate.ID != "" {
		vs = append(vs, r.CGTEarlierRate)
	}
	if r.USCExempt.ID != "" {
		vs = append(vs, r.USCExempt)
	}
	for _, b := range r.USCBands {
		if b.Upto.ID != "" {
			vs = append(vs, b.Upto)
		}
		vs = append(vs, b.Rate)
	}
	if r.PRSIUnearned.ID != "" {
		vs = append(vs, r.PRSIUnearned)
	}
	for _, c := range TreatyCountries() {
		vs = append(vs, r.DividendTreatyRate[c])
	}
	return vs
}

// Deadlines for a tax year. Dates follow fixed statutory patterns; each carries its source.
type Deadline struct {
	ID     string `json:"id"`
	Date   string `json:"date"`
	Label  string `json:"label"`
	Source string `json:"source"`
}

func deadlines(year int) map[string]Deadline {
	return map[string]Deadline{
		"cgt.pay.initial": {"ie.deadline.cgt.pay.initial", fmt.Sprintf("%d-12-15", year), "Pay CGT on gains made 1 January to 30 November", srcCGTPayFile},
		"cgt.pay.later":   {"ie.deadline.cgt.pay.later", fmt.Sprintf("%d-01-31", year+1), "Pay CGT on gains made in December", srcCGTPayFile},
		"cgt.return":      {"ie.deadline.cgt.return", fmt.Sprintf("%d-10-31", year+1), "File CGT return (Form CG1, or Form 11 if self-assessed)", srcCGTCalc},
		"form11.payfile":  {"ie.deadline.form11", fmt.Sprintf("%d-10-31", year+1), "Pay and file Form 11", srcPayAndFile},
	}
}

// DeadlineFor returns one of a year's statutory deadlines by key
// ("cgt.pay.initial", "cgt.pay.later", "cgt.return", "form11.payfile").
func DeadlineFor(year int, key string) Deadline { return deadlines(year)[key] }

// TreatyCountries lists the country codes with a dividend treaty rate, sorted.
func TreatyCountries() []string {
	var cs []string
	for c := range base(0).DividendTreatyRate {
		cs = append(cs, c)
	}
	sort.Strings(cs)
	return cs
}
