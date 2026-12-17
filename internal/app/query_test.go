package app

import (
	"context"
	"strings"
	"testing"
)

func TestQueryReadsARedactedCopy(t *testing.T) {
	a := suggestApp(t, "http://127.0.0.1:1", false)
	csv := "date,description,amount,currency,institution\n2026-03-02,Interest from IE29 AIBK 9311 5212 3456 78,12.34,EUR,Example Bank\n"
	if _, err := a.Import("bank.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	res, err := a.Query(context.Background(), "SELECT description, amount_cents FROM payments")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 1 || res.Rows[0][1] != int64(1234) {
		t.Fatalf("got %+v", res)
	}
	if strings.Contains(res.Rows[0][0].(string), "9311 5212") {
		t.Fatalf("IBAN was not redacted: %v", res.Rows[0][0])
	}
}
