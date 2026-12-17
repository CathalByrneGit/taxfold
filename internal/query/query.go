// Package query runs a person's or a model's SELECT over their payments and
// trades. Every query gets its own in-memory database holding only a redacted
// copy of those rows, so nothing it does can reach taxfold.db or any file.
package query

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
  asset TEXT          the company, fund or coin
  side TEXT           buy, sell, split, action, close, reward or rename
  asset_class TEXT    share, crypto or fund
  quantity REAL
  total_cents INTEGER paid for a buy, received for a sale
  currency TEXT`

// Describe is Schema with the payment kinds filled in.
func Describe() string {
	kinds := make([]string, len(model.Kinds))
	for i, k := range model.Kinds {
		kinds[i] = string(k)
	}
	return fmt.Sprintf(Schema, strings.Join(kinds, ", "))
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
func Run(ctx context.Context, records []model.Record, trades []model.Trade, redact func(string) string, stmt string) (*Result, error) {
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
	if err := load(ctx, conn, records, trades, redact); err != nil {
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

func load(ctx context.Context, conn *sql.Conn, records []model.Record, trades []model.Trade, redact func(string) string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		CREATE TABLE payments (id TEXT, date TEXT, year INTEGER, month TEXT, institution TEXT, kind TEXT,
			description TEXT, amount_cents INTEGER, tax_withheld_cents INTEGER, currency TEXT);
		CREATE TABLE trades (id TEXT, date TEXT, year INTEGER, month TEXT, asset TEXT, side TEXT,
			asset_class TEXT, quantity REAL, total_cents INTEGER, currency TEXT);`); err != nil {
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
	t, err := tx.PrepareContext(ctx, "INSERT INTO trades VALUES (?,?,?,?,?,?,?,?,?,?)")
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
		if _, err := t.ExecContext(ctx, x.ID, x.Date, x.Year(), month(x.Date), redact(x.Asset), string(x.Side),
			string(class), float64(x.Qty)/model.QtyScale, x.Total.Minor, string(x.Total.Currency)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
