//go:build !js

package sqlite

import "testing"

// keepAlive does nothing here: a profile is a file on disk.
func keepAlive(t *testing.T, dir string) {}

// needsFile skips nothing here; in the browser build it skips tests that need
// a real database file.
func needsFile(t *testing.T, why string) {}
