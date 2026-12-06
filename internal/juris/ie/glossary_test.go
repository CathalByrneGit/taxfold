package ie

import (
	"strings"
	"testing"
)

func TestGlossary(t *testing.T) {
	ids, spellings := map[string]bool{}, map[string]string{}
	for _, g := range Glossary() {
		if g.ID == "" || ids[g.ID] || g.Term == "" || len(g.Match) == 0 || g.Text == "" {
			t.Errorf("bad term %+v", g)
		}
		ids[g.ID] = true
		if !strings.HasPrefix(g.Source, "https://") {
			t.Errorf("%s: no source", g.ID)
		}
		// Rates belong in the rule tables, by year, not in definitions.
		if strings.ContainsAny(g.Text, "%€") {
			t.Errorf("%s: a rate or amount in the definition", g.ID)
		}
		for _, m := range g.Match {
			k := strings.ToLower(m)
			if other, dup := spellings[k]; dup {
				t.Errorf("%q matches both %s and %s", m, other, g.ID)
			}
			spellings[k] = g.ID
		}
	}
}
