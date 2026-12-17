package app

import (
	"context"
	"strconv"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/query"
)

// Query runs one SELECT over the person's payments and trades (with their
// corrections applied), on a throwaway redacted copy. It changes nothing.
func (a *App) Query(ctx context.Context, sql string) (*query.Result, error) {
	return query.Run(ctx, a.S.Records(), a.trades(), a.AssetNames(), a.queryHoldings(), assist.RedactText, sql)
}

// queryHoldings is what the person holds today with the last prices taxfold
// has, for the holdings table. The prices are the Plan page's, which may be
// cached or entered by the person. They are for answering a question and
// never feed a tax figure. Without a Plan there are no holdings.
func (a *App) queryHoldings() []query.Holding {
	if len(a.Years()) == 0 {
		return nil
	}
	p, err := a.Plan(a.now().Year())
	if err != nil || !p.Open {
		return nil
	}
	live, shares := a.LivePrices(), a.SharePrices()
	out := make([]query.Holding, 0, len(p.Holdings))
	for _, h := range p.Holdings {
		q := query.Holding{Asset: h.Asset, Name: h.Name, Class: string(h.Class),
			Quantity: float64(h.Qty) / model.QtyScale, CostCents: h.Cost.Minor, PriceSource: h.PriceID}
		if h.Price != "" {
			if f, err := strconv.ParseFloat(h.Price, 64); err == nil {
				q.PriceEUR = &f
			}
		}
		if h.Value != nil {
			q.ValueCents = &h.Value.Minor
		}
		if h.Unrealised != nil {
			q.UnrealisedCents = &h.Unrealised.Minor
		}
		switch {
		case h.PriceID == "Kraken":
			q.PriceFetched = live.Fetched
		case strings.HasPrefix(h.PriceID, "Yahoo"):
			q.PriceSource, q.PriceFetched = "Yahoo", shares.Fetched
		}
		out = append(out, q)
	}
	return out
}
