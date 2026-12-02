package ingest

import (
	"fmt"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// Revolut's crypto account statement (CSV): Symbol, Type, Quantity, Price,
// Value, Fees, Date, with amounts like "€1,234.56" and dates like
// "27 Jan 2021, 14:23:30". Its shape was checked against a real export on
// 2026-12-02 (shape only; no data kept).
//
// Buys and sells become crypto trades, the fee added to the cost of a buy
// and taken from the proceeds of a sale (incidental costs, TCA 1997 s552).
// Staking and "learn" rewards are acquisitions with no value in the export;
// they become reward trades, flagged in the report (AGENTS.md #7). Staking
// and unstaking keep the coins in the account and are skipped. Coins sent
// out or received are kept as actions for the person to decide.

const (
	warnCryptoReward = "rewards (staking, learn) add coins with no value in this export: taxfold gives them a cost of zero and flags them in the report, because their tax treatment is not settled"
	warnCryptoStake  = "staking or unstaking keeps the coins in your account: not a disposal, so nothing is imported"
	warnCryptoMove   = "coins sent out of or received into the account: a move between your own wallets is not a disposal, but a payment is. The report flags each one for you to decide"
	warnCryptoUSD    = "priced in US dollars with no exchange rate in the export: kept in dollars and converted at the ECB reference rate for the day in the report. Run `taxfold fx update` once to fetch the rates"
)

var revolutCryptoDate = []string{"2 Jan 2006, 15:04:05", "2 Jan 2006"}

// cryptoAmount reads "€1,234.56" (euro) or "$1,234.56" (US dollars). An
// empty cell is zero in euro.
func cryptoAmount(cell string) (money.Amount, error) {
	s := strings.TrimSpace(cell)
	cur := "EUR"
	if strings.Contains(s, "$") || strings.Contains(strings.ToUpper(s), "USD") {
		cur = "USD"
		s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "USD", ""), "usd", ""))
	}
	if s == "" {
		return money.New(0, cur), nil
	}
	return parseAmount(s, cur)
}

func revolutCryptoRow(r row) (rowOut, error) {
	typ := strings.ToLower(strings.Join(strings.Fields(r.get("type")), " "))
	sym := strings.ToUpper(strings.TrimSpace(r.get("symbol")))
	if sym == "" {
		return rowOut{}, fmt.Errorf("no symbol")
	}
	// Revolut writes September as "Sept", which Go's "Jan" layout rejects.
	date, err := parseDate(strings.Replace(r.get("date"), " Sept ", " Sep ", 1), revolutCryptoDate...)
	if err != nil {
		return rowOut{}, err
	}
	qty, err := parseQty(strings.TrimPrefix(strings.TrimSpace(r.get("quantity")), "-"))
	if err != nil || qty == 0 {
		return rowOut{}, fmt.Errorf("quantity %q", r.get("quantity"))
	}
	key := strings.Join([]string{"revolut-crypto", r.get("date"), typ, sym, r.get("quantity"), r.get("value")}, "|")
	trade := func(side model.Side, q int64, total money.Amount) *model.Trade {
		return &model.Trade{Date: date, Asset: sym, Side: side, Qty: q, Total: total, Class: model.ClassCrypto, Key: key}
	}

	switch {
	case strings.Contains(typ, "reward"):
		value, err := cryptoAmount(r.get("value"))
		if err != nil {
			return rowOut{}, fmt.Errorf("value: %w", err)
		}
		return rowOut{Trade: trade(model.Reward, qty, value), Warning: warnCryptoReward}, nil
	case typ == "stake" || typ == "unstake":
		return rowOut{Warning: warnCryptoStake}, nil
	case typ == "send" || typ == "receive":
		if typ == "send" {
			qty = -qty
		}
		return rowOut{Trade: trade(model.Action, qty, money.New(0, "EUR")), Warning: warnCryptoMove}, nil
	case typ == "buy" || typ == "sell":
		value, err := cryptoAmount(r.get("value"))
		if err != nil {
			return rowOut{}, fmt.Errorf("value: %w", err)
		}
		fee, err := cryptoAmount(r.get("fees"))
		if err != nil {
			return rowOut{}, fmt.Errorf("fees: %w", err)
		}
		if fee.Minor != 0 && fee.Currency != value.Currency {
			return rowOut{}, fmt.Errorf("value in %s but fees in %s", value.Currency, fee.Currency)
		}
		value.Minor, fee.Minor = abs64(value.Minor), abs64(fee.Minor)
		warn := ""
		if value.Currency != "EUR" {
			warn = warnCryptoUSD
		}
		if typ == "buy" {
			value.Minor += fee.Minor
			return rowOut{Trade: trade(model.Buy, qty, value), Warning: warn}, nil
		}
		value.Minor -= fee.Minor
		return rowOut{Trade: trade(model.Sell, qty, value), Warning: warn}, nil
	}
	return rowOut{Warning: fmt.Sprintf("%q rows are not recognised; skipped. Tell us what they are so taxfold can read them", r.get("type"))}, nil
}

// pairMigrations turns a sale of one coin and a purchase of another at the
// same moment and in exactly the same quantity (how Revolut shows a token
// migration such as MATIC to POL) into one rename: the holding continues
// with its cost (a reorganisation, TCA 1997 s584), so no gain or loss is
// claimed on a swap that may not be a disposal (AGENTS.md #7).
func pairMigrations(res *Result) []string {
	type pair struct{ sell, buy []int }
	groups := map[string]*pair{}
	var order []string
	for i, t := range res.Trades {
		if t.Side != model.Sell && t.Side != model.Buy {
			continue
		}
		k := keyPart(t.Key, 1) + "|" + keyPart(t.Key, 4)
		if groups[k] == nil {
			groups[k] = &pair{}
			order = append(order, k)
		}
		if t.Side == model.Sell {
			groups[k].sell = append(groups[k].sell, i)
		} else {
			groups[k].buy = append(groups[k].buy, i)
		}
	}
	drop := map[int]bool{}
	var warnings []string
	for _, k := range order {
		g := groups[k]
		if len(g.sell) != 1 || len(g.buy) != 1 {
			continue
		}
		s, b := res.Trades[g.sell[0]], &res.Trades[g.buy[0]]
		if s.Asset == b.Asset {
			continue
		}
		warnings = append(warnings, fmt.Sprintf("%s to %s on %s: a sale and a purchase of the same quantity at the same moment, which is how Revolut shows a token migration. "+
			"taxfold treats it as a rename: the %s holding continues as %s with its original cost, and no gain or loss is counted until you sell. "+
			"If it was a real sale, import the rows with the trades template instead", s.Asset, b.Asset, b.Date, s.Asset, b.Asset))
		b.Side, b.From, b.Qty, b.Total = model.Rename, s.Asset, 0, money.New(0, "EUR")
		drop[g.sell[0]] = true
	}
	if len(drop) > 0 {
		kept := res.Trades[:0]
		for i, t := range res.Trades {
			if !drop[i] {
				kept = append(kept, t)
			}
		}
		res.Trades = kept
		res.Skipped += len(drop)
	}
	return warnings
}

func init() {
	register(&Profile{
		Name: "revolut-crypto", Institution: "Revolut", Verified: true,
		Headers: []string{"symbol", "type", "quantity", "price", "value", "fees", "date"},
		Notes: "Revolut crypto account statement (CSV). Buys and sells become crypto trades with fees included; rewards are acquisitions " +
			"flagged for you (no value in the export); staking is skipped; coins sent or received are flagged.",
		Row:  revolutCryptoRow,
		Post: pairMigrations,
	})
}
