package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestSuggestKinds(t *testing.T) {
	f := newFakeModel(t)
	a := suggestApp(t, f.srv.URL, true)
	importFixtures(t, a)
	unknown := a.RecordsIn(2026, model.KindUnknown)
	if len(unknown) < 2 {
		t.Fatalf("fixtures have %d unknown records", len(unknown))
	}
	// The person already queued a change for one unknown record: it is not sent.
	mine := unknown[0]
	if err := a.QueueKind(mine.ID, "transfer"); err != nil {
		t.Fatal(err)
	}
	target := unknown[1]

	run, err := a.PrepareKindSuggestions(2026)
	if err != nil || run.Blocked != "" || run.Unknown != len(unknown)-1 || len(f.requests) != 0 {
		t.Fatalf("prepare: %+v, %v", run, err)
	}
	if strings.Contains(run.Prompt.User, mine.ID) || !strings.Contains(run.Prompt.User, target.ID) {
		t.Fatal("the prompt must hold only unqueued unknown records")
	}

	reply, _ := json.Marshal(map[string]any{"suggestions": []map[string]string{
		{"id": target.ID, "kind": "other_income", "reason": "payment from a person"},
		{"id": mine.ID, "kind": "fee", "reason": "not sent, must be ignored"},
		{"id": "made-up", "kind": "fee", "reason": "x"},
	}})
	f.reply = "```json\n" + string(reply) + "\n```"
	run, err = a.SendKindSuggestions(context.Background(), 2026)
	if err != nil {
		t.Fatal(err)
	}
	if !run.Sent || len(run.Queued) != 1 || run.Queued[0].ID != target.ID || len(run.Dropped) != 2 {
		t.Fatalf("run = %+v", run)
	}
	q := a.S.Queue()
	var got, kept bool
	for _, e := range q {
		if e.RecordID == target.ID {
			got = e.To == model.KindOtherIncome && e.By == "llm:fake-model" && e.Reason == "payment from a person"
		}
		if e.RecordID == mine.ID {
			kept = e.To == model.KindTransfer && e.By == ""
		}
	}
	if !got || !kept {
		t.Fatalf("queue = %+v", q)
	}
	if r, _ := a.S.Record(target.ID); r.Kind != model.KindUnknown {
		t.Fatal("a suggestion must not change the record until the person applies it")
	}
	calls := a.S.ModelCalls()
	if len(calls) != 1 || calls[0].Purpose != "suggest_kinds" || calls[0].PromptSHA256 != run.Prompt.SHA256 {
		t.Fatalf("evidence = %+v", calls)
	}

	if _, err := a.S.ApplyQueue(); err != nil {
		t.Fatal(err)
	}
	r, _ := a.S.Record(target.ID)
	var fromModel bool
	for _, e := range a.S.History() {
		fromModel = fromModel || (e.RecordID == target.ID && e.By == "llm:fake-model" && e.Reason != "")
	}
	if r.Kind != model.KindOtherIncome || r.KindBy != "user" || !fromModel {
		t.Fatalf("after apply: %+v history %+v", r, a.S.History())
	}
}

func TestSuggestKindsUnusableAndBlocked(t *testing.T) {
	f := newFakeModel(t)
	a := suggestApp(t, f.srv.URL, true)
	importFixtures(t, a)
	f.reply = "I think they are all spending."
	run, err := a.SendKindSuggestions(context.Background(), 2026)
	if err != nil || run.Invalid == "" || run.Reply == "" || len(a.S.Queue()) != 0 {
		t.Fatalf("unusable reply: %+v, %v", run, err)
	}
	f.reply = `{"suggestions": [{"id": "x", "kind": "unknown"}]}`
	if run, _ = a.SendKindSuggestions(context.Background(), 2026); len(run.Queued) != 0 {
		t.Fatal("nothing usable must queue nothing")
	}

	off := suggestApp(t, f.srv.URL, false)
	importFixtures(t, off)
	before := len(f.requests)
	if _, err := off.SendKindSuggestions(context.Background(), 2026); err == nil || !strings.Contains(err.Error(), "not sent") {
		t.Fatalf("off: %v", err)
	}
	if len(f.requests) != before || len(off.S.ModelCalls()) != 0 {
		t.Fatal("blocked: nothing sent or logged")
	}
	if _, err := off.PrepareKindSuggestions(2019); err == nil {
		t.Fatal("a year with no unknown records has nothing to send")
	}
}
