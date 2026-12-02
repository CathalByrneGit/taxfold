package ingest

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// DEGIRO exports (English). DEGIRO writes a money value as two cells: a
// named column and the unnamed one after it, one holding the amount and the
// other the currency. The portfolio export checked on 2026-12-02 puts the
// currency in the named cell; public descriptions of the transactions export
// put the amount there. degiroMoney reads the pair either way round.
//
// All three shapes were checked against real exports on 2026-12-02 (shape
// only; no data kept). The transactions export writes its euro columns
// (Value EUR, AutoFX Fee, fees, Total EUR) as single cells.
//
// - Portfolio: a snapshot of positions (no dates, no costs). Imports nothing
//   taxable; it lists the positions, says which are funds, and the app
//   compares them with the holdings taxfold has.
// - Transactions: one row per trade. A sale and purchase with no order ID
//   on the same day and price is DEGIRO moving a holding between exchanges,
//   and is dropped.
// - Account statement: cash movements: dividends and dividend tax, interest,
//   fees, deposits and withdrawals. Trade cash legs, currency conversions,
//   cash sweeps and product changes are skipped; long descriptions wrap onto
//   a row with no date, which is skipped too.

// Position is one holding a snapshot export lists.
type Position struct {
	Asset string           `json:"asset"` // the ISIN where given, else the product name
	ISIN  string           `json:"isin,omitempty"`
	Name  string           `json:"name"`
	Qty   int64            `json:"qty"`
	Value money.Amount     `json:"value"` // in euro, at the export's closing price
	Class model.AssetClass `json:"class,omitempty"`
}

var isoCode = regexp.MustCompile(`^[A-Z]{3}$`)

// degiroMoney reads a DEGIRO money pair: the named column and the cell after it.
func degiroMoney(r row, col string) (money.Amount, bool, error) {
	i, ok := r.idx[col]
	if !ok || i >= len(r.cells) {
		return money.Amount{}, false, nil
	}
	a := strings.TrimSpace(r.cells[i])
	b := ""
	if i+1 < len(r.cells) {
		b = strings.TrimSpace(r.cells[i+1])
	}
	cur, num := a, b
	if isoCode.MatchString(b) && !isoCode.MatchString(a) {
		cur, num = b, a
	}
	if num == "" {
		return money.Amount{}, false, nil
	}
	if !isoCode.MatchString(cur) {
		return money.Amount{}, false, fmt.Errorf("%s: no currency beside %q", col, num)
	}
	amt, err := parseAmount(num, cur)
	if err != nil {
		return money.Amount{}, false, fmt.Errorf("%s: %w", col, err)
	}
	return amt, true, nil
}

// etfIssuers are fund providers whose Irish or Luxembourg listings are
// UCITS funds; used when an export shortens a product's name.
var etfIssuers = []string{"ISHARES", "VANGUARD", "XTRACKERS", "SPDR", "INVESCO", "AMUNDI", "LYXOR", "HSBC MSCI", "UBS ETF", "WISDOMTREE"}

// degiroClass decides whether a product is a fund (exit tax) or a share
// (CGT) from its name and ISIN, and says why when it is a fund.
func degiroClass(name, isin string) (model.AssetClass, string) {
	n := strings.ToUpper(name)
	if strings.Contains(n, "UCITS") {
		return model.ClassFund, "UCITS in its name"
	}
	if c := strings.ToUpper(isin); strings.HasPrefix(c, "IE") || strings.HasPrefix(c, "LU") {
		for _, iss := range etfIssuers {
			if strings.HasPrefix(n, iss) {
				return model.ClassFund, "an " + c[:2] + " fund from " + iss
			}
		}
	}
	return model.ClassShare, ""
}

func degiroDate(s string) (string, error) {
	return parseDate(s, "02-01-2006", "2-1-2006", "02/01/2006")
}

// --- Portfolio ---

func degiroPortfolioRow(r row) (rowOut, error) {
	name := r.get("product")
	isin := strings.ToUpper(r.get("symbol/isin"))
	if strings.HasPrefix(strings.ToUpper(name), "CASH & CASH FUND") || (isin == "" && r.get("amount") == "") {
		return rowOut{}, nil // cash, not a position
	}
	qty, err := parseQty(strings.TrimPrefix(r.get("amount"), "-"))
	if err != nil || qty == 0 {
		return rowOut{}, fmt.Errorf("amount %q", r.get("amount"))
	}
	eur, ok, err := degiroMoney(r, "value in eur")
	if err != nil {
		return rowOut{}, err
	}
	if !ok {
		if eur, err = parseAmount(r.get("value in eur"), "EUR"); err != nil {
			return rowOut{}, fmt.Errorf("value in EUR: %w", err)
		}
	}
	asset := isin
	if asset == "" {
		asset = strings.ToUpper(name)
	}
	class, _ := degiroClass(name, isin)
	return rowOut{Position: &Position{Asset: asset, ISIN: isin, Name: name, Qty: qty, Value: money.New(eur.Minor, "EUR"), Class: class}}, nil
}

func degiroPortfolioPost(res *Result) []string {
	if len(res.Positions) == 0 {
		return []string{"no positions in this snapshot"}
	}
	var funds []string
	for _, p := range res.Positions {
		if p.Class == model.ClassFund {
			_, why := degiroClass(p.Name, p.ISIN)
			funds = append(funds, fmt.Sprintf("%s (%s, %s)", strings.TrimRight(p.Name, ". "), p.ISIN, why))
		}
	}
	out := []string{fmt.Sprintf("a snapshot of %d positions, with no dates or costs: it changes no figures. Import DEGIRO's Transactions export "+
		"(all years) for the purchases and sales, and the Account statement for dividends and interest", len(res.Positions))}
	if len(funds) > 0 {
		sort.Strings(funds)
		out = append(out, fmt.Sprintf("%d of them look like funds, taxed under exit tax (not CGT) with a deemed disposal every 8 years: %s", len(funds), strings.Join(funds, "; ")))
	}
	return out
}

// --- Transactions ---

func degiroTransactionRow(r row) (rowOut, error) {
	date, err := degiroDate(r.get("date"))
	if err != nil {
		return rowOut{}, err
	}
	name, isin := r.get("product"), strings.ToUpper(r.get("isin"))
	if isin == "" {
		return rowOut{}, fmt.Errorf("no ISIN")
	}
	qty, err := signedQty(r.get("quantity"))
	if err != nil || qty == 0 {
		return rowOut{}, fmt.Errorf("quantity %q", r.get("quantity"))
	}
	// The total in euro, fees included, where the export gives it;
	// otherwise the euro value plus fees.
	var total money.Amount
	var ok bool
	if t := r.get("total eur"); t != "" { // the current export: plain euro columns
		if total, err = parseAmount(t, "EUR"); err != nil {
			return rowOut{}, fmt.Errorf("total EUR: %w", err)
		}
		ok = true
	} else if total, ok, err = degiroMoney(r, "total"); err != nil {
		return rowOut{}, err
	}
	if !ok {
		val, vok, err := degiroMoney(r, "value")
		if err == nil && !vok {
			val, vok, err = degiroMoney(r, "value eur")
		}
		if err != nil || !vok {
			return rowOut{}, fmt.Errorf("no total or value in euro")
		}
		fee, _, ferr := degiroMoney(r, "transaction and/or third party fees")
		if ferr == nil && fee.Currency == "" {
			fee, _, ferr = degiroMoney(r, "transaction costs")
		}
		if ferr != nil {
			return rowOut{}, ferr
		}
		total = val
		if fee.Currency == val.Currency {
			total.Minor += fee.Minor // fees are negative: money out
		}
	}
	side := model.Buy
	if qty < 0 {
		side, qty = model.Sell, -qty
	}
	if total.Minor < 0 {
		total.Minor = -total.Minor
	}
	class, why := degiroClass(name, isin)
	key := strings.Join([]string{"degiro", r.get("order id"), r.get("date"), r.get("time"), isin, r.get("quantity")}, "|")
	out := rowOut{Trade: &model.Trade{Date: date, Asset: isin, Side: side, Qty: qty, Total: total, Class: class, ISIN: isin, Key: key}}
	if class == model.ClassFund {
		out.Warning = fmt.Sprintf("%s is treated as a fund (%s): exit tax, not CGT", strings.TrimRight(name, ". "), why)
	}
	return out, nil
}

// --- Account statement ---

func degiroAccountRow(r row) (rowOut, error) {
	if r.get("date") == "" && r.get("time") == "" {
		return rowOut{}, nil // the rest of the previous row's description, wrapped onto its own line
	}
	date, err := degiroDate(r.get("date"))
	if err != nil {
		return rowOut{}, err
	}
	desc := r.get("description")
	d := strings.ToLower(desc)
	change, ok, err := degiroMoney(r, "change")
	if err != nil {
		return rowOut{}, err
	}
	if !ok {
		return rowOut{}, nil // a row with no cash movement
	}
	// Balances are not kept: the statement interleaves cash sweeps,
	// currency conversions and trade legs that taxfold rightly skips, so a
	// running-balance check would only report false gaps.
	product, isin := r.get("product"), strings.ToUpper(r.get("isin"))
	key := strings.Join([]string{"degiro-account", r.get("date"), r.get("time"), isin, desc, change.Decimal(), change.Currency}, "|")
	text := strings.TrimSpace(strings.Join(strings.Fields(desc+" "+product), " "))
	rec := &draft{Date: date, Amount: change, Description: text, Account: "Cash " + change.Currency, Key: key}
	if change.Minor == 0 {
		return rowOut{}, nil
	}
	switch {
	case strings.HasPrefix(d, "product change"):
		return rowOut{Warning: "DEGIRO moved a holding to another exchange (\"PRODUCT CHANGE\"): not a trade, so it is skipped"}, nil
	case strings.Contains(d, "cash sweep") || strings.Contains(d, "cash account at flatex"):
		return rowOut{Warning: "transfers between your DEGIRO account and its flatexDEGIRO cash account are skipped: your own money moving, no tax effect"}, nil
	case strings.Contains(d, "interest") && change.Minor < 0:
		rec.Kind = model.KindFee // interest charged on cash, not income
		return rowOut{Record: rec}, nil
	case strings.HasPrefix(d, "buy ") || strings.HasPrefix(d, "sell ") || strings.HasPrefix(d, "koop ") || strings.HasPrefix(d, "verkoop "):
		return rowOut{Warning: "trade cash legs are skipped: import the Transactions export for the trades (their totals include fees)"}, nil
	case strings.Contains(d, "transaction and/or third party fees") || strings.Contains(d, "transaction fee"):
		return rowOut{Warning: "trade fees are skipped here: they are in the Transactions export's totals, where they reduce the gain"}, nil
	case strings.Contains(d, "currency conversion") || strings.HasPrefix(d, "fx ") || strings.Contains(d, "valuta"):
		return rowOut{Warning: "currency conversions between your DEGIRO cash balances are skipped: no tax effect"}, nil
	case strings.Contains(d, "money market fund") || strings.Contains(d, "cash fund"):
		return rowOut{Warning: "cash fund price changes and conversions are skipped; check DEGIRO's annual report for any fund income"}, nil
	case strings.Contains(d, "dividend tax"):
		rec.Description = "Dividend tax " + product
		rec.Key = key
		return rowOut{Record: rec, Warning: ""}, nil
	case strings.Contains(d, "dividend"):
		return rowOut{Record: rec}, nil // classification rules decide; dividend tax is paired in Post
	case strings.Contains(d, "interest"):
		rec.Kind = model.KindInterest
		return rowOut{Record: rec}, nil
	case strings.Contains(d, "deposit") || strings.Contains(d, "withdrawal") || strings.Contains(d, "ideal") || strings.Contains(d, "sofort"):
		rec.Kind = model.KindTransfer
		return rowOut{Record: rec}, nil
	case strings.Contains(d, "fee") || strings.Contains(d, "connection"):
		rec.Kind = model.KindFee
		return rowOut{Record: rec}, nil
	}
	return rowOut{Record: rec, Warning: fmt.Sprintf("%q rows are not recognised; imported as unclassified payments for you to review", desc)}, nil
}

// pairDividendTax sets each dividend's tax withheld from the "Dividend Tax"
// row for the same product and day, so the dividend is the net received
// with the foreign tax recorded (and creditable), and drops the tax row.
func pairDividendTax(res *Result) []string {
	type k struct{ date, isin string }
	divs := map[k]int{}
	for i, r := range res.Records {
		if strings.HasPrefix(strings.ToLower(r.Description), "dividend") && !strings.HasPrefix(strings.ToLower(r.Description), "dividend tax") && r.Amount.Minor > 0 {
			divs[k{r.Date, keyPart(r.Key, 3)}] = i
		}
	}
	drop := map[int]bool{}
	unpaired := 0
	for i, r := range res.Records {
		if !strings.HasPrefix(r.Description, "Dividend tax") {
			continue
		}
		j, ok := divs[k{r.Date, keyPart(r.Key, 3)}]
		if !ok || res.Records[j].Amount.Currency != r.Amount.Currency || r.Amount.Minor > 0 {
			unpaired++
			continue
		}
		res.Records[j].Amount.Minor += r.Amount.Minor
		res.Records[j].Withheld = money.New(-r.Amount.Minor, r.Amount.Currency)
		drop[i] = true
	}
	if len(drop) > 0 {
		kept := res.Records[:0]
		for i, r := range res.Records {
			if !drop[i] {
				kept = append(kept, r)
			}
		}
		res.Records = kept
	}
	var out []string
	if len(drop) > 0 {
		out = append(out, fmt.Sprintf("%d dividend(s) had foreign tax withheld; each is recorded as the amount received with that tax, which is credited up to the treaty rate", len(drop)))
	}
	if unpaired > 0 {
		out = append(out, fmt.Sprintf("%d dividend tax row(s) had no dividend on the same day; imported as unclassified payments for you to review", unpaired))
	}
	return out
}

// dropExchangeMoves removes DEGIRO's moves of a holding between exchanges:
// a sale and a purchase of the same ISIN, quantity and total on the same
// day with no order ID ("PRODUCT CHANGE" on the account statement). They
// are not trades; counted as one they would restart a fund's 8-year clock.
// degiroTransactionsPost drops moves between exchanges, then gives every
// row of an ISIN the same class (DEGIRO sometimes uses a short name such as
// "IS USD ULTRASHORT" that does not show the product is a fund).
func degiroTransactionsPost(res *Result) []string {
	fund := map[string]bool{} // from every row, the dropped ones included
	for _, t := range res.Trades {
		if t.Class == model.ClassFund {
			fund[t.ISIN] = true
		}
	}
	moves := dropExchangeMoves(res)
	var fixed []string
	for i, t := range res.Trades {
		if fund[t.ISIN] && t.Class != model.ClassFund {
			res.Trades[i].Class = model.ClassFund
			fixed = append(fixed, fmt.Sprint(t.Row))
		}
	}
	var out []string
	if len(fixed) > 0 {
		out = append(out, fmt.Sprintf("row(s) %s: a fund named differently on other rows (same ISIN), so it is treated as that fund too", strings.Join(fixed, ", ")))
	}
	return append(out, moves...)
}

func dropExchangeMoves(res *Result) []string {
	type k struct {
		date, isin string
		qty, total int64
	}
	buys, sells := map[k][]int{}, map[k][]int{}
	for i, t := range res.Trades {
		if keyPart(t.Key, 1) != "" { // has an order ID: a real trade
			continue
		}
		key := k{t.Date, t.ISIN, t.Qty, t.Total.Minor}
		if t.Side == model.Buy {
			buys[key] = append(buys[key], i)
		} else if t.Side == model.Sell {
			sells[key] = append(sells[key], i)
		}
	}
	drop := map[int]bool{}
	var moved []string
	for key, bs := range buys {
		ss := sells[key]
		for n := 0; n < len(bs) && n < len(ss); n++ {
			drop[bs[n]], drop[ss[n]] = true, true
			moved = append(moved, fmt.Sprintf("%s on %s", key.isin, key.date))
		}
	}
	if len(drop) == 0 {
		return nil
	}
	kept := res.Trades[:0]
	for i, t := range res.Trades {
		if !drop[i] {
			kept = append(kept, t)
		}
	}
	res.Trades = kept
	res.Skipped += len(drop)
	sort.Strings(moved)
	return []string{fmt.Sprintf("DEGIRO moved %d holding(s) to another exchange (a sale and purchase with no order, same quantity and price): %s. Not trades, so both rows are skipped and the original purchase dates and costs stand",
		len(moved), strings.Join(moved, ", "))}
}

func init() {
	register(&Profile{
		Name: "degiro-portfolio", Institution: "DEGIRO", Verified: true,
		Headers: []string{"product", "symbol/isin", "amount", "closing", "local value", "value in eur"},
		Notes:   "DEGIRO portfolio export (a snapshot of positions, no dates or costs). Changes no figures; it lists your positions, marks funds, and is compared with the holdings taxfold has.",
		Row:     degiroPortfolioRow,
		Post:    degiroPortfolioPost,
	})
	register(&Profile{
		Name: "degiro-transactions", Institution: "DEGIRO", Verified: true,
		Headers: []string{"date", "time", "product", "isin", "quantity", "price", "local value", "order id"},
		Notes:   "DEGIRO Transactions export (CSV, English). Each row is a trade; the euro total includes DEGIRO's fees. UCITS funds and ETFs (by name, or an IE/LU ISIN from a fund provider) are taxed under exit tax.",
		Row:     degiroTransactionRow,
		Post:    degiroTransactionsPost,
	})
	register(&Profile{
		Name: "degiro-account", Institution: "DEGIRO", Verified: true,
		Headers: []string{"date", "time", "value date", "product", "isin", "description", "change", "balance"},
		Notes:   "DEGIRO Account statement (CSV, English). Dividends (with dividend tax paired), interest, fees, deposits and withdrawals; trade legs and currency conversions are skipped.",
		Row:     degiroAccountRow,
		Post:    pairDividendTax,
	})
}
