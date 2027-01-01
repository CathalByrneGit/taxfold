//go:build js

package sqlite

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ncruces/go-sqlite3/vfs/memdb"
)

var (
	keptMu sync.Mutex
	kept   = map[string]bool{}
)

// keepAlive holds the profile's in-memory database open for the test. A memdb
// database disappears when its last connection closes, and the conformance
// suite closes and reopens profiles. memdb.Create replaces a database that
// already exists, so it is called once per profile.
func keepAlive(t *testing.T, dir string) {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	// memdb names a shared database without the slash its address starts with.
	name := strings.TrimPrefix(filepath.ToSlash(abs), "/")
	keptMu.Lock()
	defer keptMu.Unlock()
	if kept[name] {
		return
	}
	kept[name] = true
	memdb.Create(name, nil)
	t.Cleanup(func() {
		keptMu.Lock()
		defer keptMu.Unlock()
		memdb.Delete(name)
		delete(kept, name)
	})
}

// needsFile skips a test that cannot run against an in-memory database.
func needsFile(t *testing.T, why string) {
	t.Helper()
	t.Skip("browser demo build: " + why)
}
