package ie

import (
	"fmt"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// computeSchemes reports shares received through an employer scheme (RSUs,
// an ESPP). Their CGT cost is the market value on the day (s552), already
// in the trade's Total, so computeCGT needs nothing more. Here: the amount
// taxed through payroll in the year, so it is not declared again; sales on
// a vesting day (sell-to-cover); and shares that came in at no cost, which
// would tax the whole sale price unless they are given a value.
func computeSchemes(res *Result, year int, trades []model.Trade, rules Rules) {
	var taxed int64
	var srcs []string
	vestDays := map[string]bool{} // asset|date of a scheme acquisition
	cited := false
	for _, t := range trades {
		if t.Scheme == "" || t.Side != model.Buy || t.Paid == nil {
			continue
		}
		vestDays[t.Asset+"|"+t.Date] = true
		if t.Year() <= year {
			cited = true
		}
		if t.Year() == year && t.Total.Currency == "EUR" {
			taxed += t.Total.Minor - t.Paid.Minor
			srcs = append(srcs, t.ID)
		}
	}
	if cited {
		res.Rules = append(res.Rules, rules.SchemeCost)
	}

	var cover []string
	var coverQty int64
	for _, d := range res.Disposals {
		if vestDays[d.Asset+"|"+d.Date] {
			cover = append(cover, d.TradeID)
			coverQty += d.Qty
		}
	}
	if len(srcs) > 0 {
		note := "Taxed as income through your employer's payroll (Income Tax, USC and PRSI on the market value at vesting for RSUs, " +
			"on the discount for an ESPP), so it is not declared again on your return: check it against your payslips. Because it was taxed, " +
			"the market value on the day is your CGT cost, and a later sale is taxed only on the rise since. Sources: " + srcRSU + " , " + srcESPP
		if len(cover) > 0 {
			note += fmt.Sprintf(". %s shares sold on a vesting day (sell-to-cover) are matched with the shares received that day (the 4-week rule, s581), "+
				"so their gain or loss is usually only the fees; they are still disposals to report on your CGT return.", qtyText(coverQty))
		}
		add := Figure{ID: "shares.scheme.payroll", Label: fmt.Sprintf("Employer shares (RSUs, ESPP) taxed through payroll in %d: not declared again", year),
			Amount: eur(taxed), Sources: append(srcs, cover...), Rules: []string{rules.SchemeCost.ID}, Note: note}
		res.Figures = append(res.Figures, add)
	}

	for _, t := range trades {
		if t.Side == model.Buy && t.Class == model.ClassCommodity && t.Total.Minor == 0 && t.Year() <= year {
			res.Flags = append(res.Flags, Flag{ID: "commodity.zero-cost." + t.ID, Refs: []string{t.ID},
				Message: fmt.Sprintf("%s %s was bought on %s, but the export gives no euro amount, so taxfold has counted its cost as nothing. "+
					"Edit the trade and enter what you paid in euro (fees included); until then a sale is taxed on its whole price.", qtyText(t.Qty), t.Asset, t.Date)})
		}
		if t.Side == model.Buy && t.Scheme == "" && !t.IsFund() && !t.Class.IsOtherAsset() && t.Total.Minor == 0 && t.Year() <= year {
			res.Flags = append(res.Flags, Flag{ID: "shares.zero-cost." + t.ID, Refs: []string{t.ID},
				Message: fmt.Sprintf("%s %s came in on %s at no cost. If they came from your employer (RSUs, free or matching shares), "+
					"their market value that day is your CGT cost: import them again with scheme rsu and market_value_eur. "+
					"Otherwise a sale is taxed on its whole price. Source: %s", qtyText(t.Qty), t.Asset, t.Date, srcSchemeCost)})
		}
	}
}
