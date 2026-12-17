package llm

import (
	"encoding/json"
	"strings"
)

// Tool is a function a model may call instead of answering in text.
type Tool struct {
	Name        string
	Description string
	Parameters  json.RawMessage // a JSON schema
}

// ToolCall is a model asking for a tool to be run.
type ToolCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // a JSON object, as the model wrote it
}

// toolReply marks a reply that is a tool call. Model text cannot start with it.
const toolReply = "\x00tool:"

func encodeToolCalls(calls []ToolCall) string {
	b, _ := json.Marshal(calls)
	return toolReply + string(b)
}

// ParseToolCalls reports whether a reply from Complete is one or more tool
// calls. All of them are returned: a model may split one request into several.
func ParseToolCalls(reply string) ([]ToolCall, bool) {
	var calls []ToolCall
	rest, ok := strings.CutPrefix(reply, toolReply)
	if !ok || json.Unmarshal([]byte(rest), &calls) != nil || len(calls) == 0 {
		return nil, false
	}
	return calls, true
}

func toolSpecs(tools []Tool) []map[string]any {
	out := make([]map[string]any, len(tools))
	for i, t := range tools {
		out[i] = map[string]any{"type": "function", "function": map[string]any{
			"name": t.Name, "description": t.Description, "parameters": t.Parameters}}
	}
	return out
}
