package app

import (
	"context"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestAskSendsUnlessPreviewing(t *testing.T) {
	f := newFakeModel(t)
	f.reply = "That is 12.34 euro, or 98765 next year."
	a := suggestApp(t, f.srv.URL, true)
	csv := "date,description,amount,currency,institution\n2026-03-02,Interest from IE29 AIBK 9311 5212 3456 78,12.34,EUR,Example Bank\n"
	if _, err := a.Import("bank.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	ask := func(preview bool) *AskResult {
		t.Helper()
		res, err := a.Ask(context.Background(), AskInput{Year: 2026, Question: "What is this?", Preview: preview})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := ask(true); res.Prompt == nil || res.Answer != "" || len(f.requests) != 0 || len(a.S.ModelCalls()) != 0 {
		t.Fatalf("a preview must not send anything: %+v", res)
	}
	sent := ask(false)
	if sent.Answer == "" || len(f.requests) != 1 {
		t.Fatalf("a question to a local model goes straight away: %+v", sent)
	}
	if !strings.Contains(strings.Join(sent.Unverified, " "), "98765") {
		t.Fatalf("a number taxfold never gave must be flagged: %v", sent.Unverified)
	}
	calls := a.S.ModelCalls()
	if len(calls) != 1 || calls[0].Purpose != "ask" {
		t.Fatalf("every send is logged: %+v", calls)
	}

	// A model that is not on this computer is refused outright.
	if err := a.SetModel(model.ModelSettings{Enabled: true, Name: "m", Endpoint: "https://api.example.invalid"}); err != nil {
		t.Fatal(err)
	}
	if res := ask(false); res.Blocked == "" || len(f.requests) != 1 {
		t.Fatalf("remote must be blocked: %+v", res)
	}
}

func TestAskRedactsRows(t *testing.T) {
	a := suggestApp(t, "http://127.0.0.1:1", true)
	csv := "date,description,amount,currency,institution\n2026-03-02,Deposit interest IE29 AIBK 9311 5212 3456 78,12.34,EUR,Example Bank\n"
	if _, err := a.Import("bank.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	rep, err := a.Report(2026)
	if err != nil {
		t.Fatal(err)
	}
	for _, fig := range rep.Figures {
		res, err := a.Ask(context.Background(), AskInput{Year: 2026, Figure: fig.ID, Question: "why", Preview: true})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(res.Prompt.User, "9311 5212") {
			t.Fatalf("IBAN reached the prompt:\n%s", res.Prompt.User)
		}
	}
}
