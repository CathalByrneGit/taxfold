package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// Marking a warning done says "I have looked at this and it is fine". It is
// kept with a fingerprint of the warning's text, so a warning that changes
// (more rewards, a different amount) comes back. Display only, like hiding.

func warningFingerprint(message string) string {
	sum := sha256.Sum256([]byte(message))
	return hex.EncodeToString(sum[:8])
}

// DoneWarnings lists the IDs of a year's warnings that are marked done and
// still say what they said then. The result is never nil.
func (a *App) DoneWarnings(year int) ([]string, error) {
	out := []string{}
	done := a.S.Settings().DoneWarnings
	if len(done) == 0 {
		return out, nil
	}
	res, err := a.Report(year)
	if err != nil {
		return nil, err
	}
	for _, f := range res.Flags {
		if fp, ok := done[f.ID]; ok && fp == warningFingerprint(f.Message) {
			out = append(out, f.ID)
		}
	}
	return out, nil
}

// SetWarningDone marks one of a year's warnings done, or not done again.
func (a *App) SetWarningDone(year int, id string, done bool) error {
	set := a.S.Settings()
	next := map[string]string{}
	for k, v := range set.DoneWarnings {
		next[k] = v
	}
	if !done {
		delete(next, id)
	} else {
		res, err := a.Report(year)
		if err != nil {
			return err
		}
		found := false
		for _, f := range res.Flags {
			if f.ID == id {
				next[id], found = warningFingerprint(f.Message), true
			}
		}
		if !found {
			return fmt.Errorf("%d has no warning %q", year, id)
		}
	}
	set.DoneWarnings = next
	return a.S.UpdateSettings(set)
}
