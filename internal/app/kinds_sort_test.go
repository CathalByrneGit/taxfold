package app

import (
	"context"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/llm"
	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestSortWithDecisionModel(t *testing.T) {
	oldDecide, oldFound := decide, decisionModelFound
	defer func() { decide, decisionModelFound = oldDecide, oldFound }()
	decisionModelFound = func(string) bool { return true }
	var asked []llm.Choice
	decide = func(_ context.Context, _ string, qs []llm.Choice) ([]llm.Picked, error) {
		asked = qs
		return []llm.Picked{{Option: "other_income", Probability: 0.82}, {Option: "unknown", Probability: 0.6}}, nil
	}
	a := suggestApp(t, "", true)
	set := a.S.Settings()
	set.Model.SortName = "Kev-4B"
	if err := a.S.UpdateSettings(set); err != nil {
		t.Fatal(err)
	}
	csv := "date,description,amount,currency,institution\n2026-03-02,AIRBNB PAYMENTS,842.00,EUR,AIB\n2026-03-03,MOBI PYMT,260.00,EUR,AIB\n2026-03-04,DEPOSIT INTEREST,5.00,EUR,AIB\n2026-03-05,TESCO,-20.00,EUR,AIB\n"
	if _, err := a.Import("bank.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	prep, err := a.PrepareKindSuggestions(2026)
	if err != nil || prep.Blocked != "" || prep.Unknown != 2 || asked != nil {
		t.Fatalf("only what the rules left unknown, and nothing sent yet: %+v, %v", prep, err)
	}
	run, err := a.SendKindSuggestions(context.Background(), 2026)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Queued) != 1 || run.Queued[0].Kind != model.KindOtherIncome || run.Queued[0].Reason != "82% sure" || run.Unsure != 1 {
		t.Fatalf("run = %+v", run)
	}
	if _, ok := asked[0].Options["spending"]; ok {
		t.Fatal("money coming in must not be offered as spending")
	}
	if q := a.S.Queue(); len(q) != 1 {
		t.Fatalf("unknown must queue nothing: %+v", q)
	}
}

func TestSortOptions(t *testing.T) {
	in, out := assist.SortOptions(100), assist.SortOptions(-100)
	for _, k := range []string{"spending", "fee"} {
		if _, ok := in[k]; ok {
			t.Errorf("money in offered %s", k)
		}
	}
	for _, k := range []string{"salary", "interest", "dividend_foreign", "refund"} {
		if _, ok := out[k]; ok {
			t.Errorf("money out offered %s", k)
		}
	}
	for _, m := range []map[string]string{in, out} {
		for _, k := range []string{"transfer", "unknown"} {
			if _, ok := m[k]; !ok {
				t.Errorf("%s must always be offered", k)
			}
		}
	}
}
