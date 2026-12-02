package ingest

import (
	"fmt"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// Revolut's trading account export ("Trading statement" CSV): one row per
// event, amounts like "USD 12.34" in the account currency, and an "FX Rate"
// column giving that currency per euro on the day. Its shape was checked
// against a real export on 2026-12-02 (shape only; no data kept).
//
// Buys and sells become trades in euro, converted at the row's own rate.
// Dividends, cash top-ups and withdrawals and fees become cash records in
// euro, keeping the original amount and rate in the description. Corporate
// actions (mergers, splits) change holdings in ways taxfold does not model
// yet: cash from a merger is imported as an unclassified payment and
// share-only rows are skipped, each with a warning (AGENTS.md #7).

const (
	warnDividendNet = "dividends are usually paid after foreign tax was withheld (15% for US shares with a W-8BEN); taxfold records the amount received. " +
		"Say so with `taxfold settings --wht Revolut=US` (or on the Settings page) so the gross dividend and the credit are counted"
	warnMergerCash = "cash paid for shares in a merger or takeover: this may be a sale for CGT. It is imported as an unclassified " +
		"payment for you to review; your share holdings are not changed"
	warnNoCommission = "this export does not show commissions; if you paid any, they are allowable costs that taxfold cannot see"
)

func revolutAmount(cell, currency string) (money.Amount, error) {
	s := strings.TrimSpace(cell)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	s = strings.TrimSpace(strings.TrimPrefix(s, currency))
	a, err := parseAmount(s, currency)
	if err != nil {
		return money.Amount{}, err
	}
	if neg {
		a.Minor = -a.Minor
	}
	return a, nil
}

func revolutTradingRow(r row) (rowOut, error) {
	typ := strings.ToUpper(strings.Join(strings.Fields(r.get("type")), " "))
	ticker := strings.ToUpper(r.get("ticker"))
	cur := strings.ToUpper(r.get("currency"))
	if cur == "" {
		return rowOut{}, fmt.Errorf("no currency")
	}
	date, err := parseDate(r.get("date"), iso...)
	if err != nil {
		return rowOut{}, err
	}
	key := strings.Join([]string{"revolut-trading", r.get("date"), typ, ticker, r.get("quantity"), r.get("total amount")}, "|")
	label := strings.TrimSpace(typ + " " + ticker)

	// Share-only corporate actions: no cash, holdings change.
	if strings.HasPrefix(typ, "MERGER - STOCK") || strings.Contains(typ, "SPLIT") || strings.Contains(typ, "SPINOFF") || strings.Contains(typ, "SPIN-OFF") {
		return rowOut{Warning: fmt.Sprintf("%s changes your %s holding without cash; taxfold does not apply corporate actions yet, so later sales of %s "+
			"may be matched against the wrong cost. Enter the change in the trades template once you know its CGT treatment", label, ticker, ticker)}, nil
	}

	amt, err := revolutAmount(r.get("total amount"), cur)
	if err != nil {
		return rowOut{}, fmt.Errorf("total amount: %w", err)
	}
	eur, desc := amt, label
	if cur != "EUR" {
		fx := r.get("fx rate")
		if eur, err = amt.ConvertPer(fx, "EUR"); err != nil {
			return rowOut{}, fmt.Errorf("fx rate: %w", err)
		}
		desc = fmt.Sprintf("%s · %s at %s %s/EUR", label, amt, fx, cur)
	}

	switch {
	case strings.HasPrefix(typ, "BUY") || strings.HasPrefix(typ, "SELL"):
		side := model.Buy
		if strings.HasPrefix(typ, "SELL") {
			side = model.Sell
		}
		qtyCell := strings.TrimPrefix(r.get("quantity"), "-")
		qty, err := parseQty(qtyCell)
		if err != nil || qty == 0 {
			return rowOut{}, fmt.Errorf("quantity %q", r.get("quantity"))
		}
		if ticker == "" {
			return rowOut{}, fmt.Errorf("trade without a ticker")
		}
		if eur.Minor < 0 {
			eur.Minor = -eur.Minor
		}
		return rowOut{Trade: &model.Trade{Date: date, Asset: ticker, Side: side, Qty: qty, Total: eur, Class: model.ClassShare, Key: key},
			Warning: warnNoCommission}, nil
	case strings.Contains(typ, "DIVIDEND"):
		// No kind: the classification rules decide, and flag Irish companies.
		return rowOut{Record: &draft{Date: date, Amount: eur, Description: desc, Account: "Trading", Key: key}, Warning: warnDividendNet}, nil
	case strings.HasPrefix(typ, "CASH TOP-UP") || strings.HasPrefix(typ, "CASH WITHDRAWAL"):
		return rowOut{Record: &draft{Date: date, Amount: eur, Description: desc, Account: "Trading", Kind: model.KindTransfer, Key: key}}, nil
	case strings.Contains(typ, "FEE"):
		return rowOut{Record: &draft{Date: date, Amount: eur, Description: desc, Account: "Trading", Kind: model.KindFee, Key: key}}, nil
	case strings.HasPrefix(typ, "MERGER - CASH"):
		return rowOut{Record: &draft{Date: date, Amount: eur, Description: desc + " (cash for shares)", Account: "Trading", Key: key}, Warning: warnMergerCash}, nil
	}
	if eur.Minor == 0 {
		return rowOut{Warning: fmt.Sprintf("%q rows are not recognised and carry no cash; skipped", typ)}, nil
	}
	return rowOut{Record: &draft{Date: date, Amount: eur, Description: desc, Account: "Trading", Key: key},
		Warning: fmt.Sprintf("%q rows are not recognised; imported as unclassified payments for you to review", typ)}, nil
}

func init() {
	register(&Profile{
		Name: "revolut-trading", Institution: "Revolut", Verified: true,
		Headers: []string{"date", "ticker", "type", "quantity", "price per share", "total amount", "currency", "fx rate"},
		Notes: "Revolut trading account statement (CSV). Buys and sells become trades and dividends, top-ups, withdrawals and fees cash records, " +
			"all converted to euro at the row's FX rate. Mergers and splits are flagged, not applied.",
		Row: revolutTradingRow,
	})
}
