package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/CathalByrneGit/taxfold/internal/app"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"github.com/CathalByrneGit/taxfold/internal/query"
	"go.kenn.io/kit/tui/termtext"
)

func cmdQuery(out io.Writer, a *app.App, c common, sql string) error {
	if strings.TrimSpace(sql) == "" {
		return errors.New("usage: taxfold query 'SELECT ...'\n\n" + query.Describe())
	}
	res, err := a.Query(context.Background(), sql)
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(out, res)
	}
	printResult(out, res)
	return nil
}

func printResult(out io.Writer, res *query.Result) {
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, strings.Join(res.Columns, "\t"))
	for _, row := range res.Rows {
		cells := make([]string, len(row))
		for i, v := range row {
			switch x := v.(type) {
			case nil:
			case int64:
				if strings.HasSuffix(res.Columns[i], "_cents") {
					cells[i] = money.Amount{Minor: x, Currency: "EUR"}.String()
				} else {
					cells[i] = fmt.Sprint(x)
				}
			default:
				cells[i] = termtext.SanitizeLine(fmt.Sprint(x))
			}
		}
		fmt.Fprintln(tw, strings.Join(cells, "\t"))
	}
	tw.Flush()
	if res.Truncated {
		fmt.Fprintf(out, "(first %d rows)\n", query.MaxRows)
	}
}
