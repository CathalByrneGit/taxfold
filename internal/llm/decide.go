package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// Choice is one multiple-choice question for a decision model.
type Choice struct {
	State        string
	Instructions string
	Options      map[string]string // option -> what it means
}

// Picked is a decision model's answer: the option and its probability.
type Picked struct {
	Option      string
	Probability float64 // for display only; never a figure
}

// DecisionModel returns the named decision model if it and llama.cpp are on
// this computer.
func DecisionModel(name string) (bin string, m LocalModel, ok bool) {
	l := DetectLlama()
	if l.Binary == "" {
		return "", LocalModel{}, false
	}
	for _, m := range l.Decision {
		if m.Name == name {
			return l.Binary, m, true
		}
	}
	return "", LocalModel{}, false
}

// Decide starts llama.cpp with a decision model on this computer and asks it
// each question in turn, through /v1/systemone. If llama.cpp crashes on the
// GPU, the questions not yet answered are asked again on the CPU.
func Decide(ctx context.Context, name string, qs []Choice) ([]Picked, error) {
	bin, m, ok := DecisionModel(name)
	if !ok {
		return nil, fmt.Errorf("the decision model %s is not on this computer", name)
	}
	managedMu.Lock()
	defer managedMu.Unlock()
	if idleTimer != nil {
		idleTimer.Stop()
	}
	StopManaged()
	defer StopManaged()
	cpu := cpuOnly[bin]
	out, crashed, err := decideOn(ctx, bin, m, cpu, qs, make([]Picked, 0, len(qs)))
	if crashed && !cpu && ctx.Err() == nil {
		if out, _, err = decideOn(ctx, bin, m, true, qs, out); err == nil {
			cpuOnly[bin] = true
		}
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// decideOn answers the questions that done does not already cover, on one
// server. crashed reports that llama.cpp ended by itself.
func decideOn(ctx context.Context, bin string, m LocalModel, cpu bool, qs []Choice, done []Picked) (_ []Picked, crashed bool, _ error) {
	s, err := startServer(bin, m, cpu)
	if err != nil {
		return done, false, err
	}
	current.Store(s)
	defer StopManaged()
	if err := waitReady(ctx, s.endpoint, s.exited); err != nil {
		_, crashed, err = s.explain(err)
		return done, crashed, err
	}
	hc := &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return errors.New("model endpoint tried to redirect; refused")
	}}
	for _, q := range qs[len(done):] {
		p, err := systemOne(ctx, hc, s.endpoint, s.key, q)
		if err != nil {
			_, crashed, err = s.explain(err)
			return done, crashed, err
		}
		done = append(done, p)
	}
	return done, false, nil
}

func systemOne(ctx context.Context, hc *http.Client, endpoint, key string, q Choice) (Picked, error) {
	b, _ := json.Marshal(map[string]any{"state": q.State, "questions": map[string]any{
		"q": map[string]any{"type": "choice", "instructions": q.Instructions, "criteria": q.Options}}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/v1/systemone", bytes.NewReader(b))
	if err != nil {
		return Picked{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := hc.Do(req)
	if err != nil {
		return Picked{}, fmt.Errorf("decision model: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReplySize))
	if err != nil {
		return Picked{}, fmt.Errorf("decision model: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusNotImplemented:
		return Picked{}, errors.New("this llama.cpp cannot run decision models; update it to a version with /v1/systemone")
	default:
		return Picked{}, fmt.Errorf("decision model: HTTP %d: %s", resp.StatusCode, firstLine(raw))
	}
	var out struct {
		Answers map[string]struct {
			Choice        string             `json:"choice"`
			Probabilities map[string]float64 `json:"probabilities"`
		} `json:"answers"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Picked{}, fmt.Errorf("decision model: unreadable reply: %w", err)
	}
	a, ok := out.Answers["q"]
	if _, offered := q.Options[a.Choice]; !ok || !offered {
		return Picked{}, errors.New("decision model: the reply did not pick one of the options")
	}
	return Picked{Option: a.Choice, Probability: a.Probabilities[a.Choice]}, nil
}
