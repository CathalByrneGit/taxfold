package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/assist"
)

func TestAskWhatIf(t *testing.T) {
	csv := "date,asset,side,quantity,total_eur\n2026-02-02,Apple,buy,10,1000.00\n2026-02-03,Acme One,buy,5,500.00\n2026-02-03,Acme Two,buy,5,500.00\n"
	for _, c := range []struct {
		name     string
		question string
		history  []string
		args     map[string]string
		more     []map[string]string // further holdings, in the same call
		split    bool                // the model makes one call per holding
		wantQty  int64               // units in the worked-out sale, scaled; 0 for none
		wantSaid string              // part of what the person is told instead
	}{
		{"all at a typed price", "sell all my apple at 500", nil, map[string]string{"asset": "apple", "units": "all", "price": "500"}, nil, false, 10e8, ""},
		{"half is worked out by taxfold", "sell half my apple at €500", nil, map[string]string{"asset": "Apple", "units": "50%", "price": "500"}, nil, false, 5e8, ""},
		{"a number of units", "what if I sell 3 apple at 500", nil, map[string]string{"asset": "Apple", "units": "3", "price": "500"}, nil, false, 3e8, ""},
		{"a total", "sell all apple for 5,000", nil, map[string]string{"asset": "Apple", "units": "all", "total": "5000"}, nil, false, 10e8, ""},
		{"price from an earlier message", "what about half", []string{"sell my apple at 500"}, map[string]string{"asset": "Apple", "units": "50%", "price": "500"}, nil, false, 5e8, ""},
		{"no price", "what if I sold my apple", nil, map[string]string{"asset": "Apple", "units": "all"}, nil, false, 0, "What price"},
		{"an invented price", "what if I sold my apple", nil, map[string]string{"asset": "Apple", "units": "all", "price": "231.40"}, nil, false, 0, "What price"},
		{"invented units", "what if I sold some apple at 500", nil, map[string]string{"asset": "Apple", "units": "7", "price": "500"}, nil, false, 0, "How much"},
		{"more than held", "sell 99 apple at 500", nil, map[string]string{"asset": "Apple", "units": "99", "price": "500"}, nil, false, 0, "fewer than"},
		{"ambiguous holding", "sell my acme at 500", nil, map[string]string{"asset": "acme", "units": "all", "price": "500"}, nil, false, 0, "Which one"},
		{"unknown holding", "sell my tesla at 500", nil, map[string]string{"asset": "Tesla", "units": "all", "price": "500"}, nil, false, 0, "can't find"},
		{"two holdings", "sell all my apple at 500 and all my acme one at 300", nil, map[string]string{"asset": "Apple", "units": "all", "price": "500"}, []map[string]string{{"asset": "Acme One", "units": "all", "price": "300"}}, false, 15e8, ""},
		{"two holdings in two calls", "sell all my apple at 500 and all my acme one at 300", nil, map[string]string{"asset": "Apple", "units": "all", "price": "500"}, []map[string]string{{"asset": "Acme One", "units": "all", "price": "300"}}, true, 15e8, ""},
		{"one price of two missing", "sell my apple at 500 and my acme one", nil, map[string]string{"asset": "Apple", "units": "all", "price": "500"}, []map[string]string{{"asset": "Acme One", "units": "all"}}, false, 0, "price should I use for ACME ONE"},
		{"one price reused for both", "sell my apple at 500 and my acme one", nil, map[string]string{"asset": "Apple", "units": "all", "price": "500"}, []map[string]string{{"asset": "Acme One", "units": "all", "price": "500"}}, false, 0, "price should I use for ACME ONE"},
		{"the same price typed twice", "sell my apple at 500 and my acme one at 500", nil, map[string]string{"asset": "Apple", "units": "all", "price": "500"}, []map[string]string{{"asset": "Acme One", "units": "all", "price": "500"}}, false, 15e8, ""},
		{"same holding twice", "sell my apple at 500 and my apple at 300", nil, map[string]string{"asset": "Apple", "units": "all", "price": "500"}, []map[string]string{{"asset": "Apple", "units": "all", "price": "300"}}, false, 0, "listed twice"},
	} {
		t.Run(c.name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				call := func(sales ...map[string]string) any {
					args, _ := json.Marshal(map[string]any{"sales": sales})
					return map[string]any{"function": map[string]any{"name": "whatif", "arguments": string(args)}}
				}
				all := append([]map[string]string{c.args}, c.more...)
				toolCalls := []any{call(all...)}
				if c.split {
					toolCalls = nil
					for _, s := range all {
						toolCalls = append(toolCalls, call(s))
					}
				}
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"tool_calls": toolCalls}}}})
			}))
			defer srv.Close()
			a := suggestApp(t, srv.URL, true)
			if _, err := a.Import("trades.csv", []byte(csv), ""); err != nil {
				t.Fatal(err)
			}
			before := len(a.S.Trades())
			if before != 3 {
				t.Fatalf("fixture imported %d trades", before)
			}
			in := AskInput{Year: 2026, Question: c.question}
			for _, q := range c.history {
				// An answer is not something the person typed: a price in it must not count.
				in.History = append(in.History, assist.AskTurn{Question: q, Answer: "Try 999."})
			}
			in.Preview = true
			first, err := a.Ask(context.Background(), in)
			if err != nil || first.Answer != "" {
				t.Fatalf("must confirm first: %+v %v", first, err)
			}
			in.Preview = false
			res, err := a.Ask(context.Background(), in)
			if err != nil {
				t.Fatal(err)
			}
			if calls != 1 || len(a.S.Trades()) != before {
				t.Fatalf("calls = %d, trades = %d", calls, len(a.S.Trades()))
			}
			if len(c.more) > 0 && c.wantQty != 0 {
				m := res.WhatIfMany
				if m == nil || len(m.Sales) != 2 || m.Sales[0].Qty+m.Sales[1].Qty != c.wantQty || res.WhatIf != nil {
					t.Fatalf("what-if many = %+v, answer = %q", m, res.Answer)
				}
			} else if c.wantQty != 0 {
				if res.WhatIf == nil || res.WhatIf.Qty != c.wantQty {
					t.Fatalf("what-if = %+v, answer = %q", res.WhatIf, res.Answer)
				}
			} else if res.WhatIf != nil || res.WhatIfMany != nil || !strings.Contains(res.Answer, c.wantSaid) {
				t.Fatalf("what-if = %+v, answer = %q, want %q", res.WhatIf, res.Answer, c.wantSaid)
			}
		})
	}
}

func TestFindAsset(t *testing.T) {
	a := suggestApp(t, "http://127.0.0.1:1", false)
	if _, err := a.Import("Transactions.csv", testdata(t, "degiro_transactions_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Import("coins.csv", []byte("date,asset,side,quantity,total_eur\n2025-06-10,BTC,buy,0.5,20000.00\n"), ""); err != nil {
		t.Fatal(err)
	}
	for said, want := range map[string]string{
		"example corp": "US00SYNTH001", // DEGIRO keys shares by ISIN
		"US00SYNTH001": "US00SYNTH001",
		"bitcoin":      "BTC",
		"btc":          "BTC",
	} {
		if got, problem := a.findAsset(said); got != want {
			t.Errorf("%q: got %q (%s), want %q", said, got, problem, want)
		}
	}
}

func testdata(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
