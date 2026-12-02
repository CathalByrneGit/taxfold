package app

import (
	"fmt"
	"sort"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/checks"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// Summary sets the years side by side: income by kind and institution,
// fees paid, and realised gains and losses. Amounts are in euro (payments in
// other currencies converted at ECB rates where a rates file is loaded).
// It describes the records; the tax figures are in each year's report.
type Summary struct {
	Years     []SummaryYear `json:"years"`
	NotInEUR  int           `json:"not_in_eur"` // payments left out: no exchange rate
	FeesNotes []string      `json:"fees_notes"`
	Notice    string        `json:"notice"`
}

// SummaryYear is one calendar (tax) year.
type SummaryYear struct {
	Year              int               `json:"year"`
	Interest          money.Amount      `json:"interest"`           // as received
	Dividends         money.Amount      `json:"dividends"`          // as received
	FundDistributions money.Amount      `json:"fund_distributions"` // as received
	OtherIncome       money.Amount      `json:"other_income"`
	Fees              money.Amount      `json:"fees"` // paid, less refunds of fees
	Gains             money.Amount      `json:"gains"`
	Losses            money.Amount      `json:"losses"`
	Disposals         int               `json:"disposals"`
	Institutions      []SummaryInstLine `json:"institutions"`
	// Accounts with printed balances: average balance and effective interest rate.
	Accounts []SummaryAccount `json:"accounts"`
}

// SummaryAccount is an account whose statements show balances. The
// effective rate is the interest received over the days covered, divided by
// the average balance on those days, annualised (a description of what the
// account paid, not a tax figure).
type SummaryAccount struct {
	Account        string       `json:"account"`
	From           string       `json:"from"`
	To             string       `json:"to"`
	Days           int          `json:"days"`
	AverageBalance money.Amount `json:"average_balance"`
	Interest       money.Amount `json:"interest"`
	EffectiveRate  string       `json:"effective_rate,omitempty"` // e.g. "2.35%"; empty if it cannot be worked out
}

// minRateDays is the fewest days of balances for an effective rate.
const minRateDays = 30

// SummaryInstLine is one institution's part of a year.
type SummaryInstLine struct {
	Institution       string       `json:"institution"`
	Interest          money.Amount `json:"interest"`
	Dividends         money.Amount `json:"dividends"`
	FundDistributions money.Amount `json:"fund_distributions"`
	Fees              money.Amount `json:"fees"`
	Records           int          `json:"records"`
}

func zero() money.Amount { return money.New(0, "EUR") }

// Summary builds the year-on-year view across every year with records.
func (a *App) Summary() (*Summary, error) {
	recs, _, err := a.recordsToEUR(a.S.Records())
	if err != nil {
		return nil, err
	}
	s := &Summary{Years: []SummaryYear{}, Notice: ie.Notice, FeesNotes: []string{
		"Fees are the fee payments in your statements (custody, account and card fees), less fee refunds.",
		"Trading commissions and crypto exchange fees are not here: taxfold counts them in each trade's cost or proceeds, where they reduce the gain.",
		"The FX spread a broker or app charges on currency conversion is not shown in exports, so it cannot be totalled.",
	}}
	years := map[int]*SummaryYear{}
	insts := map[int]map[string]*SummaryInstLine{}
	year := func(y int) *SummaryYear {
		if years[y] == nil {
			years[y] = &SummaryYear{Year: y, Interest: zero(), Dividends: zero(), FundDistributions: zero(), OtherIncome: zero(),
				Fees: zero(), Gains: zero(), Losses: zero(), Institutions: []SummaryInstLine{}, Accounts: []SummaryAccount{}}
			insts[y] = map[string]*SummaryInstLine{}
		}
		return years[y]
	}
	for _, r := range recs {
		y := year(r.Year())
		if r.Amount.Currency != "EUR" {
			s.NotInEUR++
			continue
		}
		in := insts[y.Year][r.Institution]
		if in == nil {
			in = &SummaryInstLine{Institution: r.Institution, Interest: zero(), Dividends: zero(), FundDistributions: zero(), Fees: zero()}
			insts[y.Year][r.Institution] = in
		}
		in.Records++
		m := r.Amount.Minor
		switch r.Kind {
		case model.KindInterest:
			y.Interest.Minor += m
			in.Interest.Minor += m
		case model.KindDividendIrish, model.KindDividendForeign:
			y.Dividends.Minor += m
			in.Dividends.Minor += m
		case model.KindFundDistribution:
			y.FundDistributions.Minor += m
			in.FundDistributions.Minor += m
		case model.KindOtherIncome:
			y.OtherIncome.Minor += m
		case model.KindFee:
			y.Fees.Minor -= m // fees are negative; a refund of a fee is positive
			in.Fees.Minor -= m
		}
	}
	// Realised CGT for every year, from the engine's full history.
	trades, _, _, err := a.toEUR(a.S.Trades())
	if err != nil {
		return nil, err
	}
	if trades, _, err = a.applyPrices(trades); err != nil {
		return nil, err
	}
	if ys := ie.Years(); len(ys) > 0 {
		res, err := ie.Compute(ys[len(ys)-1], recs, trades, a.S.Settings(), ie.Inputs{Reorgs: a.activeReorgs()})
		if err != nil {
			return nil, err
		}
		for _, yt := range res.YearTotals {
			y := year(yt.Year)
			y.Gains, y.Losses, y.Disposals = yt.Gains, yt.Losses, yt.Disposals
		}
	}
	for y, sy := range years {
		sy.Accounts = accountRates(recs, y)
		for _, in := range insts[y] {
			sy.Institutions = append(sy.Institutions, *in)
		}
		sort.Slice(sy.Institutions, func(i, j int) bool { return sy.Institutions[i].Institution < sy.Institutions[j].Institution })
		s.Years = append(s.Years, *sy)
	}
	sort.Slice(s.Years, func(i, j int) bool { return s.Years[i].Year > s.Years[j].Year })
	return s, nil
}

// accountRates works out, for each account with balances, its average
// balance and effective interest rate in a year.
func accountRates(recs []model.Record, year int) []SummaryAccount {
	byAcct := map[string]map[string][]model.Record{}
	interest := map[string]int64{}
	var names []string
	for _, r := range recs {
		if r.Amount.Currency != "EUR" {
			continue
		}
		k := checks.BalanceKey(r)
		if r.Kind == model.KindInterest && r.Year() == year {
			interest[k] += r.Amount.Minor
		}
		if r.Balance == nil {
			continue
		}
		if byAcct[k] == nil {
			byAcct[k] = map[string][]model.Record{}
			names = append(names, k)
		}
		byAcct[k][r.FileHash] = append(byAcct[k][r.FileHash], r)
	}
	sort.Strings(names)
	out := []SummaryAccount{}
	start, end := fmt.Sprintf("%d-01-01", year), fmt.Sprintf("%d-12-31", year)
	for _, name := range names {
		// One balance per day: the last one shown that day, files in date order.
		var runs [][]model.Record
		for _, rs := range byAcct[name] {
			if o := checks.OrderedBalances(rs); len(o) > 0 {
				runs = append(runs, o)
			}
		}
		sort.Slice(runs, func(i, j int) bool { return runs[i][0].Date < runs[j][0].Date })
		daily := map[string]int64{}
		var dates []string
		for _, run := range runs {
			for _, r := range run {
				if _, seen := daily[r.Date]; !seen {
					dates = append(dates, r.Date)
				}
				daily[r.Date] = r.Balance.Minor
			}
		}
		sort.Strings(dates)
		if len(dates) == 0 || dates[0] > end || dates[len(dates)-1] < start {
			continue
		}
		from, to := max(start, dates[0]), min(end, dates[len(dates)-1])
		var sum int64 // cent-days
		days := 0
		bal, i := int64(0), 0
		for i < len(dates) && dates[i] <= from {
			bal = daily[dates[i]]
			i++
		}
		d, _ := time.Parse(model.DateLayout, from)
		last, _ := time.Parse(model.DateLayout, to)
		for ; !d.After(last); d = d.AddDate(0, 0, 1) {
			ds := d.Format(model.DateLayout)
			for i < len(dates) && dates[i] <= ds {
				bal = daily[dates[i]]
				i++
			}
			sum += bal
			days++
		}
		a := SummaryAccount{Account: name, From: from, To: to, Days: days, Interest: money.New(interest[name], "EUR"), AverageBalance: zero()}
		if days > 0 {
			a.AverageBalance = money.New((sum+int64(days)/2)/int64(days), "EUR")
		}
		if days >= minRateDays && sum > 0 && interest[name] > 0 {
			// rate = interest / average balance x 365 / days = interest x 365 / sum, in basis points.
			bps := (interest[name]*365*10000*2 + sum) / (2 * sum)
			a.EffectiveRate = fmt.Sprintf("%d.%02d%%", bps/100, bps%100)
		}
		out = append(out, a)
	}
	return out
}
