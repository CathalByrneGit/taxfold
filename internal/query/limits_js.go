//go:build js

package query

import (
	"database/sql"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
)

// driverName is the database/sql driver this build uses.
const driverName = "sqlite3"

// limit allows no attached databases and values up to maxLength bytes.
func limit(conn *sql.Conn, maxLength int) error {
	return conn.Raw(func(c any) error {
		raw := c.(driver.Conn).Raw()
		raw.Limit(sqlite3.LIMIT_ATTACHED, 0)
		raw.Limit(sqlite3.LIMIT_LENGTH, maxLength)
		return nil
	})
}
