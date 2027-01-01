//go:build js

package sqlite

import (
	"net/url"

	_ "github.com/ncruces/go-sqlite3/driver" // registers the "sqlite3" database/sql driver
	_ "github.com/ncruces/go-sqlite3/vfs/memdb"
)

// driverName is the database/sql driver this build uses: the browser demo
// keeps its database in memory.
const driverName = "sqlite3"

// dsn is the connection address for the in-memory database named abs. WAL and
// synchronous mean nothing in memory, so they are left out.
func dsn(abs string) string {
	q := url.Values{}
	q.Set("vfs", "memdb")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Set("_txlock", "immediate")
	return fileURI(abs, q)
}
