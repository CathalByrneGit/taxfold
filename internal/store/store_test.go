package store

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/classify"
	"github.com/CathalByrneGit/taxfold/internal/model"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestImportIsIdempotentAndPersists(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw := fixture(t, "revolut_2026.csv")
	out, err := s.Import("revolut_2026.csv", raw, "")
	if err != nil || out.Duplicate {
		t.Fatalf("first import: dup=%v err=%v", out != nil && out.Duplicate, err)
	}
	out, err = s.Import("renamed.csv", raw, "")
	if err != nil || !out.Duplicate {
		t.Fatalf("second import should be a duplicate, err=%v", err)
	}
	if n := len(s.Records()); n != 6 {
		t.Fatalf("records = %d, want 6", n)
	}
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(s2.Records()); n != 6 {
		t.Fatalf("after reopen records = %d, want 6", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "blobs", out.Result.FileHash)); err != nil {
		t.Fatalf("blob not stored: %v", err)
	}
}

func TestQueueAppliesAndRulesRespectUser(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import("aib.csv", fixture(t, "aib_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyRules(classify.Suggest); err != nil {
		t.Fatal(err)
	}
	var div model.Record
	for _, r := range s.Records() {
		if r.Kind == model.KindDividendForeign {
			div = r
		}
	}
	if div.ID == "" {
		t.Fatal("dividend not classified by rules")
	}
	if err := s.QueueEdit(div.ID, model.KindDividendIrish); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Record(div.ID); r.Kind != model.KindDividendForeign {
		t.Fatal("queued edit must not apply before confirmation")
	}
	if n, err := s.ApplyQueue(); err != nil || n != 1 {
		t.Fatalf("apply = %d, %v", n, err)
	}
	if _, err := s.ApplyRules(classify.Suggest); err != nil {
		t.Fatal(err)
	}
	r, _ := s.Record(div.ID)
	if r.Kind != model.KindDividendIrish || r.KindBy != "user" || r.Version != 2 {
		t.Fatalf("got kind=%s by=%s v=%d", r.Kind, r.KindBy, r.Version)
	}
	if len(s.History()) != 1 || len(s.Queue()) != 0 {
		t.Fatal("history/queue not updated")
	}
}
