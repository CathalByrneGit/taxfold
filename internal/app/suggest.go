package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/llm"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

// purposeSuggestMapping labels mapping suggestions in the evidence log.
const purposeSuggestMapping = "suggest_mapping"

// maxReplyShown bounds the model reply kept for display when it is unusable.
const maxReplyShown = 2000

// Suggestion is a model's proposed mapping for a file, before and after the
// call. Nothing in it is saved: the person reviews the mapping and saves it
// with SaveMapping, which tests it again (AGENTS.md #8, #11).
type Suggestion struct {
	File       string `json:"file"`
	FileSHA256 string `json:"file_sha256"`
	Destination
	// Exactly what would be sent.
	Prompt *assist.Prompt `json:"prompt"`
	// After sending.
	Sent      bool         `json:"sent"`
	Spec      string       `json:"spec,omitempty"`    // the proposed mapping JSON
	Reply     string       `json:"reply,omitempty"`   // the raw reply, only when it was unusable
	Invalid   string       `json:"invalid,omitempty"` // why the proposal is not a valid mapping
	Test      *MappingTest `json:"test,omitempty"`    // the proposal tested on the whole file
	NextSteps string       `json:"next_steps,omitempty"`
}

// errNotSent marks a call refused before anything left taxfold.
var errNotSent = errors.New("not sent")

// Destination is where a model call would go, or why it cannot be made.
type Destination struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Endpoint string `json:"endpoint"`
	Local    bool   `json:"local"`
	Blocked  string `json:"blocked,omitempty"`
}

// destination resolves the model settings without making a call.
func (a *App) destination() Destination {
	cfg := a.S.Settings().Model
	d := Destination{Provider: cfg.Provider, Model: cfg.Name}
	ep, err := llm.Resolve(cfg)
	if err != nil {
		d.Blocked = err.Error()
		return d
	}
	d.Endpoint = ep
	if u, err := url.Parse(ep); err == nil && llm.IsLocal(u) {
		d.Local = true
	}
	if _, _, ok := llm.Managed(cfg); ok {
		d.Endpoint = llm.ManagedEndpoint
	}
	return d
}

// callModel sends a prompt under the current settings and records the call
// in the evidence log whatever the outcome. A blocked destination sends and
// records nothing.
func (a *App) callModel(ctx context.Context, purpose string, p *assist.Prompt, fileSHA string, images []llm.Image) (string, error) {
	return a.callModelTools(ctx, purpose, p, fileSHA, images, nil, nil, nil)
}

func (a *App) callModelTools(ctx context.Context, purpose string, p *assist.Prompt, fileSHA string, images []llm.Image, tools []llm.Tool, steps []llm.Step, onText func(string)) (string, error) {
	if d := a.destination(); d.Blocked != "" {
		return "", fmt.Errorf("%w: %s", errNotSent, d.Blocked)
	}
	cfg := a.S.Settings().Model
	client, err := llm.New(cfg, os.Getenv, nil)
	if err != nil {
		return "", fmt.Errorf("%w: %v", errNotSent, err)
	}
	reply, callErr := client.Complete(ctx, llm.Request{System: p.System, User: p.User, Images: images, Steps: steps, Tools: tools, OnText: onText})
	call := store.ModelCall{Purpose: purpose, Provider: cfg.Provider, Endpoint: client.Endpoint(), Model: client.Model(),
		PromptSHA256: stepsSHA(p.SHA256, steps), FileSHA256: fileSHA, RowsSent: p.Rows, Outcome: "ok"}
	if callErr != nil {
		call.Outcome = callErr.Error()
	} else {
		rs := sha256.Sum256([]byte(reply))
		call.ReplySHA256 = hex.EncodeToString(rs[:])
	}
	if err := a.S.RecordModelCall(call); err != nil {
		return "", fmt.Errorf("record model call: %w", err)
	}
	return reply, callErr
}

// PrepareSuggestion shows what a mapping suggestion would send, and where,
// without sending anything.
func (a *App) PrepareSuggestion(name string, raw []byte) (*Suggestion, error) {
	p, err := assist.MappingPrompt(raw)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return &Suggestion{File: filepath.Base(name), FileSHA256: hex.EncodeToString(sum[:]), Prompt: p, Destination: a.destination()}, nil
}

// SendSuggestion sends the prepared prompt, records the call as evidence
// whatever happens, and tests the proposed mapping on the whole file.
func (a *App) SendSuggestion(ctx context.Context, name string, raw []byte) (*Suggestion, error) {
	sg, err := a.PrepareSuggestion(name, raw)
	if err != nil {
		return nil, err
	}
	if sg.Blocked != "" {
		return sg, fmt.Errorf("not sent: %s", sg.Blocked)
	}
	reply, err := a.callModel(ctx, purposeSuggestMapping, sg.Prompt, sg.FileSHA256, nil)
	if err != nil {
		sg.Sent = !errors.Is(err, errNotSent)
		return sg, err
	}
	sg.Sent = true

	spec, err := llm.ExtractJSON(reply)
	if err != nil {
		sg.Invalid, sg.Reply = err.Error(), truncate(reply, maxReplyShown)
		return sg, nil
	}
	sg.Spec = spec
	if _, err := ingest.ParseMapping([]byte(spec)); err != nil {
		sg.Invalid = "the model's mapping is not valid: " + err.Error()
		return sg, nil
	}
	if sg.Test, err = a.TestMapping([]byte(spec), name, raw); err != nil {
		return sg, err
	}
	if sg.Test.OK {
		sg.NextSteps = "Check the records it read, then save the mapping if they are right."
	} else {
		sg.NextSteps = "The proposal does not read the file cleanly. Edit it and test again, or write the mapping yourself."
	}
	return sg, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// ModelStatus says whether suggestions can be sent and where they would go.
type ModelStatus struct {
	model.ModelSettings
	ResolvedEndpoint string `json:"resolved_endpoint,omitempty"`
	Local            bool   `json:"local"`
	Blocked          string `json:"blocked,omitempty"`
	// What is on this computer: names only, never paths.
	LlamaFound     bool     `json:"llama_found"`
	LlamaModels    []string `json:"llama_models"`
	DecisionModels []string `json:"decision_models"`
	PDFReader      bool     `json:"pdf_reader"` // the Pleias-OCR reader is installed
}

// ModelStatus reports the model settings and whether they allow a call.
func (a *App) ModelStatus() ModelStatus {
	cfg := a.S.Settings().Model
	if cfg.TextName == "taxfold" {
		cfg.TextName = readerPleias
	}
	st := ModelStatus{ModelSettings: cfg, LlamaModels: []string{}, DecisionModels: []string{}, PDFReader: readerInstalled()}
	found := llm.DetectLlama()
	if st.LlamaFound = found.Binary != ""; st.LlamaFound {
		for _, m := range found.Models {
			st.LlamaModels = append(st.LlamaModels, m.Name)
		}
		for _, m := range found.Decision {
			st.DecisionModels = append(st.DecisionModels, m.Name)
		}
	}
	ep, err := llm.Resolve(cfg)
	if err != nil {
		st.Blocked = err.Error()
		return st
	}
	st.ResolvedEndpoint = ep
	if u, err := url.Parse(ep); err == nil {
		st.Local = llm.IsLocal(u)
	}
	if _, _, ok := llm.Managed(cfg); ok {
		st.ResolvedEndpoint = llm.ManagedEndpoint
	}
	return st
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// SetModel validates and saves the model settings. Settings that would be
// blocked (for example an endpoint that is not on this computer) are saved
// and ModelStatus explains why; a malformed value is an error.
func (a *App) SetModel(m model.ModelSettings) error {
	m.Provider = strings.ToLower(strings.TrimSpace(m.Provider))
	m.Endpoint, m.Name = strings.TrimSpace(m.Endpoint), strings.TrimSpace(m.Name)
	m.KeyEnv = strings.TrimSpace(m.KeyEnv)
	m.SortName, m.ReadName = strings.TrimSpace(m.SortName), strings.TrimSpace(m.ReadName)
	m.TextName = strings.TrimSpace(m.TextName)
	if m.TextName == "taxfold" { // the earlier no-model option, now part of the Pleias reader
		m.TextName = readerPleias
	}
	if m.TextName != "" && m.TextName != readerPleias {
		return fmt.Errorf("unknown reader for text PDFs %q; use %s", m.TextName, readerPleias)
	}
	if m.ReadName != "" && m.ReadName != readerPleias {
		return fmt.Errorf("unknown PDF reader %q; use %s", m.ReadName, readerPleias)
	}
	if m.Provider == "" {
		m.Provider = "openai"
	}
	if m.Provider != "openai" {
		return fmt.Errorf("model provider must be openai (any OpenAI-compatible server), got %q", m.Provider)
	}
	if m.KeyEnv != "" && !envName.MatchString(m.KeyEnv) {
		return fmt.Errorf("key variable must be an environment variable name such as MODEL_API_KEY, got %q (never the key itself)", m.KeyEnv)
	}
	set := a.S.Settings()
	set.Model = m
	return a.S.UpdateSettings(set)
}

// stepsSHA is the prompt's hash, extended over the lookups sent with it.
func stepsSHA(prompt string, steps []llm.Step) string {
	if len(steps) == 0 {
		return prompt
	}
	b, _ := json.Marshal(steps)
	sum := sha256.Sum256(append([]byte(prompt+"\x00"), b...))
	return hex.EncodeToString(sum[:])
}
