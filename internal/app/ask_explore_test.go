package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAskRunsTheModelsQuery(t *testing.T) {
	call := func(sql string) string {
		args, _ := json.Marshal(map[string]string{"title": "Interest", "sql": sql, "chart": "bar"})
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
