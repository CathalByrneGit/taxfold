package app

import (
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
)

// Glossary lists the terms taxfold uses, each explained with its source.
// A query keeps the terms whose name or spellings contain it.
func (a *App) Glossary(query string) []ie.Term {
	all := ie.Glossary()
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return all
	}
	out := []ie.Term{}
	for _, t := range all {
		hit := strings.Contains(strings.ToLower(t.Term), q) || t.ID == q
		for _, m := range t.Match {
			hit = hit || strings.Contains(strings.ToLower(m), q)
		}
		if hit {
			out = append(out, t)
		}
	}
	return out
}
