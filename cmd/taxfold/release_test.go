package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.kenn.io/kit/provenance"
)

// TestReleaseBinary checks that a built release binary reports what the
// release pipeline stamped (kit's provenance record). The release workflow
// sets TAXFOLD_RELEASE_*; everywhere else it is skipped.
func TestReleaseBinary(t *testing.T) {
	bin := os.Getenv("TAXFOLD_RELEASE_BINARY")
	if bin == "" {
		t.Skip("TAXFOLD_RELEASE_BINARY not set: only the release workflow checks a built binary")
	}
	abs, err := filepath.Abs(bin)
	if err != nil {
		t.Fatal(err)
	}
	st, err := time.Parse(time.RFC3339, os.Getenv("TAXFOLD_RELEASE_SOURCE_TIME"))
	if err != nil {
		t.Fatalf("TAXFOLD_RELEASE_SOURCE_TIME: %v", err)
	}
	want := provenance.Info{
		SchemaVersion: provenance.SchemaVersion,
		Version:       os.Getenv("TAXFOLD_RELEASE_VERSION"),
		Commit:        os.Getenv("TAXFOLD_RELEASE_COMMIT"),
		SourceTime:    st,
		Distribution:  os.Getenv("TAXFOLD_RELEASE_DISTRIBUTION"),
	}
	if err := provenance.Check(t.Context(), abs, []string{"version", "--json"}, want); err != nil {
		t.Fatal(err)
	}
}
