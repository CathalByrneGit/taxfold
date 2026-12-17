package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/query"
)

func TestAskRunsTheModelsQuery(t *testing.T) {
	call := func(sql string) string {
		args, _ := json.Marshal(map[string]string{"title": "Interest", "sql": sql, "chart": "bar", "display": "user"})
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
			"tool_calls": []any{map[string]any{"function": map[string]any{"name": "show", "arguments": string(args)}}}}}}})
		return string(b)
	}
	for _, c := range []struct {
		name      string
		sql       []string
		wantCalls int
		wantErr   bool
	}{
		{"runs first time", []string{"SELECT sum(amount_cents) AS total_cents FROM payments"}, 1, false},
		{"corrected once", []string{"SELECT nope FROM payments", "SELECT sum(amount_cents) AS total_cents FROM payments"}, 2, false},
		{"gives up after one retry", []string{"SELECT nope FROM payments", "SELECT still_nope FROM payments"}, 2, true},
		{"a write never runs", []string{"DELETE FROM payments", "DROP TABLE payments"}, 2, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var bodies []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var raw json.RawMessage
				json.NewDecoder(r.Body).Decode(&raw)
				bodies = append(bodies, string(raw))
				w.Write([]byte(call(c.sql[min(len(bodies), len(c.sql))-1])))
			}))
			defer srv.Close()
			a := suggestApp(t, srv.URL, true)
			csv := "date,description,amount,currency,institution\n2026-03-02,Deposit interest zebra,12.34,EUR,Example Bank\n"
			if _, err := a.Import("bank.csv", []byte(csv), ""); err != nil {
				t.Fatal(err)
			}
			in := AskInput{Year: 2026, Question: "chart my interest"}
			in.Preview = true
			first, err := a.Ask(context.Background(), in)
			if err != nil || first.Answer != "" || len(bodies) != 0 {
				t.Fatalf("must confirm first: %+v %v", first, err)
			}
			in.Preview = false
			res, err := a.Ask(context.Background(), in)
			if (err != nil) != c.wantErr || len(bodies) != c.wantCalls {
				t.Fatalf("err = %v, calls = %d", err, len(bodies))
			}
			if got := len(a.S.ModelCalls()); got != c.wantCalls {
				t.Fatalf("%d calls logged, want %d", got, c.wantCalls)
			}
			if len(a.S.Records()) != 1 {
				t.Fatal("the person's records changed")
			}
			for _, b := range bodies {
				if strings.Contains(b, "zebra") {
					t.Fatalf("a payment description was sent to the model: %s", b)
				}
			}
			if !c.wantErr && (res.Card == nil || res.Card.Result.Rows[0][0] != int64(1234)) {
				t.Fatalf("card = %+v", res.Card)
			}
		})
	}
}

func TestAskLooksThingsUpItself(t *testing.T) {
	toolCall := func(name, args string) string {
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
			"tool_calls": []any{map[string]any{"function": map[string]any{"name": name, "arguments": args}}}}}}})
		return string(b)
	}
	show, _ := json.Marshal(map[string]string{"title": "Interest", "sql": "SELECT description, amount_cents FROM payments WHERE year = 2026", "chart": "line", "display": "user"})
	script := []string{
		toolCall("list_tables", `{}`),
		toolCall("describe_table", `{"table":"payments"}`),
		toolCall("show", string(show)),
	}
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw json.RawMessage
		json.NewDecoder(r.Body).Decode(&raw)
		bodies = append(bodies, string(raw))
		w.Write([]byte(script[len(bodies)-1]))
	}))
	defer srv.Close()
	a := suggestApp(t, srv.URL, true)
	csv := "date,description,amount,currency,institution\n2026-03-02,Deposit interest,12.34,EUR,Example Bank\n2026-04-02,Deposit interest,1.00,EUR,Example Bank\n"
	if _, err := a.Import("bank.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	res, err := a.Ask(context.Background(), AskInput{Year: 2026, Question: "list my interest"})
	if err != nil || len(bodies) != 3 {
		t.Fatalf("err = %v, calls = %d", err, len(bodies))
	}
	// The first request carries the question and the tools, not the data.
	for _, banned := range []string{"one row per bank", "amount_cents INTEGER", "Taxable"} {
		if strings.Contains(bodies[0], banned) {
			t.Fatalf("first prompt already holds %q: %s", banned, bodies[0])
		}
	}
	for _, want := range []string{"list_tables", "describe_table", "get_figures"} {
		if !strings.Contains(bodies[0], want) {
			t.Fatalf("tool %s not offered", want)
		}
	}
	// What a lookup returned goes back to the model.
	if !strings.Contains(bodies[1], "one row per bank") || !strings.Contains(bodies[2], "amount_cents INTEGER") {
		t.Fatalf("lookup results were not sent back:\n%s\n%s", bodies[1], bodies[2])
	}
	// A line chart over descriptions makes no sense; it falls back.
	if res.Card == nil || res.Card.Chart == "line" {
		t.Fatalf("card = %+v", res.Card)
	}
}

func TestChartFits(t *testing.T) {
	two := &query.Result{Columns: []string{"asset", "total_cents"}, Rows: [][]any{{"A", int64(1)}, {"B", int64(2)}}}
	one := &query.Result{Columns: []string{"total_cents"}, Rows: [][]any{{int64(1)}}}
	months := &query.Result{Columns: []string{"month", "total_cents"}, Rows: [][]any{{"2026-01", int64(1)}, {"2026-02", int64(2)}}}
	for _, c := range []struct {
		chart string
		r     *query.Result
		want  string
	}{
		{"", two, "table"}, {"bar", one, "table"}, {"line", two, "bar"}, {"line", months, "line"}, {"donut", two, "donut"}, {"pie", two, "table"},
	} {
		if got := chartFits(c.chart, c.r); got != c.want {
			t.Errorf("chartFits(%q) = %q, want %q", c.chart, got, c.want)
		}
	}
}

func TestAskReadsRowsBackOnlyWhenAsked(t *testing.T) {
	toolCall := func(args map[string]string) string {
		a, _ := json.Marshal(args)
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
			"tool_calls": []any{map[string]any{"function": map[string]any{"name": "show", "arguments": string(a)}}}}}}})
		return string(b)
	}
	text, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "You were paid EUR 13.34 in interest."}}}})
	for _, display := range []string{"user", "both"} {
		t.Run(display, func(t *testing.T) {
			var bodies []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var raw json.RawMessage
				json.NewDecoder(r.Body).Decode(&raw)
				bodies = append(bodies, string(raw))
				if len(bodies) == 1 {
					args := map[string]string{"title": "Interest", "sql": "SELECT sum(amount_cents) AS total_cents FROM payments WHERE year = 2026"}
					if display == "user" {
						args["display"] = display // "both" is the default: leave it out
					}
					w.Write([]byte(toolCall(args)))
					return
				}
				w.Write(text)
			}))
			defer srv.Close()
			a := suggestApp(t, srv.URL, true)
			csv := "date,description,amount,currency,institution\n2026-03-02,Deposit interest,12.34,EUR,Example Bank\n2026-04-02,Deposit interest,1.00,EUR,Example Bank\n"
			if _, err := a.Import("bank.csv", []byte(csv), ""); err != nil {
				t.Fatal(err)
			}
			res, err := a.Ask(context.Background(), AskInput{Year: 2026, Question: "how much interest?"})
			if err != nil || res.Card == nil {
				t.Fatalf("res = %+v, err = %v", res, err)
			}
			if display == "user" {
				if len(bodies) != 1 || res.Answer != "" {
					t.Fatalf("rows must stay with the person: %d calls, answer %q", len(bodies), res.Answer)
				}
				return
			}
			if len(bodies) != 2 || !strings.Contains(bodies[1], "EUR 13.34") {
				t.Fatalf("the model should read the total in euro: %v", bodies)
			}
			if res.Answer == "" || len(res.Unverified) != 0 {
				t.Fatalf("answer = %q, unverified = %v", res.Answer, res.Unverified)
			}
		})
	}
}

func TestNameMoneyColumns(t *testing.T) {
	r := &query.Result{Columns: []string{"asset", "SUM(value_cents)", "total_cents", "n"}}
	nameMoneyColumns(r)
	if got := strings.Join(r.Columns, ","); got != "asset,SUM_value_cents,total_cents,n" {
		t.Fatalf("columns = %s", got)
	}
}

func TestFallbackChart(t *testing.T) {
	two := &query.Result{Columns: []string{"holding", "value_cents"}, Rows: [][]any{{"A", int64(1)}, {"B", int64(2)}}}
	months := &query.Result{Columns: []string{"month", "total_cents"}, Rows: [][]any{{"2026-01", int64(1)}, {"2026-02", int64(2)}}}
	one := &query.Result{Columns: []string{"total_cents"}, Rows: [][]any{{int64(1)}}}
	for _, c := range []struct {
		r    *query.Result
		want string
	}{{two, "bar"}, {months, "line"}, {one, "table"}} {
		if got := fallbackChart(c.r); got != c.want {
			t.Errorf("fallbackChart = %q, want %q", got, c.want)
		}
	}
	if !wantsChart.MatchString("chart this") || wantsChart.MatchString("what is my bar tab") || wantsChart.MatchString("list my interest") {
		t.Error("wantsChart misreads the question")
	}
}

func TestAskNudgesAfterAFailedQueryAndATextReply(t *testing.T) {
	show := func(sql string) string {
		args, _ := json.Marshal(map[string]string{"title": "T", "sql": sql, "display": "user"})
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
			"tool_calls": []any{map[string]any{"function": map[string]any{"name": "show", "arguments": string(args)}}}}}}})
		return string(b)
	}
	talk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "I will try again with the trades table."}}}})
	script := []string{show("SELECT nope FROM trades"), string(talk), show("SELECT count(*) AS n FROM trades")}
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw json.RawMessage
		json.NewDecoder(r.Body).Decode(&raw)
		bodies = append(bodies, string(raw))
		w.Write([]byte(script[min(len(bodies), len(script))-1]))
	}))
	defer srv.Close()
	a := suggestApp(t, srv.URL, true)
	res, err := a.Ask(context.Background(), AskInput{Year: 2026, Question: "how many trades?"})
	if err != nil || res.Card == nil || len(bodies) != 3 {
		t.Fatalf("card = %+v, calls = %d, err = %v", res.Card, len(bodies), err)
	}
	if !strings.Contains(bodies[2], "Call show now with a corrected query") {
		t.Fatalf("the nudge was not sent: %s", bodies[2])
	}
}
