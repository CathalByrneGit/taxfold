// Package query runs a person's or a model's SELECT over their payments and
// trades. Every query gets its own in-memory database holding only a redacted
// copy of those rows, so nothing it does can reach taxfold.db or any file.
package query

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"modernc.org/sqlite"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// Schema describes the tables a query can read, for people and for prompts.
const Schema = `payments: one row per bank or broker cash movement
  id TEXT
  date TEXT           'YYYY-MM-DD'
  year INTEGER        e.g. 2026
  month TEXT          'YYYY-MM'
  institution TEXT    the bank or broker the statement came from
  kind TEXT           one of: %s
  description TEXT    the statement's text; a company's name is usually here
  amount_cents INTEGER  money in is positive, money out is negative
  tax_withheld_cents INTEGER  tax already deducted
  currency TEXT
trades: one row per purchase or sale of shares, funds or crypto
  id TEXT
  date TEXT           'YYYY-MM-DD'
  year INTEGER
  month TEXT          'YYYY-MM'
  asset TEXT          the ticker, ISIN or coin
  asset_name TEXT     the company or fund's name, when the broker's file gives one (may be empty)
  side TEXT           buy, sell, split, action, close, reward or rename
  asset_class TEXT    share, crypto or fund
  quantity REAL
  total_cents INTEGER paid for a buy, received for a sale
  currency TEXT
holdings: what the person holds today, valued at the last prices taxfold has, which are not live. price and value are NULL for a holding with no price
  asset TEXT          the ticker, ISIN or coin
  asset_name TEXT     the company or fund's name, when known (may be empty)
  asset_class TEXT    share, crypto or fund
  quantity REAL       units held
  cost_cents INTEGER  what the units cost
  price_eur REAL      euro per unit, NULL if no price
  value_cents INTEGER quantity times price, NULL if no price
  unrealised_cents INTEGER value less cost, NULL if no price
  price_source TEXT   where the price came from: yours (entered by the person), Kraken or Yahoo
  price_fetched TEXT  when a Kraken or Yahoo price was fetched, RFC 3339; empty for yours`

// Holding is one thing the person holds today. A nil price, value or
// unrealised gain is stored as NULL.
type Holding struct {
	Asset, Name, Class          string
	Quantity                    float64
	CostCents                   int64
	PriceEUR                    *float64
	ValueCents, UnrealisedCents *int64
	PriceSource, PriceFetched   string
}

// isin is the shape of an ISIN: two letters, nine letters or digits, a check
// digit. It is a public code for a security, not an account number, though a
// redactor looking for IBANs would mask it.
var isin = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{9}\d$`)

// IsISIN reports whether s is shaped like an ISIN.
func IsISIN(s string) bool { return isin.MatchString(s) }

func keepISIN(redact func(string) string, s string) string {
	if IsISIN(s) {
		return s
	}
	return redact(s)
}

// Describe is Schema with the payment kinds filled in.
func Describe() string {
	kinds := make([]string, len(model.Kinds))
	for i, k := range model.Kinds {
		kinds[i] = string(k)
	}
	return fmt.Sprintf(Schema, strings.Join(kinds, ", "))
}

// Table is one table a query can read.
type Table struct {
	Name    string
	Summary string
	Text    string // the table's line and its indented columns, as in Schema
}

// Tables lists the tables a query can read, in the order Schema gives them.
func Tables() []Table {
	var out []Table
	for _, line := range strings.Split(Describe(), "\n") {
		if strings.HasPrefix(line, " ") && len(out) > 0 {
			out[len(out)-1].Text += "\n" + line
			continue
		}
		name, summary, _ := strings.Cut(line, ": ")
		out = append(out, Table{Name: name, Summary: summary, Text: line})
	}
	return out
}

// DescribeTable returns one table's columns, or false if there is no such table.
func DescribeTable(name string) (string, bool) {
	for _, t := range Tables() {
		if strings.EqualFold(t.Name, strings.TrimSpace(name)) {
			return t.Text, true
		}
	}
	return "", false
}

const (
	// MaxRows is the most rows a query returns.
	MaxRows  = 500
	maxTime  = 5 * time.Second
	maxValue = 1 << 20
	// SQLite's limit categories (sqlite3.h).
	limitLength   = 0
	limitAttached = 7
)

// Result is what a query returned.
type Result struct {
	Columns   []string `json:"columns"`
	Rows      [][]any  `json:"rows"`
	Truncated bool     `json:"truncated"`
}

// Run executes one SELECT over a fresh copy of records and trades. redact is
// applied to every piece of free text before it is copied.
func Run(ctx context.Context, records []model.Record, trades []model.Trade, names map[string]string, holdings []Holding, redact func(string) string, stmt string) (*Result, error) {
	stmt = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(stmt), ";"))
	if strings.Contains(stmt, ";") {
		return nil, errors.New("run one query at a time, without semicolons")
	}
	first := strings.ToLower(stmt)
	if !strings.HasPrefix(first, "select") && !strings.HasPrefix(first, "with") {
		return nil, errors.New("only SELECT queries can be run here")
	}

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err := load(ctx, conn, records, trades, names, holdings, redact); err != nil {
		return nil, fmt.Errorf("prepare query data: %w", err)
	}
	// ATTACH and VACUUM INTO can open or create files; neither works with no
	// attachable databases.
	if _, err := sqlite.Limit(conn, limitAttached, 0); err != nil {
		return nil, err
	}
	if _, err := sqlite.Limit(conn, limitLength, maxValue); err != nil {
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, maxTime)
	defer cancel()
	rows, err := conn.QueryContext(ctx, stmt)
	if err != nil {
		return nil, explain(ctx, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	res := &Result{Columns: cols, Rows: [][]any{}}
	for rows.Next() {
		if len(res.Rows) == MaxRows {
			res.Truncated = true
			break
		}
		row := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range row {
			ptrs[i] = &row[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, explain(ctx, err)
		}
		for i, v := range row {
			if b, ok := v.([]byte); ok {
				row[i] = string(b)
			}
		}
		res.Rows = append(res.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, explain(ctx, err)
	}
	return res, nil
}

func explain(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("the query took longer than %s and was stopped", maxTime)
	}
	return fmt.Errorf("query: %w", err)
}

func load(ctx context.Context, conn *sql.Conn, records []model.Record, trades []model.Trade, names map[string]string, holdings []Holding, redact func(string) string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		CREATE TABLE payments (id TEXT, date TEXT, year INTEGER, month TEXT, institution TEXT, kind TEXT,
			description TEXT, amount_cents INTEGER, tax_withheld_cents INTEGER, currency TEXT);
		CREATE TABLE trades (id TEXT, date TEXT, year INTEGER, month TEXT, asset TEXT, asset_name TEXT, side TEXT,
			asset_class TEXT, quantity REAL, total_cents INTEGER, currency TEXT);
		CREATE TABLE holdings (asset TEXT, asset_name TEXT, asset_class TEXT, quantity REAL, cost_cents INTEGER,
			price_eur REAL, value_cents INTEGER, unrealised_cents INTEGER, price_source TEXT, price_fetched TEXT);`); err != nil {
		return err
	}
	month := func(date string) string { return date[:min(7, len(date))] }
	p, err := tx.PrepareContext(ctx, "INSERT INTO payments VALUES (?,?,?,?,?,?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer p.Close()
	for _, r := range records {
		if _, err := p.ExecContext(ctx, r.ID, r.Date, r.Year(), month(r.Date), redact(r.Institution), string(r.Kind),
			redact(r.Description), r.Amount.Minor, r.Withheld.Minor, string(r.Amount.Currency)); err != nil {
			return err
		}
	}
	t, err := tx.PrepareContext(ctx, "INSERT INTO trades VALUES (?,?,?,?,?,?,?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer t.Close()
	for _, x := range trades {
		class := x.Class
		if class == "" {
			class = model.ClassShare
		}
		// quantity is units held, not money, so a float is fine here.
		if _, err := t.ExecContext(ctx, x.ID, x.Date, x.Year(), month(x.Date), keepISIN(redact, x.Asset), redact(names[x.Asset]), string(x.Side),
			string(class), float64(x.Qty)/model.QtyScale, x.Total.Minor, string(x.Total.Currency)); err != nil {
			return err
		}
	}
	h, err := tx.PrepareContext(ctx, "INSERT INTO holdings VALUES (?,?,?,?,?,?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer h.Close()
	for _, x := range holdings {
		if _, err := h.ExecContext(ctx, keepISIN(redact, x.Asset), redact(x.Name), x.Class, x.Quantity, x.CostCents,
			x.PriceEUR, x.ValueCents, x.UnrealisedCents, x.PriceSource, x.PriceFetched); err != nil {
			return err
		}
	}
	return tx.Commit()
}
