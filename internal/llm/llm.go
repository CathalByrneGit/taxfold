// Package llm talks to a language model for suggestions, under AGENTS.md #8:
// off by default, only ever a model on this computer, no redirects, and keys only from the environment. It knows
// nothing about tax; callers decide what to send and check what comes back.
package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// Providers taxfold can call, with their local default endpoints.
var defaultEndpoints = map[string]string{
	"openai": "http://127.0.0.1:8080", // llama-server's default; LM Studio uses 1234
}

// llamaServeEndpoint is where `llama serve` listens by default. It is used
// instead of the address above when a server there says it is ready.
const llamaServeEndpoint = "http://127.0.0.1:9931"

// llamaServeRunning asks that address for /health. It sends nothing else.
// Tests replace it.
var llamaServeRunning = func() bool {
	hc := &http.Client{Timeout: 300 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := hc.Get(llamaServeEndpoint + "/health")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

const (
	timeout      = 8 * time.Minute // local models on a laptop can be slow
	maxReplySize = 1 << 20
)

// Request is one prompt, optionally with images for a vision model.
type Request struct {
	System string
	User   string
	Images []Image
	// Steps are earlier rounds of this same question: the tool calls the
	// model made and what each returned, sent after the user message so the
	// model can carry on.
	Steps []Step
	// Tools the model may call. A call comes back from Complete as a reply
	// that ParseToolCall recognises.
	Tools []Tool
	// OnText, if set, asks the server to stream and is called with each piece
	// of the reply's text as it arrives. Complete still returns the whole reply.
	OnText func(string)
}

// Step is one round of tool calls and what they returned, in order.
type Step struct {
	Calls   []ToolCall
	Results []string
	// Say and Nudge are a step with no tool call: something the model wrote
	// instead of calling a tool, and what it was told in reply.
	Say, Nudge string
}

// Image is one picture sent with a prompt.
type Image struct {
	MIME string // "image/jpeg" or "image/png"
	Data []byte
}

// Client sends a prompt and returns the model's text.
type Client interface {
	Complete(ctx context.Context, r Request) (string, error)
	// Model and Endpoint identify where requests go, for evidence and previews.
	Model() string
	Endpoint() string
}

// Resolve fills defaults and checks the settings allow a call, without
// making one. It returns the endpoint that would be used.
func Resolve(cfg model.ModelSettings) (string, error) {
	if !cfg.Enabled {
		return "", errors.New("model suggestions are off; turn them on in settings first")
	}
	def, ok := defaultEndpoints[cfg.Provider]
	if !ok {
		return "", fmt.Errorf("model provider must be openai (any OpenAI-compatible server), got %q", cfg.Provider)
	}
	if strings.TrimSpace(cfg.Name) == "" {
		return "", errors.New("set the model name in settings, e.g. qwen3-4b")
	}
	ep := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if ep == "" {
		ep = def
		if llamaServeRunning() {
			ep = llamaServeEndpoint
		}
	}
	u, err := url.Parse(ep)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("model endpoint %q must be an http or https URL", ep)
	}
	if u.User != nil {
		return "", errors.New("model endpoint must not contain a username or password; use key_env")
	}
	if !IsLocal(u) {
		return "", fmt.Errorf("%s is not on this computer. taxfold only uses models running on this computer", u.Host)
	}
	return ep, nil
}

// IsLocal reports whether a URL points at this computer. Only literal
// loopback addresses and "localhost" count; other names are treated as remote
// even if they happen to resolve locally.
func IsLocal(u *url.URL) bool {
	h := u.Hostname()
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// New returns a client for cfg after Resolve's checks. getenv reads the API
// key named by KeyEnv; hc may be nil.
func New(cfg model.ModelSettings, getenv func(string) string, hc *http.Client) (Client, error) {
	ep, err := Resolve(cfg)
	if err != nil {
		return nil, err
	}
	if bin, m, ok := Managed(cfg); ok {
		return &managedClient{bin: bin, m: m}, nil
	}
	key := ""
	if cfg.KeyEnv != "" {
		if key = getenv(cfg.KeyEnv); key == "" {
			return nil, fmt.Errorf("environment variable %s (named in settings) is empty", cfg.KeyEnv)
		}
	}
	if hc == nil {
		hc = &http.Client{Timeout: timeout}
	}
	// Never follow redirects: a local server must not forward data elsewhere.
	safe := *hc
	safe.CheckRedirect = func(*http.Request, []*http.Request) error {
		return errors.New("model endpoint tried to redirect; refused")
	}
	return &client{endpoint: ep, model: cfg.Name, key: key, hc: &safe}, nil
}

type client struct {
	endpoint, model, key string
	hc                   *http.Client
	// noThink asks a llama.cpp model to answer without reasoning first.
	noThink bool
}

func (c *client) Model() string    { return c.model }
func (c *client) Endpoint() string { return c.endpoint }

func (c *client) Complete(ctx context.Context, r Request) (string, error) {
	var content any = r.User
	if len(r.Images) > 0 {
		parts := []map[string]any{{"type": "text", "text": r.User}}
		for _, im := range r.Images {
			parts = append(parts, map[string]any{"type": "image_url",
				"image_url": map[string]string{"url": "data:" + im.MIME + ";base64," + base64.StdEncoding.EncodeToString(im.Data)}})
		}
		content = parts
	}
	msgs := []map[string]any{{"role": "system", "content": r.System}, {"role": "user", "content": content}}
	for n, st := range r.Steps {
		if len(st.Calls) == 0 {
			msgs = append(msgs, map[string]any{"role": "assistant", "content": st.Say}, map[string]any{"role": "user", "content": st.Nudge})
			continue
		}
		calls := make([]map[string]any, len(st.Calls))
		for i, c := range st.Calls {
			calls[i] = map[string]any{"id": fmt.Sprintf("call_%d_%d", n, i), "type": "function",
				"function": map[string]any{"name": c.Name, "arguments": c.Arguments}}
		}
		msgs = append(msgs, map[string]any{"role": "assistant", "content": "", "tool_calls": calls})
		for i, res := range st.Results {
			msgs = append(msgs, map[string]any{"role": "tool", "tool_call_id": fmt.Sprintf("call_%d_%d", n, i), "content": res})
		}
	}
	path := "/v1/chat/completions"
	body := map[string]any{"model": c.model, "messages": msgs, "temperature": 0}
	if len(r.Tools) > 0 {
		body["tools"] = toolSpecs(r.Tools)
	}
	if r.OnText != nil {
		body["stream"] = true
	}
	if c.noThink {
		body["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+path, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("model at %s: %w", c.endpoint, err)
	}
	defer resp.Body.Close()
	if r.OnText != nil && resp.StatusCode == http.StatusOK && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		text, calls, err := readStream(resp.Body, r.OnText)
		if err != nil {
			return "", fmt.Errorf("model at %s: %w", c.endpoint, err)
		}
		return c.reply(r, text, calls)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReplySize+1))
	if err != nil {
		return "", fmt.Errorf("model at %s: %w", c.endpoint, err)
	}
	if len(raw) > maxReplySize {
		return "", fmt.Errorf("model at %s: reply over %d bytes", c.endpoint, maxReplySize)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("model at %s: HTTP %d: %s", c.endpoint, resp.StatusCode, firstLine(raw))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					Function ToolCall `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("model at %s: unreadable reply: %w", c.endpoint, err)
	}
	var text string
	var calls []ToolCall
	if len(out.Choices) > 0 {
		m := out.Choices[0].Message
		text = m.Content
		for _, tc := range m.ToolCalls {
			calls = append(calls, tc.Function)
		}
	}
	return c.reply(r, text, calls)
}

func (c *client) reply(r Request, text string, calls []ToolCall) (string, error) {
	if len(r.Tools) > 0 && len(calls) > 0 {
		return encodeToolCalls(calls), nil
	}
	// Only a real tool call may look like one.
	text = strings.TrimLeft(text, "\x00")
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("model at %s: empty reply", c.endpoint)
	}
	return text, nil
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// ExtractJSON returns the JSON object in a model's reply, tolerating code
// fences and text around it.
func ExtractJSON(reply string) (string, error) {
	start := strings.IndexByte(reply, '{')
	end := strings.LastIndexByte(reply, '}')
	if start < 0 || end < start {
		return "", errors.New("the model's reply has no JSON object")
	}
	obj := reply[start : end+1]
	if !json.Valid([]byte(obj)) {
		return "", errors.New("the model's reply is not valid JSON")
	}
	return obj, nil
}
