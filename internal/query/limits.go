//go:build !js

package query

import (
	"database/sql"

	"modernc.org/sqlite"
)

// driverName is the database/sql driver this build uses.
const driverName = "sqlite"

// SQLite's limit categories (sqlite3.h).
const (
	limitLength   = 0
	limitAttached = 7
)

// limit allows no attached databases and values up to maxLength bytes.
// ATTACH and VACUUM INTO can open or create files; neither works with no
// attachable databases.
func limit(conn *sql.Conn, maxLength int) error {
	if _, err := sqlite.Limit(conn, limitAttached, 0); err != nil {
		return err
	}
	_, err := sqlite.Limit(conn, limitLength, maxLength)
	return err
}
