package app

import (
	"fmt"
	"math/big"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// Plan is what the person could still do this tax year, worked out from
// their records: how much gain the exemption and their losses still cover,
// when tax on a sale would be due, and where the 4-week rule bites. taxfold
// has no market prices, so each holding shows prices instead of values: the
// break-even price and the price up to which selling it all stays tax-free.
type Plan struct {
	Year   int    `json:"year"`
	AsOf   string `json:"as_of"`
	Open   bool   `json:"open"` // the tax year has not ended
	Notice string `json:"notice"`

	Gains         money.Amount `json:"gains"`
	Losses        money.Amount `json:"losses"`
	LossesCarried money.Amount `json:"losses_carried"`
	Net           money.Amount `json:"net"`
	Exemption     money.Amount `json:"exemption"`
	// TaxFree is the further gain this year's exemption and losses cover.
	TaxFree     money.Amount `json:"tax_free"`
	TaxFreeNote string       `json:"tax_free_note"`
	Rules       []string     `json:"rules"`

	Payments []PlanPayment `json:"payments"`
	// HoldingsAsOf is today for the current year, or 31 December for a year
	// that has ended (holdings then, before any later trades).
	HoldingsAsOf string        `json:"holdings_as_of"`
	Holdings     []PlanHolding `json:"holdings"`
	Warnings     []string      `json:"warnings"`
	// ExemptionNotes are the rules to know before selling to use the
	// exemption (buying back, spouses and civil partners), with sources.
	ExemptionNotes []ie.Note `json:"exemption_notes"`
}

// PlanPayment is when CGT on a sale made in a window is due.
type PlanPayment struct {
	Window string `json:"window"`
	Due    string `json:"due"`
	Past   bool   `json:"past"` // the window has closed
	Source string `json:"source"`
}

// PlanHolding is a share or coin still held.
type PlanHolding struct {
	ie.Holding
	// Name is the product name from the broker's export, where it gave one.
	Name string `json:"name,omitempty"`
	// BreakEven is the price per unit at which selling everything gives no
	// gain or loss; TaxFreeUpTo the price up to which selling everything
	// keeps the gain within TaxFree. Empty if they cannot be worked out.
	BreakEven   string `json:"break_even,omitempty"`
	TaxFreeUpTo string `json:"tax_free_up_to,omitempty"`
	// Recent lists lots bought in the last 4 weeks: for shares, a sale now
	// is matched with these first, latest first (s581).
	Recent []ie.HoldingLot `json:"recent"`
	// With a price the person entered covering today (Values page): the
	// holding's value at that price and the gain or loss if sold.
	PriceID    string        `json:"price_id,omitempty"`
	Price      string        `json:"price,omitempty"`
	Value      *money.Amount `json:"value,omitempty"`
	Unrealised *money.Amount `json:"unrealised,omitempty"`
	// With that price, in a year still open: the units that can be sold
	// now while the gain stays within TaxFree, and the gain they give.
	TaxFreeQty  *int64        `json:"tax_free_qty,omitempty"`
	TaxFreeGain *money.Amount `json:"tax_free_gain,omitempty"`
}

// Plan works out the year's planning view.
func (a *App) Plan(year int) (*Plan, error) {
	res, err := a.Report(year)
	if err != nil {
		return nil, err
	}
	rules, err := ie.For(year)
	if err != nil {
		return nil, err
	}
	now := a.now()
	today := now.Format(model.DateLayout)
	p := &Plan{Year: year, AsOf: today, Open: today <= fmt.Sprintf("%d-12-31", year), Notice: ie.Notice,
		LossesCarried: res.LossesCarried, Exemption: money.New(rules.CGTExemption.Value, "EUR"),
		Rules: []string{rules.CGTExemption.ID, rules.CGTRate.ID, rules.ShareWindowDays.ID}, Payments: []PlanPayment{}, Holdings: []PlanHolding{}, Warnings: []string{}, ExemptionNotes: ie.ExemptionNotes()}
	figure := func(id string) money.Amount {
		if f, ok := res.Figure(id); ok {
			return f.Amount
		}
		return money.New(0, "EUR")
	}
	p.Gains, p.Losses = figure("cgt.gains"), figure("cgt.losses")
	p.Net = money.New(p.Gains.Minor-p.Losses.Minor-p.LossesCarried.Minor, "EUR")

	// Losses are set against gains first and cannot be saved for later
	// while gains go untaxed; the exemption covers what is left and does
	// not carry forward.
	switch net, ex := p.Net.Minor, p.Exemption.Minor; {
	case net <= 0:
		p.TaxFree = money.New(ex-net, "EUR")
		p.TaxFreeNote = fmt.Sprintf("Your losses (this year's and those carried forward) are %s more than this year's gains. Further gains up to that, plus the %s exemption, are tax-free this year. Losses you do not use carry forward; the exemption does not.",
			money.New(-net, "EUR"), p.Exemption)
	case net < ex:
		p.TaxFree = money.New(ex-net, "EUR")
		p.TaxFreeNote = fmt.Sprintf("Your net gains of %s use part of the %s exemption; the rest is unused, and it does not carry forward.", p.Net, p.Exemption)
	default:
		p.TaxFree = money.New(0, "EUR")
		p.TaxFreeNote = fmt.Sprintf("Your net gains of %s are above the %s exemption: further gains are taxed at %d%%.", p.Net, p.Exemption, rules.CGTRate.Value/100)
	}
	if !p.Open {
		p.TaxFreeNote = fmt.Sprintf("The %d tax year has ended. ", year) + p.TaxFreeNote
	}

	for _, d := range []struct{ window, id, until string }{
		{fmt.Sprintf("Sales from 1 January to 30 November %d", year), "cgt.pay.initial", fmt.Sprintf("%d-11-30", year)},
		{fmt.Sprintf("Sales in December %d", year), "cgt.pay.later", fmt.Sprintf("%d-12-31", year)},
	} {
		dl := ie.DeadlineFor(year, d.id)
		p.Payments = append(p.Payments, PlanPayment{Window: d.window, Due: dl.Date, Past: today > d.until, Source: dl.Source})
	}

	window := int(rules.ShareWindowDays.Value)
	since := now.AddDate(0, 0, -window).Format(model.DateLayout)
	until := func(date string) string {
		t, _ := time.Parse(model.DateLayout, date)
		return t.AddDate(0, 0, window).Format(model.DateLayout)
	}
	p.HoldingsAsOf = today
	if !p.Open {
		p.HoldingsAsOf = fmt.Sprintf("%d-12-31", year)
	}
	prices := a.activePrices()
	names := a.AssetNames()
	live, shares := a.LivePrices(), a.SharePrices()
	manual := a.S.Settings().ManualPrices
	for _, h := range res.Holdings {
		ph := PlanHolding{Holding: h, Name: names[h.Asset], Recent: []ie.HoldingLot{}}
		for _, pr := range prices {
			if pr.Asset == h.Asset && pr.From <= today && today <= pr.To {
				if v, err := money.Times(h.Qty, model.QtyScale, pr.EUR, "EUR"); err == nil {
					u := money.New(v.Minor-h.Cost.Minor, "EUR")
					ph.PriceID, ph.Price, ph.Value, ph.Unrealised = pr.ID, pr.EUR, &v, &u
				}
			}
		}
		if lp := live.Prices[h.Asset]; ph.Price == "" && lp != "" && h.Class == model.ClassCrypto {
			if v, err := money.Times(h.Qty, model.QtyScale, lp, "EUR"); err == nil {
				u := money.New(v.Minor-h.Cost.Minor, "EUR")
				ph.PriceID, ph.Price, ph.Value, ph.Unrealised = "Kraken", lp, &v, &u
			}
		}
		if sp, ok := shares.Prices[h.Asset]; ph.Price == "" && ok && h.Class != model.ClassCrypto {
			if v, err := money.Times(h.Qty, model.QtyScale, sp.EUR, "EUR"); err == nil {
				u := money.New(v.Minor-h.Cost.Minor, "EUR")
				ph.PriceID, ph.Price, ph.Value, ph.Unrealised = "Yahoo, "+sp.Symbol, sp.EUR, &v, &u
			}
		}
		if mp := manual[h.Asset]; mp != "" {
			if v, err := money.Times(h.Qty, model.QtyScale, mp, "EUR"); err == nil {
				u := money.New(v.Minor-h.Cost.Minor, "EUR")
				ph.PriceID, ph.Price, ph.Value, ph.Unrealised = "yours", mp, &v, &u
			}
		}
		ph.BreakEven = perUnit(h.Cost.Minor, h.Qty)
		if !p.Open {
			// A closed year: what was held then; selling now is another year's plan.
			ph.PriceID, ph.Price, ph.Value, ph.Unrealised = "", "", nil, nil
			p.Holdings = append(p.Holdings, ph)
			continue
		}
		ph.TaxFreeUpTo = perUnit(h.Cost.Minor+p.TaxFree.Minor, h.Qty)
		if ph.Price != "" {
			if q, g, ok := a.taxFreeQty(year, h, ph.Price, today, p.TaxFree.Minor, figure("cgt.tax").Minor); ok {
				gain := money.New(g, "EUR")
				ph.TaxFreeQty, ph.TaxFreeGain = &q, &gain
			}
		}
		for _, l := range h.Lots {
			if !l.Reward && l.Date >= since && l.Date <= today {
				ph.Recent = append(ph.Recent, l)
			}
		}
		if len(ph.Recent) > 0 && h.Class != model.ClassCrypto {
			p.Warnings = append(p.Warnings, fmt.Sprintf("You bought %s within the last 4 weeks. A sale before %s is matched with those shares first, latest first, not your oldest ones (TCA 1997 s581).",
				h.Asset, until(ph.Recent[len(ph.Recent)-1].Date)))
		}
		p.Holdings = append(p.Holdings, ph)
	}
	// A loss on shares sold in the last 4 weeks is restricted if you buy
	// the same shares back before the 4 weeks are up.
	for _, d := range res.Disposals {
		if p.Open && d.Gain.Minor < 0 && d.RestrictedLoss.Minor == 0 && d.Date >= since && d.Date <= today && !isCrypto(res, d.Asset) {
			p.Warnings = append(p.Warnings, fmt.Sprintf("You sold %s at a loss of %s on %s. Buying %s back on or before %s would restrict that loss (TCA 1997 s581): it could then only be used against a gain on the shares bought back.",
				d.Asset, money.New(-d.Gain.Minor, "EUR"), d.Date, d.Asset, until(d.Date)))
		}
	}
	return p, nil
}

func isCrypto(res *ie.Result, asset string) bool {
	for _, h := range res.Holdings {
		if h.Asset == asset {
			return h.Class == model.ClassCrypto
		}
	}
	return false
}

// perUnit is cents divided by a fixed-point quantity, as euro per unit,
// rounded down to the cent so selling at that price stays within the target.
func perUnit(cents, qty int64) string {
	if qty <= 0 || cents < 0 {
		return ""
	}
	r := new(big.Rat).SetFrac(big.NewInt(cents), big.NewInt(qty))
	r.Mul(r, big.NewRat(model.QtyScale, 1)) // cents per whole unit
	n := new(big.Int).Quo(r.Num(), r.Denom())
	return money.New(n.Int64(), "EUR").Decimal()
}
