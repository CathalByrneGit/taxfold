//go:build js

package frontend

import (
	"io/fs"
	"testing/fstest"
)

// Files returns an empty file system: the browser demo's page is served by
// the site around it, so the program does not carry a second copy of the app.
func Files() fs.FS { return fstest.MapFS{} }
