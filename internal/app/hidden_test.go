package app

import (
	"slices"
	"testing"
)

func TestHiddenWarnings(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	steps := []struct {
		id     string
		hidden bool
		ok     bool
		want   []string
	}{
		{"cgt.action.x-1", true, true, []string{"cgt.action.x-1"}},
		{"cgt.action.x-1", true, true, []string{"cgt.action.x-1"}},
		{"cgt.4week-crypto.*", true, true, []string{"cgt.action.x-1", "cgt.4week-crypto.*"}},
		{"cgt.action.*", true, false, []string{"cgt.action.x-1", "cgt.4week-crypto.*"}},
		{"", true, false, []string{"cgt.action.x-1", "cgt.4week-crypto.*"}},
		{"cgt.action.x-1", false, true, []string{"cgt.4week-crypto.*"}},
		{"cgt.4week-crypto.*", false, true, []string{}},
	}
	for _, s := range steps {
		if err := a.SetWarningHidden(s.id, s.hidden); (err == nil) != s.ok {
			t.Fatalf("set %q %v: %v", s.id, s.hidden, err)
		}
		if got := a.HiddenWarnings(); got == nil || !slices.Equal(got, s.want) {
			t.Fatalf("after %q %v: got %v, want %v", s.id, s.hidden, got, s.want)
		}
	}
}
