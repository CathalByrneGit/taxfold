package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// WhatIfMany is what several considered sales on one day would do together.
// They are computed in one go, because they share the year's exemption and
// losses: adding up separate what-ifs would understate the tax.
type WhatIfMany struct {
	Year     int              `json:"year"`
	Date     string           `json:"date"`
	Sales    []WhatIfManySale `json:"sales"`
	Proceeds money.Amount     `json:"proceeds"`
	Cost     money.Amount     `json:"cost"`
	Gain     money.Amount     `json:"gain"`
	CGT      WhatIfTax        `json:"cgt"`
	ExitTax  WhatIfTax        `json:"exit_tax"`
	Extra    money.Amount     `json:"extra"` // CGT and exit tax the sales add
	Notice   string           `json:"notice"`
}

// WhatIfManySale is one of the sales.
type WhatIfManySale struct {
	Asset    string       `json:"asset"`
	Name     string       `json:"name,omitempty"` // the broker's name for it, when Asset is an ISIN
	Qty      int64        `json:"qty"`
	Proceeds money.Amount `json:"proceeds"`
	Cost     money.Amount `json:"cost"`
	Gain     money.Amount `json:"gain"`
}

// WhatIfTax is one tax before and after the sales.
type WhatIfTax struct {
	Before money.Amount `json:"before"`
	After  money.Amount `json:"after"`
}

// WhatIfMany works out the tax on selling several holdings on the same day
// (date empty: today). Each sale gives an asset, a price per unit and
// optionally a quantity (empty: the whole holding). Nothing is stored.
func (a *App) WhatIfMany(date string, forms []SaleForm) (*WhatIfMany, error) {
	if len(forms) == 0 {
		return nil, errors.New("what if: choose at least one holding to sell")
	}
	if date = strings.TrimSpace(date); date == "" {
		date = a.now().Format(model.DateLayout)
	}
	d, err := time.Parse(model.DateLayout, date)
	if err != nil {
		return nil, fmt.Errorf("what if: date %q: want YYYY-MM-DD", date)
	}
	year := d.Year()
	if _, err := ie.For(year); err != nil {
		return nil, fmt.Errorf("what if: %w", err)
	}
	before, err := a.Report(year)
	if err != nil {
		return nil, err
	}
	trades := a.trades()
	sales := make([]model.Trade, 0, len(forms))
	seen := map[string]bool{}
	for i, f := range forms {
		var t model.Trade
		for _, tr := range trades {
			if strings.EqualFold(tr.Asset, strings.TrimSpace(f.Asset)) && (tr.Side == model.Buy || tr.Side == model.Reward) {
				t = model.Trade{Asset: tr.Asset, Class: tr.Class, ISIN: tr.ISIN}
			}
		}
		if t.Asset == "" {
			return nil, fmt.Errorf("what if: no purchases of %q imported", f.Asset)
		}
		if seen[t.Asset] {
			return nil, fmt.Errorf("what if: %s is listed twice", t.Asset)
		}
		seen[t.Asset] = true
		var held int64
		if t.Class == model.ClassFund {
			held = a.fundHeldOn(t.Asset, date)
		} else {
			for _, h := range before.Holdings {
				if h.Asset == t.Asset {
					held = h.Qty
				}
			}
		}
		if held <= 0 {
			return nil, fmt.Errorf("what if: taxfold shows no %s held", t.Asset)
		}
		t.Qty = held
		if q := strings.TrimSpace(f.Qty); q != "" {
			if t.Qty, err = ingest.ParseQty(q); err != nil || t.Qty <= 0 {
				return nil, fmt.Errorf("what if: %s quantity %q: want a positive number", t.Asset, q)
			}
		}
		if t.Qty > held {
			return nil, fmt.Errorf("what if: taxfold shows %s %s held, fewer than %s", qtyStr(held), t.Asset, qtyStr(t.Qty))
		}
		switch price, total := strings.TrimSpace(f.Price), strings.TrimSpace(f.Total); {
		case price != "" && total != "":
			return nil, fmt.Errorf("what if: give a price per unit or a total for %s, not both", t.Asset)
		case price != "":
			if t.Total, err = money.Times(t.Qty, model.QtyScale, price, "EUR"); err != nil {
				return nil, fmt.Errorf("what if: %s price %q: %w", t.Asset, price, err)
			}
		case total != "":
			if t.Total, err = money.Parse(total, "EUR"); err != nil || t.Total.Minor < 0 {
				return nil, fmt.Errorf("what if: %s total %q: want an amount in euro", t.Asset, total)
			}
		default:
			return nil, fmt.Errorf("what if: give a price for %s", t.Asset)
		}
		t.ID, t.Date, t.Side = fmt.Sprintf("%s-%d", whatIfID, i), date, model.Sell
		sales = append(sales, t)
	}
	after, err := a.report(year, sales...)
	if err != nil {
		return nil, err
	}

	zero := money.New(0, "EUR")
	w := &WhatIfMany{Year: year, Date: date, Sales: []WhatIfManySale{}, Proceeds: zero, Cost: zero, Gain: zero, Notice: ie.Notice}
	for _, s := range sales {
		row := WhatIfManySale{Asset: s.Asset, Qty: s.Qty, Proceeds: s.Total, Cost: zero, Gain: zero}
		for _, x := range after.Disposals {
			if x.TradeID == s.ID {
				row.Cost, row.Gain = x.Cost, x.Gain
			}
		}
		for _, x := range after.FundDisposals {
			if x.TradeID == s.ID {
				row.Cost, row.Gain = x.Cost, x.Gain
			}
		}
		w.Proceeds.Minor += row.Proceeds.Minor
		w.Cost.Minor += row.Cost.Minor
		w.Gain.Minor += row.Gain.Minor
		w.Sales = append(w.Sales, row)
	}
	tax := func(id string) WhatIfTax {
		out := WhatIfTax{Before: zero, After: zero}
		if f, ok := before.Figure(id); ok {
			out.Before = f.Amount
		}
		if f, ok := after.Figure(id); ok {
			out.After = f.Amount
		}
		return out
	}
	w.CGT, w.ExitTax = tax("cgt.tax"), tax("funds.gains.tax")
	w.Extra = money.New(w.CGT.After.Minor-w.CGT.Before.Minor+w.ExitTax.After.Minor-w.ExitTax.Before.Minor, "EUR")
	return w, nil
}
