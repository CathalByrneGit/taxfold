package ingest

import (
	"fmt"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// Revolut's metals account is in the same statement export as its cash
// accounts, with the metal as the row's currency: XAU (gold), XAG (silver),
// XPT (platinum) and XPD (palladium), each in troy ounces to 6 places. Shape
// checked against a pasted export on 2026-12-17 (shape only; no data kept).
//
// The export has no euro amounts for metals, so a purchase is a trade with
// cost zero and a warning, flagged in the report, until the person enters
// what they paid (AGENTS.md #7). The fee is in the metal and is taken out of
// the quantity credited, which the Balance column confirms.

var metalCodes = map[string]bool{"XAU": true, "XAG": true, "XPT": true, "XPD": true}

const (
	warnMetalCost = "no euro amount in this export for metals: taxfold has counted the cost as nothing and flags each purchase in the report. Edit the trade and enter what you paid in euro, or a sale is taxed on its whole price"
	warnMetalMove = "Revolut moved your metals balance to another region or legal entity: the same quantity leaves and returns, so it is not a sale and nothing is imported"
	warnMetalOut  = "metal leaving the account. If it was sold, the euro proceeds are in your cash statement, not here; taxfold has taken it off your holding at no proceeds and flags it for you to decide"
)

func revolutRow(r row) (rowOut, error) {
	cur := strings.ToUpper(strings.TrimSpace(r.get("currency")))
	if metalCodes[cur] {
		return revolutMetalRow(r, cur)
	}
	d, err := revolutCash(r)
	return rowOut{Record: d}, err
}

func revolutCash(r row) (*draft, error) {
	if !strings.EqualFold(r.get("state"), "completed") {
		return nil, nil
	}
	cur := r.get("currency")
	amt, err := parseAmount(r.get("amount"), cur)
	if err != nil {
		return nil, err
	}
	fee, err := optionalAmount(r.get("fee"), cur)
	if err != nil {
		return nil, err
	}
	if fee.Minor < 0 {
		fee.Minor = -fee.Minor
	}
	if amt, err = amt.Sub(fee); err != nil {
		return nil, err
	}
	date, err := parseDate(r.get("completed date"), iso...)
	if err != nil {
		return nil, err
	}
	bal, err := optionalBalance(r, "balance", cur)
	if err != nil {
		return nil, err
	}
	return &draft{Date: date, Amount: amt, Account: r.get("product"), Balance: bal,
		Description: join(r.get("type"), r.get("description"))}, nil
}

func revolutMetalRow(r row, metal string) (rowOut, error) {
	if !strings.EqualFold(r.get("state"), "completed") {
		return rowOut{}, nil
	}
	desc := strings.ToLower(strings.Join(strings.Fields(r.get("description")), " "))
	if strings.Contains(desc, "balance migration") {
		return rowOut{Warning: warnMetalMove}, nil
	}
	date, err := parseDate(r.get("completed date"), iso...)
	if err != nil {
		return rowOut{}, err
	}
	amount := strings.TrimSpace(r.get("amount"))
	out := strings.HasPrefix(amount, "-")
	qty, err := parseQty(strings.TrimPrefix(amount, "-"))
	if err != nil || qty == 0 {
		return rowOut{}, fmt.Errorf("amount %q", r.get("amount"))
	}
	fee := int64(0)
	if f := strings.TrimPrefix(strings.TrimSpace(r.get("fee")), "-"); f != "" {
		if fee, err = parseQty(f); err != nil {
			return rowOut{}, fmt.Errorf("fee: %w", err)
		}
	}
	key := strings.Join([]string{"revolut-metals", r.get("completed date"), strings.ToLower(r.get("type")), desc, amount, r.get("fee"), metal}, "|")
	trade := func(side model.Side, q int64) *model.Trade {
		return &model.Trade{Date: date, Asset: metal, Side: side, Qty: q, Total: money.New(0, "EUR"), Class: model.ClassCommodity, Key: key}
	}
	if out {
		return rowOut{Trade: trade(model.Action, -qty), Warning: warnMetalOut}, nil
	}
	if qty <= fee {
		return rowOut{}, fmt.Errorf("fee %q is not less than the amount %q", r.get("fee"), r.get("amount"))
	}
	// The fee comes out of what is credited: the quantity held is amount less fee.
	return rowOut{Trade: trade(model.Buy, qty-fee), Warning: warnMetalCost}, nil
}
