package app

import "fmt"

// Checks findings can be checked off like Checklist warnings, and likewise
// come back if what they say changes.

const findingPrefix = "check:"

// DoneFindings lists the IDs of a year's findings that are marked done. The
// result is never nil.
func (a *App) DoneFindings(year int) []string {
	out := []string{}
	done := a.S.Settings().DoneWarnings
	for _, f := range a.Checks(year).Findings {
		if fp, ok := done[findingPrefix+f.ID]; ok && fp == warningFingerprint(f.Message) {
			out = append(out, f.ID)
		}
	}
	return out
}

// SetFindingDone marks one of a year's findings done, or not done again.
func (a *App) SetFindingDone(year int, id string, done bool) error {
	set := a.S.Settings()
	next := map[string]string{}
	for k, v := range set.DoneWarnings {
		next[k] = v
	}
	if !done {
		delete(next, findingPrefix+id)
	} else {
		found := false
		for _, f := range a.Checks(year).Findings {
			if f.ID == id {
				next[findingPrefix+id], found = warningFingerprint(f.Message), true
			}
		}
		if !found {
			return fmt.Errorf("%d has no finding %q", year, id)
		}
	}
	set.DoneWarnings = next
	return a.S.UpdateSettings(set)
}
