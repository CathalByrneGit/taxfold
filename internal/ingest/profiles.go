package ingest

import (
	"fmt"
	"sort"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// draft is a parsed row before IDs are assigned.
type draft struct {
	Date        string
	Description string
	Account     string
	Institution string // overrides the profile's institution when set
	Amount      money.Amount
	Withheld    money.Amount
	Balance     *money.Amount // the statement's balance after this row, if it shows one
	Kind        model.Kind    // optional: set only when the format states it unambiguously
	Key         string        // optional: same transaction across overlapping exports
}

// rowOut is what a mixed profile makes of one row: a cash record, a trade,
// or neither (skipped), with an optional warning for the person.
type rowOut struct {
	Record  *draft
	Trade   *model.Trade
	Warning string
	// Checkpoint is a holding the export states at a moment (e.g. shares
	// moved between a broker's companies). The row is skipped; Post hooks
	// may compare it with the holding the file's trades give.
	Checkpoint *checkpoint
	// Position is a holding listed by a snapshot export (no trade).
	Position *Position
}

// checkpoint is a holding stated by an export: Qty of Asset at the moment
// in Key (the profile's source key).
type checkpoint struct {
	Row   int
	Asset string
	Qty   int64
	Key   string
}

// Profile describes one export format.
type Profile struct {
	Name        string
	Institution string
	Verified    bool     // true only once checked against a real export
	Headers     []string // lower-case columns that must all be present
	Notes       string
	// Custom is true for a person's own mapping rather than a built-in format.
	Custom bool
	// Signature, if set, is the header signature of the file the mapping was
	// saved with; a file with exactly those columns uses it first.
	Signature string
	// reads lists columns a mapping uses beyond Headers, to warn when absent.
	reads []string
	// pdf, if set, makes this a text-PDF statement layout instead of a CSV format.
	pdf *pdfLayout

	Record func(r row) (*draft, error)       // cash statements
	Trade  func(r row) (*model.Trade, error) // trade histories
	Row    func(r row) (rowOut, error)       // exports mixing cash and trades
	// Post, if set, revisits a parsed file (e.g. to pair rows that together
	// describe one event) and returns warnings to add.
	Post func(res *Result) []string
}

func (p *Profile) missing(header []string) []string {
	have := index(header)
	var out []string
	for _, h := range p.Headers {
		if _, ok := have[h]; !ok {
			out = append(out, h)
		}
	}
	return out
}

var registry []*Profile

func register(p *Profile) { registry = append(registry, p) }

// Profiles returns all profiles sorted by name.
func Profiles() []*Profile {
	out := append([]*Profile(nil), registry...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Lookup finds a built-in profile, or one of extra, by name.
func Lookup(name string, extra ...*Profile) *Profile {
	for _, p := range append(extra, registry...) {
		if p.Name == name {
			return p
		}
	}
	return nil
}

// Detect picks a profile for a header row. A mapping saved for exactly these
// columns wins. Otherwise the profile whose required headers all match is
// chosen, preferring the most specific (most required headers) and, on a tie,
// the person's own mapping. Generic templates only win when nothing more
// specific matches.
func Detect(header []string, extra ...*Profile) *Profile {
	sig := Signature(header)
	for _, p := range extra {
		if p.Signature != "" && p.Signature == sig {
			return p
		}
	}
	var best *Profile
	for _, p := range append(extra, registry...) {
		if p.pdf != nil {
			continue // PDF layouts are chosen by parsePDF, never from CSV headers
		}
		if len(p.missing(header)) > 0 {
			continue
		}
		if best == nil || len(p.Headers) > len(best.Headers) {
			best = p
		}
	}
	return best
}

var (
	dmy = []string{"02/01/2006", "2/1/2006", "02-01-2006", "02 Jan 2006"}
	iso = []string{"2006-01-02"}
)

// optionalBalance reads a balance column, or nil when it is missing or empty.
func optionalBalance(r row, col, currency string) (*money.Amount, error) {
	s := r.get(col)
	if s == "" {
		return nil, nil
	}
	a, err := parseAmount(s, currency)
	if err != nil {
		return nil, fmt.Errorf("balance: %w", err)
	}
	return &a, nil
}

// debitCredit combines separate debit and credit columns into one signed amount.
func debitCredit(debit, credit, currency string) (money.Amount, error) {
	d, err := optionalAmount(debit, currency)
	if err != nil {
		return money.Amount{}, fmt.Errorf("debit: %w", err)
	}
	c, err := optionalAmount(credit, currency)
	if err != nil {
		return money.Amount{}, fmt.Errorf("credit: %w", err)
	}
	if d.Minor < 0 {
		d.Minor = -d.Minor
	}
	return c.Sub(d)
}

func shortHash(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

func join(parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, " ")
}

func init() {
	// Revolut account statement CSV.
	register(&Profile{
		Name: "revolut", Institution: "Revolut",
		Headers: []string{"type", "product", "started date", "completed date", "description", "amount", "fee", "currency", "state"},
		Notes:   "Account statement export. Rows not in state COMPLETED are skipped. Fees are netted into the amount.",
		Record: func(r row) (*draft, error) {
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
		},
	})

	// bunq CSV export (semicolon or comma separated, decimal comma tolerated).
	register(&Profile{
		Name: "bunq", Institution: "bunq",
		Headers: []string{"date", "interest date", "amount", "account", "counterparty", "name", "description"},
		Notes:   "Statement export. Amounts are assumed to be in EUR.",
		Record: func(r row) (*draft, error) {
			amt, err := parseAmount(r.get("amount"), "EUR")
			if err != nil {
				return nil, err
			}
			date, err := parseDate(r.get("date"), append(iso, dmy...)...)
			if err != nil {
				return nil, err
			}
			return &draft{Date: date, Amount: amt, Account: model.Redact(r.get("account")),
				Description: join(r.get("name"), r.get("description"))}, nil
		},
	})

	// Raisin transaction export.
	register(&Profile{
		Name: "raisin", Institution: "Raisin",
		Headers: []string{"booking date", "transaction type", "amount", "currency", "partner bank"},
		Notes:   "Raisin account overview export. The partner bank is kept as the account.",
		Record: func(r row) (*draft, error) {
			cur := r.get("currency")
			amt, err := parseAmount(r.get("amount"), cur)
			if err != nil {
				return nil, err
			}
			date, err := parseDate(r.get("booking date"), append(dmy, iso...)...)
			if err != nil {
				return nil, err
			}
			d := &draft{Date: date, Amount: amt, Account: r.get("partner bank"),
				Description: join(r.get("transaction type"), r.get("reference"))}
			if strings.Contains(strings.ToLower(r.get("transaction type")), "interest") {
				d.Kind = model.KindInterest
			}
			return d, nil
		},
	})

	// AIB transaction export.
	register(&Profile{
		Name: "aib", Institution: "AIB",
		Headers: []string{"posted account", "posted transactions date", "description1", "debit amount", "credit amount"},
		Notes:   "Online banking CSV export.",
		Record: func(r row) (*draft, error) {
			cur := r.get("posted currency")
			if cur == "" {
				cur = "EUR"
			}
			amt, err := debitCredit(r.get("debit amount"), r.get("credit amount"), cur)
			if err != nil {
				return nil, err
			}
			date, err := parseDate(r.get("posted transactions date"), dmy...)
			if err != nil {
				return nil, err
			}
			bal, err := optionalBalance(r, "balance", cur)
			if err != nil {
				return nil, err
			}
			return &draft{Date: date, Amount: amt, Account: model.Redact(r.get("posted account")), Balance: bal,
				Description: join(r.get("description1"), r.get("description2"), r.get("description3"))}, nil
		},
	})

	// Bank of Ireland transaction export.
	register(&Profile{
		Name: "boi", Institution: "Bank of Ireland",
		Headers: []string{"date", "details", "debit", "credit", "balance"},
		Notes:   "365 Online CSV export.",
		Record: func(r row) (*draft, error) {
			amt, err := debitCredit(r.get("debit"), r.get("credit"), "EUR")
			if err != nil {
				return nil, err
			}
			date, err := parseDate(r.get("date"), dmy...)
			if err != nil {
				return nil, err
			}
			bal, err := optionalBalance(r, "balance", "EUR")
			if err != nil {
				return nil, err
			}
			return &draft{Date: date, Amount: amt, Description: r.get("details"), Balance: bal}, nil
		},
	})

	// PTSB transaction export.
	register(&Profile{
		Name: "ptsb", Institution: "PTSB",
		Headers: []string{"date", "description", "money in (€)", "money out (€)"},
		Notes:   "Open24 CSV export.",
		Record: func(r row) (*draft, error) {
			amt, err := debitCredit(r.get("money out (€)"), r.get("money in (€)"), "EUR")
			if err != nil {
				return nil, err
			}
			date, err := parseDate(r.get("date"), dmy...)
			if err != nil {
				return nil, err
			}
			bal, err := optionalBalance(r, "balance", "EUR")
			if err != nil {
				return nil, err
			}
			return &draft{Date: date, Amount: amt, Description: r.get("description"), Balance: bal}, nil
		},
	})

	// taxfold's own generic cash template, for any bank without a profile.
	register(&Profile{
		Name: "generic", Institution: "Other", Verified: true,
		Headers: []string{"date", "description", "amount", "currency"},
		Notes:   "taxfold template: date (YYYY-MM-DD), description, amount (signed), currency, optional institution and balance (after the row).",
		Record: func(r row) (*draft, error) {
			amt, err := parseAmount(r.get("amount"), r.get("currency"))
			if err != nil {
				return nil, err
			}
			date, err := parseDate(r.get("date"), append(iso, dmy...)...)
			if err != nil {
				return nil, err
			}
			bal, err := optionalBalance(r, "balance", r.get("currency"))
			if err != nil {
				return nil, err
			}
			return &draft{Date: date, Amount: amt, Account: r.get("institution"), Description: r.get("description"), Balance: bal}, nil
		},
	})

	// Rows a model read from a scanned PDF statement (AI plan A4), written by
	// taxfold after checking them against the statement's balances.
	register(&Profile{
		Name: "extracted", Institution: "Scanned statement",
		Headers: []string{"date", "description", "amount", "currency", "institution", "page", "source_pdf"},
		Notes:   "Written by taxfold from a scanned PDF read by a model and checked against the statement's balances. source_pdf and page point back to the PDF.",
		Record: func(r row) (*draft, error) {
			amt, err := parseAmount(r.get("amount"), r.get("currency"))
			if err != nil {
				return nil, err
			}
			date, err := parseDate(r.get("date"), iso...)
			if err != nil {
				return nil, err
			}
			return &draft{Date: date, Amount: amt, Institution: r.get("institution"),
				Account: "PDF " + shortHash(r.get("source_pdf")) + " p." + r.get("page"), Description: r.get("description")}, nil
		},
	})

	// taxfold's trades template for shares and crypto (CGT).
	register(&Profile{
		Name: "trades", Institution: "Trades", Verified: true,
		Headers: []string{"date", "asset", "side", "quantity", "total_eur"},
		Notes: "taxfold template: date, asset, side (buy|sell|split|rename; a split's quantity is the signed change, total_eur empty; a rename moves the holding " +
			"named in the from column to asset, with its cost, and quantity is the new quantity or empty to keep it), quantity, total_eur (paid incl. fees for buys, " +
			"received net of fees for sells); optional class (share|crypto|fund), isin and from. For shares from an employer, scheme (rsu|espp) and " +
			"market_value_eur (their market value on the vesting or purchase day, the CGT cost); total_eur is then what you paid (empty or 0 for RSUs).",
		Trade: func(r row) (*model.Trade, error) {
			date, err := parseDate(r.get("date"), append(iso, dmy...)...)
			if err != nil {
				return nil, err
			}
			side := model.Side(strings.ToLower(r.get("side")))
			if side != model.Buy && side != model.Sell && side != model.Split && side != model.Rename {
				return nil, fmt.Errorf("side must be buy, sell, split or rename, got %q", r.get("side"))
			}
			from := strings.ToUpper(strings.TrimSpace(r.get("from")))
			if side == model.Rename && from == "" {
				return nil, fmt.Errorf("a rename needs the old name in the from column")
			}
			var qty int64
			switch {
			case side == model.Rename && strings.TrimSpace(r.get("quantity")) == "":
				// keep the quantity held
			case side == model.Split:
				// a split's quantity is the signed change in shares held
				if qty, err = signedQty(r.get("quantity")); err == nil && qty == 0 {
					err = fmt.Errorf("a split needs a non-zero quantity change")
				}
			default:
				qty, err = parseQty(r.get("quantity"))
			}
			if err != nil {
				return nil, err
			}
			total, err := optionalAmount(r.get("total_eur"), "EUR")
			if err != nil {
				return nil, err
			}
			scheme, err := model.ParseScheme(r.get("scheme"))
			if err != nil {
				return nil, err
			}
			if scheme != "" {
				return schemeTrade(date, side, qty, total, r)
			}
			if strings.TrimSpace(r.get("market_value_eur")) != "" {
				return nil, fmt.Errorf("market_value_eur is only for shares from an employer: set scheme to rsu or espp")
			}
			if (side == model.Buy || side == model.Sell) && strings.TrimSpace(r.get("total_eur")) == "" {
				return nil, fmt.Errorf("total_eur is required for a %s", side)
			}
			if total.Minor < 0 {
				total.Minor = -total.Minor
			}
			class, err := model.ParseClass(r.get("class"))
			if err != nil {
				return nil, err
			}
			return &model.Trade{Date: date, Asset: strings.ToUpper(r.get("asset")), Side: side, Qty: qty, Total: total,
				Class: class, ISIN: strings.ToUpper(r.get("isin")), From: from}, nil
		},
	})
}

// schemeTrade is a trades-template row for shares from an employer scheme:
// the market value on the day is their CGT cost (TCA 1997 s552), and what
// was paid (total_eur) is kept beside it.
func schemeTrade(date string, side model.Side, qty int64, paid money.Amount, r row) (*model.Trade, error) {
	scheme, _ := model.ParseScheme(r.get("scheme"))
	if side != model.Buy {
		return nil, fmt.Errorf("scheme %s is for the shares you received (side buy); a sale, sell-to-cover included, is an ordinary sell row", scheme)
	}
	if c := strings.ToLower(strings.TrimSpace(r.get("class"))); c != "" && c != "share" && c != "shares" && c != "stock" && c != "equity" {
		return nil, fmt.Errorf("scheme %s is for shares, not class %q", scheme, c)
	}
	if strings.TrimSpace(r.get("market_value_eur")) == "" {
		return nil, fmt.Errorf("scheme %s needs market_value_eur: the shares' market value on the day, which is their CGT cost", scheme)
	}
	mv, err := optionalAmount(r.get("market_value_eur"), "EUR")
	if err != nil {
		return nil, err
	}
	if paid.Currency == "" {
		paid = money.Amount{Currency: "EUR"}
	}
	if paid.Minor < 0 {
		paid.Minor = -paid.Minor
	}
	if mv.Minor <= 0 || paid.Minor > mv.Minor {
		return nil, fmt.Errorf("market_value_eur %s must be above zero and at least what you paid (%s)", mv, paid)
	}
	return &model.Trade{Date: date, Asset: strings.ToUpper(r.get("asset")), Side: model.Buy, Qty: qty, Total: mv,
		Class: model.ClassShare, ISIN: strings.ToUpper(r.get("isin")), Scheme: scheme, Paid: &paid}, nil
}
