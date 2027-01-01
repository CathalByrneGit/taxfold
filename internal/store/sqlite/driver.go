//go:build !js

package sqlite

import (
	"net/url"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

// driverName is the database/sql driver this build uses.
const driverName = "sqlite"

// dsn is the connection address for the database at abs, a slash-separated
// absolute path.
func dsn(abs string) string {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Set("_txlock", "immediate")
	return fileURI(abs, q)
}
