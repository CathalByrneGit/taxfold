package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/llm"
	"github.com/CathalByrneGit/taxfold/internal/query"
)

// AskCard is a query the assistant wrote and what taxfold got by running it.
// The rows go to the person; they are not sent back to the model.
type AskCard struct {
	Title  string        `json:"title"`
	SQL    string        `json:"sql"`
	Chart  string        `json:"chart"`
	X      string        `json:"x"`
	Y      string        `json:"y"`
	Result *query.Result `json:"result"`
}

var showTool = llm.Tool{
	Name:        "show",
	Description: "Run a read-only SQLite query over the person's payments and trades and show them the result as a table or chart.",
	Parameters: json.RawMessage(`{"type":"object","properties":{
		"title":{"type":"string","description":"A short heading for the result"},
		"sql":{"type":"string","description":"One SQLite SELECT query"},
		"chart":{"type":"string","enum":["table","bar","line","donut"],"description":"How to show it. table for lists or a single number."},
		"x":{"type":"string","description":"Result column for the labels"},
		"y":{"type":"string","description":"Result column for the values"}},
		"required":["title","sql","chart"]}`),
}

// outcome is what came of a question: exactly one field is set.
type outcome struct {
	Answer     string
	Card       *AskCard
	WhatIf     *WhatIf
	WhatIfMany *WhatIfMany
}

// answer sends an agreed prompt. A tool call is run here; a query that fails
// is given back to the model once to correct. emit may be nil.
func (a *App) answer(ctx context.Context, p *assist.Prompt, tools []llm.Tool, said []string, emit func(AskEvent)) (outcome, error) {
	// Only someone watching events gets a streamed reply.
	var onText func(string)
	if emit == nil {
		emit = func(AskEvent) {}
	} else {
		onText = func(s string) { emit(AskEvent{Type: "text", Text: s}) }
	}
	id := 0
	started := func(calls ...llm.ToolCall) {
		id++
		req := make([]json.RawMessage, len(calls))
		for i, c := range calls {
			if req[i] = json.RawMessage(c.Arguments); !json.Valid(req[i]) {
				req[i], _ = json.Marshal(c.Arguments)
			}
		}
		e := AskEvent{Type: "tool_call", ID: id, Name: calls[0].Name, Request: req[0]}
		if len(req) > 1 {
			e.Request, _ = json.Marshal(req)
		}
		emit(e)
	}
	finished := func(response any, err error) {
		e := AskEvent{Type: "tool_result", ID: id, Response: response}
		if err != nil {
			e.Response, e.Error = nil, err.Error()
		}
		emit(e)
	}
	for attempt := 0; ; attempt++ {
		emit(AskEvent{Type: "prompt", Prompt: p})
		reply, err := a.callModelTools(ctx, purposeAsk, p, "", nil, tools, onText)
		if err != nil {
			return outcome{}, err
		}
		calls, ok := llm.ParseToolCalls(reply)
		if !ok {
			return outcome{Answer: strings.TrimSpace(reply)}, nil
		}
		call := calls[0]
		var sales []llm.ToolCall
		for _, c := range calls {
			if c.Name == whatIfTool.Name {
				sales = append(sales, c)
			}
		}
		if len(tools) > 0 && len(sales) > 0 {
			started(sales...)
			got, err := a.askWhatIf(sales, said)
			switch {
			case got.WhatIf != nil:
				finished(got.WhatIf, err)
			case got.WhatIfMany != nil:
				finished(got.WhatIfMany, err)
			default:
				finished(map[string]string{"not_calculated": got.Answer}, err)
			}
			return got, err
		}
		if len(tools) == 0 || call.Name != showTool.Name {
			return outcome{}, fmt.Errorf("the model tried to use %q, which it was not offered", call.Name)
		}
		started(call)
		card := &AskCard{}
		err = json.Unmarshal([]byte(call.Arguments), card)
		if err == nil {
			card.Result, err = a.Query(ctx, card.SQL)
		}
		if err == nil {
			finished(card.Result, nil)
			switch card.Chart {
			case "bar", "line", "donut":
			default:
				card.Chart = "table"
			}
			return outcome{Card: card}, nil
		}
		finished(nil, err)
		if attempt > 0 {
			return outcome{}, fmt.Errorf("the model could not write a query that runs for this. Try wording it differently, or use the Explore page. (%w)", err)
		}
		p = assist.Retry(p, card.SQL, err.Error())
	}
}
