package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/llm"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

// maxSortRecords is the most records one run gives a decision model. It only
// runs on this computer, at about two seconds a record on a laptop CPU.
const maxSortRecords = 150

// decide asks the decision model; tests replace it.
var decide = llm.Decide
var decisionModelFound = func(name string) bool {
	_, _, ok := llm.DecisionModel(name)
	return ok
}

func (a *App) prepareSort(year int, cands []model.Record) *KindRun {
	cfg := a.S.Settings().Model
	n := len(cands)
	if n > maxSortRecords {
		cands = cands[:maxSortRecords]
	}
	run := &KindRun{Year: year, Unknown: n, Prompt: assist.SortPrompt(cands), sort: cands,
		Destination: Destination{Provider: "openai", Model: cfg.SortName, Endpoint: llm.ManagedEndpoint, Local: true},
		Queued:      []assist.KindSuggestion{}, Kept: []string{}, Dropped: []string{}}
	switch {
	case !cfg.Enabled:
		run.Blocked = "model suggestions are off; turn them on in settings first"
	case !decisionModelFound(cfg.SortName):
		run.Blocked = fmt.Sprintf("%s or llama.cpp is not on this computer; pick another sorting model in settings", cfg.SortName)
	}
	return run
}

func (a *App) sendSort(ctx context.Context, run *KindRun) (*KindRun, error) {
	if run.Blocked != "" {
		return run, fmt.Errorf("%w: %s", errNotSent, run.Blocked)
	}
	qs := make([]llm.Choice, len(run.sort))
	for i, r := range run.sort {
		line, _ := assist.SortLine(r)
		qs[i] = llm.Choice{State: line, Instructions: assist.SortInstructions, Options: assist.SortOptions(r.Amount.Minor)}
	}
	picks, callErr := decide(ctx, run.Model, qs)
	run.Sent = true
	call := store.ModelCall{Purpose: purposeSuggestKinds, Provider: "openai", Endpoint: run.Endpoint, Model: run.Model,
		PromptSHA256: run.Prompt.SHA256, RowsSent: len(qs), Outcome: "ok"}
	if callErr != nil {
		call.Outcome = callErr.Error()
	} else {
		var b strings.Builder
		for _, p := range picks {
			b.WriteString(p.Option + "\n")
		}
		sum := sha256.Sum256([]byte(b.String()))
		call.ReplySHA256 = hex.EncodeToString(sum[:])
	}
	if err := a.S.RecordModelCall(call); err != nil {
		return run, fmt.Errorf("record model call: %w", err)
	}
	if callErr != nil {
		return run, callErr
	}
	for i, p := range picks {
		id, kind := run.sort[i].ID, model.Kind(p.Option)
		if kind == model.KindUnknown {
			run.Unsure++
			continue
		}
		s := assist.KindSuggestion{ID: id, Kind: kind, Reason: fmt.Sprintf("%.0f%% sure", p.Probability*100)}
		ok, err := a.S.SuggestEdit(id, kind, "llm:"+run.Model, s.Reason)
		switch {
		case err != nil:
			run.Dropped = append(run.Dropped, fmt.Sprintf("%s: %v", id, err))
		case !ok:
			run.Kept = append(run.Kept, id)
		default:
			run.Queued = append(run.Queued, s)
		}
	}
	return run, nil
}
