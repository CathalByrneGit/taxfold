// Package model holds taxfold's core types. It has no dependencies on storage,
// ingest or jurisdiction code.
package model

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/CathalByrneGit/taxfold/internal/money"
)

// DateLayout is the canonical on-disk date format.
const DateLayout = "2006-01-02"

// Kind says what a cash record is for tax purposes.
// New income types are new Kinds, never special cases elsewhere (AGENTS.md #12).
type Kind string

const (
	KindUnknown         Kind = "unknown"
	KindTransfer        Kind = "transfer"         // between own accounts, no tax effect
	KindSpending        Kind = "spending"         // ordinary outgoings
	KindSalary          Kind = "salary"           // PAYE pay, already taxed
	KindInterest        Kind = "interest"         // deposit interest
	KindDividendIrish   Kind = "dividend_irish"   // from an Irish-resident company (DWT applies)
	KindDividendForeign Kind = "dividend_foreign" // from a non-Irish company
	KindFee             Kind = "fee"
	KindRefund          Kind = "refund"
	KindOtherIncome     Kind = "other_income" // non-PAYE income needing a human decision
	// KindFundDistribution is a payout from a fund or ETF. It is taxed at the
	// exit-tax rate, not as a dividend.
	KindFundDistribution Kind = "fund_distribution"
	// KindProceeds is cash from disposing of an asset (e.g. the cash part of
	// a merger). The gain is computed from the trade or the values entered
	// for it, so the cash itself is not income.
	KindProceeds Kind = "sale_proceeds"
)

// Kinds lists every valid Kind in display order.
var Kinds = []Kind{
	KindUnknown, KindTransfer, KindSpending, KindSalary, KindInterest,
	KindDividendIrish, KindDividendForeign, KindFundDistribution, KindFee, KindRefund, KindOtherIncome, KindProceeds,
}

// ParseKind validates a Kind string.
func ParseKind(s string) (Kind, error) {
	for _, k := range Kinds {
		if string(k) == s {
			return k, nil
		}
	}
	return "", fmt.Errorf("unknown kind %q", s)
}

// Record is one cash movement read from a statement row.
type Record struct {
	ID          string       `json:"id"`        // <file hash prefix>-<row>
	FileHash    string       `json:"file_hash"` // SHA-256 of the imported file
	Row         int          `json:"row"`       // 1-based data row in that file
	Profile     string       `json:"profile"`   // source profile that parsed it
	Institution string       `json:"institution"`
	Account     string       `json:"account,omitempty"`
	Date        string       `json:"date"` // DateLayout
	Amount      money.Amount `json:"amount"`
	Description string       `json:"description"`
	Kind        Kind         `json:"kind"`
	KindBy      string       `json:"kind_by"`  // "rule:<id>", "user", or "profile"
	Withheld    money.Amount `json:"withheld"` // tax already deducted (e.g. DWT), if known
	// Balance is the account balance the statement shows after this
	// transaction, when it gives one.
	Balance *money.Amount `json:"balance,omitempty"`
	Version int           `json:"version"`
	// Key identifies the same transaction across overlapping exports, when
	// the source gives one (e.g. an exact timestamp). Empty if not.
	Key string `json:"key,omitempty"`
}

// Year returns the record's calendar (tax) year.
func (r Record) Year() int {
	t, err := time.Parse(DateLayout, r.Date)
	if err != nil {
		return 0
	}
	return t.Year()
}

// Side is the direction of a trade.
type Side string

const (
	Buy  Side = "buy"
	Sell Side = "sell"
	// Split changes the quantity held without cost (a split or consolidation:
	// a reorganisation under TCA 1997 s584). Qty is the signed change.
	Split Side = "split"
	// Action is a corporate action taxfold cannot apply by itself (a share
	// exchange, or a merger paying cash and shares). Qty is the signed change
	// in this asset; the CGT computation flags it until the person decides.
	Action Side = "action"
	// Close disposes of the whole holding for the cash in Total (a broker
	// closing a position, e.g. a delisted share). Qty is 0 when imported; the
	// CGT computation uses the quantity held on the day.
	Close Side = "close"
	// Reward is an acquisition received rather than bought (crypto staking
	// or "learn" rewards). Total is its value if the export gave one, else 0;
	// the computation flags rewards because their tax treatment is unclear.
	Reward Side = "reward"
	// Rename moves the whole holding of From to Asset with its cost and
	// dates (a ticker change, or a token migration such as MATIC to POL:
	// a reorganisation, TCA 1997 s584). Qty is the new quantity, or 0 to keep
	// the quantity held.
	Rename Side = "rename"
)

// ValidSide reports whether s is a known trade side.
func ValidSide(s Side) bool {
	return s == Buy || s == Sell || s == Split || s == Action || s == Close || s == Reward || s == Rename
}

// QtyScale is the fixed-point scale for asset quantities (8 decimals, enough for BTC).
const QtyScale = 100_000_000

// Trade is an acquisition or disposal of a chargeable asset (shares, crypto).
type Trade struct {
	ID       string       `json:"id"`
	FileHash string       `json:"file_hash"`
	Row      int          `json:"row"`
	Date     string       `json:"date"`
	Asset    string       `json:"asset"`
	Side     Side         `json:"side"`
	Qty      int64        `json:"qty"`             // scaled by QtyScale
	Total    money.Amount `json:"total"`           // EUR paid (buy, incl. fees) or received (sell, net of fees)
	Class    AssetClass   `json:"class,omitempty"` // empty means share
	ISIN     string       `json:"isin,omitempty"`
	Key      string       `json:"key,omitempty"`  // as Record.Key
	From     string       `json:"from,omitempty"` // Rename only: the asset the holding moves from
	// Scheme marks shares acquired through an employer (RSUs, an ESPP):
	// Total is then their market value on the day, their CGT cost (TCA 1997
	// s552), and Paid is what the person paid; the difference was taxed as
	// income through payroll.
	Scheme Scheme        `json:"scheme,omitempty"`
	Paid   *money.Amount `json:"paid,omitempty"`
}

// Scheme is an employer share scheme.
type Scheme string

const (
	SchemeRSU  Scheme = "rsu"  // restricted stock units, taxed on vesting
	SchemeESPP Scheme = "espp" // employee share purchase plan, taxed on the discount
)

// ParseScheme reads a scheme from a template cell. Empty means none.
func ParseScheme(s string) (Scheme, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return "", nil
	case "rsu", "rsus":
		return SchemeRSU, nil
	case "espp":
		return SchemeESPP, nil
	}
	return "", fmt.Errorf("unknown scheme %q (want rsu or espp)", s)
}

// AssetClass decides which tax regime a trade falls under.
type AssetClass string

const (
	ClassShare  AssetClass = "share"  // CGT
	ClassCrypto AssetClass = "crypto" // CGT
	ClassFund   AssetClass = "fund"   // funds and ETFs: exit tax, not CGT
	// ClassCommodity is gold, silver and other metals held as bullion or
	// through a broker: CGT like crypto, and like crypto not a security, so
	// the 4-week share matching rule does not apply.
	ClassCommodity AssetClass = "commodity"
)

// IsOtherAsset reports whether a class is a chargeable asset that is not a
// security: crypto and commodities. CGT applies; share matching (s581) does not.
func (c AssetClass) IsOtherAsset() bool { return c == ClassCrypto || c == ClassCommodity }

// ParseClass reads a class from a template cell. Empty means share.
func ParseClass(s string) (AssetClass, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "share", "shares", "stock", "equity":
		return ClassShare, nil
	case "crypto", "cryptocurrency":
		return ClassCrypto, nil
	case "fund", "etf", "ucits":
		return ClassFund, nil
	case "commodity", "commodities", "metal", "gold", "silver", "bullion":
		return ClassCommodity, nil
	}
	return "", fmt.Errorf("unknown asset class %q (want share, crypto, fund or commodity)", s)
}

// IsFund reports whether a trade is in a fund or ETF.
func (t Trade) IsFund() bool { return t.Class == ClassFund }

// Year returns the trade's tax year.
func (t Trade) Year() int {
	d, err := time.Parse(DateLayout, t.Date)
	if err != nil {
		return 0
	}
	return d.Year()
}

// Tri is a yes/no/unknown answer. Unknown is a valid answer (AGENTS.md #7).
type Tri string

const (
	Yes        Tri = "yes"
	No         Tri = "no"
	TriUnknown Tri = "unknown"
)

// Rate bands the income tax rate can be worked out for, from gross pay.
const (
	BandSingle       = "single"
	BandSingleParent = "single_parent"
	BandMarriedOne   = "married_one"
)

// ValidBand reports whether b is a rate band.
func ValidBand(b string) bool {
	return b == BandSingle || b == BandSingleParent || b == BandMarriedOne
}

// YearIncome is what was different about one tax year's income. A zero field
// means the usual value in Settings.
type YearIncome struct {
	PAYECents int64  `json:"paye_income_cents,omitempty"`
	Rate      string `json:"rate,omitempty"` // "20", "40" or a rate band
}

// ForYear returns the settings as they apply to one tax year.
func (s Settings) ForYear(year int) Settings {
	y, ok := s.IncomeYears[year]
	if !ok {
		return s
	}
	if y.PAYECents > 0 {
		s.PAYEIncomeCents = y.PAYECents
	}
	switch {
	case y.Rate == "20":
		s.RateBand, s.MarginalRateBps = "", 2000
	case y.Rate == "40":
		s.RateBand, s.MarginalRateBps = "", 4000
	case ValidBand(y.Rate):
		s.RateBand, s.MarginalRateBps = y.Rate, 0
	}
	return s
}

// Settings are facts about the person that the files cannot tell us.
type Settings struct {
	// RateBand, when set, has the income tax rate worked out from
	// PAYEIncomeCents and the year's cut-off; MarginalRateBps is then 0.
	RateBand string `json:"rate_band,omitempty"`
	// MarginalRateBps is the person's top income tax rate (2000 or 4000), 0 if unknown.
	MarginalRateBps int64 `json:"marginal_rate_bps"`
	// DIRTAtSource records, per institution, whether interest arrives with DIRT deducted.
	DIRTAtSource map[string]Tri `json:"dirt_at_source"`
	// PAYE is true for an employee or pensioner taxed under PAYE.
	PAYE bool `json:"paye"`
	// ExitTaxRateBps overrides the exit-tax rate for funds and ETFs (e.g. 3500).
	// 0 means use the rate in law for the tax year.
	ExitTaxRateBps int64 `json:"exit_tax_rate_bps,omitempty"`
	// DividendWithholding records, per institution, who withheld tax on its
	// foreign dividends before paying them: a country code with a treaty rate
	// in the jurisdiction's tables (e.g. "US"), "none", or absent for unknown.
	DividendWithholding map[string]string `json:"dividend_withholding,omitempty"`
	// DividendWithholdingFrom holds later changes to DividendWithholding:
	// institution -> first tax year -> answer ("unknown" for not sure).
	DividendWithholdingFrom map[string]map[int]string `json:"dividend_withholding_from,omitempty"`
	// Model configures optional model calls (AGENTS.md #8). Off unless Enabled.
	Model ModelSettings `json:"model"`
	// FX records the ECB reference-rate file in use, kept as a blob by its
	// SHA-256 (AGENTS.md #8: fetched only when the person asks).
	FX FXSettings `json:"fx,omitempty"`
	// HiddenWarnings are warning IDs (or kinds, "kind.*") the person hid from
	// the Checklist. Display only: reports keep every warning.
	HiddenWarnings []string `json:"hidden_warnings,omitempty"`
	// DoneWarnings are warnings the person checked off: ID -> fingerprint of
	// the text they checked. Display only.
	DoneWarnings map[string]string `json:"done_warnings,omitempty"`
	// LivePrices allows fetching current crypto prices when the person asks
	// (AGENTS.md #8). For display only; off unless set.
	LivePrices bool `json:"live_prices,omitempty"`
	// IncomeYears holds pay and tax rate for years that differ from the usual.
	IncomeYears map[int]YearIncome `json:"income_years,omitempty"`
	// LiveSharePrices allows the same for shares; it reveals which shares are held.
	LiveSharePrices bool `json:"live_share_prices,omitempty"`
	// ManualPrices are current prices the person typed in for holdings, in
	// euro per unit. For display only, and before any fetched price.
	ManualPrices map[string]string `json:"manual_prices,omitempty"`
	// RewardsIncome is the person's decision on crypto rewards (staking):
	// yes counts their value as other income when received; no or unknown
	// counts none. Revenue's guidance is silent, so it is theirs to make.
	RewardsIncome Tri `json:"rewards_income,omitempty"`
	// PAYEIncomeCents is the person's gross pay and pensions for the year,
	// before tax (euro cents), so USC on investment income is charged in the
	// right band. Zero means not given.
	PAYEIncomeCents int64 `json:"paye_income_cents,omitempty"`
}

// Price is a value per unit, in euro, that the person entered for an asset
// over a range of dates (inclusive). It values rewards that came with none.
type Price struct {
	ID    string `json:"id,omitempty"` // the input it came from
	Asset string `json:"asset"`
	From  string `json:"from"`
	To    string `json:"to"`
	EUR   string `json:"eur"` // decimal text, e.g. "5.53"
	Note  string `json:"note,omitempty"`
}

// Reorg is a merger, share exchange or spin-off the person resolved with
// market values on the day, which no export gives. The cost of the From
// holding is split in proportion to Retained (old shares kept, for a
// spin-off), New (the To shares received) and Cash; the cash part is a
// disposal, the rest carries over with the original dates (TCA 1997 s584).
type Reorg struct {
	ID       string       `json:"id,omitempty"`
	Date     string       `json:"date"`
	From     string       `json:"from"`
	To       string       `json:"to"`
	ToQty    int64        `json:"to_qty"` // new shares received, scaled by QtyScale
	Retained money.Amount `json:"retained"`
	New      money.Amount `json:"new"`
	Cash     money.Amount `json:"cash"`
	Note     string       `json:"note,omitempty"`
}

// FXSettings identifies the exchange-rate file trades not in euro are
// converted with.
type FXSettings struct {
	SHA256  string `json:"sha256,omitempty"`
	Source  string `json:"source,omitempty"`  // URL fetched, or the file name imported
	Fetched string `json:"fetched,omitempty"` // when, RFC 3339
	First   string `json:"first,omitempty"`   // dates covered
	Last    string `json:"last,omitempty"`
}

// ModelSettings says which model, if any, taxfold may ask for suggestions.
// Only a model on this computer can be used.
// set, which is the person's explicit opt-in naming where data goes. API keys
// are never stored: KeyEnv names the environment variable that holds one.
type ModelSettings struct {
	Enabled  bool   `json:"enabled"`
	Provider string `json:"provider,omitempty"` // "openai": any OpenAI-compatible server
	Endpoint string `json:"endpoint,omitempty"` // base URL; empty means the provider's local default
	Name     string `json:"name,omitempty"`     // model name, e.g. "qwen3-4b"
	KeyEnv   string `json:"key_env,omitempty"`
	// SortName is a decision model on this computer used to suggest kinds for
	// unclassified records. Empty means Name does that too.
	SortName string `json:"sort_name,omitempty"`
	// ReadName is what reads scanned statement pages: "pleias" for the built-in
	// OCR reader. Empty means the model called Name, which must see images.
	ReadName string `json:"read_name,omitempty"`
	// TextName is what reads PDF statements that have real text: "pleias" uses
	// the text directly when it reads cleanly and Pleias-OCR on the rendered
	// pages when it does not. Empty means Name.
	TextName string `json:"text_name,omitempty"`
}

// DefaultSettings returns settings with sensible, explicitly unknown values.
func DefaultSettings() Settings {
	return Settings{PAYE: true, DIRTAtSource: map[string]Tri{}}
}

// Redact hides all but the last four characters of an identifier (IBAN, PPSN, card).
func Redact(s string) string {
	var b strings.Builder
	for _, r := range s {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	clean := b.String()
	if len(clean) <= 4 {
		return strings.Repeat("*", len(clean))
	}
	return strings.Repeat("*", len(clean)-4) + clean[len(clean)-4:]
}

// WithholdingFor is the person's answer to who withheld tax on an
// institution's foreign dividends in a year: the latest change starting on
// or before that year, else the answer with no start year. Empty is unknown.
func (s Settings) WithholdingFor(institution string, year int) string {
	v, best := s.DividendWithholding[institution], 0
	for from, answer := range s.DividendWithholdingFrom[institution] {
		if from <= year && from > best {
			v, best = answer, from
		}
	}
	if v == "unknown" {
		return ""
	}
	return v
}
