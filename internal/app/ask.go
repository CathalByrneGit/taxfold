package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/llm"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/query"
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
	// Conversation is the ID returned by an earlier confirmed send.
	Conversation string `json:"conversation"`
	// Confirm is the SHA-256 of a prompt the person was shown and agreed to send.
	Confirm string `json:"confirm"`
	// OnEvent, if set, hears about each tool call as it starts and finishes.
	OnEvent func(AskEvent) `json:"-"`
}

// AskEvent is a tool call starting ("tool_call") or finishing
// ("tool_result"), for showing the person what the assistant is doing.
type AskEvent struct {
	Type     string          `json:"type"`
	ID       int             `json:"id"`
	Name     string          `json:"name,omitempty"`
	Request  json.RawMessage `json:"request,omitempty"`
	Response any             `json:"response,omitempty"`
	Error    string          `json:"error,omitempty"`
}

// AskResult is either what would be sent (NeedsConfirm) or an answer.
type AskResult struct {
	Destination
	Prompt       *assist.Prompt `json:"prompt"`
	NeedsConfirm bool           `json:"needs_confirm"`
	Conversation string         `json:"conversation,omitempty"`
	Answer       string         `json:"answer,omitempty"`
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

// conversations holds the chats a person has agreed to, in memory only, each
// tied to the model, the place it runs and the tax year agreed for.
var conversations = struct {
	sync.Mutex
	m map[string]string
}{m: map[string]string{}}

// Ask answers a question about a year's figures with the person's model. It
// only reads. Nothing is sent until the person has confirmed: once per chat
// for a model on this computer, and every message for one that is not
// (AGENTS.md #8).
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
	if in.Figure == "" {
		res.Prompt = assist.WithExplore(res.Prompt, query.Describe(), in.Year, a.now().Format(model.DateLayout))
		tools = []llm.Tool{showTool, whatIfTool}
	}
	if res.Blocked != "" {
		return res, nil
	}
	scope := fmt.Sprintf("%s|%s|%s|%t|%d", a.Dir, res.Endpoint, res.Model, res.Local, in.Year)
	conversations.Lock()
	agreed := res.Local && in.Conversation != "" && conversations.m[in.Conversation] == scope
	conversations.Unlock()
	if !agreed && in.Confirm != res.Prompt.SHA256 {
		res.NeedsConfirm = true
		return res, nil
	}
	said := []string{in.Question}
	for _, t := range history {
		said = append(said, t.Question)
	}
	var err2 error
	var got outcome
	got, err2 = a.answer(ctx, res.Prompt, tools, said, in.OnEvent)
	res.Answer, res.Card, res.WhatIf, res.WhatIfMany = got.Answer, got.Card, got.WhatIf, got.WhatIfMany
	if err2 != nil {
		return res, err2
	}
	if res.Card == nil && res.WhatIf == nil && res.WhatIfMany == nil && !strings.HasPrefix(res.Answer, "What price") {
		res.Unverified = assist.UnknownNumbers(res.Prompt, res.Answer)
	}
	if res.Local {
		res.Conversation = in.Conversation
		if !agreed {
			res.Conversation = rand.Text()
			conversations.Lock()
			conversations.m[res.Conversation] = scope
			conversations.Unlock()
		}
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
