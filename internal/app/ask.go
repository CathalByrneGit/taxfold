package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/llm"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/report"
)

const (
	purposeAsk  = "ask"
	maxAskRows  = 15
	maxAskTurns = 4
)

// AskInput is one question for the assistant.
type AskInput struct {
	Year     int              `json:"year"`
	Figure   string           `json:"figure"` // a figure ID, or "" for the year as a whole
	Question string           `json:"question"`
	History  []assist.AskTurn `json:"history"`
	// Preview returns what would be sent, without sending it.
	Preview bool `json:"preview"`
	// OnEvent, if set, hears about each tool call as it starts and finishes.
	OnEvent func(AskEvent) `json:"-"`
}

// AskEvent is a prompt going to the model ("prompt"), a piece of its answer
// as it is written ("text"), or a tool call starting
// ("tool_call") or finishing ("tool_result"), for showing the person what the
// assistant is doing.
type AskEvent struct {
	Type     string          `json:"type"`
	ID       int             `json:"id"`
	Name     string          `json:"name,omitempty"`
	Request  json.RawMessage `json:"request,omitempty"`
	Response any             `json:"response,omitempty"`
	Error    string          `json:"error,omitempty"`
	Prompt   *assist.Prompt  `json:"prompt,omitempty"`
	Text     string          `json:"text,omitempty"`
}

// AskResult is an answer, or for a preview only what would be sent.
type AskResult struct {
	Destination
	Prompt *assist.Prompt `json:"prompt"`
	Answer string         `json:"answer,omitempty"`
	// Card is set instead of Answer when the assistant wrote a query.
	Card *AskCard `json:"card,omitempty"`
	// WhatIf is set instead of Answer when the assistant asked taxfold to
	// work out a sale.
	WhatIf *WhatIf `json:"whatif,omitempty"`
	// WhatIfMany is the same for several holdings sold together.
	WhatIfMany *WhatIfMany `json:"whatif_many,omitempty"`
	// Unverified lists numbers in the answer that taxfold did not give the model.
	Unverified []string `json:"unverified"`
}

// Ask answers a question about a year's figures with the person's model. It
// only reads, and only talks to a model on this computer, so a question is
// sent without a confirmation step; Preview shows what would go (AGENTS.md #8).
func (a *App) Ask(ctx context.Context, in AskInput) (*AskResult, error) {
	in.Question = strings.TrimSpace(in.Question)
	if in.Question == "" {
		return nil, errors.New("type a question first")
	}
	if in.Year == 0 {
		in.Year = a.Years()[0]
	}
	facts, err := a.askFacts(in.Year, in.Figure)
	if err != nil {
		return nil, err
	}
	history := in.History
	if len(history) > maxAskTurns {
		history = history[len(history)-maxAskTurns:]
	}
	res := &AskResult{Destination: a.destination(), Prompt: assist.AskPrompt(facts, history, in.Question), Unverified: []string{}}
	// Questions about one figure stay with that figure's facts. Questions
	// about the year can also look through payments and trades.
	var tools []llm.Tool
	var lookup func(llm.ToolCall) (string, bool)
	if in.Figure == "" {
		res.Prompt = assist.WithExplore(res.Prompt, in.Year, a.now().Format(model.DateLayout))
		res.Prompt = assist.WithTags(res.Prompt, in.Question)
		tools = []llm.Tool{listTablesTool, describeTableTool, getFiguresTool, showTool, whatIfTool}
		lookup = a.lookup(in.Year)
	}
	if res.Blocked != "" {
		return res, nil
	}
	if in.Preview {
		return res, nil
	}
	said := []string{in.Question}
	for _, t := range history {
		said = append(said, t.Question)
	}
	var err2 error
	var got outcome
	got, err2 = a.answer(ctx, res.Prompt, tools, lookup, said, in.OnEvent)
	res.Answer, res.Card, res.WhatIf, res.WhatIfMany = got.Answer, got.Card, got.WhatIf, got.WhatIfMany
	if err2 != nil {
		return res, err2
	}
	if (res.Card == nil || res.Answer != "") && res.WhatIf == nil && res.WhatIfMany == nil && !strings.HasPrefix(res.Answer, "What price") {
		res.Unverified = assist.UnknownNumbers(res.Prompt, res.Answer, got.Seen...)
	}
	return res, nil
}

func (a *App) askFacts(year int, figure string) (assist.AskFacts, error) {
	f := assist.AskFacts{Year: year}
	if figure == "" {
		rep, err := a.Report(year)
		if err != nil {
			return f, err
		}
		for _, fig := range rep.Figures {
			f.Lines = append(f.Lines, fmt.Sprintf("%s: %s", fig.Label, fig.Amount))
		}
		for _, v := range rep.Rules {
			f.Lines = append(f.Lines, fmt.Sprintf("Rule used: %s = %s", v.Label, report.Value(v)))
		}
		for _, t := range rep.Flags {
			f.Lines = append(f.Lines, "Warning shown to the person: "+t.Message)
		}
		if len(f.Lines) == 0 {
			f.Lines = []string{"taxfold has no figures for this year."}
		}
		return f, nil
	}
	ex, err := a.Explain(year, figure)
	if err != nil {
		return f, err
	}
	f.Subject = ex.Figure.Label
	f.Lines = append(f.Lines, fmt.Sprintf("%s: %s", ex.Figure.Label, ex.Figure.Amount))
	if ex.Figure.Form != "" {
		f.Lines = append(f.Lines, "It goes on: "+ex.Figure.Form)
	}
	if ex.Figure.Note != "" {
		f.Lines = append(f.Lines, "Note: "+ex.Figure.Note)
	}
	for _, v := range ex.Rules {
		f.Lines = append(f.Lines, fmt.Sprintf("Rule used: %s = %s", v.Label, report.Value(v)))
	}
	for _, r := range ex.Records {
		row := fmt.Sprintf("%s, %s, %s, %s", r.Date, r.Institution, r.Description, r.Amount)
		if r.Withheld.Minor != 0 {
			row += fmt.Sprintf(", tax withheld %s", r.Withheld)
		}
		f.Rows = append(f.Rows, row)
	}
	for _, t := range ex.Trades {
		f.Rows = append(f.Rows, fmt.Sprintf("%s, %s %s of %s, %s", t.Date, t.Side, report.Qty(t.Qty), t.Asset, t.Total))
	}
	if len(f.Rows) > maxAskRows {
		f.MoreRows = len(f.Rows) - maxAskRows
		f.Rows = f.Rows[:maxAskRows]
	}
	return f, nil
}

// KeepModelLoaded leaves a llama.cpp that taxfold started running for idle
// after each call, so a chat does not reload the model for every message.
func KeepModelLoaded(idle time.Duration) { llm.KeepLoaded(idle) }

// StopModel stops any llama.cpp that taxfold started.
func StopModel() { llm.StopManaged() }
