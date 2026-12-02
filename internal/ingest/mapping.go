package ingest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// Mapping is a declarative source profile for a cash statement: which column
// holds what, written as JSON instead of Go code. A person can write one for a
// bank taxfold does not know, and a model can propose one (AI plan A3) that
// taxfold then checks. Mappings are always unverified (AGENTS.md #11).
type Mapping struct {
	// Name identifies the format: lower-case letters, digits and dashes.
	Name        string `json:"name"`
	Institution string `json:"institution"`
	// Headers are columns that must all be present for the mapping to apply.
	Headers []string `json:"headers"`
	Notes   string   `json:"notes,omitempty"`

	Date        DateSpec     `json:"date"`
	Amount      AmountSpec   `json:"amount"`
	Currency    CurrencySpec `json:"currency"`
	Description []string     `json:"description"` // joined with spaces, empty cells left out
	Account     *AccountSpec `json:"account,omitempty"`
	// Balance, if set, is the column with the account balance after each row.
	Balance string     `json:"balance,omitempty"`
	KeepIf  *Filter    `json:"keep_if,omitempty"` // rows that fail are skipped
	Kinds   []KindRule `json:"kinds,omitempty"`   // first match wins
}

// DateSpec says where the date is and how it is written.
type DateSpec struct {
	Column string `json:"column"`
	// Formats are tried in order, e.g. "DD/MM/YYYY", "YYYY-MM-DD", "D MMM YYYY".
	// Tokens: YYYY, MM, M, DD, D, MMM (Jan); separators / - . and space.
	// A trailing time ("2026-01-05 10:22") is ignored.
	Formats []string `json:"formats"`
}

// AmountSpec gives either one signed column or separate debit and credit
// columns (debits are taken as money out, whatever their sign).
type AmountSpec struct {
	Column string `json:"column,omitempty"`
	Debit  string `json:"debit,omitempty"`
	Credit string `json:"credit,omitempty"`
	// Fee, if set, is a column subtracted from the amount (as money out).
	Fee string `json:"fee,omitempty"`
	// Negate flips the sign, for exports that show money out as positive.
	Negate bool `json:"negate,omitempty"`
}

// CurrencySpec reads the currency from a column, falling back to Default
// when the column is missing or empty. At least one must be set.
type CurrencySpec struct {
	Column  string `json:"column,omitempty"`
	Default string `json:"default,omitempty"`
}

// AccountSpec keeps a column as the record's account.
type AccountSpec struct {
	Column string `json:"column"`
	// Redact keeps only the last four characters (IBANs, account numbers).
	Redact bool `json:"redact,omitempty"`
}

// Filter keeps a row only if Column equals one of Equals (ignoring case).
type Filter struct {
	Column string   `json:"column"`
	Equals []string `json:"equals"`
}

// KindRule sets a row's kind when Column contains Contains (ignoring case).
// Use it only where the export states the kind unambiguously.
type KindRule struct {
	Column   string     `json:"column"`
	Contains string     `json:"contains"`
	Kind     model.Kind `json:"kind"`
}

// ParseMapping reads and validates a mapping. Unknown fields are an error, so
// a typo cannot silently drop a setting.
func ParseMapping(b []byte) (*Mapping, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var m Mapping
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("mapping: %w", err)
	}
	if dec.More() {
		return nil, fmt.Errorf("mapping: extra data after the JSON object")
	}
	if err := m.normalise(); err != nil {
		return nil, fmt.Errorf("mapping %s: %w", m.Name, err)
	}
	return &m, nil
}

var (
	nameRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,39}$`)
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
	dateToken  = regexp.MustCompile(`YYYY|MMM|MM|M|DD|D|[/\-. ]`)
)

func lower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// normalise lower-cases column names, checks every field and compiles date
// formats. Columns the mapping depends on (date, amount) must be in Headers;
// others are optional and read as empty when absent.
func (m *Mapping) normalise() error {
	if !nameRe.MatchString(m.Name) {
		return fmt.Errorf("name must be 2-40 lower-case letters, digits or dashes, got %q", m.Name)
	}
	if Lookup(m.Name) != nil {
		return fmt.Errorf("name %q is a built-in format; choose another", m.Name)
	}
	if strings.TrimSpace(m.Institution) == "" {
		return fmt.Errorf("institution is required")
	}
	if len(m.Headers) == 0 {
		return fmt.Errorf("headers must list the columns that identify the file")
	}
	headers := map[string]bool{}
	for i, h := range m.Headers {
		m.Headers[i] = lower(h)
		if m.Headers[i] == "" {
			return fmt.Errorf("headers: empty column name")
		}
		headers[m.Headers[i]] = true
	}
	required := func(field string, col *string) error {
		*col = lower(*col)
		if *col == "" {
			return fmt.Errorf("%s is required", field)
		}
		if !headers[*col] {
			return fmt.Errorf("%s column %q must also be listed in headers", field, *col)
		}
		return nil
	}
	if err := required("date.column", &m.Date.Column); err != nil {
		return err
	}
	if len(m.Date.Formats) == 0 {
		return fmt.Errorf("date.formats needs at least one format, e.g. \"DD/MM/YYYY\"")
	}
	for _, f := range m.Date.Formats {
		if _, err := goLayout(f); err != nil {
			return err
		}
	}
	a := &m.Amount
	switch {
	case a.Column != "" && (a.Debit != "" || a.Credit != ""):
		return fmt.Errorf("amount: give either column, or debit and credit, not both")
	case a.Column != "":
		if err := required("amount.column", &a.Column); err != nil {
			return err
		}
	case a.Debit != "" || a.Credit != "":
		if err := required("amount.debit", &a.Debit); err != nil {
			return err
		}
		if err := required("amount.credit", &a.Credit); err != nil {
			return err
		}
	default:
		return fmt.Errorf("amount: give column, or debit and credit")
	}
	a.Fee = lower(a.Fee)
	m.Currency.Column = lower(m.Currency.Column)
	if m.Currency.Default != "" && !currencyRe.MatchString(m.Currency.Default) {
		return fmt.Errorf("currency.default must be an ISO 4217 code such as EUR, got %q", m.Currency.Default)
	}
	if m.Currency.Column == "" && m.Currency.Default == "" {
		return fmt.Errorf("currency: give column, default, or both")
	}
	if len(m.Description) == 0 {
		return fmt.Errorf("description needs at least one column")
	}
	for i := range m.Description {
		if m.Description[i] = lower(m.Description[i]); m.Description[i] == "" {
			return fmt.Errorf("description: empty column name")
		}
	}
	m.Balance = lower(m.Balance)
	if m.Account != nil {
		if m.Account.Column = lower(m.Account.Column); m.Account.Column == "" {
			return fmt.Errorf("account.column is required when account is given")
		}
	}
	if m.KeepIf != nil {
		if m.KeepIf.Column = lower(m.KeepIf.Column); m.KeepIf.Column == "" || len(m.KeepIf.Equals) == 0 {
			return fmt.Errorf("keep_if needs a column and at least one value in equals")
		}
	}
	for i := range m.Kinds {
		k := &m.Kinds[i]
		k.Column, k.Contains = lower(k.Column), strings.TrimSpace(k.Contains)
		if k.Column == "" || k.Contains == "" {
			return fmt.Errorf("kinds[%d]: column and contains are required", i)
		}
		if _, err := model.ParseKind(string(k.Kind)); err != nil {
			return fmt.Errorf("kinds[%d]: %w", i, err)
		}
	}
	return nil
}

// goLayout turns "DD/MM/YYYY" into a Go time layout.
func goLayout(f string) (string, error) {
	tokens := dateToken.FindAllString(f, -1)
	if strings.Join(tokens, "") != f || f == "" {
		return "", fmt.Errorf("date format %q: use YYYY, MM, M, DD, D, MMM and / - . or space", f)
	}
	repl := map[string]string{"YYYY": "2006", "MMM": "Jan", "MM": "01", "M": "1", "DD": "02", "D": "2"}
	var b strings.Builder
	var seen []string
	for _, t := range tokens {
		if g, ok := repl[t]; ok {
			b.WriteString(g)
			seen = append(seen, t[:1])
			continue
		}
		b.WriteString(t)
	}
	sort.Strings(seen)
	if strings.Join(seen, "") != "DMY" {
		return "", fmt.Errorf("date format %q needs exactly one day, one month and one year", f)
	}
	return b.String(), nil
}

// Columns lists every column the mapping reads, required or optional.
func (m *Mapping) Columns() []string {
	cols := append([]string{m.Date.Column, m.Amount.Column, m.Amount.Debit, m.Amount.Credit, m.Amount.Fee, m.Currency.Column, m.Balance}, m.Description...)
	if m.Account != nil {
		cols = append(cols, m.Account.Column)
	}
	if m.KeepIf != nil {
		cols = append(cols, m.KeepIf.Column)
	}
	for _, k := range m.Kinds {
		cols = append(cols, k.Column)
	}
	seen := map[string]bool{}
	out := []string{}
	for _, c := range cols {
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// Profile compiles the mapping into a source profile.
func (m *Mapping) Profile() *Profile {
	layouts := make([]string, len(m.Date.Formats))
	for i, f := range m.Date.Formats {
		layouts[i], _ = goLayout(f) // validated in normalise
	}
	return &Profile{
		Name: m.Name, Institution: m.Institution, Headers: append([]string{}, m.Headers...),
		Notes: m.Notes, Custom: true, reads: m.Columns(),
		Record: func(r row) (*draft, error) {
			if f := m.KeepIf; f != nil {
				keep := false
				for _, v := range f.Equals {
					keep = keep || strings.EqualFold(r.get(f.Column), strings.TrimSpace(v))
				}
				if !keep {
					return nil, nil
				}
			}
			cur := m.Currency.Default
			if m.Currency.Column != "" {
				if c := strings.ToUpper(r.get(m.Currency.Column)); c != "" {
					cur = c
				}
			}
			if cur == "" {
				return nil, fmt.Errorf("no currency in column %q and no default", m.Currency.Column)
			}
			var amt money.Amount
			var err error
			if m.Amount.Column != "" {
				amt, err = parseAmount(r.get(m.Amount.Column), cur)
			} else {
				amt, err = debitCredit(r.get(m.Amount.Debit), r.get(m.Amount.Credit), cur)
			}
			if err != nil {
				return nil, err
			}
			if m.Amount.Negate {
				amt.Minor = -amt.Minor
			}
			if m.Amount.Fee != "" {
				fee, err := optionalAmount(r.get(m.Amount.Fee), cur)
				if err != nil {
					return nil, fmt.Errorf("fee: %w", err)
				}
				if fee.Minor < 0 {
					fee.Minor = -fee.Minor
				}
				if amt, err = amt.Sub(fee); err != nil {
					return nil, err
				}
			}
			date, err := parseDate(r.get(m.Date.Column), layouts...)
			if err != nil {
				return nil, err
			}
			parts := make([]string, len(m.Description))
			for i, c := range m.Description {
				parts[i] = r.get(c)
			}
			d := &draft{Date: date, Amount: amt, Description: join(parts...)}
			if m.Balance != "" {
				if d.Balance, err = optionalBalance(r, m.Balance, cur); err != nil {
					return nil, err
				}
			}
			if m.Account != nil {
				d.Account = r.get(m.Account.Column)
				if m.Account.Redact && d.Account != "" {
					d.Account = model.Redact(d.Account)
				}
			}
			for _, k := range m.Kinds {
				if strings.Contains(strings.ToLower(r.get(k.Column)), strings.ToLower(k.Contains)) {
					d.Kind = k.Kind
					break
				}
			}
			return d, nil
		},
	}
}

// Signature identifies a file layout by its set of column names, so a saved
// mapping is chosen again for files with the same columns in any order.
func Signature(header []string) string {
	cols := make([]string, 0, len(header))
	for _, h := range header {
		if h = lower(h); h != "" {
			cols = append(cols, h)
		}
	}
	sort.Strings(cols)
	sum := sha256.Sum256([]byte(strings.Join(cols, "\x1f")))
	return hex.EncodeToString(sum[:])
}

// Header reads only the header row of a file, lower-cased.
func Header(data []byte) ([]string, error) {
	h, _, _, err := readTable(data)
	return h, err
}

// Sample returns a file's header (lower-cased) and up to n data rows, for
// showing a file's shape without reading it with any profile.
func Sample(data []byte, n int) ([]string, [][]string, error) {
	h, rows, _, err := readTable(data)
	if err != nil {
		return nil, nil, err
	}
	if len(rows) > n {
		rows = rows[:n]
	}
	return h, rows, nil
}
