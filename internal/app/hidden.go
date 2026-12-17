package app

import (
	"errors"
	"slices"
	"strings"
)

// Hiding a warning only changes what the Checklist shows first. Reports and
// the evidence pack keep every warning.

// hideableKinds are the warnings that can be hidden all at once, including
// ones raised later. Only informational kinds belong here.
var hideableKinds = []string{"cgt.4week-crypto"}

// HiddenWarnings lists what the person has hidden: warning IDs, and kinds
// written as "cgt.4week-crypto.*". The result is never nil.
func (a *App) HiddenWarnings() []string {
	return append([]string{}, a.S.Settings().HiddenWarnings...)
}

// SetWarningHidden hides or shows a warning ID, or a whole kind as "kind.*".
func (a *App) SetWarningHidden(id string, hidden bool) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("name the warning to hide or show")
	}
	if kind, all := strings.CutSuffix(id, ".*"); all && hidden && !slices.Contains(hideableKinds, kind) {
		return errors.New("that kind of warning can only be hidden one at a time")
	}
	set := a.S.Settings()
	next := slices.DeleteFunc(append([]string{}, set.HiddenWarnings...), func(h string) bool { return h == id })
	if hidden {
		next = append(next, id)
	}
	set.HiddenWarnings = next
	return a.S.UpdateSettings(set)
}
