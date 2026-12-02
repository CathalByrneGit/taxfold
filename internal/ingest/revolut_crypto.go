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
	warnCryptoUSD    = "priced in US dollars and the export gives no exchange rate, so the row is skipped: enter it in euro with the trades template (the ECB rate for the day is a reasonable choice)"
)

var revolutCryptoDate = []string{"2 Jan 2006, 15:04:05", "2 Jan 2006"}

// cryptoEUR reads an amount that must be in euro. An empty cell is zero; a
// dollar amount reports usd.
func cryptoEUR(cell string) (a money.Amount, usd bool, err error) {
	s := strings.TrimSpace(cell)
	if s == "" {
		return money.New(0, "EUR"), false, nil
	}
	if strings.Contains(s, "$") || strings.Contains(strings.ToUpper(s), "USD") {
		return money.Amount{}, true, nil
	}
	a, err = parseAmount(s, "EUR")
	return a, false, err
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
		value, usd, err := cryptoEUR(r.get("value"))
		if err != nil {
			return rowOut{}, fmt.Errorf("value: %w", err)
		}
		if usd {
			value = money.New(0, "EUR")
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
		value, usd, err := cryptoEUR(r.get("value"))
		if err != nil {
			return rowOut{}, fmt.Errorf("value: %w", err)
		}
		fee, feeUSD, err := cryptoEUR(r.get("fees"))
		if err != nil {
			return rowOut{}, fmt.Errorf("fees: %w", err)
		}
		if usd || feeUSD {
			return rowOut{Warning: warnCryptoUSD}, nil
		}
		value.Minor, fee.Minor = abs64(value.Minor), abs64(fee.Minor)
		if typ == "buy" {
			value.Minor += fee.Minor
			return rowOut{Trade: trade(model.Buy, qty, value)}, nil
		}
		value.Minor -= fee.Minor
		return rowOut{Trade: trade(model.Sell, qty, value)}, nil
	}
	return rowOut{Warning: fmt.Sprintf("%q rows are not recognised; skipped. Tell us what they are so taxfold can read them", r.get("type"))}, nil
}

func init() {
	register(&Profile{
		Name: "revolut-crypto", Institution: "Revolut", Verified: true,
		Headers: []string{"symbol", "type", "quantity", "price", "value", "fees", "date"},
		Notes: "Revolut crypto account statement (CSV). Buys and sells become crypto trades with fees included; rewards are acquisitions " +
			"flagged for you (no value in the export); staking is skipped; coins sent or received are flagged.",
		Row: revolutCryptoRow,
	})
}
