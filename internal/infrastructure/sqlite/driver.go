//go:build !js

package sqlite

import (
	"errors"

	"modernc.org/sqlite" // SQLite in Go, no CGO
	sqlite3 "modernc.org/sqlite/lib"
)

const driver = "sqlite"

func dsn(path string) string {
	return "file:" + path +
		"?_pragma=journal_mode(WAL)" +
		"&_pragma=busy_timeout(5000)" +
		"&_pragma=foreign_keys(ON)" +
		"&_pragma=synchronous(NORMAL)"
}

// isTaken is whether err is a unique value used twice.
func isTaken(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) &&
		(se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || se.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY)
}
