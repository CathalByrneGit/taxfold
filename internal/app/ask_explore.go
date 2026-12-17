package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/llm"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"github.com/CathalByrneGit/taxfold/internal/query"
)

// AskCard is a query the assistant wrote and what taxfold got by running it.
// The rows go to the person; they are not sent back to the model.
type AskCard struct {
	Title string `json:"title"`
	SQL   string `json:"sql"`
	Chart string `json:"chart"`
	// Display is "both" (the default: the model also reads the rows, to answer
	// in words) or "user" (the person sees the rows, the model does not).
	Display string        `json:"display,omitempty"`
	X       string        `json:"x"`
	Y       string        `json:"y"`
	Result  *query.Result `json:"result"`
}

var showTool = llm.Tool{
	Name:        "show",
	Description: "Run a read-only SQLite query over the person's payments and trades and show them the result as a table or chart.",
	Parameters: json.RawMessage(`{"type":"object","properties":{
		"title":{"type":"string","description":"A short heading for the result"},
		"sql":{"type":"string","description":"One SQLite SELECT query"},
		"chart":{"type":"string","enum":["table","bar","line","donut"],"description":"Optional. Leave out for a table, which is the default. Only bar, line or donut when a chart clearly helps."},
		"display":{"type":"string","enum":["user","both"],"description":"Optional. both (default): the person sees the result and you also get the rows, so you can answer in words. user: the person sees it and you do not see the rows; use it for long lists you need not comment on."},
		"x":{"type":"string","description":"Result column for the labels"},
		"y":{"type":"string","description":"Result column for the values"}},
		"required":["title","sql"]}`),
}

var listTablesTool = llm.Tool{
	Name:        "list_tables",
	Description: "List the tables of the person's data that show can query, with what each holds.",
	Parameters:  json.RawMessage(`{"type":"object","properties":{}}`),
}

var describeTableTool = llm.Tool{
	Name:        "describe_table",
	Description: "List a table's columns, their types and what they mean.",
	Parameters: json.RawMessage(`{"type":"object","properties":{
		"table":{"type":"string","description":"A table name from list_tables"}},"required":["table"]}`),
}

var getFiguresTool = llm.Tool{
	Name:        "get_figures",
	Description: "The figures taxfold has calculated for a tax year: what they owe, the rules used and any warnings. These are the only tax numbers you may quote.",
	Parameters: json.RawMessage(`{"type":"object","properties":{
		"year":{"type":"integer","description":"Tax year. Leave out for the year being discussed."}}}`),
}

// maxAskSteps is how many rounds of lookups a question may take.
const maxAskSteps = 6

// lookup answers the tools that only describe things: the tables, and the
// figures taxfold calculated. It returns false for any other tool. Nothing it
// returns is a payment or a trade.
func (a *App) lookup(year int) func(llm.ToolCall) (string, bool) {
	return func(c llm.ToolCall) (string, bool) {
		switch c.Name {
		case listTablesTool.Name:
			var b strings.Builder
			for _, t := range query.Tables() {
				fmt.Fprintf(&b, "%s: %s\n", t.Name, t.Summary)
			}
			return b.String(), true
		case describeTableTool.Name:
			var in struct{ Table string }
			json.Unmarshal([]byte(c.Arguments), &in)
			if text, ok := query.DescribeTable(in.Table); ok {
				return text, true
			}
			return fmt.Sprintf("There is no table %q. Use list_tables.", assist.RedactText(in.Table)), true
		case getFiguresTool.Name:
			var in struct{ Year int }
			json.Unmarshal([]byte(c.Arguments), &in)
			if in.Year == 0 {
				in.Year = year
			}
			f, err := a.askFacts(in.Year, "")
			if err != nil {
				return "taxfold could not work out the figures for " + strconv.Itoa(in.Year) + ": " + err.Error(), true
			}
			lines := []string{fmt.Sprintf("Tax year %d.", in.Year)}
			for _, l := range f.Lines {
				lines = append(lines, "- "+assist.RedactText(l))
			}
			return strings.Join(lines, "\n"), true
		}
		return "", false
	}
}

var notIdentifier = regexp.MustCompile(`[^A-Za-z0-9_]+`)

// nameMoneyColumns renames a column such as sum(value_cents) to
// sum_value_cents, so that it ends in _cents and is shown, and read, as money
// whatever the model called it.
func nameMoneyColumns(r *query.Result) {
	for i, c := range r.Columns {
		if strings.Contains(c, "_cents") && !strings.HasSuffix(c, "_cents") {
			r.Columns[i] = strings.Trim(notIdentifier.ReplaceAllString(c, "_"), "_")
		}
	}
}

var wantsChart = regexp.MustCompile(`(?i)\b(chart|graph|plot|pie|donut|doughnut)\b`)

// fallbackChart is for a person who asked for a chart when the model sent a
// table: a line for a trend over time, else bars, which suit any rows.
func fallbackChart(r *query.Result) string {
	if chartFits("line", r) == "line" {
		return "line"
	}
	return chartFits("bar", r)
}

// chartFits keeps a chart only where it makes sense for the rows: a trend
// needs a date or month on the x axis, and any chart needs more than one row.
func chartFits(chart string, r *query.Result) string {
	if r == nil || len(r.Rows) < 2 || len(r.Columns) < 2 {
		return "table"
	}
	switch chart {
	case "line":
		x := strings.ToLower(r.Columns[0])
		if !strings.Contains(x, "date") && !strings.Contains(x, "month") && !strings.Contains(x, "year") && !strings.Contains(x, "day") {
			return "bar"
		}
		return chart
	case "bar", "donut":
		return chart
	}
	return "table"
}

// outcome is what came of a question: exactly one field is set.
type outcome struct {
	Answer     string
	Card       *AskCard
	WhatIf     *WhatIf
	WhatIfMany *WhatIfMany
	// Seen is what lookups returned, so numbers taken from it are not flagged.
	Seen []string
}

// answer sends an agreed prompt. The model may look things up (tables,
// figures) over several rounds; each lookup is run here and its result sent
// back. A tool that shows or works something out ends the question. A query
// that fails is given back to the model once to correct. lookup and emit may
// be nil.
func (a *App) answer(ctx context.Context, p *assist.Prompt, tools []llm.Tool, lookup func(llm.ToolCall) (string, bool), said []string, emit func(AskEvent)) (outcome, error) {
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
	var steps []llm.Step
	var seen []string
	failed := 0
	nudged := false
	var shown *AskCard // a result the person can see and the model has read
	readRows := false
	emit(AskEvent{Type: "prompt", Prompt: p})
	for round := 0; round < maxAskSteps; round++ {
		reply, err := a.callModelTools(ctx, purposeAsk, p, "", nil, tools, steps, onText)
		if err != nil {
			return outcome{Seen: seen}, err
		}
		calls, ok := llm.ParseToolCalls(reply)
		if !ok {
			// A model that answers a failed query by saying what it will do,
			// instead of doing it, is asked once to call show again.
			if failed > 0 && shown == nil && !nudged && round < maxAskSteps-1 && len(tools) > 0 {
				nudged = true
				steps = append(steps, llm.Step{Say: strings.TrimSpace(reply), Nudge: "Do not describe what you will do. Call show now with a corrected query, using only the columns describe_table lists."})
				continue
			}
			return outcome{Answer: strings.TrimSpace(reply), Card: shown, Seen: seen}, nil
		}
		readRows = false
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
			got.Seen = seen
			return got, err
		}

		// Run what can be run, in the order asked. A query ends the question
		// if it works; anything else is answered and the model goes on.
		step := llm.Step{Calls: calls, Results: make([]string, len(calls))}
		var card *AskCard
		for i, c := range calls {
			if text, ok := lookupCall(lookup, c); ok {
				started(c)
				finished(map[string]string{"result": text}, nil)
				step.Results[i] = text
				seen = append(seen, text)
				continue
			}
			if len(tools) == 0 || c.Name != showTool.Name {
				return outcome{}, fmt.Errorf("the model tried to use %q, which it was not offered", c.Name)
			}
			if card != nil {
				step.Results[i] = "Only one query is run at a time. Ask again after this one."
				continue
			}
			started(c)
			next := &AskCard{}
			err := json.Unmarshal([]byte(c.Arguments), next)
			if err == nil {
				next.Result, err = a.Query(ctx, next.SQL)
			}
			if err != nil {
				finished(nil, err)
				if failed++; failed > 1 {
					return outcome{}, fmt.Errorf("the model could not write a query that runs for this. Try wording it differently, or use the Explore page. (%w)", err)
				}
				step.Results[i] = "The query failed: " + assist.RedactText(err.Error()) + "\nThe tables are:\n" + query.Describe() + "\nCall show again with a corrected query."
				continue
			}
			nameMoneyColumns(next.Result)
			finished(next.Result, nil)
			next.Chart = chartFits(next.Chart, next.Result)
			if next.Chart == "table" && len(said) > 0 && wantsChart.MatchString(said[0]) {
				next.Chart = fallbackChart(next.Result)
			}
			card = next
			if next.Display != "user" {
				text := rowsForModel(next.Result)
				step.Results[i] = text
				seen = append(seen, text)
				readRows = true
			} else {
				step.Results[i] = "Shown to the person."
			}
		}
		if card != nil && !readRows {
			return outcome{Card: card, Seen: seen}, nil
		}
		if card != nil {
			shown = card
		}
		steps = append(steps, step)
	}
	if shown != nil {
		return outcome{Card: shown, Seen: seen}, nil
	}
	return outcome{}, errors.New("the model kept looking things up without answering. Try wording the question differently")
}

// maxModelRows is the most rows a model reads back.
const maxModelRows = 40

// rowsForModel is a query result as the model reads it when it asked to see
// it. Money is written in euro so the model quotes it instead of working in
// cents, and free text is redacted like any other prompt.
func rowsForModel(r *query.Result) string {
	var b strings.Builder
	b.WriteString("The person can see this table. Quote figures from it exactly; do not add or calculate.\n")
	b.WriteString(strings.Join(r.Columns, " | ") + "\n")
	for n, row := range r.Rows {
		if n == maxModelRows {
			fmt.Fprintf(&b, "(%d more rows not shown to you)\n", len(r.Rows)-n)
			break
		}
		cells := make([]string, len(row))
		for i, v := range row {
			switch x := v.(type) {
			case int64:
				if i < len(r.Columns) && strings.Contains(r.Columns[i], "_cents") {
					cells[i] = money.New(x, "EUR").String()
				} else {
					cells[i] = strconv.FormatInt(x, 10)
				}
			case string:
				if query.IsISIN(x) {
					cells[i] = x
				} else {
					cells[i] = assist.RedactText(x)
				}
			case nil:
				cells[i] = ""
			default:
				cells[i] = fmt.Sprint(x)
			}
		}
		b.WriteString(strings.Join(cells, " | ") + "\n")
	}
	if r.Truncated {
		b.WriteString("(the query hit its row limit)\n")
	}
	return b.String()
}

func lookupCall(lookup func(llm.ToolCall) (string, bool), c llm.ToolCall) (string, bool) {
	if lookup == nil {
		return "", false
	}
	return lookup(c)
}
