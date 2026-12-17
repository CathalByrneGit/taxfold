package app

import (
	"context"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/query"
)

// Query runs one SELECT over the person's payments and trades (with their
// corrections applied), on a throwaway redacted copy. It changes nothing.
func (a *App) Query(ctx context.Context, sql string) (*query.Result, error) {
	return query.Run(ctx, a.S.Records(), a.trades(), assist.RedactText, sql)
}
