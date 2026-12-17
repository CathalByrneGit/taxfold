package query

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

func run(t *testing.T, stmt string) (*Result, error) {
	t.Helper()
	recs := []model.Record{
		{ID: "a-1", Date: "2026-02-10", Institution: "Example Broker", Kind: model.KindDividendForeign, Description: "Apple secret", Amount: money.Amount{Minor: 4310, Currency: "EUR"}},
		{ID: "a-2", Date: "2026-03-12", Institution: "Example Bank", Kind: model.KindInterest, Description: "Interest", Amount: money.Amount{Minor: 1250, Currency: "EUR"}},
	}
	trades := []model.Trade{{ID: "t-1", Date: "2026-04-01", Asset: "ACME", Side: model.Buy, Qty: 2 * model.QtyScale, Total: money.Amount{Minor: 10000, Currency: "EUR"}},
		{ID: "t-2", Date: "2026-04-02", Asset: "IE00B4L5Y983", Side: model.Buy, Qty: model.QtyScale, Total: money.Amount{Minor: 500, Currency: "EUR"}}}
	// A redactor that, like the real one, would mask an ISIN as an IBAN.
	price, value := 12.5, int64(1250)
	holdings := []Holding{{Asset: "ACME", Class: "share", Quantity: 2, CostCents: 10000, PriceEUR: &price, ValueCents: &value, PriceSource: "Yahoo"}, {Asset: "IE00B4L5Y983", Quantity: 1}}
	redact := func(s string) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, "secret", "******"), "IE00B4L5Y983", "********Y983")
	}
	return Run(context.Background(), recs, trades, map[string]string{"IE00B4L5Y983": "iShares Core MSCI World"}, holdings, redact, stmt)
}

func TestRun(t *testing.T) {
	for _, c := range []struct {
		name, sql string
		want      [][]any
	}{
		{"sum", "SELECT sum(amount_cents) FROM payments", [][]any{{int64(5560)}}},
		{"month", "select month from payments order by date", [][]any{{"2026-02"}, {"2026-03"}}},
		{"cte", "WITH x AS (SELECT asset, quantity FROM trades) SELECT * FROM x;", [][]any{{"ACME", float64(2)}, {"IE00B4L5Y983", float64(1)}}},
		{"isin and name kept", "SELECT asset, asset_name FROM trades WHERE id = 't-2'", [][]any{{"IE00B4L5Y983", "iShares Core MSCI World"}}},
		{"redacted", "SELECT description FROM payments WHERE id = 'a-1'", [][]any{{"Apple ******"}}},
		{"holdings value and missing price", "SELECT asset, value_cents, price_source FROM holdings ORDER BY asset", [][]any{{"ACME", int64(1250), "Yahoo"}, {"IE00B4L5Y983", nil, ""}}},
		{"no rows", "SELECT id FROM payments WHERE year = 1999", [][]any{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			res, err := run(t, c.sql)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(res.Rows, c.want) {
				t.Fatalf("got %#v, want %#v", res.Rows, c.want)
			}
		})
	}
}

func TestRefused(t *testing.T) {
	for _, s := range []string{
		"", "DELETE FROM payments", "UPDATE payments SET amount_cents = 0", "DROP TABLE trades",
		"PRAGMA query_only = OFF", "SELECT 1; DELETE FROM payments",
		"WITH x AS (SELECT 1) DELETE FROM payments",
		"WITH x AS (SELECT 1) INSERT INTO payments (id) VALUES ('new')",
		"SELECT randomblob(50000000)",
	} {
		if _, err := run(t, s); err == nil {
			t.Errorf("%q was allowed", s)
		}
	}
}

func TestNoFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.db")
	for _, s := range []string{"ATTACH '" + path + "' AS x", "VACUUM INTO '" + path + "'"} {
		if _, err := run(t, s); err == nil {
			t.Errorf("%q was allowed", s)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a query created a file: %v", err)
	}
}

func TestRowLimit(t *testing.T) {
	res, err := run(t, "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n LIMIT 600) SELECT i FROM n")
	if err != nil || len(res.Rows) != MaxRows || !res.Truncated {
		t.Fatalf("rows=%v err=%v", res, err)
	}
}

func TestTimeout(t *testing.T) {
	if testing.Short() {
		t.Skip("takes as long as the limit")
	}
	_, err := run(t, "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n) SELECT count(*) FROM n")
	if err == nil || !strings.Contains(err.Error(), "took longer") {
		t.Fatalf("got %v", err)
	}
}
