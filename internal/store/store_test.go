package store_test

import (
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/store"
	"github.com/CathalByrneGit/taxfold/internal/store/storetest"
)

func TestJSONConformance(t *testing.T) {
	storetest.Run(t, func(t *testing.T, dir string) store.Store {
		s, err := store.OpenJSON(dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	})
}
