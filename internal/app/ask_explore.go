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
// is given back to the model once to correct.
func (a *App) answer(ctx context.Context, p *assist.Prompt, tools []llm.Tool, said []string) (outcome, error) {
	for attempt := 0; ; attempt++ {
		reply, err := a.callModelTools(ctx, purposeAsk, p, "", nil, tools)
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
			return a.askWhatIf(sales, said)
		}
		if len(tools) == 0 || call.Name != showTool.Name {
			return outcome{}, fmt.Errorf("the model tried to use %q, which it was not offered", call.Name)
		}
		card := &AskCard{}
		err = json.Unmarshal([]byte(call.Arguments), card)
		if err == nil {
			card.Result, err = a.Query(ctx, card.SQL)
		}
		if err == nil {
			switch card.Chart {
			case "bar", "line", "donut":
			default:
				card.Chart = "table"
			}
			return outcome{Card: card}, nil
		}
		if attempt > 0 {
			return outcome{}, fmt.Errorf("the model could not write a query that runs for this. Try wording it differently, or use the Explore page. (%w)", err)
		}
		p = assist.Retry(p, card.SQL, err.Error())
	}
}
