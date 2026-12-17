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

func encodeToolCall(c ToolCall) string {
	b, _ := json.Marshal(c)
	return toolReply + string(b)
}

// ParseToolCall reports whether a reply from Complete is a tool call.
func ParseToolCall(reply string) (ToolCall, bool) {
	var c ToolCall
	rest, ok := strings.CutPrefix(reply, toolReply)
	if !ok || json.Unmarshal([]byte(rest), &c) != nil {
		return ToolCall{}, false
	}
	return c, true
}

func toolSpecs(tools []Tool) []map[string]any {
	out := make([]map[string]any, len(tools))
	for i, t := range tools {
		out[i] = map[string]any{"type": "function", "function": map[string]any{
			"name": t.Name, "description": t.Description, "parameters": t.Parameters}}
	}
	return out
}
