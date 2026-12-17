package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/llm"
	"github.com/CathalByrneGit/taxfold/internal/model"
)

// purposeSuggestKinds labels kind suggestions in the evidence log.
const purposeSuggestKinds = "suggest_kinds"

// KindRun is a request for kind suggestions, before and after sending. Every
// usable suggestion goes into the review queue only (AGENTS.md #6, #8).
type KindRun struct {
	Year int `json:"year"`
	Destination
	Unknown int            `json:"unknown"` // unclassified, unqueued records in the year
	Prompt  *assist.Prompt `json:"prompt"`  // at most assist.MaxKindRecords of them

	Sent    bool                    `json:"sent"`
	Queued  []assist.KindSuggestion `json:"queued"`
	Kept    []string                `json:"kept"`    // records where the person's own queued change was kept
	Unsure  int                     `json:"unsure"`  // the model said unknown
	Dropped []string                `json:"dropped"` // unusable suggestions and why
	Invalid string                  `json:"invalid,omitempty"`
	Reply   string                  `json:"reply,omitempty"` // raw reply, only when unusable

	ids  []string       // the records the prompt includes
	sort []model.Record // the records for a decision model, if one is set
}

// kindCandidates are a year's unknown records that nobody has queued a change
// for, oldest first.
func (a *App) kindCandidates(year int) []model.Record {
	queued := map[string]bool{}
	for _, e := range a.S.Queue() {
		queued[e.RecordID] = true
	}
	out := []model.Record{}
	for _, r := range a.RecordsIn(year, model.KindUnknown) {
		// Cash from a merger is settled by entering the reorganisation, not by
		// a guess at its kind, so it is not offered to the model.
		if !queued[r.ID] && !strings.Contains(r.Description, ingest.CashForShares) {
			out = append(out, r)
		}
	}
	return out
}

// PrepareKindSuggestions shows what asking a model for kinds would send, and
// where, without sending anything.
func (a *App) PrepareKindSuggestions(year int) (*KindRun, error) {
	cands := a.kindCandidates(year)
	if len(cands) == 0 {
		if n := a.mergerCashCount(year); n > 0 {
			return nil, fmt.Errorf("the only unclassified records in %d are %d merger payment(s), which a model cannot settle: enter the reorganisation on the Values page", year, n)
		}
		return nil, fmt.Errorf("no unclassified records in %d that are not already queued", year)
	}
	if a.S.Settings().Model.SortName != "" {
		return a.prepareSort(year, cands), nil
	}
	p, ids, err := assist.KindsPrompt(cands)
	if err != nil {
		return nil, err
	}
	return &KindRun{Year: year, Destination: a.destination(), Unknown: len(cands), Prompt: p,
		Queued: []assist.KindSuggestion{}, Kept: []string{}, Dropped: []string{}, ids: ids}, nil
}

// SendKindSuggestions sends the prompt PrepareKindSuggestions shows, records
// the call, and queues each usable suggestion as "llm:<model>" with its
// reason. Nothing is applied; a change the person queued is never replaced.
func (a *App) SendKindSuggestions(ctx context.Context, year int) (*KindRun, error) {
	run, err := a.PrepareKindSuggestions(year)
	if err != nil {
		return nil, err
	}
	if run.sort != nil {
		return a.sendSort(ctx, run)
	}
	reply, err := a.callModel(ctx, purposeSuggestKinds, run.Prompt, "", nil)
	if err != nil {
		run.Sent = !errors.Is(err, errNotSent)
		return run, err
	}
	run.Sent = true
	obj, err := llm.ExtractJSON(reply)
	if err != nil {
		run.Invalid, run.Reply = err.Error(), truncate(reply, maxReplyShown)
		return run, nil
	}
	keep, unsure, dropped, err := assist.ParseKinds(obj, run.ids)
	if err != nil {
		run.Invalid, run.Reply = err.Error(), truncate(reply, maxReplyShown)
		return run, nil
	}
	run.Unsure, run.Dropped = unsure, dropped
	by := "llm:" + run.Model
	for _, s := range keep {
		ok, err := a.S.SuggestEdit(s.ID, s.Kind, by, s.Reason)
		if err != nil {
			run.Dropped = append(run.Dropped, fmt.Sprintf("%s: %v", s.ID, err))
			continue
		}
		if !ok {
			run.Kept = append(run.Kept, s.ID)
			continue
		}
		run.Queued = append(run.Queued, s)
	}
	return run, nil
}
