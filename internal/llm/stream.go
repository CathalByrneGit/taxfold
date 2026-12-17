package llm

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// readStream reads an OpenAI-style server-sent event stream. Text is passed
// to onText as it arrives; a tool call's name and arguments come in fragments
// and are joined by their index. A stream that stops early is an error, so
// half an answer is never mistaken for a whole one.
func readStream(body io.Reader, onText func(string)) (string, []ToolCall, error) {
	lines := bufio.NewScanner(io.LimitReader(body, 16*maxReplySize))
	lines.Buffer(nil, maxReplySize)
	var text strings.Builder
	var calls []ToolCall
	size, finished := 0, false
	for lines.Scan() {
		data, ok := strings.CutPrefix(lines.Text(), "data:")
		if !ok {
			continue
		}
		if data = strings.TrimSpace(data); data == "[DONE]" {
			finished = true
			break
		}
		var chunk struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Delta        struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int      `json:"index"`
						Function ToolCall `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return "", nil, fmt.Errorf("unreadable reply: %w", err)
		}
		if chunk.Error != nil {
			return "", nil, errors.New(firstLine([]byte(chunk.Error.Message)))
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		c := chunk.Choices[0]
		if c.FinishReason != "" {
			finished = true
		}
		size += len(c.Delta.Content)
		if c.Delta.Content != "" {
			text.WriteString(c.Delta.Content)
			onText(c.Delta.Content)
		}
		for _, tc := range c.Delta.ToolCalls {
			if tc.Index < 0 || tc.Index > 31 {
				return "", nil, errors.New("unreadable reply: too many tool calls")
			}
			for len(calls) <= tc.Index {
				calls = append(calls, ToolCall{})
			}
			calls[tc.Index].Name += tc.Function.Name
			calls[tc.Index].Arguments += tc.Function.Arguments
			size += len(tc.Function.Name) + len(tc.Function.Arguments)
		}
		if size > maxReplySize {
			return "", nil, fmt.Errorf("reply over %d bytes", maxReplySize)
		}
	}
	if err := lines.Err(); err != nil {
		return "", nil, err
	}
	if !finished {
		return "", nil, errors.New("the reply stopped before it was finished")
	}
	return text.String(), calls, nil
}
