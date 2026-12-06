package app

import (
	"math/big"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// taxFreeQty is how many units of a holding can be sold on date at price
// (euro per unit) while the gain stays within room (cents of tax-free gain
// left this year). It walks the holding's lots in the order a sale is
// matched (for shares, purchases in the 4 weeks before first, latest
// first; then first in, first out), then checks the answer with the real
// computation and trims it if rounding would push tax above baseTax.
func (a *App) taxFreeQty(year int, h ie.Holding, price, date string, room, baseTax int64) (qty, gain int64, ok bool) {
	p, valid := new(big.Rat).SetString(price)
	if !valid || p.Sign() <= 0 || h.Qty <= 0 {
		return 0, 0, false
	}
	p.Mul(p, big.NewRat(100, model.QtyScale)) // cents per scaled unit
	rules, err := ie.For(year)
	if err != nil {
		return 0, 0, false
	}
	order := h.Lots
	if h.Class != model.ClassCrypto {
		t, _ := time.Parse(model.DateLayout, date)
		since := t.AddDate(0, 0, -int(rules.ShareWindowDays.Value)).Format(model.DateLayout)
		var recent, rest []ie.HoldingLot
		for _, l := range h.Lots {
			if l.Date >= since && l.Date <= date {
				recent = append([]ie.HoldingLot{l}, recent...) // latest first
			} else {
				rest = append(rest, l)
			}
		}
		order = append(recent, rest...)
	}
	left := new(big.Rat).SetInt64(room)
	var q int64
	for _, l := range order {
		if l.Qty <= 0 {
			continue
		}
		// Gain per scaled unit of this lot at the price.
		g := new(big.Rat).Sub(p, big.NewRat(l.Cost.Minor, l.Qty))
		if g.Sign() <= 0 {
			q += l.Qty // a loss: it adds room
			left.Sub(left, new(big.Rat).Mul(g, new(big.Rat).SetInt64(l.Qty)))
			continue
		}
		fits := new(big.Rat).Quo(left, g)
		if fits.Cmp(new(big.Rat).SetInt64(l.Qty)) >= 0 {
			q += l.Qty
			left.Sub(left, new(big.Rat).Mul(g, new(big.Rat).SetInt64(l.Qty)))
			continue
		}
		n := new(big.Int).Quo(fits.Num(), fits.Denom()).Int64()
		q += n
		break
	}
	// Check against the computation: rounding of proceeds and cost shares
	// may move the gain by a cent.
	for range 20 {
		if q <= 0 {
			return 0, 0, true
		}
		total, err := money.Times(q, model.QtyScale, price, "EUR")
		if err != nil {
			return 0, 0, false
		}
		res, err := a.report(year, model.Trade{ID: whatIfID, Date: date, Asset: h.Asset, Side: model.Sell, Qty: q, Total: total, Class: h.Class})
		if err != nil {
			return 0, 0, false
		}
		f, _ := res.Figure("cgt.tax")
		if f.Amount.Minor <= baseTax {
			for _, d := range res.Disposals {
				if d.TradeID == whatIfID {
					gain = d.Gain.Minor
				}
			}
			return q, gain, true
		}
		q -= max(1, q/1000)
	}
	return 0, 0, false
}
