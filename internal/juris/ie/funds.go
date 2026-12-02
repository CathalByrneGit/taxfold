package ie

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// Sources for the fund (ETF) regime.
const (
	srcOffshoreFunds = "https://www.revenue.ie/en/tax-professionals/tdm/income-tax-capital-gains-tax-corporation-tax/part-27/27-04-01-20210901140723.pdf"
	srcOffshoreS896  = "https://www.charteredaccountants.ie/taxsource/1997/en/act/pub/0039/nfg/sec0747C-nfg.html"
)

// deemedDisposalYears is the statutory interval for the deemed disposal of fund units.
const deemedDisposalYears = 8

// euFundDomiciles are ISIN prefixes for EU/EEA fund domiciles other than Ireland.
// Buying units in one of these makes you a chargeable person (Form 11).
var euFundDomiciles = map[string]bool{
	"LU": true, "DE": true, "FR": true, "NL": true, "AT": true, "BE": true, "ES": true, "IT": true,
	"FI": true, "SE": true, "DK": true, "PT": true, "NO": true, "LI": true, "MT": true, "CY": true,
}

// FundDisposal is one matched sale of fund units.
type FundDisposal struct {
	TradeID  string       `json:"trade_id"`
	Date     string       `json:"date"`
	Asset    string       `json:"asset"`
	ISIN     string       `json:"isin,omitempty"`
	Qty      int64        `json:"qty"`
	Proceeds money.Amount `json:"proceeds"`
	Cost     money.Amount `json:"cost"`
	Gain     money.Amount `json:"gain"`
	Lots     []string     `json:"lots"`
}

// DeemedDisposal is an 8-year anniversary of a fund purchase still held.
type DeemedDisposal struct {
	TradeID string       `json:"trade_id"`
	Asset   string       `json:"asset"`
	ISIN    string       `json:"isin,omitempty"`
	Bought  string       `json:"bought"`
	Date    string       `json:"date"`
	Qty     int64        `json:"qty"`
	Cost    money.Amount `json:"cost"`
}

// exitRate returns the rate to use and the rule describing it. A rate in
// settings overrides the law and is labelled as the person's choice.
func exitRate(rules Rules, set model.Settings) (int64, Value) {
	if set.ExitTaxRateBps > 0 {
		return set.ExitTaxRateBps, Value{ID: "settings.exit.rate", Label: "Exit tax rate (your setting, overrides the rate in law)",
			Value: set.ExitTaxRateBps, Unit: "bps", Source: "taxfold settings"}
	}
	return rules.ExitTaxRate.Value, rules.ExitTaxRate
}

func fundKey(t model.Trade) string {
	if t.ISIN != "" {
		return t.ISIN
	}
	return t.Asset
}

// fundLot is units from one purchase still held after FIFO matching.
type fundLot struct {
	t    model.Trade
	qty  int64
	cost int64
}

// fundSale is one sale matched FIFO against earlier purchases.
type fundSale struct {
	t         model.Trade
	cost      int64
	lots      []string
	unmatched int64 // units sold with no purchase to match
}

// matchFunds matches every fund sale FIFO per ISIN (or asset name) across all
// known trades. It returns the units still held, per fund, and each sale.
func matchFunds(trades []model.Trade) (map[string][]*fundLot, []fundSale) {
	var funds []model.Trade
	for _, t := range trades {
		if t.IsFund() {
			funds = append(funds, t)
		}
	}
	sort.SliceStable(funds, func(i, j int) bool { return funds[i].Date < funds[j].Date })
	pools := map[string][]*fundLot{}
	var sales []fundSale
	for _, t := range funds {
		key := fundKey(t)
		if t.Side == model.Buy {
			pools[key] = append(pools[key], &fundLot{t, t.Qty, t.Total.Minor})
			continue
		}
		if t.Side != model.Sell {
			continue // corporate actions on funds are flagged by the CGT pass, not matched here
		}
		m := fundSale{t: t}
		remaining := t.Qty
		pool := pools[key]
		for remaining > 0 && len(pool) > 0 {
			l := pool[0]
			take := min(remaining, l.qty)
			part := l.cost * take / l.qty
			m.cost += part
			l.cost -= part
			l.qty -= take
			remaining -= take
			m.lots = append(m.lots, l.t.ID)
			if l.qty == 0 {
				pool = pool[1:]
			}
		}
		pools[key] = pool
		m.unmatched = remaining
		sales = append(sales, m)
	}
	return pools, sales
}

// UpcomingDeemedDisposals returns, for each purchase of fund units still
// held, its next 8-year anniversary falling after tax year afterYear. Held
// means after every imported sale, so later sales already count.
func UpcomingDeemedDisposals(trades []model.Trade, afterYear int) []DeemedDisposal {
	pools, _ := matchFunds(trades)
	out := []DeemedDisposal{}
	for _, key := range sortedPoolKeys(pools) {
		for _, l := range pools[key] {
			if l.qty == 0 {
				continue
			}
			for n := 1; ; n++ {
				anniv := addYears(l.t.Date, deemedDisposalYears*n)
				if yearOf(anniv) > afterYear {
					out = append(out, DeemedDisposal{TradeID: l.t.ID, Asset: l.t.Asset, ISIN: l.t.ISIN,
						Bought: l.t.Date, Date: anniv, Qty: l.qty, Cost: eur(l.cost)})
					break
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}

// computeFunds handles ETF and fund disposals, distributions and deemed
// disposals at the exit-tax rate. There is no annual exemption and no loss
// relief for these.
func computeFunds(res *Result, year int, recs []model.Record, trades []model.Trade, rules Rules, set model.Settings, dl map[string]Deadline) int64 {
	rate, rateRule := exitRate(rules, set)
	usedRate := false

	pools, sales := matchFunds(trades)
	var acquiredEU, acquiredUnknown []string
	hasFunds := false
	for _, t := range trades {
		hasFunds = hasFunds || t.IsFund()
		if t.IsFund() && t.Side == model.Buy && t.Year() == year {
			switch dom := domicile(t.ISIN); {
			case dom == "":
				acquiredUnknown = append(acquiredUnknown, t.ID)
			case dom != "IE":
				acquiredEU = append(acquiredEU, t.ID)
			}
		}
	}
	for _, m := range sales {
		t := m.t
		if t.Year() != year {
			continue
		}
		if m.unmatched > 0 {
			res.Flags = append(res.Flags, Flag{ID: "fund.unmatched." + t.ID,
				Message: fmt.Sprintf("Sold more %s on %s than taxfold has purchases for. Import the missing buys.", t.Asset, t.Date), Refs: []string{t.ID}})
		}
		res.FundDisposals = append(res.FundDisposals, FundDisposal{TradeID: t.ID, Date: t.Date, Asset: t.Asset, ISIN: t.ISIN,
			Qty: t.Qty, Proceeds: t.Total, Cost: eur(m.cost), Gain: eur(t.Total.Minor - m.cost), Lots: m.lots})
	}

	// Deemed disposals: every 8th anniversary of units still held at that date.
	for _, key := range sortedPoolKeys(pools) {
		for _, l := range pools[key] {
			if l.qty == 0 {
				continue
			}
			for n := 1; ; n++ {
				anniv := addYears(l.t.Date, deemedDisposalYears*n)
				ay := yearOf(anniv)
				if ay > year+1 {
					break
				}
				if ay == year {
					res.DeemedDisposals = append(res.DeemedDisposals, DeemedDisposal{TradeID: l.t.ID, Asset: l.t.Asset, ISIN: l.t.ISIN,
						Bought: l.t.Date, Date: anniv, Qty: l.qty, Cost: eur(l.cost)})
				}
				if ay == year+1 {
					res.Flags = append(res.Flags, Flag{ID: "fund.deemed.upcoming." + l.t.ID,
						Message: fmt.Sprintf("Heads up: %s bought on %s reaches its 8-year deemed disposal on %s (tax year %d).", l.t.Asset, l.t.Date, anniv, ay),
						Refs:    []string{l.t.ID}})
				}
			}
		}
	}

	var gains, losses int64
	var gainIDs []string
	for _, d := range res.FundDisposals {
		gainIDs = append(gainIDs, d.TradeID)
		if d.Gain.Minor >= 0 {
			gains += d.Gain.Minor
		} else {
			losses -= d.Gain.Minor
		}
	}
	var dist int64
	var distIDs []string
	for _, r := range recs {
		if r.Year() == year && r.Kind == model.KindFundDistribution && r.Amount.Currency == "EUR" {
			dist += r.Amount.Minor
			distIDs = append(distIDs, r.ID)
		}
	}

	rid := []string{rateRule.ID}
	add := func(f Figure) { res.Figures = append(res.Figures, f) }
	if len(res.FundDisposals) > 0 {
		usedRate = true
		add(Figure{ID: "funds.gains", Label: "Gains on selling funds and ETFs", Form: "Form 11", Amount: eur(gains), Sources: gainIDs, Rules: rid})
		add(Figure{ID: "funds.gains.tax", Label: "Exit tax on those gains", Form: "Form 11", Amount: eur(gains).MulRate(rate), Sources: gainIDs, Rules: rid})
		if losses > 0 {
			add(Figure{ID: "funds.losses", Label: "Losses on selling funds and ETFs (no relief available)", Amount: eur(losses), Sources: gainIDs, Rules: rid,
				Note: "Fund losses cannot be set against fund gains or other capital gains. Source: " + srcOffshoreFunds})
		}
	}
	if len(distIDs) > 0 {
		usedRate = true
		add(Figure{ID: "funds.distributions", Label: "Fund and ETF distributions", Form: "Form 11", Amount: eur(dist), Sources: distIDs, Rules: rid})
		add(Figure{ID: "funds.distributions.tax", Label: "Exit tax on distributions", Form: "Form 11", Amount: eur(dist).MulRate(rate), Sources: distIDs, Rules: rid})
	}
	if len(res.DeemedDisposals) > 0 {
		usedRate = true
		for _, d := range res.DeemedDisposals {
			res.Tasks = append(res.Tasks, Task{ID: "fund.deemed." + d.TradeID,
				Title:  fmt.Sprintf("Value %s on %s for its 8-year deemed disposal", d.Asset, d.Date),
				Detail: fmt.Sprintf("Units bought on %s cost %s. Tax is due at the exit-tax rate on their value on %s less that cost, as if sold. taxfold has no prices: enter the value from your broker.", d.Bought, d.Cost, d.Date),
				Due:    dl["form11.payfile"].Date, Source: srcOffshoreFunds})
		}
	}

	if len(acquiredEU) > 0 {
		res.Flags = append(res.Flags, Flag{ID: "fund.eu-domicile",
			Message: "You bought units in a fund based elsewhere in the EU (ISIN not starting IE). That makes you a chargeable person: file Form 11 and give details of the fund. Source: " + srcOffshoreS896,
			Refs:    acquiredEU})
	}
	if len(acquiredUnknown) > 0 {
		res.Flags = append(res.Flags, Flag{ID: "fund.unknown-domicile",
			Message: "Add the ISIN for funds bought this year. Where a fund is based decides whether you must file Form 11.", Refs: acquiredUnknown})
	}
	if usedRate || hasFunds {
		if set.ExitTaxRateBps > 0 {
			res.Rules = append(res.Rules, rateRule)
		}
	}
	if usedRate {
		d := dl["form11.payfile"]
		res.Tasks = append(res.Tasks, Task{ID: "file.funds", Title: fmt.Sprintf("Declare fund and ETF gains and distributions for %d", year),
			Detail: fmt.Sprintf("Taxed at %s with no exemption. Declare them on your tax return and pay the exit tax.", pct(rate)), Due: d.Date, Source: srcOffshoreFunds})
	}
	if len(acquiredEU) > 0 && !hasTask(res, "file.form11") {
		d := dl["form11.payfile"]
		res.Tasks = removeTask(res.Tasks, "file.form12") // Form 11 replaces Form 12
		res.Tasks = append(res.Tasks, Task{ID: "file.form11", Title: "Register for self-assessment and file Form 11",
			Detail: "Buying an EU fund outside Ireland makes you a chargeable person. Put all your non-PAYE income, gains and fund details on Form 11 instead of Form 12.", Due: d.Date, Source: srcOffshoreS896})
	}
	return gains + dist
}

func domicile(isin string) string {
	isin = strings.ToUpper(strings.TrimSpace(isin))
	if len(isin) != 12 {
		return ""
	}
	if isin[:2] == "IE" || euFundDomiciles[isin[:2]] {
		return isin[:2]
	}
	return "XX" // outside the EU/EEA: still flagged as non-Irish
}

func removeTask(ts []Task, id string) []Task {
	out := ts[:0]
	for _, t := range ts {
		if t.ID != id {
			out = append(out, t)
		}
	}
	return out
}

func hasTask(r *Result, id string) bool {
	for _, t := range r.Tasks {
		if t.ID == id {
			return true
		}
	}
	return false
}

func pct(bps int64) string {
	if bps%100 == 0 {
		return fmt.Sprintf("%d%%", bps/100)
	}
	return fmt.Sprintf("%d.%02d%%", bps/100, bps%100)
}

func addYears(date string, n int) string {
	t, err := time.Parse(model.DateLayout, date)
	if err != nil {
		return date
	}
	return t.AddDate(n, 0, 0).Format(model.DateLayout)
}

func yearOf(date string) int {
	t, err := time.Parse(model.DateLayout, date)
	if err != nil {
		return 0
	}
	return t.Year()
}

func sortedPoolKeys[T any](m map[string]T) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
