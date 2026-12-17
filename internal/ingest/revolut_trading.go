package ingest

import (
	"fmt"
	"sort"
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

// CashForShares marks the description of cash a merger paid for shares, which
// only a reorganisation can settle.
const CashForShares = "(cash for shares)"

const (
	warnDividendNet = "dividends are usually paid after foreign tax was withheld (15% for US shares with a W-8BEN); taxfold records the amount received. " +
		"Say so with `taxfold settings --wht Revolut=US` (or on the Settings page) so the gross dividend and the credit are counted"
	warnMergerCash = "cash paid for shares in a merger that also involved new shares: part of the holding may have been sold for CGT. It is imported as an unclassified " +
		"payment for you to review, and the share changes are flagged in the report"
	warnInternalMove = "shares moved between Revolut companies (Revolut Trading Ltd to Revolut Securities Europe UAB in 2023): not a sale, so nothing is imported. " +
		"taxfold checks the quantities moved against the holdings your rows give"
	warnDividendTax = "a correction to tax withheld on a dividend: imported with the dividends, so a correction and its reversal cancel out"
	warnClosure     = "Revolut closed the position for cash (usually a delisted share): treated as a sale of the whole holding on that day, a disposal for CGT"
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

	// Shares moved between Revolut's own companies (2023): not a sale. The
	// stated quantity is a check on the holdings the file's rows give.
	if strings.HasPrefix(typ, "TRANSFER FROM") && ticker != "" && r.get("quantity") != "" {
		qty, err := signedQty(r.get("quantity"))
		if err != nil {
			return rowOut{}, fmt.Errorf("quantity %q", r.get("quantity"))
		}
		return rowOut{Checkpoint: &checkpoint{Asset: ticker, Qty: qty, Key: key}, Warning: warnInternalMove}, nil
	}

	// Share-only corporate actions: no cash, holdings change. A split keeps
	// the cost (s584); other share changes are kept as actions for the CGT
	// pass to flag, unless Post pairs them with cash as a takeover.
	if strings.HasPrefix(typ, "MERGER - STOCK") || strings.Contains(typ, "SPLIT") || strings.Contains(typ, "SPINOFF") || strings.Contains(typ, "SPIN-OFF") {
		qty, err := signedQty(r.get("quantity"))
		if err != nil || qty == 0 || ticker == "" {
			return rowOut{Warning: fmt.Sprintf("%s has no ticker or quantity; skipped", label)}, nil
		}
		side, warn := model.Action, ""
		if strings.Contains(typ, "SPLIT") {
			side, warn = model.Split, fmt.Sprintf("%s applied as a split: the quantity changes and the cost stays the same", label)
		}
		return rowOut{Trade: &model.Trade{Date: date, Asset: ticker, Side: side, Qty: qty, Total: money.New(0, "EUR"), Class: model.ClassShare, Key: key},
			Warning: warn}, nil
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
		// Total Amount already includes Revolut's commission and fees: a buy's
		// total is above quantity x price by the commission, a sale's below it
		// (checked against the PDF statement's Fees and Commission columns).
		return rowOut{Trade: &model.Trade{Date: date, Asset: ticker, Side: side, Qty: qty, Total: eur, Class: model.ClassShare, Key: key}}, nil
	case strings.HasPrefix(typ, "DIVIDEND TAX"):
		// A correction to tax withheld changes what was received; it is
		// imported like a dividend so a correction and its reversal cancel.
		return rowOut{Record: &draft{Date: date, Amount: eur, Description: desc, Account: "Trading", Key: key}, Warning: warnDividendTax}, nil
	case strings.Contains(typ, "DIVIDEND"):
		// No kind: the classification rules decide, and flag Irish companies.
		return rowOut{Record: &draft{Date: date, Amount: eur, Description: desc, Account: "Trading", Key: key}, Warning: warnDividendNet}, nil
	case strings.HasPrefix(typ, "POSITION CLOSURE"):
		if ticker == "" {
			return rowOut{}, fmt.Errorf("position closure without a ticker")
		}
		if eur.Minor < 0 {
			eur.Minor = -eur.Minor
		}
		return rowOut{Trade: &model.Trade{Date: date, Asset: ticker, Side: model.Close, Total: eur, Class: model.ClassShare, Key: key},
			Warning: warnClosure}, nil
	case strings.HasPrefix(typ, "CASH TOP-UP") || strings.HasPrefix(typ, "CASH WITHDRAWAL") || strings.HasPrefix(typ, "TRANSFER FROM"):
		return rowOut{Record: &draft{Date: date, Amount: eur, Description: desc, Account: "Trading", Kind: model.KindTransfer, Key: key}}, nil
	case strings.Contains(typ, "FEE"):
		return rowOut{Record: &draft{Date: date, Amount: eur, Description: desc, Account: "Trading", Kind: model.KindFee, Key: key}}, nil
	case strings.HasPrefix(typ, "MERGER - CASH"):
		// pairTakeovers decides: a sale (cash takeover) or an unclassified payment, with a warning.
		return rowOut{Record: &draft{Date: date, Amount: eur, Description: desc + " " + CashForShares, Account: "Trading", Key: key}}, nil
	}
	if eur.Minor == 0 {
		return rowOut{Warning: fmt.Sprintf("%q rows are not recognised and carry no cash; skipped", typ)}, nil
	}
	return rowOut{Record: &draft{Date: date, Amount: eur, Description: desc, Account: "Trading", Key: key},
		Warning: fmt.Sprintf("%q rows are not recognised; imported as unclassified payments for you to review", typ)}, nil
}

func signedQty(s string) (int64, error) {
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	q, err := parseQty(strings.TrimPrefix(s, "-"))
	if neg {
		q = -q
	}
	return q, err
}

// keyPart returns a field of a revolut-trading source key:
// profile|timestamp|type|ticker|quantity|total.
func keyPart(key string, i int) string {
	parts := strings.Split(key, "|")
	if i < len(parts) {
		return parts[i]
	}
	return ""
}

// pairTakeovers turns a cash takeover (cash for one ticker, and that
// ticker's shares removed, in the same second, with no new shares received)
// into a sale. Mergers paying shares, or cash and shares, stay as actions
// (flagged in the report) with their cash unclassified.
func pairTakeovers(res *Result) []string {
	type group struct {
		cash            []int // record indexes
		out, in, splits []int // trade indexes
	}
	groups := map[string]*group{}
	g := func(key string) *group {
		ts := keyPart(key, 1)
		if len(ts) > 19 {
			ts = ts[:19] // to the second
		}
		if groups[ts] == nil {
			groups[ts] = &group{}
		}
		return groups[ts]
	}
	for i, r := range res.Records {
		if strings.HasPrefix(keyPart(r.Key, 2), "MERGER - CASH") {
			gr := g(r.Key)
			gr.cash = append(gr.cash, i)
		}
	}
	for i, t := range res.Trades {
		if t.Side != model.Action {
			continue
		}
		gr := g(t.Key)
		if t.Qty < 0 {
			gr.out = append(gr.out, i)
		} else {
			gr.in = append(gr.in, i)
		}
	}
	var warnings []string
	drop := map[int]bool{}
	for _, gr := range groups {
		if len(gr.cash) != 1 || len(gr.out) != 1 || len(gr.in) != 0 {
			continue
		}
		rec, tr := res.Records[gr.cash[0]], &res.Trades[gr.out[0]]
		if keyPart(rec.Key, 3) != tr.Asset || rec.Amount.Minor <= 0 {
			continue
		}
		tr.Side, tr.Qty, tr.Total = model.Sell, -tr.Qty, rec.Amount
		drop[gr.cash[0]] = true
		warnings = append(warnings, fmt.Sprintf("%s takeover for cash on %s: treated as a sale of %s shares for %s (a disposal for CGT); check against the broker's notice",
			tr.Asset, tr.Date, strings.TrimLeft(keyPart(tr.Key, 4), "-"), rec.Amount))
	}
	var unpaired []string
	for _, gr := range groups {
		for _, i := range gr.cash {
			if !drop[i] {
				unpaired = append(unpaired, fmt.Sprint(res.Records[i].Row))
			}
		}
	}
	if len(unpaired) > 0 {
		sort.Strings(unpaired)
		warnings = append(warnings, fmt.Sprintf("row(s) %s: %s", strings.Join(unpaired, ", "), warnMergerCash))
	}
	sort.Strings(warnings)
	if len(drop) > 0 {
		kept := res.Records[:0]
		for i, r := range res.Records {
			if !drop[i] {
				kept = append(kept, r)
			}
		}
		res.Records = kept
	}
	return warnings
}

func init() {
	register(&Profile{
		Name: "revolut-trading", Institution: "Revolut", Verified: true,
		Headers: []string{"date", "ticker", "type", "quantity", "price per share", "total amount", "currency", "fx rate"},
		Notes: "Revolut trading account statement (CSV). Buys and sells become trades and dividends, top-ups, withdrawals and fees cash records, " +
			"all converted to euro at the row's FX rate. Splits keep their cost; a cash takeover is a sale; other mergers are flagged for you.",
		Row: revolutTradingRow,
		Post: func(res *Result) []string {
			return append(pairTakeovers(res), checkHoldings(res)...)
		},
	})
}

// holdingsBefore returns each asset's quantity from the trades whose source
// key timestamp is before ts, applying them in time order.
func holdingsBefore(trades []model.Trade, ts string) map[string]int64 {
	var sel []model.Trade
	for _, t := range trades {
		if keyPart(t.Key, 1) < ts {
			sel = append(sel, t)
		}
	}
	sort.SliceStable(sel, func(i, j int) bool { return keyPart(sel[i].Key, 1) < keyPart(sel[j].Key, 1) })
	held := map[string]int64{}
	for _, t := range sel {
		switch t.Side {
		case model.Buy:
			held[t.Asset] += t.Qty
		case model.Sell:
			held[t.Asset] -= t.Qty
		case model.Split, model.Action:
			held[t.Asset] += t.Qty
		case model.Close:
			held[t.Asset] = 0
		}
	}
	return held
}

// checkHoldings compares the holdings an export states (checkpoints, such
// as Revolut's 2023 move of every position to its Lithuanian company) with
// the holdings the file's own rows give. A difference means shares arrived
// or left without a row, such as a spin-off, so their cost is missing.
func checkHoldings(res *Result) []string {
	if len(res.checkpoints) == 0 {
		return nil
	}
	byDay := map[string][]checkpoint{}
	var days []string
	for _, c := range res.checkpoints {
		d := keyPart(c.Key, 1)
		if len(d) > 10 {
			d = d[:10]
		}
		if byDay[d] == nil {
			days = append(days, d)
		}
		byDay[d] = append(byDay[d], c)
	}
	sort.Strings(days)
	var warnings []string
	for _, day := range days {
		cps := byDay[day]
		first := keyPart(cps[0].Key, 1)
		for _, c := range cps {
			first = min(first, keyPart(c.Key, 1))
		}
		held := holdingsBefore(res.Trades, first)
		stated := map[string]bool{}
		matched := 0
		for _, c := range cps {
			stated[c.Asset] = true
			if got := held[c.Asset]; got != c.Qty {
				warnings = append(warnings, fmt.Sprintf("%s: Revolut moved %s shares on %s, but this file's rows give %s. Shares arrived or left without a row "+
					"(a spin-off, or rows in another export). For a spin-off, enter the market values on the Values page (`taxfold value reorg`); for missing rows, import the other export", c.Asset, qtyString(c.Qty), day, qtyString(got)))
				continue
			}
			matched++
		}
		var extra []string
		for a, q := range held {
			if q != 0 && !stated[a] {
				extra = append(extra, fmt.Sprintf("%s (%s)", a, qtyString(q)))
			}
		}
		sort.Strings(extra)
		if len(extra) > 0 {
			warnings = append(warnings, fmt.Sprintf("Revolut moved every position on %s, but not these, which your rows say you held: %s. A sale or corporate action may be missing", day, strings.Join(extra, ", ")))
		}
		if matched > 0 {
			warnings = append(warnings, fmt.Sprintf("%d of %d holdings Revolut moved on %s match the quantities your rows give", matched, len(cps), day))
		}
	}
	return warnings
}

// qtyString formats a fixed-point quantity, trimming trailing zeros.
func qtyString(q int64) string {
	sign := ""
	if q < 0 {
		sign, q = "-", -q
	}
	s := fmt.Sprintf("%d.%08d", q/model.QtyScale, q%model.QtyScale)
	return sign + strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}
