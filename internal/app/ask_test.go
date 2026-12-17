package app

import (
	"context"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestAskOncePerConversation(t *testing.T) {
	f := newFakeModel(t)
	f.reply = "That is 12.34 euro, or 98765 next year."
	a := suggestApp(t, f.srv.URL, true)
	csv := "date,description,amount,currency,institution\n2026-03-02,Interest from IE29 AIBK 9311 5212 3456 78,12.34,EUR,Example Bank\n"
	if _, err := a.Import("bank.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	ask := func(in AskInput) *AskResult {
		t.Helper()
		in.Year, in.Question = 2026, "What is this?"
		res, err := a.Ask(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	first := ask(AskInput{})
	if !first.NeedsConfirm || len(f.requests) != 0 {
		t.Fatalf("the first message must be shown before it is sent: %+v", first)
	}
	if res := ask(AskInput{Conversation: "made-up"}); !res.NeedsConfirm || len(f.requests) != 0 {
		t.Fatal("an unknown conversation ID must not count as agreement")
	}
	sent := ask(AskInput{Confirm: first.Prompt.SHA256})
	if sent.NeedsConfirm || sent.Conversation == "" || len(f.requests) != 1 {
		t.Fatalf("confirmed send: %+v", sent)
	}
	if !strings.Contains(strings.Join(sent.Unverified, " "), "98765") {
		t.Fatalf("a number taxfold never gave must be flagged: %v", sent.Unverified)
	}
	if res := ask(AskInput{Conversation: sent.Conversation}); res.NeedsConfirm || len(f.requests) != 2 {
		t.Fatal("later messages in an agreed local chat send straight away")
	}
	calls := a.S.ModelCalls()
	if len(calls) != 2 || calls[0].Purpose != "ask" {
		t.Fatalf("every send is logged: %+v", calls)
	}

	// Agreement to a local model does not carry over to a cloud one, and a
	// cloud one is confirmed every time.
	if err := a.SetModel(model.ModelSettings{Enabled: true, Name: "m", Endpoint: "https://api.example.invalid", CloudProvider: "Example AI"}); err != nil {
		t.Fatal(err)
	}
	if res := ask(AskInput{Conversation: sent.Conversation}); !res.NeedsConfirm || res.Local {
		t.Fatalf("cloud must ask: %+v", res)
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
		res, err := a.Ask(context.Background(), AskInput{Year: 2026, Figure: fig.ID, Question: "why"})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(res.Prompt.User, "9311 5212") {
			t.Fatalf("IBAN reached the prompt:\n%s", res.Prompt.User)
		}
	}
}
