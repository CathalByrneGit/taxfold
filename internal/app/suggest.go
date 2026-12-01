package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	// Where it would go. Blocked explains why it cannot be sent as settings stand.
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Endpoint string `json:"endpoint"`
	Local    bool   `json:"local"`
	Cloud    string `json:"cloud_provider,omitempty"`
	Blocked  string `json:"blocked,omitempty"`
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

// PrepareSuggestion shows what a mapping suggestion would send, and where,
// without sending anything.
func (a *App) PrepareSuggestion(name string, raw []byte) (*Suggestion, error) {
	p, err := assist.MappingPrompt(raw)
	if err != nil {
		return nil, err
	}
	cfg := a.S.Settings().Model
	sum := sha256.Sum256(raw)
	sg := &Suggestion{File: filepath.Base(name), FileSHA256: hex.EncodeToString(sum[:]), Prompt: p,
		Provider: cfg.Provider, Model: cfg.Name, Cloud: cfg.CloudProvider}
	ep, err := llm.Resolve(cfg)
	if err != nil {
		sg.Blocked = err.Error()
		return sg, nil
	}
	sg.Endpoint = ep
	if u, err := url.Parse(ep); err == nil && llm.IsLocal(u) {
		sg.Local, sg.Cloud = true, ""
	}
	return sg, nil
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
	client, err := llm.New(a.S.Settings().Model, os.Getenv, nil)
	if err != nil {
		return sg, fmt.Errorf("not sent: %w", err)
	}
	reply, callErr := client.Complete(ctx, llm.Request{System: sg.Prompt.System, User: sg.Prompt.User})
	sg.Sent = true
	call := store.ModelCall{Purpose: purposeSuggestMapping, Provider: sg.Provider, Endpoint: client.Endpoint(), Model: client.Model(),
		PromptSHA256: sg.Prompt.SHA256, FileSHA256: sg.FileSHA256, RowsSent: sg.Prompt.Rows, Outcome: "ok"}
	if callErr != nil {
		call.Outcome = callErr.Error()
	} else {
		rs := sha256.Sum256([]byte(reply))
		call.ReplySHA256 = hex.EncodeToString(rs[:])
	}
	if err := a.S.RecordModelCall(call); err != nil {
		return sg, fmt.Errorf("record model call: %w", err)
	}
	if callErr != nil {
		return sg, callErr
	}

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
		sg.NextSteps = "Check the records, then save the mapping (taxfold mapping add, or Save format on the Formats page)."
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
}

// ModelStatus reports the model settings and whether they allow a call.
func (a *App) ModelStatus() ModelStatus {
	cfg := a.S.Settings().Model
	st := ModelStatus{ModelSettings: cfg}
	ep, err := llm.Resolve(cfg)
	if err != nil {
		st.Blocked = err.Error()
		return st
	}
	st.ResolvedEndpoint = ep
	if u, err := url.Parse(ep); err == nil {
		st.Local = llm.IsLocal(u)
	}
	return st
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// SetModel validates and saves the model settings. Settings that would be
// blocked (for example a remote endpoint without a cloud opt-in) are saved
// and ModelStatus explains why; a malformed value is an error.
func (a *App) SetModel(m model.ModelSettings) error {
	m.Provider = strings.ToLower(strings.TrimSpace(m.Provider))
	m.Endpoint, m.Name = strings.TrimSpace(m.Endpoint), strings.TrimSpace(m.Name)
	m.CloudProvider, m.KeyEnv = strings.TrimSpace(m.CloudProvider), strings.TrimSpace(m.KeyEnv)
	if m.Provider == "" {
		m.Provider = "ollama"
	}
	if m.Provider != "ollama" && m.Provider != "openai" {
		return fmt.Errorf("model provider must be ollama or openai, got %q", m.Provider)
	}
	if m.KeyEnv != "" && !envName.MatchString(m.KeyEnv) {
		return fmt.Errorf("key variable must be an environment variable name such as MODEL_API_KEY, got %q (never the key itself)", m.KeyEnv)
	}
	set := a.S.Settings()
	set.Model = m
	return a.S.UpdateSettings(set)
}
