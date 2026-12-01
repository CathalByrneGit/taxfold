package assist

import (
	"fmt"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

func TestKindsPrompt(t *testing.T) {
	var recs []model.Record
	for i := 0; i < MaxKindRecords+5; i++ {
		recs = append(recs, model.Record{ID: fmt.Sprintf("r%d", i), Date: "2026-02-01", Institution: "Bank",
			Amount: money.New(-1250, "EUR"), Description: "TRANSFER TO IE29AIBK93115212345678"})
	}
	p, ids, err := KindsPrompt(recs)
	if err != nil {
		t.Fatal(err)
	}
	if p.Rows != MaxKindRecords || len(ids) != MaxKindRecords || ids[0] != "r0" {
		t.Fatalf("rows %d ids %d", p.Rows, len(ids))
	}
	if strings.Contains(p.User, "IE29AIBK") || p.Redacted != MaxKindRecords || !strings.Contains(p.User, "EUR -12.50") {
		t.Fatalf("user prompt:\n%s", p.User)
	}
	for _, k := range model.Kinds {
		if k != model.KindUnknown && !strings.Contains(p.System, "- "+string(k)+":") {
			t.Errorf("system prompt does not explain %s", k)
		}
	}
	if _, _, err := KindsPrompt(nil); err == nil {
		t.Error("no records must be an error")
	}
}

func TestParseKinds(t *testing.T) {
	sent := []string{"a", "b", "c", "d"}
	reply := `{"suggestions": [
		{"id": "a", "kind": "fee", "reason": "monthly account fee"},
		{"id": "b", "kind": "unknown", "reason": "unclear"},
		{"id": "c", "kind": "salaryish", "reason": "?"},
		{"id": "z", "kind": "fee", "reason": "made up id"},
		{"id": "a", "kind": "spending", "reason": "again"},
		{"id": "d", "kind": "interest", "reason": "` + strings.Repeat("x", 300) + `"}]}`
	keep, unsure, dropped, err := ParseKinds(reply, sent)
	if err != nil {
		t.Fatal(err)
	}
	if len(keep) != 2 || keep[0].ID != "a" || keep[0].Kind != model.KindFee || keep[1].ID != "d" || len(keep[1].Reason) > maxReason+4 {
		t.Fatalf("keep = %+v", keep)
	}
	if unsure != 1 || len(dropped) != 3 {
		t.Fatalf("unsure %d dropped %v", unsure, dropped)
	}
	if _, _, _, err := ParseKinds(`{"suggestions": "nope"}`, sent); err == nil {
		t.Error("wrong shape must be an error")
	}
}
